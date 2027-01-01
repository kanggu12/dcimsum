package main

// Labels to print for cables, racks and devices: printing them, what stands on them, and the printers that take them.

import (
	"cmp"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/labels"
	"github.com/kanggu12/dcimsum/internal/model"
)

const labelTemplatesUsage = `Usage:
  dcimsum label-templates [list] [--for device|rack|cable] [--json]
                                        what labels can look like: those you made, then dcimsum's own
  dcimsum label-templates show NAME [--json]
  dcimsum label-templates fields [--for device|rack|cable] [--json]
                                        what the texts of a label can name, as {serial}
  dcimsum label-templates save NAME [--for device|rack|cable] [--size 50x25] [--line TEXT]...
                                    [--qr TEXT|none] [--barcode TEXT|none] [--logo FILE|none]
                                    [--qr-side left|right] [--logo-side left|right]
                                    [--align left|center] [--font sans|mono] [--border[=false]]
                                    [--repeat N] [--standard[=false]] [--like TEMPLATE] [--name NEW]
                                        make a template, or change what is given of one. --line
                                        takes a size and bold before a colon: "large bold: {name}",
                                        and all lines of a template are given together. --repeat is
                                        for a label that goes round a cable
  dcimsum label-templates delete NAME
`

const labelPrintersUsage = `Usage:
  dcimsum label-printers [list] [--json]
                                        the label printers on the network, which take ZPL
  dcimsum label-printers save NAME [--address HOST[:PORT]] [--dpi 203|300|600] [--font E:NAME.TTF|none]
                                   [--name NEW]
                                        add a printer, or change what is given of one. --font is a
                                        font on the printer, for letters that its own has not, as
                                        Hangul
  dcimsum label-printers delete NAME
`

// labelSize reads 50x25.
func labelSize(s string) (labels.Size, error) {
	w, h, ok := strings.Cut(strings.ToLower(s), "x")
	wmm, werr := strconv.ParseFloat(strings.TrimSpace(w), 64)
	hmm, herr := strconv.ParseFloat(strings.TrimSpace(h), 64)
	size := labels.Size{W: wmm, H: hmm}
	if !ok || werr != nil || herr != nil || size.Check() != nil {
		return size, fmt.Errorf("--size is width x height in millimeters, each %d to %d, as 50x25", labels.MinMM, labels.MaxMM)
	}
	return size, nil
}

