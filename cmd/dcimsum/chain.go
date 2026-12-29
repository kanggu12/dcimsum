package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/shell"
)

// The chain of power above the PDUs, as the Power page shows and records it: the sources, the
// panels they feed, the circuits of the panels and the PDUs plugged into them. Each subcommand's
// help is in the tables of flags.go.

// chainCmd runs a subcommand of power-chain; without one it shows the chain.
func chainCmd(args []string, stdout, stderr io.Writer) error {
	what := "show"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		what, args = args[0], args[1:]
	}
	switch what {
	case "show":
		return chainShow(args, stdout, stderr)
	case "fail":
		return chainFail(args, stdout, stderr)
	case "feeds":
		return chainFeeds(args, stdout, stderr)
	case "add", "set":
		return chainWrite(what, args, stdout, stderr)
	case "build":
		return chainBuild(args, stdout, stderr)
	case "remove":
		return chainRemove(args, stdout, stderr)
	case "plug":
		return chainPlug(args, stdout, stderr)
	case "units":
		return chainUnits(args, stdout, stderr)
	case "tie":
		return chainTie(args, stdout, stderr)
	}
	return fmt.Errorf("power-chain has no %q (dcimsum power-chain -h lists what it does)", what)
}

// chainFlags is the flag set of a subcommand, named after it for its help.
func chainFlags(stderr io.Writer, sub string) *flag.FlagSet {
	fs := flag.NewFlagSet("dcimsum power-chain "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

// part is the part of the chain that a level and a name in the terminal stand for.
type part struct {
	ID      int64
	Version int64
	Name    string
	path    string
}

// findPart finds a source, a panel or a circuit by its name, or a PDU by the name of its device.
func findPart(c *apiClient, level, name string) (*part, error) {
	var found []part
	switch level {
	case "source":
		list, _, err := listOf[model.PowerSource](c, "/power/sources")
		if err != nil {
			return nil, err
		}
		for _, s := range list {
			if strings.EqualFold(s.Name, name) {
				found = append(found, part{s.ID, s.Version, s.Name, "/power/sources/"})
			}
		}
	case "panel":
		list, _, err := listOf[model.PowerPanel](c, "/power/panels")
		if err != nil {
			return nil, err
		}
		for _, p := range list {
			if strings.EqualFold(p.Name, name) || strings.EqualFold(p.RoomName+"/"+p.Name, name) {
				found = append(found, part{p.ID, p.Version, p.RoomName + "/" + p.Name, "/power/panels/"})
			}
		}
	case "circuit":
		list, _, err := listOf[model.PowerCircuit](c, "/power/circuits")
		if err != nil {
			return nil, err
		}
		for _, k := range list {
			if strings.EqualFold(k.Name, name) || strings.EqualFold(k.PanelName+"/"+k.Name, name) {
				found = append(found, part{k.ID, k.Version, k.PanelName + "/" + k.Name, "/power/circuits/"})
			}
		}
	case "pdu":
		devices, err := c.devicesNamed([]string{name})
		if err != nil {
			return nil, err
		}
		return &part{ID: devices[0].ID, Name: devices[0].Name}, nil
	default:
		return nil, fmt.Errorf("%q is not a part of the chain: say source, panel, circuit or pdu", level)
	}
	switch len(found) {
	case 1:
		return &found[0], nil
	case 0:
		return nil, fmt.Errorf("there is no %s %q (dcimsum power-chain lists them)", level, name)
	}
	var names []string
	for _, p := range found {
		names = append(names, strconv.Quote(visible(p.Name)))
	}
	return nil, fmt.Errorf("%q is the name of %d of them: give %s", name, len(found), strings.Join(names, " or "))
}

// chainShow prints the chain as a tree, a part a line, and the racks with what they have left.
func chainShow(args []string, stdout, stderr io.Writer) error {
	fs := chainFlags(stderr, "show")
	room := fs.String("room", "", "only the panels in this room and the PDUs in its racks")
	rack := fs.String("rack", "", "only the PDUs in this rack and what is above them")
	asJSON := fs.Bool("json", false, "print JSON, for scripts")
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q := url.Values{}
	if *room != "" {
		r, err := findRoom(c, *room)
		if err != nil {
			return err
		}
		q.Set("room_id", strconv.FormatInt(r.ID, 10))
	}
	if *rack != "" {
		k, err := c.rackNamed(*rack, *room)
		if err != nil {
			return err
		}
		q.Set("rack_id", strconv.FormatInt(k.ID, 10))
	}
	var v model.PowerChain
	if _, err := c.do(http.MethodGet, "/power?"+q.Encode(), nil, &v); err != nil {
		return err
	}
	if *asJSON {
		return printJSON(stdout, v)
	}
	if len(v.Nodes) == 0 {
		fmt.Fprintln(stdout, "No sources, panels or circuits are recorded. Add them with "+shell.Tint(stdout, "dcimsum power-chain add")+".")
		return nil
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "PART\tSIDE\tWHERE\tKW\tRATED KW\tUSE\tIF ANOTHER FAILS\tDEVICES")
	for _, n := range chainOrder(v.Nodes) {
		depth := map[string]int{"source": 0, "panel": 1, "circuit": 2, "pdu": 3}[n.Level]
		use, worst := "", ""
		if n.Known && n.RatedW != nil && *n.RatedW > 0 {
			use = strconv.FormatFloat(math.Round(n.LoadW / *n.RatedW * 100), 'f', 0, 64) + "%"
		}
		if n.WorstW != nil && n.WorstIf != nil {
			worst = kw(n.WorstW) + " kW, " + visible(n.WorstIf.Name)
			if n.RatedW != nil && *n.WorstW > *n.RatedW {
				worst += ", over"
			}
		}
		where := visible(n.RackName)
		// A part whose devices say nothing carries what nobody knows, and not nothing.
		load := "-"
		if n.Known {
			load = kw(&n.LoadW)
		}
		if n.Measured {
			load += " measured"
		}
		fmt.Fprintf(w, "%s%s\t%s\t%s\t%s\t%s\t%s\t%s\t%d of %d read\n", strings.Repeat("  ", depth), visible(n.Name), visible(n.Side), where,
			load, kw(n.RatedW), use, worst, n.Read, n.Devices)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if v.OneSource > 0 {
		// The page's word is power cable, and one device is said as one.
		if v.OneSource == 1 {
			fmt.Fprintln(stdout, "\n1 device has all its power cables through one part ("+shell.Tint(stdout, "dcimsum issues power.single_source")+").")
		} else {
			fmt.Fprintf(stdout, "\n%d devices have all their power cables through one part (%s).\n", v.OneSource, shell.Tint(stdout, "dcimsum issues power.single_source"))
		}
	}
	if v.Unplugged > 0 {
		fmt.Fprintf(stdout, "\n%d PDUs are on no circuit (%s).\n", v.Unplugged, shell.Tint(stdout, "dcimsum power-chain plug"))
	}
	if len(v.Racks) == 0 {
		return nil
	}
	fmt.Fprintln(stdout)
	w = tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ROOM\tRACK\tBUDGET KW\tKW\tLEFT KW")
	for _, r := range v.Racks {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", visible(r.RoomName), visible(r.RackName), kw(r.BudgetW), kw(r.LoadW), kw(r.LeftW))
	}
	return w.Flush()
}

// chainOrder puts each part under the part above it, in the order the server gives them.
func chainOrder(nodes []model.PowerNode) []model.PowerNode {
	parentLevel := map[string]string{"panel": "source", "circuit": "panel", "pdu": "circuit"}
	kids := map[string][]model.PowerNode{}
	known := map[string]bool{}
	for _, n := range nodes {
		known[n.Level+strconv.FormatInt(n.ID, 10)] = true
	}
	var top []model.PowerNode
	for _, n := range nodes {
		if n.ParentID != nil && known[parentLevel[n.Level]+strconv.FormatInt(*n.ParentID, 10)] {
			key := parentLevel[n.Level] + strconv.FormatInt(*n.ParentID, 10)
			kids[key] = append(kids[key], n)
			continue
		}
		top = append(top, n)
	}
	var out []model.PowerNode
	var walk func(n model.PowerNode)
	walk = func(n model.PowerNode) {
		out = append(out, n)
		for _, k := range kids[n.Level+strconv.FormatInt(n.ID, 10)] {
			walk(k)
		}
	}
	for _, n := range top {
		walk(n)
	}
	return out
}

// chainFail prints what a failure of one part does.
func chainFail(args []string, stdout, stderr io.Writer) error {
	fs := chainFlags(stderr, "fail")
	asJSON := fs.Bool("json", false, "print JSON, for scripts")
	words, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(words) != 2 {
		return errors.New("say what fails: dcimsum power-chain fail source|panel|circuit|pdu NAME")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	p, err := findPart(c, words[0], words[1])
	if err != nil {
		return err
	}
	var v model.PowerFailure
	q := url.Values{"level": {words[0]}, "id": {strconv.FormatInt(p.ID, 10)}}
	if _, err := c.do(http.MethodGet, "/power/failure?"+q.Encode(), nil, &v); err != nil {
		return err
	}
	if *asJSON {
		return printJSON(stdout, v)
	}
	fmt.Fprintf(stdout, "If %s fails: dark %d, left on one way %d.\n", visible(v.Failed.Name), len(v.Dark), len(v.OneWay))
	list := func(head string, devices []model.PowerDevice) {
		if len(devices) == 0 {
			return
		}
		fmt.Fprintf(stdout, "\n%s\n", head)
		w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "DEVICE\tRACK\tWATTS\tCORDS LEFT\tPOWER SUPPLY OUT")
		for _, d := range devices {
			watts := ""
			if d.PowerW != nil {
				watts = strconv.FormatFloat(*d.PowerW, 'f', 0, 64)
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%d of %d\t%s\n", visible(d.Name), visible(d.RackName), watts, d.Left, d.Cords, visible(strings.Join(d.SuppliesOut, ", ")))
		}
		w.Flush()
	}
	list("Dark:", v.Dark)
	list("On one way:", v.OneWay)
	if len(v.Loads) > 0 {
		fmt.Fprintln(stdout, "\nLoads that change:")
		w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "PART\tKW BEFORE\tKW AFTER\tRATED KW\tUSE AFTER")
		for _, l := range v.Loads {
			use := ""
			if l.RatedW != nil && *l.RatedW > 0 {
				use = strconv.FormatFloat(math.Round(l.AfterW / *l.RatedW * 100), 'f', 0, 64) + "%"
			}
			fmt.Fprintf(w, "%s %s\t%s\t%s\t%s\t%s\n", l.Level, visible(l.Name), kw(&l.BeforeW), kw(&l.AfterW), kw(l.RatedW), use)
		}
		w.Flush()
	}
	return nil
}

// chainFeeds prints where a device's power comes from.
func chainFeeds(args []string, stdout, stderr io.Writer) error {
	fs := chainFlags(stderr, "feeds")
	asJSON := fs.Bool("json", false, "print JSON, for scripts")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("name one device: dcimsum power-chain feeds DEVICE")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	devices, err := c.devicesNamed(names)
	if err != nil {
		return err
	}
	var v model.DeviceFeeds
	if _, err := c.do(http.MethodGet, "/devices/"+strconv.FormatInt(devices[0].ID, 10)+"/feeds", nil, &v); err != nil {
		return err
	}
	if *asJSON {
		return printJSON(stdout, v)
	}
	if len(v.Cords) == 0 {
		fmt.Fprintf(stdout, "%s has no power cables on record.\n", visible(devices[0].Name))
		return nil
	}
	name := func(r *model.PowerRef) string {
		if r == nil {
			return ""
		}
		return visible(r.Name)
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "PORT\tPDU\tOUTLET\tCIRCUIT\tPANEL\tSOURCE\tSIDE")
	for _, k := range v.Cords {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", visible(k.Port), name(k.PDU), visible(k.Outlet), name(k.Circuit), name(k.Panel), name(k.Source), visible(k.Side))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	all := "All of its power cables come"
	for _, k := range v.Cords {
		if k.SupplyOut != "" {
			fmt.Fprintf(stdout, "\n%s: %s has a fault and gives no power.\n", visible(k.Port), visible(k.SupplyOut))
			all = "The power it still gets all comes"
		}
	}
	if v.Shared != nil {
		fmt.Fprintf(stdout, "\n%s through the %s %s.\n", all, v.Shared.Level, visible(v.Shared.Name))
	}
	return nil
}

// chainWrite adds a source, a panel or a circuit, or changes one. A change reads the whole record
// first, so that what is not given stays as it was.
func chainWrite(verb string, args []string, stdout, stderr io.Writer) error {
	fs := chainFlags(stderr, verb)
	fs.String("name", "", "its new name (set)")
	fs.String("kind", "", "of a source: ups or utility")
	fs.String("side", "", "of a source: the word for its side, such as A")
	fs.Int64("rated", 0, "of a source: what it can give, in watts; 0 takes it away")
	fs.String("room", "", "of a panel: the room it hangs in; of a circuit: the room of its panel")
	fs.String("source", "", "of a panel: what feeds it; an empty text takes it away")
	fs.Int64("volts", 0, "of a panel or a circuit: its rated voltage, between two phases when it has three")
	fs.Int64("amps", 0, "of a panel or a circuit: what its breaker allows")
	fs.Int64("phases", 0, "of a panel or a circuit: 1 or 3")
	fs.String("breaker", "", "of a circuit: the number of its breaker in the panel")
	count := fs.Int("count", 1, "how many circuits to add; their names, and their breakers, count on from the first (add)")
	fs.String("description", "", "a line about it")
	words, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(words) != 2 {
		return fmt.Errorf("say what to %s: dcimsum power-chain %s source|panel|circuit NAME", verb, verb)
	}
	level, name := words[0], words[1]
	if *count != 1 && (verb != "add" || level != "circuit") {
		return errors.New("--count is how many circuits to add: dcimsum power-chain add circuit PANEL/NAME --count N")
	}
	if *count < 1 || *count > 100 {
		return errors.New("--count takes a number from 1 to 100")
	}
	given := map[string]string{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = f.Value.String() })
	c, err := loadClient()
	if err != nil {
		return err
	}
	body := map[string]any{}
	var at string
	var p *part
	if verb == "set" {
		if len(given) == 0 {
			return errors.New("say what to change (dcimsum power-chain -h lists the flags)")
		}
		if p, err = findPart(c, level, name); err != nil {
			return err
		}
		at = p.path + strconv.FormatInt(p.ID, 10)
		if _, err := c.do(http.MethodGet, at, nil, &body); err != nil {
			return err
		}
		// Only what the record is made of goes back: the names of what it points at are read with it.
		keep := map[string][]string{
			"source":  {"name", "kind", "side", "rated_w", "device_id", "description"},
			"panel":   {"room_id", "source_id", "name", "volts", "amps", "phases", "description"},
			"circuit": {"panel_id", "name", "breaker", "volts", "amps", "phases", "description"},
		}[level]
		for k := range body {
			if !slices.Contains(keep, k) {
				delete(body, k)
			}
		}
		if v, ok := given["name"]; ok {
			body["name"] = v
		}
	} else {
		body["name"] = name
	}
	num := func(flagName, field string) {
		if v, ok := given[flagName]; ok {
			n, _ := strconv.ParseInt(v, 10, 64)
			if n == 0 {
				body[field] = nil
			} else {
				body[field] = n
			}
		}
	}
	text := func(flagName, field string) {
		if v, ok := given[flagName]; ok {
			body[field] = v
		}
	}
	switch level {
	case "source":
		text("kind", "kind")
		text("side", "side")
		num("rated", "rated_w")
		text("description", "description")
		if verb == "add" {
			at = "/power/sources"
		}
	case "panel":
		if v, ok := given["room"]; ok || verb == "add" {
			if !ok {
				return errors.New("say which room the panel hangs in: --room ROOM")
			}
			r, err := findRoom(c, v)
			if err != nil {
				return err
			}
			body["room_id"] = r.ID
		}
		if v, ok := given["source"]; ok {
			body["source_id"] = nil
			if v != "" {
				s, err := findPart(c, "source", v)
				if err != nil {
					return err
				}
				body["source_id"] = s.ID
			}
		}
		num("volts", "volts")
		num("amps", "amps")
		num("phases", "phases")
		text("description", "description")
		if verb == "add" {
			at = "/power/panels"
		}
	case "circuit":
		if verb == "add" {
			panel, own, ok := strings.Cut(name, "/")
			if !ok {
				return errors.New("name the circuit with its panel: PANEL/NAME")
			}
			if room := given["room"]; room != "" {
				panel = room + "/" + panel
			}
			pp, err := findPart(c, "panel", panel)
			if err != nil {
				return err
			}
			body["panel_id"], body["name"] = pp.ID, own
			at = "/power/circuits"
		}
		num("volts", "volts")
		num("amps", "amps")
		num("phases", "phases")
		text("breaker", "breaker")
		text("description", "description")
	default:
		return fmt.Errorf("%q is not a part of the chain that is recorded: say source, panel or circuit", level)
	}
	if verb == "add" && level == "circuit" {
		// The panel says what is left out: the voltage and the amps are those of its last circuit.
		own := body["name"].(string)
		names := namesFrom(own, *count)
		many := map[string]any{"names": names}
		for _, k := range []string{"volts", "amps", "phases", "description"} {
			if v := body[k]; v != nil {
				many[k] = v
			}
		}
		if v, _ := body["breaker"].(string); v != "" {
			many["breakers"] = breakersFrom(v, *count)
		}
		if _, err := c.do(http.MethodPost, "/power/panels/"+fmt.Sprint(body["panel_id"])+"/circuits", many, nil); err != nil {
			return err
		}
		if *count == 1 {
			fmt.Fprintf(stdout, "Added the circuit %s.\n", visible(name))
		} else {
			fmt.Fprintf(stdout, "Added %d circuits, %s to %s.\n", len(names), visible(names[0]), visible(names[len(names)-1]))
		}
		return nil
	}
	if verb == "add" {
		var made struct {
			ID int64 `json:"id"`
		}
		if _, err := c.do(http.MethodPost, at, body, &made); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Added the %s %s.\n", level, visible(name))
		return nil
	}
	if _, err := c.ask(http.MethodPut, at, p.Version, body, nil); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Changed the %s %s.\n", level, visible(p.Name))
	return nil
}

// breakersFrom are the breakers of n circuits in a row: the numbers after the first, each circuit as
// many poles on as it has (1, 2, 3 and 1,3,5, then 7,9,11). A breaker that is no numbers is that of the
// first alone.
func breakersFrom(first string, n int) []string {
	out := make([]string, n)
	out[0] = first
	var poles []int
	for _, p := range strings.Split(first, ",") {
		v, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			return out
		}
		poles = append(poles, v)
	}
	step := 1
	if k := len(poles); k > 1 {
		step = poles[k-1] - poles[0] + poles[1] - poles[0]
	}
	for i := 1; i < n; i++ {
		var next []string
		for _, p := range poles {
			next = append(next, strconv.Itoa(p+i*step))
		}
		out[i] = strings.Join(next, ",")
	}
	return out
}

// chainRemove deletes a source, a panel with its circuits, or a circuit.
func chainRemove(args []string, stdout, stderr io.Writer) error {
	fs := chainFlags(stderr, "remove")
	words, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(words) != 2 || words[0] == "pdu" {
		return errors.New("say what to remove: dcimsum power-chain remove source|panel|circuit NAME")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	p, err := findPart(c, words[0], words[1])
	if err != nil {
		return err
	}
	if _, err := c.ask(http.MethodDelete, p.path+strconv.FormatInt(p.ID, 10), p.Version, nil, nil); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Removed the %s %s.\n", words[0], visible(p.Name))
	return nil
}

// sideOf reads a side of a chain to build: A, or A=SOURCE/PANEL.
func sideOf(s string) (map[string]any, error) {
	side, names, given := strings.Cut(s, "=")
	source, panel := "UPS-"+side, "PDP-"+side
	if given {
		var ok bool
		if source, panel, ok = strings.Cut(names, "/"); !ok {
			return nil, fmt.Errorf("%q names no panel: write it as A=SOURCE/PANEL", s)
		}
	}
	if side == "" || source == "" || panel == "" {
		return nil, fmt.Errorf("%q is no side: write A, or A=SOURCE/PANEL", s)
	}
	return map[string]any{"side": side, "source": source, "panel": panel}, nil
}

// chainBuild makes a room's chain in one go.
func chainBuild(args []string, stdout, stderr io.Writer) error {
	fs := chainFlags(stderr, "build")
	room := fs.String("room", "", "the room whose racks are fed")
	var sides []map[string]any
	fs.Func("side", "a way that power comes to the racks, as A, or A=SOURCE/PANEL for other names than UPS-A and PDP-A; give one for each", func(s string) error {
		v, err := sideOf(s)
		sides = append(sides, v)
		return err
	})
	var racks []string
	fs.Func("rack", "only this rack; give one for each", func(s string) error {
		racks = append(racks, s)
		return nil
	})
	volts := fs.Int64("volts", 0, "the voltage of the circuits, between two phases when they have three")
	amps := fs.Int64("amps", 0, "what the breaker of each circuit allows")
	phases := fs.Int64("phases", 1, "1 or 3")
	kind := fs.String("source-kind", "ups", "what each source that is made is: ups or utility")
	rated := fs.Int64("rated", 0, "what each source that is made can give, in watts")
	outlets := fs.Int64("outlets", 0, "how many outlets each new PDU has")
	noPDUs := fs.Bool("no-pdus", false, "make no new PDUs: the circuits, with the PDUs of the racks that are plugged in nowhere")
	dry := fs.Bool("dry-run", false, "say what would be made, and make nothing")
	asJSON := fs.Bool("json", false, "print JSON, for scripts")
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	switch {
	case *room == "":
		return errors.New("say which room: --room ROOM")
	case len(sides) == 0:
		return errors.New("say which ways power comes to the racks: --side A --side B")
	case *volts == 0 || *amps == 0:
		return errors.New("say what the circuits are: --volts 230 --amps 32")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	r, err := findRoom(c, *room)
	if err != nil {
		return err
	}
	body := map[string]any{"room_id": r.ID, "sides": sides, "volts": *volts, "amps": *amps, "phases": *phases, "no_pdus": *noPDUs, "dry_run": *dry}
	if *outlets != 0 {
		body["outlets"] = *outlets
	}
	for _, s := range sides {
		s["source_kind"] = *kind
		if *rated != 0 {
			s["rated_w"] = *rated
		}
	}
	if len(racks) > 0 {
		all, err := c.racks()
		if err != nil {
			return err
		}
		// Of the room that was found: another site may have a room of the same name.
		all = slices.DeleteFunc(all, func(k rackRow) bool { return k.RoomID != r.ID })
		var ids []int64
		for _, name := range racks {
			k, err := oneRack(all, name, r.Name)
			if err != nil {
				return err
			}
			ids = append(ids, k.ID)
		}
		body["rack_ids"] = ids
	}
	var v model.PowerBuilt
	if _, err := c.do(http.MethodPost, "/power/build", body, &v); err != nil {
		return err
	}
	if *asJSON {
		return printJSON(stdout, v)
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "RACK\tSIDE\tCIRCUIT\tPDU")
	for _, k := range v.Racks {
		if len(k.Feeds) == 0 {
			fmt.Fprintf(w, "%s\t\tfed already\t\n", visible(k.RackName))
		}
		for _, f := range k.Feeds {
			circuit, pdu := "fed already", ""
			if f.Circuit != nil {
				circuit = visible(f.Circuit.Name)
				if f.NewCircuit {
					circuit += ", new"
				}
			}
			if f.PDU != nil {
				pdu = visible(f.PDU.Name)
				if f.NewPDU {
					pdu += ", new"
				}
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", visible(k.RackName), visible(f.Side), circuit, pdu)
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	made := "Made"
	if *dry {
		made = "A dry run, nothing was changed. This would make"
	}
	fmt.Fprintf(stdout, "\n%s %d %s, %d %s, %d %s and %d %s.\n", made, len(v.Sources), plural(len(v.Sources), "source"), len(v.Panels), plural(len(v.Panels), "panel"),
		v.Circuits, plural(int(v.Circuits), "circuit"), v.PDUs, plural(int(v.PDUs), "PDU"))
	if v.Plugged > 0 {
		how := "Plugged in"
		if *dry {
			how = "It would plug in"
		}
		fmt.Fprintf(stdout, "%s %d %s that %s there already.\n", how, v.Plugged, plural(int(v.Plugged), "PDU"), map[bool]string{true: "was", false: "were"}[v.Plugged == 1])
	}
	return nil
}

// chainPlug plugs a PDU into a circuit, or takes it out.
func chainPlug(args []string, stdout, stderr io.Writer) error {
	fs := chainFlags(stderr, "plug")
	out := fs.Bool("out", false, "take the PDU out of the circuit it is in")
	words, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if *out && len(words) != 1 || !*out && len(words) != 2 {
		return errors.New("say which PDU goes into which circuit: dcimsum power-chain plug PDU CIRCUIT, or PDU --out")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	pdu, err := findPart(c, "pdu", words[0])
	if err != nil {
		return err
	}
	body := map[string]any{"circuit_id": nil}
	into := ""
	if !*out {
		k, err := findPart(c, "circuit", words[1])
		if err != nil {
			return err
		}
		body["circuit_id"], into = k.ID, k.Name
	}
	if _, err := c.do(http.MethodPut, "/devices/"+strconv.FormatInt(pdu.ID, 10)+"/circuit", body, nil); err != nil {
		return err
	}
	if *out {
		fmt.Fprintf(stdout, "%s is on no circuit now.\n", visible(pdu.Name))
	} else {
		fmt.Fprintf(stdout, "%s is on %s now.\n", visible(pdu.Name), visible(into))
	}
	return nil
}
