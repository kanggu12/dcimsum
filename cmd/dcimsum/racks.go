package main

// The commands for racks: what the rack pages do, for scripts. List the racks, show one with its
// devices and uplinks, move devices, add many at once, change many at once, copy a rack, and see
// what a PDU carries.

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/series"
)

// rackRow is the part of a rack the command line shows.
type rackRow struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	RoomID   int64  `json:"room_id"`
	RoomName string `json:"room_name"`
	Status   string `json:"status"`
	HeightU  int64  `json:"height_u"`
	UsedU    int64  `json:"used_u"`
	// ReservedU is reserved and holds no device yet; it is not in UsedU.
	ReservedU int64  `json:"reserved_u"`
	Devices   int64  `json:"devices"`
	Budget    *int64 `json:"power_budget_w"`
	// Team is the team that it is of, and Taken the units that devices of others take, which this sign-in does not see.
	Team *struct {
		Name string `json:"name"`
	} `json:"team"`
	Taken []mounted `json:"taken,omitempty"`
	// WeightKG is of the devices whose weight is recorded, and Unweighed counts the others.
	WeightKG    *float64 `json:"weight_kg"`
	Unweighed   int64    `json:"unweighed"`
	MaxWeightKG *float64 `json:"max_weight_kg"`
	Stats       *struct {
		PowerW   *float64 `json:"power_w"`
		InletC   *float64 `json:"inlet_max_c"`
		Critical int64    `json:"critical"`
		Warning  int64    `json:"warning"`
		Drift    int64    `json:"drift"`
	} `json:"stats,omitempty"`
	// OwnHealth is what is open on the rack itself, such as its check at the rack overdue.
	OwnHealth string `json:"own_health"`
	// Checked is when it was last checked at the rack, in milliseconds, 0 when never: the list of
	// racks does not say, so it is filled in from the checks when a view is ordered by it.
	Checked *int64 `json:"checked_ms,omitempty"`
	// Fields are its custom fields (fields.go).
	Fields model.FieldValues `json:"fields,omitempty"`
}

// team is the name of the rack's team, empty for none.
func (r *rackRow) team() string {
	if r.Team == nil {
		return ""
	}
	return r.Team.Name
}

// mounted is a device with its place in a rack and what else the commands here need of it.
type mounted struct {
	device
	Version   int64    `json:"version"`
	RackID    *int64   `json:"rack_id"`
	HeightU   int64    `json:"height_u"`
	Face      string   `json:"face"`
	FullDepth bool     `json:"full_depth"`
	Bays      int64    `json:"bays"`
	Bay       int64    `json:"bay"`
	Model     string   `json:"recorded_model"`
	WeightKG  *float64 `json:"weight_kg"`
	RoleID    *int64   `json:"role_id"`
	Tags      []string `json:"tags"`
	// BMCAddress is where orders go.
	BMCAddress *string `json:"bmc_address"`
}

// racks lists every rack, with what its devices say together.
func (c *apiClient) racks() ([]rackRow, error) {
	var page struct {
		Items []rackRow `json:"items"`
	}
	_, err := c.do(http.MethodGet, "/racks?stats=true", nil, &page)
	return page.Items, err
}

// rackNamed finds a rack by its name, in any case. Racks of two rooms may have one name; the room
// then says which is meant.
func (c *apiClient) rackNamed(name, room string) (*rackRow, error) {
	all, err := c.racks()
	if err != nil {
		return nil, err
	}
	return oneRack(all, name, room)
}

// oneRack finds a rack by its name in a list that was read, and in a room when one is named.
func oneRack(all []rackRow, name, room string) (*rackRow, error) {
	var found []rackRow
	var rooms []string
	for _, r := range all {
		if strings.EqualFold(r.Name, strings.TrimSpace(name)) && (room == "" || strings.EqualFold(r.RoomName, room)) {
			found, rooms = append(found, r), append(rooms, visible(r.RoomName))
		}
	}
	switch {
	case len(found) == 0 && room != "":
		return nil, fmt.Errorf("there is no rack %q in %q", name, room)
	case len(found) == 0:
		return nil, fmt.Errorf("there is no rack %q", name)
	case len(found) > 1:
		return nil, fmt.Errorf("there is a rack %q in each of %s: say which with --room", name, strings.Join(rooms, ", "))
	}
	return &found[0], nil
}

// placed reads the devices that match a query, with their places.
func (c *apiClient) placed(query url.Values) ([]mounted, error) {
	query.Set("limit", "5000")
	var all []mounted
	for {
		query.Set("offset", strconv.Itoa(len(all)))
		var page struct {
			Items []mounted `json:"items"`
			Total int       `json:"total"`
		}
		if _, err := c.do(http.MethodGet, "/devices?"+query.Encode(), nil, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Items...)
		if len(page.Items) == 0 || len(all) >= page.Total {
			return all, nil
		}
	}
}

