package service_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"flag"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/service"
	"github.com/kanggu12/dcimsum/internal/service/servicetest"
)

const (
	unitFile = "/etc/systemd/system/dcimsum.service"
	settings = unitFile + ".d/settings.conf"
)

// install runs an install with flags, the way the command puts one together.
func install(t *testing.T, m *servicetest.Machine, args ...string) (*config.Config, error) {
	t.Helper()
	return installOf(t, m, "a program", args...)
}

// installOf is install of a program with other bytes.
func installOf(t *testing.T, m *servicetest.Machine, program string, args ...string) (*config.Config, error) {
	t.Helper()
	m.Fresh()
	binary := filepath.Join(t.TempDir(), "dcimsum")
	if err := os.WriteFile(binary, []byte(program), 0o755); err != nil {
		t.Fatal(err)
	}
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	flags := config.AddFlags(fs, service.DataDir)
	if err := fs.Parse(args); err != nil {
		t.Fatal(err)
	}
	in := &service.Install{Binary: binary, Version: "v0.1.0", Given: fs.NFlag() > 0}
	kept, err := m.Kept()
	if err != nil {
		t.Fatal(err)
	}
	flags.TakeBack()
	if err := flags.SetEnv(kept); err != nil {
		t.Fatal(err)
	}
	if in.Config, err = flags.Config(); err != nil {
		t.Fatal(err)
	}
	in.Env = flags.Env()
	return m.Install(in)
}

// must is an install that works.
func must(t *testing.T, m *servicetest.Machine, args ...string) *config.Config {
	t.Helper()
	c, err := install(t, m, args...)
	if err != nil {
		t.Fatalf("install %q: %v\n%s", args, err, m.Said.String())
	}
	return c
}

// On a machine with nothing of dcimsum's, every step is done once, in an order in which each finds
// what it needs, and is said in a line.
func TestInstall(t *testing.T) {
	m := servicetest.New(t)
	c := must(t, m)
	want := `Copied dcimsum v0.1.0 to /usr/local/bin/dcimsum.
Made the system user dcimsum.
Wrote /etc/systemd/system/dcimsum.service.
Made the data folder /var/lib/dcimsum.
Started the service. It starts with the machine from now on.
`
	if m.Said.String() != want {
		t.Errorf("it said\n%swant\n%s", m.Said.String(), want)
	}
	ran := []string{
		"useradd --system --home-dir /var/lib/dcimsum --shell /usr/sbin/nologin --user-group dcimsum",
		"install -d -m 0700 -o dcimsum -g dcimsum -- /var/lib/dcimsum",
		"systemctl daemon-reload",
		"systemctl enable dcimsum.service",
		"systemctl reset-failed dcimsum.service",
		"systemctl restart dcimsum.service",
	}
	if !slices.Equal(m.Ran, ran) {
		t.Errorf("it ran\n%s\nwant\n%s", strings.Join(m.Ran, "\n"), strings.Join(ran, "\n"))
	}
	if !m.Active() || !m.Enabled() || c.Data != "/var/lib/dcimsum" || c.Listen != ":8740" || m.Asked != "http://127.0.0.1:8740" {
		t.Errorf("active %v, enabled %v, %+v, asked %s", m.Active(), m.Enabled(), c, m.Asked)
	}
	// With nothing set there is no drop-in to read past.
	if m.Read(settings) != "" {
		t.Errorf("settings with nothing set: %s", m.Read(settings))
	}
	for file, mode := range map[string]os.FileMode{"/usr/local/bin/dcimsum": 0o755, unitFile: 0o644} {
		if info, err := os.Stat(m.Path(file)); err != nil || info.Mode().Perm() != mode {
			t.Errorf("%s: %v, %v", file, info.Mode(), err)
		}
	}
	// Nothing half written is left beside them.
	for _, f := range m.Files() {
		if strings.Contains(f, "/.dcimsum-") {
			t.Errorf("%s was left", f)
		}
	}
}