// millimeters writes a length without zeros behind it.
func millimeters(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// labelsCmd prints labels of cables, racks and devices, or draws them into a file.
func labelsCmd(args []string, stdout, stderr io.Writer) error {
	l := newLook("labels", stdout, stderr)
	var cables, racks, devices, templates wordsFlag
	l.Var(&cables, "cable", "a label for each end of this cable, by its number or its label; more than once")
	l.Var(&racks, "rack", "a label of this rack; more than once")
	l.Var(&devices, "device", "a label of this device; more than once")
	l.Var(&templates, "template", "what stands on the labels: the name or the key of a template; once for each kind of thing")
	room := l.String("room", "", "the room of the racks, when racks of two rooms have the name")
	size := l.String("size", "", "the size of a label in millimeters, width x height; that of the template without it")
	code := l.Bool("qr", false, "a QR code of the page of each on its label, where its template has none")
	sheet := l.Bool("sheet", false, "the labels side by side on A4 sheets, in place of a page for each")
	copies := l.Int("copies", 1, "how many of each")
	lang := l.String("lang", "en", "the language of the labels' few words: en or ko")
	dpi := l.Int("dpi", 0, "the dots to an inch of the label printer, for a file that ends in .zpl: 203, 300 or 600")
	font := l.String("font", "", "a font on the printer, as E:ARIALUNI.TTF, for a file that ends in .zpl")
	printer := l.String("printer", "", "print them on this label printer")
	out := l.String("out", "", "write them to this file: a page to print that ends in .html, or .zpl for a label printer")
	words, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(words) > 0 {
		return fmt.Errorf("say what each name is: --cable, --rack or --device %s", words[0])
	}
	if len(cables)+len(racks)+len(devices) == 0 {
		return errors.New("give the cables, racks or devices to label: dcimsum labels --cable C --rack R --device D --out labels.html")
	}
	q := url.Values{"lang": {*lang}}
	if *size != "" {
		dims, err := labelSize(*size)
		if err != nil {
			return err
		}
		q.Set("width_mm", millimeters(dims.W))
		q.Set("height_mm", millimeters(dims.H))
	}
	zpl := strings.HasSuffix(strings.ToLower(*out), ".zpl")
	switch {
	case *printer != "" && (*out != "" || *l.asJSON):
		return errors.New("either --printer, or --out and --json")
	case *printer == "" && *out == "" && !*l.asJSON:
		return errors.New("--out takes the file to write the page to, which ends in .html, or in .zpl for a label printer; --printer prints them")
	case *out != "" && !zpl && !strings.HasSuffix(strings.ToLower(*out), ".html"):
		return errors.New("--out takes a file that ends in .html or .zpl")
	case *copies < 1 || *copies > 100:
		return errors.New("--copies is 1 to 100")
	case *dpi != 0 && !slices.Contains(labels.DPIs, *dpi):
		return errors.New("--dpi is 203, 300 or 600")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	// The server takes each list as one value, its ids between commas, each id once: a second
	// value of the same name would be left unread.
	list := func(name string, names []string, find func(string) (int64, error)) error {
		var ids []string
		for _, n := range names {
			id, err := find(n)
			if err != nil {
				return err
			}
			if s := strconv.FormatInt(id, 10); !slices.Contains(ids, s) {
				ids = append(ids, s)
			}
		}
		if len(ids) > 0 {
			q.Set(name, strings.Join(ids, ","))
		}
		return nil
	}
	rack := func(name string) (int64, error) {
		r, err := c.rackNamed(name, *room)
		if err != nil {
			return 0, err
		}
		return r.ID, nil
	}
	if err := errors.Join(
		list("cable", cables, func(n string) (int64, error) { return findCable(c, n) }),
		list("rack", racks, rack),
		list("device", devices, func(n string) (int64, error) { return findDevice(c, n) }),
	); err != nil {
		return err
	}
	coded := *code
	if len(templates) > 0 {
		var chosen []string
		for _, name := range templates {
			t, err := c.labelTemplateNamed(name)
			if err != nil {
				return err
			}
			coded = coded || strings.Contains(t.QR+t.Barcode, "{"+labels.PageField+"}") || slices.ContainsFunc(t.Lines, func(l model.LabelLine) bool { return strings.Contains(l.Text, "{"+labels.PageField+"}") })
			chosen = append(chosen, labelTemplateID(t))
		}
		q.Set("template", strings.Join(chosen, ","))
	}
	// The codes lead where pages are opened: the server's public address, or the one this command reaches it at.
	base, _, err := pageAddress(c, "")
	if err != nil {
		return err
	}
	q.Set("base", base)
	if *code {
		q.Set("qr", "true")
	}
	if *printer != "" {
		return c.printLabels(*printer, q, *copies, stdout)
	}
	if *out != "" {
		q.Set("format", "html")
		q.Set("copies", strconv.Itoa(*copies))
		if zpl {
			q.Set("format", "zpl")
			if *font != "" {
				q.Set("font", *font)
			}
		}
		if *dpi != 0 {
			q.Set("dpi", strconv.Itoa(*dpi))
		}
		if *sheet {
			q.Set("sheet", "true")
		}
		return download(c, "/labels/export?"+q.Encode(), *out, stdout, stderr, nil)
	}
	var got struct {
		Items []model.Label `json:"items"`
	}
	if _, err := c.do(http.MethodGet, "/labels?"+q.Encode(), nil, &got); err != nil {
		return err
	}
	return l.json(got.Items)
}

// printLabels has the server print labels on one of its printers.
func (c *apiClient) printLabels(name string, q url.Values, copies int, stdout io.Writer) error {
	p, err := c.labelPrinterNamed(name)
	if err != nil {
		return err
	}
	ids := func(key string) []int64 {
		var out []int64
		for _, s := range strings.Split(q.Get(key), ",") {
			if id, err := strconv.ParseInt(s, 10, 64); err == nil {
				out = append(out, id)
			}
		}
		return out
	}
	number := func(key string) float64 {
		v, _ := strconv.ParseFloat(q.Get(key), 64)
		return v
	}
	body := map[string]any{"cable": ids("cable"), "rack": ids("rack"), "device": ids("device"), "qr": q.Get("qr") == "true", "base": q.Get("base"), "lang": q.Get("lang"), "copies": copies}
	for _, k := range []string{"cable", "rack", "device"} {
		if len(body[k].([]int64)) == 0 {
			delete(body, k)
		}
	}
	if t := q.Get("template"); t != "" {
		body["template"] = strings.Split(t, ",")
	}
	if w := number("width_mm"); w > 0 {
		body["width_mm"], body["height_mm"] = w, number("height_mm")
	}
	var done struct {
		Labels int `json:"labels"`
	}
	if _, err := c.do(http.MethodPost, "/label-printers/"+strconv.FormatInt(p.ID, 10)+"/print", body, &done); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%d %s sent to %s.\n", done.Labels, plural(done.Labels, "label"), visible(p.Name))
	return nil
}

// labelTemplateID is what a request names a template by.
func labelTemplateID(t *model.LabelTemplate) string {
	if t.Key != "" {
		return t.Key
	}
	return strconv.FormatInt(t.ID, 10)
}

// labelTemplateNamed finds a template by its name in any case, or by the key of one of dcimsum's own.
func (c *apiClient) labelTemplateNamed(name string) (*model.LabelTemplate, error) {
	all, _, err := listOf[model.LabelTemplate](c, "/label-templates")
	if err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	// Two of dcimsum's own have one name, for two kinds of things: those have their keys.
	var found []*model.LabelTemplate
	for i := range all {
		if all[i].Key != "" && strings.EqualFold(all[i].Key, name) || all[i].Key == "" && strings.EqualFold(all[i].Name, name) {
			return &all[i], nil
		}
		if strings.EqualFold(all[i].Name, name) {
			found = append(found, &all[i])
		}
	}
	switch len(found) {
	case 0:
		return nil, fmt.Errorf("there is no template %q", name)
	case 1:
		return found[0], nil
	}
	keys := make([]string, len(found))
	for i, t := range found {
		keys[i] = t.Key
	}
	return nil, fmt.Errorf("%q is the name of %s: give one of these", name, strings.Join(keys, " and "))
}

// labelTemplatesCmd lists, shows, makes, changes and deletes what stands on labels.
func labelTemplatesCmd(args []string, stdout, stderr io.Writer) error {
	what := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		if !slices.Contains([]string{"list", "show", "fields", "save", "delete"}, args[0]) {
			return fmt.Errorf("label-templates takes list, show, fields, save or delete, and not %q", args[0])
		}
		what, args = args[0], args[1:]
	} else if asksHelp(args) {
		_, _, err := subcommand("label-templates", labelTemplatesUsage, args, stdout)
		return err
	}
	l := newLook("label-templates "+what, stdout, stderr)
	switch what {
	case "save":
		return l.saveLabelTemplate(args)
	case "list", "fields":
		entity := l.String("for", "", "only those for these things: device, rack or cable")
		if err := parseOnlyFlags(l.FlagSet, args); err != nil {
			return err
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		if what == "fields" {
			all, _, err := listOf[model.LabelField](c, "/label-fields")
			if err != nil {
				return err
			}
			all = slices.DeleteFunc(all, func(f model.LabelField) bool { return *entity != "" && f.Entity != *entity })
			if *l.asJSON {
				return l.json(all)
			}
			rows := make([][]string, len(all))
			for i, f := range all {
				rows[i] = []string{f.Entity, "{" + f.Field + "}", cmp.Or(f.Name, f.Sample)}
			}
			return l.table([]string{"FOR", "FIELD", "AS"}, rows)
		}
		all, _, err := listOf[model.LabelTemplate](c, "/label-templates?"+url.Values{"entity": {*entity}}.Encode())
		if err != nil {
			return err
		}
		if *l.asJSON {
			return l.json(all)
		}
		rows := make([][]string, len(all))
		for i, t := range all {
			standard := ""
			if t.Standard {
				standard = "yes"
			}
			lines := make([]string, len(t.Lines))
			for j, x := range t.Lines {
				lines[j] = x.Text
			}
			rows[i] = []string{t.Name, t.Key, t.Entity, millimeters(t.WidthMM) + "x" + millimeters(t.HeightMM), standard, strings.Join(lines, " / ")}
		}
		return l.table([]string{"TEMPLATE", "KEY", "FOR", "SIZE", "STANDARD", "LINES"}, rows)
	}
	names, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("name one template")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	t, err := c.labelTemplateNamed(names[0])
	if err != nil {
		return err
	}
	if what == "delete" {
		if t.Key != "" {
			return fmt.Errorf("%s is one of dcimsum's own and stays", t.Key)
		}
		if _, err := c.ask(http.MethodDelete, "/label-templates/"+strconv.FormatInt(t.ID, 10), t.Version, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s is deleted.\n", visible(t.Name))
		return nil
	}
	if *l.asJSON {
		return l.json(t)
	}
	rows := [][]string{{"for", t.Entity}, {"size", millimeters(t.WidthMM) + "x" + millimeters(t.HeightMM) + " mm"}}
	for _, x := range t.Lines {
		rows = append(rows, []string{"line", labelLineText(x)})
	}
	say := func(name, value string) {
		if value != "" {
			rows = append(rows, []string{name, value})
		}
	}
	if t.QR != "" {
		say("qr code", t.QR+", on the "+t.QRSide)
	}
	say("barcode", t.Barcode)
	if t.Logo != "" {
		say("logo", t.Logo+", on the "+t.LogoSide)
	}
	say("lines", t.Align+", "+t.Font)
	if t.Border {
		say("border", "yes")
	}
	if t.Repeat > 1 {
		say("repeated", strconv.FormatInt(t.Repeat, 10)+" times")
	}
	if t.Standard {
		say("standard", "yes")
	}
	return l.table([]string{"TEMPLATE", visible(t.Name)}, rows)
}

var labelSizes = []string{"small", "normal", "large", "huge"}

// labelLineText writes a line as --line takes it.
func labelLineText(x model.LabelLine) string {
	var before []string
	if x.Size != "" && x.Size != "normal" {
		before = append(before, x.Size)
	}
	if x.Bold {
		before = append(before, "bold")
	}
	if len(before) == 0 {
		return x.Text
	}
	return strings.Join(before, " ") + ": " + x.Text
}

// labelLine reads "large bold: {name}". What is before a colon and is no size is of the words: "IP: {host_ip}".
func labelLine(s string) model.LabelLine {
	x := model.LabelLine{Text: strings.TrimSpace(s), Size: "normal"}
	before, text, ok := strings.Cut(s, ":")
	if !ok {
		return x
	}
	size, bold := "", false
	for _, w := range strings.Fields(strings.ToLower(before)) {
		switch {
		case slices.Contains(labelSizes, w) && size == "":
			size = w
		case w == "bold" && !bold:
			bold = true
		default:
			return x
		}
	}
	if size == "" && !bold {
		return x
	}
	return model.LabelLine{Text: strings.TrimSpace(text), Size: cmp.Or(size, "normal"), Bold: bold}
}

// saveLabelTemplate makes a template, or changes what was given of one.
func (l *look) saveLabelTemplate(args []string) error {
	var lines wordsFlag
	entity := l.String("for", "", "what the labels are for: device, rack or cable; device without it")
	size := l.String("size", "", "the size of a label in millimeters, width x height; 50x25 without it")
	l.Var(&lines, "line", `a line, as "S/N {serial}" or "large bold: {name}"; all of its lines are given together`)
	qr := l.String("qr", "", "what its QR code holds, as {page} or {asset_tag}, or none")
	qrSide := l.String("qr-side", "", "where the code stands: left or right")
	barcode := l.String("barcode", "", "what its barcode holds, as {asset_tag} or {serial}, or none")
	logo := l.String("logo", "", "a picture at the top: a PNG, JPEG or WebP file, or none")
	logoSide := l.String("logo-side", "", "where the picture stands: left or right")
	align := l.String("align", "", "where the lines stand: left or center")
	font := l.String("font", "", "sans or mono")
	border := l.Bool("border", false, "a line all round")
	repeat := l.Int64("repeat", 0, "how many times all of it stands on one label, 1 to 6, for one that goes round a cable")
	standard := l.Bool("standard", false, "use it for these things where no other is chosen")
	like := l.String("like", "", "begin with another template, by its name or its key")
	rename := l.String("name", "", "another name")
	names, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("name one template")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	all, _, err := listOf[model.LabelTemplate](c, "/label-templates")
	if err != nil {
		return err
	}
	in := model.LabelTemplateInput{Name: strings.TrimSpace(names[0]), LabelDesign: model.LabelDesign{Entity: "device", WidthMM: 50, HeightMM: 25}}
	var was *model.LabelTemplate
	if at := slices.IndexFunc(all, func(t model.LabelTemplate) bool { return t.Key == "" && strings.EqualFold(t.Name, in.Name) }); at >= 0 {
		was = &all[at]
		in = was.LabelTemplateInput
	}
	if *like != "" {
		t, err := c.labelTemplateNamed(*like)
		if err != nil {
			return err
		}
		in.LabelDesign = t.LabelDesign
	}
	given := map[string]bool{}
	l.Visit(func(f *flag.Flag) { given[f.Name] = true })
	set := func(name string, to *string, v string) {
		if given[name] {
			*to = v
			if v == "none" {
				*to = ""
			}
		}
	}
	set("for", &in.Entity, *entity)
	set("qr", &in.QR, *qr)
	set("qr-side", &in.QRSide, *qrSide)
	set("barcode", &in.Barcode, *barcode)
	set("logo-side", &in.LogoSide, *logoSide)
	set("align", &in.Align, *align)
	set("font", &in.Font, *font)
	set("name", &in.Name, *rename)
	if *size != "" {
		dims, err := labelSize(*size)
		if err != nil {
			return err
		}
		in.WidthMM, in.HeightMM = dims.W, dims.H
	}
	if len(lines) > 0 {
		in.Lines = nil
		for _, s := range lines {
			in.Lines = append(in.Lines, labelLine(s))
		}
	}
	if in.Lines == nil {
		in.Lines = model.LabelLines{}
	}
	if given["border"] {
		in.Border = *border
	}
	if given["standard"] {
		in.Standard = *standard
	}
	if given["repeat"] {
		in.Repeat = *repeat
	}
	switch {
	case *logo == "none":
		in.Logo = ""
	case *logo != "":
		b, err := os.ReadFile(*logo)
		if err != nil {
			return err
		}
		var pic model.TextPicture
		if _, err := c.do(http.MethodPost, "/pictures", map[string]any{"file": base64.StdEncoding.EncodeToString(b)}, &pic); err != nil {
			return err
		}
		in.Logo = pic.Src
	}
	method, path, version, said := http.MethodPost, "/label-templates", int64(0), "is made"
	if was != nil {
		method, path, version, said = http.MethodPut, path+"/"+strconv.FormatInt(was.ID, 10), was.Version, "is changed"
	}
	var out model.LabelTemplate
	if _, err := c.ask(method, path, version, in, &out); err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(out)
	}
	fmt.Fprintf(l.stdout, "%s %s.\n", visible(out.Name), said)
	return nil
}

// labelPrinterNamed finds a label printer by its name, in any case.
func (c *apiClient) labelPrinterNamed(name string) (*model.LabelPrinter, error) {
	all, _, err := listOf[model.LabelPrinter](c, "/label-printers")
	if err != nil {
		return nil, err
	}
	for i := range all {
		if strings.EqualFold(all[i].Name, strings.TrimSpace(name)) {
			return &all[i], nil
		}
	}
	return nil, fmt.Errorf("there is no label printer %q", name)
}

// labelPrintersCmd lists, adds, changes and deletes the label printers.
func labelPrintersCmd(args []string, stdout, stderr io.Writer) error {
	what := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		if !slices.Contains([]string{"list", "save", "delete"}, args[0]) {
			return fmt.Errorf("label-printers takes list, save or delete, and not %q", args[0])
		}
		what, args = args[0], args[1:]
	} else if asksHelp(args) {
		_, _, err := subcommand("label-printers", labelPrintersUsage, args, stdout)
		return err
	}
	l := newLook("label-printers "+what, stdout, stderr)
	address := l.String("address", "", "its address or name, with :port for one that is not 9100")
	dpi := l.Int64("dpi", 0, "the dots to an inch that it prints: 203, 300 or 600")
	font := l.String("font", "", "a font on the printer, as E:ARIALUNI.TTF, or none")
	rename := l.String("name", "", "another name")
	names, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if (what == "list") != (len(names) == 0) || len(names) > 1 {
		if what == "list" {
			return fmt.Errorf("list takes no name: %s", names[0])
		}
		return errors.New("name one printer")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	all, _, err := listOf[model.LabelPrinter](c, "/label-printers")
	if err != nil {
		return err
	}
	switch what {
	case "list":
		if *l.asJSON {
			return l.json(all)
		}
		rows := make([][]string, len(all))
		for i, p := range all {
			rows[i] = []string{p.Name, p.Address, strconv.FormatInt(p.DPI, 10), p.Font}
		}
		return l.table([]string{"PRINTER", "ADDRESS", "DPI", "FONT"}, rows)
	case "delete":
		p, err := c.labelPrinterNamed(names[0])
		if err != nil {
			return err
		}
		if _, err := c.ask(http.MethodDelete, "/label-printers/"+strconv.FormatInt(p.ID, 10), p.Version, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s is deleted.\n", visible(p.Name))
		return nil
	}
	in := model.LabelPrinterInput{Name: strings.TrimSpace(names[0]), DPI: 203}
	method, path, version, said := http.MethodPost, "/label-printers", int64(0), "is added"
	if at := slices.IndexFunc(all, func(p model.LabelPrinter) bool { return strings.EqualFold(p.Name, in.Name) }); at >= 0 {
		in = all[at].LabelPrinterInput
		method, path, version, said = http.MethodPut, path+"/"+strconv.FormatInt(all[at].ID, 10), all[at].Version, "is changed"
	} else if *address == "" {
		return errors.New("a printer needs its --address")
	}
	in.Address = cmp.Or(*address, in.Address)
	in.Name = cmp.Or(*rename, in.Name)
	if *dpi != 0 {
		in.DPI = *dpi
	}
	if *font == "none" {
		in.Font = ""
	} else if *font != "" {
		in.Font = *font
	}
	var out model.LabelPrinter
	if _, err := c.ask(method, path, version, in, &out); err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(out)
	}
	fmt.Fprintf(stdout, "%s %s.\n", visible(out.Name), said)
	return nil
}
