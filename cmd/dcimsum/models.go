package main

// Device models: the list of those in use with what is known of each, one of them whole, what is entered
// for one, and putting it into its devices.

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/kanggu12/dcimsum/internal/shell"
)

// modelPort is a line of a model's ports.
type modelPort struct {
	Group string `json:"group"`
	Names string `json:"names"`
	Type  string `json:"type,omitempty"`
}

// modelKnown is what is known of a model, in the list and of one.
type modelKnown struct {
	Manufacturer string            `json:"manufacturer"`
	Model        string            `json:"model"`
	Kind         string            `json:"kind"`
	PartNumber   string            `json:"part_number"`
	Devices      int64             `json:"devices"`
	WeightKG     *float64          `json:"weight_kg"`
	MaxWatts     *int64            `json:"max_watts"`
	SeenWatts    *int64            `json:"seen_watts"`
	PowerInlets  *int64            `json:"power_inlets"`
	PDUOutlets   *int64            `json:"pdu_outlets"`
	PanelPorts   *int64            `json:"panel_ports"`
	Airflow      string            `json:"airflow"`
	EndOfSale    *string           `json:"end_of_sale"`
	EndOfSupport *string           `json:"end_of_support"`
	From         map[string]string `json:"from"`
	Library      *libraryModel     `json:"library"`
	Likely       []libraryModel    `json:"likely"`
}

// libraryModel is a model of the library.
type libraryModel struct {
	Manufacturer string   `json:"manufacturer"`
	Model        string   `json:"model"`
	PartNumber   string   `json:"part_number"`
	Kind         string   `json:"kind"`
	HeightU      *int64   `json:"height_u"`
	WeightKG     *float64 `json:"weight_kg"`
	MaxWatts     *int64   `json:"max_watts"`
	PowerInlets  *int64   `json:"power_inlets"`
}

// modelRow is a model of the list. own is what was entered here for it, kept as it came, so that one field
// changes and the rest goes back as it was.
type modelRow struct {
	modelKnown
	ID          int64          `json:"id"`
	Version     int64          `json:"version"`
	HeightU     int64          `json:"height_u"`
	Unweighed   int64          `json:"unweighed"`
	OtherWeight int64          `json:"other_weight"`
	OtherHeight int64          `json:"other_height"`
	NoInlets    int64          `json:"no_inlets"`
	Unrecorded  int64          `json:"unrecorded"`
	Own         map[string]any `json:"own"`
}

// modelFacts is all that is known of one model.
type modelFacts struct {
	modelKnown
	HeightU   *int64      `json:"height_u"`
	FullDepth *bool       `json:"full_depth"`
	Bays      int64       `json:"bays"`
	Ports     []modelPort `json:"ports"`
}

// modelFacts asks what is known of a model.
func (c *apiClient) modelFacts(maker, name string) (modelFacts, error) {
	var f modelFacts
	q := url.Values{"model": {strings.TrimSpace(name)}}
	if maker != "" {
		q.Set("manufacturer", strings.TrimSpace(maker))
	}
	_, err := c.do(http.MethodGet, "/device-models/facts?"+q.Encode(), nil, &f)
	return f, err
}

// measure writes a number that may not be known, with its unit.
func measure[T int64 | float64](v *T, unit string) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(strconv.FormatFloat(float64(*v), 'f', -1, 64) + " " + unit)
}

// lacks is what the devices of a model lack, in a few words.
func (m *modelRow) lacks() string {
	var out []string
	for _, x := range []struct {
		n    int64
		what string
	}{{m.Unweighed, "no weight"}, {m.OtherWeight, "other weight"}, {m.OtherHeight, "other height"}, {m.NoInlets, "no inlets"}, {m.Unrecorded, "not recorded"}} {
		if x.n > 0 {
			out = append(out, fmt.Sprintf("%d %s", x.n, x.what))
		}
	}
	return strings.Join(out, ", ")
}

