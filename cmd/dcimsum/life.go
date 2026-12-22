package main

// How long devices are looked after: the days of their warranties and of their models, and the
// spare parts kept in each room.

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"text/tabwriter"
)

const sparesUsage = `Usage:
  dcimsum spares [list] [TEXT] [--room ROOM] [--low] [--json]
                                        the spare parts kept in each room; --low those of which
                                        there are fewer than the minimum to keep
  dcimsum spares add NAME --room ROOM --quantity N [--minimum N] [--maker M] [--part P] [--where W]
                                        start keeping a part in a room
  dcimsum spares set NAME [--room ROOM] [--name NEW] [--quantity N] [--minimum N] [--maker M]
                     [--part P] [--where W]
                                        change a part, or the count after counting the shelf
  dcimsum spares take NAME [--room ROOM] [--count N] [--device DEVICE] [--note TEXT]
                                        take parts out, into a device or not
  dcimsum spares put NAME [--room ROOM] [--count N] [--device DEVICE] [--note TEXT]
                                        put parts back, out of a device or not
  dcimsum spares moves [NAME] [--room ROOM] [--device DEVICE] [--json]
                                        when parts were taken out and put back, by whom and into
                                        which device, the last first
  dcimsum spares delete NAME [--room ROOM]
                                        stop keeping a part

A part is named by its name, in any case; --room says which room's where two rooms keep one.
`

// lifeOfDevice is what a device says of how long it is looked after.
type lifeOfDevice struct {
	BoughtOn        *string `json:"bought_on"`
	WarrantyEnds    *string `json:"warranty_ends"`
	SupportContract string  `json:"support_contract"`
	SupportNumber   string  `json:"support_number"`
	EndOfSale       *string `json:"end_of_sale"`
	EndOfSupport    *string `json:"end_of_support"`
}

// contract is the support contract with its number.
func (l lifeOfDevice) contract() string {
	if l.SupportNumber == "" {
		return l.SupportContract
	}
	return strings.TrimSpace(l.SupportContract + " " + l.SupportNumber)
}

// day is a day that may not be on record, as a table shows it.
func day(d *string) string {
	if d == nil {
		return ""
	}
	return *d
}

// lifeFilterFlags adds the flags that narrow a list of devices by the days of their lives.
func lifeFilterFlags(fs *flag.FlagSet) func(q url.Values) {
	within := fs.Int("warranty-within", 0, "only devices whose warranty ends from today to this many days on")
	// A month of warranty --by-month; the server refuses one that is not YYYY-MM, naming the flag's
	// field.
	month := fs.String("warranty-month", "", "only devices whose warranty ends in this month, as 2027-03")
	ended := fs.Bool("warranty-ended", false, "only devices whose warranty has ended")
	support := fs.Bool("support-ended", false, "only devices whose model its maker no longer supports")
	return func(q url.Values) {
		// One below 0 too: the server refuses it, naming the flag's field, and left out here it gave
		// every device there is.
		if *within != 0 {
			q.Set("warranty_within", strconv.Itoa(*within))
		}
		if *month != "" {
			q.Set("warranty_month", strings.TrimSpace(*month))
		}
		if *ended {
			q.Set("warranty_ended", "true")
		}
		if *support {
			q.Set("support_ended", "true")
		}
	}
}

// lifeSetFlags adds the flags that set the days of many devices' lives at once, and gives back
// what they say as the bulk edit takes it. none takes a field away.
func lifeSetFlags(fs *flag.FlagSet) func(set map[string]any) {
	bought := fs.String("bought", "", "the day they were bought, as 2027-03-31; none takes it away")
	warranty := fs.String("warranty", "", "the last day of their warranty, as 2027-03-31; none takes it away")
	contract := fs.String("contract", "", "the support contract they are under; none takes it away")
	number := fs.String("contract-number", "", "the contract's number; none takes it away")
	return func(set map[string]any) {
		for key, v := range map[string]string{"bought_on": *bought, "warranty_ends": *warranty, "support_contract": *contract, "support_number": *number} {
			switch v {
			case "":
			case "none":
				set[key] = ""
			default:
				set[key] = v
			}
		}
	}
}

// warrantyRow is a device as the list of warranties shows it.
type warrantyRow struct {
	Name         string `json:"name"`
	Manufacturer string `json:"recorded_manufacturer"`
	Model        string `json:"recorded_model"`
	RackName     string `json:"rack_name"`
	lifeOfDevice
}

