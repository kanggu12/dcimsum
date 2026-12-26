// Package service makes dcimsum a systemd service on the machine it runs on, and takes it off
// again. Both are steps that a person could type, and each says what it did. An install that was
// cut short goes on from there when it is run again, and one that is there already is brought up to
// date the same way.
package service

import (
	"bytes"
	"crypto/tls"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/shell"
)

// unit is the service as systemd reads it. The release's archives carry the same file, for who
// puts it in place by hand.
//
//go:embed dcimsum.service
var unit string

// Where things are. The unit names the first three itself.
const (
	BinaryPath = "/usr/local/bin/dcimsum"
	DataDir    = "/var/lib/dcimsum"
	User       = "dcimsum"

	name         = "dcimsum.service"
	unitPath     = "/etc/systemd/system/" + name
	dropInDir    = unitPath + ".d"
	settingsPath = dropInDir + "/settings.conf"
)

// What keeps an install or a removal from beginning; the command says what to do about each.
var (
	ErrNoSystemd = errors.New("systemd does not run this machine")
	ErrNotRoot   = errors.New("only root may change a machine's services")
)

// System is the machine the service is on. Every file is looked for under Root and every command
// goes through Run, so a test has a machine of its own to install on.
type System struct {
	Root string
	// UID is the user this runs as.
	UID int
	// Run runs a command and gives back what it printed.
	Run func(name string, args ...string) (string, error)
	// Free is nil when a server could listen on an address now.
	Free func(addr string) error
	// Answers is nil when the server at a URL says it is well, and ErrWaiting when it waits.
	Answers func(url string) error
	// Wait is how long a started server has to answer, and Every how often it is looked at.
	Wait, Every time.Duration
	// Out gets a line for each step.
	Out io.Writer
}

// Here is the machine this program runs on.
func Here(out io.Writer) *System {
	return &System{UID: os.Geteuid(), Run: runCommand, Free: free, Answers: answers, Wait: 20 * time.Second, Every: 250 * time.Millisecond, Out: out}
}

// runCommand runs a command of the system. Its output is part of the error when it fails, since
// it is what says why.
func runCommand(name string, args ...string) (string, error) {
	path, err := exec.LookPath(name)
	// Debian's su leaves the folders of root's commands off the PATH, where useradd is.
	for _, dir := range []string{"/usr/sbin", "/sbin", "/usr/bin", "/bin"} {
		if err == nil {
			break
		}
		path, err = exec.LookPath(filepath.Join(dir, name))
	}
	if err != nil {
		return "", fmt.Errorf("this machine has no %s", name)
	}
	var out bytes.Buffer
	cmd := exec.Command(path, args...)
	cmd.Stdout, cmd.Stderr = &out, &out
	// The same words on every machine, whatever its language.
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("%s: %w\n%s", shell.Line(append([]string{name}, args...)...), err, strings.TrimSpace(out.String()))
	}
	return out.String(), nil
}

// free tries an address the way the server will, and lets it go at once.
func free(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return ln.Close()
}

// ErrStandby is the answer of a server that waits for another one on the same database to be gone.
var ErrWaiting = errors.New("the server waits: a command is at work on its database")

// here is a client for a server on this machine.
func here(within time.Duration) *http.Client {
	return &http.Client{Timeout: within, Transport: &http.Transport{
		// Straight to this machine, whatever proxy the environment names.
		Proxy: nil,
		// The certificate is for the name people use, and here the server is at 127.0.0.1. Nothing
		// is sent, and all that is wanted is whether it answers.
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		// One look, one connection: none is left open to a server that is about to be used.
		DisableKeepAlives: true,
	}}
}

// answers asks a server for its health.
func answers(url string) error {
	res, err := here(2 * time.Second).Get(url + "/api/v1/health")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var health struct {
		Status string `json:"status"`
	}
	err = json.NewDecoder(res.Body).Decode(&health)
	if err == nil && health.Status == "waiting" {
		return ErrWaiting
	}
	if err != nil || health.Status != "ok" {
		return fmt.Errorf("%s answers %s", url, res.Status)
	}
	return nil
}