// devicesNamed finds each device by its name, in any case and in the order given.
func (c *apiClient) devicesNamed(names []string) ([]mounted, error) {
	all, err := c.placed(url.Values{})
	if err != nil {
		return nil, err
	}
	byName := map[string]mounted{}
	for _, d := range all {
		byName[strings.ToLower(d.Name)] = d
	}
	seen := map[int64]bool{}
	var out []mounted
	for _, n := range names {
		d, ok := byName[strings.ToLower(strings.TrimSpace(n))]
		if !ok {
			return nil, fmt.Errorf("there is no device %q", n)
		}
		if !seen[d.ID] {
			seen[d.ID] = true
			out = append(out, d)
		}
	}
	return out, nil
}

// kw writes watts as kilowatts, and nothing for a power nobody read.
func kw(w *float64) string {
	if w == nil {
		return ""
	}
	return strconv.FormatFloat(*w/1000, 'f', 1, 64)
}

// kg writes a weight, and nothing for one that nobody has said.
func kg(v *float64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}

// weight is what a rack holds and of how much, and empty when neither is known. A limit with
// nothing weighed is "- of 600": "of 600" alone was read as a number missing.
func (r *rackRow) weight() string {
	if r.MaxWeightKG == nil {
		return kg(r.WeightKG)
	}
	return ofLimit(r.WeightKG, *r.MaxWeightKG, kg)
}

// overWeight is whether a rack holds more than it may.
func (r *rackRow) overWeight() bool {
	return r.WeightKG != nil && r.MaxWeightKG != nil && *r.WeightKG > *r.MaxWeightKG
}

// ofLimit is a value against its limit, "-" for no value.
func ofLimit(v *float64, limit float64, text func(*float64) string) string {
	if v == nil {
		return "- of " + text(&limit)
	}
	return text(v) + " of " + text(&limit)
}

// over marks a value in a list that is past its limit: 19.2 of 12.0 stood unmarked among the rest.
func over(s string, past bool) string {
	if past {
		return s + " (over)"
	}
	return s
}

// tooHeavy says of a rack that devices were put into that it holds more than it may, and nothing
// otherwise.
func (c *apiClient) tooHeavy(w io.Writer, id int64) error {
	var r rackRow
	if _, err := c.do(http.MethodGet, "/racks/"+strconv.FormatInt(id, 10), nil, &r); err != nil {
		return err
	}
	if r.overWeight() {
		fmt.Fprintf(w, "%s holds %s kg.\n", visible(r.Name), r.weight())
	}
	return nil
}

// some writes a number, and nothing for 0: a column of zeros hides the one that is not.
func some(n int64) string {
	if n == 0 {
		return ""
	}
	return strconv.FormatInt(n, 10)
}

