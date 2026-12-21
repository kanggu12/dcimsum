package main

// The way a cable takes through patch panels, and labels to print for cables, racks and devices.

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/labels"
)

// traceEnd is one end of a cable of a way, as the API has it.
type traceEnd struct {
	DeviceName string `json:"device_name"`
	Port       string `json:"port"`
	RackName   string `json:"rack_name"`
	RoomName   string `json:"room_name"`
}

// trace is a way, as the API has it.
type trace struct {
	Hops []struct {
		Cable struct {
			ID      int64    `json:"id"`
			Kind    string   `json:"kind"`
			Label   string   `json:"label"`
			LengthM *float64 `json:"length_m"`
		} `json:"cable"`
		From *traceEnd `json:"from"`
		To   *traceEnd `json:"to"`
	} `json:"hops"`
	Start   string   `json:"start"`
	End     string   `json:"end"`
	LengthM *float64 `json:"length_m"`
}

// stops says in words why a way stops.
var stops = map[string]string{
	"device":   "a device's port",
	"open":     "a cable whose other end is not on record",
	"loose":    "a paired port of a patch panel with no cable in it",
	"unpaired": "a patch panel whose ports are not paired",
	"loop":     "a cable the way went through already",
}

// traceCmd prints the way of a cable from one end to the other, through the patch panels.
func traceCmd(args []string, stdout, stderr io.Writer) error {
	l := newLook("trace", stdout, stderr)
	cable := l.String("cable", "", "the way of this cable, by its number or its label")
	words, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if (*cable == "") == (len(words) != 2) {
		return errors.New("give a device and its port, or a cable: dcimsum trace NAME PORT | --cable CABLE")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	var path string
	if *cable != "" {
		id, err := findCable(c, *cable)
		if err != nil {
			return err
		}
		path = "/cables/" + strconv.FormatInt(id, 10) + "/trace"
	} else {
		id, err := findDevice(c, words[0])
		if err != nil {
			return err
		}
		path = "/devices/" + strconv.FormatInt(id, 10) + "/trace?" + url.Values{"port": {words[1]}}.Encode()
	}
	var t trace
	if _, err := c.do(http.MethodGet, path, nil, &t); err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(t)
	}
	place := func(e *traceEnd) string {
		if e == nil {
			return "?"
		}
		at := strings.TrimSpace(e.RoomName + " " + e.RackName)
		if at != "" {
			at = "  (" + at + ")"
		}
		return visible(e.DeviceName+" "+e.Port) + visible(at)
	}
	// A device between two cables is a panel: the port the way comes in at, and the one it goes
	// out at.
	for i, h := range t.Hops {
		if i == 0 {
			fmt.Fprintln(stdout, place(h.From))
		} else if h.From != nil {
			fmt.Fprintln(stdout, "  through "+visible(h.From.Port))
		}
		label := ""
		if h.Cable.Label != "" {
			label = " " + h.Cable.Label
		}
		length := ""
		if h.Cable.LengthM != nil {
			length = " " + strconv.FormatFloat(*h.Cable.LengthM, 'f', -1, 64) + " m"
		}
		fmt.Fprintf(stdout, "    cable #%d%s, %s%s\n", h.Cable.ID, visible(label), h.Cable.Kind, length)
		fmt.Fprintln(stdout, place(h.To))
	}
	total := ""
	if t.LengthM != nil {
		total = ", " + strconv.FormatFloat(*t.LengthM, 'f', -1, 64) + " m"
	}
	n := "cables"
	if len(t.Hops) == 1 {
		n = "cable"
	}
	fmt.Fprintf(stdout, "%d %s%s. It starts at %s and ends at %s.\n", len(t.Hops), n, total, stops[t.Start], stops[t.End])
	return nil
}

