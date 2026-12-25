package main

// The gateways on record: programs in other networks that connect to the server, and through which it reaches the devices
// there. The program itself is dcimsum gateway (gateway.go).

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/gateway/site"
)

const gatewaysUsage = `Usage:
  dcimsum gateways [list] [--json]      the gateways: which are connected, from where, what goes
                                        through them, and why one is not
  dcimsum gateways add NAME [--description TEXT] [--keep-reading] [--no-path] [--out FILE]
                                        add a gateway and make its token, which is shown this once,
                                        or written to FILE; with it an access path of the same name
                                        that begins at it, for devices to be reached by
  dcimsum gateways set NAME [--name NEW] [--description TEXT] [--keep-reading=true|false]
  dcimsum gateways token NAME [--out FILE]
                                        make another token; the one before is good for nothing then
  dcimsum gateways remove NAME [--yes]  delete one that nothing is reached through, with its access path
While the line to a gateway is cut, it goes on reading the devices behind it over SNMP and IPMI and
hands over what it read later. With --keep-reading it does over SSH and Redfish too, for which it
holds their secrets in its memory. The gateway itself is started in the other network with
dcimsum gateway (dcimsum gateway -h for its flags).
`

// gateway is a gateway as the command line uses it.
type gateway struct {
	ID      int64 `json:"id"`
	Version int64 `json:"version"`
	gatewayIn
	HasToken    bool     `json:"has_token"`
	Linked      bool     `json:"linked"`
	LinkedAt    string   `json:"linked_at"`
	LostAt      string   `json:"lost_at"`
	LostWhy     string   `json:"lost_why"`
	Address     string   `json:"address"`
	Host        string   `json:"host"`
	Program     string   `json:"program"`
	Networks    []string `json:"networks"`
	Connections int64    `json:"connections"`
	Devices     int64    `json:"devices"`
	Programs    []struct {
		Address string `json:"address"`
		Host    string `json:"host"`
	} `json:"programs"`
	ReadsNot string `json:"reads_not"`
	Waiting  int64  `json:"waiting"`
}

// gatewayIn is a gateway as it is sent.
type gatewayIn struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	KeepReading bool   `json:"keep_reading"`
}

// lostWords are how the last connection of a gateway ended.
var lostWords = map[string]string{"closed": "its program was stopped", "silent": "it did not answer any more", "broken": "the connection was lost",
	"server": "not back since the server was started", "token": "its token was replaced"}

// state is how a gateway is, in a few words.
func (g *gateway) state() string {
	switch {
	case g.Linked:
		return "connected since " + when(g.LinkedAt)
	case !g.HasToken:
		return "has no token"
	case g.LostAt == "":
		return "never connected"
	}
	return strings.TrimRight("away since "+when(g.LostAt)+": "+lostWords[g.LostWhy], ": ")
}

// notes are what is to be known of one that is connected.
func (g *gateway) notes() string {
	var out []string
	if g.Linked && g.ReadsNot == "other_version" {
		out = append(out, "of another version than the server: SNMP and IPMI are read through it and not there")
	}
	if len(g.Programs) > 1 {
		var from []string
		for _, p := range g.Programs {
			from = append(from, strings.TrimSpace(p.Host+" "+p.Address))
		}
		out = append(out, count(int64(len(g.Programs)), "program")+" with its token: "+strings.Join(from, ", "))
	}
	if g.Waiting > 0 {
		out = append(out, count(g.Waiting, "reading")+" to hand over")
	}
	return strings.Join(out, "; ")
}

func gatewaysCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") && !asksHelp(args) {
		args = append([]string{"list"}, args...)
	}
	what, rest, err := subcommand("gateways", gatewaysUsage, args, stdout)
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("dcimsum gateways "+what, flag.ContinueOnError)
	fs.SetOutput(stderr)
	switch what {
	case "list":
		return gatewaysList(newLook("gateways list", stdout, stderr), rest)
	case "add":
		return gatewaysAdd(fs, rest, stdout)
	case "set":
		return gatewaysSet(fs, rest, stdout)
	case "token":
		out := fs.String("out", "", "write the token to this file, readable by you alone, and not to the screen")
		c, one, err := gatewayOf(fs, rest)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s has another token.\n", visible(one.Name))
		return c.gatewayToken(one, *out, stdout)
	case "remove":
		yes := fs.Bool("yes", false, "do not ask")
		c, one, err := gatewayOf(fs, rest)
		if err != nil {
			return err
		}
		if !*yes {
			fmt.Fprintf(stderr, "Delete the gateway %s? [y/N] ", visible(one.Name))
			line, err := bufio.NewReader(stdin).ReadString('\n')
			if line = strings.TrimSpace(line); err != nil && line == "" {
				fmt.Fprintln(stderr)
				return errors.New("nobody answered, so nothing was done (--yes goes on without asking)")
			}
			if !strings.EqualFold(line, "y") && !strings.EqualFold(line, "yes") {
				return errors.New("nothing was done")
			}
		}
		if _, err := c.ask(http.MethodDelete, "/gateways/"+strconv.FormatInt(one.ID, 10), one.Version, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Deleted %s.\n", visible(one.Name))
		return nil
	}
	return fmt.Errorf("gateways has no %q\n\n%s", what, strings.TrimRight(gatewaysUsage, "\n"))
}

