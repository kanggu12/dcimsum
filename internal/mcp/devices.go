package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// deviceTools look at devices and change their records.
func deviceTools() []*tool {
	return []*tool{
		define("list_devices", "List devices",
			"Lists devices with their place, addresses, model, health, open issues and last readings, filtered and sorted. Fields that are empty are left out.",
			reads, viewer, listDevices),
		define("get_device", "Get a device",
			"Shows one device whole: its record, health and open issues, the drift (where the record and what collection saw disagree), the last collection each way, and the facts asked for. Without facts, says which there are. With answer, gives the text that the device answered instead, for a report to others.",
			reads, viewer, getDevice),
		define("compare_devices", "Compare devices",
			"Two to eight devices beside each other: the lines of their records and of what collection saw in which they are not alike, with what is not like the others marked. Parts are held against each other by their place, such as the slot of a memory module. Serials, addresses and readings that move all the time never count as a difference.",
			reads, viewer, compareDevices),
		define("get_metrics", "Readings over time",
			"Readings over time of a device (CPU, memory, disks, network, GPUs, power, temperatures, fans; what a UPS and a cooling unit say), or the power and the hottest inlet of a rack, a room or everything, or of each device of a rack. Without metrics, a device's answer has the last, average, lowest and highest of each; with them, the points too.",
			reads, viewer, getMetrics),
		define("get_timeline", "How a device answered",
			"How a device answered over time by each way it is read (SSH, its BMC, SNMP): how much of the time, and the times it failed, failed now and then, or was off; with the issues it had in that time.",
			reads, viewer, getTimeline),
		define("get_forecast", "When its disks are full",
			"When the file systems of a device are full, filling up as they did over the last seven days, the first in front. One that goes up and down, or was read for less than two days, has no day.",
			reads, viewer, getForecast),
		define("get_serial_log", "What its serial port printed",
			"The last lines that a device's serial port printed, with their times, or with words to look for the lines that have them: how a machine that went down said why. It is kept only of devices with serial_log set, and read by whoever may open consoles.",
			reads, operator, getSerialLog),
		define("add_devices", "Add devices",
			"Adds devices to the record, all of them or none. With a model that others are recorded with, the height, depth and kind left out are theirs.",
			0, operator, addDevices),
		define("update_devices", "Change devices",
			"Changes the record of devices; what is left out stays. Status, role, team, access paths, collection and tags can be changed on many at once, the rest on one device at a time. An empty text takes a value away.",
			repeats, operator, updateDevices),
		define("move_devices", "Move devices",
			"Moves devices to other units, to another rack or out of their racks in the record, all of them or none.",
			repeats, operator, moveDevices),
		define("delete_devices", "Delete devices",
			"Deletes devices from the record with their history, all of them or none.",
			destroys, operator, deleteDevices),
	}
}

type listDevicesInput struct {
	Query       string   `json:"query,omitempty" maxLength:"200" doc:"Text in the name, addresses, serials, tags, description, hostname or a MAC address."`
	Status      []string `json:"status,omitempty" enum:"active,planned,staged,offline,decommissioning,failed"`
	Kind        []string `json:"kind,omitempty" enum:"server,switch,storage,pdu,patch_panel,ups,cooling,sensor,other"`
	Role        string   `json:"role,omitempty" doc:"Role, by name or id."`
	Team        string   `json:"team,omitempty" doc:"Team, by name or id: its own devices, and those in its racks that are of no other."`
	Room        string   `json:"room,omitempty" doc:"Room, by name, SITE/ROOM or id."`
	Rack        string   `json:"rack,omitempty" doc:"Rack, by name, ROOM/RACK or id."`
	Tag         string   `json:"tag,omitempty"`
	Health      string   `json:"health,omitempty" enum:"ok,warning,critical,unknown"`
	Issue       string   `json:"issue,omitempty" doc:"Only devices with an open issue of this code, as in list_issues."`
	Power       string   `json:"power,omitempty" enum:"on,off,unknown"`
	Cluster     string   `json:"cluster,omitempty" doc:"Only nodes of this cluster, by name or id."`
	Node        string   `json:"node,omitempty" enum:"down,firing,drained,unknown,ready,none" doc:"Only devices that a cluster says are in this state; none is those that are no node of any."`
	Drift       bool     `json:"drift,omitempty" doc:"Only devices whose record disagrees with what collection saw."`
	Failing     bool     `json:"failing,omitempty" doc:"Only devices whose last collection failed."`
	Never       bool     `json:"never_collected,omitempty" doc:"Only devices set to be collected that never were, of those that have a way to be read."`
	Unconfirmed bool     `json:"unconfirmed,omitempty" doc:"Only devices that wait for an admin to confirm how they are reached."`
	AccessPath  string   `json:"access_path,omitempty" doc:"Only devices that are reached on this access path, they or their BMCs, by its name or id. That takes the operator role, as the paths do."`
	Gateway     string   `json:"gateway,omitempty" doc:"Only devices that are reached through this gateway, they or their BMCs, by its name or id."`
	Unplaced    bool     `json:"unplaced,omitempty" doc:"Only devices in no rack."`
	Sort        string   `json:"sort,omitempty" doc:"name, status, kind, rack, team, host_ip, updated_at, warranty, support, cpu, memory, disk, gpu, power, inlet, health, cluster or seen, or a custom field as field.cost_center; with - in front for the other way, as -power."`
	LifeFilter
	FieldFilter
	Pages
}

