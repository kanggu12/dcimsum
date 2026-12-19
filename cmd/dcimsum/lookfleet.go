package main

// The command of the Drift page: where the records and what collection saw disagree, and the
// devices that stand out among the others.

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
)

// spot is a device with where it stands, as the comparisons of devices give it.
type spot struct {
	Name     string `json:"name"`
	RoomName string `json:"room_name"`
	RackName string `json:"rack_name"`
	Position *int64 `json:"position_u"`
}

// place writes where a device stands: "Hall A, A02 U7", as far as it is known.
func place(room, rack string, u *int64) string {
	if rack == "" {
		return room
	}
	s := rack
	if u != nil {
		s += " U" + num(u)
	}
	if room != "" {
		s = room + ", " + s
	}
	return s
}

// said writes a collected value: text as it is, and a number, which is a size of memory here, in
// the unit the web interface has it in.
func said(v any) string {
	if n, ok := v.(float64); ok {
		return strconv.FormatFloat(n/(1<<30), 'f', 0, 64) + " GiB"
	}
	return fmt.Sprint(v)
}

// driftCmd lists where records and collection disagree, the serials and hostnames that several
// devices have, or the devices unlike the rest of their group.
func driftCmd(args []string, stdout, stderr io.Writer) error {
	l := newLook("drift", stdout, stderr)
	duplicates := l.Bool("duplicates", false, "list the serials and hostnames that more than one device has")
	outliers := l.Bool("outliers", false, "list the devices unlike the others of their role and model")
	if err := parseOnlyFlags(l.FlagSet, args); err != nil {
		return err
	}
	if *duplicates && *outliers {
		return errors.New("give --duplicates or --outliers, not both")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	path := "/drift"
	switch {
	case *duplicates:
		path = "/drift/duplicates"
	case *outliers:
		path = "/drift/outliers"
	}
	items, err := listAll(c, path, url.Values{})
	if err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(items)
	}
	rows := [][]string{}
	switch {
	case *duplicates:
		list, err := readAs[struct {
			Kind    string `json:"kind"`
			Value   string `json:"value"`
			Devices []struct {
				spot
				From []string `json:"from"`
			} `json:"devices"`
		}](items)
		if err != nil {
			return err
		}
		for _, g := range list {
			for _, d := range g.Devices {
				rows = append(rows, []string{g.Kind, g.Value, d.Name, place(d.RoomName, d.RackName, d.Position), strings.Join(d.From, ", ")})
			}
		}
		if err := l.table([]string{"SAME", "VALUE", "DEVICE", "PLACE", "SAYS SO"}, rows); err != nil {
			return err
		}
		l.counted(len(list), "value on more than one device", "values on more than one device")
	case *outliers:
		list, err := readAs[struct {
			Device spot   `json:"device"`
			Role   string `json:"role"`
			Model  string `json:"model"`
			Key    string `json:"key"`
			Value  any    `json:"value"`
			Usual  any    `json:"usual"`
			Same   int    `json:"same"`
			Of     int    `json:"of"`
		}](items)
		if err != nil {
			return err
		}
		for _, o := range list {
			rows = append(rows, []string{o.Device.Name, strings.TrimSpace(o.Role + " " + o.Model), o.Key, said(o.Value), said(o.Usual), fmt.Sprintf("%d of %d", o.Same, o.Of)})
		}
		if err := l.table([]string{"DEVICE", "GROUP", "WHAT", "HAS", "THE GROUP HAS", "SHARED BY"}, rows); err != nil {
			return err
		}
		l.counted(len(rows), "difference", "differences")
	default:
		list, err := readAs[struct {
			DeviceName string `json:"device_name"`
			Kind       string `json:"kind"`
			Field      string `json:"field"`
			Recorded   string `json:"recorded"`
			Observed   string `json:"observed"`
			Since      string `json:"since"`
		}](items)
		if err != nil {
			return err
		}
		for _, x := range list {
			rows = append(rows, []string{x.DeviceName, strings.TrimSpace(x.Kind + " " + x.Field), x.Recorded, x.Observed, when(x.Since)})
		}
		if err := l.table([]string{"DEVICE", "WHAT", "RECORD", "SEEN", "SINCE"}, rows); err != nil {
			return err
		}
		l.counted(len(rows), "difference", "differences")
	}
	return nil
}