// racksCmd lists racks, all of them or those that match a text, with what their devices say
// together.
func racksCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum racks", flag.ContinueOnError)
	fs.SetOutput(stderr)
	in := fs.String("room", "", "only the racks of this room, as ROOM or SITE/ROOM")
	team := teamFlag(fs, "racks")
	custom := fieldFilterFlag(fs)
	ofView := viewFlag(fs, "racks")
	asJSON := fs.Bool("json", false, "print JSON, one array, for scripts")
	text, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q := url.Values{"stats": {"true"}}
	custom(q)
	if len(text) > 0 {
		q.Set("q", strings.Join(text, " "))
	}
	if *in != "" {
		r, err := findRoom(c, *in)
		if err != nil {
			return err
		}
		q.Set("room_id", strconv.FormatInt(r.ID, 10))
	}
	if err := team(c, q); err != nil {
		return err
	}
	q, view, err := ofView(c, q)
	if err != nil {
		return err
	}
	list, raw, err := listOf[rackRow](c, "/racks?"+q.Encode())
	if err != nil {
		return err
	}
	if err := fillChecked(c, view, list); err != nil {
		return err
	}
	var fields []customField
	if view != nil && strings.Contains(view.Query, "field.") {
		if fields, err = c.fields(false); err != nil {
			return err
		}
	}
	list, raw = rackView(view, list, raw, fields...)
	if *asJSON {
		return printItems(stdout, raw)
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tROOM\tTEAM\tSTATUS\tUNITS\tRESERVED\tDEVICES\tKW\tKG\tINLET C\tCRITICAL\tWARNING\tDRIFT")
	for _, r := range list {
		power, inlet, critical, warning, drift := "", "", "", "", ""
		var watts *float64
		if s := r.Stats; s != nil {
			watts = s.PowerW
			power, critical, warning, drift = kw(s.PowerW), some(s.Critical), some(s.Warning), some(s.Drift)
			if s.InletC != nil {
				inlet = strconv.FormatFloat(*s.InletC, 'f', 0, 64)
			}
		}
		if r.Budget != nil {
			power = over(ofLimit(watts, float64(*r.Budget), kw), watts != nil && *watts > float64(*r.Budget))
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d of %d\t%s\t%d\t%s\t%s\t%s\t%s\t%s\t%s\n", visible(r.Name), visible(r.RoomName), visible(r.team()), visible(r.Status), r.UsedU, r.HeightU, some(r.ReservedU), r.Devices, power, over(r.weight(), r.overWeight()), inlet, critical, warning, drift)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "%d racks\n", len(list))
	return nil
}

// rackCmd shows one rack: its devices from the top down and where its network goes; or it saves
// the drawing of the rack.
func rackCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum rack", flag.ContinueOnError)
	fs.SetOutput(stderr)
	room := fs.String("room", "", "the rack's room, when racks of two rooms have the name")
	asJSON := fs.Bool("json", false, "print JSON, for scripts")
	image := fs.String("image", "", "save the drawing of the rack in this SVG file instead")
	face := fs.String("face", "both", "what the drawing shows: both, front or rear")
	lang := fs.String("lang", "en", "the language of the drawing's own words: en or ko")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("name one rack")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	r, err := c.rackNamed(names[0], *room)
	if err != nil {
		return err
	}
	id := strconv.FormatInt(r.ID, 10)
	if *image != "" {
		f, err := os.Create(*image)
		if err != nil {
			return err
		}
		_, err = c.do(http.MethodGet, "/racks/"+id+"/image?"+url.Values{"face": {*face}, "lang": {*lang}}.Encode(), nil, io.Writer(f))
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			// What was written of it is not a drawing.
			os.Remove(*image)
			return err
		}
		fmt.Fprintf(stdout, "The drawing of %s is in %s.\n", visible(r.Name), *image)
		return nil
	}
	devices, err := c.placed(url.Values{"rack": {id}})
	if err != nil {
		return err
	}
	seen := devices
	for _, d := range r.Taken {
		d.Name = "(another team)"
		devices = append(slices.Clip(devices), d)
	}
	var links struct {
		Items []struct {
			Device   string  `json:"device_name"`
			Port     string  `json:"port"`
			Peer     string  `json:"peer_name"`
			PeerPort string  `json:"peer_port"`
			PeerRack string  `json:"peer_rack"`
			Speed    *int64  `json:"speed_mbps"`
			Cable    *int64  `json:"cable_id"`
			Seen     bool    `json:"seen"`
			SeenPeer *string `json:"seen_peer,omitempty"`
		} `json:"items"`
	}
	if _, err := c.do(http.MethodGet, "/racks/"+id+"/uplinks", nil, &links); err != nil {
		return err
	}
	// From the top down, as a rack is read, then the devices in no unit.
	sort.SliceStable(devices, func(i, j int) bool {
		a, b := devices[i], devices[j]
		if (a.Position == nil) != (b.Position == nil) {
			return b.Position == nil
		}
		if a.Position == nil || *a.Position == *b.Position {
			return a.Bay < b.Bay
		}
		return *a.Position > *b.Position
	})
	held, rawHeld, err := listOf[heldUnits](c, "/rack-reservations?rack="+id)
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(stdout, map[string]any{"rack": r, "devices": seen, "uplinks": links.Items, "reservations": rawHeld})
	}
	fmt.Fprintf(stdout, "%s in %s: %d of %d units used by %d devices\n", visible(r.Name), visible(r.RoomName), r.UsedU, r.HeightU, len(devices))
	if r.Team != nil {
		fmt.Fprintf(stdout, "Team: %s\n", visible(r.Team.Name))
	}
	if holds := r.weight(); holds != "" {
		without := ""
		// The sum is not the whole where a device has no weight.
		if r.Unweighed > 0 {
			without = fmt.Sprintf(", without %d %s that %s no weight recorded", r.Unweighed, plural(int(r.Unweighed), "device"), map[bool]string{true: "has", false: "have"}[r.Unweighed == 1])
		}
		fmt.Fprintf(stdout, "Weight: %s kg%s\n", holds, without)
	}
	lines, err := c.fieldLines(r.Fields)
	if err != nil {
		return err
	}
	for _, l := range lines {
		fmt.Fprintf(stdout, "%s: %s\n", visible(l[0]), visible(l[1]))
	}
	for _, h := range held {
		by, until := "", ""
		if h.KeptBy != "" {
			by = " by " + visible(h.KeptBy)
		}
		if h.Until != nil {
			until = " until " + *h.Until
		}
		fmt.Fprintf(stdout, "Reserved: U%s for %s%s%s\n", h.units(), visible(h.Name), by, until)
	}
	fmt.Fprintln(stdout)
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "U\tBAY\tFACE\tNAME\tKIND\tSTATUS\tMODEL\tKG\tHOST IP")
	for _, d := range devices {
		u, bay, ip := "", "", ""
		if d.Position != nil {
			u = strconv.FormatInt(*d.Position, 10)
			if d.HeightU > 1 {
				u += "-" + strconv.FormatInt(*d.Position+d.HeightU-1, 10)
			}
		}
		if d.Bays > 1 {
			bay = fmt.Sprintf("%d/%d", d.Bay, d.Bays)
		}
		if d.HostIP != nil {
			ip = *d.HostIP
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", u, bay, visible(d.Face), visible(d.Name), visible(d.Kind), visible(d.Status), visible(d.Model), kg(d.WeightKG), visible(ip))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if len(links.Items) == 0 {
		return nil
	}
	fmt.Fprintln(stdout, "\nUplinks")
	w = tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "DEVICE\tPORT\tTO\tPORT\tRACK\tGBPS\tFROM")
	for _, l := range links.Items {
		speed, from := "", "cable"
		if l.Speed != nil {
			speed = strconv.FormatFloat(float64(*l.Speed)/1000, 'f', -1, 64)
		}
		switch {
		case l.Cable == nil:
			from = "LLDP"
		case l.SeenPeer != nil && *l.SeenPeer != "":
			from = "cable, LLDP sees " + visible(*l.SeenPeer)
		case l.Seen:
			from = "cable and LLDP"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", visible(l.Device), visible(l.Port), visible(l.Peer), visible(l.PeerPort), visible(l.PeerRack), speed, from)
	}
	return w.Flush()
}

