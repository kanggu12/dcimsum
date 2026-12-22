package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// networkTools look at cables and addresses, and change their records.
func networkTools() []*tool {
	return []*tool{
		define("list_cables", "List cables",
			"Lists the cables on record with the device and port at each end.",
			reads, viewer, listCables),
		define("trace_cables", "Trace cables",
			"Shows what is at a device's ports: the cable on record and its far end, beside what LLDP and the switches' MAC tables see there. With to, finds the shortest way over cables from the device to another one.",
			reads, viewer, traceCables),
		define("add_cables", "Add cables",
			"Records cables between ports, one after another. Says of each that could not be recorded why.",
			0, operator, addCables),
		define("delete_cables", "Delete cables",
			"Deletes cables from the record by their ids.",
			destroys, operator, deleteCables),
		define("list_addresses", "List networks and addresses",
			"Without a network, lists the networks with how full each is. With one, lists its addresses in use with who has each, and its first free address.",
			reads, viewer, listAddresses),
		define("reserve_address", "Reserve an address",
			"Reserves an address, or the first free one of a network.",
			0, operator, reserveAddress),
		define("release_address", "Release an address",
			"Deletes the reservation of an address.",
			destroys, operator, releaseAddress),
	}
}

// cableEnd is a port of a device.
type cableEnd struct {
	DeviceID   int64  `json:"device_id"`
	DeviceName string `json:"device_name"`
	Port       string `json:"port"`
	RackName   string `json:"rack_name"`
	RoomName   string `json:"room_name"`
}

// place writes an end as people say it.
func (e *cableEnd) place() string {
	if e == nil {
		return ""
	}
	return strings.TrimSpace(e.DeviceName + " " + e.Port)
}

// cable is a cable as the API has it.
type cable struct {
	ID          int64     `json:"id"`
	Version     int64     `json:"version"`
	Kind        string    `json:"kind"`
	Status      string    `json:"status"`
	A           *cableEnd `json:"a"`
	B           *cableEnd `json:"b"`
	Label       string    `json:"label"`
	Color       string    `json:"color"`
	LengthM     *float64  `json:"length_m"`
	Description string    `json:"description"`
}

// cableRow is a cable in an answer.
type cableRow struct {
	ID          int64    `json:"id"`
	A           string   `json:"a"`
	B           string   `json:"b"`
	ARack       string   `json:"a_rack"`
	BRack       string   `json:"b_rack"`
	Kind        string   `json:"kind"`
	Status      string   `json:"status"`
	Label       string   `json:"label"`
	Color       string   `json:"color"`
	LengthM     *float64 `json:"length_m"`
	Description string   `json:"description"`
}

func cableRows(cables []cable) []cableRow {
	out := make([]cableRow, len(cables))
	for i, c := range cables {
		out[i] = cableRow{ID: c.ID, A: c.A.place(), B: c.B.place(), Kind: c.Kind, Status: c.Status, Label: c.Label, Color: c.Color, LengthM: c.LengthM, Description: c.Description}
		if c.A != nil {
			out[i].ARack = c.A.RackName
		}
		if c.B != nil {
			out[i].BRack = c.B.RackName
		}
	}
	return out
}

type listCablesInput struct {
	Query string `json:"query,omitempty" maxLength:"200" doc:"Text in a device's name, a port, the label or the notes."`
	Scope
	Kind string `json:"kind,omitempty" enum:"copper,fiber,dac,aoc,infiniband,power,other"`
	Open bool   `json:"open,omitempty" doc:"Only cables whose other end is not on record."`
	Pages
}

func listCables(ctx context.Context, c *call, in *listCablesInput) (any, error) {
	device, rack, room, err := in.ids(ctx, c)
	if err != nil {
		return nil, err
	}
	var page paged[cable]
	err = c.get(ctx, "/cables", query("q", in.Query, "device_id", num(device), "rack_id", num(rack), "room_id", num(room), "kind", in.Kind,
		"open", yes(in.Open), "limit", num(in.size()), "offset", num(in.Offset)), &page)
	if err != nil {
		return nil, err
	}
	return &list{total: page.Total, rows: rows(cableRows(page.Items)), offset: in.Offset, narrow: "limit, device, rack, room and query"}, nil
}

type traceInput struct {
	Device string `json:"device" doc:"The device to start from, by name or id."`
	Port   string `json:"port,omitempty" doc:"One port of it, in any spelling of its name."`
	Free   bool   `json:"free,omitempty" doc:"Also the ports with nothing at them."`
	To     string `json:"to,omitempty" doc:"Another device, by name or id, to find the way to over cables."`
}

