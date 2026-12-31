package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"golang.org/x/term"

	"github.com/kanggu12/dcimsum/internal/api"
	"github.com/kanggu12/dcimsum/internal/app"
	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// newServer is a dcimsum on this machine that nobody has set up, as "dcimsum serve" runs it, with
// the address and the data folder it has.
func newServer(t *testing.T, publicURL string) (address, data string) {
	t.Helper()
	// The port of a listener that is let go again: the server's own :0 would be known to it alone.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listen := ln.Addr().String()
	ln.Close()
	data = t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- app.Run(ctx, &config.Config{Data: data, DatabaseURL: storetest.URL(t, filepath.Join(data, "dcimsum.db")), Listen: listen, PublicURL: publicURL, NoCollect: true}, slog.New(slog.DiscardHandler), io.Discard)
	}()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	address = "http://" + listen
	// A second on a machine that has nothing else to do, and close to twenty where every core is wanted three times over.
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
		res, err := http.Get(address + "/api/v1/health")
		if err == nil {
			res.Body.Close()
			return address, data
		}
		if time.Now().After(deadline) {
			t.Fatalf("the server did not start: %v", err)
		}
	}
}

// infoOf is what a server says about itself to anyone.
func infoOf(t *testing.T, address string) (info struct {
	Name      string `json:"name"`
	Timezone  string `json:"timezone"`
	SetupDone bool   `json:"setup_done"`
}) {
	t.Helper()
	res, err := http.Get(address + "/api/v1/info")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if err := json.NewDecoder(res.Body).Decode(&info); err != nil {
		t.Fatal(err)
	}
	return info
}

const pw = "correct horse battery\n"

// A script sets a server up with one command, and a second run says that it is done.
func TestSetupInAScript(t *testing.T) {
	ownConfig(t)
	// An https address in front makes the server mark its cookie for https; asked over http on its own
	// machine, the steps after the first went without it and were refused.
	address, data := newServer(t, "https://dcim.example.com")
	out, errs, code := cli(t, pw, "setup", "--server", address, "--data", data, "--password-stdin", "--name", "Server room", "--timezone", "Asia/Seoul", "--admin", "ann")
	if code != 0 || errs != "" {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	for _, want := range []string{"Made the admin ann.\n", "Named it Server room, with times in Asia/Seoul.\n", "sign in as ann:\n\n    https://dcim.example.com\n", "    dcimsum login " + address + " --user ann\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if i := infoOf(t, address); !i.SetupDone || i.Name != "Server room" || i.Timezone != "Asia/Seoul" {
		t.Errorf("%+v", i)
	}
	// The sign-in it names works, here where the cookie is for https as well.
	if out, errs, code := cli(t, pw, "login", address, "--user", "ann"); code != 0 {
		t.Fatalf("login: %d %s %s", code, out, errs)
	}
	if out, errs, code := cli(t, "", "devices"); code != 0 {
		t.Errorf("signed in, a command is refused: %d %s %s", code, out, errs)
	}
	out, errs, code = cli(t, pw, "setup", "--server", address, "--data", data, "--password-stdin")
	if code != 1 || !strings.Contains(errs, "is set up already: sign in there") || out != "" {
		t.Errorf("a second run: %d %s %s", code, out, errs)
	}
}

// The example is asked for by a flag or an answer, and is not there otherwise. A stand-in for the
// server tells what it was asked for, since loading the example takes a real one its time.
func TestSetupStartsWithTheExampleWhenAsked(t *testing.T) {
	var start string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/setup/finish" {
			var b struct {
				Start string `json:"start"`
			}
			json.NewDecoder(r.Body).Decode(&b)
			start = b.Start
		}
		io.WriteString(w, `{"step":"admin","csrf":"x"}`)
	}))
	defer server.Close()
	setup := []string{"setup", "--server", server.URL, "--code", "x", "--password-stdin"}
	if out, errs, code := cli(t, pw, setup...); code != 0 || start != "empty" || strings.Contains(out, "example") {
		t.Errorf("without: %q, %d %s %s", start, code, out, errs)
	}
	if out, errs, code := cli(t, pw, append(setup, "--example")...); code != 0 || start != "example" || !strings.Contains(out, "Loaded the example data center.") {
		t.Errorf("with: %q, %d %s %s", start, code, out, errs)
	}
	for answer, want := range map[string]bool{"\n": false, "n\n": false, "Yes\n": true, "maybe\ny\n": true} {
		q := &questions{ctx: context.Background(), in: bufio.NewReader(strings.NewReader(answer)), out: io.Discard}
		if got, err := q.yes("?"); got != want || err != nil {
			t.Errorf("%q is %v (%v)", answer, got, err)
		}
	}
}