// gatewayOf is the server and the one gateway that a command names.
func gatewayOf(fs *flag.FlagSet, args []string) (*apiClient, *gateway, error) {
	names, err := parseFlags(fs, args)
	if err != nil {
		return nil, nil, err
	}
	if len(names) != 1 {
		return nil, nil, fmt.Errorf("%s takes the name of one gateway (dcimsum gateways list shows them)", strings.TrimPrefix(fs.Name(), "dcimsum "))
	}
	c, err := loadClient()
	if err != nil {
		return nil, nil, err
	}
	one, err := c.gatewayNamed(names[0])
	return c, one, err
}

// gatewayNamed is a gateway by its name.
func (c *apiClient) gatewayNamed(name string) (*gateway, error) {
	list, _, err := listOf[gateway](c, "/gateways")
	if err != nil {
		return nil, err
	}
	for i := range list {
		if strings.EqualFold(list[i].Name, strings.TrimSpace(name)) {
			return &list[i], nil
		}
	}
	return nil, fmt.Errorf("there is no gateway %q (dcimsum gateways list shows them)", name)
}

func gatewaysList(l *look, args []string) error {
	if err := parseOnlyFlags(l.FlagSet, args); err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	list, raw, err := listOf[gateway](c, "/gateways")
	if err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(raw)
	}
	var rows [][]string
	for _, g := range list {
		from := g.Address
		if g.Host != "" {
			from = g.Host + " (" + g.Address + ")"
		}
		rows = append(rows, []string{g.Name, g.state(), from, g.Program, strings.Join(g.Networks, " "), strconv.FormatInt(g.Devices, 10), strconv.FormatInt(g.Connections, 10), g.notes()})
	}
	if err := l.table([]string{"GATEWAY", "STATE", "FROM", "VERSION", "GOES TO", "DEVICES", "OPEN", "NOTE"}, rows); err != nil {
		return err
	}
	l.counted(len(list), "gateway", "gateways")
	return nil
}

func gatewaysAdd(fs *flag.FlagSet, args []string, stdout io.Writer) error {
	text := fs.String("description", "", "a line about it")
	keep := fs.Bool("keep-reading", false, "go on reading over SSH and Redfish too while the line is cut, with the secrets of the devices behind it in the gateway's memory")
	noPath := fs.Bool("no-path", false, "do not add an access path that begins at it")
	out := fs.String("out", "", "write the token to this file, readable by you alone, and not to the screen")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("gateways add takes one name")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	// Looked at before anything is added.
	if _, err := os.Lstat(*out); *out != "" && err == nil {
		return fmt.Errorf("%s is there already: the token goes into a new file", *out)
	}
	var one gateway
	if _, err := c.do(http.MethodPost, "/gateways", gatewayIn{Name: names[0], Description: *text, KeepReading: *keep}, &one); err != nil {
		return err
	}
	if *noPath {
		fmt.Fprintf(stdout, "Added %s.\n", visible(one.Name))
	} else {
		path := map[string]any{"name": one.Name, "gateway_id": one.ID, "hops": []any{}}
		if _, err := c.do(http.MethodPost, "/access-paths", path, nil); err != nil {
			fmt.Fprintf(stdout, "Added %s.\n", visible(one.Name))
			return fmt.Errorf("an access path of that name was not added, and it has no token yet (dcimsum gateways token makes one): %w", err)
		}
		fmt.Fprintf(stdout, "Added %s, and an access path of that name which begins at it.\n", visible(one.Name))
	}
	return c.gatewayToken(&one, *out, stdout)
}

