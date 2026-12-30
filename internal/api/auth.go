package api

// The errors of this file are the detail of a 401 answer: sentences people read, written as such.
//lint:file-ignore ST1005 the error text is the API's answer to people

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/sso"
	"github.com/kanggu12/dcimsum/internal/store"
)

// identify finds who a request is from: a token in Authorization, or else the session cookie.
// No credentials is nobody (nil, nil); credentials that do not hold are an error, so that a
// script with a revoked token is told so instead of being treated as nobody.
func (s *Server) identify(hctx huma.Context) (*auth.Principal, error) {
	ctx := hctx.Context()
	if h := hctx.Header("Authorization"); h != "" {
		text, ok := strings.CutPrefix(h, "Bearer ")
		if !ok {
			return nil, errors.New("Authorization takes Bearer and a dcimsum token.")
		}
		return s.tokenPrincipal(ctx, strings.TrimSpace(text))
	}
	c, err := huma.ReadCookie(hctx, SessionCookie)
	if err != nil || c.Value == "" {
		return nil, nil
	}
	p, maxAge, err := s.sessionPrincipal(ctx, c.Value)
	if maxAge > 0 {
		// The session lives on, and so must the cookie: the browser would otherwise drop it
		// on the day the sign-in was made plus its life, in the middle of being used. An
		// operation that sets the cookie itself (signing out) replaces this.
		renewed := s.cookie(ctx, c.Value, maxAge)
		hctx.AppendHeader("Set-Cookie", renewed.String())
	}
	return p, err
}

// unreadError is for a request whose sender could not be looked up. It is the server's fault and
// not a wrong sign-in: told 401, the web app signed the person out because a disk was slow.
type unreadError struct{ cause error }

func (e *unreadError) Error() string {
	return "Who is asking could not be looked up: the database did not answer."
}

func (e *unreadError) Unwrap() error { return e.cause }

// unread is an unreadError for an error of reading, and nil for "not there" or no error.
func (s *Server) unread(err error) error {
	if err == nil || errors.Is(err, store.ErrNotFound) {
		return nil
	}
	// The browser went on to another page before its answer: nobody waits for one, and nothing is
	// wrong with the server. A database that is away is logged with the answer (see fail).
	if !errors.Is(err, context.Canceled) && !store.Gone(err) {
		s.log.Error("looking up who a request is from", "error", err)
	}
	return &unreadError{err}
}

// tokenPrincipal checks a token. The answer for an unknown token and a wrong secret is the
// same, so that it does not tell which prefixes exist.
func (s *Server) tokenPrincipal(ctx context.Context, text string) (*auth.Principal, error) {
	unknown := errors.New("The token is not known; it may have been revoked or mistyped.")
	prefix, secret, err := auth.SplitToken(text)
	if err != nil {
		return nil, unknown
	}
	t, err := s.store.TokenByPrefix(ctx, s.store.Read(), prefix)
	if err := s.unread(err); err != nil {
		return nil, err
	}
	if err != nil || !auth.SameHash(t.SecretHash, auth.HashToken(secret)) {
		return nil, unknown
	}
	now := model.Now()
	if t.RevokedAt != nil {
		return nil, errors.New("The token was revoked.")
	}
	if t.ExpiresAt != nil && *t.ExpiresAt <= now {
		return nil, errors.New("The token has expired.")
	}
	u, err := s.store.GetUser(ctx, s.store.Read(), t.UserID)
	if err := s.unread(err); err != nil {
		return nil, err
	}
	if err != nil || u.Disabled {
		return nil, errors.New("The token's user is disabled.")
	}
	// The token's rights are capped by its owner's role as it is now: a token made by an admin
	// who is later made a viewer is a viewer's token from then on.
	access, role, err := s.accessOf(ctx, s.store.Read(), u, t.Scope)
	if err != nil {
		return nil, s.unread(err)
	}
	s.touchToken(ctx, t.ID)
	return &auth.Principal{UserID: u.ID, Username: u.Username, Role: role, Access: access, Via: "token", TokenID: t.ID, TokenName: t.Name}, nil
}

