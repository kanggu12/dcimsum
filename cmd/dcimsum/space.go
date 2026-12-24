package main

// Finding a place for new devices, and the units of racks that are reserved for them.

import (
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
)

const reserveUsage = `Usage:
  dcimsum reserve [list] [TEXT] [--room ROOM] [--rack RACK] [--mine] [--over] [--json]
                                        the units that are reserved, those whose day comes first at
                                        the top; --over those whose day has passed
  dcimsum reserve add NAME --rack RACK [--room ROOM] --u N [--units N] [--count N] [--height U]
                      [--first NAME] [--model M] [--manufacturer M] [--watts W] [--weight KG]
                      [--until DAY] [--for WHOM] [--note TEXT] [--half-depth] [--face front|rear]
                                        reserve units of a rack for so many devices; --watts and
                                        --weight are of each of them
  dcimsum reserve set NAME|ID [--name NEW] [--rack RACK] [--room ROOM] [--u N] [--units N] [--count N]
                      [--height U] [--first NAME] [--until DAY] [--for WHOM] [--note TEXT]
                                        move or change one; --until none for no end, and of a name
                                        that several have a new day is for all of them
  dcimsum reserve fill NAME|ID [--first NAME] [--count N] [--status S] [--role R] [--host-ip IP]
                      [--bmc IP]        put its devices in: their names, units and model are those
                                        of the reservation, which ends with the last of them
  dcimsum reserve end NAME|ID...        let the units go
  dcimsum reserve export [TEXT] [--room ROOM] --out FILE.csv|FILE.xlsx|FILE.json
                                        the list as a file; as JSON an import takes it back

dcimsum space finds the units, and reserves them at once with --reserve NAME.
`

// heldUnits is a reservation of units.
type heldUnits struct {
	ID       int64    `json:"id"`
	Version  int64    `json:"version"`
	Name     string   `json:"name"`
	RackID   int64    `json:"rack_id"`
	Rack     string   `json:"rack_name"`
	Room     string   `json:"room_name"`
	Position int64    `json:"position_u"`
	Height   int64    `json:"height_u"`
	Face     string   `json:"face"`
	Deep     bool     `json:"full_depth"`
	Devices  int64    `json:"devices"`
	DeviceU  int64    `json:"device_u"`
	Bays     int64    `json:"device_bays"`
	First    string   `json:"device_name"`
	Kind     string   `json:"kind"`
	Maker    string   `json:"manufacturer"`
	Model    string   `json:"model"`
	PowerW   *float64 `json:"power_w"`
	WeightKG *float64 `json:"weight_kg"`
	Until    *string  `json:"until"`
	Note     string   `json:"note"`
	KeptBy   string   `json:"kept_by"`
	OpenU    int64    `json:"open_u"`
	Over     bool     `json:"over"`
}

// body is what the API takes of it.
func (h *heldUnits) body() map[string]any {
	return map[string]any{"rack_id": h.RackID, "name": h.Name, "position_u": h.Position, "height_u": max(h.Height, 1), "face": cmp.Or(h.Face, "front"), "full_depth": h.Deep,
		"devices": h.Devices, "device_u": h.DeviceU, "device_bays": max(h.Bays, 1), "device_name": h.First, "kind": cmp.Or(h.Kind, "server"), "manufacturer": h.Maker, "model": h.Model,
		"power_w": h.PowerW, "weight_kg": h.WeightKG, "until": h.Until, "note": h.Note, "kept_by": h.KeptBy}
}

// units writes the units as people say them.
func (h *heldUnits) units() string { return unitSpan(h.Position, h.Height) }

func unitSpan(from, high int64) string {
	if high <= 1 {
		return strconv.FormatInt(from, 10)
	}
	return strconv.FormatInt(from, 10) + "-" + strconv.FormatInt(from+high-1, 10)
}

