package mcp

import (
	"context"
	"slices"
	"time"
)

// Monitored are the arguments of both lists of all machines.
type Monitored struct {
	Room   string `json:"room,omitempty" doc:"Room, by name, SITE/ROOM or id."`
	Silent bool   `json:"silent,omitempty" doc:"Only those that do not answer."`
	Pages
}

type monitorSystemsInput struct {
	Monitored
	Sort string `json:"sort,omitempty" enum:"name,cpu,memory,disk,gpu,waiting" default:"name" doc:"The most first, but for name."`
}

type monitorBMCsInput struct {
	Monitored
	Sort string `json:"sort,omitempty" enum:"name,margin,inlet,power" default:"name" doc:"margin puts those first whose sensor is nearest to its limit; the others the most first."`
}

// systemRow is a machine as its operating system says it is.
type systemRow struct {
	Name        string   `json:"name"`
	Rack        string   `json:"rack"`
	Room        string   `json:"room"`
	Answers     bool     `json:"answers"`
	BootedAt    string   `json:"booted_at"`
	CPU         *float64 `json:"cpu"`
	Memory      *float64 `json:"memory"`
	Disk        *float64 `json:"disk"`
	DiskMount   string   `json:"disk_mount"`
	GPU         *float64 `json:"gpu"`
	GPUTemp     *float64 `json:"gpu_temp"`
	StallCPU    *float64 `json:"stall_cpu"`
	StallMemory *float64 `json:"stall_memory"`
	StallIO     *float64 `json:"stall_io"`
	Rx          *float64 `json:"rx"`
	Tx          *float64 `json:"tx"`
}

// bmcRow is a machine as its BMC says it is.
type bmcRow struct {
	Name     string   `json:"name"`
	Rack     string   `json:"rack"`
	Room     string   `json:"room"`
	Answers  bool     `json:"answers"`
	Power    string   `json:"power"`
	Health   string   `json:"health"`
	Watts    *float64 `json:"watts"`
	SupplyW  *float64 `json:"supply_watts"`
	InletC   *float64 `json:"inlet_c"`
	PSUs     int64    `json:"psus"`
	PSUsOK   int64    `json:"psus_ok"`
	Fans     int64    `json:"fans"`
	FansOK   int64    `json:"fans_ok"`
	MarginC  *float64 `json:"margin_c"`
	Sensor   string   `json:"sensor"`
	SensorC  *float64 `json:"sensor_c"`
	Model    string   `json:"model"`
	Firmware string   `json:"firmware"`
	BIOS     string   `json:"bios"`
}

// mostFirst sorts by a number, the highest first and those without one last.
func mostFirst[T any](all []T, of func(T) *float64) {
	slices.SortStableFunc(all, func(a, b T) int {
		x, y := of(a), of(b)
		switch {
		case x == nil && y == nil, x != nil && y != nil && *x == *y:
			return 0
		case y == nil, x != nil && *x > *y:
			return -1
		}
		return 1
	})
}

// monitored reads one of the lists whole: it is sorted here, and has no pages of its own.
func monitored[T any](ctx context.Context, c *call, path string, in *Monitored, answers func(T) bool, by func(T) *float64) (any, error) {
	var room int64
	if in.Room != "" {
		r, err := c.room(ctx, "room", in.Room)
		if err != nil {
			return nil, err
		}
		room = r.ID
	}
	var page paged[T]
	if err := c.get(ctx, path, query("room", num(room)), &page); err != nil {
		return nil, err
	}
	all := page.Items
	silent := 0
	for _, x := range all {
		if !answers(x) {
			silent++
		}
	}
	head := []any{"machines", len(all), "silent", silent}
	if in.Silent {
		all = slices.DeleteFunc(all, answers)
	}
	if by != nil {
		mostFirst(all, by)
	}
	return &list{head: head, total: int64(len(all)), rows: rows(cutTo(&in.Pages, all)), offset: in.Offset, narrow: "limit, room and silent"}, nil
}