// bayFlag reads --bay: which bay of how many, as 2/4.
func bayFlag(s string) (bays, bay int64, err error) {
	if s == "" {
		return 0, 0, nil
	}
	which, of, ok := strings.Cut(s, "/")
	bay, err = strconv.ParseInt(which, 10, 64)
	if ok && err == nil {
		bays, err = strconv.ParseInt(of, 10, 64)
	}
	if !ok || err != nil || bay < 1 || bay > bays {
		return 0, 0, fmt.Errorf("--bay %q is not which bay of how many, as 2/4", s)
	}
	return bays, bay, nil
}

// moveCmd moves devices to units of a rack, or out of their racks.
func moveCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum move", flag.ContinueOnError)
	fs.SetOutput(stderr)
	rack := fs.String("rack", "", "the rack they go to")
	room := fs.String("room", "", "the rack's room, when racks of two rooms have the name")
	unit := fs.Int64("u", 0, "the lowest unit the first one takes; without it, they are in the rack and in no unit")
	step := fs.Int64("step", 0, "how many units on the next one goes; its own height when not given")
	face := fs.String("face", "", "front or rear; as it is when not given")
	bay := fs.String("bay", "", "which bay of how many, as 2/4; as it is when not given")
	out := fs.Bool("out", false, "take them out of their racks")
	force := fs.Bool("force", false, "move them even where they overlap another device")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return errors.New("name the devices to move")
	}
	if *out == (*rack != "") {
		return errors.New("give the rack they go to with --rack, or --out")
	}
	bays, which, err := bayFlag(*bay)
	if err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	devices, err := c.devicesNamed(names)
	if err != nil {
		return err
	}
	var to *rackRow
	if !*out {
		if to, err = c.rackNamed(*rack, *room); err != nil {
			return err
		}
	}
	items := make([]map[string]any, len(devices))
	at := *unit
	for i, d := range devices {
		it := map[string]any{"id": d.ID, "version": d.Version}
		if to != nil {
			it["rack_id"] = to.ID
			if *unit > 0 {
				it["position_u"] = at
			}
		}
		if *face != "" {
			it["face"] = *face
		}
		if bays > 0 {
			// Several into one unit take its bays from the one named on, then the next unit.
			n := which - 1 + int64(i)
			it["bays"], it["bay"] = bays, n%bays+1
			if *unit > 0 {
				it["position_u"] = *unit + n/bays*stepOr(*step, d.HeightU)
			}
		} else {
			at += stepOr(*step, d.HeightU)
		}
		items[i] = it
	}
	if _, err := c.do(http.MethodPost, "/devices/move", map[string]any{"items": items, "force": *force}, nil); err != nil {
		return err
	}
	where := "out of their racks"
	if to != nil {
		where = "to " + visible(to.Name)
	}
	fmt.Fprintf(stdout, "Moved %d %s %s.\n", len(devices), plural(len(devices), "device"), where)
	if to != nil {
		return c.tooHeavy(stdout, to.ID)
	}
	return nil
}

// deleteCmd deletes devices, after saying which and asking.
func deleteCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum delete", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cables := fs.Bool("with-cables", false, "delete their cables too; without it nothing is deleted when one has cables")
	yes := fs.Bool("yes", false, "do not ask")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return errors.New("name the devices to delete")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	devices, err := c.devicesNamed(names)
	if err != nil {
		return err
	}
	if !*yes {
		does := "Delete from the record"
		if *cables {
			does = "Delete from the record, with their cables"
		}
		if err := confirm(stdin, stderr, does, devices, true); err != nil {
			return err
		}
	}
	items := make([]map[string]any, len(devices))
	for i, d := range devices {
		items[i] = map[string]any{"id": d.ID, "version": d.Version}
	}
	if _, err := c.do(http.MethodPost, "/devices/delete", map[string]any{"items": items, "with_cables": *cables}, nil); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Deleted %d %s.\n", len(devices), plural(len(devices), "device"))
	return nil
}

