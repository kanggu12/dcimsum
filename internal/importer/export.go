package importer

import (
	"context"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// ExportOptions say what of the inventory goes into a file.
type ExportOptions struct {
	// Pictures puts the background pictures of the plans into it: they are most of its size.
	Pictures bool
	// RoomID, when given, is the one room that goes into it: its plan, its racks with their
	// devices, the cooling units and UPSes its plan stands for that are in no rack, the roles of
	// those and the cables between them.
	RoomID int64
}

// Export reads the inventory, or one room of it, into a Document. Everything is in a stable order (by name,
// then by place), so that two exports of the same data are the same file and a diff of two
// exports shows only what changed.
func Export(ctx context.Context, st *store.Store, q store.Querier, now time.Time, o ExportOptions) (*Document, error) {
	d := &Document{Format: Format, Version: Version, ExportedAt: now.UTC().Format(time.RFC3339)}
	var siteID int64
	if o.RoomID != 0 {
		r, err := st.GetRoom(ctx, q, o.RoomID)
		if err != nil {
			return nil, err
		}
		siteID = r.SiteID
	}

	sites, err := st.ListSites(ctx, q)
	if err != nil {
		return nil, err
	}
	siteName := map[int64]string{}
	for _, s := range sites {
		siteName[s.ID] = s.Name
		if siteID != 0 && s.ID != siteID {
			continue
		}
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
		if o.RoomID != 0 && r.ID != o.RoomID {
			continue
		}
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

	objects, err := st.ListRoomObjects(ctx, q, o.RoomID)
	if err != nil {
		return nil, err
	}
	// The devices the objects stand for, which come into the file of one room with it.
	var tied []int64
	for _, b := range objects {
		p := roomOf[b.RoomID]
		// The device a cooling unit or a UPS stands for, by its name.
		device := ""
		if b.DeviceID != nil {
			if err := q.QueryRowContext(ctx, "SELECT name FROM devices WHERE id = ?", *b.DeviceID).Scan(&device); err != nil {
				return nil, err
			}
			tied = append(tied, *b.DeviceID)
		}
		d.RoomObjects = append(d.RoomObjects, RoomObject{Site: p.site, Room: p.room, Kind: b.Kind, Label: b.Label,
			XMM: b.XMM, YMM: b.YMM, WMM: b.WMM, DMM: b.DMM, Rotation: b.Rotation, Locked: b.Locked, TextSize: b.TextSize, Device: device, Probe: b.Probe})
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

	teams, err := st.ListTeams(ctx, q)
	if err != nil {
		return nil, err
	}
	teamName := map[int64]string{}
	for _, t := range teams {
		teamName[t.ID] = t.Name
		d.Teams = append(d.Teams, Team{Name: t.Name, Mark: t.Mark, Description: t.Description})
	}

	racks, err := st.ListRacks(ctx, q, store.RackFilter{RoomID: o.RoomID})
	if err != nil {
		return nil, err
	}
	type rackPlace struct{ site, room, rack string }
	rackOf := map[int64]rackPlace{}
	for _, k := range racks {
		p := roomOf[k.RoomID]
		rackOf[k.ID] = rackPlace{p.site, p.room, k.Name}
		// Every floor field is written, a limit of none as 0: a file read back into an
		// installation that has the rack sets each of them, where one left out would be kept.
		budget := k.PowerBudgetW
		if budget == nil {
			budget = new(int64)
		}
		most := k.MaxWeightKG
		if most == nil {
			most = new(float64)
		}
		d.Racks = append(d.Racks, Rack{Site: p.site, Room: p.room, Name: k.Name, RowLabel: &k.RowLabel, XMM: &k.XMM, YMM: &k.YMM,
			Rotation: &k.Rotation, WidthMM: k.WidthMM, DepthMM: k.DepthMM, HeightU: k.HeightU, Status: k.Status,
			PowerBudgetW: budget, MaxWeightKG: most, Description: k.Description, Tags: k.Tags, Locked: &k.Locked, Fields: k.Fields})
		if len(teams) > 0 {
			// Of none it is said too, for the same reason.
			team := ""
			if k.TeamID != nil {
				team = teamName[*k.TeamID]
			}
			d.Racks[len(d.Racks)-1].Team = &team
		}
	}

	stores, err := st.ListSecretStores(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, v := range stores {
		d.SecretStores = append(d.SecretStores, v.SecretStoreFields)
	}

	creds, err := st.ListCredentials(ctx, q)
	if err != nil {
		return nil, err
	}
	credName := map[int64]string{}
	for _, c := range creds {
		credName[c.ID] = c.Name
		// Never the secret: an export is a file that gets mailed and committed.
		d.Credentials = append(d.Credentials, Credential{Name: c.Name, Kind: c.Kind, Username: c.Username, Sudo: c.Sudo, AuthProtocol: c.AuthProtocol, PrivProtocol: c.PrivProtocol, Description: c.Description,
			Store: c.StoreName, StorePath: c.Path, StoreField: c.Field, PassphraseField: c.PassphraseField})
	}

	gateways, err := st.ListGateways(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, g := range gateways {
		d.Gateways = append(d.Gateways, g.GatewayInput)
	}

	paths, err := st.ListAccessPaths(ctx, q)
	if err != nil {
		return nil, err
	}
	pathName := map[int64]string{}
	for _, p := range paths {
		pathName[p.ID] = p.Name
		ap := AccessPath{Name: p.Name, Description: p.Description, Hops: []Hop{}}
		if len(gateways) > 0 {
			ap.Gateway = &p.GatewayName
		}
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

	// No limit: an export is all of it. Of one room, that is what is in its racks and the cooling units
	// and UPSes that stand on its plan.
	devices, _, err := st.ListDevices(ctx, q, store.DeviceFilter{RoomID: o.RoomID})
	if err != nil {
		return nil, err
	}
	// One that is drawn on the plans of two rooms, as a UPS that feeds both, is of the first of them,
	// and in the file of either: the objects and the power sources in it name it.
	if o.RoomID != 0 && len(tied) > 0 {
		more, _, err := st.ListDevices(ctx, q, store.DeviceFilter{IDs: tied})
		if err != nil {
			return nil, err
		}
		for _, v := range more {
			if v.RackID == nil && !slices.ContainsFunc(devices, func(d model.Device) bool { return d.ID == v.ID }) {
				devices = append(devices, v)
			}
		}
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
		if me, ok := store.PlacementOf(&v); ok {
			for _, other := range mounted[*v.RackID] {
				if store.Overlaps(me, other) {
					force = true
					break
				}
			}
			mounted[*v.RackID] = append(mounted[*v.RackID], me)
		}
		dev := Device{Name: v.Name, Force: force, Kind: v.Kind, Status: v.Status, Face: v.Face, Bays: v.Bays, Bay: v.Bay, SSHPort: v.SSHPort,
			BMCProtocol: v.BMCProtocol, BMCTLS: v.BMCTLS, Hostname: v.RecordedHostname, Manufacturer: v.RecordedManufacturer,
			Model: v.RecordedModel, Serial: v.RecordedSerial, AssetTag: v.AssetTag, Description: v.Description, Tags: v.Tags,
			PositionU: v.PositionU, WeightKG: v.WeightKG, CollectIntervalMin: v.CollectIntervalMin, Credentials: own[v.ID],
			BoughtOn: deref(v.BoughtOn), WarrantyEnds: deref(v.WarrantyEnds), SupportContract: v.SupportContract, SupportNumber: v.SupportNumber, Fields: v.Fields}
		h, fd, ce := v.HeightU, v.FullDepth, v.CollectEnabled
		dev.HeightU, dev.FullDepth, dev.CollectEnabled = &h, &fd, &ce
		// A server has no rating, and its file does not say it has one phase.
		if v.Kind == "pdu" {
			dev.PDUVolts, dev.PDUAmps, dev.PDUPhases, dev.PDUOutlets = v.PDUVolts, v.PDUAmps, v.PDUPhases, v.PDUOutlets
		}
		dev.PanelPorts, dev.BMCSSHPort, dev.SerialLog, dev.PowerInlets = v.PanelPorts, v.BMCSSHPort, v.SerialLog, v.PowerInlets
		if v.StandSide != "auto" {
			dev.StandSide = v.StandSide
		}
		if v.RoleID != nil {
			dev.Role = roleName[*v.RoleID]
		}
		if v.TeamID != nil {
			dev.Team = teamName[*v.TeamID]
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
		// A device that is not read over SNMP, as most servers, says nothing of it.
		if v.SNMPAddress != nil {
			dev.SNMPAddress = *v.SNMPAddress
		}
		if on := v.SNMPEnabled; on || dev.SNMPAddress != "" {
			dev.SNMPEnabled = &on
		}
		if v.AccessPathID != nil {
			dev.AccessPath = pathName[*v.AccessPathID]
		}
		if v.BMCAccessPathID != nil {
			dev.BMCAccessPath = pathName[*v.BMCAccessPathID]
		}
		d.Devices = append(d.Devices, dev)
	}

	cables, _, err := st.ListCables(ctx, q, store.CableFilter{RoomID: o.RoomID})
	if err != nil {
		return nil, err
	}
	inFile := map[string]bool{}
	for _, v := range d.Devices {
		inFile[v.Name] = true
	}
	for _, c := range cables {
		// Of one room, the cables between its devices, also one to a UPS of its plan that is in no
		// rack: one that leaves it has an end that the file does not. One whose other end is not on
		// record is in the room it starts in.
		if o.RoomID != 0 && (!inFile[c.A.DeviceName] || c.B != nil && !inFile[c.B.DeviceName]) {
			continue
		}
		out := Cable{Kind: c.Kind, Status: c.Status, LengthM: c.LengthM, Color: c.Color, Label: c.Label,
			Description: c.Description, A: End{c.A.DeviceName, c.A.Port}}
		if c.B != nil {
			out.B = &End{c.B.DeviceName, c.B.Port}
		}
		d.Cables = append(d.Cables, out)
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
		px := Prefix{CIDR: p.CIDR, Name: p.Name, VLAN: p.VLAN, VLANName: p.VLANName, Gateway: p.Gateway, DHCPStart: p.DHCPStart, DHCPEnd: p.DHCPEnd, DNS: p.DNS, Description: p.Description}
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
	if err := exportReservations(ctx, st, q, d, o.RoomID); err != nil {
		return nil, err
	}
	if err := exportLife(ctx, st, q, d, o.RoomID); err != nil {
		return nil, err
	}
	if err := exportFirmware(ctx, st, q, d, o.RoomID); err != nil {
		return nil, err
	}
	if err := exportFields(ctx, st, q, d, o.RoomID); err != nil {
		return nil, err
	}
	if err := exportPower(ctx, st, q, d, o.RoomID, func(id int64) (string, string) { return roomOf[id].site, roomOf[id].room }); err != nil {
		return nil, err
	}
	if o.RoomID != 0 {
		d.roomAlone()
	}
	return d, nil
}

// roomAlone takes out of the file of one room what belongs to the whole installation: how its
// devices are reached (credentials and the paths to them), the networks, and the roles and teams none
// of its devices and racks has. The file is for another installation, or for someone to look at.
func (d *Document) roomAlone() {
	d.SecretStores, d.Credentials, d.Gateways, d.AccessPaths, d.CredentialRules, d.Prefixes, d.Reservations = nil, nil, nil, nil, nil, nil, nil
	used, teams := map[string]bool{}, map[string]bool{}
	for _, k := range d.Racks {
		teams[deref(k.Team)] = true
	}
	inFile := map[string]bool{}
	for i := range d.Devices {
		v := &d.Devices[i]
		v.AccessPath, v.BMCAccessPath, v.Credentials = "", "", nil
		used[v.Role], teams[v.Team] = true, true
		inFile[v.Name] = true
	}
	d.Roles = slices.DeleteFunc(d.Roles, func(r Role) bool { return !used[r.Name] })
	d.Teams = slices.DeleteFunc(d.Teams, func(t Team) bool { return !teams[t.Name] })
	// An object that stands for a device in a rack of another room stands for none in the file, as
	// a source's UPS does (exportPower): the name would lead nowhere in another installation, or to
	// another device of that name.
	for i := range d.RoomObjects {
		if o := &d.RoomObjects[i]; !inFile[o.Device] {
			o.Device, o.Probe = "", ""
		}
	}
}