// accessOf is what a user may see and change, with a scope at most, and the highest role in it.
func (s *Server) accessOf(ctx context.Context, q store.Querier, u *model.User, scope string) (*store.Access, string, error) {
	// By what there is and not by what they see of it: the groups of a provider are for admins alone.
	a, err := s.store.AccessFor(store.Everything(ctx), q, u, sso.SameGroup)
	if err != nil {
		return nil, "", err
	}
	a = a.At(scope)
	role := a.Role()
	if role == "" {
		// Somebody who is given nothing yet signs in and sees nothing.
		role = viewer
	}
	return a, role, nil
}

// stillSignedIn is whether what let a request in still would: the session not ended, the token
// not revoked or expired, the user not disabled. For requests that last, the event stream.
// One who sees other places by now is to ask anew: what the request goes by is what it began with.
func (s *Server) stillSignedIn(ctx context.Context, p *auth.Principal) bool {
	role, access, err := s.roleNow(ctx, p)
	return err == nil && role != "" && access.Same(p.Access)
}

// roleNow is the role that a request which lasts would be let in with now and where it holds, empty when it would not
// be. An error is a database that did not say.
func (s *Server) roleNow(ctx context.Context, p *auth.Principal) (string, *store.Access, error) {
	q := s.store.Read()
	ctx = store.Everything(ctx)
	// What is not there any more is an answer: it was ended.
	gone := func(err error) (string, *store.Access, error) {
		if errors.Is(err, store.ErrNotFound) {
			err = nil
		}
		return "", nil, err
	}
	is := func(u *model.User, scope string) (string, *store.Access, error) {
		a, role, err := s.accessOf(ctx, q, u, scope)
		return role, a, err
	}
	u, err := s.store.GetUser(ctx, q, p.UserID)
	if err != nil || u.Disabled {
		return gone(err)
	}
	switch p.Via {
	case "session":
		sess, err := s.store.GetSession(ctx, q, p.SessionHash)
		if err != nil || !time.Now().Before(sess.CreatedAt.Time().Add(s.maxSessionAge(u))) {
			return gone(err)
		}
		// Asked for a second step meanwhile, they set it up first: a console that was open goes no further either.
		if first, err := s.secondFirst(ctx, q, u); err != nil || first {
			return "", nil, err
		}
		return is(u, admin)
	case "token":
		t, err := s.store.GetToken(ctx, q, p.TokenID)
		if err != nil || t.RevokedAt != nil || (t.ExpiresAt != nil && *t.ExpiresAt <= model.Now()) {
			return gone(err)
		}
		return is(u, t.Scope)
	}
	return "", nil, nil
}

// touchToken notes that a token was used, at most once a minute per token.
func (s *Server) touchToken(ctx context.Context, id int64) {
	s.touchMu.Lock()
	due := time.Since(s.touched[id]) > time.Minute
	if due {
		s.touched[id] = time.Now()
	}
	s.touchMu.Unlock()
	if due {
		s.store.Write(ctx, func(tx *sql.Tx) error { return s.store.TouchToken(ctx, tx, id) })
	}
}