func monitorSystems(ctx context.Context, c *call, in *monitorSystemsInput) (any, error) {
	by := map[string]func(systemRow) *float64{
		"cpu": func(x systemRow) *float64 { return x.CPU }, "memory": func(x systemRow) *float64 { return x.Memory }, "disk": func(x systemRow) *float64 { return x.Disk }, "gpu": func(x systemRow) *float64 { return x.GPU },
		"waiting": func(x systemRow) *float64 {
			var most *float64
			for _, v := range []*float64{x.StallCPU, x.StallMemory, x.StallIO} {
				if v != nil && (most == nil || *v > *most) {
					most = v
				}
			}
			return most
		},
	}
	return monitored(ctx, c, "/monitoring/systems", &in.Monitored, func(x systemRow) bool { return x.Answers }, by[in.Sort])
}

func monitorBMCs(ctx context.Context, c *call, in *monitorBMCsInput) (any, error) {
	by := map[string]func(bmcRow) *float64{
		"margin": func(x bmcRow) *float64 {
			if x.MarginC == nil {
				return nil
			}
			return new(-*x.MarginC)
		},
		"inlet": func(x bmcRow) *float64 { return x.InletC }, "power": func(x bmcRow) *float64 { return x.Watts },
	}
	return monitored(ctx, c, "/monitoring/bmcs", &in.Monitored, func(x bmcRow) bool { return x.Answers }, by[in.Sort])
}

type listEventsInput struct {
	Scope
	Source string `json:"source,omitempty" enum:"bmc,os" doc:"bmc for the logs of BMCs, os for what operating systems tell; both when left out."`
	Kind   string `json:"kind,omitempty" enum:"memory,cpu,pcie,gpu,storage,power,temperature,fan,voltage,network,system,on,off,boot,access,other"`
	Bad    bool   `json:"bad,omitempty" doc:"Only warnings and critical entries."`
	Text   string `json:"text,omitempty" maxLength:"200" doc:"Text in the device's name, the part or the entry's words."`
	Since  string `json:"since,omitempty" doc:"Only what happened since then, as 2026-12-01T18:00:00Z, 2026-12-01, 12h or 7d. Without it, everything of a device that is named, and the last 30 days of all others."`
	Until  string `json:"until,omitempty" doc:"Only what happened up to then."`
	Before int64  `json:"before,omitempty" doc:"Go on after this entry, by its id: next.before of the last answer."`
	Limit  int    `json:"limit,omitempty" minimum:"1" maximum:"500" default:"50"`
}

// eventRow is an entry in an answer.
type eventRow struct {
	ID         int64  `json:"id"`
	DeviceName string `json:"device_name"`
	RackName   string `json:"rack_name"`
	Source     string `json:"source"`
	At         string `json:"at"`
	Kind       string `json:"kind"`
	Level      string `json:"level"`
	Part       string `json:"part"`
	Message    string `json:"message"`
}

func listEvents(ctx context.Context, c *call, in *listEventsInput) (any, error) {
	device, rack, room, err := in.ids(ctx, c)
	if err != nil {
		return nil, err
	}
	size := in.Limit
	if size == 0 {
		size = 50
	}
	q := query("source", in.Source, "kind", in.Kind, "q", in.Text, "device", num(device), "rack", num(rack), "room", num(room), "before", num(in.Before), "limit", num(size))
	if in.Bad {
		q.Set("bad", "true")
	}
	for _, t := range []struct{ field, name, text string }{{"since", "from", in.Since}, {"until", "to", in.Until}} {
		if t.text == "" {
			continue
		}
		at, err := moment(t.field, t.text, time.Now(), false)
		if err != nil {
			return nil, err
		}
		q.Set(t.name, num(at.UnixMilli()))
	}
	var page paged[eventRow]
	if err := c.get(ctx, "/device-events", q, &page); err != nil {
		return nil, err
	}
	return &list{total: -1, rows: rows(page.Items), before: func(i int) int64 { return page.Items[i].ID }, more: len(page.Items) == size, narrow: "limit, source, kind, bad, device, rack, room, since and until"}, nil
}