// Run again it changes what is new and keeps the rest, the settings of the run before among it.
func TestInstallAgain(t *testing.T) {
	m := servicetest.New(t)
	must(t, m, "--listen", "8741", "--public-url", "https://dcim.example.com/", "--no-collect")
	if text := m.Read(settings); !strings.Contains(text, "Environment=\"DCIMSUM_LISTEN=:8741\"\nEnvironment=\"DCIMSUM_NO_COLLECT=true\"\nEnvironment=\"DCIMSUM_PUBLIC_URL=https://dcim.example.com\"\n") {
		t.Fatalf("the settings:\n%s", text)
	}

	// The same once more: nothing to write, no user to make, and a restart.
	c := must(t, m)
	want := `/usr/local/bin/dcimsum is dcimsum v0.1.0.
/etc/systemd/system/dcimsum.service is up to date.
/etc/systemd/system/dcimsum.service.d/settings.conf is up to date.
Restarted the service.
`
	// The folder the fake install made is empty, as the server of the test writes nothing in it.
	if got := strings.Replace(m.Said.String(), "Made the data folder /var/lib/dcimsum.\n", "", 1); got != want {
		t.Errorf("it said\n%swant\n%s", got, want)
	}
	if slices.ContainsFunc(m.Ran, func(l string) bool { return strings.HasPrefix(l, "useradd") }) {
		t.Errorf("it ran %q", m.Ran)
	}
	if c.Listen != ":8741" || c.PublicURL != "https://dcim.example.com" || !c.NoCollect {
		t.Errorf("the settings were not kept: %+v", c)
	}

	// Another program, which is what an update is.
	if _, err := installOf(t, m, "a newer program"); err != nil || m.Read("/usr/local/bin/dcimsum") != "a newer program" {
		t.Errorf("the update: %v, %q", err, m.Read("/usr/local/bin/dcimsum"))
	}

	// A flag changes its setting, an empty one takes it back, and the others stay.
	c = must(t, m, "--listen", "127.0.0.1:9000", "--public-url", "", "--no-collect=false")
	if c.Listen != "127.0.0.1:9000" || c.PublicURL != "" || c.NoCollect || m.Asked != "http://127.0.0.1:9000" {
		t.Errorf("%+v, asked %s", c, m.Asked)
	}
	// With the last one gone, the drop-in is gone too.
	if c = must(t, m, "--listen", ""); c.Listen != ":8740" || m.Read(settings) != "" || !strings.Contains(m.Said.String(), "every setting is at its default") {
		t.Errorf("%+v, %s, %s", c, m.Read(settings), m.Said.String())
	}
	if old, _ := filepath.Glob(m.Path(unitFile + "*/*.old*")); len(old) != 0 {
		t.Errorf("its own files were kept as someone's: %q", old)
	}
}

// Values with characters of systemd's own reach the server as they were given, and again after a
// second install read them back.
func TestOddCharactersReachTheServer(t *testing.T) {
	m := servicetest.New(t)
	data := `/srv/50% "full" \ 서버실 $HOME it's`
	must(t, m, "--data", data, "--trusted-proxies", "10.0.0.1, 192.0.2.0/24")
	c := must(t, m)
	if c.Data != data || len(c.TrustedProxies) != 2 {
		t.Errorf("%q, %v", c.Data, c.TrustedProxies)
	}
	if !strings.Contains(m.Read(settings), `ReadWritePaths="/srv/50%% \"full\" \\ 서버실 $HOME it's"`) {
		t.Errorf("%s", m.Read(settings))
	}
	if !slices.Contains(m.Ran, "systemctl restart dcimsum.service") {
		t.Errorf("%q", m.Ran)
	}
}

// A unit that someone wrote is kept beside the new one, and another one later does not push the
// first out. The unit out of a release's archive is the same as this one's, and leaves nothing.
func TestUnitOfSomeoneIsKept(t *testing.T) {
	m := servicetest.New(t)
	mine := "[Service]\nExecStart=/opt/dcimsum serve --listen :9999\n"
	m.Write(unitFile, mine)
	must(t, m)
	if m.Read(unitFile+".old") != mine || !strings.Contains(m.Said.String(), "kept as "+unitFile+".old.") {
		t.Fatalf("%q\n%s", m.Read(unitFile+".old"), m.Said.String())
	}
	// One written by this command and changed since is someone's too.
	changed := m.Read(unitFile) + "# mine\n"
	m.Write(unitFile, changed)
	must(t, m)
	if m.Read(unitFile+".old") != mine || m.Read(unitFile+".old2") != changed || strings.Contains(m.Read(unitFile), "# mine") {
		t.Fatalf("%q, %q", m.Read(unitFile+".old"), m.Read(unitFile+".old2"))
	}
	// And the same one again needs no third copy.
	m.Write(unitFile, mine)
	must(t, m)
	if m.Read(unitFile+".old3") != "" {
		t.Fatal("a copy of a copy")
	}

	m = servicetest.New(t)
	_, plain, _ := strings.Cut(installedUnit(t), "\n")
	m.Write(unitFile, plain)
	must(t, m)
	if m.Read(unitFile+".old") != "" || m.Read(unitFile) == plain {
		t.Fatal("the archive's unit was taken for someone's, or stayed")
	}
}