func traceCables(ctx context.Context, c *call, in *traceInput) (any, error) {
	d, err := c.device(ctx, "device", in.Device)
	if err != nil {
		return nil, err
	}
	if in.To != "" {
		to, err := c.device(ctx, "to", in.To)
		if err != nil {
			return nil, err
		}
		return wayTo(ctx, c, d, to)
	}
	var page paged[struct {
		Port  string    `json:"port"`
		State string    `json:"state"`
		Cable *cable    `json:"cable"`
		Peer  *cableEnd `json:"peer"`
		Far   *cableEnd `json:"far"`
		Seen  []struct {
			By         string `json:"by"`
			DeviceName string `json:"device_name"`
			SystemName string `json:"system_name"`
			ChassisID  string `json:"chassis_id"`
			Port       string `json:"port"`
			Stale      bool   `json:"stale"`
		} `json:"seen"`
	}]
	if err := c.get(ctx, byID("/devices", d.ID, "/ports"), query("port", in.Port, "free", yes(in.Free)), &page); err != nil {
		return nil, err
	}
	type seenRow struct {
		At    string `json:"at"`
		By    string `json:"by"`
		Stale bool   `json:"stale,omitempty"`
	}
	type row struct {
		Port   string `json:"port"`
		State  string `json:"state"`
		To     string `json:"to"`
		ToRack string `json:"to_rack"`
		// Through is where the way ends beyond the patch panels at to: follow_cable has the whole way.
		Through string    `json:"through,omitempty"`
		CableID int64     `json:"cable_id,omitempty"`
		Kind    string    `json:"kind"`
		Status  string    `json:"status"`
		Label   string    `json:"label"`
		Seen    []seenRow `json:"seen"`
	}
	out := make([]row, len(page.Items))
	for i, p := range page.Items {
		r := row{Port: p.Port, State: p.State, To: p.Peer.place(), Through: p.Far.place()}
		if p.Peer != nil {
			r.ToRack = p.Peer.RackName
		}
		if p.Cable != nil {
			r.CableID, r.Kind, r.Status, r.Label = p.Cable.ID, p.Cable.Kind, p.Cable.Status, p.Cable.Label
		}
		for _, s := range p.Seen {
			name := s.DeviceName
			if name == "" {
				name = s.SystemName
			}
			if name == "" {
				name = s.ChassisID
			}
			r.Seen = append(r.Seen, seenRow{strings.TrimSpace(name + " " + s.Port), s.By, s.Stale})
		}
		out[i] = r
	}
	return &list{head: []any{"device", d.Name}, total: int64(len(out)), rows: rows(out), narrow: "port"}, nil
}

// wayTo finds the fewest cables between two devices, over the cables on record and the links LLDP
// sees that none stands for. Power cables lead nowhere a packet goes.
func wayTo(ctx context.Context, c *call, from, to *device) (any, error) {
	cables, err := every[cable](ctx, c, "/cables", nil, 10000)
	if err != nil {
		return nil, err
	}
	links, err := every[struct {
		A  cableEnd `json:"a"`
		B  cableEnd `json:"b"`
		By string   `json:"by"`
	}](ctx, c, "/cables/links", nil, 1000)
	if err != nil {
		return nil, err
	}
	type hop struct {
		From    string `json:"from"`
		To      string `json:"to"`
		CableID int64  `json:"cable_id,omitempty"`
		Kind    string `json:"kind"`
		// SeenBy is how a link is known that no cable on record stands for.
		SeenBy string `json:"seen_by"`
		back   int64
	}
	next := map[int64][]struct {
		to int64
		by hop
	}{}
	join := func(a, b cableEnd, h hop) {
		for _, w := range [][2]cableEnd{{a, b}, {b, a}} {
			h.From, h.To, h.back = w[0].place(), w[1].place(), w[0].DeviceID
			next[w[0].DeviceID] = append(next[w[0].DeviceID], struct {
				to int64
				by hop
			}{w[1].DeviceID, h})
		}
	}
	for _, k := range cables {
		if k.A != nil && k.B != nil && k.Kind != "power" {
			join(*k.A, *k.B, hop{CableID: k.ID, Kind: k.Kind})
		}
	}
	for _, l := range links {
		join(l.A, l.B, hop{SeenBy: l.By})
	}
	// Breadth first, so the first way found is the shortest.
	came, queue := map[int64]hop{from.ID: {}}, []int64{from.ID}
	for len(queue) > 0 && queue[0] != to.ID {
		at := queue[0]
		queue = queue[1:]
		for _, n := range next[at] {
			if _, been := came[n.to]; !been {
				came[n.to] = n.by
				queue = append(queue, n.to)
			}
		}
	}
	answer := func(hops []hop, note string) any {
		return struct {
			From string `json:"from"`
			To   string `json:"to"`
			Hops []hop  `json:"hops"`
			Note string `json:"note"`
		}{from.Name, to.Name, hops, note}
	}
	if len(queue) == 0 {
		return answer(nil, "No cable on record and no link LLDP sees leads from one to the other."), nil
	}
	var hops []hop
	for at := to.ID; at != from.ID; at = came[at].back {
		hops = append(hops, came[at])
	}
	slices.Reverse(hops)
	return answer(hops, ""), nil
}

