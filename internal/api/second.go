package api

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// The second step of a sign-in: a code from the person's phone beside the password. It is for whoever types their
// password at dcimsum, its own users and those of a directory. It is asked for in the same request as the password, so
// that there is never a session that is half signed in.

// SecondStep is how a person's own second step stands.
type SecondStep struct {
	Can       bool          `json:"can" doc:"Whether they can have one: whoever types their password here. An OpenID Connect or SAML provider has its own."`
	On        bool          `json:"on"`
	Since     *model.Millis `json:"since" doc:"Since when; null while it is off."`
	CodesLeft int64         `json:"codes_left" doc:"How many of their recovery codes were not used yet."`
	Needed    bool          `json:"needed" doc:"The setting auth.second_step asks it of them and they have none: nothing else answers until it is set up."`
}

// beforeSecond are the operations for somebody who has to set up a second step first: that, and what the page around it
// takes.
var beforeSecond = map[string]bool{
	"getMe": true, "logout": true, "updatePrefs": true,
	"beginSecondStep": true, "confirmSecondStep": true,
}

// usedCode is what a sign-in was let in with beside the password.
type usedCode string

const (
	noCode       usedCode = ""
	appCode      usedCode = "app"
	recoveryCode usedCode = "recovery"
)

// after is what the audit log keeps of it: that a recovery code was used is what somebody whose list was found out looks
// for.
func (u usedCode) after() any {
	if u == noCode {
		return nil
	}
	return map[string]string{"second_step": string(u)}
}

// typedHere tells whether a user types their password at dcimsum.
func (s *Server) typedHere(ctx context.Context, q store.Querier, u *model.User) (bool, error) {
	if u.ProviderID == nil {
		return true, nil
	}
	p, err := s.store.GetIdentityProvider(store.Everything(ctx), q, *u.ProviderID)
	if err != nil {
		return false, err
	}
	return p.Kind == "ldap", nil
}

// asksSecond is whether the settings ask a second step of a user.
func (s *Server) asksSecond(u *model.User) bool {
	switch s.settings.String("auth.second_step") {
	case "everyone":
		return true
	case "admins":
		return u.Role == admin
	}
	return false
}

// secondFirst is whether a user has to set up a second step before anything else. It is asked at every request of a
// session, and looks nothing up where nobody has to.
func (s *Server) secondFirst(ctx context.Context, q store.Querier, u *model.User) (bool, error) {
	if !s.asksSecond(u) {
		return false, nil
	}
	row, err := s.store.GetSecondStep(store.Everything(ctx), q, u.ID)
	if err == nil && row.OnSince != nil {
		return false, nil
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return false, err
	}
	return s.typedHere(ctx, q, u)
}

