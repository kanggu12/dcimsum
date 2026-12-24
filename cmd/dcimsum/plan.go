package main

// The commands for rooms and what stands in them: the racks, one or many at once, the cables
// between them, the plan as a picture and the picture under it. What the plan editor does with the
// mouse, for scripts.

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/kanggu12/dcimsum/internal/plandraw"
)

// room is the part of a room these commands read, and all of what they may write back.
type room struct {
	ID          int64  `json:"id"`
	Version     int64  `json:"version"`
	SiteID      int64  `json:"site_id"`
	SiteName    string `json:"site_name"`
	Name        string `json:"name"`
	Description string `json:"description"`
	WidthMM     int64  `json:"width_mm"`
	DepthMM     int64  `json:"depth_mm"`
	Racks       int64  `json:"racks"`
	Picture     *struct {
		Version int64  `json:"version"`
		WPx     int64  `json:"w_px"`
		HPx     int64  `json:"h_px"`
		Type    string `json:"type"`
		XMM     int64  `json:"x_mm"`
		YMM     int64  `json:"y_mm"`
		WidthMM int64  `json:"width_mm"`
		Opacity int64  `json:"opacity"`
	} `json:"picture"`
}

// rack is the part of a rack these commands read.
type rack struct {
	ID       int64  `json:"id"`
	Version  int64  `json:"version"`
	RoomID   int64  `json:"room_id"`
	RoomName string `json:"room_name"`
	Name     string `json:"name"`
	RowLabel string `json:"row_label"`
	Status   string `json:"status"`
	HeightU  int64  `json:"height_u"`
	UsedU    int64  `json:"used_u"`
	Devices  int64  `json:"devices"`
	XMM      int64  `json:"x_mm"`
	YMM      int64  `json:"y_mm"`
	Rotation int64  `json:"rotation"`
	BudgetW  *int64 `json:"power_budget_w"`
	Locked   bool   `json:"locked"`
}

// listOf reads a list of the API both as what the table needs and as the server wrote it, for
// --json: a script gets every field, also one this program does not know.
func listOf[T any](c *apiClient, path string) ([]T, []json.RawMessage, error) {
	var page struct {
		Items []json.RawMessage `json:"items"`
	}
	if _, err := c.do(http.MethodGet, path, nil, &page); err != nil {
		return nil, nil, err
	}
	out := make([]T, len(page.Items))
	for i, raw := range page.Items {
		if err := json.Unmarshal(raw, &out[i]); err != nil {
			return nil, nil, err
		}
	}
	return out, page.Items, nil
}

// everyOf reads a list that comes in pages to its end, size of it at a time: the most its endpoint
// gives. One page of it said "500 checks" where there were 523, and --json gave those 500.
func everyOf[T any](c *apiClient, path string, q url.Values, size int) ([]T, []json.RawMessage, error) {
	var all []T
	// Not nil: as JSON, a list of none is one all the same.
	raw := []json.RawMessage{}
	q.Set("limit", strconv.Itoa(size))
	for {
		q.Set("offset", strconv.Itoa(len(raw)))
		some, items, err := listOf[T](c, path+"?"+q.Encode())
		if err != nil {
			return nil, nil, err
		}
		all, raw = append(all, some...), append(raw, items...)
		// A page that is not full is the last one.
		if len(items) < size {
			return all, raw, nil
		}
	}
}

// printItems writes a list as one JSON array.
func printItems(w io.Writer, items []json.RawMessage) error {
	if items == nil {
		items = []json.RawMessage{}
	}
	b, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}
	_, err = w.Write(append(visibleJSON(b), '\n'))
	return err
}

// findRoom is the room of a name, or of "site/room" where two sites have rooms of one name.
func findRoom(c *apiClient, name string) (*room, error) {
	rooms, _, err := listOf[room](c, "/rooms")
	if err != nil {
		return nil, err
	}
	var found []room
	for _, r := range rooms {
		if strings.EqualFold(r.Name, name) || strings.EqualFold(r.SiteName+"/"+r.Name, name) {
			found = append(found, r)
		}
	}
	switch len(found) {
	case 1:
		return &found[0], nil
	case 0:
		return nil, fmt.Errorf("no room is named %q (dcimsum rooms lists them)", name)
	}
	var names []string
	for _, r := range found {
		names = append(names, strconv.Quote(visible(r.SiteName+"/"+r.Name)))
	}
	return nil, fmt.Errorf("%q is the name of %d rooms: give %s", name, len(found), strings.Join(names, " or "))
}

