package config

import (
	"flag"
	"io"
	"path/filepath"
	"reflect"
	"slices"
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
		{"--public-url", "https://x.example/a b"},
		{"--public-url", "https://x.example/../a"},
		{"--public-url", "https://x.example/%2e%2e"},
		{"--public-url", "https://x.example/dcim?x=1"},
		{"--public-url", "https://x.example/dcim#x"},
		{"--public-url", "https://kim@x.example/dcim"},
		{"--public-url", "https://x.example/api"},
		{"--public-url", "https://x.example/metrics/dcim"},
		{"--public-url", "https://x.example/a//b"},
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

func TestDefaultDataOfEveryUser(t *testing.T) {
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
		name       string
		root       bool
		env        func(string) string
		home, want string
	}{
		{"root", true, env("XDG_DATA_HOME", "/x"), "/root", "/var/lib/dcimsum"},
		{"person", false, env(), "/home/ann", "/home/ann/.local/share/dcimsum"},
		{"XDG", false, env("XDG_DATA_HOME", "/srv/xdg"), "/home/ann", "/srv/xdg/dcimsum"},
		// XDG says to ignore a relative XDG_DATA_HOME.
		{"relative XDG", false, env("XDG_DATA_HOME", "xdg"), "/home/ann", "/home/ann/.local/share/dcimsum"},
		{"no home", false, env(), "", "dcimsum-data"},
	} {
		if got := defaultData(c.root, c.env, c.home); got != c.want {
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

// What "service install" does with the settings: those given now win over the kept ones, one given
// empty goes back to its default, and what is left is written out for the server to read again.
func TestSettingsKeptForAService(t *testing.T) {
	read := func(kept []string, args ...string) (*Config, []string) {
		t.Helper()
		fs := flag.NewFlagSet("x", flag.ContinueOnError)
		f := AddFlags(fs, "/var/lib/dcimsum")
		if err := fs.Parse(args); err != nil {
			t.Fatal(err)
		}
		f.TakeBack()
		if err := f.SetEnv(kept); err != nil {
			t.Fatal(err)
		}
		c, err := f.Config()
		if err != nil {
			t.Fatal(err)
		}
		return c, f.Env()
	}
	for _, c := range []struct {
		name       string
		kept, args []string
		want       []string
	}{
		{"nothing given", nil, nil, nil},
		{"a default given is no setting", nil, []string{"--listen", ":8740", "--no-collect=false"}, nil},
		{"as the server reads them", nil, []string{"--listen", "8741", "--public-url", "https://dcim.example.com/", "--no-collect"},
			[]string{"DCIMSUM_LISTEN=:8741", "DCIMSUM_NO_COLLECT=true", "DCIMSUM_PUBLIC_URL=https://dcim.example.com"}},
		{"kept, and one changed", []string{"DCIMSUM_LISTEN=:8741", "DCIMSUM_LOG_LEVEL=debug"}, []string{"--listen", ":8742"},
			[]string{"DCIMSUM_LISTEN=:8742", "DCIMSUM_LOG_LEVEL=debug"}},
		{"taken back", []string{"DCIMSUM_LISTEN=:8741", "DCIMSUM_DATA=/srv/x", "DCIMSUM_TRUSTED_PROXIES=127.0.0.1"}, []string{"--listen", "", "--data=", "--trusted-proxies", ""}, nil},
		{"a key someone put there", []string{"DCIMSUM_SECRET_KEY=a2V5", "HTTPS_PROXY=http://192.0.2.1:3128"}, nil, []string{"DCIMSUM_SECRET_KEY=a2V5"}},
	} {
		first, env := read(c.kept, c.args...)
		if !slices.Equal(env, c.want) {
			t.Errorf("%s: %q, want %q", c.name, env, c.want)
		}
		// The server that gets them has the same settings, and an install with nothing new to say
		// writes the same again.
		served, err := Parse(nil, append([]string{"DCIMSUM_DATA=/var/lib/dcimsum"}, env...), io.Discard)
		if err != nil || !reflect.DeepEqual(served, first) {
			t.Errorf("%s: the server has %+v (%v), not %+v", c.name, served, err, first)
		}
		if _, again := read(env); !slices.Equal(again, env) {
			t.Errorf("%s: a second time: %q, want %q", c.name, again, env)
		}
	}
}

func TestBasePath(t *testing.T) {
	for given, want := range map[string]string{
		"": "", "https://dcim.example.com": "", "https://dcim.example.com/": "",
		"https://example.com/dcim": "/dcim", "https://example.com/dcim/": "/dcim", "https://example.com:8443/rooms/dc-1": "/rooms/dc-1",
		// It begins as a name of dcimsum's own and is another.
		"https://example.com/apis": "/apis",
	} {
		c, err := Parse([]string{"--public-url", given}, nil, io.Discard)
		if err != nil || c.BasePath() != want {
			t.Errorf("%s: %v, %v", given, c, err)
		}
	}
	// A browser would look for the pages' files at a server of the name dcim.
	for _, given := range []string{"https://example.com//dcim", "https://example.com///", "https://example.com/a//b"} {
		if _, err := Parse([]string{"--public-url", given}, nil, io.Discard); err == nil {
			t.Errorf("%s is taken", given)
		}
	}
}
