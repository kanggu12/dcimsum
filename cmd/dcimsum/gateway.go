package main

// The gateway: this program as it runs in another site or a management network, from where it connects to the server and
// lets it reach the devices there. Which gateways there are is dcimsum gateways (gateways.go).

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/kanggu12/dcimsum/internal/app"
	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/gateway/site"
	"github.com/kanggu12/dcimsum/internal/outbound"
	"github.com/kanggu12/dcimsum/internal/service"
	"github.com/kanggu12/dcimsum/internal/version"
)

const gatewayUsage = `Usage:
  dcimsum gateway --server URL --token-file FILE [--allow NETWORK]...
                                        connect to a dcimsum server from another site or a management
                                        network, and let it reach the devices there. Nothing has to
                                        be let in: the connection goes out to the server, as that of
                                        a browser does
  dcimsum gateway install --server URL --token-file FILE [--allow NETWORK]...
                                        run it as a systemd service, started with the machine. Run
                                        again after an update or with other flags, it brings the
                                        service up to date
  dcimsum gateway remove                stop the service and take it out of systemd
The token is made on the page of the gateways, or with dcimsum gateways add. It can also be in
DCIMSUM_GATEWAY_TOKEN; once the server took that, it is kept in the data folder with the networks, and
neither need be given at the next start. Each flag can be in DCIMSUM_GATEWAY_ and its name too, as DCIMSUM_GATEWAY_SERVER;
--data, --log-format and --log-level are in DCIMSUM_DATA, DCIMSUM_LOG_FORMAT and DCIMSUM_LOG_LEVEL.

`

// several is a flag that may be given several times, or once with commas.
type several []string

func (w *several) String() string { return strings.Join(*w, ",") }
func (w *several) Set(s string) error {
	had := len(*w)
	for _, one := range strings.Split(s, ",") {
		if one = strings.TrimSpace(one); one != "" {
			*w = append(*w, one)
		}
	}
	if len(*w) == had {
		// None would be taken for the default, and that is wider than whoever left it empty may think.
		return errors.New("there is nothing in it")
	}
	return nil
}

// gatewayFlags are the settings of a gateway.
type gatewayFlags struct {
	servers, allow             several
	token, tokenFile, ca, data string
	insecure                   bool
	format, level              string
}

func (g *gatewayFlags) add(fs *flag.FlagSet) {
	fs.Var(&g.servers, "server", "address that people open dcimsum at, like https://dcim.example.com; given several times, the next is tried when one does not answer")
	fs.StringVar(&g.tokenFile, "token-file", "", "file with the token of this gateway (DCIMSUM_GATEWAY_TOKEN is the token itself)")
	fs.Var(&g.allow, "allow", "network that it goes to, like 10.20.0.0/16, given once for each (default the private ones: 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16 and fc00::/7); the word private stands for those, to add others to them; it never goes to this machine itself, to link-local addresses or to where a cloud keeps credentials")
	fs.StringVar(&g.ca, "ca-file", "", "file with the certificate, in PEM, of the authority that signed the server's, or the server's own, where the system does not trust it")
	fs.BoolVar(&g.insecure, "insecure", false, "let the server be at an http:// address, where whoever is on the way reads along")
	fs.StringVar(&g.format, "log-format", "text", "log as text or json")
	fs.StringVar(&g.level, "log-level", "info", "debug, info, warn or error")
}

// sharedNames are the flags whose variables a gateway has in common with the server.
var sharedNames = []string{"data", "log-format", "log-level"}

// env takes what no flag was given for out of an environment. A variable of a gateway that is not known stops the
// start, as a typing mistake would otherwise leave a setting out without a word.
func (g *gatewayFlags) env(fs *flag.FlagSet, env []string) error {
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		name, ours := strings.CutPrefix(k, "DCIMSUM_")
		if !ours {
			continue
		}
		name, own := strings.CutPrefix(name, "GATEWAY_")
		if own && name == "TOKEN" {
			g.token = strings.TrimSpace(v)
			continue
		}
		name = strings.ToLower(strings.ReplaceAll(name, "_", "-"))
		if shared := slices.Contains(sharedNames, name); own == shared || fs.Lookup(name) == nil {
			if own {
				return fmt.Errorf("%s is not a setting of a gateway (dcimsum gateway -h lists them)", k)
			}
			// One of the server's, in an environment that both have.
			continue
		}
		if given[name] {
			continue
		}
		if err := fs.Set(name, v); err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
	}
	return nil
}

// readToken is the token as it is now: of a file, which may have another one by the next time.
func (g *gatewayFlags) readToken() (string, error) {
	text, given, file := g.token, "what is given as the token", g.tokenFile
	if text == "" && file == "" {
		file = g.keptToken()
		given += " in " + file
	}
	if file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			return "", fmt.Errorf("reading the token: %w", err)
		}
		text = strings.TrimSpace(string(b))
	}
	if _, _, err := auth.SplitGatewayToken(text); err != nil {
		// Not with the text: it may be the token with a letter missing.
		if auth.LikeGatewayToken(text) {
			return "", errors.New(given + " is not whole, or has a space in it")
		}
		return "", errors.New(given + " is not that of a gateway, which begins with dcg_")
	}
	return text, nil
}