type addCablesInput struct {
	Items []struct {
		ADevice     string   `json:"a_device" doc:"The device at one end, by name or id."`
		APort       string   `json:"a_port"`
		BDevice     string   `json:"b_device,omitempty" doc:"The device at the other end; left out when it is not known."`
		BPort       string   `json:"b_port,omitempty"`
		Kind        string   `json:"kind,omitempty" enum:"copper,fiber,dac,aoc,infiniband,power,other" doc:"Left out, power when an end is in an outlet of a PDU or a UPS, and copper for others."`
		Status      string   `json:"status,omitempty" enum:"planned,connected,decommissioning" default:"connected"`
		Label       string   `json:"label,omitempty"`
		Color       string   `json:"color,omitempty"`
		LengthM     *float64 `json:"length_m,omitempty" minimum:"0"`
		Description string   `json:"description,omitempty"`
	} `json:"items" minItems:"1" maxItems:"500"`
}

func addCables(ctx context.Context, c *call, in *addCablesInput) (any, error) {
	var wanted []string
	for i, it := range in.Items {
		wanted = append(wanted, it.ADevice)
		if it.BDevice != "" {
			wanted = append(wanted, it.BDevice)
		} else if it.BPort != "" {
			return nil, wrong("items["+strconv.Itoa(i)+"].b_device", "A port needs its device.")
		}
	}
	// All devices are looked up first, so that a wrong name adds nothing.
	found, err := c.devicesBy(ctx, "items", wanted)
	if err != nil {
		return nil, err
	}
	var added []cable
	var refused []map[string]any
	for i, it := range in.Items {
		body := map[string]any{"a": map[string]any{"device_id": found(it.ADevice).ID, "port": it.APort}}
		if it.BDevice != "" {
			body["b"] = map[string]any{"device_id": found(it.BDevice).ID, "port": it.BPort}
		}
		for name, v := range map[string]string{"kind": it.Kind, "status": it.Status, "label": it.Label, "color": it.Color, "description": it.Description} {
			if v != "" {
				body[name] = v
			}
		}
		if it.LengthM != nil {
			body["length_m"] = *it.LengthM
		}
		var k cable
		if err := c.post(ctx, "/cables", body, &k); err != nil {
			e, ok := err.(*apiError)
			if !ok {
				return nil, err
			}
			// One refused for who asks is refused for all of them.
			if len(in.Items) == 1 || e.Status == http.StatusForbidden || e.Status == http.StatusUnauthorized {
				return nil, err
			}
			refused = append(refused, map[string]any{"item": i, "error": e})
			continue
		}
		added = append(added, k)
	}
	head := []any{"added", len(added)}
	if len(refused) > 0 {
		head = append(head, "refused", refused)
	}
	return &list{head: head, total: -1, rows: rows(cableRows(added))}, nil
}

// devicesBy finds devices and gives back each by the name it was asked for with.
func (c *call) devicesBy(ctx context.Context, field string, wanted []string) (func(name string) device, error) {
	devs, err := c.devices(ctx, field, wanted)
	if err != nil {
		return nil, err
	}
	byName := map[string]device{}
	// The ids first, so that a device whose name is a number wins over the one with that id.
	for _, d := range devs {
		byName[num(d.ID)] = d
	}
	for _, d := range devs {
		byName[strings.ToLower(d.Name)] = d
	}
	return func(name string) device { return byName[strings.ToLower(strings.TrimSpace(name))] }, nil
}