// path is where a file of the machine is.
func (s *System) path(p string) string { return filepath.Join(s.Root, p) }

// say writes a line about a step that is done.
func (s *System) say(format string, args ...any) { fmt.Fprintf(s.Out, format+"\n", args...) }

// Ready tells what is in the way of any change: no systemd first, since root would not help there.
func (s *System) Ready() error {
	// The folder systemd's own sd_booted looks for: it is there when systemd is what started the
	// machine, and not where it is only installed, as in a container.
	if info, err := os.Stat(s.path("/run/systemd/system")); err != nil || !info.IsDir() {
		return ErrNoSystemd
	}
	if s.UID != 0 {
		return ErrNotRoot
	}
	return nil
}

// Kept is the environment that an earlier install gave the service, for the settings that are not
// given again. It is empty when there was none.
func (s *System) Kept() ([]string, error) {
	text, err := read(s.path(settingsPath))
	return ReadEnv(text), err
}

// Install is what is asked of an install.
type Install struct {
	// Binary is the file of the program to run as the service, and Version which one it is.
	Binary, Version string
	// Config is the settings, checked, and Env the same as variables.
	Config *config.Config
	Env    []string
	// Given is whether a setting was named this time, and is not only kept from before.
	Given bool
}

// Install puts the service in place, or brings it up to date, starts it and waits for it to
// answer. It gives back the settings that the server then runs with, which a drop-in of someone's
// own may have changed.
func (s *System) Install(in *Install) (*config.Config, error) {
	// What can be told before anything is changed, is.
	before := s.state()
	if err := s.check(in, before); err != nil {
		return nil, fmt.Errorf("%w; nothing was changed", err)
	}
	for _, step := range []func() error{
		func() error { return s.putBinary(in) },
		s.makeUser,
		s.putUnit,
		func() error { return s.putSettings(in) },
		func() error { return s.makeData(in.Config.Data) },
		func() error { return s.lend(in.Config.DatabaseURLFile, in.Config.SecretKeyFile) },
	} {
		if err := step(); err != nil {
			return nil, unfinished(err)
		}
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", name}} {
		if _, err := s.Run("systemctl", args...); err != nil {
			return nil, unfinished(err)
		}
	}
	// systemd refuses to start a service for the sixth time in ten seconds, whoever asks. This has it
	// count anew; it fails for a service systemd has not met yet, which has nothing to forget.
	s.Run("systemctl", "reset-failed", name)
	started := time.Now()
	if _, err := s.Run("systemctl", "restart", name); err != nil {
		return nil, unfinished(err)
	}
	if before["ActiveState"] == "active" {
		s.say("Restarted the service.")
	} else {
		s.say("Started the service. It starts with the machine from now on.")
	}
	return s.wait(started, in.Config)
}

// unfinished is the error of a step in the middle: the ones before it are done, and an install run
// again finds them so.
func unfinished(err error) error {
	return fmt.Errorf("%w\nOnce that is put right, the same command goes on from here", err)
}

// check is everything that would keep the service from starting and can be seen beforehand.
func (s *System) check(in *Install, before map[string]string) error {
	c := in.Config
	for _, kv := range in.Env {
		if !writable(kv) {
			k, v, _ := strings.Cut(kv, "=")
			return fmt.Errorf("%s is %q, which has a character that systemd does not take in a setting", k, v)
		}
	}
	for _, p := range []string{c.Data, c.DatabaseURLFile, c.SecretKeyFile, c.TLSCert, c.TLSKey} {
		if within(p, "/tmp", "/var/tmp") {
			return fmt.Errorf("the service has a /tmp and a /var/tmp of its own and does not see %s: name a place elsewhere", p)
		}
	}
	if c.TLSCert != "" {
		if _, err := tls.LoadX509KeyPair(s.path(c.TLSCert), s.path(c.TLSKey)); err != nil {
			return fmt.Errorf("reading the certificate: %w", err)
		}
	}
	if port(c.Listen) == 0 {
		return fmt.Errorf("--listen %s has no port that a browser could be pointed at", c.Listen)
	}
	// The service's own server has the address, when it runs and stays where it is.
	if before["ActiveState"] == "active" {
		if now, err := s.running(before["MainPID"]); err != nil || now.Listen == c.Listen {
			return nil
		}
	}
	// Otherwise whoever has it would answer in the service's place: a dcimsum left running in a
	// terminal, as after trying it, says it is well too.
	if err := s.Free(c.Listen); errors.Is(err, syscall.EADDRINUSE) {
		return fmt.Errorf("another program is serving on %s already: stop it, or give the service another address, as with --listen :8741", c.Listen)
	} else if err != nil {
		return err
	}
	return nil
}