// sessionPrincipal checks a session cookie. An expired or unknown cookie is nobody: the page
// then shows the sign-in form, which is the right answer for an old tab. When the use keeps
// the session alive, maxAge is the cookie's new life in seconds, for the browser to be told.
func (s *Server) sessionPrincipal(ctx context.Context, cookie string) (p *auth.Principal, maxAge int, err error) {
	hash := auth.HashToken(cookie)
	sess, err := s.store.GetSession(ctx, s.store.Read(), hash)
	if err != nil {
		return nil, 0, s.unread(err)
	}
	now := time.Now()
	u, err := s.store.GetUser(ctx, s.store.Read(), sess.UserID)
	if err != nil {
		return nil, 0, s.unread(err)
	}
	// However often it is used, a session ends a while after its sign-in.
	end := sess.CreatedAt.Time().Add(s.maxSessionAge(u))
	if u.Disabled || !now.Before(end) {
		return nil, 0, nil
	}
	// A session used again is kept alive; writing that at most every five minutes keeps a busy
	// page from writing on every request.
	if now.Sub(sess.LastSeenAt.Time()) > 5*time.Minute {
		expires := now.Add(s.sessionLife())
		if expires.After(end) {
			expires = end
		}
		err := s.store.Write(ctx, func(tx *sql.Tx) error {
			return s.store.TouchSession(ctx, tx, hash, model.Millis(expires.UnixMilli()))
		})
		if err == nil {
			maxAge = int(expires.Sub(now).Seconds())
		}
	}
	access, role, err := s.accessOf(ctx, s.store.Read(), u, admin)
	if err != nil {
		return nil, 0, s.unread(err)
	}
	first, err := s.secondFirst(ctx, s.store.Read(), u)
	if err != nil {
		return nil, 0, s.unread(err)
	}
	return &auth.Principal{UserID: u.ID, Username: u.Username, Role: role, Access: access, Via: "session", SessionHash: hash, CSRF: sess.CSRF, SecondFirst: first}, maxAge, nil
}

// sessionLife is how long a session lasts without use.
func (s *Server) sessionLife() time.Duration {
	return time.Duration(s.settings.Int("auth.session_days", 7)) * 24 * time.Hour
}

// maxSessionAge is the longest a session lives from its sign-in, however often it is used: a
// stolen cookie used once within each session life would otherwise live for ever. 30 days, or
// the session life when that is set longer; for a user of an identity provider a day.
func (s *Server) maxSessionAge(u *model.User) time.Duration {
	if u.ProviderID != nil {
		return knownLife
	}
	return max(30*24*time.Hour, s.sessionLife())
}

// cookie makes the session cookie. HttpOnly keeps it from scripts; SameSite=Lax keeps it from
// most requests other sites make; Secure when dcimsum is served over https: by a proxy in front
// (the public URL says https) or by dcimsum itself (--tls-cert), where there may be no public
// URL and a cookie without Secure would also go out over plain http to the same host.
func (s *Server) cookie(ctx context.Context, value string, maxAge int) http.Cookie {
	return http.Cookie{Name: SessionCookie, Value: value, Path: cmp.Or(s.base, "/"), HttpOnly: true, Secure: s.overTLS(ctx),
		SameSite: http.SameSiteLaxMode, MaxAge: maxAge}
}

// overTLS is whether people open dcimsum over https.
func (s *Server) overTLS(ctx context.Context) bool {
	u, err := url.Parse(s.cfg.PublicURL)
	return request(ctx).TLS || err == nil && u.Scheme == "https"
}

// startSession signs a user in and returns the cookie to set and the CSRF value.
func (s *Server) startSession(ctx context.Context, tx *sql.Tx, u *model.User) (http.Cookie, string, error) {
	value, csrf := auth.Random(32), auth.Random(32)
	ri, now := request(ctx), model.Now()
	life := min(s.sessionLife(), s.maxSessionAge(u))
	err := s.store.CreateSession(ctx, tx, &store.Session{
		TokenHash: auth.HashToken(value), UserID: u.ID, CSRF: csrf, CreatedAt: now, LastSeenAt: now,
		ExpiresAt: model.Millis(time.Now().Add(life).UnixMilli()), IP: ri.IP, UserAgent: truncate(ri.UserAgent, 300),
	})
	if err != nil {
		return http.Cookie{}, "", err
	}
	if err := s.store.NoteLogin(ctx, tx, u.ID); err != nil {
		return http.Cookie{}, "", err
	}
	return s.cookie(ctx, value, int(life.Seconds())), csrf, nil
}