type deleteCablesInput struct {
	Cables []int64 `json:"cables" minItems:"1" maxItems:"500" doc:"The cables' ids, from list_cables or trace_cables."`
}

func deleteCables(ctx context.Context, c *call, in *deleteCablesInput) (any, error) {
	// All are read first, so that an id of no cable deletes nothing.
	var gone []cable
	for _, id := range in.Cables {
		if slices.ContainsFunc(gone, func(k cable) bool { return k.ID == id }) {
			continue
		}
		var k cable
		if err := c.get(ctx, byID("/cables", id), nil, &k); err != nil {
			return nil, partly(err, "cable "+num(id), "deleted", nil)
		}
		gone = append(gone, k)
	}
	label := func(k cable) string { return num(k.ID) + " (" + k.A.place() + " to " + k.B.place() + ")" }
	for i, k := range gone {
		if err := c.send(ctx, http.MethodDelete, byID("/cables", k.ID), nil, k.Version, nil, nil); err != nil {
			return nil, partly(err, "cable "+label(k), "deleted", names(gone[:i], label))
		}
	}
	return map[string]any{"deleted": cableRows(gone)}, nil
}

// network is a network of the address plan.
type network struct {
	ID          int64    `json:"id"`
	CIDR        string   `json:"cidr"`
	Name        string   `json:"name"`
	SiteName    string   `json:"site_name"`
	VLAN        *int64   `json:"vlan"`
	VLANName    string   `json:"vlan_name"`
	Gateway     string   `json:"gateway"`
	DHCPStart   string   `json:"dhcp_start"`
	DHCPEnd     string   `json:"dhcp_end"`
	DNS         []string `json:"dns"`
	Used        int64    `json:"used"`
	Size        int64    `json:"size"`
	Conflicts   int64    `json:"conflicts"`
	Description string   `json:"description"`
}

// networkRow is a network in an answer.
type networkRow struct {
	ID          int64    `json:"id"`
	Network     string   `json:"network"`
	Name        string   `json:"name"`
	Site        string   `json:"site"`
	VLAN        *int64   `json:"vlan"`
	VLANName    string   `json:"vlan_name"`
	Used        int64    `json:"used"`
	Size        int64    `json:"size"`
	Conflicts   int64    `json:"conflicts,omitempty"`
	Gateway     string   `json:"gateway"`
	DHCP        string   `json:"dhcp"`
	DNS         []string `json:"dns"`
	Description string   `json:"description"`
}

func networkRows(nets []network) []networkRow {
	out := make([]networkRow, len(nets))
	for i, n := range nets {
		out[i] = networkRow{ID: n.ID, Network: n.CIDR, Name: n.Name, Site: n.SiteName, VLAN: n.VLAN, VLANName: n.VLANName, Used: n.Used, Size: n.Size,
			Conflicts: n.Conflicts, Gateway: n.Gateway, DNS: n.DNS, Description: n.Description}
		if n.DHCPStart != "" {
			out[i].DHCP = n.DHCPStart + " to " + n.DHCPEnd
		}
	}
	return out
}

// network finds a network by what it is written as, its name or id, or by an address in it.
func (c *call) network(ctx context.Context, field, name string) (*network, error) {
	var page paged[network]
	if err := c.get(ctx, "/prefixes", nil, &page); err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	is := func(n *network) bool { return same(n.Name, name) || same(n.CIDR, name) }
	if p, err := netip.ParsePrefix(name); err == nil {
		// 192.0.2.7/24 means the network it is in.
		is = func(n *network) bool { return n.CIDR == p.Masked().String() }
	} else if a, err := netip.ParseAddr(name); err == nil {
		// Networks can lie inside each other: the smallest one is meant.
		bits := -1
		for _, n := range page.Items {
			if p, err := netip.ParsePrefix(n.CIDR); err == nil && p.Contains(a) {
				bits = max(bits, p.Bits())
			}
		}
		is = func(n *network) bool {
			p, err := netip.ParsePrefix(n.CIDR)
			return err == nil && p.Contains(a) && p.Bits() == bits
		}
	}
	return pick(field, "network", name, page.Items, func(n *network) int64 { return n.ID }, is, func(n *network) string { return n.CIDR })
}

type listAddressesInput struct {
	Network   string `json:"network,omitempty" doc:"The network, as 192.0.2.0/24, by its name or id, or by an address in it."`
	Query     string `json:"query,omitempty" maxLength:"200" doc:"Text in an address, or in the device, interface or reservation that has it; without a network, in a network's name."`
	Conflicts bool   `json:"conflicts,omitempty" doc:"Only addresses that more than one thing claims, or networks with such."`
	Pages
}

