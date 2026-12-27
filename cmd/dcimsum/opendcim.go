package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/shell"
)

// opendcimUsage is the usage of the commands for openDCIMs.
const opendcimUsage = `Usage:
  dcimsum opendcim list [--json]        the openDCIMs things are taken in from
  dcimsum opendcim add NAME --address URL --user USER [--sign-in basic|key] [--secret-file FILE]
                [--weights lb|kg] [--attribute LABEL]... [--ca-file FILE] [--insecure yes|no]
                [--description TEXT]
                                        store one, with the user's password or API key in a file,
                                        on standard input (-) or in OPENDCIM_SECRET
  dcimsum opendcim set NAME [--name NEW] and the flags of add
                                        change what is given and leave the rest
  dcimsum opendcim try NAME             sign in and count the data centers the user sees
  dcimsum opendcim preview NAME [--update] [--create-missing] [--skip-problems] [--json]
                                        what taking it in would do; nothing is stored
  dcimsum opendcim import NAME [--update] [--create-missing] [--skip-problems] [--json]
                                        take in its data centers, cabinets, devices and connections
  dcimsum opendcim remove NAME [--yes]  forget one and its password or key; what came from it stays

--sign-in basic sends the user name and password to the web server in front of openDCIM, which is
openDCIM's default; key sends the user and the API key openDCIM shows on the user's page, for an
openDCIM that signs people in itself (LDAP, AD, SAML or OIDC). The user needs global read access.
--weights is the unit openDCIM's weights are in, as its configuration sets it. --attribute is a
custom attribute to read of the devices, by its label as openDCIM has it, given once for each: its
API does not say which there are. It goes into the custom field here of that name or key (dcimsum
fields), or into a new one of text; an empty one alone reads none.
`

// opendcim is the part of a stored openDCIM the command line shows and sends back changed.
type opendcim struct {
	ID      int64 `json:"id"`
	Version int64 `json:"version"`
	opendcimIn
	HasSecret  bool   `json:"has_secret"`
	ImportedAt string `json:"imported_at"`
}

// opendcimIn is an openDCIM as it is sent: what the server fills in itself is not part of it.
type opendcimIn struct {
	SendID      int64   `json:"-"`
	Name        string  `json:"name"`
	URL         string  `json:"url"`
	Auth        string  `json:"auth"`
	User        string  `json:"user"`
	CA          string  `json:"ca,omitempty"`
	InsecureTLS bool    `json:"insecure_tls,omitempty"`
	Weights     string  `json:"weights"`
	Description string  `json:"description,omitempty"`
	Secret      *string `json:"secret,omitempty"`
	// Attributes are the custom attributes to read, by their labels.
	Attributes []string `json:"attributes,omitempty"`
}

func (o *opendcim) path() string { return "/opendcims/" + strconv.FormatInt(o.ID, 10) }

// opendcimNamed is the stored openDCIM with a name, in any case.
func (c *apiClient) opendcimNamed(name string) (*opendcim, error) {
	list, _, err := listOf[opendcim](c, "/opendcims")
	if err != nil {
		return nil, err
	}
	for i := range list {
		if strings.EqualFold(list[i].Name, strings.TrimSpace(name)) {
			return &list[i], nil
		}
	}
	return nil, fmt.Errorf("no openDCIM %q is stored (dcimsum opendcim list shows them)", name)
}