// modelsCmd lists the models devices are recorded with and what is known of each, or those of the library.
func modelsCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum models", flag.ContinueOnError)
	fs.SetOutput(stderr)
	kind := fs.String("kind", "", "only models of this kind: server, switch, storage, pdu, patch_panel, ups, cooling, sensor or other")
	gaps := fs.Bool("gaps", false, "only those whose devices lack something that is known, or have it otherwise")
	seen := fs.Bool("seen", false, "also the models that devices with none on record say they are of")
	library := fs.Bool("library", false, "look in the library of models that comes with dcimsum instead")
	out := fs.String("out", "", "write the list to this file, .csv or .xlsx")
	asJSON := fs.Bool("json", false, "print JSON, one array, for scripts")
	text, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	words := strings.Join(text, " ")
	c, err := loadClient()
	if err != nil {
		return err
	}
	if *library {
		if words == "" {
			return errors.New("give a few letters of the model to look for")
		}
		return c.libraryModels(words, *asJSON, stdout)
	}
	q := url.Values{}
	for k, on := range map[string]bool{"gaps": *gaps, "seen": *seen} {
		if on {
			q.Set(k, "true")
		}
	}
	for k, v := range map[string]string{"kind": *kind, "q": words} {
		if v != "" {
			q.Set(k, v)
		}
	}
	if *out != "" {
		format := "csv"
		if strings.HasSuffix(strings.ToLower(*out), ".xlsx") {
			format = "xlsx"
		}
		q.Set("format", format)
		return download(c, "/device-models/export?"+q.Encode(), *out, stdout, stderr, func(b []byte) []byte { return []byte(visibleText(string(b))) })
	}
	list, raw, err := listOf[modelRow](c, "/device-models?"+q.Encode())
	if err != nil {
		return err
	}
	if *asJSON {
		return printItems(stdout, raw)
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "MAKER\tMODEL\tKIND\tDEVICES\tUNITS\tWEIGHT\tDRAWS UP TO\tSEEN UP TO\tSOLD UNTIL\tSUPPORTED UNTIL\tITS DEVICES LACK")
	for i := range list {
		m := &list[i]
		units := ""
		if m.From["height_u"] != "" {
			units = strconv.FormatInt(m.HeightU, 10)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", visible(m.Manufacturer), visible(m.Model), m.Kind, m.Devices, units, measure(m.WeightKG, "kg"), measure(m.MaxWatts, "W"), measure(m.SeenWatts, "W"), day(m.EndOfSale), day(m.EndOfSupport), m.lacks())
	}
	return w.Flush()
}

// libraryModels prints the models of the library that have some words.
func (c *apiClient) libraryModels(words string, asJSON bool, stdout io.Writer) error {
	list, raw, err := listOf[libraryModel](c, "/device-models/library?"+url.Values{"q": {words}, "limit": {"50"}}.Encode())
	if err != nil {
		return err
	}
	if asJSON {
		return printItems(stdout, raw)
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "MAKER\tMODEL\tPART NUMBER\tKIND\tUNITS\tWEIGHT\tDRAWS UP TO\tINLETS")
	for _, m := range list {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", m.Manufacturer, m.Model, m.PartNumber, m.Kind, measure(m.HeightU, ""), measure(m.WeightKG, "kg"), measure(m.MaxWatts, "W"), measure(m.PowerInlets, ""))
	}
	return w.Flush()
}

