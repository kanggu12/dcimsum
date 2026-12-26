package mcp

import (
	"context"
	"encoding/json"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// lookTools are the first look at an installation and the search of it.
func lookTools() []*tool {
	return []*tool{
		define("get_overview", "Overview",
			"Counts for the whole installation (devices by kind, status and health, open issues, drift, failing collection, power, space) and its sites and rooms.",
			reads, viewer, getOverview),
		define("search", "Search",
			"Looks for a text in devices (names, addresses, serials, tags, hostnames, MACs), racks, rooms, networks, reserved addresses, cables (by their label, or by a device and its port: \"leaf-a02 Ethernet5\"), power sources, panels and circuits, work orders (titles, tickets and the devices of their steps) and spare parts at once.",
			reads, viewer, search),
	}
}

func getOverview(ctx context.Context, c *call, _ *nothing) (any, error) {
	var counts json.RawMessage
	if err := c.get(ctx, "/overview", nil, &counts); err != nil {
		return nil, err
	}
	var info struct {
		Name     string `json:"name"`
		Version  string `json:"version"`
		Timezone string `json:"timezone"`
	}
	if err := c.get(ctx, "/info", nil, &info); err != nil {
		return nil, err
	}
	var rooms paged[room]
	if err := c.get(ctx, "/rooms", nil, &rooms); err != nil {
		return nil, err
	}
	return struct {
		Installation any             `json:"installation"`
		Counts       json.RawMessage `json:"counts"`
		Rooms        []roomRow       `json:"rooms"`
	}{info, counts, roomRows(rooms.Items)}, nil
}

// roomRow is a room in an answer.
type roomRow struct {
	ID          int64  `json:"id"`
	Site        string `json:"site"`
	Room        string `json:"room"`
	Racks       int64  `json:"racks"`
	Description string `json:"description"`
	WidthMM     int64  `json:"width_mm"`
	DepthMM     int64  `json:"depth_mm"`
}

func roomRows(rooms []room) []roomRow {
	out := make([]roomRow, len(rooms))
	for i, r := range rooms {
		out[i] = roomRow{r.ID, r.SiteName, r.Name, r.Racks, r.Description, r.WidthMM, r.DepthMM}
	}
	return out
}

type searchAllInput struct {
	Query string `json:"query" minLength:"1" maxLength:"200" doc:"The text to look for, in any case."`
	Limit int    `json:"limit,omitempty" minimum:"1" maximum:"50" default:"10" doc:"How many of each kind at most."`
}

func search(ctx context.Context, c *call, in *searchAllInput) (any, error) {
	if in.Limit == 0 {
		in.Limit = 10
	}
	var devs paged[device]
	if err := c.get(ctx, "/devices", query("q", in.Query, "limit", num(in.Limit)), &devs); err != nil {
		return nil, err
	}
	racks, err := c.racks(ctx, query("q", in.Query))
	if err != nil {
		return nil, err
	}
	var rooms paged[room]
	if err := c.get(ctx, "/rooms", nil, &rooms); err != nil {
		return nil, err
	}
	var nets paged[network]
	if err := c.get(ctx, "/prefixes", nil, &nets); err != nil {
		return nil, err
	}
	var held paged[reservation]
	if err := c.get(ctx, "/reservations", nil, &held); err != nil {
		return nil, err
	}
	// The rest is found by what is written on it, a few of each.
	type hit struct {
		Entity string `json:"entity,omitempty"`
		ID     int64  `json:"id"`
		Name   string `json:"name"`
		Detail string `json:"detail,omitempty"`
		Where  string `json:"where,omitempty"`
		State  string `json:"state,omitempty"`
	}
	var labelled struct {
		Items []hit    `json:"items"`
		More  []string `json:"more"`
	}
	if err := c.get(ctx, "/search", query("q", in.Query, "kind", "team,cable,power_source,power_panel,power_circuit,work_order,spare", "limit", num(in.Limit)), &labelled); err != nil {
		return nil, err
	}
	has := func(texts ...string) bool {
		return strings.Contains(strings.ToLower(strings.Join(texts, "\n")), strings.ToLower(strings.TrimSpace(in.Query)))
	}
	foundRooms := slices.DeleteFunc(rooms.Items, func(r room) bool { return !has(r.Name, r.SiteName, r.Description) })
	foundNets := slices.DeleteFunc(nets.Items, func(n network) bool { return !has(n.CIDR, n.Name, n.VLANName, n.Description) })
	var teams, others []hit
	for _, h := range labelled.Items {
		if h.Entity == "team" {
			h.Entity = ""
			teams = append(teams, h)
		} else {
			others = append(others, h)
		}
	}
	foundHeld := slices.DeleteFunc(held.Items, func(r reservation) bool { return !has(r.Address, r.Name, r.Description, r.DeviceName) })
	// Each kind with how many there are, as the lists stop at the limit.
	type found struct {
		Total int64 `json:"total"`
		Items any   `json:"items"`
	}
	out := struct {
		Devices  *found `json:"devices,omitempty"`
		Racks    *found `json:"racks,omitempty"`
		Rooms    *found `json:"rooms,omitempty"`
		Teams    []hit  `json:"teams,omitempty"`
		Networks *found `json:"networks,omitempty"`
		Reserved *found `json:"reserved_addresses,omitempty"`
		Labelled []hit  `json:"cables_power_work_and_spares,omitempty"`
		// More are the kinds of those that have others than the ones given.
		More []string `json:"more,omitempty"`
		Note string   `json:"note,omitempty"`
	}{Teams: teams, Labelled: others, More: labelled.More}
	if devs.Total > 0 {
		out.Devices = &found{devs.Total, deviceRows(devs.Items)}
	}
	if n := len(racks); n > 0 {
		out.Racks = &found{int64(n), rackRows(racks[:min(n, in.Limit)])}
	}
	if n := len(foundRooms); n > 0 {
		out.Rooms = &found{int64(n), roomRows(foundRooms[:min(n, in.Limit)])}
	}
	if n := len(foundNets); n > 0 {
		out.Networks = &found{int64(n), networkRows(foundNets[:min(n, in.Limit)])}
	}
	if n := len(foundHeld); n > 0 {
		out.Reserved = &found{int64(n), foundHeld[:min(n, in.Limit)]}
	}
	if out.Devices == nil && out.Racks == nil && out.Rooms == nil && out.Networks == nil && out.Reserved == nil && len(out.Labelled)+len(out.Teams) == 0 {
		out.Note = "Nothing has this text."
	}
	return out, nil
}

// deviceRow is a device in a list: what tells it from the others and how it is.
type deviceRow struct {
	ID         int64    `json:"id"`
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	Status     string   `json:"status"`
	Role       string   `json:"role"`
	Team       string   `json:"team,omitempty"`
	Room       string   `json:"room"`
	Rack       string   `json:"rack"`
	PositionU  *int64   `json:"position_u"`
	HeightU    int64    `json:"height_u"`
	WeightKG   *float64 `json:"weight_kg"`
	Model      string   `json:"model"`
	OS         string   `json:"os"`
	HostIP     *string  `json:"host_ip"`
	BMCAddress *string  `json:"bmc_address"`
	Tags       []string `json:"tags"`
	Health     string   `json:"health"`
	Issues     []string `json:"issues"`
	// Nodes are what the clusters say of it, as "hpc down", with the node's name where that is another.
	Nodes []string `json:"nodes"`
	// Drift is how many fields of the record disagree with what collection saw.
	Drift      int64    `json:"drift,omitempty"`
	Power      string   `json:"power"`
	PowerW     *float64 `json:"power_w"`
	CPUBusy    *float64 `json:"cpu_busy"`
	MemoryUsed *float64 `json:"memory_used"`
	InletC     *float64 `json:"inlet_c"`
	// The last day of its warranty and of its model's support, left out when none is on record.
	WarrantyEnds *string `json:"warranty_ends,omitempty"`
	SupportEnds  *string `json:"support_ends,omitempty"`

	Fields model.FieldValues `json:"fields,omitempty"`
}

func deviceRows(devs []device) []deviceRow {
	out := make([]deviceRow, len(devs))
	for i, d := range devs {
		r := deviceRow{ID: d.ID, Name: d.Name, Kind: d.Kind, Status: d.Status, Role: d.RoleName, Room: d.RoomName, Rack: d.RackName,
			PositionU: d.PositionU, HeightU: d.HeightU, WeightKG: d.WeightKG, OS: d.Observed.OS, HostIP: d.HostIP, BMCAddress: d.BMCAddress, Tags: d.Tags,
			Health: d.Health, Drift: d.DriftCount, Power: d.Observed.PowerState, PowerW: rounded(d.Observed.PowerWatts),
			CPUBusy: rounded(d.Observed.CPUBusy), MemoryUsed: rounded(d.Observed.MemoryUsed), InletC: rounded(d.Observed.InletC),
			WarrantyEnds: d.WarrantyEnds, SupportEnds: d.EndOfSupport, Fields: d.Fields}
		if d.Team != nil {
			r.Team = d.Team.Name
		}
		// What was recorded is what people call it; what was seen stands in for a gap.
		if r.Model = strings.TrimSpace(d.RecordedManufacturer + " " + d.RecordedModel); d.RecordedModel == "" {
			r.Model = strings.TrimSpace(d.Observed.Manufacturer + " " + d.Observed.Model)
		}
		for _, is := range d.Issues {
			if !is.Acked {
				r.Issues = append(r.Issues, strings.TrimSpace(is.Level+" "+is.Code+" "+is.Subject))
			}
		}
		for _, n := range d.Nodes {
			name := ""
			if !same(n.Node, d.Name) {
				name = n.Node
			}
			r.Nodes = append(r.Nodes, strings.Join(strings.Fields(n.Cluster+" "+name+" "+n.State), " "))
		}
		out[i] = r
	}
	return out
}

// rounded keeps four figures of a reading, which is more than any sensor knows.
func rounded(v *float64) *float64 {
	if v == nil || *v == 0 {
		return v
	}
	scale := math.Pow(10, 3-math.Floor(math.Log10(math.Abs(*v))))
	r := math.Round(*v*scale) / scale
	return &r
}

// moment reads a time: how far back (7d, 12h), a day (2026-12-01) or a time (RFC 3339). now is
// counted from, and forward counts ahead of it.
func moment(field, s string, now time.Time, forward bool) (time.Time, error) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t, nil
	}
	way := time.Duration(-1)
	if forward {
		way = 1
	}
	if days, ok := strings.CutSuffix(s, "d"); ok {
		if n, err := strconv.Atoi(days); err == nil && n > 0 && n < 36500 {
			return now.Add(way * time.Duration(n) * 24 * time.Hour), nil
		}
	}
	if d, err := time.ParseDuration(s); err == nil && d > 0 {
		return now.Add(way * d), nil
	}
	return time.Time{}, wrong(field, strconv.Quote(s)+" is no time: give one as 2026-12-01T18:00:00Z, a day as 2026-12-01, or how far off as 12h or 7d.")
}

// since puts a time of the arguments into a query.
func since(q url.Values, field, text string) error {
	if text == "" {
		return nil
	}
	t, err := moment(field, text, time.Now(), false)
	if err != nil {
		return err
	}
	q.Set(field, t.UTC().Format(time.RFC3339))
	return nil
}