// gatewayToken makes a token for a gateway, and says how the gateway is started with it.
func (c *apiClient) gatewayToken(one *gateway, out string, stdout io.Writer) error {
	var file *os.File
	if out != "" {
		// Before there is a token, which would be lost with a folder that cannot be written to.
		var err error
		if file, err = os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600); err != nil {
			return err
		}
		defer file.Close()
	}
	var got struct {
		Token string `json:"token"`
	}
	if _, err := c.do(http.MethodPost, "/gateways/"+strconv.FormatInt(one.ID, 10)+"/token", nil, &got); err != nil {
		if file != nil {
			os.Remove(out)
		}
		return err
	}
	if file != nil {
		if _, err := file.WriteString(got.Token + "\n"); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Its token is in %s. Take that to the other network as gateway.token, and start the gateway there", visible(out))
	} else {
		fmt.Fprintf(stdout, "Its token, which is shown this once:\n\n  %s\n\nPut it into a file gateway.token in the other network, and start the gateway there", got.Token)
	}
	// At the address that people open it at, which this machine may have another one for.
	server := strings.TrimSuffix(c.base, "/api/v1")
	var info struct {
		Version   string `json:"version"`
		PublicURL string `json:"public_url"`
	}
	if _, err := c.do(http.MethodGet, "/info", nil, &info); err == nil && info.PublicURL != "" {
		server = strings.TrimSuffix(info.PublicURL, "/")
	}
	fmt.Fprint(stdout, startGateway(visible(server), info.Version, one.HasToken, one.Networks))
	return nil
}

// released is a version that there is an image of.
var released = regexp.MustCompile(`^v?(\d+\.\d+\.\d+)$`)

// startGateway are the commands that start a gateway with the token in gateway.token, as on its page. again is one that
// had a token before, whose container is in the way of the new one, and networks are those that it went to: a new token does
// not let it into others.
func startGateway(server, version string, again bool, networks []string) string {
	to := "--server " + server
	if !strings.HasPrefix(server, "https://") {
		to += " --insecure"
	}
	if private := site.NewPolicy(nil).Networks(); len(networks) > 0 && !slices.Equal(networks, private) {
		// They are what the gateway said of itself, and go into a line of a shell: as networks or not at all. What is
		// none leaves a word that the program does not begin with, for somebody to put them in.
		if held, err := site.ParseNetworks(networks); err != nil {
			to += " --allow NETWORK"
		} else {
			for _, n := range held {
				to += " --allow " + n.String()
			}
		}
	}
	image, service := "latest", "that has dcimsum installed:\n\n"
	if v := released.FindStringSubmatch(version); v != nil {
		image = v[1]
		// As root, so that it is where the line after it looks for it.
		service = "with systemd:\n\n  curl -fsSL https://github.com/kanggu12/dcimsum/releases/download/v" + v[1] + "/dcimsum-" + v[1] + "-linux-installer.sh | sudo sh\n"
	}
	before := ""
	if again {
		before = "  docker rm -f dcimsum-gateway\n"
	}
	return `.

In a container:

` + before + `  docker run -d --name dcimsum-gateway --restart unless-stopped --hostname "$(hostname)" \
    -e DCIMSUM_GATEWAY_TOKEN="$(cat gateway.token)" -v dcimsum-gateway:/data \
    ghcr.io/kanggu12/dcimsum:` + image + ` gateway ` + to + `

Or as a service of a machine ` + service + `  sudo /usr/local/bin/dcimsum gateway install ` + to + ` --token-file gateway.token

Or by hand:

  dcimsum gateway ` + to + ` --token-file gateway.token
`
}

// gatewaysSet changes what a flag is given for.
func gatewaysSet(fs *flag.FlagSet, args []string, stdout io.Writer) error {
	name := fs.String("name", "", "another name for it")
	text := fs.String("description", "", "a line about it")
	keep := fs.Bool("keep-reading", false, "go on reading over SSH and Redfish too while the line is cut; --keep-reading=false stops that")
	c, one, err := gatewayOf(fs, args)
	if err != nil {
		return err
	}
	in, some := one.gatewayIn, false
	fs.Visit(func(f *flag.Flag) {
		some = true
		switch f.Name {
		case "name":
			in.Name = *name
		case "description":
			in.Description = *text
		case "keep-reading":
			in.KeepReading = *keep
		}
	})
	if !some {
		return errors.New("say what to change: --name, --description or --keep-reading")
	}
	var got gateway
	if _, err := c.ask(http.MethodPut, "/gateways/"+strconv.FormatInt(one.ID, 10), one.Version, in, &got); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Changed %s.\n", visible(got.Name))
	return nil
}