func listDevices(ctx context.Context, c *call, in *listDevicesInput) (any, error) {
	q := query("q", in.Query, "status", strings.Join(in.Status, ","), "kind", strings.Join(in.Kind, ","), "tag", in.Tag, "health", in.Health,
		"issue", in.Issue, "node", in.Node, "power", in.Power, "drift", yes(in.Drift), "failing", yes(in.Failing), "never", yes(in.Never),
		"unconfirmed", yes(in.Unconfirmed), "unplaced", yes(in.Unplaced), "sort", in.Sort, "limit", num(in.size()), "offset", num(in.Offset),
		"warranty_within", num(int64(in.WarrantyWithin)), "warranty_month", in.WarrantyMonth, "warranty_ended", yes(in.WarrantyEnded), "support_ended", yes(in.SupportEnded))
	for _, f := range in.Field {
		q.Add("field", f)
	}
	if in.Role != "" {
		r, err := c.role(ctx, "role", in.Role)
		if err != nil {
			return nil, err
		}
		q.Set("role", num(r.ID))
	}
	if of, err := c.teamID(ctx, in.Team); err != nil {
		return nil, err
	} else if of > 0 {
		q.Set("team", num(of))
	}
	if cluster, err := c.cluster(ctx, in.Cluster); err != nil {
		return nil, err
	} else if cluster > 0 {
		q.Set("cluster", num(cluster))
	}
	if in.AccessPath != "" {
		p, err := c.path(ctx, "access_path", in.AccessPath)
		if err != nil {
			return nil, err
		}
		q.Set("access_path", num(p.ID))
	}
	if in.Gateway != "" {
		g, err := c.gateway(ctx, "gateway", in.Gateway)
		if err != nil {
			return nil, err
		}
		q.Set("gateway", num(g.ID))
	}
	at := Scope{Rack: in.Rack, Room: in.Room}
	_, rack, room, err := at.ids(ctx, c)
	if err != nil {
		return nil, err
	}
	for name, id := range map[string]int64{"rack": rack, "room": room} {
		if id > 0 {
			q.Set(name, num(id))
		}
	}
	var page paged[device]
	if err := c.get(ctx, "/devices", q, &page); err != nil {
		return nil, err
	}
	return &list{total: page.Total, rows: rows(deviceRows(page.Items)), offset: in.Offset, narrow: "limit, query and the other filters"}, nil
}

type getDeviceInput struct {
	Device string   `json:"device" doc:"The device, by name or id."`
	Facts  []string `json:"facts,omitempty" doc:"What collection saw: kinds of facts (system, cpu, memory, storage, network, gpu, infiniband, software, bmc, power, cooling), keys such as storage.filesystems, or all."`
	Answer bool     `json:"answer,omitempty" doc:"In the place of all that, what the device answered when it was last read, word for word, and what was read of it, as a text for a report to others: names, addresses, serial numbers and secrets are replaced. That takes the operator role."`
	Hide   []string `json:"hide,omitempty" maxItems:"200" doc:"With answer, more words to replace."`
}

// answerRoom is how much of what a device answered is shown, in bytes: the log of a BMC has megabytes.
const answerRoom = 50_000

// getAnswer gives the text of what a device answered, with what is private in it replaced.
func getAnswer(ctx context.Context, c *call, d *device, hide []string) (any, error) {
	var f struct {
		Name     string `json:"file"`
		Replaced []struct {
			Kind   string `json:"kind"`
			Values int    `json:"values"`
			Places int    `json:"places"`
		} `json:"replaced"`
		Text string `json:"text"`
		Note string `json:"note,omitempty"`
	}
	var got struct {
		Name   string          `json:"name"`
		Text   string          `json:"text"`
		Counts json.RawMessage `json:"counts"`
	}
	q := query("format", "json")
	for _, h := range hide {
		q.Add("hide", h)
	}
	if err := c.get(ctx, byID("/devices", d.ID, "/answer"), q, &got); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(got.Counts, &f.Replaced); err != nil {
		return nil, err
	}
	f.Name, f.Text = got.Name, got.Text
	if len(f.Text) > answerRoom {
		// At the end of a line, so that no letter is cut in two.
		f.Text = f.Text[:strings.LastIndexByte(f.Text[:answerRoom], '\n')+1]
		f.Note = "Only the first " + strconv.Itoa(len(f.Text)) + " of " + strconv.Itoa(len(got.Text)) + " bytes are shown. The Raw output tab of the device's page and `dcimsum devices answer NAME` give all of it."
	}
	return f, nil
}

// fact is one thing collection saw.
type fact struct {
	Key        string          `json:"key"`
	Source     string          `json:"source"`
	ObservedAt string          `json:"observed_at"`
	Value      json.RawMessage `json:"value"`
}

// factRoom is how much of one fact is shown, in bytes, when it was not asked for by its key: a
// table of processes is as long as all else together.
const factRoom = 4_000

