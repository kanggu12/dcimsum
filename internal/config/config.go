// Package config reads how the server is started: flags, and the same names as DCIMSUM_
// environment variables for containers. Reading is strict: a flag or variable that is not known,
// or a value that does not parse, stops the start with a message, instead of a typo leaving a
// setting at its default without anyone noticing.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Config is how the server runs.
type Config struct {
	// Data is the folder for the database, the secret key and backups.
	Data string
	// DatabaseURL is the address of a database on a server, from the environment only, and
	// DatabaseURLFile a file that has it in it; with neither the database is a file in Data.
	DatabaseURL, DatabaseURLFile string
	// Listen is the address to serve on.
	Listen string
	// PublicURL is the address people open dcimsum at, for links and the cookie. It may have a path,
	// as behind a proxy that gives each program one of its own: BasePath.
	PublicURL string
	// TrustedProxies may set X-Forwarded-For.
	TrustedProxies []netip.Prefix
	// TLSCert and TLSKey serve https directly; empty for plain http (behind a proxy).
	TLSCert, TLSKey string
	// SecretKey is the key for credentials in base64, from the environment only; empty to use
	// the key file in the data folder.
	SecretKey string
	// SecretKeyFile is a file with that key elsewhere than in the data folder.
	SecretKeyFile string
	// PeerURL is the address at which the other servers on the same database reach this one, when
	// that is another than the server finds by itself.
	PeerURL string
	// LogFormat is text or json; LogLevel debug, info, warn or error.
	LogFormat, LogLevel string
	// NoCollect turns collection off, for a read-only copy of a database.
	NoCollect bool
	// AllowThisHost lets alerts go to addresses of the host itself, such as a mail relay
	// beside the server, and identity providers be there.
	AllowThisHost bool
	// Demo is the server inside a browser (cmd/dcimsum-demo). It has no flag: no other server is one.
	Demo bool
}

// LocalServer is where a server started with no settings is, for the commands on its machine.
const LocalServer = "http://127.0.0.1:8740"

// envPrefix starts every environment variable dcimsum reads.
const envPrefix = "DCIMSUM_"

// elsewhere are the DCIMSUM_ names that other parts of dcimsum read, not the server: the
// command line's sign-in, the install scripts' settings, and what the tests run on.
// A shell that has one of them set still starts the server.
var elsewhere = map[string]bool{
	"SERVER": true, "TOKEN": true,
	"VERSION": true, "BIN_DIR": true, "BASE_URL": true, "NO_PATH": true,
	"THROWAWAY": true, "TEST_DATABASE_URL": true,
	// The chart before 0.5.0 set it, for a label on the pod that nothing asks for any more.
	"POD": true,
}

// DefaultData is where data is kept when nothing says: the system's place for a service run
// as root, the user's own otherwise.
func DefaultData() string {
	// No home is not an error here: the rules below fall back without one.
	home, _ := os.UserHomeDir()
	return defaultData(os.Geteuid() == 0, os.Getenv, home)
}

// DataFor is where a dcimsum that somebody else started keeps its data when nothing says: whether that was root, and
// its environment.
func DataFor(root bool, env []string) string {
	get := func(name string) string {
		for _, kv := range env {
			if k, v, _ := strings.Cut(kv, "="); k == name {
				return v
			}
		}
		return ""
	}
	return defaultData(root, get, get("HOME"))
}

// DataOf is where the data of a person with that home is kept when nothing says.
func DataOf(home string) string { return filepath.Join(home, ".local", "share", "dcimsum") }

// defaultData is DefaultData for any user: the Filesystem Hierarchy Standard for a service run as
// root, the XDG base directories for a person.
func defaultData(root bool, getenv func(string) string, home string) string {
	if root {
		return "/var/lib/dcimsum"
	}
	// XDG says a relative XDG_DATA_HOME is to be ignored: it would depend on the folder the
	// server happens to be started from.
	if d := getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "dcimsum")
	}
	if home != "" {
		return DataOf(home)
	}
	// The last resort, in the folder the server is started from: better than refusing to start
	// on a machine with no home, such as a bare container.
	return "dcimsum-data"
}

// Flags are the settings as the flags of a command: of "serve", which runs with them, and of
// "service install", which keeps them for the service to start with.
type Flags struct {
	fs      *flag.FlagSet
	c       *Config
	proxies string
}