// installedUnit is the unit as an install writes it.
func installedUnit(t *testing.T) string {
	t.Helper()
	m := servicetest.New(t)
	must(t, m)
	return m.Read(unitFile)
}

// Settings changed by hand are left alone, and kept beside when a flag asks for another.
func TestSettingsChangedByHand(t *testing.T) {
	m := servicetest.New(t)
	must(t, m, "--listen", ":8741")
	mine := m.Read(settings) + "Environment=DCIMSUM_LOG_LEVEL=debug\nMemoryMax=1G\n"
	m.Write(settings, mine)
	if c := must(t, m); m.Read(settings) != mine || c.LogLevel != "debug" || !strings.Contains(m.Said.String(), "stays as it is") {
		t.Fatalf("%+v\n%s\n%s", c, m.Read(settings), m.Said.String())
	}
	c := must(t, m, "--listen", ":8742")
	if c.Listen != ":8742" || c.LogLevel != "debug" || m.Read(settings+".old") != mine {
		t.Fatalf("%+v\n%s", c, m.Read(settings+".old"))
	}
}

// What someone set with "systemctl edit" is how the server runs, and so where it is asked whether
// it is up.
func TestADropInOfOnesOwnCounts(t *testing.T) {
	m := servicetest.New(t)
	m.Write(unitFile+".d/override.conf", "[Service]\nEnvironment=DCIMSUM_LISTEN=192.0.2.10:9000\nEnvironment=DCIMSUM_DATA=/srv/dcim\n")
	if c := must(t, m); c.Listen != "192.0.2.10:9000" || c.Data != "/srv/dcim" || m.Asked != "http://192.0.2.10:9000" {
		t.Fatalf("%+v, asked %s", c, m.Asked)
	}
}

// A command that fails ends the install there with what it said, and the next run goes on from it.
func TestInstallCutShort(t *testing.T) {
	for _, command := range []string{"useradd", "install", "systemctl daemon-reload", "systemctl enable", "systemctl restart"} {
		m := servicetest.New(t)
		m.Fails[command] = "the disk is full"
		_, err := install(t, m, "--listen", ":8741")
		if err == nil || !strings.Contains(err.Error(), command) || !strings.Contains(err.Error(), "the disk is full") || !strings.Contains(err.Error(), "goes on from here") {
			t.Errorf("%s: %v", command, err)
		}
		if m.Active() {
			t.Errorf("%s failed and the service runs", command)
		}
		delete(m.Fails, command)
		if c := must(t, m, "--listen", ":8741"); c.Listen != ":8741" || !m.Active() || !m.Enabled() {
			t.Errorf("after %s: %+v", command, c)
		}
	}
	// A file that cannot be written says which.
	m := servicetest.New(t)
	if err := os.RemoveAll(m.Path("/etc/systemd/system")); err != nil {
		t.Fatal(err)
	}
	if _, err := install(t, m); err == nil || !strings.Contains(err.Error(), unitFile) {
		t.Errorf("no folder for the unit: %v", err)
	}
}

// A server that ends by itself, or runs without answering, is told with its own words out of the
// journal.
func TestServiceThatDoesNotComeUp(t *testing.T) {
	m := servicetest.New(t)
	m.Dies, m.Journal = true, "dcimsum: reading the certificate: permission denied\ndcimsum.service: Main process exited"
	m.Wait = m.Wait * 100
	_, err := install(t, m)
	if err == nil || !strings.Contains(err.Error(), "    dcimsum: reading the certificate: permission denied\n    dcimsum.service: Main process exited\n") {
		t.Errorf("a server that ends: %v", err)
	}
	m = servicetest.New(t)
	m.Mute = true
	if _, err = install(t, m); err == nil || !strings.Contains(err.Error(), "(nothing)") || !strings.Contains(err.Error(), "systemctl restart dcimsum") {
		t.Errorf("a server that does not answer: %v", err)
	}
}

