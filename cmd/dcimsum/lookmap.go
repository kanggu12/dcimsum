package main

// The command of the cable diagram: which switch is cabled to which rack, and by how many cables.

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

// findRoom is the id of the server room of a name, as the --room of a list of devices finds it.
func findRoom(c *apiClient, name string) (string, error) {
	fs := flag.NewFlagSet("", flag.ContinueOnError)
	ask := deviceFlags(fs)
	if err := fs.Set("room", name); err != nil {
		return "", err
	}
	q, err := ask(c)
	return q.Get("room"), err
}

// cableMap is the cabling of a room or a device as the API gives it for drawing.
type cableMap struct {
	Devices []struct {
		spot
		ID   int64  `json:"id"`
		Kind string `json:"kind"`
	} `json:"devices"`
	Cables []struct {
		Kind    string       `json:"kind"`
		A       cableMapEnd  `json:"a"`
		B       *cableMapEnd `json:"b"`
		Differs string       `json:"differs"`
	} `json:"cables"`
}

type cableMapEnd struct {
	DeviceID int64 `json:"device_id"`
}

// trunk is the cables between a switch or a patch panel and one rack, or another switch.
type trunk struct {
	from, to       string
	kinds          []string
	cables, differ int
}

// trunks gathers the cables of a map: from each switch or patch panel to the racks of the other
// ends, and to the other switches. A cable between two devices that are neither is between their
// racks.
func trunks(m *cableMap) []trunk {
	type node struct{ name, rack, kind string }
	nodes := map[int64]node{}
	for _, d := range m.Devices {
		rack := place(d.RoomName, d.RackName, nil)
		if rack == "" {
			rack = "in no rack"
		}
		nodes[d.ID] = node{d.Name, rack, d.Kind}
	}
	hub := func(n node) bool { return n.kind == "switch" || n.kind == "patch_panel" }
	var out []trunk
	for _, c := range m.Cables {
		a, b := nodes[c.A.DeviceID], node{rack: "not on record"}
		if c.B != nil {
			b = nodes[c.B.DeviceID]
		}
		// The switch first, whichever end it is.
		if hub(b) && !hub(a) {
			a, b = b, a
		}
		t := trunk{from: a.rack, to: b.rack}
		if hub(a) {
			t.from = a.name
		}
		if hub(b) {
			t.to = b.name
			// Between two switches each pair is one line, however its cables were written.
			if t.to < t.from {
				t.from, t.to = t.to, t.from
			}
		}
		i := slices.IndexFunc(out, func(x trunk) bool { return x.from == t.from && x.to == t.to })
		if i < 0 {
			i, out = len(out), append(out, t)
		}
		out[i].cables++
		if c.Differs != "" {
			out[i].differ++
		}
		if !slices.Contains(out[i].kinds, c.Kind) {
			out[i].kinds = append(out[i].kinds, c.Kind)
		}
	}
	slices.SortStableFunc(out, func(a, b trunk) int { return strings.Compare(a.from+"\x00"+a.to, b.from+"\x00"+b.to) })
	return out
}

// cableMapCmd prints the cabling of a room or a device, gathered by switch and rack.
func cableMapCmd(args []string, stdout, stderr io.Writer) error {
	l := newLook("cable-map", stdout, stderr)
	room := l.String("room", "", "the cabling of this server room")
	dev := l.String("device", "", "the cabling of this device")
	kind := l.String("kind", "", "only cables of this kind: copper, fiber, dac, aoc, infiniband, power or other")
	if err := parseOnlyFlags(l.FlagSet, args); err != nil {
		return err
	}
	if (*room == "") == (*dev == "") {
		return errors.New("give --room or --device, one of the two")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q := url.Values{}
	if *kind != "" {
		q.Set("kind", *kind)
	}
	if *room != "" {
		id, err := findRoom(c, *room)
		if err != nil {
			return err
		}
		q.Set("room_id", id)
	} else {
		id, err := findDevice(c, *dev)
		if err != nil {
			return err
		}
		q.Set("device_id", strconv.FormatInt(id, 10))
	}
	if *l.asJSON {
		var whole any
		if _, err := c.do(http.MethodGet, "/cables/map?"+q.Encode(), nil, &whole); err != nil {
			return err
		}
		return l.json(whole)
	}
	var m cableMap
	if _, err := c.do(http.MethodGet, "/cables/map?"+q.Encode(), nil, &m); err != nil {
		return err
	}
	list := trunks(&m)
	rows := make([][]string, 0, len(list))
	for _, t := range list {
		differ := ""
		if t.differ > 0 {
			differ = strconv.Itoa(t.differ)
		}
		slices.Sort(t.kinds)
		rows = append(rows, []string{t.from, t.to, strconv.Itoa(t.cables), strings.Join(t.kinds, ", "), differ})
	}
	if err := l.table([]string{"FROM", "TO", "CABLES", "KIND", "NOT AS LLDP SEES"}, rows); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "%s between %s\n", count(int64(len(m.Cables)), "cable"), count(int64(len(m.Devices)), "device"))
	return nil
}