// roomsCmd lists the rooms, with who has the plan of each open.
func roomsCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum rooms", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print JSON, one array, for scripts")
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	rooms, raw, err := listOf[room](c, "/rooms")
	if err != nil {
		return err
	}
	if *asJSON {
		return printItems(stdout, raw)
	}
	here, _, err := listOf[struct {
		RoomID  int64  `json:"room_id"`
		Name    string `json:"name"`
		Editing bool   `json:"editing"`
	}](c, "/presence")
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "SITE\tROOM\tSIZE\tRACKS\tOPEN BY\tDESCRIPTION")
	for _, r := range rooms {
		var names []string
		for _, p := range here {
			if p.RoomID != r.ID {
				continue
			}
			name := visible(p.Name)
			if p.Editing {
				name += " (editing)"
			}
			names = append(names, name)
		}
		fmt.Fprintf(w, "%s\t%s\t%s x %s m\t%d\t%s\t%s\n", visible(r.SiteName), visible(r.Name), metres(r.WidthMM), metres(r.DepthMM),
			r.Racks, strings.Join(names, ", "), visible(r.Description))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "%d rooms\n", len(rooms))
	return nil
}

// metres writes millimetres as metres, with as many decimals as there are.
func metres(mm int64) string { return strconv.FormatFloat(float64(mm)/1000, 'f', -1, 64) }

// setRacksCmd gives many racks of one room the same values in one save, all or none.
func setRacksCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum set-racks", flag.ContinueOnError)
	fs.SetOutput(stderr)
	in := fs.String("room", "", "the room of the racks, as ROOM or SITE/ROOM, when the names are in more than one")
	fs.String("status", "", "active, planned, staged, offline, decommissioning or failed")
	fs.String("row", "", "the row they stand in")
	fs.Int64("height", 0, "their height in units")
	fs.Int64("budget", 0, "the power each may draw, in watts; 0 takes the budget away")
	fs.Float64("max-weight", 0, "the weight each may hold, in kilograms; 0 takes the limit away")
	fs.Int64("width", 0, "their width in mm")
	fs.Int64("depth", 0, "their depth in mm")
	fs.String("tags", "", "all their tags, with commas between; an empty text takes them away")
	fs.Bool("lock", false, "hold them where they are in the plan editor; --lock=false lets go")
	custom := fieldSetFlag(fs)
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return errors.New(`name the racks; "A*" is every rack whose name starts with A`)
	}
	// Only what was given changes. The flags have the words of a person, the API its own.
	field := map[string]string{"status": "status", "row": "row_label", "height": "height_u", "budget": "power_budget_w", "max-weight": "max_weight_kg",
		"width": "w_mm", "depth": "d_mm", "tags": "tags", "lock": "locked"}
	set := map[string]any{}
	fs.Visit(func(f *flag.Flag) {
		key, ok := field[f.Name]
		if !ok {
			return
		}
		v := f.Value.(flag.Getter).Get()
		if f.Name == "tags" {
			tags := []string{}
			for _, tag := range strings.Split(v.(string), ",") {
				if tag = strings.TrimSpace(tag); tag != "" {
					tags = append(tags, tag)
				}
			}
			v = tags
		}
		set[key] = v
	})
	fielded := false
	fs.Visit(func(f *flag.Flag) { fielded = fielded || f.Name == "field" })
	if len(set) == 0 && !fielded {
		return errors.New("say what to change (dcimsum set-racks -h lists the flags)")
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
	q := url.Values{}
	if *in != "" {
		r, err := findRoom(c, *in)
		if err != nil {
			return err
		}
		q.Set("room_id", strconv.FormatInt(r.ID, 10))
	}
	racks, _, err := listOf[rack](c, "/racks?"+q.Encode())
	if err != nil {
		return err
	}
	picked, err := pickRacks(racks, names)
	if err != nil {
		return err
	}
	moves := make([]map[string]any, 0, len(picked))
	for _, r := range picked {
		m := map[string]any{"entity": "rack", "id": r.ID, "version": r.Version, "x_mm": r.XMM, "y_mm": r.YMM, "rotation": r.Rotation}
		for k, v := range set {
			m[k] = v
		}
		moves = append(moves, m)
	}
	if _, err := c.do(http.MethodPost, fmt.Sprintf("/rooms/%d/layout", picked[0].RoomID), map[string]any{"moves": moves}, nil); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Changed %s in %s.\n", count(int64(len(picked)), "rack"), visible(picked[0].RoomName))
	return nil
}

