package config

import (
	"io"
	"path/filepath"
	"strings"
	"testing"
)

func TestFlagsWinOverEnvironment(t *testing.T) {
	c, err := Parse([]string{"--listen", "127.0.0.1:9000"}, []string{"DCIMSUM_LISTEN=:1", "DCIMSUM_DATA=/srv/d", "PATH=/bin"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:9000" || c.Data != "/srv/d" {
		t.Fatalf("%+v", c)
	}
}

func TestUnknownIsRefused(t *testing.T) {
	// A typo in a variable name stops the start instead of being ignored.
	_, err := Parse(nil, []string{"DCIMSUM_PUBLIC_ULR=https://x"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "DCIMSUM_PUBLIC_ULR") {
		t.Fatalf("got %v", err)
	}
	if _, err := Parse([]string{"--lisen", ":1"}, nil, io.Discard); err == nil {
		t.Fatal("an unknown flag was accepted")
	}
}

func TestOtherPartsNamesAreLeftAlone(t *testing.T) {
	// The command line's sign-in and the install scripts' settings may be set in the shell that
	// starts the server.
	env := []string{"DCIMSUM_SERVER=https://x", "DCIMSUM_TOKEN=dcs_x", "DCIMSUM_VERSION=v0.1.0", "DCIMSUM_BIN_DIR=/opt/bin", "DCIMSUM_BASE_URL=file:///r", "DCIMSUM_NO_PATH=1"}
	if _, err := Parse(nil, env, io.Discard); err != nil {
		t.Fatal(err)
	}
}

func TestChecks(t *testing.T) {
	for _, args := range [][]string{
		{"--public-url", "dcim.example.com"},
		{"--public-url", "https://x.example/sub"},
		{"--trusted-proxies", "10.0.0.0/33"},
		{"--tls-cert", "a.pem"},
		{"--log-format", "xml"},
	} {
		if _, err := Parse(args, nil, io.Discard); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
	c, err := Parse([]string{"--trusted-proxies", "10.0.0.1, 192.168.0.0/16", "--public-url", "https://dcim.example.com/"}, nil, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.TrustedProxies) != 2 || c.TrustedProxies[0].String() != "10.0.0.1/32" || c.PublicURL != "https://dcim.example.com" {
		t.Fatalf("%+v", c)
	}
}

func TestDefaultDataOnEverySystem(t *testing.T) {
	env := func(kv ...string) func(string) string {
		return func(k string) string {
			for i := 0; i+1 < len(kv); i += 2 {
				if kv[i] == k {
					return kv[i+1]
				}
			}
			return ""
		}
	}
	for _, c := range []struct {
		name, goos string
		root       bool
		env        func(string) string
		home, want string
	}{
		{"linux root", "linux", true, env("XDG_DATA_HOME", "/x"), "/root", "/var/lib/dcimsum"},
		{"linux person", "linux", false, env(), "/home/ann", "/home/ann/.local/share/dcimsum"},
		{"linux XDG", "linux", false, env("XDG_DATA_HOME", "/srv/xdg"), "/home/ann", "/srv/xdg/dcimsum"},
		// XDG says to ignore a relative XDG_DATA_HOME.
		{"linux relative XDG", "linux", false, env("XDG_DATA_HOME", "xdg"), "/home/ann", "/home/ann/.local/share/dcimsum"},
		{"linux no home", "linux", false, env(), "", "dcimsum-data"},
		{"freebsd person", "freebsd", false, env(), "/home/ann", "/home/ann/.local/share/dcimsum"},
		{"macos person", "darwin", false, env("XDG_DATA_HOME", "/x"), "/Users/ann", "/Users/ann/Library/Application Support/dcimsum"},
		{"macos root", "darwin", true, env(), "/var/root", "/Library/Application Support/dcimsum"},
		{"windows", "windows", false, env("LOCALAPPDATA", `C:\Users\ann\AppData\Local`), `C:\Users\ann`, `C:\Users\ann\AppData\Local\dcimsum`},
		// The SYSTEM account of a service manager has a LocalAppData of its own.
		{"windows system", "windows", false, env("LOCALAPPDATA", `C:\Windows\system32\config\systemprofile\AppData\Local\`), "", `C:\Windows\system32\config\systemprofile\AppData\Local\dcimsum`},
		{"windows no LOCALAPPDATA", "windows", false, env(), `C:\Users\ann`, `C:\Users\ann\AppData\Local\dcimsum`},
		{"windows nothing", "windows", false, env(), "", "dcimsum-data"},
	} {
		if got := defaultData(c.goos, c.root, c.env, c.home); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestDefaultDataHere(t *testing.T) {
	// On the system the test runs on, the folder is absolute: a relative one would move with the
	// folder the server is started from.
	if d := DefaultData(); !filepath.IsAbs(d) {
		t.Fatalf("%q is not absolute", d)
	}
}

func TestAPortAloneIsAnAddress(t *testing.T) {
	for in, want := range map[string]string{"8741": ":8741", ":8741": ":8741", "127.0.0.1:8741": "127.0.0.1:8741", "87410": "87410"} {
		c, err := Parse([]string{"--listen", in}, nil, io.Discard)
		if err != nil || c.Listen != want {
			t.Errorf("--listen %s serves on %v, want %s (%v)", in, c, want, err)
		}
	}
}