// modelCmd prints all that is known of one model.
func modelCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum model", flag.ContinueOnError)
	fs.SetOutput(stderr)
	maker := fs.String("maker", "", "its maker")
	asJSON := fs.Bool("json", false, "print JSON, for scripts")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("name one model")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	f, err := c.modelFacts(*maker, names[0])
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(stdout, f)
	}
	fmt.Fprintf(stdout, "%s, %d %s\n", visible(strings.TrimSpace(f.Manufacturer+" "+f.Model)), f.Devices, plural(int(f.Devices), "device"))
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	from := map[string]string{"own": "entered here", "devices": "as its devices here", "library": "from the library"}
	line := func(what, field, v string) {
		if v != "" {
			fmt.Fprintf(w, "%s\t%s\t%s\n", what, v, from[f.From[field]])
		}
	}
	depth := ""
	if f.FullDepth != nil {
		if depth = "half"; *f.FullDepth {
			depth = "full"
		}
	}
	line("Kind", "kind", f.Kind)
	line("Part number", "part_number", visible(f.PartNumber))
	line("Units", "height_u", measure(f.HeightU, ""))
	line("Depth", "full_depth", depth)
	line("Weight", "weight_kg", measure(f.WeightKG, "kg"))
	line("Draws up to", "max_watts", measure(f.MaxWatts, "W"))
	if f.SeenWatts != nil {
		fmt.Fprintf(w, "Seen up to\t%s\tin the last 30 days\n", measure(f.SeenWatts, "W"))
	}
	line("Power inlets", "power_inlets", measure(f.PowerInlets, ""))
	line("Outlets", "pdu_outlets", measure(f.PDUOutlets, ""))
	line("Paired ports", "panel_ports", measure(f.PanelPorts, ""))
	line("Air", "airflow", f.Airflow)
	line("Sold until", "", day(f.EndOfSale))
	line("Supported until", "", day(f.EndOfSupport))
	for i, p := range f.Ports {
		what := ""
		if i == 0 {
			what = "Ports"
		}
		fmt.Fprintf(w, "%s\t%s %s\t%s\n", what, p.Group, visible(p.Names), p.Type)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if len(f.From) == 0 && len(f.Likely) == 0 {
		fmt.Fprintln(stdout, "Nothing is known of it: "+shell.Tint(stdout, "dcimsum set-model")+" enters what it is like.")
	}
	if len(f.Likely) > 0 {
		fmt.Fprintln(stdout, "\nIt may be one of these of the library, which "+shell.Tint(stdout, "dcimsum set-model --library")+" says:")
		for _, m := range f.Likely {
			fmt.Fprintf(stdout, "  %s/%s\n", m.Manufacturer, m.Model)
		}
	}
	return nil
}

// modelNamed is a model of the list by its name, and nil when there is none of it yet.
func (c *apiClient) modelNamed(maker, name string) (*modelRow, error) {
	list, _, err := listOf[modelRow](c, "/device-models")
	if err != nil {
		return nil, err
	}
	var found []*modelRow
	for i := range list {
		m := &list[i]
		if strings.EqualFold(m.Model, strings.TrimSpace(name)) && (maker == "" || strings.EqualFold(m.Manufacturer, strings.TrimSpace(maker))) {
			found = append(found, m)
		}
	}
	switch len(found) {
	case 0:
		return nil, nil
	case 1:
		return found[0], nil
	}
	return nil, fmt.Errorf("%q is a model of %d makers: give --maker", name, len(found))
}

// numberOrNone is a number of a flag that also takes none.
func numberOrNone(flag, v string) (any, error) {
	if v == "none" {
		return nil, nil
	}
	n, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return nil, fmt.Errorf("--%s: %q is not a number, nor none", flag, v)
	}
	return n, nil
}

