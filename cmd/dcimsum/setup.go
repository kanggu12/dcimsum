package main

// The first run from a terminal, for a server with no browser at hand. It makes the requests the
// pages at /setup make, in the same steps: the first admin, then the installation's name and time
// zone, then how it starts. The server keeps the step it is at, so a run that was cut short goes
// on where it stopped, here or in a browser.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	iofs "io/fs"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"
	"golang.org/x/term"

	"github.com/kanggu12/dcimsum/internal/app"
	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/service"
	"github.com/kanggu12/dcimsum/internal/settings"
	"github.com/kanggu12/dcimsum/internal/shell"
)

// errStopped ends a setup that was left before its questions were answered.
var errStopped = errors.New("stopped; nothing was changed")

// setupCmd sets a new server up.
func setupCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum setup", flag.ContinueOnError)
	fs.SetOutput(stderr)
	server := fs.String("server", config.LocalServer, "the server's address")
	var data string
	dataFlag(fs, &data)
	code := fs.String("code", "", "the setup code the server printed (default: the one it keeps in its data folder)")
	name := fs.String("name", "dcimsum", "the name of the installation, shown at the top of every page")
	zone := fs.String("timezone", machineZone(os.Getenv("TZ"), "/etc/localtime", "/etc/timezone"), "the time zone of the installation, like Asia/Seoul")
	admin := fs.String("admin", "admin", "the user name of the first admin")
	example := fs.Bool("example", false, "start with the example data center instead of empty")
	fromStdin := fs.Bool("password-stdin", false, "read the admin's password, one line, from standard input, and ask nothing")
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	given := map[string]bool{"data": os.Getenv("DCIMSUM_DATA") != ""}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	// A flag's value is checked as an answer is, before anything is made with it.
	if err := errors.Join(flagError("--name", checkName(*name)), flagError("--timezone", checkZone(*zone)), flagError("--admin", checkUsername(*admin))); err != nil {
		return err
	}

	c, err := newAPIClient(*server, "")
	if err != nil {
		return err
	}
	address := strings.TrimSuffix(c.base, "/api/v1")
	var state struct {
		Step string `json:"step"`
	}
	if _, err := c.do(http.MethodGet, "/setup", nil, &state); err != nil {
		return notAnswering(address, err)
	}
	if state.Step == "done" {
		return fmt.Errorf("dcimsum at %s is set up already: sign in there, or with dcimsum login %s", address, address)
	}

	// Questions are for a person at a terminal. In a script the flags say it all.
	var ask *questions
	if f, ok := stdin.(*os.File); ok && !*fromStdin && term.IsTerminal(int(f.Fd())) {
		ask = &questions{ctx: context.Background(), tty: f, in: bufio.NewReader(f), out: stderr}
	} else if !*fromStdin {
		return errors.New("setup asks its questions on a terminal. In a script, give the password with --password-stdin and the rest as flags (dcimsum setup -h)")
	}

	// The code comes first: without it the answers would be for nothing.
	codeFile := ""
	if state.Step == "admin" && *code == "" {
		if *code, codeFile, err = findCode(data, given["data"], args); err != nil {
			return err
		}
		if *code == "" && ask == nil {
			return fmt.Errorf("there is no setup code in %s: give the server's data folder with --data, or the code it printed when it started with --code", data)
		}
	}
	var password string
	if ask != nil {
		fmt.Fprintf(stderr, "This sets up dcimsum at %s. Enter takes what is in brackets.\n\n", address)
		if state.Step == "admin" && *code == "" {
			fmt.Fprintln(stderr, "The server printed a setup code when it started, and keeps it in setup-code in its data folder.")
			if *code, err = ask.line("Setup code", "", notEmpty); err != nil {
				return err
			}
		}
		if state.Step != "start" && !given["name"] {
			if *name, err = ask.line("Name of this installation", *name, checkName); err != nil {
				return err
			}
		}
		if state.Step != "start" && !given["timezone"] {
			if *zone, err = ask.line("Time zone", *zone, checkZone); err != nil {
				return err
			}
		}
		if state.Step != "admin" {
			fmt.Fprintln(stderr, "The first admin was made before. Signed in as that admin, the setup goes on.")
		}
		if !given["admin"] {
			if *admin, err = ask.line("User name of the admin", *admin, checkUsername); err != nil {
				return err
			}
		}
		if state.Step == "admin" {
			password, err = ask.newPassword()
		} else {
			password, err = ask.read("Password: ", true)
		}
		if err != nil {
			return err
		}
		if !given["example"] {
			if *example, err = ask.yes("Start with the example data center to look around in?"); err != nil {
				return err
			}
		}
		fmt.Fprintln(stderr)
	} else {
		line, err := bufio.NewReader(stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		password = strings.TrimRight(line, "\r\n")
		if state.Step == "admin" {
			if err := auth.CheckPassword(password); err != nil {
				return err
			}
		}
	}

	var me struct {
		CSRF string `json:"csrf"`
	}
	if state.Step == "admin" {
		for {
			_, err := c.do(http.MethodPost, "/setup/admin", map[string]string{"code": *code, "username": *admin, "password": password}, &me)
			if err == nil {
				break
			}
			if !isAboutCode(err) {
				return err
			}
			where := "That is not the server's setup code."
			if codeFile != "" {
				where = fmt.Sprintf("The setup code in %s is not this server's.", codeFile)
			}
			where += " The right one was printed when the server started, and is in setup-code in its data folder."
			if ask == nil {
				return errors.New(where + " Give it with --code, or the folder with --data")
			}
			fmt.Fprintln(stderr, where)
			codeFile = ""
			if *code, err = ask.line("Setup code", "", notEmpty); err != nil {
				return err
			}
		}
		fmt.Fprintf(stdout, "Made the admin %s.\n", *admin)
		state.Step = "install"
	} else if _, err := c.do(http.MethodPost, "/auth/login", map[string]string{"username": *admin, "password": password}, &me); err != nil {
		return fmt.Errorf("the first admin was made before, and signing in as %s did not work: %w", *admin, err)
	}
	c.csrf = me.CSRF
	// The session was only for this.
	defer c.do(http.MethodPost, "/auth/logout", nil, nil)
	// From here on the admin is there, and a second run signs in.
	cutShort := func(err error) error {
		return fmt.Errorf("%w\nThe admin %s is made. Run dcimsum setup again, or open %s, and it goes on from there", err, *admin, address)
	}
	if state.Step == "install" {
		if _, err := c.do(http.MethodPut, "/setup/install", map[string]string{"name": *name, "timezone": *zone}, nil); err != nil {
			return cutShort(err)
		}
		fmt.Fprintf(stdout, "Named it %s, with times in %s.\n", *name, *zone)
	}
	start := "empty"
	if *example {
		start = "example"
	}
	if _, err := c.do(http.MethodPost, "/setup/finish", map[string]string{"start": start}, nil); err != nil {
		return cutShort(err)
	}
	if *example {
		fmt.Fprintln(stdout, "Loaded the example data center. "+shell.Tint(stdout, "dcimsum remove-example")+" takes it out again.")
	}
	fmt.Fprintf(stdout, "\ndcimsum is set up. Open it and sign in as %s:\n\n", *admin)
	for _, a := range whereToOpen(c, address) {
		fmt.Fprintf(stdout, "    %s\n", a)
	}
	fmt.Fprintf(stdout, "\nOr go on in a terminal:\n\n    %s\n\n", shell.Tint(stdout, shell.Line("dcimsum", "login", address, "--user", *admin)))
	return nil
}