// warrantyMonths prints how many warranties end in each month of the year to come, as the chart of
// the list of devices shows them.
func warrantyMonths(c *apiClient, asJSON bool, stdout io.Writer) error {
	var w struct {
		Today  string `json:"today"`
		Days   int    `json:"days"`
		Months []struct {
			Month   string `json:"month"`
			Devices int    `json:"devices"`
		} `json:"months"`
		Soon  int `json:"soon"`
		Ended int `json:"ended"`
		None  int `json:"none"`
	}
	if _, err := c.do(http.MethodGet, "/warranties", nil, &w); err != nil {
		return err
	}
	if asJSON {
		return printJSON(stdout, w)
	}
	t := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(t, "MONTH\tWARRANTIES ENDING")
	for _, m := range w.Months {
		fmt.Fprintf(t, "%s\t%d\n", m.Month, m.Devices)
	}
	if err := t.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "\n%d within %d days, %d ended, %d with no end on record\n", w.Soon, w.Days, w.Ended, w.None)
	return nil
}

// warrantyCmd lists devices with the days of their lives.
func warrantyCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum warranty", flag.ContinueOnError)
	fs.SetOutput(stderr)
	narrow := deviceFlags(fs)
	life := lifeFilterFlags(fs)
	asJSON := fs.Bool("json", false, "print JSON, one array, for scripts")
	byMonth := fs.Bool("by-month", false, "count the warranties that end in each month of the year to come")
	text, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	if *byMonth {
		return warrantyMonths(c, *asJSON, stdout)
	}
	q, err := narrow(c)
	if err != nil {
		return err
	}
	life(q)
	if len(text) > 0 {
		q.Set("q", strings.Join(text, " "))
	}
	// The soonest end first; those with none on record come last.
	q.Set("sort", "warranty")
	var rows []warrantyRow
	var raw []json.RawMessage
	for offset := 0; ; {
		q.Set("limit", "500")
		q.Set("offset", strconv.Itoa(offset))
		var page struct {
			Items []json.RawMessage `json:"items"`
			Total int               `json:"total"`
		}
		if _, err := c.do(http.MethodGet, "/devices?"+q.Encode(), nil, &page); err != nil {
			return err
		}
		some, err := readAs[warrantyRow](page.Items)
		if err != nil {
			return err
		}
		rows, raw = append(rows, some...), append(raw, page.Items...)
		offset += len(page.Items)
		if len(page.Items) == 0 || offset >= page.Total {
			break
		}
	}
	if *asJSON {
		return printItems(stdout, raw)
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tMODEL\tRACK\tBOUGHT\tWARRANTY ENDS\tSUPPORT CONTRACT\tMODEL SUPPORTED UNTIL")
	for _, r := range rows {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", visible(r.Name), visible(strings.TrimSpace(r.Manufacturer+" "+r.Model)), visible(r.RackName),
			day(r.BoughtOn), day(r.WarrantyEnds), visible(r.contract()), day(r.EndOfSupport))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "%d %s\n", len(rows), plural(len(rows), "device"))
	return nil
}

// keptModel is a model as the list of models gives it, with the days kept for it.
type keptModel struct {
	ID           int64   `json:"id"`
	Version      int64   `json:"version"`
	Manufacturer string  `json:"manufacturer"`
	Model        string  `json:"model"`
	Devices      int64   `json:"devices"`
	EndOfSale    *string `json:"end_of_sale"`
	EndOfSupport *string `json:"end_of_support"`
}

// modelsCmd lists the models devices are recorded with, and the days kept for each.
func modelsCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum models", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print JSON, one array, for scripts")
	text, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	list, raw, err := listOf[keptModel](c, "/device-models")
	if err != nil {
		return err
	}
	find := strings.ToLower(strings.Join(text, " "))
	var rows [][]string
	var items []json.RawMessage
	for i, m := range list {
		name := strings.TrimSpace(m.Manufacturer + " " + m.Model)
		if find != "" && !strings.Contains(strings.ToLower(name), find) {
			continue
		}
		items = append(items, raw[i])
		rows = append(rows, []string{visible(m.Manufacturer), visible(m.Model), strconv.FormatInt(m.Devices, 10), day(m.EndOfSale), day(m.EndOfSupport)})
	}
	if *asJSON {
		return printItems(stdout, items)
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "MAKER\tMODEL\tDEVICES\tSOLD UNTIL\tSUPPORTED UNTIL")
	for _, r := range rows {
		fmt.Fprintln(w, strings.Join(r, "\t"))
	}
	return w.Flush()
}