// putBinary copies the running program to where the unit starts it from.
func (s *System) putBinary(in *Install) error {
	src, err := os.Open(in.Binary)
	if err != nil {
		return fmt.Errorf("reading this program: %w", err)
	}
	defer src.Close()
	target := s.path(BinaryPath)
	// Not followed when it is a link: the service does not see the home a link may lead to.
	info, err := os.Lstat(target)
	switch {
	case err == nil && info.IsDir():
		return fmt.Errorf("%s is a folder", BinaryPath)
	// As this command would write it now: a copy that someone else may write to is not.
	case err == nil && info.Mode().IsRegular() && info.Mode().Perm() == 0o755 && ownedBy(info, os.Geteuid()):
		same, err := sameFile(src, info, target)
		if err != nil {
			return err
		}
		if same {
			s.say("%s is dcimsum %s.", BinaryPath, in.Version)
			return nil
		}
	}
	if err := s.makeFolder(filepath.Dir(BinaryPath)); err != nil {
		return err
	}
	if err := replace(target, 0o755, src); err != nil {
		return fmt.Errorf("copying dcimsum to %s: %w", BinaryPath, err)
	}
	s.say("Copied dcimsum %s to %s.", in.Version, BinaryPath)
	return nil
}

// ownedBy is whether a file is a user's.
func ownedBy(info fs.FileInfo, uid int) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == uid
}