// What would keep the service from starting, and can be seen, is told before anything is changed.
func TestNothingIsChangedForWhatCannotWork(t *testing.T) {
	cert, key := certificate(t)
	for _, c := range []struct {
		name string
		args []string
		err  string
	}{
		{"an address another program has", []string{"--listen", ":8888"}, "another program is serving on :8888 already"},
		{"an address that is not here", []string{"--listen", "192.0.2.99:80"}, "cannot assign requested address"},
		{"no port", []string{"--listen", "192.0.2.10"}, "has no port"},
		{"any port", []string{"--listen", ":0"}, "has no port"},
		{"data where the service sees another folder", []string{"--data", "/tmp/dcimsum"}, "does not see /tmp/dcimsum"},
		{"a certificate there", []string{"--tls-cert", "/var/tmp/cert.pem", "--tls-key", "/etc/key.pem"}, "does not see /var/tmp/cert.pem"},
		{"a certificate that is not there", []string{"--tls-cert", "/etc/cert.pem", "--tls-key", "/etc/key.pem"}, "reading the certificate"},
		{"a character systemd drops", []string{"--data", "/srv/a\nb"}, `DCIMSUM_DATA is "/srv/a\nb"`},
	} {
		m := servicetest.New(t)
		m.Taken[":8888"] = fmt.Errorf("listen tcp :8888: %w", syscall.EADDRINUSE)
		m.Taken["192.0.2.99:80"] = fmt.Errorf("listen tcp 192.0.2.99:80: %w", syscall.EADDRNOTAVAIL)
		before := m.Files()
		_, err := install(t, m, c.args...)
		if err == nil || !strings.Contains(err.Error(), c.err) || !strings.HasSuffix(err.Error(), "nothing was changed") {
			t.Errorf("%s: %v", c.name, err)
		}
		if len(m.Ran) > 0 || !slices.Equal(m.Files(), before) || m.Said.Len() > 0 {
			t.Errorf("%s: it ran %q, has %q and said %s", c.name, m.Ran, m.Files(), m.Said.String())
		}
	}
	// With a certificate it serves https, and is asked so.
	m := servicetest.New(t)
	m.Write("/etc/cert.pem", cert)
	m.Write("/etc/key.pem", key)
	must(t, m, "--listen", ":8443", "--tls-cert", "/etc/cert.pem", "--tls-key", "/etc/key.pem")
	if m.Asked != "https://127.0.0.1:8443" {
		t.Errorf("asked %s", m.Asked)
	}
}

// certificate is a certificate and its key, as PEM.
func certificate(t *testing.T) (cert, key string) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	b, err := x509.MarshalECPrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: b}))
}

// The service's own server has its address, which is no reason to refuse an update; another one
// that it is sent to is.
func TestItsOwnAddressIsFree(t *testing.T) {
	m := servicetest.New(t)
	must(t, m)
	m.Taken[":8740"] = syscall.EADDRINUSE
	must(t, m)
	m.Taken[":8741"] = syscall.EADDRINUSE
	if _, err := install(t, m, "--listen", ":8741"); err == nil || !strings.Contains(err.Error(), ":8741 already") {
		t.Fatalf("%v", err)
	}
	if !m.Active() || strings.Contains(m.Read(settings), "8741") {
		t.Fatal("the refused install changed something")
	}
}

// An account that is there is used, whatever of it there is.
func TestUserAndGroup(t *testing.T) {
	m := servicetest.New(t)
	m.Groups["dcimsum"] = true
	must(t, m)
	if want := "useradd --system --home-dir /var/lib/dcimsum --shell /usr/sbin/nologin --gid dcimsum dcimsum"; m.Ran[0] != want {
		t.Errorf("with the group there: %s", m.Ran[0])
	}
	m = servicetest.New(t)
	m.Users["dcimsum"] = true
	must(t, m)
	if m.Ran[0] != "groupadd --system dcimsum" {
		t.Errorf("with the user there: %s", m.Ran[0])
	}
	// Where nologin is not in /usr/sbin.
	m = servicetest.New(t)
	if err := os.Remove(m.Path("/usr/sbin/nologin")); err != nil {
		t.Fatal(err)
	}
	m.Write("/usr/bin/nologin", "")
	must(t, m)
	if !strings.Contains(m.Ran[0], "--shell /usr/bin/nologin") {
		t.Errorf("%s", m.Ran[0])
	}
}

