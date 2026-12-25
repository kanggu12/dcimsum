package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/service"
	"github.com/kanggu12/dcimsum/internal/service/servicetest"
	"github.com/kanggu12/dcimsum/internal/version"
)

// onMachine has the service commands change a machine of the test's.
func onMachine(t *testing.T) *servicetest.Machine {
	t.Helper()
	m := servicetest.New(t)
	was := machine
	machine = func(out io.Writer) *service.System {
		s := *m.System
		s.Out = io.MultiWriter(out, &m.Said)
		return &s
	}
	t.Cleanup(func() { machine = was })
	return m
}

// The command from the install to the link, with a server that is not set up yet, then again with
// one that is.
func TestServiceInstall(t *testing.T) {
	m := onMachine(t)
	t.Setenv("SUDO_USER", "")
	m.Write("/srv/server room/setup-code", "k7m2-x9qd-4hrt-0bvn-c3ws\n")
	out, errs, code := cli(t, "", "service", "install", "--listen", "127.0.0.1:8741", "--data", "/srv/server room")
	if code != 0 || errs != "" {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	for _, want := range []string{
		"to /usr/local/bin/dcimsum.\nMade the system user dcimsum.\nWrote /etc/systemd/system/dcimsum.service.\n",
		"\n    http://127.0.0.1:8741/setup?code=k7m2-x9qd-4hrt-0bvn-c3ws\n",
		"The code is also in /srv/server room/setup-code.",
		"\n    sudo /usr/local/bin/dcimsum setup --data '/srv/server room' --server http://127.0.0.1:8741\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	// The program it copied is the one that ran.
	exe, err := os.ReadFile("/proc/self/exe")
	if err != nil {
		t.Fatal(err)
	}
	if m.Read("/usr/local/bin/dcimsum") != string(exe) {
		t.Error("another program was installed")
	}

	if err := os.Remove(m.Path("/srv/server room/setup-code")); err != nil {
		t.Fatal(err)
	}
	// A variable someone put in the settings goes on being there.
	const settings = "/etc/systemd/system/dcimsum.service.d/settings.conf"
	m.Write(settings, m.Read(settings)+"Environment=HTTPS_PROXY=http://proxy.example.com:3128\n")
	out, errs, code = cli(t, "", "service", "install", "--public-url", "https://dcim.example.com")
	if code != 0 || !strings.HasSuffix(out, "Restarted the service.\n\ndcimsum is at:\n\n    https://dcim.example.com\n\n") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	for _, want := range []string{"DCIMSUM_LISTEN=127.0.0.1:8741", "DCIMSUM_DATA=/srv/server room", "DCIMSUM_PUBLIC_URL=https://dcim.example.com", "HTTPS_PROXY=http://proxy.example.com:3128"} {
		if !strings.Contains(m.Read(settings), `Environment="`+want+"\"\n") {
			t.Errorf("no %s in\n%s", want, m.Read(settings))
		}
	}

	out, errs, code = cli(t, "", "service", "remove")
	if code != 0 || !strings.Contains(out, "sudo rm -rf '/srv/server room'") || m.Read(settings) != "" {
		t.Fatalf("%d %s %s", code, out, errs)
	}
}

// Data of a server run before in a terminal is named, with the commands that bring it along.
func TestServiceInstallNamesTheDataOfTheTry(t *testing.T) {
	m := onMachine(t)
	m.Write("/var/lib/dcimsum/setup-code", "k7m2-x9qd-4hrt-0bvn-c3ws\n")
	home := t.TempDir()
	was := homeBehindSudo
	homeBehindSudo = func() string { return home }
	t.Cleanup(func() { homeBehindSudo = was })
	tried := config.DataOf(home)
	if out, _, code := cli(t, "", "service", "install"); code != 0 || strings.Contains(out, "you ran before") {
		t.Fatalf("with none: %d %s", code, out)
	}
	if err := os.MkdirAll(tried, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tried, "dcimsum.db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	out, _, code := cli(t, "", "service", "install")
	if code != 0 || !strings.Contains(out, "\n    sudo cp -a "+tried+"/. /var/lib/dcimsum/\n    sudo chown -R dcimsum: /var/lib/dcimsum\n") {
		t.Fatalf("%d %s", code, out)
	}
}

// The install script leaves a new release in ~/.local/bin when it is not run as root, and a service is then brought up to
// date with the old one in /usr/local/bin, which says that all went well. Both services say where the newer one is.
func TestInstallNamesANewerOneAtHome(t *testing.T) {
	m := onMachine(t)
	m.Journal = `level=INFO msg="connected to https://dcim.example.com as Busan"`
	_, token := tokenFile(t)
	home := t.TempDir()
	wasHome, wasRelease, wasVersion := homeBehindSudo, releaseOf, version.Version
	t.Cleanup(func() { homeBehindSudo, releaseOf, version.Version = wasHome, wasRelease, wasVersion })
	homeBehindSudo = func() string { return home }
	version.Version = "v0.10.0"
	theirs := ""
	releaseOf = func(path string) string {
		if path != filepath.Join(home, ".local/bin/dcimsum") {
			t.Errorf("asked of %s", path)
		}
		return theirs
	}
	for _, c := range []struct{ release, says string }{{"", ""}, {"v0.9.2", ""}, {"v0.10.0", ""}, {"v0.10.1", "yes"}} {
		theirs = c.release
		for command, args := range map[string][]string{"service": nil, "gateway": {"--server", "https://dcim.example.com", "--token-file", token}} {
			out, errs, code := cli(t, "", append([]string{command, "install"}, args...)...)
			if code != 0 {
				t.Fatalf("%s: %d %s", command, code, errs)
			}
			want := home + "/.local/bin/dcimsum is newer, dcimsum v0.10.1. To run that one: sudo " + home + "/.local/bin/dcimsum " + command + " install\n"
			if strings.HasSuffix(out, want) != (c.says != "") || strings.Contains(out, "is newer") != (c.says != "") {
				t.Errorf("%s with %q at home:\n%s", command, c.release, out)
			}
		}
	}
}

// Each way in which it cannot begin says what to do instead, and changes nothing.
func TestServiceRefusals(t *testing.T) {
	m := onMachine(t)
	before := strings.Join(m.Files(), "\n")
	refused := func(want string, args ...string) {
		t.Helper()
		out, errs, code := cli(t, "", args...)
		if code != 1 || !strings.Contains(errs, want) || out != "" {
			t.Errorf("%q: %d %q, want %q; %s", args, code, errs, want, out)
		}
		if len(m.Ran) > 0 || strings.Join(m.Files(), "\n") != before {
			t.Errorf("%q changed the machine: %q", args, m.Ran)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	refused("service takes: install, or remove", "service")
	refused(`not "status"`, "service", "status")
	refused(`takes no "now"`, "service", "install", "now")
	refused("--public-url \"dcim\" is not an http or https address", "service", "install", "--public-url", "dcim")
	m.UID = 1000
	// The whole command, to be pasted as it is.
	refused("\n\n    sudo "+exe+" service install --listen :80 --data '/srv/server room'\n", "service", "install", "--listen", ":80", "--data", "/srv/server room")
	refused("\n\n    sudo "+exe+" service remove\n", "service", "remove")
	if err := os.RemoveAll(m.Path("/run")); err != nil {
		t.Fatal(err)
	}
	refused("systemd does not run this machine", "service", "install")
	refused("dcimsum serve", "service", "install")

	for _, h := range []string{"-h", "--help", "help"} {
		if out, errs, code := cli(t, "", "service", h); code != 0 || errs != "" || out != serviceUsage {
			t.Errorf("service %s: %d %s %s", h, code, out, errs)
		}
	}
}
