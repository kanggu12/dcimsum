package service

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// The gateway as a service of its own, beside the server's or without one: with a user of its own, which alone can read
// the token.

// gatewayUnit is the service as systemd reads it.
//
//go:embed dcimsum-gateway.service
var gatewayUnit string

// Where the things of a gateway are. Its unit names them itself.
const (
	GatewayUser  = "dcimsum-gateway"
	GatewayData  = "/var/lib/dcimsum-gateway"
	GatewayToken = GatewayData + "/token"
	GatewayCA    = GatewayData + "/ca.pem"

	gatewayName     = "dcimsum-gateway.service"
	gatewayPath     = "/etc/systemd/system/" + gatewayName
	gatewayDropIns  = gatewayPath + ".d"
	gatewaySettings = gatewayDropIns + "/settings.conf"
)

// Gateway is what is asked of an install of a gateway.
type Gateway struct {
	// Binary is the file of the program, and Version which one it is.
	Binary, Version string
	// Env are the settings as variables, checked.
	Env []string
	// Token and CA are what goes into files of the service's own, empty for what is there already.
	Token, CA string
	// Given is whether a setting was named this time, and is not only kept from before.
	Given bool
}

// KeptGateway is the environment that an earlier install gave the gateway, empty when there was none.
func (s *System) KeptGateway() ([]string, error) {
	text, err := read(s.path(gatewaySettings))
	return ReadEnv(text), err
}

// gatewayNote is at the top of the settings of a gateway, for who opens the file.
const gatewayNote = `# The settings given to it as flags. Run it again with the flags as they are to be to change them.
# What "systemctl edit dcimsum-gateway" writes is read before this file, so a variable in both has
# the value here.
`

// InstallGateway puts the service in place, or brings it up to date, starts it and says whether it is connected.
func (s *System) InstallGateway(in *Gateway) error {
	for _, kv := range in.Env {
		if !writable(kv) {
			k, _, _ := strings.Cut(kv, "=")
			return fmt.Errorf("%s has a character that systemd does not take in a setting; nothing was changed", k)
		}
	}
	before := s.stateOf(gatewayName)
	for _, step := range []func() error{
		func() error { return s.putBinary(&Install{Binary: in.Binary, Version: in.Version}) },
		func() error { return s.makeUserOf(GatewayUser, GatewayData) },
		func() error {
			return s.put(gatewayPath, signedBy(byGateway, gatewayUnit), func(old string) bool { return untouched(old) || old == gatewayUnit })
		},
		func() error { return s.putGatewaySettings(in) },
		func() error { return s.makeDataOf(GatewayData, GatewayUser) },
		func() error { return s.putSecret(GatewayToken, in.Token, "the token") },
		func() error { return s.putSecret(GatewayCA, in.CA, "the certificate to trust") },
	} {
		if err := step(); err != nil {
			return unfinished(err)
		}
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", gatewayName}} {
		if _, err := s.Run("systemctl", args...); err != nil {
			return unfinished(err)
		}
	}
	s.Run("systemctl", "reset-failed", gatewayName)
	started := time.Now()
	if _, err := s.Run("systemctl", "restart", gatewayName); err != nil {
		return unfinished(err)
	}
	if before["ActiveState"] == "active" {
		s.say("Restarted the gateway.")
	} else {
		s.say("Started the gateway. It starts with the machine from now on.")
	}
	return s.waitGateway(started)
}

// putGatewaySettings writes the settings of the gateway.
func (s *System) putGatewaySettings(in *Gateway) error {
	old, err := read(s.path(gatewaySettings))
	if err != nil {
		return err
	}
	if old != "" && !untouched(old) && !in.Given {
		s.say("%s was changed by hand and stays as it is.", gatewaySettings)
		return nil
	}
	var b strings.Builder
	for _, kv := range in.Env {
		fmt.Fprintf(&b, "Environment=%s\n", word(kv))
	}
	if v := s.systemd(); v > 0 && v < 239 {
		b.WriteString("# systemd " + strconv.Itoa(v) + " does not know the group @system-service and would refuse nearly every call.\nSystemCallFilter=\n")
	}
	if err := s.makeFolder(gatewayDropIns); err != nil {
		return err
	}
	return s.put(gatewaySettings, signedBy(byGateway, gatewayNote+"\n[Service]\n"+b.String()), untouched)
}

