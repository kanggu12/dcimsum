package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// monitorCmd shows how all machines are, by one of the two that watch them: their operating systems or their BMCs.
func monitorCmd(args []string, stdout, stderr io.Writer) error {
	l := newLook("monitor", stdout, stderr)
	room := l.String("room", "", "only the machines of this room, by name or SITE/ROOM")
	by := l.String("sort", "", "what to sort by, the most first: cpu, memory, disk, gpu, wait or traffic for os; margin (the least first), inlet or power for bmc")
	most := l.Int("limit", 0, "at most so many machines")
	words, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(words) != 1 || words[0] != "os" && words[0] != "bmc" {
		return errors.New("say which: dcimsum monitor os, or dcimsum monitor bmc")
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
		q.Set("room", strconv.FormatInt(r.ID, 10))
	}
	if words[0] == "os" {
		return monitorSystems(c, l, q, *by, *most)
	}
	return monitorBMCs(c, l, q, *by, *most)
}

// percentText is a share as people read it, and nothing for one that is not known.
func percentText(v *float64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', 0, 64) + "%"
}

// first keeps the first of a list, all of it with no limit.
func first[T any](list []T, most int) []T {
	if most > 0 && len(list) > most {
		return list[:most]
	}
	return list
}

// mostFirst sorts by a number, the highest first and those without one last.
func mostFirst[T any](list []T, of func(T) *float64) {
	slices.SortStableFunc(list, func(a, b T) int {
		x, y := of(a), of(b)
		switch {
		case x == nil && y == nil:
			return 0
		case x == nil:
			return 1
		case y == nil:
			return -1
		case *x > *y:
			return -1
		case *x < *y:
			return 1
		}
		return 0
	})
}

func monitorSystems(c *apiClient, l *look, q url.Values, by string, most int) error {
	var page struct{ Items []store.SystemRow }
	if _, err := c.do(http.MethodGet, "/monitoring/systems?"+q.Encode(), nil, &page); err != nil {
		return err
	}
	worst := func(list ...*float64) *float64 {
		var out *float64
		for _, v := range list {
			if v != nil && (out == nil || *v > *out) {
				out = v
			}
		}
		return out
	}
	wait := func(x store.SystemRow) *float64 { return worst(x.StallCPU, x.StallMemory, x.StallIO) }
	of := map[string]func(store.SystemRow) *float64{
		"cpu": func(x store.SystemRow) *float64 { return x.CPU }, "memory": func(x store.SystemRow) *float64 { return x.Memory }, "disk": func(x store.SystemRow) *float64 { return x.Disk },
		"gpu": func(x store.SystemRow) *float64 { return x.GPU }, "wait": wait,
		"traffic": func(x store.SystemRow) *float64 {
			if x.Rx == nil || x.Tx == nil {
				return nil
			}
			return new(*x.Rx + *x.Tx)
		},
	}
	if by != "" {
		if of[by] == nil {
			return errors.New("--sort is cpu, memory, disk, gpu, wait or traffic")
		}
		mostFirst(page.Items, of[by])
	}
	list := first(page.Items, most)
	if *l.asJSON {
		return l.json(list)
	}
	rows := make([][]string, 0, len(list))
	for _, x := range list {
		if !x.Answers {
			rows = append(rows, []string{x.Name, x.Rack, "no answer", "", "", "", "", ""})
			continue
		}
		disk := percentText(x.Disk)
		if disk != "" && x.DiskMount != "" {
			disk += " " + x.DiskMount
		}
		traffic := ""
		if x.Rx != nil && x.Tx != nil {
			traffic = bitsText(*x.Rx) + " in, " + bitsText(*x.Tx) + " out"
		}
		rows = append(rows, []string{x.Name, x.Rack, percentText(x.CPU), percentText(x.Memory), disk, percentText(x.GPU), percentText(wait(x)), traffic})
	}
	return l.table([]string{"NAME", "RACK", "CPU", "MEMORY", "FULLEST DISK", "GPU", "WAITING", "TRAFFIC"}, rows)
}

// bitsText is bytes a second in the unit networks are told in.
func bitsText(bytes float64) string {
	v, unit := bytes*8, 0
	units := []string{"b/s", "kb/s", "Mb/s", "Gb/s", "Tb/s"}
	for v >= 1000 && unit < len(units)-1 {
		v, unit = v/1000, unit+1
	}
	return strconv.FormatFloat(v, 'f', 1, 64) + " " + units[unit]
}

