package mcp

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Things are named as people name them, as on the command line: a device by its name, a rack by its
// name or ROOM/RACK, a room by its name or SITE/ROOM, in any case. An id works everywhere too, when
// nothing has it as its name.

// idOf is the id a text is, or 0 when it is none.
func idOf(text string) int64 {
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil || n < 1 {
		return 0
	}
	return n
}

// device is what the tools use of a device.
type device struct {
	ID         int64    `json:"id"`
	Name       string   `json:"name"`
	Version    int64    `json:"version"`
	Kind       string   `json:"kind"`
	Status     string   `json:"status"`
	RoleName   string   `json:"role_name"`
	Team       *ofTeam  `json:"team"`
	RoomName   string   `json:"room_name"`
	RackID     *int64   `json:"rack_id"`
	RackName   string   `json:"rack_name"`
	PositionU  *int64   `json:"position_u"`
	HeightU    int64    `json:"height_u"`
	Face       string   `json:"face"`
	FullDepth  bool     `json:"full_depth"`
	Bays       int64    `json:"bays"`
	Bay        int64    `json:"bay"`
	HostIP     *string  `json:"host_ip"`
	BMCAddress *string  `json:"bmc_address"`
	Collect    bool     `json:"collect_enabled"`
	Tags       []string `json:"tags"`
	Health     string   `json:"health"`
	DriftCount int64    `json:"drift_count"`
	Issues     []struct {
		Level   string `json:"level"`
		Code    string `json:"code"`
		Subject string `json:"subject"`
		Acked   bool   `json:"acked"`
	} `json:"issues"`
	Nodes []struct {
		Cluster string `json:"cluster"`
		Node    string `json:"node"`
		State   string `json:"state"`
	} `json:"nodes"`
	Observed struct {
		Manufacturer string   `json:"manufacturer"`
		Model        string   `json:"model"`
		OS           string   `json:"os"`
		CPUBusy      *float64 `json:"cpu_busy"`
		MemoryUsed   *float64 `json:"memory_used"`
		PowerState   string   `json:"power_state"`
		PowerWatts   *float64 `json:"power_watts"`
		InletC       *float64 `json:"inlet_c"`
	} `json:"observed"`
	RecordedManufacturer string   `json:"recorded_manufacturer"`
	RecordedModel        string   `json:"recorded_model"`
	WeightKG             *float64 `json:"weight_kg"`
	// The end of its warranty and of its model's support (life.go).
	WarrantyEnds *string `json:"warranty_ends"`
	EndOfSupport *string `json:"end_of_support"`

	Fields model.FieldValues `json:"fields"`
}

// device finds one device by its name or id.
func (c *call) device(ctx context.Context, field, name string) (*device, error) {
	all, err := c.devices(ctx, field, []string{name})
	if err != nil {
		return nil, err
	}
	return &all[0], nil
}

// askEach is up to how many devices are looked for one by one. For more, reading the list once is
// less work than as many searches of it.
const askEach = 10

// devices finds devices by their names or ids, each once, in the order given.
func (c *call) devices(ctx context.Context, field string, names []string) ([]device, error) {
	byName, ids := map[string]device{}, map[int64]device{}
	keep := func(found []device) {
		for _, d := range found {
			byName[strings.ToLower(d.Name)], ids[d.ID] = d, d
		}
	}
	if len(names) > askEach {
		all, err := every[device](ctx, c, "/devices", nil, 5000)
		if err != nil {
			return nil, err
		}
		keep(all)
	}
	seen := map[int64]bool{}
	var out []device
	for _, n := range names {
		n = strings.TrimSpace(n)
		var like []device
		d, ok := byName[strings.ToLower(n)]
		if !ok && n != "" && len(names) <= askEach {
			var err error
			if like, err = every[device](ctx, c, "/devices", query("q", clipped(n, 200)), 5000); err != nil {
				return nil, err
			}
			keep(like)
			d, ok = byName[strings.ToLower(n)]
		}
		if id := idOf(n); !ok && id > 0 {
			if d, ok = ids[id]; !ok && len(names) <= askEach {
				var page paged[device]
				if err := c.get(ctx, "/devices", query("id", num(id)), &page); err != nil {
					return nil, err
				}
				if ok = len(page.Items) == 1; ok {
					d = page.Items[0]
				}
			}
		}
		if !ok {
			text := "There is no device " + strconv.Quote(n) + "."
			if len(like) > 0 {
				text += " Found with it: " + few(like, func(d device) string { return d.Name }) + "."
			}
			return nil, wrong(field, text)
		}
		if !seen[d.ID] {
			seen[d.ID] = true
			out = append(out, d)
		}
	}
	return out, nil
}

// clipped is at most n letters of a text.
func clipped(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// room is a room as the API lists it.
type room struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	SiteName    string `json:"site_name"`
	Description string `json:"description"`
	Racks       int64  `json:"racks"`
	WidthMM     int64  `json:"width_mm"`
	DepthMM     int64  `json:"depth_mm"`
}