// A data folder with something in it keeps its owner, and a new disk's empty root is given away.
func TestDataFolderThatIsThere(t *testing.T) {
	m := servicetest.New(t)
	m.Write("/srv/dcim/dcimsum.db", "data")
	must(t, m, "--data", "/srv/dcim")
	if slices.ContainsFunc(m.Ran, func(l string) bool { return strings.HasPrefix(l, "install") }) {
		t.Errorf("a folder in use was given to another user: %q", m.Ran)
	}
	m = servicetest.New(t)
	if err := os.MkdirAll(m.Path("/srv/disk/lost+found"), 0o700); err != nil {
		t.Fatal(err)
	}
	must(t, m, "--data", "/srv/disk")
	if !slices.Contains(m.Ran, "install -d -m 0700 -o dcimsum -g dcimsum -- /srv/disk") {
		t.Errorf("%q", m.Ran)
	}
}

// A link at the program's place is replaced by a copy: the service does not see a home.
func TestProgramIsACopy(t *testing.T) {
	m := servicetest.New(t)
	m.Write("/home/ann/.local/bin/dcimsum", "a program")
	if err := os.Symlink(m.Path("/home/ann/.local/bin/dcimsum"), m.Path("/usr/local/bin/dcimsum")); err != nil {
		t.Fatal(err)
	}
	must(t, m)
	if info, err := os.Lstat(m.Path("/usr/local/bin/dcimsum")); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("%v, %v", info.Mode(), err)
	}
}

// Without systemd, or without being root, there is nothing to begin with; systemd first, since
// being root would not help then.
func TestReady(t *testing.T) {
	m := servicetest.New(t)
	if err := m.Ready(); err != nil {
		t.Fatal(err)
	}
	m.UID = 1000
	if err := m.Ready(); err != service.ErrNotRoot {
		t.Fatalf("%v", err)
	}
	if err := os.RemoveAll(m.Path("/run/systemd")); err != nil {
		t.Fatal(err)
	}
	if err := m.Ready(); err != service.ErrNoSystemd {
		t.Fatalf("%v", err)
	}
}

// Removing takes out what installing put in, and names what stays with the command for each.
func TestRemove(t *testing.T) {
	m := servicetest.New(t)
	if err := m.Remove(); err != nil || m.Said.String() != "There is no dcimsum service here.\n" || len(m.Ran) > 0 {
		t.Fatalf("with none there: %v, %s, %q", err, m.Said.String(), m.Ran)
	}
	must(t, m, "--listen", ":8741")
	m.Fresh()
	if err := m.Remove(); err != nil {
		t.Fatal(err)
	}
	want := `Stopped the service. It does not start with the machine any more.
Removed /etc/systemd/system/dcimsum.service.
Removed /etc/systemd/system/dcimsum.service.d/settings.conf.

What stays, and the command that removes it:

  the data      sudo rm -rf /var/lib/dcimsum
  the user      sudo userdel dcimsum
  the program   sudo rm /usr/local/bin/dcimsum
`
	if m.Said.String() != want {
		t.Errorf("it said\n%swant\n%s", m.Said.String(), want)
	}
	if m.Active() || m.Enabled() || !slices.Contains(m.Ran, "systemctl daemon-reload") {
		t.Errorf("active %v, enabled %v, ran %q", m.Active(), m.Enabled(), m.Ran)
	}
	if left, _ := filepath.Glob(m.Path("/etc/systemd/system/*")); len(left) > 0 {
		t.Errorf("left: %q", left)
	}
	if _, err := os.Stat(m.Path("/var/lib/dcimsum")); err != nil || m.Read("/usr/local/bin/dcimsum") == "" {
		t.Errorf("the data or the program went too: %v", err)
	}
	// And it can be put back.
	must(t, m)
}