// opendcimCmd lists the openDCIMs, and adds, changes, tries, takes in and removes them.
func opendcimCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	what, rest, err := subcommand("opendcim", opendcimUsage, args, stdout)
	if err != nil {
		return err
	}
	switch what {
	case "list":
		return opendcimList(newLook("opendcim list", stdout, stderr), rest)
	case "add", "set":
		fs := flag.NewFlagSet("dcimsum opendcim "+what, flag.ContinueOnError)
		fs.SetOutput(stderr)
		return opendcimPut(fs, what == "add", rest, stdin, stdout)
	case "try":
		fs := flag.NewFlagSet("dcimsum opendcim try", flag.ContinueOnError)
		fs.SetOutput(stderr)
		c, one, err := opendcimOf(fs, rest)
		if err != nil {
			return err
		}
		var tried struct {
			DataCenters int `json:"data_centers"`
		}
		// The stored password or key, for the settings it was stored with.
		body := struct {
			opendcimIn
			ID int64 `json:"id"`
		}{one.opendcimIn, one.ID}
		if _, err := c.do(http.MethodPost, "/opendcims/try", body, &tried); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Signed in to %s as %s: %d data centers.\n", visible(one.Name), visible(one.User), tried.DataCenters)
		return nil
	case "preview", "import":
		l := newLook("opendcim "+what, stdout, stderr)
		update := l.Bool("update", false, "also change what exists to what openDCIM has")
		missing := l.Bool("create-missing", false, "make the sites, rooms, racks and roles things name that do not exist")
		skip := l.Bool("skip-problems", false, "leave out what cannot be carried over and take in the rest")
		c, one, err := opendcimOf(l.FlagSet, rest)
		if err != nil {
			return err
		}
		return c.importOpenDCIM(l, one, what == "preview", *update, *missing, *skip)
	case "remove":
		fs := flag.NewFlagSet("dcimsum opendcim remove", flag.ContinueOnError)
		fs.SetOutput(stderr)
		yes := fs.Bool("yes", false, "do not ask")
		c, one, err := opendcimOf(fs, rest)
		if err != nil {
			return err
		}
		if !*yes {
			fmt.Fprintf(stderr, "Forget the openDCIM %s and its password or key? What came from it stays. [y/N] ", visible(one.Name))
			line, err := bufio.NewReader(stdin).ReadString('\n')
			if line = strings.TrimSpace(line); err != nil && line == "" {
				fmt.Fprintln(stderr)
				return errors.New("nobody answered, so nothing was done (--yes goes on without asking)")
			}
			if !strings.EqualFold(line, "y") && !strings.EqualFold(line, "yes") {
				return errors.New("nothing was done")
			}
		}
		if _, err := c.ask(http.MethodDelete, one.path(), one.Version, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s is forgotten.\n", visible(one.Name))
		return nil
	}
	return fmt.Errorf("opendcim has no %q\n\n%s", what, strings.TrimRight(opendcimUsage, "\n"))
}

// opendcimOf is the server and the one openDCIM that a command names.
func opendcimOf(fs *flag.FlagSet, args []string) (*apiClient, *opendcim, error) {
	names, err := parseFlags(fs, args)
	if err != nil {
		return nil, nil, err
	}
	if len(names) != 1 {
		return nil, nil, fmt.Errorf("%s takes the name of one openDCIM (dcimsum opendcim list shows them)", strings.TrimPrefix(fs.Name(), "dcimsum "))
	}
	c, err := loadClient()
	if err != nil {
		return nil, nil, err
	}
	one, err := c.opendcimNamed(names[0])
	return c, one, err
}

// opendcimList shows the stored openDCIMs.
func opendcimList(l *look, args []string) error {
	if err := parseOnlyFlags(l.FlagSet, args); err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	list, raw, err := listOf[opendcim](c, "/opendcims")
	if err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(raw)
	}
	var rows [][]string
	for _, o := range list {
		secret := "yes"
		if !o.HasSecret {
			secret = "none"
		}
		rows = append(rows, []string{o.Name, o.URL, o.Auth, o.User, secret, o.Weights, when(o.ImportedAt)})
	}
	if err := l.table([]string{"OPENDCIM", "ADDRESS", "SIGN-IN", "USER", "SECRET", "WEIGHTS", "TAKEN IN"}, rows); err != nil {
		return err
	}
	l.counted(len(list), "openDCIM", "openDCIMs")
	return nil
}

