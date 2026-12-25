package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/gateway/site"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// tokenFile is a file with the token of a gateway.
func tokenFile(t *testing.T) (token, file string) {
	t.Helper()
	token, _, _ = auth.NewGatewayToken()
	file = filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return token, file
}

// What it is started with is looked at before it does anything, and the token is in no word that it says.
func TestGatewaySettings(t *testing.T) {
	token, file := tokenFile(t)
	cut := filepath.Join(t.TempDir(), "cut")
	if err := os.WriteFile(cut, []byte(token[:20]), 0o600); err != nil {
		t.Fatal(err)
	}
	refused := func(want string, env []string, args ...string) {
		t.Helper()
		for _, kv := range env {
			k, v, _ := strings.Cut(kv, "=")
			t.Setenv(k, v)
			defer os.Unsetenv(k)
		}
		out, errs, code := cli(t, "", append([]string{"gateway"}, args...)...)
		if code == 0 || out != "" || !strings.Contains(errs, want) {
			t.Errorf("%q with %q: %d %q, want %q", args, env, code, errs, want)
		}
		if strings.Contains(errs, token[8:20]) {
			t.Errorf("the token is in %q", errs)
		}
	}
	data := []string{"--data", t.TempDir()}
	refused("name the server", nil, append(data, "--token-file", file)...)
	refused("give the token", nil, append(data, "--server", "https://dcim.example.com")...)
	refused("is not encrypted", nil, append(data, "--server", "http://dcim.example.com", "--token-file", file)...)
	// One that is cut off or broken by a space begins as it should, and saying how it begins helps nobody.
	refused("not whole, or has a space in it", nil, append(data, "--server", "https://dcim.example.com", "--token-file", cut)...)
	refused("not whole, or has a space in it", []string{"DCIMSUM_GATEWAY_TOKEN=" + token[:20]}, append(data, "--server", "https://dcim.example.com")...)
	refused("not whole, or has a space in it", []string{"DCIMSUM_GATEWAY_TOKEN=" + token[:20] + " " + token[20:]}, append(data, "--server", "https://dcim.example.com")...)
	refused("begins with dcg_", []string{"DCIMSUM_GATEWAY_TOKEN=dcs_" + token[4:]}, append(data, "--server", "https://dcim.example.com")...)
	refused("use one of them", []string{"DCIMSUM_GATEWAY_TOKEN=" + token}, append(data, "--server", "https://dcim.example.com", "--token-file", file)...)
	refused("--allow", nil, append(data, "--server", "https://dcim.example.com", "--token-file", file, "--allow", "rack 12")...)
	refused("DCIMSUM_GATEWAY_ALOW is not a setting", []string{"DCIMSUM_GATEWAY_ALOW=10.0.0.0/8"}, append(data, "--server", "https://dcim.example.com", "--token-file", file)...)
	refused("--log-format", nil, append(data, "--server", "https://dcim.example.com", "--token-file", file, "--log-format", "xml")...)
	refused("install or remove", nil, "start")

	if out, errs, code := cli(t, "", "gateway", "-h"); code != 0 || !strings.Contains(out+errs, "dcimsum gateway install") || !strings.Contains(out+errs, "-token-file") {
		t.Errorf("%d %s %s", code, out, errs)
	}
}