// stepOr is a step that was given, or the height of the device; at least a unit.
func stepOr(step, height int64) int64 {
	if step > 0 {
		return step
	}
	return max(height, 1)
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// namesFrom are n names that count on from the first, as the page that adds many does it.
func namesFrom(first string, n int) []string { return series.Names(first, n) }

// addCmd adds one device or a row of them to a rack.
func addCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum add", flag.ContinueOnError)
	fs.SetOutput(stderr)
	n := fs.Int("count", 1, "how many to add; their names count on from the first")
	rack := fs.String("rack", "", "the rack they go in; in no rack when not given")
	room := fs.String("room", "", "the rack's room, when racks of two rooms have the name")
	unit := fs.Int64("u", 0, "the lowest unit the first one takes")
	height := fs.Int64("height", 1, "how many units high each is; as is known of the --model when not given")
	step := fs.Int64("step", 0, "how many units on the next one goes; their height when not given")
	bays := fs.Int64("bays", 1, "how many stand side by side in the same units, as the nodes of a chassis")
	face := fs.String("face", "front", "front or rear")
	half := fs.Bool("half-depth", false, "they leave the other face of their units free")
	kind := fs.String("kind", "server", "server, switch, storage, pdu, patch_panel, ups, cooling, sensor or other")
	pairs := fs.Int64("pairs", 0, "the paired ports of each patch panel: front port N is joined to rear port N")
	inlets := fs.Int64("inlets", 0, "how many power supplies with a cable of their own each has; as is known of the --model when not given")
	status := fs.String("status", "planned", "active, planned, staged, offline, decommissioning or failed")
	maker := fs.String("manufacturer", "", "who makes them")
	model := fs.String("model", "", "their model")
	weight := fs.Float64("weight", 0, "what each weighs, in kilograms; as is known of the --model when not given")
	role := fs.String("role", "", "their role, by its name")
	host := fs.String("host-ip", "", "the host address of the first; those after it have the ones that follow")
	bmc := fs.String("bmc", "", "the BMC address of the first; those after it have the ones that follow")
	force := fs.Bool("force", false, "mount them even where they overlap another device")
	custom := fieldSetFlag(fs)
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("give the name of the first device")
	}
	if *n < 1 || *n > 500 {
		return errors.New("--count is from 1 to 500")
	}
	if *bays < 1 {
		return errors.New("--bays is at least 1")
	}
	hosts, err := addressesFrom("--host-ip", *host, *n)
	if err != nil {
		return err
	}
	bmcs, err := addressesFrom("--bmc", *bmc, *n)
	if err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	// What is not given is as it is known of the model: from what was entered for it, from the devices of it
	// there are, or from the library.
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	known := modelFacts{Bays: 1}
	if *model != "" {
		if known, err = c.modelFacts(*maker, *model); err != nil {
			return err
		}
		if !given["height"] && known.HeightU != nil {
			*height = *known.HeightU
		}
		if !given["half-depth"] && known.FullDepth != nil {
			*half = !*known.FullDepth
		}
		if !given["bays"] {
			*bays = known.Bays
		}
		if !given["kind"] && known.Kind != "" {
			*kind = known.Kind
		}
		if !given["manufacturer"] {
			*maker = known.Manufacturer
		}
		if !given["weight"] && known.WeightKG != nil {
			*weight = *known.WeightKG
		}
		// A PDU is fed by its circuit, and a patch panel by nothing.
		if !given["inlets"] && known.PowerInlets != nil && *kind != "pdu" && *kind != "patch_panel" {
			*inlets = *known.PowerInlets
		}
		if !given["pairs"] && *kind == "patch_panel" && known.PanelPorts != nil {
			*pairs = *known.PanelPorts
		}
	}
	in := map[string]any{"kind": *kind, "status": *status, "height_u": *height, "face": *face, "full_depth": !*half, "bays": *bays,
		"recorded_manufacturer": *maker, "recorded_model": *model}
	if *weight != 0 {
		in["weight_kg"] = *weight
	}
	if *pairs != 0 {
		in["panel_ports"] = *pairs
	}
	if *inlets != 0 {
		in["power_inlets"] = *inlets
	}
	if fields, err := custom(c); err != nil {
		return err
	} else if fields != nil {
		in["fields"] = fields
	}
	if *kind == "pdu" && known.PDUOutlets != nil {
		in["pdu_outlets"] = *known.PDUOutlets
	}
	if *role != "" {
		if in["role_id"], err = c.roleNamed(*role); err != nil {
			return err
		}
	}
	var to *rackRow
	if *rack != "" {
		if to, err = c.rackNamed(*rack, *room); err != nil {
			return err
		}
		in["rack_id"] = to.ID
	} else if *unit > 0 {
		return errors.New("a unit needs a rack: give --rack")
	}
	items := make([]map[string]any, *n)
	for i, name := range namesFrom(strings.TrimSpace(names[0]), *n) {
		d := map[string]any{"name": name}
		for k, v := range in {
			d[k] = v
		}
		d["bay"] = int64(i)%*bays + 1
		if hosts != nil {
			d["host_ip"] = hosts[i]
		}
		if bmcs != nil {
			d["bmc_address"] = bmcs[i]
		}
		if *unit > 0 {
			d["position_u"] = *unit + int64(i) / *bays * stepOr(*step, *height)
		}
		items[i] = d
	}
	if _, err := c.do(http.MethodPost, "/devices/batch", map[string]any{"items": items, "force": *force}, nil); err != nil {
		return err
	}
	if *n == 1 {
		fmt.Fprintf(stdout, "Added %s.\n", visible(names[0]))
	} else {
		fmt.Fprintf(stdout, "Added %d devices, %s to %s.\n", *n, visible(items[0]["name"].(string)), visible(items[*n-1]["name"].(string)))
	}
	if to != nil {
		return c.tooHeavy(stdout, to.ID)
	}
	return nil
}