// findCable is a cable by its number, or by its label in any case.
func findCable(c *apiClient, name string) (int64, error) {
	if id, err := strconv.ParseInt(strings.TrimPrefix(name, "#"), 10, 64); err == nil && id > 0 {
		return id, nil
	}
	var p struct {
		Items []struct {
			ID    int64  `json:"id"`
			Label string `json:"label"`
		} `json:"items"`
	}
	if _, err := c.do(http.MethodGet, "/cables?"+url.Values{"q": {name}, "limit": {"1000"}}.Encode(), nil, &p); err != nil {
		return 0, err
	}
	var found []int64
	for _, x := range p.Items {
		if strings.EqualFold(x.Label, name) {
			found = append(found, x.ID)
		}
	}
	switch len(found) {
	case 0:
		return 0, fmt.Errorf("no cable is numbered or labeled %q", name)
	case 1:
		return found[0], nil
	}
	return 0, fmt.Errorf("%d cables are labeled %q; give the number of one", len(found), name)
}

// labelsCmd draws labels of cables, racks and devices into a page to print.
func labelsCmd(args []string, stdout, stderr io.Writer) error {
	l := newLook("labels", stdout, stderr)
	var cables, racks, devices wordsFlag
	l.Var(&cables, "cable", "a label for each end of this cable, by its number or its label; more than once")
	l.Var(&racks, "rack", "a label of this rack; more than once")
	l.Var(&devices, "device", "a label of this device; more than once")
	room := l.String("room", "", "the room of the racks, when racks of two rooms have the name")
	size := l.String("size", "50x25", "the size of a label in millimeters, width x height")
	code := l.Bool("qr", false, "a QR code of the page of each on its label")
	sheet := l.Bool("sheet", false, "the labels side by side on A4 sheets, in place of a page for each")
	lang := l.String("lang", "en", "the language of the labels' few words: en or ko")
	out := l.String("out", "", "write the page to this file, which ends in .html")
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
	w, h, ok := strings.Cut(strings.ToLower(*size), "x")
	wmm, werr := strconv.ParseFloat(strings.TrimSpace(w), 64)
	hmm, herr := strconv.ParseFloat(strings.TrimSpace(h), 64)
	dims := labels.Size{W: wmm, H: hmm}
	if !ok || werr != nil || herr != nil || dims.Check() != nil {
		return fmt.Errorf("--size is width x height in millimeters, each %d to %d, as 50x25", labels.MinMM, labels.MaxMM)
	}
	if *out == "" && !*l.asJSON {
		return errors.New("--out takes the file to write the page to, which ends in .html")
	}
	if *out != "" && !strings.HasSuffix(strings.ToLower(*out), ".html") {
		return errors.New("--out takes a file that ends in .html")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q := url.Values{"width_mm": {strconv.FormatFloat(wmm, 'f', -1, 64)}, "height_mm": {strconv.FormatFloat(hmm, 'f', -1, 64)}, "lang": {*lang}}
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
	if err := list("cable", cables, func(n string) (int64, error) { return findCable(c, n) }); err != nil {
		return err
	}
	if err := list("rack", racks, rack); err != nil {
		return err
	}
	if err := list("device", devices, func(n string) (int64, error) { return findDevice(c, n) }); err != nil {
		return err
	}
	if *code {
		// The codes lead where pages are opened: the server's public address, or the one this
		// command reaches it at.
		base, _, err := pageAddress(c, "")
		if err != nil {
			return err
		}
		q.Set("qr", "true")
		q.Set("base", base)
	}
	var got struct {
		Items []struct {
			Entity string `json:"entity"`
			ID     int64  `json:"id"`
			Side   string `json:"side"`
			Name   string `json:"name"`
			SVG    string `json:"svg"`
		} `json:"items"`
	}
	if _, err := c.do(http.MethodGet, "/labels?"+q.Encode(), nil, &got); err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(got.Items)
	}
	svgs := make([]string, len(got.Items))
	for i, x := range got.Items {
		svgs[i] = x.SVG
	}
	page, err := labels.Page("dcimsum labels", svgs, dims, *sheet)
	if err != nil {
		return err
	}
	return saveTo(*out, stderr, func(f io.Writer) error {
		_, err := io.WriteString(f, page)
		return err
	})
}