// The settings out of the environment are those of the flags, a flag goes before its variable, and the variables of a
// server on the same machine are passed over.
func TestGatewayEnvironment(t *testing.T) {
	token, file := tokenFile(t)
	fs, g := gatewaySet()
	if err := fs.Parse([]string{"--allow", "10.20.0.0/16", "--allow", "10.30.0.7"}); err != nil {
		t.Fatal(err)
	}
	if err := g.env(fs, []string{"PATH=/bin", "DCIMSUM_GATEWAY_SERVER=https://one.example.com,https://two.example.com", "DCIMSUM_GATEWAY_TOKEN=" + token + "\n", "DCIMSUM_GATEWAY_ALLOW=10.0.0.0/8",
		"DCIMSUM_LISTEN=:8740", "DCIMSUM_PUBLIC_URL=https://dcim.example.com", "DCIMSUM_LOG_LEVEL=debug", "DCIMSUM_DATA=/data"}); err != nil {
		t.Fatal(err)
	}
	o, err := g.options()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(o.Servers, " "); got != "https://one.example.com https://two.example.com" || len(o.Allow) != 2 || g.level != "debug" || o.Data != "/data" {
		t.Errorf("%q %v %q %q", got, o.Allow, g.level, o.Data)
	}
	if got, err := o.Token(); err != nil || got != token {
		t.Errorf("another token: %v", err)
	}
	// One that is put into the file later is taken at the next try.
	g.token, g.tokenFile = "", file
	another, _, _ := auth.NewGatewayToken()
	if err := os.WriteFile(file, []byte(another), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := o.Token(); err != nil || got != another {
		t.Errorf("the token before: %v", err)
	}
	fs, g = gatewaySet()
	if err := g.env(fs, []string{"DCIMSUM_GATEWAY_INSECURE=perhaps"}); err == nil {
		t.Error("a value that is none")
	}
	if err := g.env(fs, []string{"DCIMSUM_GATEWAY_DATA=/data"}); err == nil || !strings.Contains(err.Error(), "DCIMSUM_GATEWAY_DATA") {
		t.Errorf("a variable that is not read is passed over: %v", err)
	}
}

// The commands of the page, on a machine with systemd: the token is in a file of the service's own and in no line, and
// the settings are kept for the next time.
func TestGatewayInstall(t *testing.T) {
	m := onMachine(t)
	token, file := tokenFile(t)
	m.Journal = `level=INFO msg="connected to http://dcim.example.com:8740 as Busan, and goes to 10.20.0.0/16" server_version=0.10.0`
	out, errs, code := cli(t, "", "gateway", "install", "--server", "http://dcim.example.com:8740", "--insecure", "--token-file", file, "--allow", "10.20.0.0/16", "--allow", "10.30.0.0/16")
	if code != 0 || errs != "" || !strings.Contains(out, "Started the gateway") || !strings.HasSuffix(out, "It is connected.\n") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	const unit, settings, kept = "/etc/systemd/system/dcimsum-gateway.service", "/etc/systemd/system/dcimsum-gateway.service.d/settings.conf", "/var/lib/dcimsum-gateway/token"
	if got := m.Read(kept); got != token+"\n" {
		t.Errorf("the token is %d bytes in %s", len(got), kept)
	}
	if st, err := os.Stat(m.Path(kept)); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", st, err)
	}
	for _, text := range []string{out, m.Read(unit), m.Read(settings), strings.Join(m.Ran, "\n")} {
		if strings.Contains(text, token[4:12]) {
			t.Errorf("the token is in %s", text)
		}
	}
	for _, want := range []string{"DCIMSUM_GATEWAY_SERVER=http://dcim.example.com:8740", "DCIMSUM_GATEWAY_ALLOW=10.20.0.0/16,10.30.0.0/16", "DCIMSUM_GATEWAY_INSECURE=true"} {
		if !strings.Contains(m.Read(settings), `Environment="`+want+"\"\n") {
			t.Errorf("no %s in\n%s", want, m.Read(settings))
		}
	}
	if !m.GatewayActive() || !m.GatewayEnabled() || m.Active() || m.Enabled() || !m.Users["dcimsum-gateway"] || m.Users["dcimsum"] {
		t.Error("another service than that of the gateway was changed")
	}

	// After an update, without a flag: all is as it was. With one, the others are as they were.
	m.Fresh()
	before := m.Read(settings)
	out, errs, code = cli(t, "", "gateway", "install")
	if code != 0 || !strings.Contains(out, "Restarted the gateway") || m.Read(settings) != before || m.Read(kept) != token+"\n" {
		t.Errorf("%d %s %s\n%s", code, out, errs, m.Read(settings))
	}
	m.Write(settings, m.Read(settings)+"Environment=HTTPS_PROXY=http://proxy.example.com:3128\n")
	another, file := tokenFile(t)
	out, errs, code = cli(t, "", "gateway", "install", "--token-file", file, "--allow", "10.40.0.0/16")
	if code != 0 || m.Read(kept) != another+"\n" {
		t.Errorf("%d %s %s", code, out, errs)
	}
	for _, want := range []string{"HTTPS_PROXY=http://proxy.example.com:3128", "DCIMSUM_GATEWAY_ALLOW=10.40.0.0/16", "DCIMSUM_GATEWAY_INSECURE=true"} {
		if !strings.Contains(m.Read(settings), `Environment="`+want+"\"\n") {
			t.Errorf("no %s in\n%s", want, m.Read(settings))
		}
	}

	// A server that is away is no failure of the install; a gateway that does not run is.
	m.Journal = `level=WARN msg="no connection to the server; trying again" why="connection refused"`
	if out, errs, code = cli(t, "", "gateway", "install"); code != 0 || !strings.Contains(out, "not connected yet") || !strings.Contains(out, "connection refused") {
		t.Errorf("%d %s %s", code, out, errs)
	}
	m.Dies, m.Journal = true, "dcimsum: --allow: nonsense"
	if out, errs, code = cli(t, "", "gateway", "install"); code != 1 || !strings.Contains(errs, "does not run") || !strings.Contains(errs, "nonsense") {
		t.Errorf("%d %s %s", code, out, errs)
	}
	m.Dies = false

	// Removed, with its token, and not with what is somebody's to decide.
	m.Write("/var/lib/dcimsum-gateway/gateway/kept-0123456789abcdef-000000000001.log", "x")
	out, errs, code = cli(t, "", "gateway", "remove")
	if code != 0 || m.Read(unit) != "" || m.Read(settings) != "" || m.Read(kept) != "" || m.GatewayActive() || m.GatewayEnabled() {
		t.Errorf("%d %s %s", code, out, errs)
	}
	if !strings.Contains(out, "sudo rm -rf /var/lib/dcimsum-gateway\n") || m.Read("/var/lib/dcimsum-gateway/gateway/kept-0123456789abcdef-000000000001.log") != "x" || m.Read("/usr/local/bin/dcimsum") == "" {
		t.Errorf("%s", out)
	}
	if out, _, code = cli(t, "", "gateway", "remove"); code != 0 || !strings.Contains(out, "There is no dcimsum-gateway service here") {
		t.Errorf("%d %s", code, out)
	}
}