// What is wrong is said in words about it, and nothing is made.
func TestSetupRefusals(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_DATA", "")
	address, data := newServer(t, "")
	elsewhere := t.TempDir()
	stale := t.TempDir()
	if err := os.WriteFile(filepath.Join(stale, "setup-code"), []byte("aaaa-bbbb-cccc-dddd-eeee\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tls := httptest.NewUnstartedServer(http.NotFoundHandler())
	// Asked without TLS on purpose, which it would say in the test's output.
	tls.Config.ErrorLog = log.New(io.Discard, "", 0)
	tls.StartTLS()
	defer tls.Close()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "<html>") }))
	defer other.Close()
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	for _, c := range []struct {
		name, stdin, want string
		args              []string
	}{
		{"no password in a script", "", "give the password with --password-stdin", []string{"--server", address, "--data", data}},
		{"a short password", "short\n", "a password has 10 to", []string{"--server", address, "--data", data, "--password-stdin"}},
		{"a zone there is none of", pw, `--timezone: "Mars/Base" is not a time zone`, []string{"--server", address, "--data", data, "--password-stdin", "--timezone", "Mars/Base"}},
		{"a name with a space", pw, "--admin: a user name has letters", []string{"--server", address, "--data", data, "--password-stdin", "--admin", "ann lee"}},
		{"an empty name", pw, "--name: the name cannot be empty", []string{"--server", address, "--data", data, "--password-stdin", "--name", ""}},
		{"a wrong code", pw, "That is not the server's setup code.", []string{"--server", address, "--code", "aaaa-bbbb", "--password-stdin"}},
		{"the code of another server", pw, "The setup code in " + stale + "/setup-code is not this server's.", []string{"--server", address, "--data", stale, "--password-stdin"}},
		{"no code", pw, "there is no setup code in " + elsewhere, []string{"--server", address, "--data", elsewhere, "--password-stdin"}},
		{"no server", pw, "no dcimsum serves at " + gone.URL + ": start it with dcimsum serve", []string{"--server", gone.URL, "--password-stdin"}},
		{"a server with https only", pw, "takes https only", []string{"--server", strings.Replace(tls.URL, "https:", "http:", 1), "--password-stdin"}},
		{"something else", pw, "is not dcimsum", []string{"--server", other.URL, "--password-stdin"}},
		{"no address", pw, "is not a server address", []string{"--server", "dcim", "--password-stdin"}},
	} {
		out, errs, code := cli(t, c.stdin, append([]string{"setup"}, c.args...)...)
		if code != 1 || !strings.Contains(errs, c.want) || out != "" {
			t.Errorf("%s: %d %q %q, want %q", c.name, code, errs, out, c.want)
		}
	}
	// Nothing came of any of them: the code is still there to be used.
	if code, err := app.SetupCode(data); err != nil || code == "" || infoOf(t, address).SetupDone {
		t.Errorf("after the refusals: %q, %v", code, err)
	}
}

// A code in a folder that this user may not read is asked for with the command that may.
func TestSetupCodeOfAnotherUser(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "setup-code"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	if _, err := os.ReadFile(filepath.Join(dir, "setup-code")); err == nil {
		t.Skip("this user may read everything")
	}
	_, _, err := findCode(dir, true, []string{"--name", "Server room"})
	if err == nil || !strings.Contains(err.Error(), "    sudo ") || !strings.Contains(err.Error(), " setup --name 'Server room'\n") {
		t.Errorf("%v", err)
	}
}