// flagError says which flag a value that does not do was given with.
func flagError(name string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", name, err)
}

// notEmpty, checkName, checkZone and checkUsername are the server's own checks, made here as well so
// that an answer is asked for again at once, and not when all are given.
func notEmpty(s string) error {
	if s == "" {
		return errors.New("it cannot be empty")
	}
	return nil
}

func checkName(s string) error {
	if strings.TrimSpace(s) == "" {
		return errors.New("the name cannot be empty")
	}
	if utf8.RuneCountInString(s) > 200 {
		return errors.New("the name has at most 200 characters")
	}
	return nil
}

func checkZone(s string) error {
	b, err := json.Marshal(s)
	if err == nil {
		_, err = settings.Check("install.timezone", b)
	}
	return err
}

var usernames = regexp.MustCompile(`^[A-Za-z0-9._@-]+$`)

func checkUsername(s string) error {
	if len(s) > 100 || !usernames.MatchString(s) {
		return errors.New("a user name has letters, digits and . _ @ - only, up to 100 of them")
	}
	return nil
}

// isAboutCode is whether the server refused the setup code, and not something else.
func isAboutCode(err error) bool {
	var p *apiError
	if !errors.As(err, &p) {
		return false
	}
	for _, f := range p.Fields {
		if f.Field == "code" {
			return true
		}
	}
	return false
}