// opendcimPut adds an openDCIM or changes one. Only the flags that are given change anything.
func opendcimPut(fs *flag.FlagSet, adding bool, args []string, stdin io.Reader, stdout io.Writer) error {
	name := new(string)
	if !adding {
		name = fs.String("name", "", "another name for it")
	}
	address := fs.String("address", "", "the openDCIM's address, as its pages open")
	user := fs.String("user", "", "the openDCIM user, who needs global read access")
	auth := fs.String("sign-in", "basic", "basic (the web server's user name and password) or key (the user's API key)")
	secret := fs.String("secret-file", "", "a file with the password or API key; - is standard input (OPENDCIM_SECRET when not given)")
	weights := fs.String("weights", "lb", "lb or kg: the unit openDCIM's weights are in")
	ca := fs.String("ca-file", "", "a file with the certificate of the authority that signed the address's; - is standard input, and an empty name takes it away")
	insecure := fs.String("insecure", "no", "yes or no: read an openDCIM whose TLS certificate cannot be verified, such as a self-signed one")
	text := fs.String("description", "", "a line about it")
	var attributes wordsFlag
	fs.Var(&attributes, "attribute", "a custom attribute to read, by its label in openDCIM; given once for each, and an empty one alone reads none")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return fmt.Errorf("%s takes one name", strings.TrimPrefix(fs.Name(), "dcimsum "))
	}
	if adding && (*address == "" || *user == "") {
		return errors.New("give the openDCIM's address and user: --address https://dcim.example.net --user NAME")
	}
	if *ca == "-" && *secret == "-" {
		return errors.New("standard input holds one of the two: give the other as a file")
	}
	var wrong error
	if *insecure != "yes" && *insecure != "no" {
		wrong = fmt.Errorf("--insecure is yes or no, not %q", *insecure)
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	in := opendcimIn{Name: names[0], Auth: *auth, Weights: *weights, InsecureTLS: *insecure == "yes"}
	set := in
	path, version := "/opendcims", int64(0)
	if !adding {
		was, err := c.opendcimNamed(names[0])
		if err != nil {
			return err
		}
		path, version = was.path(), was.Version
		in = was.opendcimIn
	}
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "name":
			in.Name = *name
		case "address":
			in.URL = *address
		case "user":
			in.User = *user
		case "sign-in":
			in.Auth = set.Auth
		case "weights":
			in.Weights = set.Weights
		case "insecure":
			in.InsecureTLS = set.InsecureTLS
		case "description":
			in.Description = *text
		case "attribute":
			in.Attributes = nil
			for _, a := range attributes {
				if a = strings.TrimSpace(a); a != "" {
					in.Attributes = append(in.Attributes, a)
				}
			}
		case "ca-file":
			in.CA, err = fileText(*ca, stdin)
			wrong = errors.Join(wrong, err)
		case "secret-file":
			s, err := fileText(*secret, stdin)
			in.Secret, wrong = &s, errors.Join(wrong, err)
		}
	})
	if wrong != nil {
		return wrong
	}
	// From the environment, a secret stays out of the shell's history and the process list.
	if s := os.Getenv("OPENDCIM_SECRET"); in.Secret == nil && s != "" {
		in.Secret = &s
	}
	if in.Secret == nil && adding {
		return errors.New("give the user's password or API key with --secret-file or in OPENDCIM_SECRET")
	}
	method, did := http.MethodPost, "is stored"
	if !adding {
		method, did = http.MethodPut, "was changed"
	}
	var got opendcim
	if _, err := c.ask(method, path, version, in, &got); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s %s; %s signs in to it.\n", visible(got.Name), did, shell.Tint(stdout, "dcimsum opendcim try "+strconv.Quote(got.Name)))
	return nil
}

// importOpenDCIM has the server read an openDCIM and take in, or only work out, what it has.
func (c *apiClient) importOpenDCIM(l *look, one *opendcim, dry, update, missing, skip bool) error {
	// The server gives a read of openDCIM up to ten minutes, then takes in what it read.
	c.http.Timeout = netboxWait
	mode := "create"
	if update {
		mode = "update"
	}
	body := map[string]any{"mode": mode, "dry_run": dry, "create_missing": missing, "skip_problems": skip}
	var raw map[string]any
	var out struct {
		Read    map[string]int `json:"read"`
		LeftOut []struct {
			Key, Field, Message string
		} `json:"left_out"`
		Notes []struct {
			Key, Message string
		} `json:"notes"`
		Result importResult `json:"result"`
	}
	if *l.asJSON {
		if _, err := c.do(http.MethodPost, one.path()+"/import", body, &raw); err != nil {
			return err
		}
		return l.json(raw)
	}
	if _, err := c.do(http.MethodPost, one.path()+"/import", body, &out); err != nil {
		return err
	}
	// What openDCIM had, so that a count that looks wrong is seen before the rest is read.
	fmt.Fprintf(l.stderr, "openDCIM %s: %d data centers, %d zones, %d cabinets, %d devices, %d connections, %d power connections\n", visible(one.Name),
		out.Read["data_centers"], out.Read["zones"], out.Read["cabinets"], out.Read["devices"], out.Read["connections"], out.Read["power_connections"])
	for _, n := range out.Notes {
		fmt.Fprintf(l.stdout, "note %s: %s\n", visible(n.Key), visible(n.Message))
	}
	for _, p := range out.LeftOut {
		fmt.Fprintf(l.stdout, "left out %s: %s\n", visible(p.Key), visible(p.Message))
	}
	return printImport(l.stdout, &out.Result, dry)
}