// What someone wrote stays when the service goes, and is named; so is the folder the data is in.
func TestRemoveKeepsWhatIsSomeones(t *testing.T) {
	m := servicetest.New(t)
	must(t, m, "--data", "/srv/server room")
	m.Write(unitFile+".d/override.conf", "[Service]\nMemoryMax=1G\n")
	changed := m.Read(unitFile) + "# mine\n"
	m.Write(unitFile, changed)
	m.Fresh()
	if err := m.Remove(); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"  the data      sudo rm -rf '/srv/server room'\n", "  your own      sudo rm " + unitFile + ".old\n", "  your own      sudo rm " + unitFile + ".d/override.conf\n"} {
		if !strings.Contains(m.Said.String(), line) {
			t.Errorf("no %q in\n%s", line, m.Said.String())
		}
	}
	if m.Read(unitFile+".old") != changed || m.Read(unitFile) != "" {
		t.Error("the changed unit was not kept")
	}
	// Only dcimsum's own files are named in a folder that has others too: the command is there to be
	// pasted.
	m = servicetest.New(t)
	for _, f := range []string{"dcimsum.db", "dcimsum.db-wal", "secret.key", "backups/dcimsum-auto-20261218-180000.db", "photos/rack.jpg"} {
		m.Write("/srv/"+f, "x")
	}
	must(t, m, "--data", "/srv")
	m.Fresh()
	if err := m.Remove(); err != nil || !strings.Contains(m.Said.String(), "  the data      sudo rm -rf /srv/backups /srv/dcimsum.db /srv/dcimsum.db-wal /srv/secret.key\n") {
		t.Errorf("%v\n%s", err, m.Said.String())
	}
	// A stopped service has no process to ask, and the settings say where its data is.
	m = servicetest.New(t)
	must(t, m, "--data", "/srv/dcim")
	if _, err := m.Run("systemctl", "stop", "dcimsum.service"); err != nil {
		t.Fatal(err)
	}
	m.Fresh()
	if err := m.Remove(); err != nil || !strings.Contains(m.Said.String(), "rm -rf /srv/dcim\n") {
		t.Errorf("%v\n%s", err, m.Said.String())
	}
}

// A database and a key elsewhere come as files that only root reads; the service's user gets to read
// them through its group, and one that someone else arranged is left as it is.
func TestFilesLent(t *testing.T) {
	m := servicetest.New(t)
	m.Write("/etc/dcimsum/database-url", "postgres://dcimsum:pw@db.example.com/dcim\n")
	m.Write("/etc/dcimsum/key", "a key\n")
	must(t, m, "--database-url-file", "/etc/dcimsum/database-url", "--secret-key-file", "/etc/dcimsum/key")
	if strings.Contains(strings.Join(m.Ran, "\n"), "chgrp") {
		t.Errorf("files that others may read were changed: %q", m.Ran)
	}
	if text := m.Read("/etc/systemd/system/dcimsum.service.d/settings.conf"); !strings.Contains(text, `"DCIMSUM_DATABASE_URL_FILE=/etc/dcimsum/database-url"`) || !strings.Contains(text, `"DCIMSUM_SECRET_KEY_FILE=/etc/dcimsum/key"`) || strings.Contains(text, "pw") {
		t.Errorf("the settings: %s", text)
	}
	if os.Getuid() != 0 || os.Getgid() != 0 {
		t.Skip("a file of root's takes root")
	}
	// Closed to all but root, and to all but root and its group, in which the service's user is not.
	for f, mode := range map[string]os.FileMode{"/etc/dcimsum/database-url": 0o600, "/etc/dcimsum/key": 0o640} {
		if err := os.Chmod(m.Path(f), mode); err != nil {
			t.Fatal(err)
		}
	}
	m.Fresh()
	must(t, m)
	for _, want := range []string{"chgrp dcimsum -- /etc/dcimsum/database-url", "chmod g+r -- /etc/dcimsum/database-url", "chgrp dcimsum -- /etc/dcimsum/key", "chmod g+r -- /etc/dcimsum/key"} {
		if !slices.Contains(m.Ran, want) {
			t.Errorf("%q was not run: %q", want, m.Ran)
		}
	}
	if !strings.Contains(m.Said.String(), "Let the group dcimsum read /etc/dcimsum/key.") {
		t.Errorf("it said %s", m.Said.String())
	}
}

// A second server on the database of another is in place once it stands by.
func TestStandbyIsInPlace(t *testing.T) {
	m := servicetest.New(t)
	m.Standby = true
	must(t, m)
	if !strings.Contains(m.Said.String(), "It stands by") {
		t.Errorf("it said %s", m.Said.String())
	}
}
