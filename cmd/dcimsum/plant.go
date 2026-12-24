package main

import (
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/kanggu12/dcimsum/internal/model"
)

// chainUnits lists the UPSes, cooling units and sensors with what each says over SNMP, as the plan and the
// Power page show it.
func chainUnits(args []string, stdout, stderr io.Writer) error {
	fs := chainFlags(stderr, "units")
	room := fs.String("room", "", "only those in this room: in its racks, or standing for an object on its plan")
	asJSON := fs.Bool("json", false, "print JSON, for scripts")
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q := url.Values{}
	if *room != "" {
		r, err := findRoom(c, *room)
		if err != nil {
			return err
		}
		q.Set("room_id", strconv.FormatInt(r.ID, 10))
	}
	var v model.PlantList
	if _, err := c.do(http.MethodGet, "/plant?"+q.Encode(), nil, &v); err != nil {
		return err
	}
	if *asJSON {
		return printJSON(stdout, v)
	}
	if len(v.Items) == 0 {
		fmt.Fprintln(stdout, "No UPSes, cooling units or sensors are recorded. Add them as devices of the kind ups, cooling or sensor.")
		return nil
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "DEVICE\tKIND\tHEALTH\tSAYS\tSOURCES")
	for _, u := range v.Items {
		sources := make([]string, len(u.Sources))
		for i, s := range u.Sources {
			sources[i] = visible(s.Name)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", visible(u.Name), u.Kind, u.Health, unitSays(u), strings.Join(sources, ", "))
	}
	return w.Flush()
}

// chainTie says which device a UPS or a cooling unit on a room's plan stands for, or that it
// stands for none, as the plan's side panel does.
func chainTie(args []string, stdout, stderr io.Writer) error {
	fs := chainFlags(stderr, "tie")
	room := fs.String("room", "", "the room of the plan, by name or SITE/ROOM")
	none := fs.Bool("none", false, "the object stands for no device")
	probe := fs.String("probe", "", "for a sensor: which of the device's sensors it is, by the device's name for it")
	words, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if *room == "" || *none && len(words) != 1 || !*none && len(words) != 2 {
		return errors.New("say which object on which room's plan stands for which device: dcimsum power-chain tie --room ROOM OBJECT DEVICE, or OBJECT --none")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	r, err := findRoom(c, *room)
	if err != nil {
		return err
	}
	objects, _, err := listOf[model.RoomObject](c, "/room-objects?room_id="+strconv.FormatInt(r.ID, 10))
	if err != nil {
		return err
	}
	// The object by the words on it: only a UPS, a cooling unit or a sensor stands for a device.
	var found []model.RoomObject
	for _, o := range objects {
		if (o.Kind == "ups" || o.Kind == "cooling" || o.Kind == "sensor") && strings.EqualFold(strings.TrimSpace(o.Label), strings.TrimSpace(words[0])) {
			found = append(found, o)
		}
	}
	switch len(found) {
	case 0:
		return fmt.Errorf("there is no UPS, cooling unit or sensor %q on the plan of %s", words[0], r.Name)
	case 1:
	default:
		return fmt.Errorf("%d objects on the plan of %s say %q: give one other words on the plan first", len(found), r.Name, words[0])
	}
	o := found[0]
	in := o.RoomObjectInput
	in.DeviceID, in.Probe = nil, *probe
	if !*none {
		id, err := findDevice(c, words[1])
		if err != nil {
			return err
		}
		in.DeviceID = &id
	}
	// From the version just read: a change by someone else in between is refused.
	if _, err := c.ask(http.MethodPut, "/room-objects/"+strconv.FormatInt(o.ID, 10), o.Version, in, nil); err != nil {
		return err
	}
	if *none {
		fmt.Fprintf(stdout, "%s stands for no device now.\n", visible(o.Label))
	} else {
		fmt.Fprintf(stdout, "%s stands for %s now.\n", visible(o.Label), visible(words[1]))
	}
	return nil
}

// unitSays is what a unit says, in a few words.
func unitSays(u model.PlantUnit) string {
	whole := func(v *float64) string { return strconv.FormatFloat(math.Round(*v), 'f', 0, 64) }
	var out []string
	switch {
	case u.UPS != nil && u.UPS.At != nil:
		p := u.UPS
		if p.OnBattery != nil && *p.OnBattery {
			out = append(out, "on battery")
		} else {
			out = append(out, "on mains")
		}
		if p.ChargePct != nil {
			out = append(out, "battery "+whole(p.ChargePct)+"%")
		}
		if p.MinutesLeft != nil {
			out = append(out, whole(p.MinutesLeft)+" min left")
		}
		if p.LoadPct != nil {
			out = append(out, "load "+whole(p.LoadPct)+"%")
		}
	case u.Cooling != nil && u.Cooling.At != nil:
		k := u.Cooling
		if k.SupplyC != nil {
			out = append(out, "supply "+strconv.FormatFloat(*k.SupplyC, 'f', 1, 64)+" C")
		}
		if k.ReturnC != nil {
			out = append(out, "return "+strconv.FormatFloat(*k.ReturnC, 'f', 1, 64)+" C")
		}
		if k.FanPct != nil {
			out = append(out, "fans "+whole(k.FanPct)+"%")
		}
		if k.Leak != nil && *k.Leak {
			out = append(out, "LEAK")
		}
		for _, a := range k.Alarms {
			out = append(out, "alarm: "+visible(a))
		}
	case len(u.Sensors) > 0:
	default:
		// What it said before it went silent is not how it is doing now.
		out = append(out, "not answering")
	}
	for i, r := range u.Sensors {
		if i == 4 {
			// The device's page and --json have all of them.
			out = append(out, fmt.Sprintf("and %d more", len(u.Sensors)-i))
			break
		}
		out = append(out, readingSays(r))
	}
	return strings.Join(out, ", ")
}

// readingSays is what a sensor of the room says, in a few words.
func readingSays(r model.RoomReading) string {
	said := r.State
	if r.Value != nil {
		said = strconv.FormatFloat(math.Round(*r.Value*10)/10, 'f', -1, 64) + map[string]string{"celsius": " C", "percent": "%", "pascal": " Pa"}[r.Unit]
	}
	if r.Status == "warning" || r.Status == "critical" {
		said += " (" + r.Status + ")"
	}
	return visible(r.Name) + " " + said
}
