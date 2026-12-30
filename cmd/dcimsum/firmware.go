package main

// The firmware versions there are of each model, the version that is wanted, and the devices with another one.

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

const firmwareUsage = `usage:
  dcimsum firmware [TEXT] [--part PART] [--differ] [--out FILE.csv|FILE.xlsx] [--json]
                                        the versions there are of each model, the oldest first, with
                                        how many devices have each, and the baseline
  dcimsum firmware devices [TEXT] [--part PART] [--model MODEL] [--maker M] [--version V]
                   [--device NAME] [--room ROOM] [--differ] [--out FILE.csv|FILE.xlsx] [--json]
                                        the devices with their versions; --differ lists what has to
                                        be updated
  dcimsum firmware want MODEL VERSION --part PART [--maker M] [--exact] [--tell] [--note TEXT]
                   [--url URL]
                                        make a version the baseline of a model: it or a newer one is
                                        wanted, with --exact it alone, and with --tell every device
                                        that has another one has an issue
  dcimsum firmware forget MODEL --part PART [--maker M]
                                        take the baseline of a model away

PART is bios, bmc, system (a switch, a PDU or a UPS itself), nic, gpu, raid or disk.
`

// firmwareWant is a baseline.
type firmwareWant struct {
	ID           int64  `json:"id,omitempty"`
	Version      int64  `json:"version,omitempty"`
	Part         string `json:"part"`
	Manufacturer string `json:"manufacturer"`
	Model        string `json:"model"`
	Firmware     string `json:"firmware"`
	Rule         string `json:"rule"`
	Note         string `json:"note"`
	URL          string `json:"url"`
	Tell         bool   `json:"tell"`
}

// firmwareModel is a model of the list, with the versions its parts have.
type firmwareModel struct {
	Part         string `json:"part"`
	Manufacturer string `json:"manufacturer"`
	Model        string `json:"model"`
	Devices      int64  `json:"devices"`
	Differ       int64  `json:"differ"`
	Versions     []struct {
		Version string `json:"version"`
		Devices int64  `json:"devices"`
	} `json:"versions"`
	Want *firmwareWant `json:"want"`
}

// baseline is a wanted version as it reads: one that newer ones are as good as has a plus.
func baseline(version, rule string) string {
	if version != "" && rule != "exact" {
		return version + "+"
	}
	return version
}

// firmwareCmd lists the versions of the firmware and the devices with them, and says which is wanted.
func firmwareCmd(args []string, stdout, stderr io.Writer) error {
	what := "list"
	if len(args) > 0 && slices.Contains([]string{"list", "devices", "want", "forget"}, args[0]) {
		what, args = args[0], args[1:]
	} else if asksHelp(args) {
		_, _, err := subcommand("firmware", firmwareUsage, args, stdout)
		return err
	}
	name := "firmware"
	if what != "list" {
		name += " " + what
	}
	l := newLook(name, stdout, stderr)
	part := l.String("part", "", "bios, bmc, system, nic, gpu, raid or disk")
	switch what {
	case "want":
		return l.wantFirmware(part, args)
	case "forget":
		return l.forgetFirmware(part, args)
	}
	differ := l.Bool("differ", false, "only what has another version than the baseline")
	out := l.String("out", "", "write the list to this file, .csv or .xlsx")
	var maker, modelName, version, device, room *string
	if what == "devices" {
		maker = l.String("maker", "", "the maker of --model, where two makers have a model of the name")
		modelName = l.String("model", "", "only the parts of this model")
		version = l.String("version", "", "only the parts with this version")
		device = l.String("device", "", "only this device")
		room = l.String("room", "", "only the devices of this room, as ROOM or SITE/ROOM")
	}
	words, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	q := url.Values{"q": {strings.Join(words, " ")}, "part": {*part}}
	if *differ {
		q.Set("differ", "true")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	if what == "devices" {
		q.Set("model", *modelName)
		q.Set("manufacturer", *maker)
		q.Set("version", *version)
		if *device != "" {
			id, err := findDevice(c, *device)
			if err != nil {
				return err
			}
			q.Set("device", strconv.FormatInt(id, 10))
		}
		if *room != "" {
			r, err := findRoom(c, *room)
			if err != nil {
				return err
			}
			q.Set("room", strconv.FormatInt(r.ID, 10))
		}
	}
	for k, v := range q {
		if v[0] == "" {
			q.Del(k)
		}
	}
	if *out != "" {
		q.Set("of", map[string]string{"list": "models", "devices": "devices"}[what])
		q.Set("format", "csv")
		if strings.HasSuffix(strings.ToLower(*out), ".xlsx") {
			q.Set("format", "xlsx")
		}
		return download(c, "/firmware/export?"+q.Encode(), *out, stdout, stderr, func(b []byte) []byte { return []byte(visibleText(string(b))) })
	}
	q.Set("limit", "5000")
	if what == "devices" {
		return l.firmwareDevices(c, q)
	}
	list, raw, err := listOf[firmwareModel](c, "/firmware?"+q.Encode())
	if err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(raw)
	}
	var rows [][]string
	for _, m := range list {
		var there []string
		for _, v := range m.Versions {
			if v.Devices > 0 {
				there = append(there, fmt.Sprintf("%s (%d)", v.Version, v.Devices))
			}
		}
		want, other := "", ""
		if m.Want != nil {
			want, other = baseline(m.Want.Firmware, m.Want.Rule), strconv.FormatInt(m.Differ, 10)
		}
		rows = append(rows, []string{m.Part, m.Manufacturer, m.Model, strconv.FormatInt(m.Devices, 10), want, other, strings.Join(there, ", ")})
	}
	if err := l.table([]string{"PART", "MAKER", "MODEL", "DEVICES", "BASELINE", "DIFFER", "VERSIONS"}, rows); err != nil {
		return err
	}
	l.counted(len(list), "model", "models")
	return nil
}