// idsOf are the numbers of a user and of their group.
func (s *System) idsOf(user string) (uid, gid int, err error) {
	line, err := s.Run("getent", "passwd", user)
	if err != nil {
		return 0, 0, err
	}
	f := strings.Split(strings.TrimSpace(line), ":")
	if len(f) > 3 {
		uid, err = strconv.Atoi(f[2])
		if err == nil {
			gid, err = strconv.Atoi(f[3])
		}
	}
	if len(f) <= 3 || err != nil || uid <= 0 {
		return 0, 0, fmt.Errorf("the user %s is not one that a file can be given to: %q", user, line)
	}
	return uid, gid, nil
}

// putSecret writes a file that the user of the gateway alone can read. Its text is in no line of what this prints.
func (s *System) putSecret(path, text, what string) error {
	if text == "" {
		return nil
	}
	uid, gid, err := s.idsOf(GatewayUser)
	if err != nil {
		return err
	}
	if err := replaceFor(s.path(path), 0o600, uid, gid, strings.NewReader(strings.TrimSpace(text)+"\n")); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	s.say("Put %s into %s, which only %s can read.", what, path, GatewayUser)
	return nil
}

// waitGateway looks into the journal until the gateway says that it is connected. One that is not after a while goes on
// trying, which is no failure of the install: the server may be away.
func (s *System) waitGateway(started time.Time) error {
	said := func() string {
		out, _ := s.Run("journalctl", "-u", gatewayName, "--no-pager", "-o", "cat", "-n", "20", "--since", "@"+strconv.FormatInt(started.Unix(), 10))
		return strings.TrimSpace(out)
	}
	for deadline := time.Now().Add(s.Wait); ; time.Sleep(s.Every) {
		st := s.stateOf(gatewayName)
		journal := said()
		for _, line := range strings.Split(journal, "\n") {
			if strings.Contains(line, GatewayLinked) {
				s.say("It is connected.")
				return nil
			}
		}
		if st["ActiveState"] == "failed" || strings.HasPrefix(st["SubState"], "auto-restart") {
			return fmt.Errorf("the gateway is in place but does not run. Its journal says:\n\n    %s\n\nOnce that is put right, start it again with: sudo systemctl restart dcimsum-gateway", strings.ReplaceAll(journal, "\n", "\n    "))
		}
		if time.Now().After(deadline) {
			s.say("It runs and is not connected yet; it goes on trying. Its journal says:\n\n    %s\n\nTo look again: sudo journalctl -u dcimsum-gateway", strings.ReplaceAll(journal, "\n", "\n    "))
			return nil
		}
	}
}

// GatewayLinked is in the line that a gateway logs once it is connected (gateway/site).
const GatewayLinked = "connected to http"

// RemoveGateway stops the gateway and takes it out of systemd. Its token goes with it, and what it has read and not
// handed over stays.
func (s *System) RemoveGateway() error {
	text, err := read(s.path(gatewayPath))
	if err != nil {
		return err
	}
	settings, err := read(s.path(gatewaySettings))
	if err != nil {
		return err
	}
	if text == "" && settings == "" {
		s.say("There is no dcimsum-gateway service here.")
		return nil
	}
	if text != "" {
		for _, args := range [][]string{{"stop", gatewayName}, {"disable", gatewayName}} {
			if _, err := s.Run("systemctl", args...); err != nil {
				return err
			}
		}
		s.say("Stopped the gateway. It does not start with the machine any more.")
	}
	for _, f := range []struct {
		path, text string
		ours       func(string) bool
	}{
		{gatewayPath, text, func(old string) bool { return untouched(old) || old == gatewayUnit }},
		{gatewaySettings, settings, untouched},
	} {
		if f.text == "" {
			continue
		}
		if err := s.keep(f.path, f.text, f.ours); err != nil {
			return err
		}
		if err := os.Remove(s.path(f.path)); err != nil {
			return err
		}
		s.say("Removed %s.", f.path)
	}
	for _, p := range []string{GatewayToken, GatewayCA} {
		if err := os.Remove(s.path(p)); err == nil {
			s.say("Removed %s.", p)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	os.Remove(s.path(gatewayDropIns))
	if _, err := s.Run("systemctl", "daemon-reload"); err != nil {
		return err
	}
	s.Run("systemctl", "reset-failed", gatewayName)
	s.say("\nWhat stays, and the command that removes it:\n")
	s.say("  what it read and did not hand over   sudo rm -rf %s", GatewayData)
	s.say("  the user                             sudo userdel %s", GatewayUser)
	// So does the server's service, where that is on the same machine.
	if text, _ := read(s.path(unitPath)); text == "" {
		s.say("  the program                          sudo rm %s", BinaryPath)
	}
	return nil
}
