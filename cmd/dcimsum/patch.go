package main

// The way a cable takes through patch panels.

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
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
