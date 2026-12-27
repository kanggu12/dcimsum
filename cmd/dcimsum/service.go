package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strings"

	"github.com/kanggu12/dcimsum/internal/app"
	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/service"
	"github.com/kanggu12/dcimsum/internal/shell"
	"github.com/kanggu12/dcimsum/internal/version"
)

// serviceUsage is the part of the usage on service, for "dcimsum service -h".
const serviceUsage = `Usage:
  dcimsum service install [flags]       run dcimsum as a systemd service, started with the machine;
                                        its flags are the settings, as those of dcimsum serve. Run
                                        again after an update or with other flags, it brings the
                                        service up to date
  dcimsum service remove                stop the service and take it out of systemd; its data stays
`

// machine is the machine that service commands change; tests put one of their own here.
var machine = service.Here

// serviceCmd is the commands that put dcimsum among the machine's services and take it out.
func serviceCmd(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("service takes: install, or remove (dcimsum service -h says more)")
	}
	switch args[0] {
	case "install":
		return serviceInstall(args[1:], stdout, stderr)
	case "remove":
		return serviceRemove(args[1:], stdout, stderr)
	case "-h", "-help", "--help", "help":
		fmt.Fprint(stdout, serviceUsage)
		return nil
	}
	return fmt.Errorf("service takes: install, or remove, not %q (dcimsum service -h says more)", args[0])
}

// ready is whether the machine's services may be changed, in words that say what to do when not.
// args are the command's own, for the line that runs it as root.
func ready(s *service.System, args ...string) error { return readyFor(s, "service", args...) }

// readyFor is ready for a command of service or of gateway.
func readyFor(s *service.System, command string, args ...string) error {
	err := s.Ready()
	run := "dcimsum serve"
	if command == "gateway" {
		run = "dcimsum gateway"
	}
	switch {
	case errors.Is(err, service.ErrNoSystemd):
		return fmt.Errorf("%w, so it has no services to add dcimsum to. Run "+run+" from whatever starts programs here, or use the container image: "+
			"https://github.com/kanggu12/dcimsum/blob/main/docs/install.md#container", err)
	case errors.Is(err, service.ErrNotRoot):
		// With the program's whole path: sudo looks in folders of its own, and ~/.local/bin is in
		// none of them.
		exe, xerr := os.Executable()
		if xerr != nil {
			exe = "dcimsum"
		}
		return fmt.Errorf("%w. As root it is:\n\n    %s", err, shell.Line(append([]string{"sudo", exe, command}, args...)...))
	}
	return err
}

// serviceInstall makes dcimsum a service of this machine, or brings the one there is up to date.
func serviceInstall(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum service install", flag.ContinueOnError)
	fs.SetOutput(stderr)
	flags := config.AddFlags(fs, service.DataDir)
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	s := machine(stdout)
	if err := ready(s, append([]string{"install"}, args...)...); err != nil {
		return err
	}
	in := &service.Install{Version: version.String(), Given: fs.NFlag() > 0}
	// The running program itself, also when its file was replaced since it was started.
	in.Binary = "/proc/self/exe"
	// What was given before stays, but for what is given now.
	kept, err := s.Kept()
	if err != nil {
		return err
	}
	flags.TakeBack()
	if err := flags.SetEnv(kept); err != nil {
		return fmt.Errorf("the settings of the earlier install: %w", err)
	}
	if in.Config, err = flags.Config(); err != nil {
		return err
	}
	// From the root: the service is started in another folder than this one.
	for _, p := range []*string{&in.Config.Data, &in.Config.DatabaseURLFile, &in.Config.SecretKeyFile, &in.Config.TLSCert, &in.Config.TLSKey} {
		if *p != "" {
			if *p, err = filepath.Abs(*p); err != nil {
				return err
			}
		}
	}
	// Both files are looked into before anything is changed.
	seen := *in.Config
	for _, p := range []*string{&seen.DatabaseURLFile, &seen.SecretKeyFile} {
		if *p != "" {
			*p = filepath.Join(s.Root, *p)
		}
	}
	if _, err = app.Database(&seen); err == nil {
		_, _, err = app.GivenKey(&seen)
	}
	if err != nil {
		return fmt.Errorf("%w; nothing was changed", err)
	}
	// A variable that is not dcimsum's, such as HTTPS_PROXY, was put there by someone.
	for _, kv := range kept {
		if !strings.HasPrefix(kv, "DCIMSUM_") {
			in.Env = append(in.Env, kv)
		}
	}
	in.Env = append(in.Env, flags.Env()...)
	c, err := s.Install(in)
	if err != nil {
		return err
	}
	// The last word, after what it is reached at.
	defer newerAtHome(stdout, "service")
	_, port, err := net.SplitHostPort(c.Listen)
	if err != nil {
		return err
	}
	// A server that is not set up left its code in the data folder.
	code, err := app.SetupCode(filepath.Join(s.Root, c.Data))
	if err != nil {
		return err
	}
	if code != "" {
		app.WriteSetupLinks(stdout, c, port, code, "sudo", service.BinaryPath)
		if tried := config.DataOf(homeBehindSudo()); exists(filepath.Join(tried, "dcimsum.db")) {
			fmt.Fprintf(stdout, "The data of the dcimsum serve you ran before is in %s. The service goes on with it after:\n\n"+
				"    sudo systemctl stop dcimsum\n    %s\n    %s\n    sudo systemctl start dcimsum\n\n", tried,
				shell.Tint(stdout, shell.Line("sudo", "cp", "-a", tried+"/.", c.Data+"/")), shell.Tint(stdout, shell.Line("sudo", "chown", "-R", service.User+":", c.Data)))
		}
		return nil
	}
	fmt.Fprint(stdout, "\ndcimsum is at:\n\n")
	here, elsewhere := app.Addresses(c, port)
	for _, a := range append([]string{here}, elsewhere...) {
		fmt.Fprintf(stdout, "    %s\n", a)
	}
	fmt.Fprintln(stdout)
	return nil
}

// homeBehindSudo is the home of the person who ran the command with sudo, "" when nobody did. The data
// of a server they ran in a terminal, as one does to try it, is in there, while the service has a
// folder of its own and starts empty. Tests put a home of their own here.
var homeBehindSudo = func() string {
	u, err := user.Lookup(os.Getenv("SUDO_USER"))
	if err != nil {
		return ""
	}
	return u.HomeDir
}

// releaseOf is the release a dcimsum in a file is. Tests put one of their own here.
var releaseOf = version.OfFile

// newerAtHome says so when the person behind sudo has a newer dcimsum in ~/.local/bin than the one that was made the
// service now. The install script puts it there when it is not run as root, and the command to update a service, typed
// with the path in /usr/local/bin, has the program that is there install itself once more, and says that all is well.
func newerAtHome(out io.Writer, command string) {
	home := homeBehindSudo()
	if home == "" {
		return
	}
	path := filepath.Join(home, ".local", "bin", "dcimsum")
	if theirs := releaseOf(path); version.Newer(theirs, version.String()) {
		fmt.Fprintf(out, "%s is newer, dcimsum %s. To run that one: %s\n", path, theirs, shell.Tint(out, shell.Line("sudo", path, command, "install")))
	}
}

// serviceRemove takes the service off this machine.
func serviceRemove(args []string, stdout, stderr io.Writer) error {
	// No flags, but -h says so instead of removing the service.
	fs := flag.NewFlagSet("dcimsum service remove", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	s := machine(stdout)
	if err := ready(s, "remove"); err != nil {
		return err
	}
	return s.Remove()
}