// sameFile is whether the file at path, whose info is given, is src or has the same bytes. src is
// left at its start.
func sameFile(src *os.File, info fs.FileInfo, path string) (bool, error) {
	is, err := src.Stat()
	if err != nil {
		return false, err
	}
	if os.SameFile(is, info) {
		return true, nil
	}
	if is.Size() != info.Size() {
		return false, nil
	}
	a, err := io.ReadAll(src)
	if err != nil {
		return false, err
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	b, err := os.ReadFile(path)
	return bytes.Equal(a, b), err
}

// makeUser makes the system user that the server runs as, and a group of the same name: the unit
// names both.
func (s *System) makeUser() error { return s.makeUserOf(User, DataDir) }

func (s *System) makeUserOf(user, home string) error {
	_, noGroup := s.Run("getent", "group", user)
	if _, err := s.Run("getent", "passwd", user); err == nil {
		if noGroup != nil {
			if _, err := s.Run("groupadd", "--system", user); err != nil {
				return err
			}
			s.say("Made the system group %s.", user)
		}
		return nil
	}
	// A shell that lets nobody in, where this system keeps it.
	nologin := "/usr/sbin/nologin"
	for _, p := range []string{"/usr/sbin/nologin", "/sbin/nologin", "/usr/bin/nologin", "/bin/false"} {
		if _, err := os.Stat(s.path(p)); err == nil {
			nologin = p
			break
		}
	}
	// Said outright, since whether useradd makes a group is a setting of the system; and it
	// refuses to make one that is there.
	group := []string{"--user-group"}
	if noGroup == nil {
		group = []string{"--gid", user}
	}
	args := append([]string{"--system", "--home-dir", home, "--shell", nologin}, group...)
	if _, err := s.Run("useradd", append(args, user)...); err != nil {
		return err
	}
	s.say("Made the system user %s.", user)
	return nil
}

// putUnit writes the unit. One that is not as this command wrote it was put there by someone, and
// is kept beside the new one.
func (s *System) putUnit() error {
	return s.put(unitPath, signed(unit), func(old string) bool { return untouched(old) || old == unit })
}

// putSettings writes the settings drop-in, or removes it when there is nothing to set.
func (s *System) putSettings(in *Install) error {
	old, err := read(s.path(settingsPath))
	if err != nil {
		return err
	}
	// Someone changed the file, and asked for no other setting now: it is theirs.
	if old != "" && !untouched(old) && !in.Given {
		s.say("%s was changed by hand and stays as it is.", settingsPath)
		return nil
	}
	text := dropIn(in.Env, in.Config, s.systemd())
	if text == "" {
		if old == "" {
			return nil
		}
		if err := s.keep(settingsPath, old, untouched); err != nil {
			return err
		}
		if err := os.Remove(s.path(settingsPath)); err != nil {
			return err
		}
		s.say("Removed %s: every setting is at its default.", settingsPath)
		return nil
	}
	if err := s.makeFolder(dropInDir); err != nil {
		return err
	}
	return s.put(settingsPath, signed(text), untouched)
}

// put writes a file of text, after keeping the one that is there unless ours says it is this
// command's own.
func (s *System) put(path, text string, ours func(string) bool) error {
	old, err := read(s.path(path))
	if err != nil {
		return err
	}
	if old == text {
		s.say("%s is up to date.", path)
		return nil
	}
	if err := s.keep(path, old, ours); err != nil {
		return err
	}
	if err := replace(s.path(path), 0o644, strings.NewReader(text)); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	s.say("Wrote %s.", path)
	return nil
}

// keep copies a file that someone wrote or changed to a name beside it that systemd does not
// read: .old, or .old2 and on when that has another one already.
func (s *System) keep(path, text string, ours func(string) bool) error {
	if text == "" || ours(text) {
		return nil
	}
	for i := 1; ; i++ {
		as := path + ".old"
		if i > 1 {
			as += strconv.Itoa(i)
		}
		there, err := read(s.path(as))
		if err != nil {
			return err
		}
		if there != "" && there != text {
			continue
		}
		if err := replace(s.path(as), 0o644, strings.NewReader(text)); err != nil {
			return fmt.Errorf("keeping %s: %w", path, err)
		}
		s.say("%s was not as this command writes it: kept as %s.", path, as)
		return nil
	}
}

// makeData makes the data folder for the service's user, closed to others. A folder that has
// something in it keeps its owner: what is in it may not be dcimsum's.
func (s *System) makeData(data string) error { return s.makeDataOf(data, User) }

func (s *System) makeDataOf(data, user string) error {
	entries, err := os.ReadDir(s.path(data))
	// What mkfs leaves in the root of a disk does not count.
	entries = slices.DeleteFunc(entries, func(e fs.DirEntry) bool { return e.Name() == "lost+found" })
	if err == nil && len(entries) > 0 {
		return nil
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the data folder: %w", err)
	}
	if _, err := s.Run("install", "-d", "-m", "0700", "-o", user, "-g", user, "--", data); err != nil {
		return err
	}
	s.say("Made the data folder %s.", data)
	return nil
}

// lend lets the service's user read the files with the database's address and the secret key, which
// are closed to others: through the group, when a file is root's and its group's.
func (s *System) lend(files ...string) error {
	for _, file := range files {
		if file == "" {
			continue
		}
		info, err := os.Stat(s.path(file))
		if err != nil {
			return err
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || st.Uid != 0 || st.Gid != 0 || info.Mode().Perm()&0o004 != 0 {
			continue
		}
		for _, args := range [][]string{{"chgrp", User, "--", file}, {"chmod", "g+r", "--", file}} {
			if _, err := s.Run(args[0], args[1:]...); err != nil {
				return err
			}
		}
		s.say("Let the group %s read %s.", User, file)
	}
	return nil
}

// systemd is the version of systemd that runs, 0 when it does not say.
func (s *System) systemd() int {
	out, _ := s.Run("systemctl", "--version")
	// "systemd 255 (255.4-1ubuntu8)"
	f := strings.Fields(out)
	if len(f) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(f[1])
	return n
}

// state is what systemd says of the service: ActiveState, SubState and MainPID. It says inactive
// of a service there is none of, and nothing when it cannot be asked.
func (s *System) state() map[string]string { return s.stateOf(name) }

func (s *System) stateOf(unit string) map[string]string {
	out, _ := s.Run("systemctl", "show", unit, "-p", "ActiveState", "-p", "SubState", "-p", "MainPID")
	st := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			st[k] = v
		}
	}
	return st
}