// A setup that stopped after the admin was made, in a browser or here, goes on from there.
func TestSetupGoesOn(t *testing.T) {
	ownConfig(t)
	address, data := newServer(t, "")
	setupCode, err := app.SetupCode(data)
	if err != nil {
		t.Fatal(err)
	}
	c, err := newAPIClient(address, "")
	if err != nil {
		t.Fatal(err)
	}
	var me struct {
		CSRF string `json:"csrf"`
	}
	if _, err := c.do("POST", "/setup/admin", map[string]string{"code": setupCode, "username": "ann", "password": strings.TrimSpace(pw)}, &me); err != nil {
		t.Fatal(err)
	}
	if out, errs, code := cli(t, "another password\n", "setup", "--server", address, "--password-stdin", "--admin", "ann"); code != 1 || !strings.Contains(errs, "signing in as ann did not work") {
		t.Fatalf("with another password: %d %s %s", code, out, errs)
	}
	out, errs, code := cli(t, pw, "setup", "--server", address, "--password-stdin", "--admin", "ann", "--name", "Lab")
	if code != 0 || strings.Contains(out, "Made the admin") || !strings.Contains(out, "Named it Lab") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if i := infoOf(t, address); !i.SetupDone || i.Name != "Lab" {
		t.Errorf("%+v", i)
	}
}

// screen is what a terminal shows, read while it is written.
type screen struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (s *screen) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.Write(b)
}

func (s *screen) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.String()
}

// terminal is a terminal for a command, and the end of it that a person is at.
func terminal(t *testing.T) (tty, person *os.File, shows *screen) {
	t.Helper()
	person, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skip("no terminals here: ", err)
	}
	fd := int(person.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	if tty, err = os.OpenFile("/dev/pts/"+strconv.Itoa(n), os.O_RDWR|unix.O_NOCTTY, 0); err != nil {
		t.Fatal(err)
	}
	shows = &screen{}
	go io.Copy(shows, person)
	t.Cleanup(func() { tty.Close(); person.Close() })
	return tty, person, shows
}

// waitFor waits for words on the screen, after those it was waited for before.
func waitFor(t *testing.T, shows *screen, seen *int, words string) {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(5 * time.Millisecond) {
		text := shows.String()
		if i := strings.Index(text[*seen:], words); i >= 0 {
			*seen += i + len(words)
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no %q on the screen:\n%s", words, text)
		}
	}
}

// At a terminal it asks, takes an empty answer for what is in brackets, asks again for an answer that
// does not do, and shows no password.
func TestSetupAtATerminal(t *testing.T) {
	ownConfig(t)
	address, data := newServer(t, "")
	setupCode, err := app.SetupCode(data)
	if err != nil {
		t.Fatal(err)
	}
	tty, person, shows := terminal(t)
	var out bytes.Buffer
	done := make(chan int, 1)
	// The code of another server, so that it is asked for at the end once more.
	go func() {
		done <- run([]string{"setup", "--server", address, "--code", "aaaa-bbbb-cccc-dddd-eeee"}, tty, &out, tty)
	}()
	seen := 0
	see := func(words string) { t.Helper(); waitFor(t, shows, &seen, words) }
	ask := func(question, answer string) {
		t.Helper()
		see(question)
		if _, err := person.WriteString(answer + "\n"); err != nil {
			t.Fatal(err)
		}
	}
	ask("Name of this installation [dcimsum]: ", "Server room")
	ask("Time zone [", "Mars/Base")
	see("is not a time zone")
	ask("Time zone [", "Asia/Seoul")
	ask("User name of the admin [admin]: ", "")
	ask("Password (at least 10 characters, not shown): ", "short")
	see("a password has 10 to")
	ask("Password (", "correct horse battery")
	ask("The same again: ", "correct horse staple")
	see("the two differ")
	ask("Password (", "correct horse battery")
	ask("The same again: ", "correct horse battery")
	ask("Start with the example data center to look around in? y/n [n]: ", "maybe")
	see("y or n")
	ask("y/n [n]: ", "")
	see("That is not the server's setup code.")
	ask("Setup code: ", setupCode)
	if code := <-done; code != 0 {
		t.Fatalf("it ended with %d: %s", code, shows.String())
	}
	if i := infoOf(t, address); !i.SetupDone || i.Name != "Server room" || i.Timezone != "Asia/Seoul" {
		t.Errorf("%+v", i)
	}
	if !strings.Contains(out.String(), "Made the admin admin.") || strings.Contains(out.String(), "Loaded the example") {
		t.Errorf("%s", out.String())
	}
	if strings.Contains(shows.String(), "horse") || strings.Contains(shows.String(), "short") {
		t.Errorf("a password was shown:\n%s", shows.String())
	}
}

