package main

// The commands that look things up on a server and print them: as a table to read, or with --json
// as the API gives them, for scripts. Each is the twin of a page of the web interface.

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"text/tabwriter"
)

// look is one of these commands: its flags with --json among them, and where it prints.
type look struct {
	*flag.FlagSet
	asJSON *bool
	stdout io.Writer
	stderr io.Writer
}

func newLook(name string, stdout, stderr io.Writer) *look {
	fs := flag.NewFlagSet("dcimsum "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return &look{fs, fs.Bool("json", false, "print JSON, for scripts"), stdout, stderr}
}

// json prints what the server sent, indented and safe for a terminal.
func (l *look) json(v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	_, err = l.stdout.Write(append(visibleJSON(b), '\n'))
	return err
}

// table prints rows under headings. Every word may come from the server, so each goes through
// visible: a tab or a newline in a name would also break the table.
func (l *look) table(heads []string, rows [][]string) error {
	w := tabwriter.NewWriter(l.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, strings.Join(heads, "\t"))
	for _, r := range rows {
		cells := make([]string, len(r))
		for i, c := range r {
			cells[i] = visible(c)
		}
		fmt.Fprintln(w, strings.Join(cells, "\t"))
	}
	return w.Flush()
}

// counted says on standard error how many things were listed, apart from the table itself.
func (l *look) counted(n int, one, many string) {
	word := many
	if n == 1 {
		word = one
	}
	fmt.Fprintf(l.stderr, "%d %s\n", n, word)
}

// page is a list as the server answers it. Each item is kept as it came, so that --json prints all
// of it, and read again into what the table shows.
type page struct {
	Items []json.RawMessage `json:"items"`
	Total int               `json:"total"`
}

// listAll reads every page of a list.
func listAll(c *apiClient, path string, query url.Values) ([]json.RawMessage, error) {
	all := []json.RawMessage{}
	for {
		q := url.Values{}
		for k, v := range query {
			q[k] = v
		}
		q.Set("limit", "1000")
		q.Set("offset", strconv.Itoa(len(all)))
		var p page
		if _, err := c.do(http.MethodGet, path+"?"+q.Encode(), nil, &p); err != nil {
			return nil, err
		}
		all = append(all, p.Items...)
		if len(p.Items) == 0 || len(all) >= p.Total {
			return all, nil
		}
	}
}

// readAs reads kept items into the part of them a table shows.
func readAs[T any](items []json.RawMessage) ([]T, error) {
	out := make([]T, len(items))
	for i, b := range items {
		if err := json.Unmarshal(b, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// num writes a number that may not be there, and nothing for one that is not.
func num(n *int64) string {
	if n == nil {
		return ""
	}
	return strconv.FormatInt(*n, 10)
}

// network is the part of a network the commands show.
type network struct {
	ID        int64    `json:"id"`
	CIDR      string   `json:"cidr"`
	Name      string   `json:"name"`
	VLAN      *int64   `json:"vlan"`
	VLANName  string   `json:"vlan_name"`
	Gateway   string   `json:"gateway"`
	DNS       []string `json:"dns"`
	SiteName  string   `json:"site_name"`
	Used      int64    `json:"used"`
	Size      int64    `json:"size"`
	Conflicts int64    `json:"conflicts"`
}

// networksCmd lists the networks of the address plan with how full each is.
func networksCmd(args []string, stdout, stderr io.Writer) error {
	l := newLook("networks", stdout, stderr)
	if err := parseOnlyFlags(l.FlagSet, args); err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	var p page
	if _, err := c.do(http.MethodGet, "/prefixes", nil, &p); err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(p.Items)
	}
	list, err := readAs[network](p.Items)
	if err != nil {
		return err
	}
	rows := make([][]string, 0, len(list))
	for _, n := range list {
		// A /64 holds more addresses than are worth writing, and its size comes capped.
		size := strconv.FormatInt(n.Size, 10)
		if n.Size >= 1<<52 {
			size = "many"
		}
		clash := ""
		if n.Conflicts > 0 {
			clash = strconv.FormatInt(n.Conflicts, 10)
		}
		rows = append(rows, []string{n.CIDR, n.Name, strings.TrimSpace(num(n.VLAN) + " " + n.VLANName), n.SiteName, n.Gateway,
			strings.Join(n.DNS, ", "), strconv.FormatInt(n.Used, 10) + " / " + size, clash})
	}
	if err := l.table([]string{"NETWORK", "NAME", "VLAN", "SITE", "GATEWAY", "DNS", "IN USE", "CONFLICTS"}, rows); err != nil {
		return err
	}
	l.counted(len(rows), "network", "networks")
	return nil
}

// addressesCmd lists who has the addresses of one network, or says its first free one.
func addressesCmd(args []string, stdout, stderr io.Writer) error {
	l := newLook("addresses", stdout, stderr)
	clashing := l.Bool("conflicts", false, "only addresses that more than one thing claims")
	free := l.Bool("free", false, "print the first free address outside the DHCP range, and nothing else")
	words, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(words) == 0 {
		return errors.New("give the network: dcimsum addresses 10.0.0.0/24")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	var networks struct {
		Items []network `json:"items"`
	}
	if _, err := c.do(http.MethodGet, "/prefixes", nil, &networks); err != nil {
		return err
	}
	// Compared as networks: 10.0.0.5/24 is 10.0.0.0/24.
	asked := words[0]
	if p, err := netip.ParsePrefix(asked); err == nil {
		asked = p.Masked().String()
	}
	var id int64
	for _, n := range networks.Items {
		if n.CIDR == asked {
			id = n.ID
		}
	}
	if id == 0 {
		return fmt.Errorf("there is no network %q (dcimsum networks lists them)", words[0])
	}
	path := "/prefixes/" + strconv.FormatInt(id, 10) + "/addresses"
	if *free {
		var a struct {
			FirstFree string `json:"first_free"`
		}
		if _, err := c.do(http.MethodGet, path+"?limit=1", nil, &a); err != nil {
			return err
		}
		if a.FirstFree == "" {
			return fmt.Errorf("%s has no free address", asked)
		}
		fmt.Fprintln(stdout, visible(a.FirstFree))
		return nil
	}
	q := url.Values{}
	if len(words) > 1 {
		q.Set("q", strings.Join(words[1:], " "))
	}
	if *clashing {
		q.Set("conflicts", "true")
	}
	items, err := listAll(c, path, q)
	if err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(items)
	}
	list, err := readAs[struct {
		Address  string `json:"address"`
		Conflict bool   `json:"conflict"`
		DHCP     bool   `json:"dhcp"`
		Uses     []struct {
			Kind       string `json:"kind"`
			DeviceName string `json:"device_name"`
			Interface  string `json:"interface"`
			Name       string `json:"name"`
		} `json:"uses"`
	}](items)
	if err != nil {
		return err
	}
	rows := make([][]string, 0, len(list))
	for _, a := range list {
		uses := make([]string, 0, len(a.Uses))
		for _, u := range a.Uses {
			// "cn01 (host)", "cn01 (seen on eth0)", "Load balancer (reserved)".
			how := u.Kind
			if u.Interface != "" {
				how += " on " + u.Interface
			}
			who := u.DeviceName
			if who == "" {
				who = u.Name
			}
			uses = append(uses, strings.TrimSpace(who+" ("+how+")"))
		}
		notes := []string{}
		if a.Conflict {
			notes = append(notes, "conflict")
		}
		if a.DHCP {
			notes = append(notes, "in the DHCP range")
		}
		rows = append(rows, []string{a.Address, strings.Join(uses, ", "), strings.Join(notes, ", ")})
	}
	if err := l.table([]string{"ADDRESS", "USED BY", "NOTES"}, rows); err != nil {
		return err
	}
	l.counted(len(rows), "address", "addresses")
	return nil
}