// pick is the one thing of a list that a name or an id means. where tells things of one name
// apart.
func pick[T any](field, what, name string, all []T, id func(*T) int64, is func(*T) bool, where func(*T) string) (*T, error) {
	name = strings.TrimSpace(name)
	var found []*T
	for i := range all {
		if is(&all[i]) {
			found = append(found, &all[i])
		}
	}
	if n := idOf(name); len(found) == 0 && n > 0 {
		if i := slices.IndexFunc(all, func(v T) bool { return id(&v) == n }); i >= 0 {
			found = append(found, &all[i])
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		text := "There is no " + what + " " + strconv.Quote(name) + "."
		if len(all) > 0 {
			text += " There are: " + few(all, func(v T) string { return where(&v) }) + "."
		}
		return nil, wrong(field, text)
	}
	var names []string
	for _, f := range found {
		names = append(names, strconv.Quote(where(f)))
	}
	return nil, wrong(field, strconv.Quote(name)+" is the name of "+strconv.Itoa(len(found))+": say which of "+strings.Join(names, ", ")+".")
}

// room finds a room by its name, SITE/ROOM or id.
func (c *call) room(ctx context.Context, field, name string) (*room, error) {
	var page paged[room]
	if err := c.get(ctx, "/rooms", nil, &page); err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	return pick(field, "room", name, page.Items, func(r *room) int64 { return r.ID },
		func(r *room) bool { return same(r.Name, name) || same(r.SiteName+"/"+r.Name, name) },
		func(r *room) string { return r.SiteName + "/" + r.Name })
}

// same compares two names in any case.
func same(a, b string) bool { return strings.EqualFold(a, b) }

// rack is what the tools use of a rack.
type rack struct {
	ID           int64    `json:"id"`
	Name         string   `json:"name"`
	Version      int64    `json:"version"`
	RoomID       int64    `json:"room_id"`
	RoomName     string   `json:"room_name"`
	RowLabel     string   `json:"row_label"`
	Status       string   `json:"status"`
	HeightU      int64    `json:"height_u"`
	UsedU        int64    `json:"used_u"`
	ReservedU    int64    `json:"reserved_u"`
	Devices      int64    `json:"devices"`
	PowerBudgetW *int64   `json:"power_budget_w"`
	WeightKG     *float64 `json:"weight_kg"`
	Unweighed    int64    `json:"unweighed"`
	MaxWeightKG  *float64 `json:"max_weight_kg"`
	WorstHealth  string   `json:"worst_health"`
	Team         *ofTeam  `json:"team"`
	// Taken are units that devices of others take, which this sign-in does not see.
	Taken       []device `json:"taken"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	Stats       *struct {
		PowerW    *float64 `json:"power_w"`
		PowerRead int64    `json:"power_read"`
		InletMaxC *float64 `json:"inlet_max_c"`
		Critical  int64    `json:"critical"`
		Warning   int64    `json:"warning"`
		Drift     int64    `json:"drift"`
		Failing   int64    `json:"failing"`
	} `json:"stats"`

	Fields model.FieldValues `json:"fields"`
}

// racks reads racks, with what their devices say together.
func (c *call) racks(ctx context.Context, q url.Values) ([]rack, error) {
	var page paged[rack]
	if err := c.get(ctx, "/racks", q, &page); err != nil {
		return nil, err
	}
	return page.Items, nil
}

// rack finds a rack by its name, ROOM/RACK or id.
func (c *call) rack(ctx context.Context, field, name string) (*rack, error) {
	all, err := c.racks(ctx, nil)
	if err != nil {
		return nil, err
	}
	return rackOf(field, name, all)
}

// rackOf finds a rack in a list that was read.
func rackOf(field, name string, all []rack) (*rack, error) {
	name = strings.TrimSpace(name)
	return pick(field, "rack", name, all, func(r *rack) int64 { return r.ID },
		func(r *rack) bool { return same(r.Name, name) || same(r.RoomName+"/"+r.Name, name) },
		func(r *rack) string { return r.RoomName + "/" + r.Name })
}

// named is a thing with a name and little else the tools need.
type named struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	Hops []struct {
		Host string `json:"host"`
	} `json:"hops"`
}

// named finds a thing of a list by its name or id.
func (c *call) named(ctx context.Context, field, what, path, name string) (*named, error) {
	var page paged[named]
	if err := c.get(ctx, path, nil, &page); err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	is := func(n *named) bool { return same(n.Name, name) }
	if !slices.ContainsFunc(page.Items, func(n named) bool { return is(&n) }) {
		// An access path goes by the one host it leads through as well.
		is = func(n *named) bool { return len(n.Hops) == 1 && same(n.Hops[0].Host, name) }
	}
	return pick(field, what, name, page.Items, func(n *named) int64 { return n.ID }, is, func(n *named) string { return n.Name })
}

// role finds a role of devices.
func (c *call) role(ctx context.Context, field, name string) (*named, error) {
	return c.named(ctx, field, "role", "/roles", name)
}

// path finds an access path: the hosts to go through to a device.
func (c *call) path(ctx context.Context, field, name string) (*named, error) {
	return c.named(ctx, field, "access path", "/access-paths", name)
}

// Scope is a place or a device something is asked of. It has a capital letter because the schema is
// made of exported fields alone, and the tools embed it.
type Scope struct {
	Device string `json:"device,omitempty" doc:"Device, by name or id."`
	Rack   string `json:"rack,omitempty" doc:"Rack, by name, ROOM/RACK or id."`
	Room   string `json:"room,omitempty" doc:"Room, by name, SITE/ROOM or id."`
}

// ids finds what the scope names; 0 for what it leaves out.
func (s *Scope) ids(ctx context.Context, c *call) (device, rack, room int64, err error) {
	if s.Device != "" {
		d, err := c.device(ctx, "device", s.Device)
		if err != nil {
			return 0, 0, 0, err
		}
		device = d.ID
	}
	if s.Rack != "" {
		r, err := c.rack(ctx, "rack", s.Rack)
		if err != nil {
			return 0, 0, 0, err
		}
		rack = r.ID
	}
	if s.Room != "" {
		r, err := c.room(ctx, "room", s.Room)
		if err != nil {
			return 0, 0, 0, err
		}
		room = r.ID
	}
	return device, rack, room, nil
}