func getDevice(ctx context.Context, c *call, in *getDeviceInput) (any, error) {
	d, err := c.device(ctx, "device", in.Device)
	if err != nil {
		return nil, err
	}
	if in.Answer {
		return getAnswer(ctx, c, d, in.Hide)
	}
	var record json.RawMessage
	if err := c.get(ctx, byID("/devices", d.ID), nil, &record); err != nil {
		return nil, err
	}
	var seen struct {
		Facts   []fact `json:"facts"`
		Missing []struct {
			Key    string `json:"key"`
			Reason string `json:"reason"`
		} `json:"missing"`
		Neighbors []json.RawMessage `json:"neighbors"`
		Drift     []drift           `json:"drift"`
	}
	if err := c.get(ctx, byID("/devices", d.ID, "/facts"), nil, &seen); err != nil {
		return nil, err
	}
	var runs paged[run]
	if err := c.get(ctx, byID("/devices", d.ID, "/runs"), query("last", "true"), &runs); err != nil {
		return nil, err
	}
	var kinds paged[struct {
		Key   string `json:"key"`
		Group string `json:"group"`
	}]
	if err := c.get(ctx, "/facts", nil, &kinds); err != nil {
		return nil, err
	}
	group := map[string]string{}
	for _, k := range kinds.Items {
		group[k.Key] = k.Group
	}
	out := struct {
		Device    json.RawMessage   `json:"device"`
		Drift     []driftRow        `json:"drift"`
		Collected []runRow          `json:"last_collection"`
		Facts     map[string]any    `json:"facts,omitempty"`
		Missing   map[string]string `json:"facts_missing,omitempty"`
		Neighbors []json.RawMessage `json:"lldp_neighbors,omitempty"`
		FactKinds map[string]int    `json:"fact_kinds,omitempty"`
		Note      string            `json:"note,omitempty"`
	}{Device: record, Drift: driftRows(seen.Drift), Collected: runRows(runs.Items)}
	if len(in.Facts) == 0 {
		out.FactKinds = map[string]int{}
		for _, f := range seen.Facts {
			out.FactKinds[group[f.Key]]++
		}
		return out, nil
	}
	asked := func(key string) bool {
		return slices.Contains(in.Facts, key) || slices.Contains(in.Facts, group[key]) || slices.Contains(in.Facts, "all")
	}
	out.Facts, out.Missing = map[string]any{}, map[string]string{}
	var short []string
	for _, f := range seen.Facts {
		if !asked(f.Key) {
			continue
		}
		out.Facts[f.Key] = f.Value
		if len(f.Value) > factRoom && !slices.Contains(in.Facts, f.Key) {
			if part := firstRows(f.Value, factRoom); part != nil {
				out.Facts[f.Key] = part
				short = append(short, f.Key)
			}
		}
	}
	for _, m := range seen.Missing {
		if asked(m.Key) {
			out.Missing[m.Key] = m.Reason
		}
	}
	if slices.Contains(in.Facts, "network") || slices.Contains(in.Facts, "all") || slices.Contains(in.Facts, "lldp.neighbors") {
		out.Neighbors = seen.Neighbors
	}
	if len(out.Facts) == 0 && len(out.Missing) == 0 {
		out.Note = "Collection has none of these facts of this device. It has " + and(slices.Sorted(maps.Keys(countKinds(seen.Facts, group)))) + "."
	}
	if len(short) > 0 {
		out.Note = "Only the first rows are shown of " + and(short) + ". Named by its key in facts, a fact is shown whole."
	}
	return out, nil
}

type compareInput struct {
	Devices []string `json:"devices" minItems:"2" maxItems:"8" doc:"The devices, by name or id. With no value that most have, the others are held against the first."`
	Facts   []string `json:"facts,omitempty" doc:"Only these kinds (record, system, cpu, memory, storage, network, gpu, infiniband, software, bmc, power, cooling) or keys such as memory.dimms."`
	All     bool     `json:"all,omitempty" doc:"The lines in which they are alike too, and what every machine has of its own."`
}

// comparedRow is a line of a comparison in an answer.
type comparedRow struct {
	Key  string `json:"key"`
	Part string `json:"part"`
	// Differs is told with all lines; without them every one does.
	Differs *bool                      `json:"differs"`
	Values  map[string]json.RawMessage `json:"values"`
	// Odd are the devices that are not like the others, and in which columns where the part is
	// there on most.
	Odd map[string]any `json:"odd"`
	// Unknown are those of which it could not be read, with why.
	Unknown map[string]string `json:"unknown"`
}

func compareDevices(ctx context.Context, c *call, in *compareInput) (any, error) {
	devs, err := c.devices(ctx, "devices", in.Devices)
	if err != nil {
		return nil, err
	}
	if len(devs) < 2 {
		return nil, wrong("devices", "That is one device. Name two to eight.")
	}
	ids := make([]string, len(devs))
	for i, d := range devs {
		ids[i] = num(d.ID)
	}
	var got struct {
		Devices   []device `json:"devices"`
		Same      int      `json:"same"`
		Different int      `json:"different"`
		Rows      []struct {
			Group   string `json:"group"`
			Key     string `json:"key"`
			Part    string `json:"part"`
			Differs bool   `json:"differs"`
			Cells   []struct {
				Value json.RawMessage `json:"value"`
				Odd   bool            `json:"odd"`
				OddIn []string        `json:"odd_in"`
				Why   string          `json:"why"`
			} `json:"cells"`
		} `json:"rows"`
	}
	if err := c.get(ctx, "/devices/compare", query("ids", strings.Join(ids, ","), "differing", yes(!in.All)), &got); err != nil {
		return nil, err
	}
	lines := []comparedRow{}
	for _, r := range got.Rows {
		if len(in.Facts) > 0 && !slices.Contains(in.Facts, r.Group) && !slices.Contains(in.Facts, r.Key) {
			continue
		}
		line := comparedRow{Key: r.Key, Part: r.Part, Values: map[string]json.RawMessage{}, Odd: map[string]any{}, Unknown: map[string]string{}}
		if in.All {
			line.Differs = &r.Differs
		}
		for i, cell := range r.Cells {
			name := got.Devices[i].Name
			switch cell.Why {
			case "":
				line.Values[name] = cell.Value
			case "none":
				line.Values[name] = json.RawMessage(`"none"`)
			default:
				line.Unknown[name] = cell.Why
			}
			if cell.Odd {
				line.Odd[name] = true
				if len(cell.OddIn) > 0 {
					line.Odd[name] = cell.OddIn
				}
			}
		}
		lines = append(lines, line)
	}
	return &list{head: []any{"different", got.Different, "same", got.Same}, total: int64(len(lines)), rows: rows(lines), narrow: "facts"}, nil
}

// countKinds counts facts by their kind.
func countKinds(facts []fact, group map[string]string) map[string]int {
	out := map[string]int{}
	for _, f := range facts {
		out[group[f.Key]]++
	}
	return out
}

// firstRows is as many of the first rows of a table as fit in size bytes; nil when it is no list.
func firstRows(raw json.RawMessage, size int) []json.RawMessage {
	var all []json.RawMessage
	if json.Unmarshal(raw, &all) != nil {
		return nil
	}
	n, used := 0, 0
	for n < len(all) && used+len(all[n]) <= size {
		used += len(all[n])
		n++
	}
	return all[:max(n, min(1, len(all)))]
}