// pickRacks are the racks of the names, where * stands for any letters. They are of one room: the
// save is of one room's plan, and a name that two rooms have would be changed in both.
func pickRacks(racks []rack, names []string) ([]rack, error) {
	var out []rack
	for _, name := range names {
		found := false
		for _, r := range racks {
			hit, err := matches(name, r.Name)
			if err != nil {
				return nil, fmt.Errorf("%q is not a name to look for: %w", name, err)
			}
			if !hit {
				continue
			}
			found = true
			if !slices.ContainsFunc(out, func(o rack) bool { return o.ID == r.ID }) {
				out = append(out, r)
			}
		}
		if !found {
			return nil, fmt.Errorf("no rack is named %q", name)
		}
	}
	for _, r := range out[1:] {
		if r.RoomID != out[0].RoomID {
			return nil, fmt.Errorf("%q is in %q and %q in %q: give one room with --room", visible(out[0].Name), visible(out[0].RoomName), visible(r.Name), visible(r.RoomName))
		}
	}
	return out, nil
}

// matches is whether a rack's name is the one asked for, in any case. A name without * is
// compared as it is: one with a bracket in it is no pattern.
func matches(want, name string) (bool, error) {
	want, name = strings.ToLower(want), strings.ToLower(name)
	if !strings.Contains(want, "*") {
		return want == name, nil
	}
	// path.Match stops * at a slash, which a rack's name may have.
	return path.Match(strings.ReplaceAll(want, "/", "\x00"), strings.ReplaceAll(name, "/", "\x00"))
}

// cablesCmd lists the cables on record, by a text, a device, a rack or a room.
func cablesCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum cables", flag.ContinueOnError)
	fs.SetOutput(stderr)
	inRack := fs.String("rack", "", "only cables with an end in this rack")
	in := fs.String("room", "", "only cables with an end in this room, as ROOM or SITE/ROOM; with --rack, the room of it")
	dev := fs.String("device", "", "only the cables of this device")
	open := fs.Bool("open", false, "only cables whose other end is not on record")
	asJSON := fs.Bool("json", false, "print JSON, one array, for scripts")
	text, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q := url.Values{"limit": {"500"}}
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
	if *inRack != "" {
		racks, _, err := listOf[rack](c, "/racks?"+url.Values{"room_id": q["room_id"]}.Encode())
		if err != nil {
			return err
		}
		picked, err := pickRacks(racks, []string{*inRack})
		if err != nil {
			return err
		}
		if len(picked) > 1 {
			return errors.New("give one rack")
		}
		q.Set("rack_id", strconv.FormatInt(picked[0].ID, 10))
	}
	if *dev != "" {
		id, err := findDevice(c, *dev)
		if err != nil {
			return err
		}
		q.Set("device_id", strconv.FormatInt(id, 10))
	}
	if *open {
		q.Set("open", "true")
	}
	type end struct {
		Device string `json:"device_name"`
		Port   string `json:"port"`
		Rack   string `json:"rack_name"`
	}
	type cable struct {
		Kind   string   `json:"kind"`
		Status string   `json:"status"`
		Label  string   `json:"label"`
		Length *float64 `json:"length_m"`
		A      end      `json:"a"`
		// Without a B the other end is not on record: its columns stay empty.
		B end `json:"b"`
	}
	var cables []cable
	var raw []json.RawMessage
	// The list comes in pages, as that of the devices does.
	for {
		q.Set("offset", strconv.Itoa(len(raw)))
		page, items, err := listOf[cable](c, "/cables?"+q.Encode())
		if err != nil {
			return err
		}
		cables, raw = append(cables, page...), append(raw, items...)
		if len(items) < 500 {
			break
		}
	}
	if *asJSON {
		return printItems(stdout, raw)
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "RACK\tDEVICE\tPORT\tRACK\tDEVICE\tPORT\tKIND\tLENGTH\tSTATUS\tLABEL")
	for _, x := range cables {
		a, b := x.A, x.B
		// The end in the rack that was asked for comes first.
		if *inRack != "" && !strings.EqualFold(a.Rack, *inRack) {
			a, b = b, a
		}
		length := ""
		if x.Length != nil {
			length = strconv.FormatFloat(*x.Length, 'f', -1, 64) + " m"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", visible(a.Rack), visible(a.Device), visible(a.Port),
			visible(b.Rack), visible(b.Device), visible(b.Port), visible(x.Kind), length, visible(x.Status), visible(x.Label))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "%d cables\n", len(cables))
	return nil
}

// planCmd writes a room's plan as an SVG picture.
func planCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum plan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("out", "", "the file to write; standard output when not given")
	paint := fs.String("paint", "health", "what the racks are painted by: "+strings.Join(plandraw.Paints, ", "))
	lang := fs.String("lang", "en", "the language of the legend: "+strings.Join(plandraw.Langs, ", "))
	hide := fs.String("hide", "", "what to leave out, with commas between: "+strings.Join(plandraw.Layers, ", "))
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("give one room: dcimsum plan ROOM")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	r, err := findRoom(c, names[0])
	if err != nil {
		return err
	}
	q := url.Values{"paint": {*paint}, "lang": {*lang}}
	if *hide != "" {
		q.Set("hide", *hide)
	}
	return download(c, fmt.Sprintf("/rooms/%d/plan.svg?%s", r.ID, q.Encode()), *out, stdout, stderr, visibleXML)
}