func monitorBMCs(c *apiClient, l *look, q url.Values, by string, most int) error {
	var page struct{ Items []store.BMCRow }
	if _, err := c.do(http.MethodGet, "/monitoring/bmcs?"+q.Encode(), nil, &page); err != nil {
		return err
	}
	// The least margin is what is looked for.
	left := func(x store.BMCRow) *float64 {
		if x.MarginC == nil {
			return nil
		}
		return new(-*x.MarginC)
	}
	of := map[string]func(store.BMCRow) *float64{"margin": left, "inlet": func(x store.BMCRow) *float64 { return x.InletC }, "power": func(x store.BMCRow) *float64 { return x.Watts }}
	if by != "" {
		if of[by] == nil {
			return errors.New("--sort is margin, inlet or power")
		}
		mostFirst(page.Items, of[by])
	}
	list := first(page.Items, most)
	if *l.asJSON {
		return l.json(list)
	}
	part := func(ok, all int64) string {
		if all == 0 {
			return ""
		}
		return fmt.Sprintf("%d of %d", ok, all)
	}
	rows := make([][]string, 0, len(list))
	for _, x := range list {
		if !x.Answers {
			rows = append(rows, []string{x.Name, x.Rack, "no answer", "", "", "", "", "", x.Firmware})
			continue
		}
		num := func(v *float64, unit string) string {
			if v == nil {
				return ""
			}
			return strconv.FormatFloat(*v, 'f', 0, 64) + " " + unit
		}
		heat := ""
		if x.MarginC != nil && x.SensorC != nil {
			heat = fmt.Sprintf("%s %.0f C, %.0f to its limit", x.Sensor, *x.SensorC, *x.MarginC)
		}
		rows = append(rows, []string{x.Name, x.Rack, strings.TrimSpace(x.Power + " " + x.Health), num(x.Watts, "W"), num(x.InletC, "C"), part(x.PSUsOK, x.PSUs), part(x.FansOK, x.Fans), heat, x.Firmware})
	}
	return l.table([]string{"NAME", "RACK", "STATE", "POWER", "INLET", "SUPPLIES", "FANS", "NEAREST TO A LIMIT", "FIRMWARE"}, rows)
}

// eventsCmd lists what the logs of devices tell, the newest first.
func eventsCmd(args []string, stdout, stderr io.Writer) error {
	l := newLook("events", stdout, stderr)
	source := l.String("source", "", "only of one side: bmc for the logs of BMCs, os for what operating systems tell")
	kind := l.String("kind", "", "only of one kind, such as memory, power, storage, gpu or boot")
	bad := l.Bool("bad", false, "only warnings and critical entries")
	room := l.String("room", "", "only of the machines of this room, by name or SITE/ROOM")
	since := l.String("since", "", "only since then: 7d, 12h or 2026-12-01 (without it, everything of a device that is named, and the last 30 days of all others)")
	text := l.String("text", "", "only entries with this text")
	limit := l.Int("limit", 100, "at most so many entries, up to 1000")
	names, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(names) > 1 {
		return errors.New("name one device, or none for all of them")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q := url.Values{"limit": {strconv.Itoa(*limit)}}
	for k, v := range map[string]string{"source": *source, "kind": *kind, "q": *text} {
		if v != "" {
			q.Set(k, v)
		}
	}
	if *bad {
		q.Set("bad", "true")
	}
	if len(names) == 1 {
		id, err := findDevice(c, names[0])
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
	if *since != "" {
		t, err := sinceTime(*since, time.Now())
		if err != nil {
			return err
		}
		q.Set("from", strconv.FormatInt(t.UnixMilli(), 10))
	}
	var page struct{ Items []model.DeviceEvent }
	if _, err := c.do(http.MethodGet, "/device-events?"+q.Encode(), nil, &page); err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(page.Items)
	}
	rows := make([][]string, 0, len(page.Items))
	for _, e := range page.Items {
		what := e.Message
		if what == "" {
			what = map[string]string{"on": "turned on", "off": "turned off", "boot": "started"}[e.Kind]
			if what == "" && e.Private {
				what = "(for operators)"
			}
		}
		rows = append(rows, []string{e.At.Time().Local().Format("2006-01-02 15:04:05"), e.DeviceName, e.Source, e.Level, e.Kind, e.Part, what})
	}
	if err := l.table([]string{"TIME", "DEVICE", "LOG", "LEVEL", "KIND", "PART", "WHAT"}, rows); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "%d entries\n", len(rows))
	return nil
}