// run is one collection from a device.
type run struct {
	DeviceName  string  `json:"device_name"`
	Source      string  `json:"source"`
	Scope       string  `json:"scope"`
	Outcome     *string `json:"outcome"`
	StartedAt   string  `json:"started_at"`
	FinishedAt  string  `json:"finished_at"`
	ErrorClass  string  `json:"error_class"`
	ErrorDetail string  `json:"error_detail"`
}

// runRow is a collection in an answer.
type runRow struct {
	Device     string  `json:"device"`
	Source     string  `json:"source"`
	Scope      string  `json:"scope"`
	Outcome    *string `json:"outcome"`
	StartedAt  string  `json:"started_at"`
	Error      string  `json:"error"`
	ErrorClass string  `json:"error_class"`
}

func runRows(runs []run) []runRow {
	out := make([]runRow, len(runs))
	for i, r := range runs {
		out[i] = runRow{r.DeviceName, r.Source, r.Scope, r.Outcome, r.StartedAt, r.ErrorDetail, r.ErrorClass}
	}
	return out
}

type metricsInput struct {
	Scope
	Metrics []string `json:"metrics,omitempty" maxItems:"30" doc:"For a device: cpu.busy, cpu.iowait, load.1m, memory.used, memory.swap, filesystem.used, net.rx, net.tx, net.errors, net.drops, disk.read, disk.write, gpu.busy, gpu.memory, gpu.temp, gpu.power, gpu.clock, gpu.limit (what holds the clock down), power.draw, outlet.power (each outlet of a PDU), temp.inlet, temp.cpu, temp.sensor, fan.speed, fan.duty; of a UPS ups.charge, ups.runtime, ups.battery, ups.load, ups.output, ups.input; of a cooling unit cooling.supply, cooling.return, cooling.inlet, cooling.fan, cooling.output."`
	Each    string   `json:"each_device,omitempty" enum:"inlet,power" doc:"With a rack: this of each of its devices, instead of the rack as one."`
	Span
	Points int `json:"points,omitempty" minimum:"1" maximum:"500" default:"48" doc:"How many points a line has at most; the readings between are averaged."`
}

func getMetrics(ctx context.Context, c *call, in *metricsInput) (any, error) {
	device, rack, room, err := in.ids(ctx, c)
	if err != nil {
		return nil, err
	}
	if device > 0 && rack+room > 0 {
		return nil, wrong("device", "Give a device, a rack or a room, not two of them.")
	}
	if in.Each != "" && rack == 0 {
		return nil, wrong("each_device", "Name the rack whose devices it is of.")
	}
	if device == 0 && len(in.Metrics) > 0 {
		return nil, wrong("metrics", "The metrics are a device's. A rack, a room or everything has its power and its hottest inlet.")
	}
	if in.Points == 0 {
		in.Points = 48
	}
	q := url.Values{}
	if err := in.into(q); err != nil {
		return nil, err
	}
	// A line of the answer. The first point covers the step from "from" on.
	type line struct {
		Metric string   `json:"metric"`
		Part   string   `json:"part"`
		Unit   string   `json:"unit"`
		Last   *float64 `json:"last"`
		Avg    *float64 `json:"avg"`
		Min    *float64 `json:"min"`
		Max    *float64 `json:"max"`
		// Count is how many there were in all, of what is counted, and States the words of a state,
		// whose numbers are places in them.
		Count  *float64   `json:"count,omitempty"`
		States []string   `json:"states,omitempty"`
		Points []*float64 `json:"points"`
	}
	type span struct {
		From  string `json:"from"`
		To    string `json:"to"`
		Step  int64  `json:"step"`
		Count int    `json:"count"`
	}
	answer := func(s span, lines []line, joined int) any {
		l := &list{total: int64(len(lines)), rows: rows(lines), narrow: "metrics, hours and points"}
		l.head = []any{"from", s.From, "to", s.To}
		if joined > 0 {
			l.head = append(l.head, "step_seconds", s.Step/1000*int64(joined))
		}
		return l
	}
	if in.Each != "" {
		q.Set("measure", in.Each)
		var g struct {
			span
			Devices []struct {
				Name   string     `json:"name"`
				Values []*float64 `json:"values"`
				Last   *float64   `json:"last"`
			} `json:"devices"`
		}
		if err := c.get(ctx, byID("/racks", rack, "/graph"), q, &g); err != nil {
			return nil, err
		}
		joined := (max(g.Count, 1) + in.Points - 1) / in.Points
		metric, unit := "temp.inlet", "celsius"
		if in.Each == "power" {
			metric, unit = "power.draw", "watts"
		}
		lines := []line{}
		for _, d := range g.Devices {
			s := summary(d.Values, d.Values, d.Values)
			lines = append(lines, line{Metric: metric, Part: d.Name, Unit: unit, Last: rounded(d.Last), Avg: s[0], Min: s[1], Max: s[2], Points: joinPoints(d.Values, joined)})
		}
		return answer(g.span, lines, joined), nil
	}
	if device == 0 {
		for name, id := range map[string]int64{"rack": rack, "room": room} {
			if id > 0 {
				q.Set(name, num(id))
			}
		}
		var g struct {
			span
			Watts   []*float64 `json:"watts"`
			Peak    []*float64 `json:"peak"`
			Metered []int      `json:"metered"`
			InletC  []*float64 `json:"inlet_c"`
		}
		if err := c.get(ctx, "/graph", q, &g); err != nil {
			return nil, err
		}
		// The highest is that of one moment where it is known, and not of an hour's average.
		power, inlet := summary(g.Watts, g.Watts, slices.Concat(g.Watts, g.Peak)), summary(g.InletC, g.InletC, g.InletC)
		joined := (max(g.Count, 1) + in.Points - 1) / in.Points
		return answer(g.span, []line{
			{Metric: "power.draw", Unit: "watts", Last: last(g.Watts), Avg: power[0], Min: power[1], Max: power[2], Points: joinPoints(g.Watts, joined)},
			{Metric: "temp.inlet", Unit: "celsius", Last: last(g.InletC), Avg: inlet[0], Min: inlet[1], Max: inlet[2], Points: joinPoints(g.InletC, joined)},
		}, joined), nil
	}
	if len(in.Metrics) > 0 {
		q.Set("metric", strings.Join(in.Metrics, ","))
	}
	var g struct {
		span
		Lines []struct {
			Metric string     `json:"metric"`
			Label  string     `json:"label"`
			Last   *float64   `json:"last"`
			Avg    []*float64 `json:"avg"`
			Min    []*float64 `json:"min"`
			Max    []*float64 `json:"max"`
			Sum    []*float64 `json:"sum"`
		} `json:"lines"`
	}
	if err := c.get(ctx, byID("/devices", device, "/graph"), q, &g); err != nil {
		return nil, err
	}
	var known struct {
		Items []struct {
			Key    string   `json:"key"`
			Unit   string   `json:"unit"`
			States []string `json:"states"`
		} `json:"items"`
	}
	if err := c.get(ctx, "/metrics", nil, &known); err != nil {
		return nil, err
	}
	unit, states := map[string]string{}, map[string][]string{}
	for _, m := range known.Items {
		unit[m.Key], states[m.Key] = m.Unit, m.States
	}
	joined := 0
	if len(in.Metrics) > 0 {
		joined = (max(g.Count, 1) + in.Points - 1) / in.Points
	}
	lines := []line{}
	for _, l := range g.Lines {
		s := summary(l.Avg, l.Min, l.Max)
		n := line{Metric: l.Metric, Part: l.Label, Unit: unit[l.Metric], Last: rounded(l.Last), Avg: s[0], Min: s[1], Max: s[2], States: states[l.Metric]}
		points := l.Avg
		switch {
		case l.Sum != nil:
			// An average of counts says nothing: how many there were does.
			n.Last, n.Avg, n.Min, n.Max, n.Count = nil, nil, nil, summary(nil, nil, l.Sum)[2], new(float64)
			for _, v := range l.Sum {
				if v != nil {
					*n.Count += *v
				}
			}
			points = nil
			if joined > 0 {
				for part := range slices.Chunk(l.Sum, max(joined, 1)) {
					sum := 0.0
					for _, v := range part {
						if v != nil {
							sum += *v
						}
					}
					n.Points = append(n.Points, &sum)
				}
			}
		case n.States != nil:
			// The worst of a time is what it was, and halfway between two states is neither.
			n.Avg, points = nil, nil
			if joined > 0 {
				for part := range slices.Chunk(l.Max, max(joined, 1)) {
					n.Points = append(n.Points, summary(nil, nil, part)[2])
				}
			}
		}
		if joined > 0 && points != nil {
			n.Points = joinPoints(points, joined)
		}
		lines = append(lines, n)
	}
	return answer(g.span, lines, joined), nil
}