// truncate cuts text to n bytes.
func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// Me is who is signed in.
type Me struct {
	User model.User `json:"user"`
	// Role is what the request may do: for a token, the lower of its scope and the user's role.
	Role string `json:"role" enum:"viewer,operator,admin"`
	Via  string `json:"via" enum:"session,token"`
	// CSRF is the value to send in X-CSRF-Token with every write made with the session cookie.
	CSRF      string `json:"csrf,omitempty"`
	TokenName string `json:"token_name,omitempty"`
	// CanPower says whether the request may give orders to devices' BMCs: the power.role setting
	// says from which role on.
	CanPower bool `json:"can_power"`
	// CanConsole says the same of consoles and the console.role setting.
	CanConsole bool `json:"can_console"`
	// Where is where the role holds. A page asks it whether to show a button on a thing.
	Where Where `json:"where"`
	// SecondStep is the second step of their own sign-in.
	SecondStep SecondStep `json:"second_step"`
}

// Where is where a person's roles hold.
type Where struct {
	Everywhere string    `json:"everywhere" enum:",viewer,operator,admin" doc:"The role in every place; empty for somebody who is given some places and sees nothing else."`
	Sites      []HasRole `json:"sites" nullable:"false" doc:"The sites with all their rooms."`
	Rooms      []HasRole `json:"rooms" nullable:"false" doc:"The rooms, those of the sites among them."`
	Teams      []HasRole `json:"teams" nullable:"false" doc:"The teams whose racks and devices they see."`
}

// HasRole is a role for one place or team.
type HasRole struct {
	ID   int64  `json:"id"`
	Role string `json:"role" enum:"viewer,operator"`
}

// hasRole adds a role for a place or a team to a list, in which each stands once with the highest.
func hasRole(list []HasRole, id int64, role string) []HasRole {
	for i := range list {
		if list[i].ID == id {
			if model.RoleRank(role) > model.RoleRank(list[i].Role) {
				list[i].Role = role
			}
			return list
		}
	}
	return append(list, HasRole{ID: id, Role: role})
}

// whereOf is where an access holds, each place once with the highest role in it.
func whereOf(a *store.Access) Where {
	w := Where{Everywhere: a.Everywhere, Sites: []HasRole{}, Rooms: []HasRole{}, Teams: []HasRole{}}
	add := func(list *[]HasRole, id int64, role string) { *list = hasRole(*list, id, role) }
	for _, g := range a.Grants {
		switch {
		case g.Site != 0:
			add(&w.Sites, g.Site, g.Role)
		case g.Room != 0:
			add(&w.Rooms, g.Room, g.Role)
		case g.Team != 0:
			add(&w.Teams, g.Team, g.Role)
		}
	}
	return w
}

// me is who signed in or asks, with what they may do.
func (s *Server) me(ctx context.Context, q store.Querier, u *model.User, p *auth.Principal) (*Me, error) {
	one := []model.User{*u}
	if err := s.store.FillUsers(store.Everything(ctx), q, sso.SameGroup, one); err != nil {
		return nil, err
	}
	where := whereOf(p.Access)
	for _, site := range where.Sites {
		// A page knows the room of a rack and of a device, and not the site.
		rooms, err := s.store.RoomIDsOf(store.Everything(ctx), q, site.ID)
		if err != nil {
			return nil, err
		}
		for _, id := range rooms {
			where.Rooms = hasRole(where.Rooms, id, site.Role)
		}
	}
	second, err := s.secondStepOf(ctx, q, u)
	if err != nil {
		return nil, err
	}
	return &Me{SecondStep: *second, User: one[0], Role: p.Role, Via: p.Via, CSRF: p.CSRF, TokenName: p.TokenName,
		CanPower: s.roleCanPower(p.Role), CanConsole: s.roleCanConsole(p.Role), Where: where}, nil
}