// Whoever has the server on the same machine keeps the program of it when the gateway goes.
func TestGatewayBesideTheServer(t *testing.T) {
	m := onMachine(t)
	_, file := tokenFile(t)
	if out, errs, code := cli(t, "", "service", "install"); code != 0 {
		t.Fatal(out, errs)
	}
	m.Journal = "connected to https://dcim.example.com as Busan"
	if out, errs, code := cli(t, "", "gateway", "install", "--server", "https://dcim.example.com", "--token-file", file); code != 0 || strings.Contains(m.Read("/etc/systemd/system/dcimsum-gateway.service.d/settings.conf"), "INSECURE") {
		t.Fatal(out, errs)
	}
	out, errs, code := cli(t, "", "gateway", "remove")
	if code != 0 || strings.Contains(out, "sudo rm /usr/local/bin/dcimsum") || !m.Active() || !m.Enabled() {
		t.Errorf("%d %s %s", code, out, errs)
	}
	if out, errs, code = cli(t, "", "gateway", "install", "--server", "https://dcim.example.com", "--token-file", file); code != 0 {
		t.Fatal(out, errs)
	}
	if out, _, code = cli(t, "", "service", "remove"); code != 0 || strings.Contains(out, "sudo rm /usr/local/bin/dcimsum") || !m.GatewayActive() {
		t.Errorf("%d %s", code, out)
	}
}