// last is the newest reading there is.
func last(v []*float64) *float64 {
	for _, x := range slices.Backward(v) {
		if x != nil {
			return rounded(x)
		}
	}
	return nil
}

// summary is the average, the lowest and the highest of a line; nil for one without a reading.
func summary(avg, low, high []*float64) [3]*float64 {
	var out [3]*float64
	sum, n := 0.0, 0
	for _, x := range avg {
		if x != nil {
			sum, n = sum+*x, n+1
		}
	}
	if n > 0 {
		mean := sum / float64(n)
		out[0] = rounded(&mean)
	}
	for _, x := range low {
		if x != nil && (out[1] == nil || *x < *out[1]) {
			out[1] = x
		}
	}
	for _, x := range high {
		if x != nil && (out[2] == nil || *x > *out[2]) {
			out[2] = x
		}
	}
	out[1], out[2] = rounded(out[1]), rounded(out[2])
	return out
}

// joinPoints averages every n points into one. A gap stays a gap.
func joinPoints(v []*float64, n int) []*float64 {
	out := []*float64{}
	for part := range slices.Chunk(v, max(n, 1)) {
		out = append(out, summary(part, nil, nil)[0])
	}
	return out
}

// DeviceFields are the fields of a device's record that a tool can give. The same are taken for a
// new device and for a change; a pointer tells what was left out from what was emptied.
type DeviceFields struct {
	Status       *string  `json:"status,omitempty" enum:"active,planned,staged,offline,decommissioning,failed" doc:"active when left out on a new device."`
	Role         *string  `json:"role,omitempty" doc:"Role, by name or id."`
	Team         *string  `json:"team,omitempty" doc:"The team it is of, by name or id, where that is not the one its rack is of."`
	HostIP       *string  `json:"host_ip,omitempty" doc:"The address its operating system is reached at over SSH."`
	SSHPort      *int64   `json:"ssh_port,omitempty" minimum:"1" maximum:"65535"`
	AccessPath   *string  `json:"access_path,omitempty" doc:"The gateway and the hosts to go through to host_ip, by the path's name or id."`
	BMCPath      *string  `json:"bmc_access_path,omitempty" doc:"The way to its BMC, by the path's name or id. It has one of its own, also where that is the same."`
	BMCAddress   *string  `json:"bmc_address,omitempty" doc:"The BMC's address: an IP or a name, with :port for an unusual one."`
	BMCProtocol  *string  `json:"bmc_protocol,omitempty" enum:"auto,redfish,ipmi,none"`
	BMCSSHPort   *int64   `json:"bmc_ssh_port,omitempty" minimum:"0" maximum:"65535" doc:"The port of the BMC's command line over SSH; 0 for the usual one."`
	SNMPEnabled  *bool    `json:"snmp_enabled,omitempty" doc:"Read it over SNMP, as switches and PDUs are."`
	SNMPAddress  *string  `json:"snmp_address,omitempty" doc:"Where it answers SNMP when that is not host_ip."`
	Hostname     *string  `json:"hostname,omitempty"`
	Manufacturer *string  `json:"manufacturer,omitempty"`
	Model        *string  `json:"model,omitempty"`
	Serial       *string  `json:"serial,omitempty"`
	AssetTag     *string  `json:"asset_tag,omitempty"`
	Description  *string  `json:"description,omitempty"`
	HeightU      *int64   `json:"height_u,omitempty" minimum:"0" maximum:"100" doc:"How many units it is high; 0 for a PDU along the side."`
	FullDepth    *bool    `json:"full_depth,omitempty" doc:"Whether it takes its units on both faces of the rack."`
	StandSide    *string  `json:"stand_side,omitempty" enum:"auto,left,right" doc:"For a device of no height: the side of the rack it stands along, seen from the rear; auto goes by its name."`
	WeightKG     *float64 `json:"weight_kg,omitempty" minimum:"0" doc:"What it weighs, in kilograms; 0 for none on record."`
	Collect      *bool    `json:"collect_enabled,omitempty" doc:"Whether it is collected from on the schedule."`
	SerialLog    *bool    `json:"serial_log,omitempty" doc:"Keep what its serial port prints. The BMC then has the port in use for every other program."`
	PDUVolts     *int64   `json:"pdu_volts,omitempty" minimum:"1" doc:"For a PDU."`
	PDUAmps      *int64   `json:"pdu_amps,omitempty" minimum:"1" doc:"For a PDU."`
	PDUPhases    *int64   `json:"pdu_phases,omitempty" enum:"1,3" doc:"For a PDU."`
	PDUOutlets   *int64   `json:"pdu_outlets,omitempty" minimum:"1" doc:"For a PDU."`
	PowerInlets  *int64   `json:"power_inlets,omitempty" minimum:"0" maximum:"32" doc:"How many power supplies with a cable of their own it has; 0 for none on record."`
	PanelPorts   *int64   `json:"panel_ports,omitempty" minimum:"0" maximum:"512" doc:"For a patch panel: how many of its front ports are wired to the rear port of the same number, F1 to R1; 0 for none on record."`
	// When it was bought, its warranty and its support contract (life.go).
	LifeFields
	Fields model.FieldValues `json:"fields,omitempty" doc:"Values of the custom fields, by the keys of list_fields: text, a number, true or false, a day as 2027-03-31, or one of the field's choices. null takes a value away, and those left out stay."`
}