// running is the settings of the server in a process, read from what it was started with: the
// unit, the drop-ins of any name and the files those name have all had their say there.
func (s *System) running(pid string) (*config.Config, error) {
	if n, err := strconv.Atoi(pid); err != nil || n <= 0 {
		return nil, errors.New("the service has no process")
	}
	list := func(file string) ([]string, error) { return nulls(s.path("/proc/" + pid + "/" + file)) }
	args, err := list("cmdline")
	if err != nil {
		return nil, err
	}
	// Until it has become the server, the process is systemd's own.
	if len(args) < 2 || args[1] != "serve" {
		return nil, errors.New("the server has not started")
	}
	env, err := list("environ")
	if err != nil {
		return nil, err
	}
	return config.Parse(args[2:], env, io.Discard)
}

// url is where a server answers on this machine.
func url(c *config.Config) string {
	scheme := "http"
	if c.TLSCert != "" {
		scheme = "https"
	}
	host, p, err := net.SplitHostPort(c.Listen)
	if err != nil {
		return ""
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	// A port may be named, as in :http-alt, which no address has.
	if n := port(c.Listen); n != 0 {
		p = strconv.Itoa(n)
	}
	return scheme + "://" + net.JoinHostPort(host, p)
}

// wait looks at the service until it answers, and gives back the settings it runs with. It ends
// early when the server ended by itself: the journal has the reason then, and waiting for systemd
// to start it once more would only give the same one.
func (s *System) wait(started time.Time, asked *config.Config) (*config.Config, error) {
	for deadline := time.Now().Add(s.Wait); ; time.Sleep(s.Every) {
		st := s.state()
		c, err := s.running(st["MainPID"])
		// Root in a container of the kind that has a systemd may not look into another user's
		// process. What was asked for is then the best there is to go by.
		if errors.Is(err, fs.ErrPermission) {
			c, err = asked, nil
		}
		if err == nil {
			if err = s.Answers(url(c)); errors.Is(err, ErrWaiting) {
				s.say("It waits: a command is at work on the database, as one that puts a backup back, and it goes on when that is done.")
				return c, nil
			}
		}
		if err == nil {
			return c, nil
		}
		if st["ActiveState"] == "failed" || strings.HasPrefix(st["SubState"], "auto-restart") || time.Now().After(deadline) {
			return nil, s.notUp(started)
		}
	}
}

// notUp is the error for a service that does not answer, with what it logged since it was started.
func (s *System) notUp(started time.Time) error {
	// The journal takes a moment to have the last words of a server that just ended. An old one that
	// does not know how to be asked has had its moment while the state was looked at.
	s.Run("journalctl", "--sync")
	out, err := s.Run("journalctl", "-u", name, "--no-pager", "-o", "cat", "-n", "20", "--since", "@"+strconv.FormatInt(started.Unix(), 10))
	if err != nil {
		out = err.Error()
	}
	if out = strings.TrimSpace(out); out == "" {
		out = "(nothing)"
	}
	return fmt.Errorf("the service is in place but does not answer. Its journal says:\n\n    %s\n\n"+
		"Once that is put right, start it again with: sudo systemctl restart dcimsum", strings.ReplaceAll(out, "\n", "\n    "))
}

// Remove stops the service and takes it out of systemd. The data, the user and the program stay.
func (s *System) Remove() error {
	text, err := read(s.path(unitPath))
	if err != nil {
		return err
	}
	settings, err := read(s.path(settingsPath))
	if err != nil {
		return err
	}
	if text == "" && settings == "" {
		s.say("There is no dcimsum service here.")
		return nil
	}
	// Asked while it may still be running: the process knows best where its data is.
	data := s.dataFolder()
	if text != "" {
		for _, args := range [][]string{{"stop", name}, {"disable", name}} {
			if _, err := s.Run("systemctl", args...); err != nil {
				return err
			}
		}
		s.say("Stopped the service. It does not start with the machine any more.")
	}
	for _, f := range []struct {
		path, text string
		ours       func(string) bool
	}{
		{unitPath, text, func(old string) bool { return untouched(old) || old == unit }},
		{settingsPath, settings, untouched},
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
	// The folder goes when it is empty; a drop-in someone wrote keeps it.
	os.Remove(s.path(dropInDir))
	if _, err := s.Run("systemctl", "daemon-reload"); err != nil {
		return err
	}
	// A service that had failed stays in systemd's list until it is told to forget it, and says
	// that it knows none when it had not.
	s.Run("systemctl", "reset-failed", name)
	s.say("\nWhat stays, and the command that removes it:\n")
	if files := s.dataFiles(data); len(files) > 0 {
		s.say("  the data      sudo rm -rf %s", shell.Line(files...))
	}
	s.say("  the user      sudo userdel %s", User)
	// The gateway's service runs the same program (gateway.go).
	if text, _ := read(s.path(gatewayPath)); text == "" {
		s.say("  the program   sudo rm %s", BinaryPath)
	}
	for _, pattern := range []string{unitPath + ".old*", dropInDir + "/*"} {
		found, _ := filepath.Glob(s.path(pattern))
		for _, p := range found {
			s.say("  your own      sudo rm %s", strings.TrimPrefix(p, strings.TrimSuffix(s.Root, "/")))
		}
	}
	return nil
}

// dataFolder is where the service keeps its data: what its server runs with, or else what the
// settings drop-in says.
func (s *System) dataFolder() string {
	if c, err := s.running(s.state()["MainPID"]); err == nil {
		return c.Data
	}
	data := DataDir
	kept, _ := s.Kept()
	for _, kv := range kept {
		if v, ok := strings.CutPrefix(kv, "DCIMSUM_DATA="); ok {
			data = v
		}
	}
	return data
}

// dataFiles are the paths to remove for the data in a folder to be gone: the folder, when nothing
// but dcimsum's files is in it. One named with --data may have been in use before, such as the root
// of a disk, and a command to be pasted must not take what else is there.
func (s *System) dataFiles(data string) []string {
	if data == DataDir {
		return []string{data}
	}
	var ours []string
	others := false
	entries, _ := os.ReadDir(s.path(data))
	for _, e := range entries {
		switch n := e.Name(); {
		// The database with its side files and the copies a restore leaves, and the lock.
		case strings.HasPrefix(n, "dcimsum.db"), slices.Contains([]string{"dcimsum.lock", "secret.key", "setup-code", "backups"}, n):
			ours = append(ours, filepath.Join(data, n))
		default:
			others = true
		}
	}
	if others {
		return ours
	}
	return []string{data}
}

// makeFolder makes a folder that everyone may look in, whatever root's umask is: the service's
// user goes through it to the program.
func (s *System) makeFolder(dir string) error {
	p := s.path(dir)
	if _, err := os.Stat(p); err == nil {
		return nil
	}
	if err := os.MkdirAll(p, 0o755); err != nil {
		return err
	}
	return os.Chmod(p, 0o755)
}

// read is the text of a file, "" when there is none.
func read(path string) (string, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return string(b), err
}

// replace writes a file beside its place and moves it there when it is whole and on the disk, so
// that a full disk or a crash leaves the old one. A server that runs the old program goes on with
// it.
func replace(path string, mode fs.FileMode, from io.Reader) error {
	return replaceFor(path, mode, -1, -1, from)
}

// replaceFor is replace of a file that is of a user and a group, -1 for whoever this runs as. It is given to them while
// it is open and not by its name, which in a folder of theirs may be that of a link by then.
func replaceFor(path string, mode fs.FileMode, uid, gid int, from io.Reader) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".dcimsum-*")
	if err != nil {
		return err
	}
	// Gone after the move; on a failure before it, nothing half written stays.
	defer os.Remove(f.Name())
	_, werr := io.Copy(f, from)
	// CreateTemp makes the file for its user only.
	if err := errors.Join(werr, f.Chmod(mode), f.Chown(uid, gid), f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