// AddFlags gives fs a flag for every setting; data is the default of --data.
func AddFlags(fs *flag.FlagSet, data string) *Flags {
	c := &Config{}
	f := &Flags{fs: fs, c: c}
	fs.StringVar(&c.Data, "data", data, "folder for the database, the secret key and backups")
	fs.StringVar(&c.DatabaseURLFile, "database-url-file", "", "file with the address of a PostgreSQL, MySQL or MariaDB database, like postgres://user:password@db.example.com/dcimsum, to keep the data there (DCIMSUM_DATABASE_URL is the address itself)")
	fs.StringVar(&c.SecretKeyFile, "secret-key-file", "", "file with the key that the stored passwords are sealed with, instead of secret.key in the data folder (DCIMSUM_SECRET_KEY is the key itself)")
	fs.StringVar(&c.Listen, "listen", ":8740", "address to serve on, or a port alone")
	fs.StringVar(&c.PublicURL, "public-url", "", "address people open dcimsum at, like https://dcim.example.com or https://example.com/dcim (for links and the cookie)")
	fs.StringVar(&c.PeerURL, "peer-url", "", "address at which the other dcimsum servers on the same database reach this one, like http://192.0.2.11:8740 (default: this machine's address towards the database, and the port of --listen)")
	fs.StringVar(&f.proxies, "trusted-proxies", "", "comma-separated addresses or networks of reverse proxies whose X-Forwarded-For is believed")
	fs.StringVar(&c.TLSCert, "tls-cert", "", "certificate file, to serve https directly")
	fs.StringVar(&c.TLSKey, "tls-key", "", "key file of the certificate")
	fs.StringVar(&c.LogFormat, "log-format", "text", "log as text or json")
	fs.StringVar(&c.LogLevel, "log-level", "info", "debug, info, warn or error")
	fs.BoolVar(&c.NoCollect, "no-collect", false, "do not collect from devices, read no cluster or NetBox by itself, and send no alerts but tests")
	fs.BoolVar(&c.AllowThisHost, "allow-this-host", false, "let alerts go to this host's own addresses (127.0.0.1), as for a mail relay on it, and an identity provider, a NetBox, an openDCIM or a cluster be there")
	return f
}

// SetEnv takes the settings out of an environment. A flag that was given already stays as it is,
// so a command that reads its flags first has them win too.
func (f *Flags) SetEnv(env []string) error {
	given := map[string]bool{}
	f.fs.Visit(func(fl *flag.Flag) { given[fl.Name] = true })
	// What is secret has no flag: the list of a machine's processes shows what programs were
	// started with.
	flagless := map[string]*string{"SECRET_KEY": &f.c.SecretKey, "DATABASE_URL": &f.c.DatabaseURL}
	known := map[string]bool{"SECRET_KEY": true, "DATABASE_URL": true}
	f.fs.VisitAll(func(fl *flag.Flag) { known[envName(fl.Name)] = true })
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		name, ok := strings.CutPrefix(k, envPrefix)
		if !ok {
			continue
		}
		if !known[name] {
			// Those of a gateway (dcimsum gateway), which may run on the same machine.
			if elsewhere[name] || strings.HasPrefix(name, "GATEWAY_") {
				continue
			}
			return fmt.Errorf("%s is not a setting dcimsum knows (known: %s)", k, strings.Join(envNames(f.fs), ", "))
		}
		if to := flagless[name]; to != nil {
			*to = v
			continue
		}
		if given[flagName(name)] {
			continue
		}
		if err := f.fs.Set(flagName(name), v); err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
	}
	return nil
}

// TakeBack puts every flag that was given empty back at its default, for a command that keeps
// settings: --public-url "" takes a kept one away.
func (f *Flags) TakeBack() {
	f.fs.Visit(func(fl *flag.Flag) {
		if fl.Value.String() == "" {
			// A default is a value the flag takes.
			f.fs.Set(fl.Name, fl.DefValue)
		}
	})
}

// Config is the settings, checked together. It is for one call, after everything is read.
func (f *Flags) Config() (*Config, error) { return f.c, f.c.check(f.proxies) }

// Env is every setting that is not at its default, as the environment that gives it again, in the
// order of the names. After Config the values are as that put them right.
func (f *Flags) Env() []string {
	var out []string
	f.fs.Visit(func(fl *flag.Flag) {
		if v := fl.Value.String(); v != fl.DefValue {
			out = append(out, envPrefix+envName(fl.Name)+"="+v)
		}
	})
	if f.c.SecretKey != "" {
		out = append(out, envPrefix+"SECRET_KEY="+f.c.SecretKey)
	}
	if f.c.DatabaseURL != "" {
		out = append(out, envPrefix+"DATABASE_URL="+f.c.DatabaseURL)
	}
	slices.Sort(out)
	return out
}

// Parse reads the flags of the serve command and the environment.
func Parse(args []string, env []string, out io.Writer) (*Config, error) {
	fs := flag.NewFlagSet("dcimsum serve", flag.ContinueOnError)
	fs.SetOutput(out)
	// The same first line as the other commands' help, with the variables that stand in for
	// the flags after them.
	fs.Usage = func() {
		fmt.Fprint(out, "Usage: dcimsum serve [flags]\n\nFlags (each also DCIMSUM_ and its name in capitals, as DCIMSUM_PUBLIC_URL):\n")
		fs.PrintDefaults()
	}
	f := AddFlags(fs, DefaultData())
	// Environment variables first, so that a flag given on the command line wins over them.
	if err := f.SetEnv(env); err != nil {
		return nil, err
	}
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() > 0 {
		return nil, fmt.Errorf("serve takes no arguments, got %q", fs.Args())
	}
	return f.Config()
}

// What can be given in a variable and in a file, and is given in both.
var (
	ErrTwoDatabases = errors.New("DCIMSUM_DATABASE_URL and --database-url-file both say where the database is: give one of them")
	ErrTwoKeys      = errors.New("DCIMSUM_SECRET_KEY and --secret-key-file both give the key: use one of them")
)