// put writes the fields given into a record as the API has it. Finding the role and the access
// path by name takes the API, so it can fail; where is what stands before a field's name there.
func (f *DeviceFields) put(ctx context.Context, c *call, record map[string]any, where string) error {
	for name, v := range map[string]*string{
		"status": f.Status, "bmc_protocol": f.BMCProtocol, "stand_side": f.StandSide, "recorded_hostname": f.Hostname, "recorded_manufacturer": f.Manufacturer,
		"recorded_model": f.Model, "recorded_serial": f.Serial, "asset_tag": f.AssetTag, "description": f.Description,
	} {
		if v != nil {
			record[name] = *v
		}
	}
	// For these an empty text is none, which the API writes as null.
	for name, v := range map[string]*string{"host_ip": f.HostIP, "bmc_address": f.BMCAddress, "snmp_address": f.SNMPAddress} {
		if v != nil {
			record[name] = *v
			if strings.TrimSpace(*v) == "" {
				record[name] = nil
			}
		}
	}
	for name, v := range map[string]*int64{
		"ssh_port": f.SSHPort, "height_u": f.HeightU, "pdu_volts": f.PDUVolts, "pdu_amps": f.PDUAmps, "pdu_phases": f.PDUPhases, "pdu_outlets": f.PDUOutlets,
	} {
		if v != nil {
			record[name] = *v
		}
	}
	if f.WeightKG != nil {
		record["weight_kg"] = *f.WeightKG
		if *f.WeightKG == 0 {
			record["weight_kg"] = nil
		}
	}
	if f.BMCSSHPort != nil {
		record["bmc_ssh_port"] = *f.BMCSSHPort
		if *f.BMCSSHPort == 0 {
			record["bmc_ssh_port"] = nil
		}
	}
	if f.PowerInlets != nil {
		record["power_inlets"] = *f.PowerInlets
		if *f.PowerInlets == 0 {
			record["power_inlets"] = nil
		}
	}
	if f.PanelPorts != nil {
		record["panel_ports"] = *f.PanelPorts
		if *f.PanelPorts == 0 {
			record["panel_ports"] = nil
		}
	}
	f.LifeFields.put(record, false)
	if f.Fields != nil {
		record["fields"] = f.Fields
	}
	for name, v := range map[string]*bool{"snmp_enabled": f.SNMPEnabled, "full_depth": f.FullDepth, "collect_enabled": f.Collect, "serial_log": f.SerialLog} {
		if v != nil {
			record[name] = *v
		}
	}
	for _, r := range []struct {
		name, id string
		v        *string
		find     func(context.Context, string, string) (*named, error)
	}{{"role", "role_id", f.Role, c.role}, {"team", "team_id", f.Team, c.team}, {"access_path", "access_path_id", f.AccessPath, c.path}, {"bmc_access_path", "bmc_access_path_id", f.BMCPath, c.path}} {
		if r.v == nil {
			continue
		}
		record[r.id] = nil
		if strings.TrimSpace(*r.v) != "" {
			found, err := r.find(ctx, where+r.name, *r.v)
			if err != nil {
				return err
			}
			record[r.id] = found.ID
		}
	}
	return nil
}

type newDevice struct {
	Name      string   `json:"name" minLength:"1" maxLength:"100" doc:"What people call it; no two devices have one name."`
	Kind      string   `json:"kind,omitempty" enum:"server,switch,storage,pdu,patch_panel,ups,cooling,sensor,other" doc:"server when left out and the model does not say."`
	Rack      string   `json:"rack,omitempty" doc:"Rack, by name, ROOM/RACK or id."`
	PositionU *int64   `json:"position_u,omitempty" minimum:"1" maximum:"100" doc:"The lowest unit it takes."`
	Face      string   `json:"face,omitempty" enum:"front,rear"`
	Bays      int64    `json:"bays,omitempty" minimum:"1" maximum:"24" doc:"Into how many bays side by side its units are split."`
	Bay       int64    `json:"bay,omitempty" minimum:"1" maximum:"24" doc:"Which of those bays it is in, from the left."`
	Tags      []string `json:"tags,omitempty"`
	DeviceFields
}