// setModelCmd keeps the days of a model, for all its devices at once.
func setModelCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum set-model", flag.ContinueOnError)
	fs.SetOutput(stderr)
	maker := fs.String("maker", "", "the maker, where two makers have a model of the name")
	sale := fs.String("end-of-sale", "", "the day the maker stops selling it, as 2027-03-31; none takes it away")
	support := fs.String("end-of-support", "", "the last day the maker supports it, as 2027-03-31; none takes it away")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("name one model, as dcimsum models lists them")
	}
	if *sale == "" && *support == "" {
		return errors.New("say what to keep: --end-of-sale or --end-of-support")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	list, _, err := listOf[keptModel](c, "/device-models")
	if err != nil {
		return err
	}
	var found []keptModel
	for _, m := range list {
		if strings.EqualFold(m.Model, strings.TrimSpace(names[0])) && (*maker == "" || strings.EqualFold(m.Manufacturer, strings.TrimSpace(*maker))) {
			found = append(found, m)
		}
	}
	if len(found) > 1 {
		return fmt.Errorf("%q is a model of %d makers: give --maker", names[0], len(found))
	}
	one := keptModel{Manufacturer: strings.TrimSpace(*maker), Model: strings.TrimSpace(names[0])}
	if len(found) == 1 {
		one = found[0]
	}
	// A day left out keeps the one kept; none takes it away.
	set := func(to **string, v string) {
		switch v {
		case "":
		case "none":
			*to = nil
		default:
			*to = &v
		}
	}
	set(&one.EndOfSale, *sale)
	set(&one.EndOfSupport, *support)
	body := map[string]any{"manufacturer": one.Manufacturer, "model": one.Model, "end_of_sale": one.EndOfSale, "end_of_support": one.EndOfSupport}
	if one.ID == 0 {
		_, err = c.do(http.MethodPost, "/device-models", body, nil)
	} else {
		_, err = c.ask(http.MethodPut, "/device-models/"+strconv.FormatInt(one.ID, 10), one.Version, body, nil)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Kept for %s: sold until %s, supported until %s.\n", visible(strings.TrimSpace(one.Manufacturer+" "+one.Model)), orNone(one.EndOfSale), orNone(one.EndOfSupport))
	return nil
}

// orNone is a day, or "none said" when there is none.
func orNone(d *string) string {
	if d == nil {
		return "none said"
	}
	return *d
}

// spare is a spare part as the command line uses it.
type spare struct {
	ID           int64  `json:"id"`
	Version      int64  `json:"version"`
	RoomID       int64  `json:"room_id"`
	RoomName     string `json:"room_name"`
	SiteName     string `json:"site_name"`
	Name         string `json:"name"`
	Manufacturer string `json:"manufacturer"`
	PartNumber   string `json:"part_number"`
	Quantity     int64  `json:"quantity"`
	Minimum      int64  `json:"minimum"`
	Location     string `json:"location"`
	Description  string `json:"description"`
	Low          bool   `json:"low"`
}

// body is the part as the API takes it.
func (p spare) body() map[string]any {
	return map[string]any{"room_id": p.RoomID, "name": p.Name, "manufacturer": p.Manufacturer, "part_number": p.PartNumber,
		"quantity": p.Quantity, "minimum": p.Minimum, "location": p.Location, "description": p.Description}
}

// spareNamed finds a part by its name, in a room or in any.
func (c *apiClient) spareNamed(name, roomName string) (*spare, error) {
	path := "/spares?limit=5000"
	if roomName != "" {
		r, err := findRoom(c, roomName)
		if err != nil {
			return nil, err
		}
		path += "&room=" + strconv.FormatInt(r.ID, 10)
	}
	list, _, err := listOf[spare](c, path)
	if err != nil {
		return nil, err
	}
	var found []spare
	for _, p := range list {
		if strings.EqualFold(p.Name, strings.TrimSpace(name)) {
			found = append(found, p)
		}
	}
	switch len(found) {
	case 0:
		return nil, fmt.Errorf("no spare part is named %q (dcimsum spares lists them)", name)
	case 1:
		return &found[0], nil
	}
	var rooms []string
	for _, p := range found {
		rooms = append(rooms, strconv.Quote(visible(p.RoomName)))
	}
	return nil, fmt.Errorf("%q is kept in %s: say which with --room", name, strings.Join(rooms, " and "))
}

// sparesCmd lists, adds, changes, takes out and puts back spare parts.
func sparesCmd(args []string, stdout, stderr io.Writer) error {
	what := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "list", "add", "set", "take", "put", "moves", "delete":
			what, args = args[0], args[1:]
		}
	}
	fs := flag.NewFlagSet("dcimsum spares "+what, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, sparesUsage) }
	roomName := fs.String("room", "", "the room, as ROOM or SITE/ROOM")
	switch what {
	case "list":
		low := fs.Bool("low", false, "only the parts of which there are fewer than the minimum to keep")
		asJSON := fs.Bool("json", false, "print JSON, one array, for scripts")
		text, err := parseFlags(fs, args)
		if err != nil {
			return err
		}
		return listSpares(stdout, stderr, *roomName, strings.Join(text, " "), *low, *asJSON)
	case "add", "set":
		name := fs.String("name", "", "a new name for it")
		quantity := fs.Int64("quantity", 0, "how many there are")
		least := fs.Int64("minimum", 0, "the minimum to keep; 0 for no minimum")
		maker := fs.String("maker", "", "its maker")
		part := fs.String("part", "", "its model or part number")
		where := fs.String("where", "", "where in the room it is kept")
		about := fs.String("description", "", "a line about it")
		names, err := parseFlags(fs, args)
		if err != nil {
			return err
		}
		if len(names) != 1 {
			return errors.New("name one part")
		}
		// What was said, whatever it is: marks for "not given" stood in the help as defaults, and a number
		// below 0 was taken for one and left out without a word.
		given := map[string]bool{}
		fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
		if *quantity < 0 || *least < 0 {
			return errors.New("--quantity and --minimum are 0 or more")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		var p spare
		if what == "add" {
			if *roomName == "" || !given["quantity"] {
				return errors.New("a new part needs --room and --quantity")
			}
			r, err := findRoom(c, *roomName)
			if err != nil {
				return err
			}
			p = spare{RoomID: r.ID, RoomName: r.Name, Name: strings.TrimSpace(names[0])}
		} else {
			found, err := c.spareNamed(names[0], *roomName)
			if err != nil {
				return err
			}
			p = *found
		}
		// A flag left out keeps what is there; an empty text takes it away.
		if *name != "" {
			p.Name = *name
		}
		if given["quantity"] {
			p.Quantity = *quantity
		}
		if given["minimum"] {
			p.Minimum = *least
		}
		for _, f := range []struct {
			flag string
			to   *string
			v    string
		}{{"maker", &p.Manufacturer, *maker}, {"part", &p.PartNumber, *part}, {"where", &p.Location, *where}, {"description", &p.Description, *about}} {
			if given[f.flag] {
				*f.to = f.v
			}
		}
		if what == "add" {
			_, err = c.do(http.MethodPost, "/spares", p.body(), nil)
		} else {
			_, err = c.ask(http.MethodPut, "/spares/"+strconv.FormatInt(p.ID, 10), p.Version, p.body(), nil)
		}
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s in %s: %d kept, minimum %d.\n", visible(p.Name), visible(p.RoomName), p.Quantity, p.Minimum)
		return nil
	case "take", "put":
		count := fs.Int64("count", 1, "how many")
		device := fs.String("device", "", "the device they went into or came out of")
		note := fs.String("note", "", "why, in a few words, for the audit log")
		names, err := parseFlags(fs, args)
		if err != nil {
			return err
		}
		if len(names) != 1 {
			return errors.New("name one part")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		p, err := c.spareNamed(names[0], *roomName)
		if err != nil {
			return err
		}
		body := map[string]any{"count": *count, "note": *note}
		if *device != "" {
			devs, err := c.devicesNamed([]string{*device})
			if err != nil {
				return err
			}
			body["device_id"] = devs[0].ID
		}
		var out spare
		if _, err := c.do(http.MethodPost, "/spares/"+strconv.FormatInt(p.ID, 10)+"/"+what, body, &out); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s in %s: %d left.\n", visible(out.Name), visible(out.RoomName), out.Quantity)
		if out.Low {
			fmt.Fprintf(stdout, "Fewer than the %d to keep.\n", out.Minimum)
		}
		return nil
	case "moves":
		device := fs.String("device", "", "only parts that went into or came out of this device")
		asJSON := fs.Bool("json", false, "print JSON, one array, for scripts")
		names, err := parseFlags(fs, args)
		if err != nil {
			return err
		}
		if len(names) > 1 {
			return errors.New("name one part, or none for all of them")
		}
		return spareMoves(stdout, stderr, names, *roomName, *device, *asJSON)
	case "delete":
		names, err := parseFlags(fs, args)
		if err != nil {
			return err
		}
		if len(names) != 1 {
			return errors.New("name one part")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		p, err := c.spareNamed(names[0], *roomName)
		if err != nil {
			return err
		}
		if _, err := c.ask(http.MethodDelete, "/spares/"+strconv.FormatInt(p.ID, 10), p.Version, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s is no longer kept in %s.\n", visible(p.Name), visible(p.RoomName))
		return nil
	}
	return nil
}

// spareMoves prints when parts were taken out and put back: of one part, of one device, or all.
func spareMoves(stdout, stderr io.Writer, names []string, roomName, device string, asJSON bool) error {
	c, err := loadClient()
	if err != nil {
		return err
	}
	q := url.Values{"limit": {"500"}}
	if len(names) == 1 {
		p, err := c.spareNamed(names[0], roomName)
		if err != nil {
			return err
		}
		q.Set("spare", strconv.FormatInt(p.ID, 10))
	} else if roomName != "" {
		r, err := findRoom(c, roomName)
		if err != nil {
			return err
		}
		q.Set("room", strconv.FormatInt(r.ID, 10))
	}
	if device != "" {
		devs, err := c.devicesNamed([]string{device})
		if err != nil {
			return err
		}
		q.Set("device", strconv.FormatInt(devs[0].ID, 10))
	}
	type move struct {
		ID         int64  `json:"id"`
		At         string `json:"at"`
		Actor      string `json:"actor"`
		Way        string `json:"way"`
		Count      int64  `json:"count"`
		Quantity   int64  `json:"quantity"`
		Spare      string `json:"spare"`
		RoomName   string `json:"room_name"`
		DeviceName string `json:"device_name"`
		Note       string `json:"note"`
	}
	var list []move
	var raw []json.RawMessage
	// To the first one: each page is what came before the last line of the one before it.
	for {
		some, items, err := listOf[move](c, "/spares/moves?"+q.Encode())
		if err != nil {
			return err
		}
		list, raw = append(list, some...), append(raw, items...)
		if len(items) < 500 {
			break
		}
		q.Set("before", strconv.FormatInt(some[len(some)-1].ID, 10))
	}
	if asJSON {
		return printItems(stdout, raw)
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "WHEN\tWHO\tMOVE\tPART\tROOM\tDEVICE\tLEFT\tNOTE")
	for _, m := range list {
		way := "out"
		if m.Way == "put" {
			way = "in"
		}
		fmt.Fprintf(w, "%s\t%s\t%d %s\t%s\t%s\t%s\t%d\t%s\n", when(m.At), visible(m.Actor), m.Count, way, visible(m.Spare), visible(m.RoomName), visible(m.DeviceName), m.Quantity, visible(m.Note))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "%d %s\n", len(list), plural(len(list), "move"))
	return nil
}

// listSpares prints the spare parts, by room.
func listSpares(stdout, stderr io.Writer, roomName, text string, low, asJSON bool) error {
	c, err := loadClient()
	if err != nil {
		return err
	}
	q := url.Values{"limit": {"5000"}}
	if roomName != "" {
		r, err := findRoom(c, roomName)
		if err != nil {
			return err
		}
		q.Set("room", strconv.FormatInt(r.ID, 10))
	}
	if low {
		q.Set("low", "true")
	}
	if text != "" {
		q.Set("q", text)
	}
	list, raw, err := listOf[spare](c, "/spares?"+q.Encode())
	if err != nil {
		return err
	}
	if asJSON {
		return printItems(stdout, raw)
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ROOM\tNAME\tMAKER\tPART\tKEPT\tFEWEST\tWHERE\t")
	for _, p := range list {
		mark := ""
		if p.Low {
			mark = "too few"
		}
		least := ""
		if p.Minimum > 0 {
			least = strconv.FormatInt(p.Minimum, 10)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d\t%s\t%s\t%s\n", visible(p.RoomName), visible(p.Name), visible(p.Manufacturer), visible(p.PartNumber),
			p.Quantity, least, visible(p.Location), mark)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "%d %s\n", len(list), plural(len(list), "part"))
	return nil
}
