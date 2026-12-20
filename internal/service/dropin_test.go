package service

import (
	"slices"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/config"
)

// A value with the characters that mean something to systemd goes into the file escaped, and is
// read back as it was. The written forms are what systemd 239 to 262 read as the value, seen with
// systemd-analyze verify at its debug level.
func TestValuesAreEscaped(t *testing.T) {
	for value, want := range map[string]string{
		`DCIMSUM_LISTEN=:8741`:                       `"DCIMSUM_LISTEN=:8741"`,
		`DCIMSUM_DATA=/srv/server room`:              `"DCIMSUM_DATA=/srv/server room"`,
		`DCIMSUM_DATA=/srv/50%/%h`:                   `"DCIMSUM_DATA=/srv/50%%/%%h"`,
		`DCIMSUM_DATA=/srv/a"b"\c\\n`:                `"DCIMSUM_DATA=/srv/a\"b\"\\c\\\\n"`,
		`DCIMSUM_DATA=/srv/it's $HOME;#`:             `"DCIMSUM_DATA=/srv/it's $HOME;#"`,
		`DCIMSUM_DATA=/srv/서버실`:                      `"DCIMSUM_DATA=/srv/서버실"`,
		`DCIMSUM_TRUSTED_PROXIES=10.0.0.1, 10.0.0.2`: `"DCIMSUM_TRUSTED_PROXIES=10.0.0.1, 10.0.0.2"`,
	} {
		if got := word(value); got != want {
			t.Errorf("%s is written as %s, want %s", value, got, want)
		}
		if got := ReadEnv("[Service]\nEnvironment=" + word(value) + "\n"); !slices.Equal(got, []string{value}) {
			t.Errorf("%s is read back as %q", value, got)
		}
	}
	for value, ok := range map[string]bool{"/srv/a b": true, "/srv/a\nb": false, "/srv/\x07": false, "/srv/\xff": false} {
		if writable(value) != ok {
			t.Errorf("%q: %v", value, !ok)
		}
	}
}

// The file is also read as a person may have written it.
func TestReadEnvOfAPerson(t *testing.T) {
	got := ReadEnv(`# Environment=DCIMSUM_LISTEN=:1
[Service]
Environment=DCIMSUM_LISTEN=:2 'HTTPS_PROXY=http://proxy.example.com:3128'
 Environment = "A=b c"\
   D=e\sf
EnvironmentFile=/etc/dcimsum/key.env
Environment=
Environment=DCIMSUM_LISTEN=:3 NAME="x y"z
`)
	if want := []string{"DCIMSUM_LISTEN=:3", "NAME=x yz"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	got = ReadEnv("Environment=DCIMSUM_LISTEN=:2 'HTTPS_PROXY=http://proxy.example.com:3128'\n Environment = \"A=b c\"\\\n   D=e\\sf\n")
	if want := []string{"DCIMSUM_LISTEN=:2", "HTTPS_PROXY=http://proxy.example.com:3128", "A=b c", "D=e f"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

// A file is this command's own as long as nobody changed a character of it.
func TestSignature(t *testing.T) {
	text := signed("[Service]\nEnvironment=A=b\n")
	if !untouched(text) {
		t.Error("a file as it was written is taken for someone's")
	}
	for _, other := range []string{"", "\n", signature, "[Service]\nEnvironment=A=b\n", strings.Replace(text, "A=b", "A=c", 1), text + "\n", "\n" + text} {
		if untouched(other) {
			t.Errorf("%q is taken for this command's own", other)
		}
	}
}

// What the unit does not allow by itself, the drop-in allows when a setting asks for it, and only
// then.
func TestDropInAllowsWhatASettingNeeds(t *testing.T) {
	for _, c := range []struct {
		name         string
		c            config.Config
		systemd      int
		env          []string
		has, hasNot  []string
		nothingAtAll bool
	}{
		{name: "nothing set", c: config.Config{Data: DataDir, Listen: ":8740"}, systemd: 255, nothingAtAll: true},
		{name: "a version that is not known", c: config.Config{Data: DataDir, Listen: ":8740"}, nothingAtAll: true},
		{name: "a port as any", c: config.Config{Data: DataDir, Listen: ":8741"}, env: []string{"DCIMSUM_LISTEN=:8741"},
			has: []string{`Environment="DCIMSUM_LISTEN=:8741"`}, hasNot: []string{"CAP_", "[Unit]", "ReadWritePaths", "ProtectHome", "SystemCallFilter"}},
		{name: "a port of root's", c: config.Config{Data: DataDir, Listen: "192.0.2.10:80"},
			has: []string{"\nCapabilityBoundingSet=CAP_NET_BIND_SERVICE\n", "\nAmbientCapabilities=CAP_NET_BIND_SERVICE\n"}},
		{name: "a port of root's by its name", c: config.Config{Data: DataDir, Listen: ":https"}, has: []string{"\nAmbientCapabilities=CAP_NET_BIND_SERVICE\n"}},
		{name: "a folder elsewhere", c: config.Config{Data: "/srv/50% full", Listen: ":8740"},
			has: []string{"[Unit]\nRequiresMountsFor=\"/srv/50%% full\"\n", "\nStateDirectory=\n", "\nReadWritePaths=\"/srv/50%% full\"\n"}, hasNot: []string{"ProtectHome"}},
		{name: "a folder in a home", c: config.Config{Data: "/home/dcimsum", Listen: ":8740"}, has: []string{"\nReadWritePaths=\"/home/dcimsum\"\n", "\nProtectHome=read-only\n"}},
		{name: "a certificate in a home", c: config.Config{Data: DataDir, Listen: ":8740", TLSCert: "/root/cert.pem", TLSKey: "/etc/ssl/key.pem"},
			has: []string{"\nProtectHome=read-only\n"}, hasNot: []string{"ReadWritePaths"}},
		{name: "a folder with a name like a home", c: config.Config{Data: "/home2/dcimsum", Listen: ":8740"}, hasNot: []string{"ProtectHome"}},
		{name: "a systemd without the group of calls", c: config.Config{Data: DataDir, Listen: ":8740"}, systemd: 237, has: []string{"\nSystemCallFilter=\n"}},
		{name: "the first one with it", c: config.Config{Data: DataDir, Listen: ":8740"}, systemd: 239, nothingAtAll: true},
	} {
		got := dropIn(c.env, &c.c, c.systemd)
		if c.nothingAtAll && got != "" {
			t.Errorf("%s: %s", c.name, got)
		}
		for _, want := range c.has {
			if !strings.Contains(got, want) {
				t.Errorf("%s: no %q in\n%s", c.name, want, got)
			}
		}
		for _, not := range c.hasNot {
			if strings.Contains(got, not) {
				t.Errorf("%s: %q in\n%s", c.name, not, got)
			}
		}
	}
}

// The unit and the constants name the same things.
func TestUnitNamesWhatTheCodeDoes(t *testing.T) {
	for _, line := range []string{"User=" + User, "Group=" + User, "ExecStart=" + BinaryPath + " serve", "Environment=DCIMSUM_DATA=" + DataDir, "StateDirectory=" + strings.TrimPrefix(DataDir, "/var/lib/"), "StateDirectoryMode=0700"} {
		if !strings.Contains(unit, "\n"+line+"\n") {
			t.Errorf("the unit has no line %s", line)
		}
	}
}