// What cannot work changes nothing.
func TestGatewayInstallRefusals(t *testing.T) {
	m := onMachine(t)
	_, file := tokenFile(t)
	before := strings.Join(m.Files(), "\n")
	refused := func(want string, args ...string) {
		t.Helper()
		out, errs, code := cli(t, "", append([]string{"gateway"}, args...)...)
		if code != 1 || !strings.Contains(errs, want) || out != "" || len(m.Ran) > 0 || strings.Join(m.Files(), "\n") != before {
			t.Errorf("%q: %d %q, want %q; %s", args, code, errs, want, out)
		}
	}
	refused("--token-file FILE", "install", "--server", "https://dcim.example.com")
	refused("name the server", "install", "--token-file", file)
	refused("is not encrypted", "install", "--server", "http://dcim.example.com", "--token-file", file)
	refused("no such file", "install", "--server", "https://dcim.example.com", "--token-file", file+"x")
	refused(`takes no "now"`, "install", "now")
	m.UID = 1000
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	refused("sudo "+exe+" gateway install --server https://dcim.example.com --token-file "+file, "install", "--server", "https://dcim.example.com", "--token-file", file)
	refused("sudo "+exe+" gateway remove", "remove")
	if err := os.RemoveAll(m.Path("/run")); err != nil {
		t.Fatal(err)
	}
	refused("dcimsum gateway", "install")
}

// Going back to https takes away the word that it need not be, which would otherwise let the address be changed to one that
// is not encrypted without anybody saying so again; and a list of networks with none in it is not all of them.
func TestGatewayGoesBackToTLS(t *testing.T) {
	m := onMachine(t)
	_, file := tokenFile(t)
	m.Journal = "connected to https://dcim.example.com as Busan"
	const settings = "/etc/systemd/system/dcimsum-gateway.service.d/settings.conf"
	if out, errs, code := cli(t, "", "gateway", "install", "--server", "http://dcim.example.com", "--insecure", "--token-file", file, "--allow", "10.20.0.0/16"); code != 0 {
		t.Fatal(out, errs)
	}
	if out, errs, code := cli(t, "", "gateway", "install", "--server", "https://dcim.example.com"); code != 0 || strings.Contains(m.Read(settings), "INSECURE") || !strings.Contains(m.Read(settings), "10.20.0.0/16") {
		t.Errorf("%d %s %s\n%s", code, out, errs, m.Read(settings))
	}
	before := m.Read(settings)
	for _, none := range []string{"", " ", ","} {
		if out, errs, code := cli(t, "", "gateway", "install", "--allow", none); code != 1 || !strings.Contains(errs, "-allow") || m.Read(settings) != before {
			t.Errorf("--allow %q: %d %s %s\n%s", none, code, out, errs, m.Read(settings))
		}
	}
	fs, g := gatewaySet()
	if err := g.env(fs, []string{"DCIMSUM_GATEWAY_ALLOW="}); err == nil || !strings.Contains(err.Error(), "DCIMSUM_GATEWAY_ALLOW") {
		t.Errorf("an empty variable goes to every private network: %v", err)
	}
}

// A token out of the environment is kept once the server took it, so that the container can be made again from another
// version without it. It is for the gateway alone, and one that is given goes before it.
func TestGatewayKeepsItsToken(t *testing.T) {
	token, _ := tokenFile(t)
	dir := filepath.Join(t.TempDir(), "data")
	start := func(env ...string) (*site.Options, error) {
		t.Helper()
		fs, g := gatewaySet()
		if err := fs.Parse([]string{"--server", "https://dcim.example.com", "--data", dir}); err != nil {
			t.Fatal(err)
		}
		if err := g.env(fs, env); err != nil {
			t.Fatal(err)
		}
		return g.options()
	}
	is := func(o *site.Options, err error, want string) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if got, err := o.Token(); err != nil || got != want {
			t.Errorf("another token: %v", err)
		}
	}
	if _, err := start(); err == nil || !strings.Contains(err.Error(), "give the token") {
		t.Errorf("%v", err)
	}
	o, err := start("DCIMSUM_GATEWAY_TOKEN=" + token)
	is(o, err, token)
	kept := filepath.Join(dir, "token")
	if _, err := os.Stat(kept); err == nil {
		t.Error("it is kept before anybody knows whether it is one")
	}
	o.Log = storetest.Log(t)
	o.Accepted(token)
	if st, err := os.Stat(kept); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", st, err)
	}
	o, err = start()
	is(o, err, token)
	another, _, _ := auth.NewGatewayToken()
	o, err = start("DCIMSUM_GATEWAY_TOKEN=" + another)
	is(o, err, another)
	o.Log = storetest.Log(t)
	o.Accepted(another)
	o, err = start()
	is(o, err, another)
	// Nothing but the token and the networks is left of the writing.
	if list, err := os.ReadDir(dir); err != nil || len(list) != 2 {
		t.Errorf("%v %v", list, err)
	}
	if err := os.WriteFile(kept, []byte(token[:30]), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := start(); err == nil || !strings.Contains(err.Error(), "not whole") || !strings.Contains(err.Error(), kept) {
		t.Errorf("%v", err)
	}
}

