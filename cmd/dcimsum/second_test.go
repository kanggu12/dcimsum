package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"io"
	"regexp"
	"strings"
	"testing"
	"time"
)

// typist is somebody at a terminal: each line is made up when it is asked for, from what was printed before it.
type typist struct {
	lines []func() string
	rest  []byte
}

func (p *typist) Read(b []byte) (int, error) {
	if len(p.rest) == 0 {
		if len(p.lines) == 0 {
			return 0, io.EOF
		}
		p.rest = []byte(p.lines[0]() + "\n")
		p.lines = p.lines[1:]
	}
	n := copy(b, p.rest)
	p.rest = p.rest[n:]
	return n, nil
}

func types(s string) func() string { return func() string { return s } }

// codeFor is the code of a secret as it was printed, a number of half minutes from now.
func codeFor(t *testing.T, secret string, later int64) string {
	t.Helper()
	key, err := base32.StdEncoding.DecodeString(strings.ReplaceAll(secret, " ", ""))
	if err != nil {
		t.Fatalf("%q: %v", secret, err)
	}
	h := hmac.New(sha1.New, key)
	binary.Write(h, binary.BigEndian, uint64(time.Now().Unix()/30+later))
	s := h.Sum(nil)
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(s[s[19]&15:])&0x7fffffff%1000000)
}

// The second step from a terminal alone: turned on, asked for at login, new recovery codes, turned off.
func TestSecondStepCommands(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	url := server(t)
	const pw = "correct horse battery"
	var secret string
	var out, errs bytes.Buffer
	printed := regexp.MustCompile(`Or type this into it:  ([A-Z2-7 ]+)`)
	code := run([]string{"second-step", "on", "--user", "admin", "--server", url}, &typist{lines: []func() string{
		types(pw),
		types("000000x"),
		func() string {
			m := printed.FindStringSubmatch(out.String())
			if m == nil {
				t.Fatalf("no secret in %q", out.String())
			}
			secret = m[1]
			return codeFor(t, secret, 0)
		},
	}}, &out, &errs)
	if code != 0 || !strings.Contains(out.String(), "The second step is on.") || !strings.Contains(errs.String(), "The code is wrong.") {
		t.Fatalf("%d\n%s\n%s", code, out.String(), errs.String())
	}
	recovery := regexp.MustCompile(`[0-9a-z]{4}(-[0-9a-z]{4}){3}`).FindAllString(out.String(), -1)
	if len(recovery) != 10 {
		t.Fatalf("%d recovery codes in %s", len(recovery), out.String())
	}

	// login asks for the code, and takes it as a flag.
	if o, e, code := cli(t, pw+"\n", "login", "--user", "admin", url); code == 0 || !strings.Contains(e, "Code from your phone") {
		t.Fatalf("without a code: %d %q %q", code, o, e)
	}
	if o, e, code := cli(t, pw+"\n"+codeFor(t, secret, 1)+"\n", "login", "--user", "admin", url); code != 0 || !strings.Contains(o, "Signed in as admin") {
		t.Fatalf("with a code: %d %q %q", code, o, e)
	}
	if _, e, code := cli(t, pw+"\n", "login", "--user", "admin", "--code", "123", url); code == 0 || !strings.Contains(e, "The code is wrong.") {
		t.Fatalf("with a wrong code: %d %q", code, e)
	}
	if o, e, code := cli(t, pw+"\n", "login", "--user", "admin", "--code", recovery[0], url); code != 0 {
		t.Fatalf("with a recovery code: %d %q %q", code, o, e)
	}
	// The address is that of the saved sign-in.
	o, e, code := cli(t, pw+"\n"+recovery[1]+"\n"+recovery[2]+"\n", "second-step", "codes", "--user", "admin")
	if code != 0 || strings.Contains(o, recovery[3]) {
		t.Fatalf("codes: %d %q %q", code, o, e)
	}
	fresh := regexp.MustCompile(`[0-9a-z]{4}(-[0-9a-z]{4}){3}`).FindAllString(o, -1)
	if o, e, code := cli(t, pw+"\n"+fresh[0]+"\n"+fresh[1]+"\n", "second-step", "off", "--user", "admin"); code != 0 || !strings.Contains(o, "is off") {
		t.Fatalf("off: %d %q %q", code, o, e)
	}
	if _, e, code := cli(t, pw+"\n", "second-step", "off", "--user", "admin"); code == 0 || !strings.Contains(e, "not on") {
		t.Fatalf("off again: %d %q", code, e)
	}
	if _, e, code := cli(t, "", "second-step", "maybe"); code == 0 || !strings.Contains(e, "on, codes or off") {
		t.Fatalf("%d %q", code, e)
	}
}

// Where the server asks for a second step, login sets one up before it makes its token.
func TestLoginSetsUpTheSecondStep(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	url := server(t)
	const pw = "correct horse battery"
	if _, e, code := cli(t, pw+"\n", "login", "--user", "admin", url); code != 0 {
		t.Fatal(e)
	}
	c, err := loadClient()
	if err != nil {
		t.Fatal(err)
	}
	var now struct {
		Version int64 `json:"version"`
	}
	if _, err := c.do("GET", "/settings", nil, &now); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ask("PUT", "/settings", now.Version, map[string]any{"values": map[string]any{"auth.second_step": "everyone"}}, nil); err != nil {
		t.Fatal(err)
	}
	// The token there is goes on working: a program has no phone.
	if _, e, code := cli(t, "", "racks"); code != 0 {
		t.Fatal(e)
	}
	var out, errs bytes.Buffer
	code := run([]string{"login", "--user", "admin", url}, &typist{lines: []func() string{types(pw), func() string {
		return codeFor(t, regexp.MustCompile(`Or type this into it:  ([A-Z2-7 ]+)`).FindStringSubmatch(out.String())[1], 0)
	}}}, &out, &errs)
	if code != 0 || !strings.Contains(out.String(), "The second step is on.") || !strings.Contains(out.String(), "Signed in as admin") {
		t.Fatalf("%d\n%s\n%s", code, out.String(), errs.String())
	}
}