func listAddresses(ctx context.Context, c *call, in *listAddressesInput) (any, error) {
	if in.Network == "" {
		var page paged[network]
		if err := c.get(ctx, "/prefixes", nil, &page); err != nil {
			return nil, err
		}
		all := slices.DeleteFunc(page.Items, func(n network) bool {
			text := strings.ToLower(n.CIDR + "\n" + n.Name + "\n" + n.VLANName + "\n" + n.Description)
			return in.Conflicts && n.Conflicts == 0 || !strings.Contains(text, strings.ToLower(in.Query))
		})
		return &list{total: int64(len(all)), rows: rows(networkRows(cutTo(&in.Pages, all))), offset: in.Offset, narrow: "limit and query"}, nil
	}
	n, err := c.network(ctx, "network", in.Network)
	if err != nil {
		return nil, err
	}
	var page struct {
		paged[json.RawMessage]
		FirstFree string `json:"first_free"`
	}
	err = c.get(ctx, byID("/prefixes", n.ID, "/addresses"), query("q", in.Query, "conflicts", yes(in.Conflicts), "limit", num(in.size()), "offset", num(in.Offset)), &page)
	if err != nil {
		return nil, err
	}
	return &list{head: []any{"network", networkRows([]network{*n})[0], "first_free", page.FirstFree}, total: page.Total, rows: rows(page.Items), offset: in.Offset, narrow: "limit and query"}, nil
}

// reservation is an address a person set aside.
type reservation struct {
	ID          int64  `json:"id"`
	Version     int64  `json:"version"`
	Address     string `json:"address"`
	Name        string `json:"name"`
	DeviceName  string `json:"device_name"`
	Description string `json:"description"`
}

type reserveInput struct {
	Address     string `json:"address,omitempty" doc:"The address to reserve."`
	Network     string `json:"network,omitempty" doc:"Instead of an address: the first free one of this network, as 192.0.2.0/24, by its name or id."`
	Name        string `json:"name,omitempty" doc:"What it is for."`
	Device      string `json:"device,omitempty" doc:"The device it is for, by name or id."`
	Description string `json:"description,omitempty"`
}

func reserveAddress(ctx context.Context, c *call, in *reserveInput) (any, error) {
	if (in.Address == "") == (in.Network == "") {
		return nil, wrong("address", "Give the address, or the network to take the first free one of.")
	}
	body, forDevice := map[string]any{"address": in.Address, "name": in.Name, "description": in.Description}, ""
	if in.Network != "" {
		n, err := c.network(ctx, "network", in.Network)
		if err != nil {
			return nil, err
		}
		var page struct {
			FirstFree string `json:"first_free"`
		}
		if err := c.get(ctx, byID("/prefixes", n.ID, "/addresses"), query("limit", "1"), &page); err != nil {
			return nil, err
		}
		if page.FirstFree == "" {
			return nil, wrong("network", "The network "+n.CIDR+" has no free address.")
		}
		body["address"] = page.FirstFree
	}
	if in.Device != "" {
		d, err := c.device(ctx, "device", in.Device)
		if err != nil {
			return nil, err
		}
		body["device_id"], forDevice = d.ID, d.Name
	}
	var out reservation
	if err := c.post(ctx, "/reservations", body, &out); err != nil {
		return nil, err
	}
	// The API names the device only in its list.
	out.DeviceName = forDevice
	return map[string]any{"reserved": out}, nil
}

type releaseInput struct {
	Address string `json:"address" doc:"The reserved address, or the reservation's id."`
}

func releaseAddress(ctx context.Context, c *call, in *releaseInput) (any, error) {
	var page paged[reservation]
	if err := c.get(ctx, "/reservations", nil, &page); err != nil {
		return nil, err
	}
	want, err := netip.ParseAddr(strings.TrimSpace(in.Address))
	r, err := pick("address", "reservation of", in.Address, page.Items, func(r *reservation) int64 { return r.ID },
		func(r *reservation) bool {
			has, bad := netip.ParseAddr(r.Address)
			return err == nil && bad == nil && has == want
		}, func(r *reservation) string { return r.Address })
	if err != nil {
		return nil, err
	}
	if err := c.send(ctx, http.MethodDelete, byID("/reservations", r.ID), nil, r.Version, nil, nil); err != nil {
		return nil, err
	}
	return map[string]any{"released": r}, nil
}