// Ctrl-C at a password changes nothing, and gives the terminal back as it was: it goes on showing
// what is typed.
func TestSetupStopped(t *testing.T) {
	tty, _, shows := terminal(t)
	before, err := term.GetState(int(tty.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	q := &questions{ctx: ctx, tty: tty, in: bufio.NewReader(tty), out: tty}
	done := make(chan error, 1)
	go func() {
		_, err := q.newPassword()
		done <- err
	}()
	// Once the terminal no longer shows what is typed, the question is being asked.
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(5 * time.Millisecond) {
		if now, err := term.GetState(int(tty.Fd())); err == nil && *now != *before {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no password was asked for: %s", shows.String())
		}
	}
	stop()
	if err := <-done; err != errStopped {
		t.Errorf("%v", err)
	}
	if after, err := term.GetState(int(tty.Fd())); err != nil || *after != *before {
		t.Errorf("the terminal is not as it was (%v)", err)
	}
}

// The machine's own time zone is the one to start from, wherever the system keeps its name.
func TestMachineZone(t *testing.T) {
	dir := t.TempDir()
	link := func(name, to string) string {
		p := filepath.Join(dir, name)
		if err := os.Symlink(to, p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	file := filepath.Join(dir, "timezone")
	if err := os.WriteFile(file, []byte("Europe/Paris\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	seoul, none := link("a", "/usr/share/zoneinfo/Asia/Seoul"), filepath.Join(dir, "none")
	for _, c := range []struct{ tz, localtime, timezone, want string }{
		{"", seoul, file, "Asia/Seoul"},
		{"", link("b", "../usr/share/zoneinfo/Etc/UTC"), none, "Etc/UTC"},
		{":America/New_York", seoul, file, "America/New_York"},
		{"KST-9", seoul, file, "Asia/Seoul"},
		{"", none, file, "Europe/Paris"},
		{"", link("c", "/etc/local"), none, "UTC"},
		{"", none, none, "UTC"},
	} {
		if got := machineZone(c.tz, c.localtime, c.timezone); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
}

// The checks made here are the server's, whose API description says what it takes.
func TestSetupChecksAreTheServers(t *testing.T) {
	b, err := api.Describe()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]struct {
					Pattern   string `json:"pattern"`
					MaxLength int    `json:"maxLength"`
				} `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	user := doc.Components.Schemas["AdminInputBody"].Properties["username"]
	name := doc.Components.Schemas["InstallInputBody"].Properties["name"]
	if user.Pattern != usernames.String() || user.MaxLength == 0 || name.MaxLength == 0 {
		t.Fatalf("%+v, %+v", user, name)
	}
	if checkUsername(strings.Repeat("a", user.MaxLength)) != nil || checkUsername(strings.Repeat("a", user.MaxLength+1)) == nil {
		t.Errorf("the user name's length is not the server's %d", user.MaxLength)
	}
	if checkName(strings.Repeat("실", name.MaxLength)) != nil || checkName(strings.Repeat("실", name.MaxLength+1)) == nil {
		t.Errorf("the name's length is not the server's %d", name.MaxLength)
	}
}