// addressesFrom is n addresses, one after the other from the first; none when there is no first.
func addressesFrom(flag, first string, n int) ([]string, error) {
	if first == "" {
		return nil, nil
	}
	a, err := netip.ParseAddr(first)
	if err != nil || a.Zone() != "" {
		return nil, fmt.Errorf("%s: %q is not an IP address", flag, first)
	}
	out := make([]string, n)
	for i := range out {
		if !a.IsValid() {
			return nil, fmt.Errorf("%s: there are no %d addresses from %s on", flag, n, first)
		}
		out[i], a = a.String(), a.Next()
	}
	return out, nil
}

// roleNamed is the id of a role by its name, in any case.
func (c *apiClient) roleNamed(name string) (int64, error) {
	var page struct {
		Items []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"items"`
	}
	if _, err := c.do(http.MethodGet, "/roles", nil, &page); err != nil {
		return 0, err
	}
	for _, r := range page.Items {
		if strings.EqualFold(r.Name, strings.TrimSpace(name)) {
			return r.ID, nil
		}
	}
	return 0, fmt.Errorf("there is no role %q", name)
}

// wordsFlag is a flag that may be given more than once.
type wordsFlag []string

func (w *wordsFlag) String() string     { return strings.Join(*w, ",") }
func (w *wordsFlag) Set(v string) error { *w = append(*w, v); return nil }

// setCmd changes the status, role, weight, tags or collection of many devices at once.
func setCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum set", flag.ContinueOnError)
	fs.SetOutput(stderr)
	rack := fs.String("rack", "", "every device of this rack, besides those named")
	room := fs.String("room", "", "the rack's room, when racks of two rooms have the name")
	status := fs.String("status", "", "active, planned, staged, offline, decommissioning or failed")
	role := fs.String("role", "", "a role by its name, or none")
	team := fs.String("team", "", "a team by its name, or none for the one their rack is of")
	collect := fs.String("collect", "", "on or off: whether the schedule collects from them")
	snmp := fs.String("snmp", "", "on or off: whether they are read over SNMP too")
	serial := fs.String("serial-log", "", "on or off: whether what their serial ports print is kept")
	weight := fs.Float64("weight", 0, "what each of them weighs, in kilograms; 0 takes the weight away")
	var tag, untag wordsFlag
	fs.Var(&tag, "tag", "a tag to add; may be given more than once")
	fs.Var(&untag, "untag", "a tag to take away; may be given more than once")
	life := lifeSetFlags(fs)
	custom := fieldSetFlag(fs)
	dry := fs.Bool("dry-run", false, "say what would change, and change nothing")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) == 0 && *rack == "" {
		return errors.New("name the devices, or give --rack")
	}
	set := map[string]any{}
	if *status != "" {
		set["status"] = *status
	}
	if len(tag) > 0 {
		set["tags_add"] = []string(tag)
	}
	if len(untag) > 0 {
		set["tags_remove"] = []string(untag)
	}
	for _, f := range []struct{ name, value, key string }{{"--collect", *collect, "collect_enabled"}, {"--snmp", *snmp, "snmp_enabled"}, {"--serial-log", *serial, "serial_log"}} {
		switch f.value {
		case "":
		case "on", "off":
			set[f.key] = f.value == "on"
		default:
			return fmt.Errorf("%s is on or off, not %q", f.name, f.value)
		}
	}
	weighed := false
	fs.Visit(func(f *flag.Flag) { weighed = weighed || f.Name == "weight" })
	if *weight < 0 {
		return errors.New("--weight is 0 or more")
	}
	if weighed {
		set["weight_kg"] = *weight
	}
	life(set)
	fielded := false
	fs.Visit(func(f *flag.Flag) { fielded = fielded || f.Name == "field" })
	if len(set) == 0 && *role == "" && *team == "" && !fielded {
		return errors.New("say what to change: --status, --role, --team, --weight, --tag, --untag, --collect, --snmp, --serial-log, --bought, --warranty, --contract, --contract-number or --field")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	if fields, err := custom(c); err != nil {
		return err
	} else if fields != nil {
		set["fields"] = fields
	}
	if *role == "none" {
		set["role_id"] = 0
	} else if *role != "" {
		if set["role_id"], err = c.roleNamed(*role); err != nil {
			return err
		}
	}
	if *team == "none" {
		set["team_id"] = 0
	} else if *team != "" {
		t, err := c.teamNamed(*team)
		if err != nil {
			return err
		}
		set["team_id"] = t.ID
	}
	devices, err := c.devicesNamed(names)
	if err != nil {
		return err
	}
	if *rack != "" {
		in, err := c.inRack(*rack, *room)
		if err != nil {
			return err
		}
		devices = append(devices, in...)
	}
	items := make([]map[string]any, len(devices))
	for i, d := range devices {
		items[i] = map[string]any{"id": d.ID, "version": d.Version}
	}
	if len(items) == 0 {
		return errors.New("there is no device in the rack")
	}
	var res struct {
		Items []struct {
			Name          string
			Before, After mounted
		} `json:"items"`
	}
	if _, err := c.do(http.MethodPost, "/devices/bulk", map[string]any{"items": items, "set": set, "dry_run": *dry}, &res); err != nil {
		return err
	}
	if !*dry {
		fmt.Fprintf(stdout, "Changed %d %s.\n", len(res.Items), plural(len(res.Items), "device"))
		return nil
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tSTATUS\tKG\tTAGS\tCOLLECTED")
	for _, r := range res.Items {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%t\n", visible(r.Name), visible(r.After.Status), kg(r.After.WeightKG), visible(strings.Join(r.After.Tags, ", ")), r.After.Collect)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "A dry run: nothing was stored.")
	return nil
}

// inRack is the devices of a rack.
func (c *apiClient) inRack(rack, room string) ([]mounted, error) {
	r, err := c.rackNamed(rack, room)
	if err != nil {
		return nil, err
	}
	return c.placed(url.Values{"rack": {strconv.FormatInt(r.ID, 10)}})
}

// copyName is the name of a device's copy in a copied rack: the first rack's name in it is made
// the new one's, in the case it was written in (pdu-a01-a becomes pdu-a02-a); a device whose name
// does not have it gets the new rack's name after its own. The page proposes the same.
func copyName(device, from, to string) string {
	if i := strings.Index(strings.ToLower(device), strings.ToLower(from)); from != "" && i >= 0 {
		was := device[i : i+len(from)]
		if was == strings.ToLower(was) && from != strings.ToLower(from) {
			to = strings.ToLower(to)
		}
		return device[:i] + to + device[i+len(from):]
	}
	if device == strings.ToLower(device) {
		to = strings.ToLower(to)
	}
	return device + "-" + to
}

// copyRackCmd copies a rack, and its devices with --devices.
func copyRackCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum copy-rack", flag.ContinueOnError)
	fs.SetOutput(stderr)
	room := fs.String("room", "", "the rack's room, when racks of two rooms have the name")
	with := fs.Bool("devices", false, "copy its devices too, as planned ones with no address, serial or hostname")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 2 {
		return errors.New("give the rack to copy and the name of the new one")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	r, err := c.rackNamed(names[0], *room)
	if err != nil {
		return err
	}
	body := map[string]any{"name": names[1]}
	if *with {
		devices, err := c.placed(url.Values{"rack": {strconv.FormatInt(r.ID, 10)}})
		if err != nil {
			return err
		}
		items := make([]map[string]any, len(devices))
		for i, d := range devices {
			items[i] = map[string]any{"id": d.ID, "name": copyName(d.Name, r.Name, names[1])}
		}
		body["devices"] = items
	}
	var made struct {
		Rack    rackRow `json:"rack"`
		Devices []int64 `json:"devices"`
	}
	if _, err := c.do(http.MethodPost, "/racks/"+strconv.FormatInt(r.ID, 10)+"/copy", body, &made); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s is in %s with %d %s.\n", visible(made.Rack.Name), visible(made.Rack.RoomName), len(made.Devices), plural(len(made.Devices), "device"))
	return nil
}

// addRacksCmd adds racks to a room, where there is floor for them.
func addRacksCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum add-racks", flag.ContinueOnError)
	fs.SetOutput(stderr)
	room := fs.String("room", "", "the server room they go into")
	count := fs.Int("count", 1, "how many; the names count on from the first")
	height := fs.Int64("height", 0, "how many units high; as the room's last rack when not given")
	width := fs.Int64("width", 0, "how wide, in millimeters; as the room's last rack when not given")
	depth := fs.Int64("depth", 0, "how deep, in millimeters; as the room's last rack when not given")
	status := fs.String("status", "active", "active, planned, staged, offline, decommissioning or failed")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("give the name of the first rack")
	}
	if *room == "" {
		return errors.New("give the server room with --room")
	}
	if *count < 1 || *count > 50 {
		return errors.New("--count is 1 to 50")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	to, err := findRoom(c, *room)
	if err != nil {
		return err
	}
	list := namesFrom(names[0], *count)
	body := map[string]any{"names": list, "status": *status}
	for key, v := range map[string]int64{"height_u": *height, "width_mm": *width, "depth_mm": *depth} {
		if v != 0 {
			body[key] = v
		}
	}
	if _, err := c.do(http.MethodPost, "/rooms/"+strconv.FormatInt(to.ID, 10)+"/racks", body, nil); err != nil {
		return err
	}
	which := visible(list[0])
	if len(list) > 1 {
		which += " to " + visible(list[len(list)-1])
	}
	fmt.Fprintf(stdout, "Added %s to %s, beside the last rack there. Move them on the plan.\n", which, visible(to.Name))
	return nil
}

// pduCmd shows what is plugged into a PDU and what that draws against its rating.
func pduCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum pdu", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print JSON, for scripts")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("name one PDU")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	devices, err := c.devicesNamed(names)
	if err != nil {
		return err
	}
	type load struct {
		RatedW *float64 `json:"rated_w"`
		Count  *int64   `json:"count"`
		LoadW  float64  `json:"load_w"`
		AloneW float64  `json:"alone_w"`
		Read   int64    `json:"read"`

		MeasuredW  *float64   `json:"measured_w"`
		MeasuredA  *float64   `json:"measured_a"`
		MeasuredAt *time.Time `json:"measured_at"`

		Outlets []struct {
			Port       string   `json:"port"`
			DeviceName string   `json:"device_name"`
			DevicePort string   `json:"device_port"`
			SupplyOut  string   `json:"supply_out"`
			PowerW     *float64 `json:"power_w"`
			Cords      int64    `json:"cords"`
			MeasuredW  *float64 `json:"measured_w"`
			State      string   `json:"state,omitempty"`
		} `json:"outlets"`
	}
	var v load
	if _, err := c.do(http.MethodGet, "/devices/"+strconv.FormatInt(devices[0].ID, 10)+"/pdu", nil, &v); err != nil {
		return err
	}
	if *asJSON {
		return printJSON(stdout, v)
	}
	rated := "rating not recorded"
	if v.RatedW != nil {
		rated = "rated " + kw(v.RatedW) + " kW"
	}
	fmt.Fprintf(stdout, "%s: %s kW now, %s kW if it fed its devices alone, %s\n", visible(devices[0].Name), kw(&v.LoadW), kw(&v.AloneW), rated)
	if v.MeasuredAt != nil {
		var said []string
		if v.MeasuredW != nil {
			said = append(said, kw(v.MeasuredW)+" kW")
		}
		if v.MeasuredA != nil {
			said = append(said, strconv.FormatFloat(*v.MeasuredA, 'f', -1, 64)+" A")
		}
		fmt.Fprintf(stdout, "It measures %s itself, at %s.\n", strings.Join(said, " and "), v.MeasuredAt.Local().Format("2006-01-02 15:04"))
	}
	fmt.Fprintln(stdout)
	// The columns only a PDU that says it of each outlet fills are left out for the others.
	each := false
	for _, o := range v.Outlets {
		each = each || o.State != "" || o.MeasuredW != nil
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	head := "OUTLET\tDEVICE\tINLET\tWATTS\tCABLES"
	if each {
		head += "\tMEASURED\tSWITCHED"
	}
	fmt.Fprintln(w, head)
	whole := func(w *float64) string {
		if w == nil {
			return ""
		}
		return strconv.FormatFloat(*w, 'f', 0, 64)
	}
	for _, o := range v.Outlets {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d", visible(o.Port), visible(o.DeviceName), visible(o.DevicePort), whole(o.PowerW), o.Cords)
		if each {
			fmt.Fprintf(w, "\t%s\t%s", whole(o.MeasuredW), o.State)
		}
		// Why a cable carries nothing, at the end of its line.
		if o.SupplyOut != "" {
			fmt.Fprintf(w, "\t%s gives no power", visible(o.SupplyOut))
		}
		fmt.Fprintln(w)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if v.Count != nil {
		fmt.Fprintf(stderr, "%d of %d outlets in use\n", len(v.Outlets), *v.Count)
	}
	return nil
}

// fillChecked puts in when each rack was last checked at the rack, which a view ordered by it needs
// and the list of racks does not say.
func fillChecked(c *apiClient, v *savedView, list []rackRow) error {
	if v == nil {
		return nil
	}
	kept, err := url.ParseQuery(v.Query)
	if err != nil || strings.TrimPrefix(kept.Get("sort"), "-") != "checked" {
		return nil
	}
	checks, _, err := listOf[struct {
		RackID  int64      `json:"rack_id"`
		EndedAt *time.Time `json:"ended_at"`
	}](c, "/rack-checks/racks")
	if err != nil {
		return err
	}
	at := map[int64]int64{}
	for _, k := range checks {
		at[k.RackID] = 0
		if k.EndedAt != nil {
			at[k.RackID] = k.EndedAt.UnixMilli()
		}
	}
	for i := range list {
		if ms, ok := at[list[i].ID]; ok {
			list[i].Checked = &ms
		}
	}
	return nil
}