// setModelCmd enters what a model is like, for all its devices at once.
func setModelCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum set-model", flag.ContinueOnError)
	fs.SetOutput(stderr)
	maker := fs.String("maker", "", "the maker, where two makers have a model of the name")
	// Each by its name in the API. A flag that was not given leaves what was entered before.
	text := map[string]*string{
		"kind":        fs.String("kind", "", "server, switch, storage, pdu, patch_panel, ups, cooling, sensor or other; none for what the devices or the library say"),
		"part_number": fs.String("part", "", "the maker's part number"),
		"airflow":     fs.String("airflow", "", "front-to-rear, rear-to-front, left-to-right, right-to-left, side-to-rear, passive or mixed"),
	}
	numbers := map[string]*string{
		"height_u":     fs.String("height", "", "the units one takes; 0 for one that stands along the rack"),
		"weight_kg":    fs.String("weight", "", "what one weighs, in kilograms"),
		"max_watts":    fs.String("watts", "", "the most power one draws, in watts"),
		"power_inlets": fs.String("inlets", "", "how many power supplies with a cable of their own one has"),
	}
	flags := map[string]string{"height_u": "height", "weight_kg": "weight", "max_watts": "watts", "power_inlets": "inlets"}
	days := map[string]*string{
		"end_of_sale":    fs.String("end-of-sale", "", "the day the maker stops selling it, as 2027-03-31"),
		"end_of_support": fs.String("end-of-support", "", "the last day the maker supports it, as 2027-03-31"),
	}
	depth := fs.String("depth", "", "full or half: whether one takes both faces of the rack")
	library := fs.String("library", "", "the model of the library that it is, as Dell/PowerEdge R760, when its own names do not lead there")
	var ports wordsFlag
	fs.Var(&ports, "ports", "a line of its ports, as network:Ethernet1/[1-48]=10gbase-t; for network, console, inlet, outlet, front or rear; may be given more than once, and all of them replace those entered before")
	remove := fs.Bool("remove", false, "forget all that was entered of it")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("name one model, as dcimsum models lists them")
	}
	set := map[string]any{}
	for k, v := range text {
		if *v == "none" {
			set[k] = nil
		} else if *v != "" {
			set[k] = *v
		}
	}
	for k, v := range numbers {
		if *v != "" {
			if set[k], err = numberOrNone(flags[k], *v); err != nil {
				return err
			}
		}
	}
	for k, v := range days {
		if *v == "none" {
			set[k] = nil
		} else if *v != "" {
			set[k] = *v
		}
	}
	switch *depth {
	case "":
	case "full", "half":
		set["full_depth"] = *depth == "full"
	case "none":
		set["full_depth"] = nil
	default:
		return fmt.Errorf("--depth is full, half or none, not %q", *depth)
	}
	switch {
	case *library == "none":
		set["library_manufacturer"], set["library_model"] = nil, nil
	case *library != "":
		m, n, ok := strings.Cut(*library, "/")
		if !ok {
			return errors.New("--library is the maker and the model with a slash between them, as Dell/PowerEdge R760")
		}
		set["library_manufacturer"], set["library_model"] = strings.TrimSpace(m), strings.TrimSpace(n)
	}
	if len(ports) > 0 {
		list := []modelPort{}
		for _, p := range ports {
			if p == "none" {
				continue
			}
			group, names, ok := strings.Cut(p, ":")
			if !ok {
				return fmt.Errorf("--ports: %q does not say what the ports are for, as network:Ethernet1/[1-48]", p)
			}
			names, kind, _ := strings.Cut(names, "=")
			list = append(list, modelPort{Group: strings.TrimSpace(group), Names: strings.TrimSpace(names), Type: strings.TrimSpace(kind)})
		}
		set["ports"] = list
	}
	if len(set) == 0 && !*remove {
		return errors.New("say what to keep, as --weight or --end-of-support (dcimsum set-model -h for all of it)")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	one, err := c.modelNamed(*maker, names[0])
	if err != nil {
		return err
	}
	if one == nil {
		one = &modelRow{modelKnown: modelKnown{Manufacturer: strings.TrimSpace(*maker), Model: strings.TrimSpace(names[0])}}
	}
	name := visible(strings.TrimSpace(one.Manufacturer + " " + one.Model))
	path := "/device-models/" + strconv.FormatInt(one.ID, 10)
	if *remove {
		if one.ID == 0 {
			return fmt.Errorf("nothing was entered of %s", name)
		}
		if _, err := c.ask(http.MethodDelete, path, one.Version, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Forgot what was entered of %s. Its devices stay as they are.\n", name)
		return nil
	}
	// What was entered before, with what is given over it.
	body := map[string]any{"end_of_sale": one.EndOfSale, "end_of_support": one.EndOfSupport}
	for k, v := range one.Own {
		body[k] = v
	}
	for k, v := range set {
		if body[k] = v; v == nil {
			delete(body, k)
		}
	}
	body["manufacturer"], body["model"] = one.Manufacturer, one.Model
	if one.ID == 0 {
		_, err = c.do(http.MethodPost, "/device-models", body, nil)
	} else {
		_, err = c.ask(http.MethodPut, path, one.Version, body, nil)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Entered for %s, which %d %s of.\n", name, one.Devices, map[bool]string{true: "device is", false: "devices are"}[one.Devices == 1])
	return nil
}

// filledDevice is a device of a model with what changes in it.
type filledDevice struct {
	ID        int64  `json:"id"`
	Version   int64  `json:"version"`
	Name      string `json:"name"`
	RackName  string `json:"rack_name"`
	PositionU *int64 `json:"position_u"`
	Changes   []struct {
		Field string `json:"field"`
		From  string `json:"from"`
		To    string `json:"to"`
	} `json:"changes"`
	Why string `json:"why"`
}

// fillModelCmd puts what is known of a model into its devices, after showing which.
func fillModelCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum fill-model", flag.ContinueOnError)
	fs.SetOutput(stderr)
	maker := fs.String("maker", "", "the maker, where two makers have a model of the name")
	asked := map[string]*bool{
		"weight":       fs.Bool("weight", false, "the weight, into devices with none"),
		"other_weight": fs.Bool("other-weight", false, "the weight, into devices with another"),
		"height":       fs.Bool("height", false, "the height, into devices with another; one that would not fit where it stands is left"),
		"inlets":       fs.Bool("inlets", false, "the number of power inlets, into devices with none"),
		"model":        fs.Bool("record", false, "the maker and the model, into devices with none on record that say they are of it"),
	}
	dry := fs.Bool("dry-run", false, "say what would change, and change nothing")
	yes := fs.Bool("yes", false, "do not ask")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("name one model, as dcimsum models lists them")
	}
	fields := []string{}
	for _, f := range []string{"weight", "other_weight", "height", "inlets", "model"} {
		if *asked[f] {
			fields = append(fields, f)
		}
	}
	// With none named, what is missing and nothing that somebody entered.
	if len(fields) == 0 {
		fields = []string{"weight", "inlets"}
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	one, err := c.modelNamed(*maker, names[0])
	if err != nil {
		return err
	}
	if one == nil {
		one = &modelRow{modelKnown: modelKnown{Manufacturer: strings.TrimSpace(*maker), Model: strings.TrimSpace(names[0])}}
	}
	body := map[string]any{"manufacturer": one.Manufacturer, "model": one.Model, "fields": fields, "dry_run": true}
	var look struct {
		Items []filledDevice `json:"items"`
		Left  []filledDevice `json:"left"`
	}
	if _, err := c.do(http.MethodPost, "/device-models/fill", body, &look); err != nil {
		return err
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	what := map[string]string{"weight_kg": "weight", "height_u": "units", "power_inlets": "inlets", "recorded_manufacturer": "maker", "recorded_model": "model"}
	for _, d := range look.Items {
		var ch []string
		for _, x := range d.Changes {
			from := x.From
			if from == "" {
				from = "none"
			}
			ch = append(ch, what[x.Field]+" "+visible(from)+" to "+visible(x.To))
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", visible(d.Name), visible(d.RackName), measure(d.PositionU, ""), strings.Join(ch, ", "))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	for _, d := range look.Left {
		fmt.Fprintf(stdout, "Left as it is: %s, whose new height does not fit (%s).\n", visible(d.Name), visible(d.Why))
	}
	n := len(look.Items)
	if n == 0 {
		fmt.Fprintln(stdout, "Nothing to put in.")
		return nil
	}
	if *dry {
		fmt.Fprintf(stdout, "%d %s would change.\n", n, plural(n, "device"))
		return nil
	}
	if !*yes {
		fmt.Fprintf(stderr, "Change %d %s? [y/N] ", n, plural(n, "device"))
		line, err := bufio.NewReader(stdin).ReadString('\n')
		if line = strings.TrimSpace(line); err != nil && line == "" {
			fmt.Fprintln(stderr)
			return errors.New("nobody answered, so nothing was done (--yes goes on without asking)")
		}
		if !strings.EqualFold(line, "y") && !strings.EqualFold(line, "yes") {
			return errors.New("nothing was done")
		}
	}
	// Those that were shown, as they were then.
	items := make([]map[string]any, n)
	for i, d := range look.Items {
		items[i] = map[string]any{"id": d.ID, "version": d.Version}
	}
	body["dry_run"], body["items"] = false, items
	if _, err := c.do(http.MethodPost, "/device-models/fill", body, nil); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Changed %d %s.\n", n, plural(n, "device"))
	return nil
}