// check checks the values together.
func (c *Config) check(proxies string) error {
	var errs []error
	// A port alone is what most people type first.
	if n, err := strconv.ParseUint(c.Listen, 10, 16); err == nil {
		c.Listen = fmt.Sprintf(":%d", n)
	}
	if c.Data == "" {
		errs = append(errs, errors.New("--data cannot be empty"))
	}
	if c.DatabaseURL != "" && c.DatabaseURLFile != "" {
		errs = append(errs, ErrTwoDatabases)
	}
	if c.SecretKey != "" && c.SecretKeyFile != "" {
		errs = append(errs, ErrTwoKeys)
	}
	if c.PublicURL != "" {
		u, err := url.Parse(c.PublicURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, fmt.Errorf("--public-url %q is not an http or https address", c.PublicURL))
		} else if err := checkPath(u); err != nil {
			errs = append(errs, fmt.Errorf("--public-url %q: %w", c.PublicURL, err))
		}
		c.PublicURL = strings.TrimRight(c.PublicURL, "/")
	}
	if c.PeerURL != "" {
		u, err := url.Parse(c.PeerURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.User != nil {
			errs = append(errs, fmt.Errorf("--peer-url %q is not the address of a server, like http://192.0.2.11:8740", c.PeerURL))
		}
		c.PeerURL = strings.TrimRight(c.PeerURL, "/")
	}
	for _, p := range strings.Split(proxies, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if !strings.Contains(p, "/") {
			a, err := netip.ParseAddr(p)
			if err != nil {
				errs = append(errs, fmt.Errorf("--trusted-proxies: %q is not an address or network", p))
				continue
			}
			p = netip.PrefixFrom(a, a.BitLen()).String()
		}
		pre, err := netip.ParsePrefix(p)
		if err != nil {
			errs = append(errs, fmt.Errorf("--trusted-proxies: %q is not an address or network", p))
			continue
		}
		c.TrustedProxies = append(c.TrustedProxies, pre.Masked())
	}
	if (c.TLSCert == "") != (c.TLSKey == "") {
		errs = append(errs, errors.New("--tls-cert and --tls-key go together"))
	}
	if !slices.Contains([]string{"text", "json"}, c.LogFormat) {
		errs = append(errs, fmt.Errorf("--log-format is text or json, not %q", c.LogFormat))
	}
	if !slices.Contains([]string{"debug", "info", "warn", "error"}, c.LogLevel) {
		errs = append(errs, fmt.Errorf("--log-level is debug, info, warn or error, not %q", c.LogLevel))
	}
	return errors.Join(errs...)
}

// ownPaths are the first parts of the paths that dcimsum answers at itself. Under a path of one of
// these names, a request with the path in front could not be told from one without.
var ownPaths = []string{"api", "assets", "mcp", "metrics"}

// checkPath tells whether dcimsum can be served under the path of an address.
func checkPath(u *url.URL) error {
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("it is an address and a path, with nothing after them and no user before")
	}
	if strings.HasPrefix(u.Path, "//") {
		// A browser takes what follows two slashes for the name of another server.
		return errors.New("the path begins with one slash, not two")
	}
	path := strings.Trim(u.EscapedPath(), "/")
	if path == "" {
		return nil
	}
	parts := strings.Split(path, "/")
	for _, part := range parts {
		// Plain letters only: the path goes into the pages, the cookie and the proxy's own rules, and
		// each of these has other ways to write the rest.
		if strings.Trim(part, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_~.") != "" || strings.Trim(part, ".") == "" {
			return fmt.Errorf("the path takes letters, digits and - _ ~ . between its slashes, not %q", part)
		}
	}
	if slices.Contains(ownPaths, parts[0]) {
		return fmt.Errorf("dcimsum has /%s for itself, so the path has to begin with another name", parts[0])
	}
	return nil
}

// BasePath is the path that people open dcimsum under, such as /dcim, or empty when it has the whole
// address.
func (c *Config) BasePath() string { return BasePath(c.PublicURL) }

// BasePath is the path of an address people open dcimsum at, without a slash at its end.
func BasePath(publicURL string) string {
	u, err := url.Parse(publicURL)
	if err != nil {
		return ""
	}
	return strings.TrimRight(u.Path, "/")
}

// envName is the environment name of a flag: --public-url is DCIMSUM_PUBLIC_URL.
func envName(flagName string) string {
	return strings.ToUpper(strings.ReplaceAll(flagName, "-", "_"))
}

// flagName is the flag of an environment name.
func flagName(env string) string {
	return strings.ToLower(strings.ReplaceAll(env, "_", "-"))
}

// envNames lists the environment variables, for the message about an unknown one.
func envNames(fs *flag.FlagSet) []string {
	out := []string{envPrefix + "SECRET_KEY", envPrefix + "DATABASE_URL"}
	fs.VisitAll(func(f *flag.Flag) { out = append(out, envPrefix+envName(f.Name)) })
	return out
}