// signedIn is the principal of somebody whose session begins.
func (s *Server) signedIn(ctx context.Context, tx *sql.Tx, u *model.User, csrf string) (*auth.Principal, error) {
	a, role, err := s.accessOf(ctx, tx, u, admin)
	return &auth.Principal{UserID: u.ID, Username: u.Username, Role: role, Access: a, Via: "session", CSRF: csrf}, err
}

// LoginInput is a username and password.
type LoginInput struct {
	Body struct {
		Username string `json:"username" minLength:"1" maxLength:"100"`
		Password string `json:"password" minLength:"1" maxLength:"1024"`
		Code     string `json:"code,omitempty" maxLength:"100" doc:"The code from the user's phone, or one of their recovery codes, for a user who has a second step. Left out for such a user, the answer to a right password is 401 with the code code_needed."`
	}
}

// SessionOutput sets the session cookie and says who signed in.
type SessionOutput struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
	Body      Me
}

// TokenWithText is a new token and, once only, its text.
type TokenWithText struct {
	Token model.Token `json:"token"`
	// Text is the token itself. It is shown now and never again: only a hash is kept.
	Text string `json:"text"`
}

func (s *Server) registerAuth(api huma.API) {
	huma.Register(api, op("login", http.MethodPost, "/auth/login", public, "Sign in", "Sign-in"),
		func(ctx context.Context, in *LoginInput) (_ *SessionOutput, err error) {
			ip := request(ctx).IP
			name := in.Body.Username
			// Whichever way it is refused below, the log hears of it.
			defer func() {
				var p *Problem
				if errors.As(err, &p) && slices.Contains([]string{"bad_login", "bad_code", "code_used", "too_many_attempts", "busy"}, p.Code) {
					s.refusals.add(name, ip, p.Code)
				}
			}()
			// Counted as a wrong one from here on, so that those sent at the same moment count too.
			wait, undo := s.limiter.Try(name, ip)
			if wait > 0 {
				return nil, tooMany(wait)
			}
			u, err := s.store.UserByName(ctx, s.store.Read(), name)
			right := false
			if err != nil || u.ProviderID != nil {
				// A name with a password here is that user's, whoever has the same one elsewhere.
				// Any other may be in a directory.
				out, asked, derr := s.signInElsewhere(ctx, name, in.Body.Password, in.Body.Code)
				if derr != nil {
					// Not looked at, or known there and not let in here: not a wrong password.
					undo()
					return nil, derr
				}
				if out != nil {
					s.limiter.Succeed(name, ip)
					return out, nil
				}
				// With nobody to ask, an unknown name costs as much time as a wrong password, so
				// that timing does not tell which names exist.
				if !asked {
					if berr := auth.VerifyNobody(from(ctx), in.Body.Password); berr != nil {
						// Not looked at, so not a wrong one.
						undo()
						return nil, busy()
					}
				}
			} else {
				var berr error
				if right, berr = auth.VerifyPassword(from(ctx), u.PasswordHash, in.Body.Password); berr != nil {
					undo()
					return nil, busy()
				}
			}
			if !right || u.Disabled {
				if wait := s.limiter.Fail(name, ip); wait > 0 {
					return nil, tooMany(wait)
				}
				return nil, problem(http.StatusUnauthorized, "bad_login", "The username or password is wrong, or the account is disabled.")
			}
			var out SessionOutput
			var used usedCode
			err = s.store.Write(ctx, func(tx *sql.Tx) error {
				// Checking a password takes a moment. An account whose password was changed in it,
				// or that was disabled, has had its sessions ended: one made now with the old
				// password would outlive that.
				cur, err := s.store.UserByName(ctx, tx, name)
				if errors.Is(err, store.ErrNotFound) || err == nil && (cur.ID != u.ID || cur.Disabled || cur.PasswordHash != u.PasswordHash) {
					return problem(http.StatusUnauthorized, "bad_login", "The username or password is wrong, or the account is disabled.")
				}
				if err != nil {
					return err
				}
				u = cur
				if used, err = s.takeSecond(ctx, tx, u, in.Body.Code); err != nil {
					return err
				}
				c, csrf, err := s.startSession(ctx, tx, u)
				if err != nil {
					return err
				}
				p, err := s.signedIn(ctx, tx, u, csrf)
				if err != nil {
					return err
				}
				me, err := s.me(ctx, tx, u, p)
				if err != nil {
					return err
				}
				out.SetCookie, out.Body = c, *me
				// A sign-in is in the audit log, by whom and from where, in the same write as the
				// session. Failed ones go to the server log only: anyone can send them, and the
				// database is not where a flood of them should go.
				who := context.WithValue(ctx, principalKey, p)
				return s.audit(who, tx, &edit{Action: "login", Entity: "user", ID: u.ID, Summary: u.Username, After: used.after()})
			})
			if err != nil {
				// The password was right. What was wrong is the code, which has a count of its own, or nothing of theirs;
				// that is no reason to forget the wrong passwords before it either.
				undo()
				return nil, s.fail(ctx, err)
			}
			s.limiter.Succeed(name, ip)
			s.audited()
			return &out, nil
		})

	type LogoutOutput struct {
		SetCookie http.Cookie `header:"Set-Cookie"`
	}
	logout := op("logout", http.MethodPost, "/auth/logout", viewer, "Sign out", "Sign-in")
	logout.DefaultStatus = http.StatusNoContent
	huma.Register(api, logout, func(ctx context.Context, _ *struct{}) (*LogoutOutput, error) {
		p := principal(ctx)
		if p.Via != "session" {
			return nil, problem(http.StatusBadRequest, "bad_request", "A token is not signed in; revoke it to stop it working.")
		}
		err := s.store.Write(ctx, func(tx *sql.Tx) error {
			if err := s.store.DeleteSession(ctx, tx, p.SessionHash); err != nil {
				return err
			}
			return s.audit(ctx, tx, &edit{Action: "logout", Entity: "user", ID: p.UserID, Summary: p.Username})
		})
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		s.audited()
		return &LogoutOutput{SetCookie: s.cookie(ctx, "", -1)}, nil
	})

	huma.Register(api, op("getMe", http.MethodGet, "/auth/me", viewer, "Who is signed in", "Sign-in"),
		func(ctx context.Context, _ *struct{}) (*One[Me], error) {
			p := principal(ctx)
			u, err := s.store.GetUser(ctx, s.store.Read(), p.UserID)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			me, err := s.me(ctx, s.store.Read(), u, p)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &One[Me]{ETag: etag(u.Version), Body: me}, nil
		})

	type PasswordInput struct {
		Body struct {
			Current string `json:"current" minLength:"1" maxLength:"1024"`
			New     string `json:"new" minLength:"1" maxLength:"1024"`
		}
	}
	pw := op("changePassword", http.MethodPut, "/auth/password", viewer, "Change your password", "Sign-in")
	pw.DefaultStatus = http.StatusNoContent
	pw.Description += " Ends your other sign-ins and revokes your API tokens, the command line's included."
	huma.Register(api, pw, func(ctx context.Context, in *PasswordInput) (*Empty, error) {
		p := principal(ctx)
		// A token cannot change its owner's password: a leaked token must not be enough to take
		// the account.
		if p.Via != "session" {
			return nil, problem(http.StatusForbidden, "forbidden", "Change a password from a signed-in page, not with a token.")
		}
		if err := auth.CheckPassword(in.Body.New); err != nil {
			return nil, fieldProblem("new", "weak", err.Error())
		}
		u, err := s.store.GetUser(ctx, s.store.Read(), p.UserID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		if u.ProviderID != nil {
			return nil, knownElsewhere()
		}
		// Wrong current passwords wait as wrong sign-ins do, counted by user whatever the
		// session or address they come from.
		wait, undo := s.guesses.Try(u.Username, "")
		if wait > 0 {
			return nil, tooManyGuesses(wait)
		}
		right, err := auth.VerifyPassword(from(ctx), u.PasswordHash, in.Body.Current)
		if err != nil {
			// The check could not run, so nothing was guessed.
			undo()
			return nil, s.fail(ctx, err)
		}
		if !right {
			if wait := s.guesses.Fail(u.Username, ""); wait > 0 {
				return nil, tooManyGuesses(wait)
			}
			return nil, fieldProblem("current", "wrong", "The current password is wrong.")
		}
		s.guesses.Succeed(u.Username, "")
		hash, err := auth.HashPassword(from(ctx), in.Body.New)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			// Other sessions of the user end and their tokens are revoked: whoever knew the old
			// password is out, with any token they made with it.
			return &edit{Action: "password", Entity: "user", ID: u.ID, Summary: u.Username}, s.store.SetPassword(ctx, tx, u.ID, hash, p.SessionHash)
		})
		if err == nil {
			s.forgetWrongCodes(p.UserID)
		}
		return nil, err
	})

	type PrefsInput struct {
		IfMatch string `header:"If-Match" doc:"The version of the user, as getMe's ETag. Required."`
		Body    struct {
			DisplayName string `json:"display_name" maxLength:"100"`
			Locale      string `json:"locale" enum:",en,ko"`
			Theme       string `json:"theme" enum:",light,dark"`
		}
	}
	huma.Register(api, op("updatePrefs", http.MethodPut, "/auth/prefs", viewer, "Change your name, language and theme", "Sign-in"),
		func(ctx context.Context, in *PrefsInput) (*One[model.User], error) {
			version, err := ifMatch(in.IfMatch)
			if err != nil {
				return nil, err
			}
			p := principal(ctx)
			var out *model.User
			_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
				before, err := s.store.GetUser(ctx, store.Seen(tx), p.UserID)
				if err != nil {
					return nil, err
				}
				prefs := &store.UserPrefs{DisplayName: in.Body.DisplayName, Locale: in.Body.Locale, Theme: in.Body.Theme}
				// The name of a provider's user is the provider's.
				if before.ProviderID != nil {
					prefs.DisplayName = before.DisplayName
				}
				if err := s.store.UpdatePrefs(ctx, tx, p.UserID, version, prefs); err != nil {
					return nil, err
				}
				// Their own places have their names, whatever else they see of them.
				if out, err = s.user(store.Everything(ctx), tx, p.UserID); err != nil {
					return nil, err
				}
				return &edit{Action: "prefs", Entity: "user", ID: p.UserID, Summary: out.Username, Before: before, After: out}, nil
			})
			if err != nil {
				return nil, err
			}
			return &One[model.User]{ETag: etag(out.Version), Body: out}, nil
		})

	// Tokens

	type TokensInput struct {
		All bool `query:"all" doc:"Every user's tokens; for admins."`
	}
	huma.Register(api, op("listTokens", http.MethodGet, "/tokens", viewer, "List API tokens", "Tokens"),
		func(ctx context.Context, in *TokensInput) (*List[model.Token], error) {
			p := principal(ctx)
			uid := p.UserID
			if in.All {
				if !p.Can(admin) {
					return nil, problem(http.StatusForbidden, "forbidden", "Only admins see every user's tokens.")
				}
				uid = 0
			}
			ts, err := s.store.ListTokens(ctx, s.store.Read(), uid)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return page(ts), nil
		})

	type NewTokenInput struct {
		Body struct {
			Name  string `json:"name" minLength:"1" maxLength:"100"`
			Scope string `json:"scope" enum:"viewer,operator,admin" doc:"What the token may do; at most your own role."`
			// ExpiresDays is how long the token works; 0 for no end.
			ExpiresDays int64 `json:"expires_days,omitempty" minimum:"0" maximum:"3650"`
		}
	}
	nt := op("createToken", http.MethodPost, "/tokens", viewer, "Make an API token", "Tokens")
	nt.DefaultStatus = http.StatusCreated
	huma.Register(api, nt, func(ctx context.Context, in *NewTokenInput) (*struct{ Body TokenWithText }, error) {
		p := principal(ctx)
		// Tokens are made from a signed-in page: a token that makes tokens would turn one leak
		// into many.
		if p.Via != "session" {
			return nil, problem(http.StatusForbidden, "forbidden", "Make tokens from a signed-in page, not with a token.")
		}
		if model.RoleRank(in.Body.Scope) > model.RoleRank(p.Role) {
			return nil, fieldProblem("scope", "too_high", "A token cannot do more than its maker: your role is "+p.Role+".")
		}
		text, prefix, hash := auth.NewToken()
		t := &model.Token{UserID: p.UserID, Name: in.Body.Name, Prefix: prefix, SecretHash: hash, Scope: in.Body.Scope, CreatedAt: model.Now()}
		if in.Body.ExpiresDays > 0 {
			e := model.Millis(time.Now().Add(time.Duration(in.Body.ExpiresDays) * 24 * time.Hour).UnixMilli())
			t.ExpiresAt = &e
		}
		var out *model.Token
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			id, err := s.store.CreateToken(ctx, tx, t)
			if err != nil {
				return nil, err
			}
			if out, err = s.store.GetToken(ctx, store.Seen(tx), id); err != nil {
				return nil, err
			}
			return &edit{Action: "create", Entity: "token", ID: id, Summary: out.Name, After: out}, nil
		})
		if err != nil {
			return nil, err
		}
		return &struct{ Body TokenWithText }{Body: TokenWithText{Token: *out, Text: text}}, nil
	})

	rt := op("revokeToken", http.MethodDelete, "/tokens/{id}", viewer, "Revoke an API token", "Tokens")
	rt.DefaultStatus = http.StatusNoContent
	huma.Register(api, rt, func(ctx context.Context, in *IDInput) (*Empty, error) {
		p := principal(ctx)
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			t, err := s.store.GetToken(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			// Someone else's token is not found, so that ids do not tell what exists; an admin
			// may revoke any.
			if t.UserID != p.UserID && !p.Can(admin) {
				return nil, store.ErrNotFound
			}
			if err := s.store.RevokeToken(ctx, tx, in.ID); err != nil {
				return nil, err
			}
			return &edit{Action: "revoke", Entity: "token", ID: in.ID, Summary: t.Name, Before: t}, nil
		})
		return nil, err
	})

	s.registerSecond(api)
	s.registerUsers(api)
}