// printHeld prints reservations as a table.
func printHeld(w io.Writer, list []heldUnits) error {
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(t, "ID\tNAME\tFOR\tRACK\tROOM\tU\tDEVICES\tMODEL\tKW\tKG\tUNTIL")
	for _, h := range list {
		units := h.units()
		if h.OpenU < h.Height {
			// Someone put a device there all the same.
			units += fmt.Sprintf(" (%d free)", h.OpenU)
		}
		until := day(h.Until)
		if h.Over {
			until += " (over)"
		}
		fmt.Fprintf(t, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", h.ID, visible(h.Name), visible(h.KeptBy), visible(h.Rack), visible(h.Room), units, some(h.Devices), visible(h.Model), kw(h.PowerW), kg(h.WeightKG), until)
	}
	return t.Flush()
}

// spaceRack is a rack that takes the devices.
type spaceRack struct {
	RackID  int64  `json:"rack_id"`
	Rack    string `json:"rack_name"`
	Room    string `json:"room_name"`
	Devices int64  `json:"devices"`
	Places  []struct {
		Position int64  `json:"position_u"`
		Bay      int64  `json:"bay"`
		Bays     int64  `json:"bays"`
		DeviceID int64  `json:"device_id"`
		Name     string `json:"name"`
	} `json:"places"`
	Runs []struct {
		Position int64 `json:"position_u"`
		Height   int64 `json:"height_u"`
		Devices  int64 `json:"devices"`
	} `json:"runs"`
	Units    spaceLevel `json:"units"`
	Power    spaceLevel `json:"power"`
	Weight   spaceLevel `json:"weight"`
	Holds    *bool      `json:"holds"`
	OneFeed  bool       `json:"one_feed"`
	InletC   *float64   `json:"inlet_c"`
	Tightest struct {
		What string `json:"what"`
		Name string `json:"name"`
		Left int64  `json:"left_pct"`
	} `json:"tightest"`
}

// spaceLevel is a limit of a rack, with the devices in it.
type spaceLevel struct {
	Limit *float64 `json:"limit"`
	After float64  `json:"after"`
	Left  *float64 `json:"left"`
}

// spaceFound is the answer of the search.
type spaceFound struct {
	Wish struct {
		Count    int64    `json:"count"`
		HeightU  int64    `json:"height_u"`
		PowerW   *float64 `json:"power_w"`
		WeightKG *float64 `json:"weight_kg"`
		Face     string   `json:"face"`
		Deep     bool     `json:"full_depth"`
		Bays     int64    `json:"bays"`
		Maker    string   `json:"manufacturer"`
		Model    string   `json:"model"`
		Kind     string   `json:"kind"`
		From     *struct {
			Watts   float64 `json:"watts"`
			From    string  `json:"from"`
			Devices int64   `json:"devices"`
			Days    int64   `json:"days"`
			Device  string  `json:"device_name"`
		} `json:"power_from"`
	} `json:"wish"`
	Racks   []spaceRack `json:"racks"`
	Total   int64       `json:"total"`
	Missing int64       `json:"missing"`
	Refused []struct {
		Rack    string        `json:"rack_name"`
		Room    string        `json:"room_name"`
		Takes   int64         `json:"takes"`
		Reasons []spaceReason `json:"reasons"`
	} `json:"refused"`
	Reasons []struct {
		Code  string `json:"code"`
		Racks int64  `json:"racks"`
	} `json:"reasons"`
}

// spaceReason is why a rack does not take the devices.
type spaceReason struct {
	Code string   `json:"code"`
	What string   `json:"what"`
	Name string   `json:"name"`
	Need *float64 `json:"need"`
	Left *float64 `json:"left"`
}

// words says a reason.
func (r *spaceReason) words() string {
	num := func(v *float64) string {
		if v == nil {
			return "?"
		}
		return strconv.FormatFloat(math.Round(*v*10)/10, 'f', -1, 64)
	}
	if r.Need == nil && r.Left != nil && *r.Left < 0 {
		over := -*r.Left
		if r.Code == "weight" {
			return "it is " + num(&over) + " kg over what it holds"
		}
		return "it is " + num(&over) + " W over its budget"
	}
	switch r.Code {
	case "status":
		return "it is " + visible(r.What)
	case "no_units":
		return "no " + num(r.Need) + " units together, or apart, that they fit in; " + num(r.Left) + " are free"
	case "weight":
		return "they weigh " + num(r.Need) + " kg and it holds " + num(r.Left) + " more"
	case "power":
		of := "its budget has"
		if r.What != "rack" {
			of = r.What + " " + visible(r.Name) + " has"
		}
		return "they draw " + num(r.Need) + " W and " + of + " " + num(r.Left) + " left"
	case "one_feed":
		return "all its power comes through " + visible(r.Name)
	case "warm":
		return "its air is " + num(r.Need) + " C, over " + num(r.Left)
	}
	return r.Code
}

// spaceCmd finds racks that take new devices, and reserves the best place at once when it is told to.
func spaceCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum space", flag.ContinueOnError)
	fs.SetOutput(stderr)
	count := fs.Int64("count", 1, "how many devices")
	height := fs.Int64("height", 0, "how many units high each is; as others of the --model are, or 1, when not given")
	watts := fs.Float64("watts", 0, "what each draws; the most that one of the --model drew here in the last 30 days when not given")
	weight := fs.Float64("weight", 0, "what each weighs, in kilograms; as others of the --model do when not given")
	model := fs.String("model", "", "their model")
	maker := fs.String("manufacturer", "", "who makes them")
	half := fs.Bool("half-depth", false, "they leave the other face of their units free")
	face := fs.String("face", "front", "front or rear, with --half-depth")
	bays := fs.Int64("bays", 0, "how many stand side by side in the same units, as the nodes of a chassis")
	room := fs.String("room", "", "only the racks of this room, as ROOM or SITE/ROOM")
	spread := fs.Bool("spread", false, "into as few racks as it takes, and not all into one")
	per := fs.Int64("per-rack", 0, "with --spread: at most so many into one rack")
	anyRoom := fs.Bool("any-room", false, "with --spread: the racks may be of several rooms")
	two := fs.Bool("two-feeds", false, "leave out racks whose power all comes through one part")
	cool := fs.Bool("cool", false, "leave out racks that are warmer than their limit")
	limit := fs.Int("limit", 10, "how many racks at most")
	why := fs.Bool("why", false, "also the racks that do not take them, and why")
	asJSON := fs.Bool("json", false, "print JSON, for scripts")
	reserve := fs.String("reserve", "", "reserve the units found first under this name: what they are for")
	first := fs.String("first", "", "with --reserve: the name of the first device; the others count on from it")
	until := fs.String("until", "", "with --reserve: the last day, as 2027-03-31")
	whom := fs.String("for", "", "with --reserve: whom for; you when not given")
	note := fs.String("note", "", "with --reserve: a line about it")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if *reserve == "" && (*first != "" || *until != "" || *whom != "" || *note != "") {
		return errors.New("--first, --until, --for and --note are of a reservation: give --reserve NAME with them")
	}
	if *per > 0 {
		*spread = true
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q := url.Values{"count": {strconv.FormatInt(*count, 10)}, "face": {*face}, "limit": {strconv.Itoa(*limit)}}
	set := func(name, v string) {
		if v != "" && v != "0" && v != "false" {
			q.Set(name, v)
		}
	}
	set("height_u", strconv.FormatInt(*height, 10))
	set("power_w", strconv.FormatFloat(*watts, 'f', -1, 64))
	set("weight_kg", strconv.FormatFloat(*weight, 'f', -1, 64))
	set("model", *model)
	set("manufacturer", *maker)
	set("shallow", strconv.FormatBool(*half))
	set("bays", strconv.FormatInt(*bays, 10))
	set("spread", strconv.FormatBool(*spread))
	set("per_rack", strconv.FormatInt(*per, 10))
	set("any_room", strconv.FormatBool(*anyRoom))
	set("two_feeds", strconv.FormatBool(*two))
	set("cool", strconv.FormatBool(*cool))
	if *room != "" {
		r, err := findRoom(c, *room)
		if err != nil {
			return err
		}
		q.Set("room", strconv.FormatInt(r.ID, 10))
	}
	if len(names) > 0 {
		// Devices that are on record and in no rack yet.
		devs, err := c.devicesNamed(names)
		if err != nil {
			return err
		}
		ids := make([]string, len(devs))
		for i, d := range devs {
			ids[i] = strconv.FormatInt(d.ID, 10)
		}
		q.Set("device", strings.Join(ids, ","))
	}
	var raw json.RawMessage
	if _, err := c.do(http.MethodGet, "/space?"+q.Encode(), nil, &raw); err != nil {
		return err
	}
	var found spaceFound
	if err := json.Unmarshal(raw, &found); err != nil {
		return err
	}
	if *reserve != "" {
		return reserveFound(c, &found, *spread, *reserve, *first, *until, *whom, *note, stdout)
	}
	if *asJSON {
		_, err := fmt.Fprintf(stdout, "%s\n", raw)
		return err
	}
	if f := found.Wish.From; f != nil && f.From != "measured" {
		fmt.Fprintf(stderr, "Taken to draw %.0f W each: %s.\n", f.Watts, map[string]string{"own": "as entered for the model"}[f.From]+map[string]string{"library": "as the library of models has it, and none was measured here"}[f.From])
	} else if f != nil {
		fmt.Fprintf(stderr, "Taken to draw %.0f W each: the most that one of %d here drew in the last %d days (%s).\n", f.Watts, f.Devices, f.Days, visible(f.Device))
	}
	t := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(t, "RACK\tROOM\tDEVICES\tU\tUNITS LEFT\tKW LEFT\tKG LEFT\tONE SIDE FAILS\tINLET C\tTIGHTEST")
	for _, r := range found.Racks {
		runs := make([]string, len(r.Runs))
		for i, g := range r.Runs {
			runs[i] = unitSpan(g.Position, g.Height)
		}
		// What is not on record is not known, and is no 0.
		left := func(l spaceLevel, text func(*float64) string) string {
			if l.Left == nil {
				return "?"
			}
			return text(l.Left)
		}
		holds := "?"
		switch {
		case r.OneFeed:
			holds = "one feed"
		case r.Holds != nil && *r.Holds:
			holds = "holds"
		case r.Holds != nil:
			holds = "over"
		}
		inlet := ""
		if r.InletC != nil {
			inlet = strconv.FormatFloat(*r.InletC, 'f', 0, 64)
		}
		fmt.Fprintf(t, "%s\t%s\t%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s, %d%% left\n", visible(r.Rack), visible(r.Room), r.Devices, strings.Join(runs, ", "),
			left(r.Units, func(v *float64) string { return strconv.FormatFloat(*v, 'f', 0, 64) }), left(r.Power, kw), left(r.Weight, kg), holds, inlet,
			strings.TrimSpace(r.Tightest.What+" "+visible(r.Tightest.Name)), r.Tightest.Left)
	}
	if len(found.Racks) > 0 {
		if err := t.Flush(); err != nil {
			return err
		}
	}
	switch {
	case *spread && found.Missing > 0:
		fmt.Fprintf(stdout, "\nNo place for %d of the %d.\n", found.Missing, found.Wish.Count)
	case len(found.Racks) == 0:
		fmt.Fprintln(stdout, "No rack takes them all.")
	case found.Total > int64(len(found.Racks)) && !*spread:
		fmt.Fprintf(stderr, "%d of %d racks that take them\n", len(found.Racks), found.Total)
	}
	if *why || len(found.Racks) == 0 {
		return printRefused(stdout, &found)
	}
	return nil
}

// printRefused prints the racks that do not take the devices, those that take the most of them first.
func printRefused(w io.Writer, found *spaceFound) error {
	if len(found.Refused) == 0 {
		return nil
	}
	fmt.Fprintln(w)
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(t, "RACK\tROOM\tTAKES\tWHY NOT ALL")
	for _, r := range found.Refused {
		all := make([]string, len(r.Reasons))
		for i := range r.Reasons {
			all[i] = r.Reasons[i].words()
		}
		fmt.Fprintf(t, "%s\t%s\t%d\t%s\n", visible(r.Rack), visible(r.Room), r.Takes, strings.Join(all, "; "))
	}
	return t.Flush()
}

// reserveFound reserves what the search found: the first rack, or every one that the devices are spread over.
func reserveFound(c *apiClient, found *spaceFound, spread bool, name, first, until, whom, note string, stdout io.Writer) error {
	racks := found.Racks
	if len(racks) == 0 || found.Missing > 0 {
		if err := printRefused(stdout, found); err != nil {
			return err
		}
		return errors.New("nothing was reserved: there is no place for all of them")
	}
	if !spread {
		racks = racks[:1]
	}
	names := []string{}
	if first != "" {
		names = namesFrom(strings.TrimSpace(first), int(found.Wish.Count))
	}
	w := found.Wish
	bays := max(w.Bays, 1)
	at := int64(0)
	var items []map[string]any
	for _, r := range racks {
		for _, g := range r.Runs {
			h := heldUnits{RackID: r.RackID, Name: name, Position: g.Position, Height: g.Height, Face: w.Face, Deep: w.Deep, Devices: g.Devices, DeviceU: w.HeightU, Bays: bays, Kind: w.Kind,
				Maker: w.Maker, Model: w.Model, Note: note, KeptBy: whom}
			if int(at) < len(names) {
				h.First = names[at]
			}
			at += g.Devices
			if w.PowerW != nil {
				p := math.Round(*w.PowerW * float64(g.Devices))
				h.PowerW = &p
			}
			if w.WeightKG != nil {
				k := *w.WeightKG * float64(g.Devices)
				h.WeightKG = &k
			}
			if until != "" {
				h.Until = &until
			}
			items = append(items, h.body())
		}
	}
	var page struct {
		Items []heldUnits `json:"items"`
	}
	if _, err := c.do(http.MethodPost, "/rack-reservations/batch", map[string]any{"items": items}, &page); err != nil {
		return err
	}
	return printHeld(stdout, page.Items)
}

// heldNamed finds reservations by their name, in any case, or by an id. A name that several have is all of them.
func (c *apiClient) heldNamed(name string) ([]heldUnits, error) {
	list, _, err := listOf[heldUnits](c, "/rack-reservations")
	if err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	var found []heldUnits
	for _, h := range list {
		if strings.EqualFold(h.Name, name) {
			found = append(found, h)
		}
	}
	if id, err := strconv.ParseInt(name, 10, 64); err == nil && len(found) == 0 {
		for _, h := range list {
			if h.ID == id {
				found = append(found, h)
			}
		}
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("nothing is reserved for %q (dcimsum reserve lists it)", name)
	}
	return found, nil
}

// oneHeld is heldNamed for what is done with one reservation.
func (c *apiClient) oneHeld(name string) (*heldUnits, error) {
	found, err := c.heldNamed(name)
	if err != nil {
		return nil, err
	}
	if len(found) > 1 {
		ids := make([]string, len(found))
		for i, h := range found {
			ids[i] = fmt.Sprintf("%d (%s U%s)", h.ID, visible(h.Rack), h.units())
		}
		return nil, fmt.Errorf("%q is reserved in several places: say which by its id, %s", name, strings.Join(ids, ", "))
	}
	return &found[0], nil
}

// heldVersions names reservations with the version a change is made from.
func heldVersions(list []heldUnits) []map[string]any {
	out := make([]map[string]any, len(list))
	for i, h := range list {
		out[i] = map[string]any{"id": h.ID, "version": h.Version}
	}
	return out
}

// reserveCmd lists reservations, makes, changes and ends them, and puts their devices in.
func reserveCmd(args []string, stdout, stderr io.Writer) error {
	if asksHelp(args) {
		fmt.Fprint(stderr, reserveUsage)
		return flag.ErrHelp
	}
	what := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "list", "add", "set", "fill", "end", "export":
			what, args = args[0], args[1:]
		}
	}
	fs := flag.NewFlagSet("dcimsum reserve "+what, flag.ContinueOnError)
	fs.SetOutput(stderr)
	switch what {
	case "list", "export":
		room := fs.String("room", "", "only those in this room, as ROOM or SITE/ROOM")
		rack := fs.String("rack", "", "only those in this rack")
		mine := fs.Bool("mine", false, "only those you made")
		late := fs.Bool("over", false, "only those whose day has passed")
		asJSON := fs.Bool("json", false, "print JSON, one array, for scripts")
		out := fs.String("out", "", "the file to write, .csv, .xlsx or .json")
		text, err := parseFlags(fs, args)
		if err != nil {
			return err
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		q := url.Values{}
		if len(text) > 0 {
			q.Set("q", strings.Join(text, " "))
		}
		if *rack != "" {
			// A rack's name is of one rack, in the room that is given with it.
			r, err := c.rackNamed(*rack, *room)
			if err != nil {
				return err
			}
			q.Set("rack", strconv.FormatInt(r.ID, 10))
		} else if *room != "" {
			r, err := findRoom(c, *room)
			if err != nil {
				return err
			}
			q.Set("room", strconv.FormatInt(r.ID, 10))
		}
		if *mine {
			q.Set("mine", "true")
		}
		if *late {
			q.Set("over", "true")
		}
		if what == "export" {
			return exportHeld(c, q, *out, stdout)
		}
		list, raw, err := listOf[heldUnits](c, "/rack-reservations?"+q.Encode())
		if err != nil {
			return err
		}
		if *asJSON {
			return printItems(stdout, raw)
		}
		if err := printHeld(stdout, list); err != nil {
			return err
		}
		fmt.Fprintf(stderr, "%d %s\n", len(list), plural(len(list), "reservation"))
		return nil
	case "add", "set":
		name := fs.String("name", "", "what it is for from now on")
		rack := fs.String("rack", "", "the rack")
		room := fs.String("room", "", "the rack's room, when racks of two rooms have the name")
		unit := fs.Int64("u", 0, "the lowest unit")
		units := fs.Int64("units", 0, "how many units; as many as the devices need when not given")
		count := fs.Int64("count", 0, "how many devices are to come")
		height := fs.Int64("height", 0, "how many units high each is; as others of the --model are when not given")
		first := fs.String("first", "", "the name of the first of them; the others count on from it")
		model := fs.String("model", "", "their model")
		maker := fs.String("manufacturer", "", "who makes them")
		watts := fs.Float64("watts", 0, "what each draws")
		weight := fs.Float64("weight", 0, "what each weighs, in kilograms")
		until := fs.String("until", "", "the last day, as 2027-03-31; none for no end")
		whom := fs.String("for", "", "whom for; you when not given")
		note := fs.String("note", "", "a line about it")
		half := fs.Bool("half-depth", false, "one face of the units alone")
		face := fs.String("face", "front", "front or rear, with --half-depth")
		names, err := parseFlags(fs, args)
		if err != nil {
			return err
		}
		if len(names) != 1 {
			return errors.New("name one reservation: what the units are for")
		}
		given := map[string]bool{}
		fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
		c, err := loadClient()
		if err != nil {
			return err
		}
		var h heldUnits
		if what == "add" {
			if *rack == "" || *unit == 0 {
				return errors.New("give the units with --rack and --u")
			}
			h = heldUnits{Name: strings.TrimSpace(names[0]), Deep: true, Kind: "server"}
			if *model != "" {
				like, err := c.modelFacts(*maker, *model)
				if err != nil {
					return err
				}
				h.Bays, h.Maker, h.Model = like.Bays, like.Manufacturer, like.Model
				if like.HeightU != nil {
					h.DeviceU = *like.HeightU
				}
				if like.FullDepth != nil {
					h.Deep = *like.FullDepth
				}
				if like.Kind != "" {
					h.Kind = like.Kind
				}
				if like.WeightKG != nil && !given["weight"] {
					*weight, given["weight"] = *like.WeightKG, true
				}
			}
			h.Devices = 1
		} else {
			found, err := c.heldNamed(names[0])
			if err != nil {
				return err
			}
			// A day alone is for all of the name: what is for one thing is often in several racks.
			if given["until"] && len(given) == 1 {
				var page struct {
					Items []heldUnits `json:"items"`
				}
				if _, err := c.do(http.MethodPost, "/rack-reservations/extend", map[string]any{"items": heldVersions(found), "until": dayOrNone(*until)}, &page); err != nil {
					return err
				}
				return printHeld(stdout, page.Items)
			}
			one, err := c.oneHeld(names[0])
			if err != nil {
				return err
			}
			h = *one
		}
		if *rack != "" {
			r, err := c.rackNamed(*rack, *room)
			if err != nil {
				return err
			}
			h.RackID = r.ID
		}
		was := h
		for _, f := range []struct {
			flag string
			to   *int64
			v    int64
		}{{"u", &h.Position, *unit}, {"units", &h.Height, *units}, {"count", &h.Devices, *count}, {"height", &h.DeviceU, *height}} {
			if given[f.flag] {
				*f.to = f.v
			}
		}
		for _, f := range []struct {
			flag string
			to   *string
			v    string
		}{{"name", &h.Name, *name}, {"first", &h.First, *first}, {"model", &h.Model, *model}, {"manufacturer", &h.Maker, *maker}, {"for", &h.KeptBy, *whom}, {"note", &h.Note, *note}, {"face", &h.Face, *face}} {
			if given[f.flag] {
				*f.to = f.v
			}
		}
		if given["half-depth"] {
			h.Deep = !*half
		}
		if given["until"] {
			h.Until = dayOrNone(*until)
		}
		if what == "add" {
			h.DeviceU = max(h.DeviceU, 1)
		}
		// So many devices need so many units, where nobody said how many.
		if !given["units"] && (what == "add" || given["count"] || given["height"]) && h.DeviceU > 0 {
			h.Height = max((max(h.Devices, 1)+max(h.Bays, 1)-1)/max(h.Bays, 1)*h.DeviceU, 1)
		}
		each := func(total **float64, flag string, v float64) {
			switch {
			case given[flag] && v > 0:
				t := v * float64(max(h.Devices, 1))
				*total = &t
			case given[flag]:
				*total = nil
			case *total != nil && was.Devices > 0 && h.Devices != was.Devices:
				// More of the same, or fewer.
				t := **total * float64(h.Devices) / float64(was.Devices)
				*total = &t
			}
		}
		each(&h.PowerW, "watts", *watts)
		each(&h.WeightKG, "weight", *weight)
		var out heldUnits
		if what == "add" {
			_, err = c.do(http.MethodPost, "/rack-reservations", h.body(), &out)
		} else {
			_, err = c.ask(http.MethodPut, "/rack-reservations/"+strconv.FormatInt(h.ID, 10), h.Version, h.body(), &out)
		}
		if err != nil {
			return err
		}
		return printHeld(stdout, []heldUnits{out})
	case "fill":
		first := fs.String("first", "", "the name of the first device; as the reservation has it when not given")
		count := fs.Int64("count", 0, "how many came; all of them when not given")
		status := fs.String("status", "active", "active, planned, staged, offline, decommissioning or failed")
		role := fs.String("role", "", "their role, by its name")
		host := fs.String("host-ip", "", "the host address of the first; those after it have the ones that follow")
		bmc := fs.String("bmc", "", "the BMC address of the first; those after it have the ones that follow")
		names, err := parseFlags(fs, args)
		if err != nil {
			return err
		}
		if len(names) != 1 {
			return errors.New("name one reservation")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		h, err := c.oneHeld(names[0])
		if err != nil {
			return err
		}
		return fillHeld(c, h, *first, *count, *status, *role, *host, *bmc, stdout)
	case "end":
		names, err := parseFlags(fs, args)
		if err != nil {
			return err
		}
		if len(names) == 0 {
			return errors.New("name the reservations to end")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		var all []heldUnits
		seen := map[int64]bool{}
		for _, n := range names {
			found, err := c.heldNamed(n)
			if err != nil {
				return err
			}
			for _, h := range found {
				if !seen[h.ID] {
					seen[h.ID] = true
					all = append(all, h)
				}
			}
		}
		if _, err := c.do(http.MethodPost, "/rack-reservations/delete", map[string]any{"items": heldVersions(all)}, nil); err != nil {
			return err
		}
		for _, h := range all {
			fmt.Fprintf(stdout, "%s U%s is free again: %s.\n", visible(h.Rack), h.units(), visible(h.Name))
		}
		return nil
	}
	return nil
}

// dayOrNone is a day as the API takes it; none, and nothing, is no day.
func dayOrNone(s string) *string {
	if s = strings.TrimSpace(s); s == "" || s == "none" {
		return nil
	}
	return &s
}

// fillHeld puts the devices of a reservation into its units.
func fillHeld(c *apiClient, h *heldUnits, first string, count int64, status, role, host, bmc string, stdout io.Writer) error {
	if first = cmp.Or(strings.TrimSpace(first), h.First); first == "" {
		return errors.New("the reservation has no name for the first device: give --first")
	}
	n := max(cmp.Or(count, h.Devices), 1)
	high, bays := cmp.Or(h.DeviceU, h.Height), max(h.Bays, 1)
	hosts, err := addressesFrom("--host-ip", host, int(n))
	if err != nil {
		return err
	}
	bmcs, err := addressesFrom("--bmc", bmc, int(n))
	if err != nil {
		return err
	}
	in := map[string]any{"kind": cmp.Or(h.Kind, "server"), "status": status, "rack_id": h.RackID, "height_u": high, "face": cmp.Or(h.Face, "front"), "full_depth": h.Deep, "bays": bays,
		"recorded_manufacturer": h.Maker, "recorded_model": h.Model}
	if h.WeightKG != nil {
		in["weight_kg"] = math.Round(*h.WeightKG/float64(max(h.Devices, 1))*1000) / 1000
	}
	if role != "" {
		if in["role_id"], err = c.roleNamed(role); err != nil {
			return err
		}
	}
	items := make([]map[string]any, n)
	for i, name := range namesFrom(first, int(n)) {
		d := map[string]any{"name": name, "position_u": h.Position + int64(i)/bays*high, "bay": int64(i)%bays + 1}
		for k, v := range in {
			d[k] = v
		}
		if hosts != nil {
			d["host_ip"] = hosts[i]
		}
		if bmcs != nil {
			d["bmc_address"] = bmcs[i]
		}
		items[i] = d
	}
	if _, err := c.do(http.MethodPost, "/devices/batch", map[string]any{"items": items, "reservations": []int64{h.ID}}, nil); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Added %d %s to %s, from U%d up.\n", n, plural(int(n), "device"), visible(h.Rack), h.Position)
	if n < h.Devices {
		fmt.Fprintf(stdout, "%d more are to come; their units stay reserved.\n", h.Devices-n)
	}
	return c.tooHeavy(stdout, h.RackID)
}

// exportHeld writes the reservations into a file, whose name says which kind.
func exportHeld(c *apiClient, q url.Values, path string, stdout io.Writer) error {
	kind := ""
	for _, k := range []string{"csv", "xlsx", "json"} {
		if strings.HasSuffix(strings.ToLower(path), "."+k) {
			kind = k
		}
	}
	if kind == "" {
		return errors.New("give the file with --out, ending in .csv, .xlsx or .json")
	}
	q.Set("format", kind)
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	_, err = c.do(http.MethodGet, "/rack-reservations/export?"+q.Encode(), nil, io.Writer(f))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		// What was written of it is not the list.
		os.Remove(path)
		return err
	}
	fmt.Fprintf(stdout, "The reservations are in %s.\n", path)
	return nil
}
