package importer

import (
	"context"
	"sort"
	"strconv"
	"time"

	"github.com/kanggu12/dcimsum/internal/store"
)

// ExportOptions say what of the inventory goes into a file.
type ExportOptions struct {
	// Pictures puts the background pictures of the plans into it: they are most of its size.
	Pictures bool
}

// Export reads the whole inventory into a Document. Everything is in a stable order (by name,
// then by place), so that two exports of the same data are the same file and a diff of two
// exports shows only what changed.
func Export(ctx context.Context, st *store.Store, q store.Querier, now time.Time, o ExportOptions) (*Document, error) {
	d := &Document{Format: Format, Version: Version, ExportedAt: now.UTC().Format(time.RFC3339)}

	sites, err := st.ListSites(ctx, q)
	if err != nil {
		return nil, err
	}
	siteName := map[int64]string{}
	for _, s := range sites {
		siteName[s.ID] = s.Name
		d.Sites = append(d.Sites, Site{Name: s.Name, Description: s.Description})
	}

	rooms, err := st.ListRooms(ctx, q, 0)
	if err != nil {
		return nil, err
	}
	// A room is known by its site and its name.
	type place struct{ site, room string }
	roomOf := map[int64]place{}
	for _, r := range rooms {
		roomOf[r.ID] = place{siteName[r.SiteID], r.Name}
		room := Room{Site: siteName[r.SiteID], Name: r.Name, WidthMM: r.WidthMM, DepthMM: r.DepthMM, TileMM: r.TileMM, Description: r.Description}
		if p := r.Picture; p != nil && o.Pictures {
			file, _, err := st.RoomPictureFile(ctx, q, r.ID)
			if err != nil {
				return nil, err
			}
			room.Picture = &Picture{File: file, XMM: &p.XMM, YMM: &p.YMM, WidthMM: &p.WidthMM, Opacity: &p.Opacity}
		}
		d.Rooms = append(d.Rooms, room)
	}

	objects, err := st.ListRoomObjects(ctx, q, 0)
	if err != nil {
		return nil, err
	}
	for _, o := range objects {
		p := roomOf[o.RoomID]
		d.RoomObjects = append(d.RoomObjects, RoomObject{Site: p.site, Room: p.room, Kind: o.Kind, Label: o.Label,
			XMM: o.XMM, YMM: o.YMM, WMM: o.WMM, DMM: o.DMM, Rotation: o.Rotation, Locked: o.Locked, TextSize: o.TextSize})
	}

	roles, err := st.ListRoles(ctx, q)
	if err != nil {
		return nil, err
	}
	roleName := map[int64]string{}
	for _, r := range roles {
		roleName[r.ID] = r.Name
		d.Roles = append(d.Roles, Role{Name: r.Name, Color: r.Color, Description: r.Description})
	}

	racks, err := st.ListRacks(ctx, q, store.RackFilter{})
	if err != nil {
		return nil, err
	}
	type rackPlace struct{ site, room, rack string }
	rackOf := map[int64]rackPlace{}
	for _, k := range racks {
		p := roomOf[k.RoomID]
		rackOf[k.ID] = rackPlace{p.site, p.room, k.Name}
		// Every floor field is written, a power budget of none as 0: a file read back into an
		// installation that has the rack sets each of them, where one left out would be kept.
		budget := k.PowerBudgetW
		if budget == nil {
			budget = new(int64)
		}
		d.Racks = append(d.Racks, Rack{Site: p.site, Room: p.room, Name: k.Name, RowLabel: &k.RowLabel, XMM: &k.XMM, YMM: &k.YMM,
			Rotation: &k.Rotation, WidthMM: k.WidthMM, DepthMM: k.DepthMM, HeightU: k.HeightU, Status: k.Status,
			PowerBudgetW: budget, Description: k.Description, Tags: k.Tags, Locked: &k.Locked})
	}

	creds, err := st.ListCredentials(ctx, q)
	if err != nil {
		return nil, err
	}
	credName := map[int64]string{}
	for _, c := range creds {
		credName[c.ID] = c.Name
		// Never the secret: an export is a file that gets mailed and committed.
		d.Credentials = append(d.Credentials, Credential{Name: c.Name, Kind: c.Kind, Username: c.Username, Sudo: c.Sudo, Description: c.Description})
	}

	paths, err := st.ListAccessPaths(ctx, q)
	if err != nil {
		return nil, err
	}
	pathName := map[int64]string{}
	for _, p := range paths {
		pathName[p.ID] = p.Name
		ap := AccessPath{Name: p.Name, Description: p.Description}
		for _, h := range p.Hops {
			ap.Hops = append(ap.Hops, Hop{Host: h.Host, Port: h.Port, Credential: credName[h.CredentialID]})
		}
		d.AccessPaths = append(d.AccessPaths, ap)
	}

	rules, err := st.ListCredentialRules(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, r := range rules {
		value := r.Value
		// Rules that point at a role or a room by id point at it by name in the file.
		if id, err := strconv.ParseInt(r.Value, 10, 64); err == nil {
			switch r.Match {
			case "role":
				value = roleName[id]
			case "room":
				value = roomOf[id].site + "/" + roomOf[id].room
			}
		}
		d.CredentialRules = append(d.CredentialRules, CredentialRule{Credential: credName[r.CredentialID], Purpose: r.Purpose,
			Match: r.Match, Value: value, Priority: r.Priority})
	}

	// No limit: an export is all of it.
	devices, _, err := st.ListDevices(ctx, q, store.DeviceFilter{})
	if err != nil {
		return nil, err
	}
	own, err := st.DeviceCredentialNames(ctx, q)
	if err != nil {
		return nil, err
	}
	// The devices mounted so far in each rack: a device that takes the space of one before it was
	// mounted over it on purpose, and is marked so that the file goes back in as it is.
	mounted := map[int64][]store.Placement{}
	for _, v := range devices {
		force := false
		if v.RackID != nil && v.PositionU != nil {
			me := store.Placement{ID: v.ID, PositionU: *v.PositionU, HeightU: v.HeightU, Face: v.Face, FullDepth: v.FullDepth, Bay: v.Bay}
			for _, other := range mounted[*v.RackID] {
				if store.Overlaps(me, other) {
					force = true
					break
				}
			}
			mounted[*v.RackID] = append(mounted[*v.RackID], me)
		}
		dev := Device{Name: v.Name, Force: force, Kind: v.Kind, Status: v.Status, Face: v.Face, Bay: v.Bay, SSHPort: v.SSHPort,
			BMCProtocol: v.BMCProtocol, BMCTLS: v.BMCTLS, Hostname: v.RecordedHostname, Manufacturer: v.RecordedManufacturer,
			Model: v.RecordedModel, Serial: v.RecordedSerial, AssetTag: v.AssetTag, Description: v.Description, Tags: v.Tags,
			PositionU: v.PositionU, CollectIntervalMin: v.CollectIntervalMin, Credentials: own[v.ID]}
		h, fd, ce := v.HeightU, v.FullDepth, v.CollectEnabled
		dev.HeightU, dev.FullDepth, dev.CollectEnabled = &h, &fd, &ce
		if v.RoleID != nil {
			dev.Role = roleName[*v.RoleID]
		}
		if v.RackID != nil {
			p := rackOf[*v.RackID]
			dev.Site, dev.Room, dev.Rack = p.site, p.room, p.rack
		}
		if v.HostIP != nil {
			dev.HostIP = *v.HostIP
		}
		if v.BMCAddress != nil {
			dev.BMCAddress = *v.BMCAddress
		}
		if v.AccessPathID != nil {
			dev.AccessPath = pathName[*v.AccessPathID]
		}
		if v.BMCAccessPathID != nil {
			dev.BMCAccessPath = pathName[*v.BMCAccessPathID]
		}
		d.Devices = append(d.Devices, dev)
	}

	cables, _, err := st.ListCables(ctx, q, store.CableFilter{})
	if err != nil {
		return nil, err
	}
	for _, c := range cables {
		d.Cables = append(d.Cables, Cable{Kind: c.Kind, Status: c.Status, LengthM: c.LengthM, Color: c.Color, Label: c.Label,
			Description: c.Description, A: End{c.A.DeviceName, c.A.Port}, B: End{c.B.DeviceName, c.B.Port}})
	}
	sort.SliceStable(d.Cables, func(i, j int) bool {
		a, b := d.Cables[i].A, d.Cables[j].A
		return a.Device < b.Device || a.Device == b.Device && a.Port < b.Port
	})

	prefixes, err := st.ListPrefixes(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, p := range prefixes {
		px := Prefix{CIDR: p.CIDR, Name: p.Name, VLAN: p.VLAN, Description: p.Description}
		if p.SiteID != nil {
			px.Site = siteName[*p.SiteID]
		}
		d.Prefixes = append(d.Prefixes, px)
	}

	reservations, err := st.ListReservations(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, r := range reservations {
		d.Reservations = append(d.Reservations, Reservation{Address: r.Address, Name: r.Name, Description: r.Description, Device: r.DeviceName})
	}
	return d, nil
}
