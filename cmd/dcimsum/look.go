package main

// The commands that look things up on a server and print them: as a table to read, or with --json
// as the API gives them, for scripts. Each is the twin of a page of the web interface.

import (
	"cmp"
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

// findDevice is the id of the device of a name, in any case as the server tells names apart.
func findDevice(c *apiClient, name string) (int64, error) {
	name = strings.TrimSpace(name)
	list, err := c.listDevices(url.Values{"q": {name}})
	if err != nil {
		return 0, err
	}
	for _, d := range list {
		if strings.EqualFold(d.Name, name) {
			return d.ID, nil
		}
	}
	return 0, fmt.Errorf("there is no device %q", name)
}

// cableEnd is a port of a device as the API writes it.
type cableEnd struct {
	DeviceID   int64  `json:"device_id"`
	DeviceName string `json:"device_name"`
	Port       string `json:"port"`
}

func (e *cableEnd) String() string {
	if e == nil {
		return ""
	}
	return e.DeviceName + " " + e.Port
}

// portsCmd lists a device's ports with the cable on record beside what LLDP sees at each, from the
// device and from the ones plugged into it.
func portsCmd(args []string, stdout, stderr io.Writer) error {
	l := newLook("ports", stdout, stderr)
	free := l.Bool("free", false, "also the ports with nothing at them")
	words, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(words) == 0 || len(words) > 2 {
		return errors.New("give the device: dcimsum ports NAME [PORT]")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	id, err := findDevice(c, words[0])
	if err != nil {
		return err
	}
	q := url.Values{}
	if len(words) == 2 {
		q.Set("port", words[1])
	}
	if *free {
		q.Set("free", "true")
	}
	var p page
	if _, err := c.do(http.MethodGet, "/devices/"+strconv.FormatInt(id, 10)+"/ports?"+q.Encode(), nil, &p); err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(p.Items)
	}
	type peer struct {
		DeviceName string `json:"device_name"`
		SystemName string `json:"system_name"`
		Port       string `json:"port"`
		Stale      bool   `json:"stale"`
		By         string `json:"by"`
	}
	list, err := readAs[struct {
		Port  string          `json:"port"`
		Cable json.RawMessage `json:"cable"`
		Peer  *cableEnd       `json:"peer"`
		Seen  []peer          `json:"seen"`
		State string          `json:"state"`
	}](p.Items)
	if err != nil {
		return err
	}
	rows := make([][]string, 0, len(list))
	for _, x := range list {
		cable := x.Peer.String()
		if x.Cable != nil && x.Peer == nil {
			cable = "other end not on record"
		}
		var sees []string
		for _, s := range x.Seen {
			name := s.DeviceName
			if name == "" {
				name = s.SystemName
			}
			said := strings.TrimSpace(name + " " + s.Port)
			if s.By == "mac" {
				said += " (by its MAC address)"
			}
			if s.Stale {
				said += " (before the last collection failed)"
			}
			sees = append(sees, said)
		}
		state := x.State
		// A cable that nothing can be held against needs no word.
		if state == "unseen" {
			state = ""
		}
		rows = append(rows, []string{x.Port, cable, strings.Join(sees, ", "), state})
	}
	if err := l.table([]string{"PORT", "CABLE ON RECORD", "SEEN THERE", "STATE"}, rows); err != nil {
		return err
	}
	l.counted(len(rows), "port", "ports")
	return nil
}

// macsCmd lists the MAC addresses a switch has learned at its ports, with the devices on record
// that have them.
func macsCmd(args []string, stdout, stderr io.Writer) error {
	l := newLook("macs", stdout, stderr)
	words, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(words) == 0 {
		return errors.New("give the switch: dcimsum macs NAME [TEXT]")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	id, err := findDevice(c, words[0])
	if err != nil {
		return err
	}
	q := url.Values{}
	if len(words) > 1 {
		q.Set("q", strings.Join(words[1:], " "))
	}
	items, err := listAll(c, "/devices/"+strconv.FormatInt(id, 10)+"/macs", q)
	if err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(items)
	}
	list, err := readAs[struct {
		Port      string `json:"port"`
		MAC       string `json:"mac"`
		VLAN      int64  `json:"vlan"`
		OwnerName string `json:"owner_name"`
		Interface string `json:"interface"`
	}](items)
	if err != nil {
		return err
	}
	rows := make([][]string, 0, len(list))
	for _, x := range list {
		vlan := ""
		if x.VLAN != 0 {
			vlan = strconv.FormatInt(x.VLAN, 10)
		}
		rows = append(rows, []string{x.Port, x.MAC, vlan, strings.TrimSpace(x.OwnerName + " " + x.Interface)})
	}
	if err := l.table([]string{"PORT", "MAC ADDRESS", "VLAN", "DEVICE"}, rows); err != nil {
		return err
	}
	l.counted(len(rows), "address", "addresses")
	return nil
}

// linksCmd lists the links seen that no cable on record stands for, and with --record records a
// cable for each of them.
func linksCmd(args []string, stdout, stderr io.Writer) error {
	l := newLook("links", stdout, stderr)
	record := l.Bool("record", false, "record a cable for each link listed")
	kind := l.String("kind", "", "with --record: copper (the default), fiber, dac, aoc, infiniband, power or other; a link over InfiniBand is recorded as one unless this says something else")
	dev := l.String("device", "", "only the links of this device")
	by := l.String("by", "", "lldp or mac: only the links that LLDP sees, or only those that just a switch's MAC table tells")
	text, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if *by != "" && *by != "lldp" && *by != "mac" {
		return fmt.Errorf("--by is lldp or mac, not %q", *by)
	}
	// A MAC table says that a device is behind a port, and not that it is plugged in there: such
	// links are recorded when they are asked for by name.
	if *record && *by == "" {
		*by = "lldp"
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q := url.Values{}
	if len(text) > 0 {
		q.Set("q", strings.Join(text, " "))
	}
	if *dev != "" {
		id, err := findDevice(c, *dev)
		if err != nil {
			return err
		}
		q.Set("device_id", strconv.FormatInt(id, 10))
	}
	items, err := listAll(c, "/cables/links", q)
	if err != nil {
		return err
	}
	type link struct {
		A       cableEnd `json:"a"`
		B       cableEnd `json:"b"`
		CableID int64    `json:"cable_id"`
		Both    bool     `json:"both"`
		By      string   `json:"by"`
		Medium  string   `json:"medium"`
	}
	all, err := readAs[link](items)
	if err != nil {
		return err
	}
	list, kept := all[:0:0], items[:0:0]
	for i, x := range all {
		if *by == "" || x.By == *by {
			list, kept = append(list, x), append(kept, items[i])
		}
	}
	if *record {
		// As many at once as one request takes; each request is recorded whole or not at all.
		created, completed := 0, 0
		for rest := list; len(rest) > 0; {
			n := min(len(rest), 1000)
			pairs := make([]map[string]any, n)
			for i, x := range rest[:n] {
				pairs[i] = map[string]any{"a": map[string]any{"device_id": x.A.DeviceID, "port": x.A.Port}, "b": map[string]any{"device_id": x.B.DeviceID, "port": x.B.Port}}
				if *kind == "" && x.Medium == "infiniband" {
					pairs[i]["kind"] = x.Medium
				}
			}
			var done struct{ Created, Completed int }
			if _, err := c.do(http.MethodPost, "/cables/connect", map[string]any{"kind": cmp.Or(*kind, "copper"), "links": pairs}, &done); err != nil {
				return fmt.Errorf("%d cables recorded before this: %w", created+completed, err)
			}
			created, completed, rest = created+done.Created, completed+done.Completed, rest[n:]
		}
		fmt.Fprintf(stdout, "Recorded %d cables", created)
		if completed > 0 {
			fmt.Fprintf(stdout, " and the other end of %d more", completed)
		}
		fmt.Fprintln(stdout, ".")
		return nil
	}
	if *l.asJSON {
		return l.json(kept)
	}
	rows := make([][]string, 0, len(list))
	for _, x := range list {
		note := ""
		if x.By == "mac" {
			note = "by its MAC address"
		}
		if x.Both {
			note = "seen from both ends"
		}
		if x.Medium == "infiniband" {
			note = strings.TrimSuffix("InfiniBand, "+note, ", ")
		}
		if x.CableID != 0 {
			note = strings.TrimPrefix(note+", a cable with one end on record", ", ")
		}
		rows = append(rows, []string{x.A.String(), x.B.String(), note})
	}
	if err := l.table([]string{"A END", "B END", "NOTES"}, rows); err != nil {
		return err
	}
	l.counted(len(rows), "link", "links")
	return nil
}