// firmwareDevices prints the devices with their versions, all of them however many there are.
func (l *look) firmwareDevices(c *apiClient, q url.Values) error {
	type row struct {
		Device    string   `json:"device_name"`
		Rack      string   `json:"rack_name"`
		PositionU *int64   `json:"position_u"`
		Part      string   `json:"part"`
		Model     string   `json:"model"`
		Slots     []string `json:"slots"`
		Version   string   `json:"version"`
		Wanted    string   `json:"wanted"`
		Rule      string   `json:"rule"`
		Differs   bool     `json:"differs"`
	}
	list, raw, err := listOf[row](c, "/firmware/devices?"+q.Encode())
	if err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(raw)
	}
	var rows [][]string
	for _, d := range list {
		differs := ""
		if d.Differs {
			differs = "yes"
		}
		rows = append(rows, []string{d.Device, d.Rack, measure(d.PositionU, ""), d.Part, d.Model, strings.Join(d.Slots, " "), d.Version, baseline(d.Wanted, d.Rule), differs})
	}
	if err := l.table([]string{"DEVICE", "RACK", "U", "PART", "MODEL", "SLOTS", "VERSION", "BASELINE", "DIFFERS"}, rows); err != nil {
		return err
	}
	l.counted(len(list), "row", "rows")
	return nil
}

// firmwareNamed is a model of the list of versions by the names somebody typed.
func (c *apiClient) firmwareNamed(part, maker, name string) (*firmwareModel, error) {
	if part == "" {
		return nil, errors.New("say what has the firmware with --part: bios, bmc, system, nic, gpu, raid or disk")
	}
	list, _, err := listOf[firmwareModel](c, "/firmware?"+url.Values{"part": {part}, "limit": {"5000"}}.Encode())
	if err != nil {
		return nil, err
	}
	var found []*firmwareModel
	for i := range list {
		m := &list[i]
		if m.Model != "" && strings.EqualFold(m.Model, strings.TrimSpace(name)) && (maker == "" || strings.EqualFold(m.Manufacturer, strings.TrimSpace(maker))) {
			found = append(found, m)
		}
	}
	switch len(found) {
	case 0:
		return nil, fmt.Errorf("there is no %s of the model %q (dcimsum firmware --part %s lists them)", part, name, part)
	case 1:
		return found[0], nil
	}
	return nil, fmt.Errorf("%q is a model of %d makers: give --maker", name, len(found))
}

// wantFirmware makes a version the baseline of a model. What is not said stays as it was.
func (l *look) wantFirmware(part *string, args []string) error {
	maker := l.String("maker", "", "the maker, where two makers have a model of the name")
	exact := l.Bool("exact", false, "this version alone, not a newer one")
	tell := l.Bool("tell", false, "every device with another version has an issue")
	note := l.String("note", "", "why it is this one")
	link := l.String("url", "", "where the maker has it")
	names, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(names) != 2 || strings.TrimSpace(names[0]) == "" || strings.TrimSpace(names[1]) == "" {
		return errors.New("name one model and the version that is wanted")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	m, err := c.firmwareNamed(*part, *maker, names[0])
	if err != nil {
		return err
	}
	w := firmwareWant{Part: m.Part, Manufacturer: m.Manufacturer, Model: m.Model, Rule: "least"}
	method, path := http.MethodPost, "/firmware/wants"
	if m.Want != nil {
		w = *m.Want
		method, path = http.MethodPut, path+"/"+strconv.FormatInt(w.ID, 10)
	}
	w.Firmware = names[1]
	l.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "exact":
			w.Rule = map[bool]string{true: "exact", false: "least"}[*exact]
		case "tell":
			w.Tell = *tell
		case "note":
			w.Note = *note
		case "url":
			w.URL = *link
		}
	})
	version := w.Version
	// The server counts these itself.
	w.ID, w.Version = 0, 0
	var saved firmwareWant
	if _, err := c.ask(method, path, version, w, &saved); err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(saved)
	}
	// With how many are left to update, as it is now.
	if m, err = c.firmwareNamed(*part, saved.Manufacturer, saved.Model); err != nil {
		return err
	}
	rule := " or a newer one"
	if saved.Rule == "exact" {
		rule = ""
	}
	verb := "have"
	if m.Differ == 1 {
		verb = "has"
	}
	fmt.Fprintf(l.stdout, "%s %s: %s%s is wanted, %d of %d %s %s another version.\n", visible(saved.Model), saved.Part, visible(saved.Firmware), rule, m.Differ, m.Devices, plural(int(m.Devices), "device"), verb)
	return nil
}

// forgetFirmware takes the baseline of a model away.
func (l *look) forgetFirmware(part *string, args []string) error {
	maker := l.String("maker", "", "the maker, where two makers have a model of the name")
	names, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(names) != 1 || strings.TrimSpace(names[0]) == "" {
		return errors.New("name one model")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	m, err := c.firmwareNamed(*part, *maker, names[0])
	if err != nil {
		return err
	}
	if m.Want == nil {
		return fmt.Errorf("%s has no baseline", visible(m.Model))
	}
	if _, err := c.ask(http.MethodDelete, "/firmware/wants/"+strconv.FormatInt(m.Want.ID, 10), m.Want.Version, nil, nil); err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(m.Want)
	}
	fmt.Fprintf(l.stdout, "%s %s has no baseline any more.\n", visible(m.Model), m.Part)
	return nil
}