// from is the address a request came from, for the share it has of the password checks.
func from(ctx context.Context) auth.Address { return auth.Address(request(ctx).IP) }

// tooMany is the answer to a sign-in tried too soon after failures.
func tooMany(wait time.Duration) *Problem {
	secs := int(wait.Seconds() + 0.999)
	p := problem(http.StatusTooManyRequests, "too_many_attempts", "Too many failed sign-ins; try again in "+itoa(secs)+" seconds.")
	p.retryAfter = secs
	return p
}

// tooManyGuesses is the answer to a current password tried too soon after wrong ones.
func tooManyGuesses(wait time.Duration) *Problem {
	p := tooMany(wait)
	p.Detail = "Too many wrong current passwords; try again in " + itoa(p.retryAfter) + " seconds."
	return p
}

// busy is the answer when too many password checks wait: the request was not looked at, and
// can be sent again in a moment.
func busy() *Problem {
	p := problem(http.StatusServiceUnavailable, "busy", "The server is checking too many passwords at once; try again in a moment.")
	p.retryAfter = 1
	return p
}

// fieldProblem is a 422 about one field.
func fieldProblem(field, code, msg string) *Problem {
	p := problem(http.StatusUnprocessableEntity, code, msg)
	p.Fields = []FieldProblem{{Field: field, Code: code, Message: msg}}
	return p
}