// secondStepOf is how the second step of a user stands.
func (s *Server) secondStepOf(ctx context.Context, q store.Querier, u *model.User) (*SecondStep, error) {
	ctx = store.Everything(ctx)
	var out SecondStep
	var err error
	if out.Can, err = s.typedHere(ctx, q, u); err != nil || !out.Can {
		return &out, err
	}
	row, err := s.store.GetSecondStep(ctx, q, u.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	if err == nil && row.OnSince != nil {
		out.On, out.Since = true, row.OnSince
		out.CodesLeft, err = s.store.RecoveryCodesLeft(ctx, q, u.ID)
		return &out, err
	}
	out.Needed = s.asksSecond(u)
	return &out, nil
}

// takeSecond asks a user who has a second step for its code, and uses it up in the write that lets them in. The
// answer to a wrong one says that the password was right: whoever gets here has it.
func (s *Server) takeSecond(ctx context.Context, tx *sql.Tx, u *model.User, code string) (usedCode, error) {
	ctx = store.Everything(ctx)
	row, err := s.store.GetSecondStep(ctx, tx, u.ID)
	if errors.Is(err, store.ErrNotFound) || err == nil && row.OnSince == nil {
		return noCode, nil
	}
	if err != nil {
		return noCode, err
	}
	if strings.TrimSpace(code) == "" {
		// Neither a wrong sign-in nor one that went well: nothing is counted.
		return noCode, problem(http.StatusUnauthorized, "code_needed", "The code from your phone is needed too.")
	}
	used, err := s.checkSecond(ctx, tx, row, code)
	switch {
	case errors.Is(err, auth.ErrUsedCode):
		return noCode, problem(http.StatusUnauthorized, "code_used", "That code was used already; wait for the next one.")
	case errors.Is(err, auth.ErrWrongCode):
		return noCode, problem(http.StatusUnauthorized, "bad_code", "The code is wrong.")
	}
	return used, err
}

// checkSecond uses up a code of a second step that is on: one of the app, or a recovery code.
func (s *Server) checkSecond(ctx context.Context, tx *sql.Tx, row *store.SecondStep, code string) (usedCode, error) {
	if hash, ok := auth.RecoveryHash(code); ok {
		// Nobody guesses one of 80 bits, so it does not wait: it is what is left to the person whose password somebody else
		// has, and who sends wrong codes of the app without end.
		taken, err := s.store.TakeRecoveryCode(ctx, tx, row.UserID, hash)
		if err == nil && !taken {
			err = auth.ErrWrongCode
		}
		if err != nil {
			return noCode, err
		}
		s.forgetWrongCodes(row.UserID)
		return recoveryCode, nil
	}
	secret, err := s.vault.OpenSecond(row.UserID, row.Sealed)
	if err != nil {
		return noCode, err
	}
	err = s.countCode(row.UserID, func() error {
		step, err := auth.CheckCode(secret, code, time.Now(), row.LastStep)
		if err != nil {
			return err
		}
		taken, err := s.store.TakeStep(ctx, tx, row.UserID, step)
		if err == nil && !taken {
			// Another sign-in used it between the two.
			err = auth.ErrUsedCode
		}
		return err
	})
	if err != nil {
		return noCode, err
	}
	return appCode, nil
}

// countCode checks a code of an app. Wrong ones wait longer and longer, by user, from wherever they come.
func (s *Server) countCode(user int64, check func() error) error {
	who := strconv.FormatInt(user, 10)
	wait, undo := s.codes.Try(who, "")
	if wait > 0 {
		p := tooMany(wait)
		p.Detail = "Too many wrong codes; try again in " + itoa(p.retryAfter) + " seconds."
		return p
	}
	err := check()
	switch {
	case err == nil:
		s.codes.Succeed(who, "")
	case errors.Is(err, auth.ErrWrongCode):
		s.codes.Fail(who, "")
	default:
		// Not a guess: a code that was right before, or the database did not answer.
		undo()
	}
	return err
}

// forgetWrongCodes lets a user type a code at once again: whoever sent the wrong ones is out by now.
func (s *Server) forgetWrongCodes(user int64) { s.codes.Succeed(strconv.FormatInt(user, 10), "") }

// freshSignIn is how long after signing in somebody is taken for the one who did, and their password not asked again.
const freshSignIn = 10 * time.Minute

// itIsYou makes sure that whoever changes how an account signs in is the account's own person and not somebody at a
// browser that was left open: they signed in a moment ago, or type their password again.
func (s *Server) itIsYou(ctx context.Context, p *auth.Principal, u *model.User, password string) error {
	sess, err := s.store.GetSession(ctx, s.store.Read(), p.SessionHash)
	if err != nil {
		return s.fail(ctx, err)
	}
	if time.Since(sess.CreatedAt.Time()) < freshSignIn {
		return nil
	}
	if password == "" {
		return fieldProblem("password", "needed", "Type your password again: you signed in a while ago.")
	}
	wait, undo := s.guesses.Try(u.Username, "")
	if wait > 0 {
		return tooManyGuesses(wait)
	}
	right := false
	if u.ProviderID == nil {
		if right, err = auth.VerifyPassword(from(ctx), u.PasswordHash, password); err != nil {
			undo()
			return s.fail(ctx, err)
		}
	} else if right, err = s.knowsPassword(ctx, u, password); err != nil {
		undo()
		return err
	}
	if !right {
		if wait := s.guesses.Fail(u.Username, ""); wait > 0 {
			return tooManyGuesses(wait)
		}
		return fieldProblem("password", "wrong", "The password is wrong.")
	}
	s.guesses.Succeed(u.Username, "")
	return nil
}

// knowsPassword asks the directory that a user is of whether a password is theirs.
func (s *Server) knowsPassword(ctx context.Context, u *model.User, password string) (bool, error) {
	p, err := s.store.GetIdentityProvider(store.Everything(ctx), s.store.Read(), *u.ProviderID)
	if err != nil {
		return false, s.fail(ctx, err)
	}
	if err := outsideGate.Enter(from(ctx)); err != nil {
		return false, busy()
	}
	defer outsideGate.Leave(from(ctx))
	_, who, err := s.askDirectories(ctx, []model.IdentityProvider{*p}, u.Username, password)
	// The same name there may be somebody else's by now.
	return who != nil && who.Subject == u.Subject, err
}

// ownSecond is the user of a request that is about their own second step.
func (s *Server) ownSecond(ctx context.Context) (*auth.Principal, *model.User, error) {
	p := principal(ctx)
	// A token cannot change how its owner signs in: a leaked one must not be enough to lock them out.
	if p.Via != "session" {
		return nil, nil, problem(http.StatusForbidden, "forbidden", "Change your second step from a signed-in page, not with a token.")
	}
	u, err := s.store.GetUser(ctx, s.store.Read(), p.UserID)
	if err != nil {
		return nil, nil, s.fail(ctx, err)
	}
	here, err := s.typedHere(ctx, s.store.Read(), u)
	if err != nil {
		return nil, nil, s.fail(ctx, err)
	}
	if !here {
		return nil, nil, problem(http.StatusConflict, "from_provider", "You sign in with an identity provider, which has a second step of its own.")
	}
	return p, u, nil
}

// secondOff is the answer to a change of a second step that is not on.
func secondOff() *Problem {
	return problem(http.StatusConflict, "second_step_off", "The second step is not on.")
}

// SecondStepBegun is what goes into the app.
type SecondStepBegun struct {
	Address string `json:"address" doc:"What the picture for the app holds, an address that begins with otpauth://. It has the secret in it: it is shown once and is to go nowhere else."`
	Secret  string `json:"secret" doc:"The same secret, to type into an app that cannot read the picture."`
	Account string `json:"account" doc:"The name the app lists it under."`
}

// NewRecoveryCodes are codes to sign in with when the phone is gone.
type NewRecoveryCodes struct {
	Codes []string `json:"codes" nullable:"false" doc:"The recovery codes. Each signs in once in the place of a code of the app. They are shown now and never again: only their hashes are kept."`
}

func (s *Server) registerSecond(api huma.API) {
	type BeginInput struct {
		Body struct {
			Password string `json:"password,omitempty" maxLength:"1024" writeOnly:"true" doc:"The user's password, asked for (422, needed) when the sign-in was more than ten minutes ago."`
		}
	}
	begin := op("beginSecondStep", http.MethodPost, "/auth/second-step", viewer, "Begin to set up your second step", "Sign-in")
	begin.Description += " Gives the secret for an app on your phone that makes the codes. Nothing is asked for at sign-in until confirmSecondStep has seen a code of it."
	huma.Register(api, begin, func(ctx context.Context, in *BeginInput) (*struct{ Body SecondStepBegun }, error) {
		p, u, err := s.ownSecond(ctx)
		if err != nil {
			return nil, err
		}
		if err := s.itIsYou(ctx, p, u, in.Body.Password); err != nil {
			return nil, err
		}
		secret := auth.NewSecondSecret()
		sealed, err := s.vault.SealSecond(u.ID, secret)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		err = s.store.Write(ctx, func(tx *sql.Tx) error {
			store.Theirs(ctx)
			ok, err := s.store.BeginSecondStep(store.Everything(ctx), tx, u.ID, sealed)
			if err == nil && !ok {
				err = problem(http.StatusConflict, "second_step_on", "The second step is on already; turn it off to set it up on another phone.")
			}
			return err
		})
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		name := s.settings.String("install.name")
		return &struct{ Body SecondStepBegun }{SecondStepBegun{Address: auth.SecondAddress(secret, name, u.Username), Secret: auth.SecondText(secret), Account: name + ": " + u.Username}}, nil
	})

	type CodeInput struct {
		Body struct {
			Code string `json:"code" minLength:"1" maxLength:"100" doc:"The code that the app shows now."`
		}
	}
	confirm := op("confirmSecondStep", http.MethodPut, "/auth/second-step", viewer, "Turn on your second step with a first code", "Sign-in")
	confirm.Description += " Your other sign-ins end. API tokens go on working: they are what a program signs in with, which has no phone."
	huma.Register(api, confirm, func(ctx context.Context, in *CodeInput) (*struct{ Body NewRecoveryCodes }, error) {
		p, u, err := s.ownSecond(ctx)
		if err != nil {
			return nil, err
		}
		codes, hashes := newRecovery()
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			store.Theirs(ctx)
			all := store.Everything(ctx)
			row, err := s.store.GetSecondStep(all, tx, u.ID)
			if errors.Is(err, store.ErrNotFound) {
				return nil, problem(http.StatusConflict, "second_step_not_begun", "Begin with the picture for your app first.")
			}
			if err != nil {
				return nil, err
			}
			if row.OnSince != nil {
				return nil, problem(http.StatusConflict, "second_step_on", "The second step is on already.")
			}
			secret, err := s.vault.OpenSecond(u.ID, row.Sealed)
			if err != nil {
				return nil, err
			}
			// Counted like those of a sign-in: at a browser that was left open somebody could try them all otherwise.
			var step int64
			err = s.countCode(u.ID, func() (err error) {
				step, err = auth.CheckCode(secret, in.Body.Code, time.Now(), row.LastStep)
				return err
			})
			if errors.Is(err, auth.ErrWrongCode) || errors.Is(err, auth.ErrUsedCode) {
				if off, ok := auth.ClockOff(secret, in.Body.Code, time.Now()); ok {
					return nil, clockOff(off)
				}
				return nil, fieldProblem("code", "wrong", "The code is wrong.")
			}
			if err != nil {
				return nil, err
			}
			if err := s.store.ConfirmSecondStep(all, tx, u.ID, step, hashes); err != nil {
				return nil, err
			}
			// Whoever is signed in elsewhere got in with the password alone.
			return &edit{Action: "second_step_on", Entity: "user", ID: u.ID, Summary: u.Username}, s.store.EndSessions(ctx, tx, u.ID, p.SessionHash)
		})
		if err != nil {
			return nil, err
		}
		return &struct{ Body NewRecoveryCodes }{NewRecoveryCodes{Codes: codes}}, nil
	})

	// withCode is a change of a second step that is on, which takes a code of it.
	withCode := func(ctx context.Context, code, action string, do func(ctx context.Context, tx *sql.Tx, u *model.User) error) error {
		_, u, err := s.ownSecond(ctx)
		if err != nil {
			return err
		}
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			store.Theirs(ctx)
			all := store.Everything(ctx)
			row, err := s.store.GetSecondStep(all, tx, u.ID)
			if errors.Is(err, store.ErrNotFound) || err == nil && row.OnSince == nil {
				return nil, secondOff()
			}
			if err != nil {
				return nil, err
			}
			switch _, err := s.checkSecond(all, tx, row, code); {
			case errors.Is(err, auth.ErrUsedCode):
				return nil, fieldProblem("code", "used", "That code was used already; wait for the next one.")
			case errors.Is(err, auth.ErrWrongCode):
				return nil, fieldProblem("code", "wrong", "The code is wrong.")
			case err != nil:
				return nil, err
			}
			return &edit{Action: action, Entity: "user", ID: u.ID, Summary: u.Username}, do(all, tx, u)
		})
		return err
	}
	type OffInput struct {
		Body struct {
			Code string `json:"code" minLength:"1" maxLength:"100" doc:"The code that the app shows now, or a recovery code."`
		}
	}
	off := op("endSecondStep", http.MethodPost, "/auth/second-step/off", viewer, "Turn off your second step", "Sign-in")
	off.DefaultStatus = http.StatusNoContent
	huma.Register(api, off, func(ctx context.Context, in *OffInput) (*Empty, error) {
		return nil, withCode(ctx, in.Body.Code, "second_step_off", func(ctx context.Context, tx *sql.Tx, u *model.User) error {
			_, err := s.store.EndSecondStep(ctx, tx, u.ID)
			return err
		})
	})

	again := op("renewRecoveryCodes", http.MethodPost, "/auth/second-step/codes", viewer, "Make new recovery codes", "Sign-in")
	again.Description += " The ones before stop working."
	huma.Register(api, again, func(ctx context.Context, in *OffInput) (*struct{ Body NewRecoveryCodes }, error) {
		codes, hashes := newRecovery()
		err := withCode(ctx, in.Body.Code, "recovery_codes", func(ctx context.Context, tx *sql.Tx, u *model.User) error {
			return s.store.SetRecoveryCodes(ctx, tx, u.ID, hashes)
		})
		if err != nil {
			return nil, err
		}
		return &struct{ Body NewRecoveryCodes }{NewRecoveryCodes{Codes: codes}}, nil
	})

	reset := op("resetSecondStep", http.MethodDelete, "/users/{id}/second-step", admin, "Take a user's second step away", "Users")
	reset.DefaultStatus = http.StatusNoContent
	reset.Description += " For somebody who lost their phone and their recovery codes: they sign in with their password alone, and set it up again. Their sign-ins end." + notWithToken
	huma.Register(api, reset, func(ctx context.Context, in *struct {
		ID int64 `path:"id" minimum:"1"`
	}) (*Empty, error) {
		if err := fromSession(ctx); err != nil {
			return nil, err
		}
		// Their own takes a code: a browser that was left open must not be enough.
		if in.ID == principal(ctx).UserID {
			return nil, problem(http.StatusConflict, "self", "Turn your own second step off on your account page, with a code.")
		}
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			u, err := s.store.GetUser(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			on, err := s.store.EndSecondStep(store.Everything(ctx), tx, u.ID)
			if err != nil {
				return nil, err
			}
			if !on {
				return nil, secondOff()
			}
			return &edit{Action: "second_step_reset", Entity: "user", ID: u.ID, Summary: u.Username}, s.store.EndSessions(ctx, tx, u.ID, "")
		})
		if err == nil {
			s.forgetWrongCodes(in.ID)
		}
		return nil, err
	})
}

// newRecovery are new recovery codes and what is kept of them.
func newRecovery() (codes, hashes []string) {
	codes = auth.RecoveryCodes()
	for _, c := range codes {
		h, _ := auth.RecoveryHash(c)
		hashes = append(hashes, h)
	}
	return codes, slices.Clip(hashes)
}

// clockOff says that a code would be right at another time: the phone's clock is off, or the server's. Every code is
// wrong then, and nothing else would tell why.
func clockOff(off time.Duration) *Problem {
	way := "ahead of"
	if off < 0 {
		way = "behind"
	}
	minutes := int(math.Round(math.Abs(off.Minutes())))
	return fieldProblem("code", "clock", "The clock of your phone is about "+itoa(max(minutes, 1))+" min "+way+" the server's, so its codes are wrong here. Set both clocks by the network.")
}