// keptToken is where a token that came out of the environment is kept, empty without a data folder. The service has its
// token at the same place in its folder.
func (g *gatewayFlags) keptToken() string { return g.kept("token") }

// kept is where something is kept for the next start, empty without a data folder.
func (g *gatewayFlags) kept(name string) string {
	if g.data == "" {
		return ""
	}
	return filepath.Join(g.data, name)
}

// heldTo has a gateway that goes on with the token of its data folder go to no more networks than it did with that: a
// container that is made again from a newer image without its --allow would go to all the private ones without a word.
func (g *gatewayFlags) heldTo() error {
	if g.token != "" || g.tokenFile != "" || len(g.allow) > 0 {
		return nil
	}
	b, err := os.ReadFile(g.kept("networks"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading the networks that it was started with before: %w", err)
	}
	if text := strings.TrimSpace(string(b)); text != "" {
		return g.allow.Set(text)
	}
	return nil
}

// keepStart keeps a token that the server took, and the networks of this start, for the next one, which then need not have
// them: a container is made again without anybody having to know the token, which is shown once.
func (g *gatewayFlags) keepStart(token string) error {
	// The networks first: a token without them is one that goes to the private ones.
	return errors.Join(g.keep("networks", g.allow.String()), g.keep("token", token))
}

// keep writes one of them, if it is not there as it is.
func (g *gatewayFlags) keep(name, text string) error {
	file := g.kept(name)
	if b, err := os.ReadFile(file); err == nil && strings.TrimSpace(string(b)) == text {
		return nil
	}
	if err := os.MkdirAll(g.data, 0o700); err != nil {
		return err
	}
	// Whole or not at all, and for nobody else at any moment.
	f, err := os.CreateTemp(g.data, "."+name+"-*")
	if err != nil {
		return err
	}
	_, err = f.WriteString(text + "\n")
	if err = errors.Join(err, f.Sync(), f.Close()); err == nil {
		err = os.Rename(f.Name(), file)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

// connectedFile has the address of the server for as long as the gateway is connected to it.
const connectedFile = "connected"

// connected writes that file, or takes it away for no server.
func (g *gatewayFlags) connected(server string) error {
	if g.data == "" {
		return nil
	}
	if server != "" {
		return g.keep(connectedFile, server)
	}
	if err := os.Remove(g.kept(connectedFile)); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// options checks the settings together.
func (g *gatewayFlags) options() (*site.Options, error) {
	if len(g.servers) == 0 {
		return nil, errors.New("name the server to connect to: --server https://dcim.example.com")
	}
	for _, s := range g.servers {
		if err := site.CheckServer(s, g.insecure); err != nil {
			return nil, err
		}
	}
	if g.token != "" && g.tokenFile != "" {
		return nil, errors.New("DCIMSUM_GATEWAY_TOKEN and --token-file both give the token: use one of them")
	}
	if g.token == "" && g.tokenFile == "" && !exists(g.keptToken()) {
		return nil, errors.New("give the token that was made for this gateway, in a file: --token-file FILE, or in DCIMSUM_GATEWAY_TOKEN")
	}
	if _, err := g.readToken(); err != nil {
		return nil, err
	}
	if err := g.heldTo(); err != nil {
		return nil, err
	}
	allow, err := site.ParseNetworks(g.allow)
	if err != nil {
		return nil, fmt.Errorf("--allow: %w", err)
	}
	said := false
	o := &site.Options{Servers: g.servers, Token: g.readToken, Allow: allow, Insecure: g.insecure, Data: g.data, Version: version.String()}
	if g.tokenFile == "" && g.data != "" {
		o.Accepted = func(token string) {
			if err := g.keepStart(token); err != nil && !said {
				said = true
				o.Log.Warn("the token and the networks could not be kept, and have to be given at the next start too", "error", err)
			}
		}
	}
	o.Linked = func(server string) {
		// It is for `dcimsum status` alone, and its absence says no more than that.
		if err := g.connected(server); err != nil {
			o.Log.Warn("whether this gateway is connected could not be written down", "error", err)
		}
	}
	if g.ca != "" {
		b, err := os.ReadFile(g.ca)
		if err != nil {
			return nil, fmt.Errorf("reading the certificate to trust: %w", err)
		}
		o.CA = string(b)
		if _, err := outbound.Trust(o.CA, ""); err != nil {
			return nil, fmt.Errorf("%s: %w", g.ca, err)
		}
	}
	if !slices.Contains([]string{"text", "json"}, g.format) {
		return nil, fmt.Errorf("--log-format is text or json, not %q", g.format)
	}
	if !slices.Contains([]string{"debug", "info", "warn", "error"}, g.level) {
		return nil, fmt.Errorf("--log-level is debug, info, warn or error, not %q", g.level)
	}
	return o, nil
}

// gatewaySet are the flags of a gateway that is run.
func gatewaySet() (*flag.FlagSet, *gatewayFlags) {
	fs, g := flag.NewFlagSet("dcimsum gateway", flag.ContinueOnError), &gatewayFlags{}
	g.add(fs)
	fs.StringVar(&g.data, "data", config.DefaultData(), "folder for what it reads while the connection is cut, up to 64 MiB of a day at most, and for a token that was given in the environment, with the networks; no secret of a device is written there")
	return fs, g
}

// gatewayCmd runs a gateway, or makes it a service of this machine.
func gatewayCmd(args []string, stdout, stderr io.Writer) error {
	if len(args) > 0 {
		switch args[0] {
		case "install":
			return gatewayInstall(args[1:], stdout, stderr)
		case "remove":
			return gatewayRemove(args[1:], stdout, stderr)
		}
	}
	fs, g := gatewaySet()
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, gatewayUsage, "Flags:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("gateway takes flags, install or remove, not %q", fs.Arg(0))
	}
	if err := g.env(fs, os.Environ()); err != nil {
		return err
	}
	o, err := g.options()
	if err != nil {
		return err
	}
	o.Log = app.Logger(&config.Config{LogFormat: g.format, LogLevel: g.level}, stderr)
	slog.SetDefault(o.Log)
	// One that was cut off left its word behind.
	o.Linked("")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	o.Log.Info("dcimsum gateway started", "version", o.Version, "servers", strings.Join(o.Servers, ", "), "networks", strings.Join(site.NewPolicy(o.Allow).Networks(), ", "), "data", g.data)
	return site.Run(ctx, *o)
}

// gatewayInstall makes a gateway a service of this machine, or brings the one there is up to date.
func gatewayInstall(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum gateway install", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var g gatewayFlags
	g.add(fs)
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	s := machine(stdout)
	if err := readyFor(s, "gateway", append([]string{"install"}, args...)...); err != nil {
		return err
	}
	kept, err := s.KeptGateway()
	if err != nil {
		return err
	}
	in := &service.Gateway{Binary: "/proc/self/exe", Version: version.String(), Given: fs.NFlag() > 0}
	// Looked into before anything is changed: what is given is copied to where the service can read it.
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if err := g.env(fs, kept); err != nil {
		return fmt.Errorf("the settings of the earlier install: %w", err)
	}
	if !slices.ContainsFunc(g.servers, func(s string) bool { return !strings.HasPrefix(strings.ToLower(s), "https://") }) {
		// It was for a server that is not named any more, and would let the next one be at http:// without a word.
		g.insecure = false
	}
	root := func(p string) string { return filepath.Join(s.Root, p) }
	if given["token-file"] {
		if in.Token, err = g.readToken(); err != nil {
			return err
		}
	} else {
		// That of the install before.
		g.token, g.tokenFile = "", root(service.GatewayToken)
		if !exists(g.tokenFile) {
			return errors.New("give the token that was made for this gateway, in a file: --token-file FILE")
		}
	}
	if given["ca-file"] && g.ca != "" {
		b, err := os.ReadFile(g.ca)
		if err != nil {
			return fmt.Errorf("reading the certificate to trust: %w", err)
		}
		in.CA = string(b)
	} else if g.ca != "" {
		g.ca = root(service.GatewayCA)
	}
	if _, err := g.options(); err != nil {
		return err
	}
	for _, kv := range kept {
		// A variable that is not dcimsum's, such as HTTPS_PROXY, was put there by someone.
		if !strings.HasPrefix(kv, "DCIMSUM_") {
			in.Env = append(in.Env, kv)
		}
	}
	fs.VisitAll(func(f *flag.Flag) {
		v := f.Value.String()
		if v == f.DefValue || v == "" {
			return
		}
		switch f.Name {
		case "token-file":
			// The unit names where it is.
		case "ca-file":
			in.Env = append(in.Env, "DCIMSUM_GATEWAY_CA_FILE="+service.GatewayCA)
		case "log-format", "log-level":
			in.Env = append(in.Env, "DCIMSUM_"+strings.ToUpper(strings.ReplaceAll(f.Name, "-", "_"))+"="+v)
		default:
			in.Env = append(in.Env, "DCIMSUM_GATEWAY_"+strings.ToUpper(strings.ReplaceAll(f.Name, "-", "_"))+"="+v)
		}
	})
	slices.Sort(in.Env)
	if err := s.InstallGateway(in); err != nil {
		return err
	}
	newerAtHome(stdout, "gateway")
	return nil
}

// gatewayRemove takes the service off this machine.
func gatewayRemove(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum gateway remove", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	s := machine(stdout)
	if err := readyFor(s, "gateway", "remove"); err != nil {
		return err
	}
	return s.RemoveGateway()
}