type addDevicesInput struct {
	Items []newDevice `json:"items" minItems:"1" maxItems:"500"`
	Force bool        `json:"force,omitempty" doc:"Place them even where they overlap another device, or where units are reserved for something else."`
	// Reservations end once their devices are there.
	Reservations []string `json:"reservations,omitempty" maxItems:"100" doc:"The reservations of units that they come for, by name or id: they end when their devices are there."`
}

func addDevices(ctx context.Context, c *call, in *addDevicesInput) (any, error) {
	items := make([]map[string]any, len(in.Items))
	models := map[string]*modelFacts{}
	var racks []rack
	for i, d := range in.Items {
		where := "items[" + strconv.Itoa(i) + "]."
		it := map[string]any{"name": d.Name, "kind": "server"}
		if d.Model != nil && *d.Model != "" {
			// What is not given is as it is known of the model: entered for it, as its devices are, or the library's.
			maker := ""
			if d.Manufacturer != nil {
				maker = *d.Manufacturer
			}
			key := maker + "\x00" + *d.Model
			m := models[key]
			if m == nil {
				m = &modelFacts{}
				if err := c.get(ctx, "/device-models/facts", query("manufacturer", maker, "model", *d.Model), m); err != nil {
					return nil, err
				}
				models[key] = m
			}
			m.fill(it, d.Bays)
		}
		if d.Kind != "" {
			it["kind"] = d.Kind
		}
		if err := d.put(ctx, c, it, where); err != nil {
			return nil, err
		}
		if d.Rack != "" {
			if racks == nil {
				var err error
				if racks, err = c.racks(ctx, nil); err != nil {
					return nil, err
				}
			}
			r, err := rackOf(where+"rack", d.Rack, racks)
			if err != nil {
				return nil, err
			}
			it["rack_id"] = r.ID
		}
		if d.PositionU != nil {
			it["position_u"] = *d.PositionU
		}
		if d.Face != "" {
			it["face"] = d.Face
		}
		if d.Bays > 0 {
			it["bays"] = d.Bays
		}
		if d.Bay > 0 {
			it["bay"] = d.Bay
		}
		if len(d.Tags) > 0 {
			it["tags"] = d.Tags
		}
		items[i] = it
	}
	var page paged[device]
	body := map[string]any{"items": items, "force": in.Force}
	if err := c.comeFor(ctx, body, in.Reservations); err != nil {
		return nil, err
	}
	if err := c.post(ctx, "/devices/batch", body, &page); err != nil {
		return nil, err
	}
	return &list{head: []any{"added", len(page.Items)}, total: -1, rows: rows(deviceRows(page.Items))}, nil
}

type updateDevicesInput struct {
	Devices []string `json:"devices" minItems:"1" maxItems:"5000" doc:"The devices, by name or id."`
	Name    *string  `json:"name,omitempty" minLength:"1" doc:"A new name, for one device."`
	Kind    *string  `json:"kind,omitempty" enum:"server,switch,storage,pdu,patch_panel,ups,cooling,sensor,other"`
	TagsAdd []string `json:"tags_add,omitempty"`
	TagsOff []string `json:"tags_remove,omitempty"`
	DeviceFields
}

// together are the fields the API changes on many devices at once, all of them or none.
var together = []string{"status", "role_id", "team_id", "access_path_id", "bmc_access_path_id", "collect_enabled", "serial_log", "snmp_enabled", "bought_on", "warranty_ends", "support_contract", "support_number", "fields"}

func updateDevices(ctx context.Context, c *call, in *updateDevicesInput) (any, error) {
	set := map[string]any{}
	if in.Name != nil {
		set["name"] = *in.Name
	}
	if in.Kind != nil {
		set["kind"] = *in.Kind
	}
	if err := in.put(ctx, c, set, ""); err != nil {
		return nil, err
	}
	if len(set) == 0 && len(in.TagsAdd) == 0 && len(in.TagsOff) == 0 {
		return nil, wrong("", "Nothing to change was given.")
	}
	devs, err := c.devices(ctx, "devices", in.Devices)
	if err != nil {
		return nil, err
	}
	var alone []string
	for name := range set {
		if !slices.Contains(together, name) {
			alone = append(alone, strings.TrimPrefix(name, "recorded_"))
		}
	}
	slices.Sort(alone)
	if len(alone) > 0 && len(devs) > 1 {
		return nil, wrong("devices", and(alone)+" can be changed on one device at a time.")
	}
	// Only a patch panel has paired ports: one that becomes another kind has none, as on the page.
	if in.Kind != nil && *in.Kind != "patch_panel" && in.PanelPorts == nil {
		set["panel_ports"] = nil
	}
	if len(alone) == 0 {
		// The bulk edit has 0 for none, where the record has null.
		for _, name := range []string{"role_id", "team_id", "access_path_id", "bmc_access_path_id"} {
			if v, ok := set[name]; ok && v == nil {
				set[name] = 0
			}
		}
		// And an empty text for a day, where the record has null.
		in.LifeFields.put(set, true)
		set["tags_add"], set["tags_remove"] = in.TagsAdd, in.TagsOff
		var done struct {
			Items []struct {
				After device `json:"after"`
			} `json:"items"`
		}
		if err := c.post(ctx, "/devices/bulk", map[string]any{"items": versions(devs), "set": set}, &done); err != nil {
			return nil, err
		}
		changed := make([]device, len(done.Items))
		for i, it := range done.Items {
			changed[i] = it.After
		}
		return &list{head: []any{"changed", len(changed)}, total: -1, rows: rows(deviceRows(changed))}, nil
	}
	var after device
	delete(set, "fields")
	err = c.replace(ctx, byID("/devices", devs[0].ID), "DeviceInput", func(record map[string]any) {
		maps.Copy(record, set)
		mergedFields(record, in.Fields)
		record["tags"] = retagged(record["tags"], in.TagsAdd, in.TagsOff)
	}, &after)
	if err != nil {
		return nil, err
	}
	return &list{head: []any{"changed", 1}, total: -1, rows: rows(deviceRows([]device{after}))}, nil
}