// notAnswering says what to do about an address at which no dcimsum answers.
func notAnswering(address string, err error) error {
	var p *apiError
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return fmt.Errorf("no dcimsum serves at %s: start it with dcimsum serve, or give its address with --server", address)
	// What Go's server says to a request without TLS at a port with it.
	case errors.As(err, &p) && p.Status == http.StatusBadRequest && strings.HasPrefix(address, "http://"):
		return fmt.Errorf("the server at %s takes https only: give its https address, with the name its certificate is for, with --server", address)
	}
	if errors.As(err, &p) && p.Code == "maintenance" {
		return fmt.Errorf("the dcimsum at %s waits for a command that is at work on its database: try again when that is done", address)
	}
	var syntax *json.SyntaxError
	if errors.As(err, &p) || errors.As(err, &syntax) {
		return fmt.Errorf("what answers at %s is not dcimsum (%w): give its address with --server", address, err)
	}
	return err
}

// findCode reads the setup code a server left on this machine, and says in which file it was: in
// the data folder, and when none was named, in the service's. Both are "" when there is none. args
// are the command's own, for the line that runs it as root.
func findCode(data string, named bool, args []string) (code, file string, err error) {
	dirs := []string{data}
	if !named && data != service.DataDir {
		dirs = append(dirs, service.DataDir)
	}
	for _, dir := range dirs {
		code, err := app.SetupCode(dir)
		if errors.Is(err, iofs.ErrPermission) {
			exe, xerr := os.Executable()
			if xerr != nil {
				exe = "dcimsum"
			}
			return "", "", fmt.Errorf("the setup code is in %s, which is closed to this user. As root it is:\n\n    %s\n\nor give the code with --code",
				dir, shell.Line(append([]string{"sudo", exe, "setup"}, args...)...))
		}
		if err != nil || code != "" {
			return code, filepath.Join(dir, "setup-code"), err
		}
	}
	return "", "", nil
}

// machineZone is the name of this machine's time zone, for an answer that is right most of the
// time: from TZ, from the file that /etc/localtime is a link to, or from Debian's /etc/timezone.
// It is UTC when none names one.
func machineZone(tz, localtime, timezone string) string {
	names := []string{strings.TrimPrefix(tz, ":")}
	if to, err := os.Readlink(localtime); err == nil {
		_, name, _ := strings.Cut(to, "zoneinfo/")
		names = append(names, name)
	}
	if b, err := os.ReadFile(timezone); err == nil {
		names = append(names, strings.TrimSpace(string(b)))
	}
	for _, n := range names {
		if n != "" && checkZone(n) == nil {
			return n
		}
	}
	return "UTC"
}

// whereToOpen is the addresses to open a server at that was set up from here: its public address
// when it has one, and for a server of this machine the machine's own that it answers at.
func whereToOpen(c *apiClient, address string) []string {
	var info struct {
		PublicURL string `json:"public_url"`
	}
	if _, err := c.do(http.MethodGet, "/info", nil, &info); err == nil && info.PublicURL != "" {
		return []string{visible(info.PublicURL)}
	}
	u, err := url.Parse(address)
	if err != nil {
		return []string{address}
	}
	a, err := netip.ParseAddr(u.Hostname())
	if u.Hostname() != "localhost" && (err != nil || !a.IsLoopback()) {
		return []string{address}
	}
	at := func(host string) string { return u.Scheme + "://" + net.JoinHostPort(host, u.Port()) }
	out := []string{at("localhost")}
	// Nobody outside a container's host reaches the container's own addresses.
	if u.Port() == "" || app.InContainer() {
		return out
	}
	for _, a := range app.MachineAddresses() {
		// Only those the server listens on: one started for 127.0.0.1 alone is not there.
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(a.String(), u.Port()), time.Second)
		if err != nil {
			continue
		}
		conn.Close()
		out = append(out, at(a.String()))
	}
	return out
}