// setRoomCmd renames a room or gives it its line of description.
func setRoomCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum set-room", flag.ContinueOnError)
	fs.SetOutput(stderr)
	name := fs.String("name", "", "its new name")
	description := fs.String("description", "", "a line about it, shown beside its name; an empty text takes it away")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("give one room: dcimsum set-room ROOM")
	}
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if len(given) == 0 {
		return errors.New("say what to change (dcimsum set-room -h lists the flags)")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	r, err := findRoom(c, names[0])
	if err != nil {
		return err
	}
	// The whole room is written back, so it is read whole: a field this program does not know
	// stays as it was.
	var whole map[string]any
	at := fmt.Sprintf("/rooms/%d", r.ID)
	if _, err := c.do(http.MethodGet, at, nil, &whole); err != nil {
		return err
	}
	body := map[string]any{}
	for _, k := range []string{"site_id", "name", "description", "width_mm", "depth_mm", "tile_mm"} {
		if v, ok := whole[k]; ok {
			body[k] = v
		}
	}
	if given["name"] {
		body["name"] = *name
	}
	if given["description"] {
		body["description"] = *description
	}
	if _, err := c.ask(http.MethodPut, at, r.Version, body, nil); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Changed %s.\n", visible(r.Name))
	return nil
}

// roomPictureCmd puts a picture under a room's plan, moves the one there, takes it away or writes
// it to a file. With a room alone it says what is there.
func roomPictureCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum room-picture", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Int64("x", 0, "where its left edge is, in mm from the room's left wall")
	fs.Int64("y", 0, "where its upper edge is, in mm from the room's upper wall")
	fs.Int64("width", 0, "how wide it is in the room, in mm; its height follows")
	fs.Int64("opacity", 0, "how much of it shows, 5 to 100")
	remove := fs.Bool("remove", false, "take the picture away")
	out := fs.String("out", "", "write the picture there is to this file")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) < 1 || len(names) > 2 {
		return errors.New("give a room, and a PNG, JPEG or WebP file to put under its plan: dcimsum room-picture ROOM [FILE]")
	}
	field := map[string]string{"x": "x_mm", "y": "y_mm", "width": "width_mm", "opacity": "opacity"}
	body := map[string]any{}
	fs.Visit(func(f *flag.Flag) {
		if key, ok := field[f.Name]; ok {
			body[key] = f.Value.(flag.Getter).Get()
		}
	})
	if len(names) == 2 {
		data, err := os.ReadFile(names[1])
		if err != nil {
			return err
		}
		body["file"] = data
	}
	// One thing at a time: with --remove and a file it is not clear what is wanted.
	if n := btoi(*remove) + btoi(*out != "") + btoi(len(body) > 0); n > 1 {
		return errors.New("--remove and --out stand alone")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	r, err := findRoom(c, names[0])
	if err != nil {
		return err
	}
	at := fmt.Sprintf("/rooms/%d/picture", r.ID)
	if r.Picture == nil && body["file"] == nil {
		return fmt.Errorf("%s has no picture under its plan", visible(r.Name))
	}
	var version int64
	if r.Picture != nil {
		version = r.Picture.Version
	}
	switch {
	case *remove:
		if _, err := c.ask(http.MethodDelete, at, version, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Took the picture of %s away.\n", visible(r.Name))
		return nil
	case *out != "":
		return download(c, at, *out, stdout, stderr, nil)
	case len(body) > 0:
		if _, err := c.ask(http.MethodPut, at, version, body, nil); err != nil {
			return err
		}
		if r, err = findRoom(c, r.SiteName+"/"+r.Name); err != nil {
			return err
		}
	}
	p := r.Picture
	if p == nil {
		return errors.New("the picture was taken away in the meantime")
	}
	fmt.Fprintf(stdout, "%s: %s, %d x %d pixels, %s m wide at %s, %s m, opacity %d%%\n", visible(r.Name), visible(p.Type), p.WPx, p.HPx,
		metres(p.WidthMM), metres(p.XMM), metres(p.YMM), p.Opacity)
	return nil
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// download writes an answer of the server to a file, or to standard output with show making its
// words safe for a terminal.
func download(c *apiClient, from, to string, stdout, stderr io.Writer, show func([]byte) []byte) error {
	if to == "" {
		var b bytes.Buffer
		if _, err := c.do(http.MethodGet, from, nil, &b); err != nil {
			return err
		}
		_, err := stdout.Write(show(b.Bytes()))
		return err
	}
	return saveTo(to, stderr, func(w io.Writer) error {
		_, err := c.do(http.MethodGet, from, nil, w)
		return err
	})
}