// A container that is made again without its token goes on with the networks that it had: without a word it went to all the
// private ones, as nobody has to think of --allow then.
func TestGatewayKeepsToItsNetworks(t *testing.T) {
	token, file := tokenFile(t)
	dir := filepath.Join(t.TempDir(), "data")
	start := func(env string, args ...string) string {
		t.Helper()
		fs, g := gatewaySet()
		if err := fs.Parse(append([]string{"--server", "https://dcim.example.com", "--data", dir}, args...)); err != nil {
			t.Fatal(err)
		}
		if err := g.env(fs, []string{env}); err != nil {
			t.Fatal(err)
		}
		o, err := g.options()
		if err != nil {
			return err.Error()
		}
		o.Log = storetest.Log(t)
		if o.Accepted != nil {
			o.Accepted(token)
		}
		return strings.Join(site.NewPolicy(o.Allow).Networks(), " ")
	}
	const private = "10.0.0.0/8 172.16.0.0/12 192.168.0.0/16 fc00::/7"
	with := "DCIMSUM_GATEWAY_TOKEN=" + token
	for _, c := range []struct {
		what, env, want string
		args            []string
	}{
		{"with none named", with, private, nil},
		{"again", "", private, nil},
		{"held to one", with, "10.40.0.0/16", []string{"--allow", "10.40.0.0/16"}},
		{"again without a word of it", "", "10.40.0.0/16", nil},
		{"held to others", "", "10.41.0.0/16 10.42.0.0/16", []string{"--allow", "10.41.0.0/16", "--allow", "10.42.0.0/16"}},
		{"and again", "", "10.41.0.0/16 10.42.0.0/16", nil},
		{"by a file with the token, which is a start of its own", "", private, []string{"--token-file", file}},
		{"let into the private ones", "", private, []string{"--allow", "private"}},
		{"and they stay", "", private, nil},
		{"with the token, as at the first start", with, private, nil},
	} {
		if got := start(c.env, c.args...); got != c.want {
			t.Errorf("%s: %s, want %s", c.what, got, c.want)
		}
	}
	// What cannot be read is no reason to go everywhere.
	if err := os.WriteFile(filepath.Join(dir, "networks"), []byte("10.40\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := start(""); !strings.Contains(got, `"10.40" is not a network`) {
		t.Error(got)
	}
}

// The private networks can be named beside others, also for the service.
func TestGatewayAllowsPrivateAndMore(t *testing.T) {
	m := onMachine(t)
	_, file := tokenFile(t)
	m.Journal = "connected to https://dcim.example.com as Busan"
	const settings = "/etc/systemd/system/dcimsum-gateway.service.d/settings.conf"
	if out, errs, code := cli(t, "", "gateway", "install", "--server", "https://dcim.example.com", "--token-file", file, "--allow", "private", "--allow", "203.0.113.0/24"); code != 0 || !strings.Contains(m.Read(settings), "DCIMSUM_GATEWAY_ALLOW=private,203.0.113.0/24") {
		t.Fatalf("%d %s %s\n%s", code, out, errs, m.Read(settings))
	}
	before := m.Read(settings)
	if out, errs, code := cli(t, "", "gateway", "install", "--allow", "public"); code != 1 || !strings.Contains(errs, `"public"`) || m.Read(settings) != before {
		t.Errorf("%d %s %s", code, out, errs)
	}
}