// questions asks a person at a terminal.
type questions struct {
	// ctx ends the questions from outside.
	ctx context.Context
	tty *os.File
	in  *bufio.Reader
	// out is standard error, so that standard output has only what was done.
	out io.Writer
}

// read asks a question and waits for the answer, or for Ctrl-C. The answer is read on the side, since
// a read of the terminal does not end by itself. Between questions Ctrl-C ends the program as it
// does any.
func (q *questions) read(prompt string, hidden bool) (string, error) {
	ctx, stop := signal.NotifyContext(q.ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	if hidden {
		// Before the question is there, so that an answer pasted at once is not shown either.
		show, err := hide(int(q.tty.Fd()))
		if err != nil {
			return "", err
		}
		// Stopped here as well: the terminal would go on not showing what is typed.
		defer show()
	}
	fmt.Fprint(q.out, prompt)
	type answer struct {
		text string
		err  error
	}
	got := make(chan answer, 1)
	go func() {
		text, err := q.in.ReadString('\n')
		got <- answer{strings.TrimRight(text, "\r\n"), err}
	}()
	select {
	case a := <-got:
		// Ctrl-D at the start of a line; after some words it is the end of them.
		ended := errors.Is(a.err, io.EOF)
		// The end of the line the person typed is not shown when the rest is not.
		if hidden || ended {
			fmt.Fprintln(q.out)
		}
		if ended && a.text == "" {
			return "", errStopped
		}
		if ended {
			a.err = nil
		}
		return a.text, a.err
	case <-ctx.Done():
		fmt.Fprintln(q.out)
		return "", errStopped
	}
}

// hide has a terminal take a line without showing it, and gives back what undoes that.
func hide(fd int) (show func(), err error) {
	was, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return nil, err
	}
	now := *was
	now.Lflag &^= unix.ECHO
	// A whole line at a time, ended by Enter, with Ctrl-C a signal, however the terminal was left.
	now.Lflag |= unix.ICANON | unix.ISIG
	now.Iflag |= unix.ICRNL
	return func() { unix.IoctlSetTermios(fd, unix.TCSETS, was) }, unix.IoctlSetTermios(fd, unix.TCSETS, &now)
}

// line asks for a line until it passes a check. An empty answer is def.
func (q *questions) line(prompt, def string, check func(string) error) (string, error) {
	if def != "" {
		prompt += " [" + def + "]"
	}
	for {
		text, err := q.read(prompt+": ", false)
		if err != nil {
			return "", err
		}
		if text = strings.TrimSpace(text); text == "" {
			text = def
		}
		if err := check(text); err != nil {
			fmt.Fprintf(q.out, "  %v\n", err)
			continue
		}
		return text, nil
	}
}

// yes asks for a yes or a no, which an empty answer is.
func (q *questions) yes(prompt string) (bool, error) {
	text, err := q.line(prompt+" y/n", "n", func(s string) error {
		switch strings.ToLower(s) {
		case "y", "yes", "n", "no":
			return nil
		}
		return errors.New("y or n")
	})
	return strings.HasPrefix(strings.ToLower(text), "y"), err
}

// newPassword asks for a new password until one does and is typed the same twice.
func (q *questions) newPassword() (string, error) {
	for {
		a, err := q.read("Password (at least 10 characters, not shown): ", true)
		if err != nil {
			return "", err
		}
		if err := auth.CheckPassword(a); err != nil {
			fmt.Fprintf(q.out, "  %v\n", err)
			continue
		}
		b, err := q.read("The same again: ", true)
		if err != nil {
			return "", err
		}
		if a != b {
			fmt.Fprintln(q.out, "  the two differ")
			continue
		}
		return a, nil
	}
}