// retagged is a record's tags with some added and some taken away.
func retagged(tags any, add, off []string) []string {
	out := []string{}
	old, _ := tags.([]any)
	for _, t := range old {
		if s, ok := t.(string); ok && !slices.Contains(off, s) {
			out = append(out, s)
		}
	}
	for _, t := range add {
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// replace changes a thing by writing it back whole from the version it was read at. The API
// replaces, so a field that is not sent goes back to its default: which fields a record has is
// read from the server's own description, or one that a newer server has would be lost.
func (c *call) replace(ctx context.Context, path, schema string, change func(record map[string]any), out any) error {
	doc, err := c.catalog.load(ctx, c)
	if err != nil {
		return err
	}
	var fields struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(doc.named(schema), &fields); err != nil {
		return err
	}
	resp, err := c.request(ctx, &Request{Method: http.MethodGet, Path: path})
	if err != nil {
		return err
	}
	var record map[string]any
	dec := json.NewDecoder(bytes.NewReader(resp.Body))
	// Numbers go back as they came.
	dec.UseNumber()
	if err := dec.Decode(&record); err != nil {
		return err
	}
	version, _ := strconv.ParseInt(plainText(record["version"]), 10, 64)
	for name := range record {
		if _, ok := fields.Properties[name]; !ok {
			delete(record, name)
		}
	}
	change(record)
	return c.send(ctx, http.MethodPut, path, nil, version, record, out)
}

// versions names devices with the version a change is made from, as the API's changes of many
// take them.
func versions(devs []device) []map[string]any {
	out := make([]map[string]any, len(devs))
	for i, d := range devs {
		out[i] = map[string]any{"id": d.ID, "version": d.Version}
	}
	return out
}

type moveDevicesInput struct {
	Items []struct {
		Device    string `json:"device" doc:"The device, by name or id."`
		Rack      string `json:"rack,omitempty" doc:"The rack it goes to, by name, ROOM/RACK or id; its own rack when left out."`
		PositionU *int64 `json:"position_u,omitempty" minimum:"1" maximum:"100" doc:"The lowest unit it takes there; left out, it is in the rack and in no unit."`
		Face      string `json:"face,omitempty" enum:"front,rear" doc:"As it is when left out."`
		Bays      int64  `json:"bays,omitempty" minimum:"1" maximum:"24" doc:"As it is when left out."`
		Bay       int64  `json:"bay,omitempty" minimum:"1" maximum:"24" doc:"As it is when left out."`
		Out       bool   `json:"out,omitempty" doc:"Take it out of its rack."`
	} `json:"items" minItems:"1" maxItems:"1000"`
	Force        bool     `json:"force,omitempty" doc:"Move them even where they overlap another device, or where units are reserved for something else."`
	Reservations []string `json:"reservations,omitempty" maxItems:"100" doc:"The reservations of units that they come for, by name or id: they end when their devices are there."`
}

func moveDevices(ctx context.Context, c *call, in *moveDevicesInput) (any, error) {
	names := make([]string, len(in.Items))
	for i, it := range in.Items {
		names[i] = it.Device
	}
	devs, err := c.devices(ctx, "items.device", names)
	if err != nil {
		return nil, err
	}
	if len(devs) != len(in.Items) {
		return nil, wrong("items", "A device is in the list twice.")
	}
	racks, err := c.racks(ctx, nil)
	if err != nil {
		return nil, err
	}
	items := versions(devs)
	for i, it := range in.Items {
		where := "items[" + strconv.Itoa(i) + "]."
		to := items[i]
		if it.Out {
			if it.Rack != "" || it.PositionU != nil {
				return nil, wrong(where+"out", "A device goes out of its rack or to a place in one, not both.")
			}
			continue
		}
		switch {
		case it.Rack != "":
			r, err := rackOf(where+"rack", it.Rack, racks)
			if err != nil {
				return nil, err
			}
			to["rack_id"] = r.ID
		case devs[i].RackID != nil:
			to["rack_id"] = *devs[i].RackID
		default:
			return nil, wrong(where+"rack", devs[i].Name+" is in no rack: say which it goes to.")
		}
		if it.PositionU != nil {
			to["position_u"] = *it.PositionU
		}
		if it.Face != "" {
			to["face"] = it.Face
		}
		if it.Bays > 0 {
			to["bays"] = it.Bays
		}
		if it.Bay > 0 {
			to["bay"] = it.Bay
		}
	}
	var page paged[device]
	body := map[string]any{"items": items, "force": in.Force}
	if err := c.comeFor(ctx, body, in.Reservations); err != nil {
		return nil, err
	}
	if err := c.post(ctx, "/devices/move", body, &page); err != nil {
		return nil, err
	}
	return &list{head: []any{"moved", len(page.Items)}, total: -1, rows: rows(deviceRows(page.Items))}, nil
}

type deleteDevicesInput struct {
	Devices    []string `json:"devices" minItems:"1" maxItems:"5000" doc:"The devices, by name or id."`
	WithCables bool     `json:"with_cables,omitempty" doc:"Delete their cables too; without it nothing is deleted when one has cables."`
}

func deleteDevices(ctx context.Context, c *call, in *deleteDevicesInput) (any, error) {
	devs, err := c.devices(ctx, "devices", in.Devices)
	if err != nil {
		return nil, err
	}
	if err := c.post(ctx, "/devices/delete", map[string]any{"items": versions(devs), "with_cables": in.WithCables}, nil); err != nil {
		return nil, err
	}
	names := make([]string, len(devs))
	for i, d := range devs {
		names[i] = d.Name
	}
	return map[string]any{"deleted": names}, nil
}
