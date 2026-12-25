// Package servicetest is a machine with systemd for tests: a folder that has its files, and
// commands that do to the folder what the system's would do, as far as installing a service shows.
package servicetest

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/service"
)

// Machine is the machine. What a test sets on it changes how its commands answer.
type Machine struct {
	*service.System
	// Said is what the steps printed, and Ran every command that changes something, as a line.
	Said strings.Builder
	Ran  []string
	// Users and Groups are the accounts there are.
	Users, Groups map[string]bool
	// Systemd is the version, and Journal what the service logged.
	Systemd, Journal string
	// Fails makes the command whose line starts with it fail, with the words it maps to.
	Fails map[string]string
	// Dies is whether a started server ends at once, Mute whether it runs and does not answer, and
	// Waiting whether it waits.
	Dies, Mute, Waiting bool
	// Taken are the addresses another program listens on.
	Taken map[string]error
	// Asked is the URL whose health was asked for last.
	Asked string

	t testing.TB
	// enabled and state are of the server, and gateway of the gateway's service, which may be there beside it.
	enabled bool
	state   string
	gateway struct {
		enabled bool
		state   string
	}
}

// pid is the process the server gets.
const pid = "4242"

// New is a machine with systemd and nothing of dcimsum's, changed by root.
func New(t testing.TB) *Machine {
	t.Helper()
	m := &Machine{t: t, Systemd: "255", Users: map[string]bool{}, Groups: map[string]bool{}, Fails: map[string]string{}, Taken: map[string]error{}, state: "inactive"}
	m.gateway.state = "inactive"
	m.System = &service.System{Root: t.TempDir(), UID: 0, Run: m.run, Wait: 300 * time.Millisecond, Every: 10 * time.Millisecond, Out: &m.Said,
		Free: func(addr string) error { return m.Taken[addr] },
		Answers: func(url string) error {
			m.Asked = url
			if m.Mute {
				return errors.New("no answer")
			}
			if m.Waiting {
				return service.ErrWaiting
			}
			return nil
		}}
	for _, dir := range []string{"/run/systemd/system", "/etc/systemd/system", "/usr/local/bin", "/usr/sbin", "/var/lib"} {
		if err := os.MkdirAll(m.Path(dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	m.Write("/usr/sbin/nologin", "")
	return m
}

// Path is where a file of the machine is.
func (m *Machine) Path(p string) string { return filepath.Join(m.Root, p) }

// Write puts a file on the machine, and the folders over it.
func (m *Machine) Write(path, text string) {
	m.t.Helper()
	if err := os.MkdirAll(filepath.Dir(m.Path(path)), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(m.Path(path), []byte(text), 0o644); err != nil {
		m.t.Fatal(err)
	}
}

// Read is a file of the machine, "" when there is none.
func (m *Machine) Read(path string) string {
	m.t.Helper()
	b, err := os.ReadFile(m.Path(path))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		m.t.Fatal(err)
	}
	return string(b)
}

// Files are the files of the machine that are not folders, in the order of their names.
func (m *Machine) Files() []string {
	m.t.Helper()
	var out []string
	err := filepath.WalkDir(m.Root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out = append(out, strings.TrimPrefix(p, m.Root))
		}
		return err
	})
	if err != nil {
		m.t.Fatal(err)
	}
	return out
}

// Fresh forgets what was printed and run so far, for the next command.
func (m *Machine) Fresh() {
	m.Said.Reset()
	m.Ran = nil
}

// ids are the user and the group of the services. A file is really given to them, which only root may do: to anyone else
// they are who runs the tests.
func ids() (uid, gid int) {
	if os.Geteuid() != 0 {
		return os.Geteuid(), os.Getegid()
	}
	return 998, 998
}

// run is every command of the machine.
func (m *Machine) run(name string, args ...string) (string, error) {
	line := strings.Join(append([]string{name}, args...), " ")
	// Only asking is not written down.
	asks := name == "getent" || name == "journalctl" || name == "systemctl" && (args[0] == "show" || args[0] == "--version")
	if !asks {
		m.Ran = append(m.Ran, line)
	}
	for start, why := range m.Fails {
		if strings.HasPrefix(line, start) {
			return "", fmt.Errorf("%s: exit status 1\n%s", line, why)
		}
	}
	last := args[len(args)-1]
	uid, gid := ids()
	switch name {
	case "getent":
		if args[0] == "passwd" && m.Users[last] {
			return fmt.Sprintf("%s:x:%d:%d::/nonexistent:/usr/sbin/nologin\n", last, uid, gid), nil
		}
		if args[0] == "group" && m.Groups[last] {
			return fmt.Sprintf("%s:x:%d:\n", last, gid), nil
		}
		return "", fmt.Errorf("%s: exit status 2", line)
	case "groupadd":
		m.Groups[last] = true
	case "useradd":
		if slices.Contains(args, "--user-group") {
			if m.Groups[last] {
				return "", errors.New("useradd: group dcimsum exists - if you want to add this user to that group, use -g")
			}
			m.Groups[last] = true
		}
		m.Users[last] = true
	case "install":
		return "", os.MkdirAll(m.Path(last), 0o700)
	case "chgrp", "chmod", "chown":
	case "journalctl":
		return m.Journal, nil
	case "systemctl":
		return m.systemctl(args)
	default:
		return "", fmt.Errorf("this machine has no %s", name)
	}
	return "", nil
}

// systemctl is systemd as far as one service goes.
func (m *Machine) systemctl(args []string) (string, error) {
	if len(args) > 1 && args[1] == "dcimsum-gateway.service" {
		return m.ofGateway(args[0])
	}
	switch args[0] {
	case "--version":
		return "systemd " + m.Systemd + " (" + m.Systemd + ".4-1)\n+PAM +AUDIT\n", nil
	case "show":
		if m.state == "active" {
			return "MainPID=" + pid + "\nActiveState=active\nSubState=running\n", nil
		}
		sub := map[string]string{"inactive": "dead", "failed": "failed", "activating": "auto-restart"}[m.state]
		return "MainPID=0\nActiveState=" + m.state + "\nSubState=" + sub + "\n", nil
	case "enable":
		m.enabled = true
	case "disable":
		m.enabled = false
	case "stop":
		m.state = "inactive"
		os.RemoveAll(m.Path("/proc"))
	case "restart":
		if m.Dies {
			m.state = "activating"
			os.RemoveAll(m.Path("/proc"))
			return "", nil
		}
		m.start()
	case "daemon-reload", "reset-failed":
	default:
		return "", fmt.Errorf("unknown command verb %s", args[0])
	}
	return "", nil
}

// ofGateway is systemctl for the service of the gateway.
func (m *Machine) ofGateway(verb string) (string, error) {
	g := &m.gateway
	switch verb {
	case "show":
		if g.state == "active" {
			return "MainPID=4343\nActiveState=active\nSubState=running\n", nil
		}
		sub := map[string]string{"inactive": "dead", "failed": "failed", "activating": "auto-restart"}[g.state]
		return "MainPID=0\nActiveState=" + g.state + "\nSubState=" + sub + "\n", nil
	case "enable", "disable":
		g.enabled = verb == "enable"
	case "stop":
		g.state = "inactive"
	case "restart":
		if g.state = "active"; m.Dies {
			g.state = "activating"
		}
	case "reset-failed":
	default:
		return "", fmt.Errorf("unknown command verb %s", verb)
	}
	return "", nil
}

// start makes the server's process of the unit and its drop-ins, which systemd reads in the order of
// their names.
func (m *Machine) start() {
	m.t.Helper()
	const unit = "/etc/systemd/system/dcimsum.service"
	texts := []string{m.Read(unit)}
	files, _ := filepath.Glob(m.Path(unit + ".d/*.conf"))
	slices.Sort(files)
	for _, f := range files {
		texts = append(texts, m.Read(strings.TrimPrefix(f, m.Root)))
	}
	var command string
	env := map[string]string{"PATH": "/usr/bin"}
	for _, text := range texts {
		for _, line := range strings.Split(text, "\n") {
			if c, ok := strings.CutPrefix(line, "ExecStart="); ok {
				command = c
			}
		}
		for _, kv := range service.ReadEnv(text) {
			k, v, _ := strings.Cut(kv, "=")
			env[k] = v
		}
	}
	var environ []string
	for k, v := range env {
		environ = append(environ, k+"="+v)
	}
	m.Write("/proc/"+pid+"/cmdline", strings.Join(strings.Fields(command), "\x00")+"\x00")
	m.Write("/proc/"+pid+"/environ", strings.Join(environ, "\x00")+"\x00")
	m.state = "active"
}

// Active is whether the service runs, and Enabled whether it starts with the machine.
func (m *Machine) Active() bool  { return m.state == "active" }
func (m *Machine) Enabled() bool { return m.enabled }

// GatewayActive and GatewayEnabled are the same of the gateway's service.
func (m *Machine) GatewayActive() bool  { return m.gateway.state == "active" }
func (m *Machine) GatewayEnabled() bool { return m.gateway.enabled }
