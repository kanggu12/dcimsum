package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"database/sql"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/sso/ssotest"
)

// phone is an app that makes codes: written here by the standard, and not taken from the server's own.
type phone struct{ secret []byte }

func phoneOf(t *testing.T, address string) phone {
	t.Helper()
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	b, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(u.Query().Get("secret"))
	if err != nil || len(b) == 0 {
		t.Fatalf("%q: %v", address, err)
	}
	return phone{b}
}

// code is what the app shows some time from now.
func (p phone) code(later time.Duration) string {
	h := hmac.New(sha1.New, p.secret)
	binary.Write(h, binary.BigEndian, uint64(time.Now().Add(later).Unix()/30))
	s := h.Sum(nil)
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(s[s[19]&15:])&0x7fffffff%1000000)
}

// sqlRun changes the database behind the server's back, to have time go by.
func sqlRun(t *testing.T, e *env, statement string) {
	t.Helper()
	if err := e.st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(statement)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// anew forgets which code was the last, as if half a minute had gone by.
func anew(t *testing.T, e *env) {
	t.Helper()
	sqlRun(t, e, "UPDATE second_steps SET last_step = 0")
}

// turnOn sets up a second step for whoever is signed in, and gives the app and the recovery codes.
func turnOn(t *testing.T, e *env, c *client) (phone, []string) {
	t.Helper()
	p := phoneOf(t, c.do("POST", "/auth/second-step", map[string]any{}).want(t, 200).body["address"].(string))
	var codes []string
	for _, v := range c.do("PUT", "/auth/second-step", map[string]any{"code": p.code(0)}).want(t, 200).body["codes"].([]any) {
		codes = append(codes, v.(string))
	}
	anew(t, e)
	return p, codes
}

// second is what the page of whoever is signed in is told.
func second(t *testing.T, c *client) map[string]any {
	t.Helper()
	return c.do("GET", "/auth/me", nil).want(t, 200).body["second_step"].(map[string]any)
}

func signIn(e *env, name, password, code string) reply {
	return e.client().do("POST", "/auth/login", map[string]any{"username": name, "password": password, "code": code})
}

func TestSecondStep(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	const pw = "a long password"
	ann := e.user(a, "ann", "operator")
	if s := second(t, ann); s["can"] != true || s["on"] != false || s["needed"] != false {
		t.Fatalf("%v", s)
	}
	elsewhere := e.client()
	elsewhere.do("POST", "/auth/login", map[string]any{"username": "ann", "password": pw}).want(t, 200)
	token := e.tokenOf(ann, "operator")

	// Nothing is asked for while it is being set up, and a wrong first code does not turn it on.
	begun := ann.do("POST", "/auth/second-step", map[string]any{}).want(t, 200)
	app := phoneOf(t, begun.body["address"].(string))
	if !strings.Contains(begun.body["address"].(string), "issuer=Lab") || strings.ReplaceAll(begun.body["secret"].(string), " ", "") != base32.StdEncoding.EncodeToString(app.secret) {
		t.Errorf("%s", begun.raw)
	}
	signIn(e, "ann", pw, "").want(t, 200)
	ann.do("PUT", "/auth/second-step", map[string]any{"code": "000000x"}).want(t, 422, "wrong")
	// A phone whose clock is off is told so, as all of its codes are wrong.
	if r := ann.do("PUT", "/auth/second-step", map[string]any{"code": app.code(5 * time.Minute)}).want(t, 422, "clock"); !strings.Contains(string(r.raw), "about 5 min ahead") {
		t.Errorf("%s", r.raw)
	}
	r := ann.do("PUT", "/auth/second-step", map[string]any{"code": app.code(0)}).want(t, 200)
	codes := r.body["codes"].([]any)
	if s := second(t, ann); s["on"] != true || s["since"] == nil || s["codes_left"] != float64(10) || len(codes) != 10 {
		t.Fatalf("%v, %d codes", s, len(codes))
	}
	// Whoever is signed in elsewhere got in with the password alone. A program goes on.
	elsewhere.do("GET", "/auth/me", nil).want(t, 401)
	token.do("GET", "/auth/me", nil).want(t, 200)
	if u := userNamed(t, a, "ann"); u["second_step"] != true {
		t.Errorf("the list of users: %v", u)
	}

	// The code of setting it up is used. The password alone, or with a wrong code, does not let in.
	signIn(e, "ann", pw, app.code(0)).want(t, 401, "code_used")
	signIn(e, "ann", pw, "").want(t, 401, "code_needed")
	signIn(e, "ann", pw, "123").want(t, 401, "bad_code")
	// A code with a wrong password says nothing about either.
	signIn(e, "ann", "wrong password", app.code(0)).want(t, 401, "bad_login")
	anew(t, e)
	signIn(e, "ann", pw, app.code(0)).want(t, 200)
	// Seen over a shoulder, it is no good any more.
	signIn(e, "ann", pw, app.code(0)).want(t, 401, "code_used")

	// A recovery code signs in once, however it is typed.
	first := codes[0].(string)
	signIn(e, "ann", pw, strings.ToUpper(strings.ReplaceAll(first, "-", ""))).want(t, 200)
	signIn(e, "ann", pw, first).want(t, 401, "bad_code")
	if s := second(t, ann); s["codes_left"] != float64(9) {
		t.Errorf("%v", s)
	}
	// Which it was is in the log.
	log := a.do("GET", "/audit?limit=20", nil).want(t, 200)
	last := a.do("GET", fmt.Sprintf("/audit/%v", log.body["items"].([]any)[0].(map[string]any)["id"]), nil).want(t, 200)
	if !strings.Contains(string(last.raw), `"second_step":"recovery"`) || !strings.Contains(string(log.raw), "user.second_step_on") {
		t.Errorf("%s\n%s", last.raw, log.raw)
	}

	// Begun again while it is on, it would be somebody else's phone by one request.
	ann.do("POST", "/auth/second-step", map[string]any{}).want(t, 409, "second_step_on")
	// New recovery codes and turning it off take a code.
	anew(t, e)
	ann.do("POST", "/auth/second-step/codes", map[string]any{"code": "000"}).want(t, 422, "wrong")
	fresh := ann.do("POST", "/auth/second-step/codes", map[string]any{"code": app.code(0)}).want(t, 200).body["codes"].([]any)
	signIn(e, "ann", pw, codes[1].(string)).want(t, 401, "bad_code")
	ann.do("POST", "/auth/second-step/off", map[string]any{"code": app.code(0)}).want(t, 422, "used")
	ann.do("POST", "/auth/second-step/off", map[string]any{"code": fresh[3]}).want(t, 204)
	ann.do("POST", "/auth/second-step/off", map[string]any{"code": fresh[4]}).want(t, 409, "second_step_off")
	signIn(e, "ann", pw, "").want(t, 200)
	// With a token none of it can be changed.
	token.do("POST", "/auth/second-step", map[string]any{}).want(t, 403, "forbidden")
	token.do("POST", "/auth/second-step/off", map[string]any{"code": "123456"}).want(t, 403, "forbidden")
}

// userNamed is a user as the list of users has them.
func userNamed(t *testing.T, a *client, name string) map[string]any {
	t.Helper()
	for _, v := range a.do("GET", "/users", nil).want(t, 200).body["items"].([]any) {
		if u := v.(map[string]any); u["username"] == name {
			return u
		}
	}
	t.Fatalf("no user %s", name)
	return nil
}

// Codes are guessed by whoever has the password: they wait by the user, from wherever they come, and the password's own
// limit is not touched by it.
func TestSecondStepGuesses(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	const pw = "a long password"
	ann := e.user(a, "ann", "viewer")
	app, recovery := turnOn(t, e, ann)
	for range 2 {
		signIn(e, "ann", pw, "000").want(t, 401, "bad_code")
	}
	// Asked for a code, nothing is counted, however often.
	for range 5 {
		signIn(e, "ann", pw, "").want(t, 401, "code_needed")
	}
	signIn(e, "ann", pw, "000").want(t, 401, "bad_code")
	r := signIn(e, "ann", pw, app.code(0)).want(t, 429, "too_many_attempts")
	if r.header.Get("Retry-After") == "" {
		t.Error("no Retry-After")
	}
	// A recovery code still lets her in: nobody guesses one, and whoever knows her password and sends wrong codes would keep
	// her out otherwise.
	signIn(e, "ann", pw, recovery[0]).want(t, 200)
	signIn(e, "ann", pw, "aaaa-aaaa-aaaa-aaaa").want(t, 401, "bad_code")
	signIn(e, "ann", pw, app.code(30*time.Second)).want(t, 200)
	// And a new password is one that nobody has guessed at yet.
	for range 3 {
		signIn(e, "ann", pw, "000").want(t, 401, "bad_code")
	}
	const other = "another long password"
	a.do("PUT", fmt.Sprintf("/users/%v/password", userNamed(t, a, "ann")["id"]), map[string]any{"password": other}).want(t, 204)
	signIn(e, "ann", other, "000").want(t, 401, "bad_code")
	// The limit is hers and nobody else's.
	bob := e.user(a, "bob", "viewer")
	turnOn(t, e, bob)
	signIn(e, "bob", pw, "").want(t, 401, "code_needed")
	// Wrong passwords before a right one are not forgotten when the code is missing: whoever has found the password
	// would otherwise have free tries at the next one.
	e2 := newEnv(t)
	b := e2.setup()
	turnOn(t, e2, e2.user(b, "ann", "viewer"))
	for range 2 {
		signIn(e2, "ann", "wrong password", "").want(t, 401, "bad_login")
	}
	signIn(e2, "ann", pw, "").want(t, 401, "code_needed")
	signIn(e2, "ann", "wrong password", "").want(t, 429, "too_many_attempts")
}

// The first code is counted like the others: at a browser that was left open with a set-up begun, somebody could try all of
// them.
func TestSecondStepGuessesAtTheStart(t *testing.T) {
	e := newEnv(t)
	ann := e.user(e.setup(), "ann", "viewer")
	app := phoneOf(t, ann.do("POST", "/auth/second-step", map[string]any{}).want(t, 200).body["address"].(string))
	for range 3 {
		ann.do("PUT", "/auth/second-step", map[string]any{"code": "000"}).want(t, 422, "wrong")
	}
	ann.do("PUT", "/auth/second-step", map[string]any{"code": app.code(0)}).want(t, 429, "too_many_attempts")
}

// An admin takes it away from somebody whose phone is gone, but not from themself.
func TestSecondStepReset(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	ann := e.user(a, "ann", "viewer")
	turnOn(t, e, ann)
	at := fmt.Sprintf("/users/%v/second-step", userNamed(t, a, "ann")["id"])
	ann.do("DELETE", at, nil).want(t, 403)
	e.tokenOf(a, "admin").do("DELETE", at, nil).want(t, 403, "forbidden")
	a.do("DELETE", at, nil).want(t, 204)
	a.do("DELETE", at, nil).want(t, 409, "second_step_off")
	ann.do("GET", "/auth/me", nil).want(t, 401)
	signIn(e, "ann", "a long password", "").want(t, 200)
	turnOn(t, e, a)
	a.do("DELETE", fmt.Sprintf("/users/%v/second-step", userNamed(t, a, "admin")["id"]), nil).want(t, 409, "self")
}

// Where the settings ask for it, somebody without one does that first and nothing else.
func TestSecondStepAskedFor(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	ann := e.user(a, "ann", "viewer")
	token := e.tokenOf(ann, "viewer")
	set := func(c *client, v string) reply {
		return c.do("PUT", "/settings", map[string]any{"values": map[string]any{"auth.second_step": v}}, "If-Match", c.do("GET", "/settings", nil).header.Get("ETag"))
	}
	set(a, "admins").want(t, 200)
	ann.do("GET", "/devices", nil).want(t, 200)
	// The admin who asked for it is the first who has to.
	a.do("GET", "/devices", nil).want(t, 403, "second_step_needed")
	a.do("GET", "/users", nil).want(t, 403, "second_step_needed")
	if s := second(t, a); s["needed"] != true {
		t.Fatalf("%v", s)
	}
	turnOn(t, e, a)
	a.do("GET", "/devices", nil).want(t, 200)
	set(a, "everyone").want(t, 200)
	ann.do("GET", "/devices", nil).want(t, 403, "second_step_needed")
	// What was open goes no further either: a console and the stream ask from time to time.
	if role := roleNowOf(t, e, "ann"); role != "" {
		t.Errorf("a request that lasts goes on as %q", role)
	}
	// Every operation is held back, but those it takes to get on.
	open := map[string]bool{}
	for path, item := range e.srv.API().OpenAPI().Paths {
		if item.Get == nil || strings.Contains(path, "{") || item.Get.Metadata["role"] == public || path == "/events" {
			continue
		}
		if r := ann.do("GET", path, nil); r.body["code"] != "second_step_needed" {
			open[path] = true
		}
	}
	if len(open) != 1 || !open["/auth/me"] {
		t.Errorf("open before the second step: %v", open)
	}
	ann.do("POST", "/tokens", map[string]any{"name": "x", "scope": "viewer"}).want(t, 403, "second_step_needed")
	// A program that signs in with a token goes on.
	token.do("GET", "/devices", nil).want(t, 200)
	// A language can be chosen, and one can leave.
	ann.do("PUT", "/auth/prefs", map[string]any{"display_name": "Ann", "locale": "ko", "theme": ""}, "If-Match", ann.do("GET", "/auth/me", nil).header.Get("ETag")).want(t, 200)
	turnOn(t, e, ann)
	ann.do("GET", "/devices", nil).want(t, 200)
	bob := e.user(a, "bob", "viewer")
	bob.do("POST", "/auth/logout", nil).want(t, 204)
}

// roleNowOf is the role that a request of somebody's only session, which lasts, has by now.
func roleNowOf(t *testing.T, e *env, name string) string {
	t.Helper()
	p := &auth.Principal{Via: "session"}
	if err := e.st.Read().QueryRow("SELECT s.user_id, s.token_hash FROM sessions s JOIN users u ON u.id = s.user_id WHERE u.username = ?", name).Scan(&p.UserID, &p.SessionHash); err != nil {
		t.Fatal(err)
	}
	role, _, err := e.srv.roleNow(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	return role
}

// Who signed in a while ago types their password again.
func TestSecondStepAsksWhoYouAre(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	ann := e.user(a, "ann", "viewer")
	sqlRun(t, e, "UPDATE sessions SET created_at = created_at - 660000")
	ann.do("POST", "/auth/second-step", map[string]any{}).want(t, 422, "needed")
	ann.do("POST", "/auth/second-step", map[string]any{"password": "wrong"}).want(t, 422, "wrong")
	ann.do("POST", "/auth/second-step", map[string]any{"password": "a long password"}).want(t, 200)
}

// A directory's people type their password here too, and have a second step here. What the directory says of them is
// written down only once they are let in.
func TestSecondStepOfADirectory(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.AllowThisHost = true
	a := e.setup()
	const people = "ou=people,dc=example,dc=com"
	d := ssotest.NewDirectory(t, ssotest.Entry{DN: "cn=reader,dc=example,dc=com", Password: "reader-pw"},
		ssotest.Entry{DN: "uid=kim," + people, Password: "kim-pw", Attrs: map[string][]string{"uid": {"kim"}, "entryUUID": {"id-kim"}, "displayName": {"KIM"}}})
	a.do("POST", "/identity-providers", map[string]any{"name": "Office", "kind": "ldap", "enabled": true, "servers": []string{d.Address}, "security": "none",
		"bind_dn": "cn=reader,dc=example,dc=com", "base_dn": people, "default_role": "viewer", "secret": "reader-pw"}).want(t, 201)
	kim := e.client()
	kim.csrf = kim.do("POST", "/auth/login", map[string]any{"username": "kim", "password": "kim-pw"}).want(t, 200).body["csrf"].(string)
	sqlRun(t, e, "UPDATE sessions SET created_at = created_at - 660000")
	kim.do("POST", "/auth/second-step", map[string]any{"password": "wrong"}).want(t, 422, "wrong")
	app := phoneOf(t, kim.do("POST", "/auth/second-step", map[string]any{"password": "kim-pw"}).want(t, 200).body["address"].(string))
	kim.do("PUT", "/auth/second-step", map[string]any{"code": app.code(0)}).want(t, 200)
	anew(t, e)
	signIn(e, "kim", "kim-pw", "").want(t, 401, "code_needed")
	signIn(e, "kim", "kim-pw", "12").want(t, 401, "bad_code")
	signIn(e, "kim", "wrong", app.code(0)).want(t, 401, "bad_login")
	signIn(e, "kim", "kim-pw", app.code(0)).want(t, 200)
}
