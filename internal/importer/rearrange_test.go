package importer

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// end is one end of a cable as NetBox has it.
func end(id int64, name, port string) []nbTermination {
	e := nbTermination{ObjectType: "dcim.interface", ObjectID: id * 10}
	e.Object.Name, e.Object.Device = port, &nbRef{ID: id, Name: name}
	return []nbTermination{e}
}

// blade gives the NetBox one more device, in a bay of a chassis.
func (f *followed) blade(id int64, name string, chassis int64, bay string) {
	f.add(id, name, 0)
	d := &f.nb.devices[len(f.nb.devices)-1]
	d.Position, d.Face = nil, nil
	d.Parent = &struct {
		ID        int64 `json:"id"`
		DeviceBay nbRef `json:"device_bay"`
	}{chassis, nbRef{ID: id, Name: bay}}
}

// rows writes a query's rows, a line each with a space between the columns.
func (f *followed) rows(query string) string {
	f.t.Helper()
	list, err := f.st.Read().QueryContext(context.Background(), query)
	if err != nil {
		f.t.Fatal(err)
	}
	defer list.Close()
	var out []string
	for list.Next() {
		var line string
		if err := list.Scan(&line); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, line)
	}
	if err := list.Err(); err != nil {
		f.t.Fatal(err)
	}
	return strings.Join(out, "\n")
}

const (
	wherePlaced = "SELECT d.id || ' ' || d.name || ' ' || ifnull(r.name, '-') || ' ' || ifnull(d.position_u, 0) || ' ' || d.bay || '/' || d.bays FROM devices d LEFT JOIN racks r ON r.id = d.rack_id ORDER BY d.id"
	whereRack   = "SELECT d.name || ' ' || r.id || ' ' || r.name FROM devices d JOIN racks r ON r.id = d.rack_id ORDER BY d.id"
	wherePlug   = "SELECT e.cable_id || ' ' || e.side || ' ' || d.name || ' ' || e.port FROM cable_ends e JOIN devices d ON d.id = e.device_id ORDER BY e.cable_id, e.side"
)

// Things that change places with each other in NetBox do so here, in one run and as the same things
// as before. Nothing else is said to have changed, and the next run has nothing to do.
func TestFollowChangesPlaces(t *testing.T) {
	for _, c := range []struct {
		name string
		// before prepares the NetBox for the first run, and change is what is done in it after.
		before, change func(f *followed)
		changes        []string
		query, want    string
	}{
		{"units", nil, func(f *followed) {
			f.nb.devices[0].Position, f.nb.devices[1].Position = ptr(12.0), ptr(10.0)
		}, []string{"device cn01 updated place A01 U10>A01 U12", "device cn02 updated place A01 U12>A01 U10"},
			wherePlaced, "1 cn01 A01 12 1/1\n2 cn02 A01 10 1/1\n3 cn03 A01 20 1/1"},
		{"units and heights", func(f *followed) {
			// Two units of one are where one of two units was, and the other way round.
			f.nb.types = append(f.nb.types, nbDeviceType{ID: 2, Slug: "small", Model: "Small", UHeight: 1, IsFullDepth: true})
			f.nb.devices[1].DeviceType.ID, f.nb.devices[2].DeviceType.ID, f.nb.devices[2].Position = 2, 2, ptr(13.0)
		}, func(f *followed) {
			f.nb.devices[0].Position, f.nb.devices[1].Position, f.nb.devices[2].Position = ptr(12.0), ptr(10.0), ptr(11.0)
		}, nil, wherePlaced, "1 cn01 A01 12 1/1\n2 cn02 A01 10 1/1\n3 cn03 A01 11 1/1"},
		{"names", nil, func(f *followed) {
			f.nb.devices[0].Name, f.nb.devices[1].Name = ptr("cn02"), ptr("cn01")
		}, []string{"device cn02 updated name cn01>cn02", "device cn01 updated name cn02>cn01"},
			wherePlaced, "1 cn02 A01 10 1/1\n2 cn01 A01 12 1/1\n3 cn03 A01 20 1/1"},
		{"three names, and the units of two of them", nil, func(f *followed) {
			f.nb.devices[0].Name, f.nb.devices[1].Name, f.nb.devices[2].Name = ptr("cn02"), ptr("cn03"), ptr("cn01")
			f.nb.devices[0].Position, f.nb.devices[2].Position = ptr(20.0), ptr(10.0)
		}, nil, wherePlaced, "1 cn02 A01 20 1/1\n2 cn03 A01 12 1/1\n3 cn01 A01 10 1/1"},
		{"addresses", nil, func(f *followed) {
			a, b := &f.nb.devices[0], &f.nb.devices[1]
			a.PrimaryIP4, b.PrimaryIP4 = b.PrimaryIP4, a.PrimaryIP4
		}, nil, "SELECT name || ' ' || host_ip FROM devices ORDER BY id", "cn01 192.0.2.22\ncn02 192.0.2.21\ncn03 192.0.2.23"},
		{"bays", func(f *followed) {
			f.add(40, "chassis", 30)
			f.nb.devices[3].Bays = 4
			f.blade(41, "n1", 40, "Bay 1")
			f.blade(42, "n2", 40, "Bay 2")
		}, func(f *followed) {
			f.nb.devices[4].Parent.DeviceBay.Name, f.nb.devices[5].Parent.DeviceBay.Name = "Bay 2", "Bay 1"
		}, nil, wherePlaced + " LIMIT 2 OFFSET 4", "5 n1 A01 30 2/4\n6 n2 A01 30 1/4"},
		{"a new one in the place of one that moves into another's", nil, func(f *followed) {
			f.nb.devices[0].Position, f.nb.devices[1].Position = ptr(12.0), ptr(30.0)
			f.add(24, "cn04", 10)
		}, nil, wherePlaced, "1 cn01 A01 12 1/1\n2 cn02 A01 30 1/1\n3 cn03 A01 20 1/1\n4 cn04 A01 10 1/1"},
		{"cables", func(f *followed) {
			f.nb.cables = append(f.nb.cables, nbCable{ID: 32, Type: "cat6", Status: nbChoice{"connected"}, A: end(21, "cn01", "eth1"), B: end(22, "cn02", "eth1"), Label: "c2"})
		}, func(f *followed) {
			f.nb.cables[0].B, f.nb.cables[1].B = f.nb.cables[1].B, f.nb.cables[0].B
		}, nil, wherePlug, "1 a cn01 eth0\n1 b cn02 eth1\n2 a cn01 eth1\n2 b cn02 eth0"},
		{"racks", nil, func(f *followed) {
			f.nb.racks[0].Name, f.nb.racks[1].Name = "A02", "A01"
			for i := range f.nb.devices {
				f.nb.devices[i].Rack.Name = "A02"
			}
		}, nil, wherePlaced, "1 cn01 A02 10 1/1\n2 cn02 A02 12 1/1\n3 cn03 A02 20 1/1"},
		{"racks that swap names, the devices going with the names", nil, func(f *followed) {
			f.nb.racks[0].Name, f.nb.racks[1].Name = "A02", "A01"
			for i := range f.nb.devices {
				f.nb.devices[i].Rack = &nbRef{ID: 8, Name: "A01"}
			}
		}, nil, whereRack, "cn01 2 A01\ncn02 2 A01\ncn03 2 A01"},
		// The old one is renamed, a new one has its name, and the devices go into it. The new one's
		// number is not asked: a server does not give again one that a rolled back try took, and the
		// first try is refused while the old one still has the name.
		{"a rack replaced under its name", nil, func(f *followed) {
			old := f.nb.racks[0]
			f.nb.racks[0].Name, old.ID = "A01-old", 70
			f.nb.racks = append(f.nb.racks, old)
			for i := range f.nb.devices {
				f.nb.devices[i].Rack = &nbRef{ID: 70, Name: "A01"}
			}
		}, nil, `SELECT d.name || ' ' || r.name FROM devices d JOIN racks r ON r.id = d.rack_id
			UNION ALL SELECT 'first ' || name FROM racks WHERE id = 1 ORDER BY 1`, "cn01 A01\ncn02 A01\ncn03 A01\nfirst A01-old"},
		{"a room replaced under its name", nil, func(f *followed) {
			f.nb.locations[0].Name = "Hall (closed)"
			f.nb.locations = append(f.nb.locations, nbLocation{ID: 66, Name: "Hall", Site: f.nb.locations[0].Site})
			for i := range f.nb.racks {
				f.nb.racks[i].Location = &nbRef{ID: 66, Name: "Hall"}
			}
		}, nil, "SELECT k.name || ' ' || m.id || ' ' || m.name FROM racks k JOIN rooms m ON m.id = k.room_id ORDER BY k.id", "A01 2 Hall\nA02 2 Hall"},
		// The old machine leaves its rack, and the cable and the address go to the new one.
		{"a device replaced under its name", func(f *followed) {
			f.nb.addresses[0].AssignedObjectType = ptr("dcim.interface")
			f.nb.addresses[0].AssignedObject = &struct {
				Device *nbRef `json:"device"`
			}{&nbRef{ID: 21, Name: "cn01"}}
		}, func(f *followed) {
			f.add(99, "cn01", 10)
			f.nb.devices[0].Name, f.nb.devices[0].Rack, f.nb.devices[0].Position, f.nb.devices[0].Face = ptr("cn01-old"), nil, nil, nil
			f.nb.cables[0].A = end(99, "cn01", "eth0")
			f.nb.addresses[0].AssignedObject.Device = &nbRef{ID: 99, Name: "cn01"}
		}, nil, `SELECT 'plug ' || e.side || ' ' || d.id || ' ' || d.name FROM cable_ends e JOIN devices d ON d.id = e.device_id
			UNION ALL SELECT 'reserved ' || d.id || ' ' || d.name FROM ip_reservations r JOIN devices d ON d.id = r.device_id ORDER BY 1`,
			"plug a 4 cn01\nplug b 2 cn02\nreserved 4 cn01"},
		// Racks are taken in before devices.
		{"a rack made lower as a device in it moves down", func(f *followed) {
			f.nb.devices[2].Position = ptr(41.0)
		}, func(f *followed) {
			f.nb.racks[0].UHeight, f.nb.devices[2].Position = 24, ptr(22.0)
		}, nil, "SELECT name || ' ' || height_u FROM racks UNION ALL SELECT name || ' ' || position_u FROM devices ORDER BY 1",
			"A01 24\nA02 42\ncn01 10\ncn02 12\ncn03 22"},
		{"sites, rooms, roles, networks and reserved addresses", func(f *followed) {
			s2 := nbRef{ID: 2, Name: "S2"}
			f.nb.sites = append(f.nb.sites, nbSite{ID: 2, Name: "S2"})
			f.nb.locations = append(f.nb.locations, nbLocation{ID: 6, Name: "Annex", Site: f.nb.locations[0].Site}, nbLocation{ID: 9, Name: "Hall", Site: s2})
			f.nb.roles = append(f.nb.roles, nbRole{ID: 4, Name: "Storage", Slug: "storage"})
			f.nb.prefixes = append(f.nb.prefixes, nbPrefix{ID: 42, Prefix: "198.51.100.0/24"})
			f.nb.addresses = append(f.nb.addresses, nbAddress{ID: 52, Address: "192.0.2.201/24", Status: nbChoice{"reserved"}, DNSName: "two.example.net"})
		}, func(f *followed) {
			n := f.nb
			n.sites[0].Name, n.sites[1].Name = "S2", "S1"
			n.locations[0].Name, n.locations[1].Name = "Annex", "Hall"
			n.roles[0].Name, n.roles[1].Name = "Storage", "Compute"
			n.prefixes[0].Prefix, n.prefixes[1].Prefix = n.prefixes[1].Prefix, n.prefixes[0].Prefix
			n.addresses[0].Address, n.addresses[1].Address = n.addresses[1].Address, n.addresses[0].Address
		}, nil, `SELECT 'room ' || r.id || ' ' || s.name || '/' || r.name FROM rooms r JOIN sites s ON s.id = r.site_id
			UNION ALL SELECT 'role ' || id || ' ' || name FROM device_roles UNION ALL SELECT 'prefix ' || id || ' ' || cidr FROM prefixes
			UNION ALL SELECT 'reservation ' || name || ' ' || address FROM ip_reservations ORDER BY 1`,
			"prefix 1 198.51.100.0/24\nprefix 2 192.0.2.0/24\nreservation two.example.net 192.0.2.200\nreservation vip.example.net 192.0.2.201\n" +
				"role 1 Storage\nrole 2 Compute\nroom 1 S2/Annex\nroom 2 S2/Hall\nroom 3 S1/Hall"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := follow(t, small())
			if c.before != nil {
				c.before(f)
			}
			f.good()
			c.change(f)
			// Everything or nothing has to take it too.
			f.whole = true
			f.good()
			if c.changes != nil {
				f.want("changes", f.changes(), c.changes...)
			}
			f.want("kept", f.kept())
			got := f.rows(c.query)
			if got != c.want {
				t.Errorf("got\n%s\nwant\n%s", got, c.want)
			}
			if f.good(); f.changed != 0 || f.rep.ChangesTotal+f.rep.KeptTotal+f.rep.GoneTotal != 0 {
				t.Errorf("not settled: %d items, %q, %q", f.changed, f.changes(), f.kept())
			}
		})
	}
}

// What really is in the way stays in it: the one that wants its place is refused, with those that
// wait for that one's, and all the others still change places.
func TestFollowStuck(t *testing.T) {
	f := follow(t, small())
	for i := range 4 {
		f.add(int64(24+i), fmt.Sprint("cn0", 4+i), float64(22+2*i))
	}
	f.good()
	run(t, f.st, &Document{Format: Format, Version: Version, Devices: []Device{
		{Name: "mine", Site: "S1", Room: "Hall", Rack: "A01", PositionU: ptr(int64(40)), HeightU: ptr(int64(1))}}}, Options{})
	was := f.rows(wherePlaced)
	d := f.nb.devices
	// cn01 and cn02 change places. cn03 wants the unit of a device that a person added, cn04 that of
	// cn03, cn05 that of cn04, and cn06 has another serial beside the unit of cn05.
	d[0].Position, d[1].Position = ptr(12.0), ptr(10.0)
	d[2].Position, d[3].Position, d[4].Position, d[5].Position, d[5].Serial = ptr(40.0), ptr(20.0), ptr(22.0), ptr(24.0), "SN-6"
	for range 2 {
		res := f.run()
		var got []string
		for _, p := range res.Problems {
			got = append(got, p.Key+" "+p.Code)
		}
		f.want("refused", got, "cn03 overlap", "cn04 overlap", "cn05 overlap", "cn06 overlap")
		if c := res.Counts["device"]; c.Created != 0 || c.Updated+c.Unchanged != 3 {
			t.Errorf("%s", asJSON(t, c))
		}
	}
	want := strings.Replace(strings.Replace(strings.Replace(was, "A01 10 ", "A01 x ", 1), "A01 12 ", "A01 10 ", 1), "A01 x ", "A01 12 ", 1)
	if got := f.rows(wherePlaced); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if f.device("cn06").RecordedSerial != "" {
		t.Error("half of cn06 went in")
	}
	// The person makes room.
	f.edit("mine", func(in *model.DeviceInput) { in.PositionU = ptr(int64(1)) })
	f.good()
	if *f.device("cn03").PositionU != 40 || *f.device("cn06").PositionU != 24 || f.device("cn06").RecordedSerial != "SN-6" {
		t.Errorf("%s", f.rows(wherePlaced))
	}
}

// A device that was only out of the way for a moment is not one whose secrets go elsewhere: it waits
// for no admin. One that has another address does.
func TestFollowMovedIsConfirmed(t *testing.T) {
	f := follow(t, small())
	f.good()
	f.write(func(tx *sql.Tx) error {
		ctx := context.Background()
		id, err := f.st.CreateCredential(ctx, tx, &model.CredentialInput{Name: "hall", Kind: "ssh_password", Username: "x", Sudo: "none"})
		if err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO credential_rules (credential_id, purpose, match, value, created_at, updated_at) SELECT ?, 'ssh', 'room', room_id, 1, 1 FROM racks WHERE name = 'A01'", id); err != nil {
			return err
		}
		_, err = tx.Exec("UPDATE devices SET reach_unconfirmed = 0")
		return err
	})
	a, b, c := &f.nb.devices[0], &f.nb.devices[1], &f.nb.devices[2]
	a.Position, b.Position = b.Position, a.Position
	f.good()
	if got := f.rows("SELECT name FROM devices WHERE reach_unconfirmed = 1"); got != "" {
		t.Errorf("wait for an admin after a move: %s", got)
	}
	b.PrimaryIP4, c.PrimaryIP4 = c.PrimaryIP4, b.PrimaryIP4
	f.good()
	if got := f.rows("SELECT name FROM devices WHERE reach_unconfirmed = 1 ORDER BY name"); got != "cn02\ncn03" {
		t.Errorf("wait for an admin after changing addresses: %q", got)
	}
}

// A row of devices that each take the next one's name, as after one was put in at the front, goes in
// at once. Turn by turn it would be one device in each.
func TestFollowLongRow(t *testing.T) {
	f := follow(t, small())
	f.nb.cables = nil
	for i := range 150 {
		f.add(int64(1000+i), fmt.Sprintf("node%04d", i+1), 0)
		d := &f.nb.devices[len(f.nb.devices)-1]
		d.Rack, d.Position, d.Face = nil, nil, nil
	}
	f.good()
	for i := range 150 {
		f.nb.devices[3+i].Name = ptr(fmt.Sprintf("node%04d", i+2))
	}
	f.good()
	if c := len(f.audits); c != 150 {
		t.Errorf("%d entries in the audit log", c)
	}
	if f.good(); f.rep.ChangesTotal+f.rep.KeptTotal != 0 {
		t.Errorf("%d changes, %d kept", f.rep.ChangesTotal, f.rep.KeptTotal)
	}
}

// A row that pushes itself along with its last one stuck is refused at once, and not one in each
// turn, which for long rows used up the turns: what had nothing to do with it was refused too.
func TestFollowLongStuckRow(t *testing.T) {
	f := follow(t, small())
	f.nb.cables = nil
	const n = 400
	for i := range n {
		f.add(int64(1000+i), fmt.Sprintf("node%04d", i+1), 0)
		d := &f.nb.devices[len(f.nb.devices)-1]
		d.Rack, d.Position, d.Face = nil, nil, nil
	}
	f.good()
	run(t, f.st, &Document{Format: Format, Version: Version, Devices: []Device{{Name: fmt.Sprintf("node%04d", n+1)}}}, Options{})
	for i := range n {
		f.nb.devices[3+i].Name = ptr(fmt.Sprintf("node%04d", i+2))
	}
	f.nb.devices[0].Position, f.nb.devices[1].Position = ptr(12.0), ptr(10.0)
	res := f.run()
	if len(res.Problems) != n || *f.device("cn01").PositionU != 12 || *f.device("cn02").PositionU != 10 {
		t.Errorf("%d refused, cn01 at %d and cn02 at %d; want %d, 12 and 10", len(res.Problems), *f.device("cn01").PositionU, *f.device("cn02").PositionU, n)
	}
}

// A cable that loses an end in NetBox keeps the other one, also when that was its second, and the
// port that is free takes another cable.
func TestFollowCableLosesAnEnd(t *testing.T) {
	for _, first := range []bool{true, false} {
		f := follow(t, small())
		f.good()
		want := "1 a cn01 eth0"
		if first {
			f.nb.cables[0].A, want = nil, "1 a cn02 eth0"
		} else {
			f.nb.cables[0].B = nil
		}
		f.good()
		if got := f.rows(wherePlug); got != want {
			t.Errorf("one end taken off, the first %v: %q, want %q", first, got, want)
		}
		f.nb.cables = append(f.nb.cables, nbCable{ID: 32, Type: "cat6", Status: nbChoice{"connected"}, A: end(23, "cn03", "eth0"), B: end(21, "cn01", "eth0")})
		if first {
			f.good()
			if got := f.rows(wherePlug); got != "1 a cn02 eth0\n2 a cn03 eth0\n2 b cn01 eth0" {
				t.Errorf("the free port: %q", got)
			}
		}
	}
}

// A rack that NetBox has in another location gets a place of its own in the room there, which is made
// larger for it, and one that a person moved on the plan stays where it was put.
func TestFollowRackToAnotherRoom(t *testing.T) {
	f := follow(t, small())
	site := f.nb.locations[0].Site
	annex := &nbRef{ID: 6, Name: "Annex"}
	f.nb.locations = append(f.nb.locations, nbLocation{ID: 6, Name: "Annex", Site: site})
	f.nb.racks = append(f.nb.racks, nbRack{ID: 9, Name: "B01", Site: site, Location: annex, Status: nbChoice{"active"}, UHeight: 42})
	f.good()
	f.write(func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE racks SET x_mm = 30000, y_mm = 20000, version = version + 1 WHERE name = 'A02'")
		return err
	})
	const places = "SELECT m.name || ' ' || k.name || ' ' || k.x_mm || ',' || k.y_mm FROM racks k JOIN rooms m ON m.id = k.room_id ORDER BY k.name"
	// A change of another field leaves it there.
	f.nb.racks[1].Description = "spare"
	f.good()
	if got := f.rows(places); got != "Hall A01 1200,1200\nHall A02 30000,20000\nAnnex B01 1200,1200" {
		t.Fatalf("%s", got)
	}
	f.nb.racks[0].Location, f.nb.racks[1].Location = annex, annex
	f.good()
	f.want("moved", f.changes(), "rack S1/Annex/A01 updated room Hall>Annex", "rack S1/Annex/A02 updated room Hall>Annex")
	if got := f.rows(places); got != "Annex A01 1200,3600\nAnnex A02 1800,3600\nAnnex B01 1200,1200" {
		t.Errorf("%s", got)
	}
	if got := f.rows("SELECT m.name FROM racks k JOIN rooms m ON m.id = k.room_id WHERE k.x_mm + k.width_mm > m.width_mm OR k.y_mm + k.depth_mm > m.depth_mm"); got != "" {
		t.Errorf("a rack is outside the room: %s", got)
	}
}

// A cable on record from its other end is the same cable, also for what changes of it later.
func TestFollowCableTheOtherWay(t *testing.T) {
	f := follow(t, small())
	f.nb.cables = append(f.nb.cables, nbCable{ID: 32, Type: "cat6", Status: nbChoice{"connected"}, A: end(21, "cn01", "eth1")})
	run(t, f.st, &Document{Format: Format, Version: Version, Devices: []Device{{Name: "cn01"}, {Name: "cn02"}, {Name: "sw"}},
		Cables: []Cable{{A: End{"cn02", "eth0"}, B: &End{"cn01", "ETH0"}, Kind: "copper"}, {A: End{"sw", "7"}, B: &End{"cn01", "eth1"}, Kind: "copper"}}}, Options{})
	for range 2 {
		f.good()
		for _, s := range f.kept() {
			if strings.HasPrefix(s, "cable ") {
				t.Errorf("a difference: %s", s)
			}
		}
	}
	if got := f.rows("SELECT label FROM cables ORDER BY id"); got != "c1\n" {
		t.Errorf("not filled: %q", got)
	}
	// One end moves: the one it is here, whichever side that is.
	f.nb.cables[0].B = end(22, "cn02", "eth7")
	f.good()
	f.want("moved", f.changes(), "cable cn01 eth0 - cn02 eth7 updated a cn02 eth0>cn02 eth7")
	// Both do, and both are NetBox's.
	f.nb.cables[0].A, f.nb.cables[0].B = end(23, "cn03", "eth0"), end(22, "cn02", "eth8")
	f.good()
	if got := f.rows(wherePlug); got != "1 a cn03 eth0\n1 b cn02 eth8\n2 a sw 7\n2 b cn01 eth1" {
		t.Errorf("%s", got)
	}
	// Turned round in NetBox it is as it was.
	f.nb.cables[0].A, f.nb.cables[0].B = f.nb.cables[0].B, f.nb.cables[0].A
	if f.good(); f.rep.ChangesTotal != 0 {
		t.Errorf("%q", f.changes())
	}
}

// A chassis with devices in its bays takes no units of its own, and one that was here before its
// NetBox was followed is no different for it.
func TestFollowChassis(t *testing.T) {
	f := follow(t, small())
	f.add(40, "chassis", 30)
	f.nb.devices[3].Bays = 4
	f.blade(41, "n1", 40, "Bay 1")
	run(t, f.st, f.nb.convert().Document, Options{})
	for _, f.wins = range []bool{false, true} {
		f.good()
		f.want("kept", f.kept())
		f.want("changes", f.changes())
	}
	f.nb.devices[3].Position = ptr(31.0)
	f.good()
	f.want("moved by one", f.changes(), "device n1 updated place A01 U30 1/4>A01 U31 1/4")
}

// A reserved address whose device was deleted here gets it back with the device.
func TestFollowReservationOfDeleted(t *testing.T) {
	f := follow(t, small())
	f.nb.addresses[0].AssignedObjectType = ptr("dcim.interface")
	f.nb.addresses[0].AssignedObject = &struct {
		Device *nbRef `json:"device"`
	}{&nbRef{ID: 22, Name: "cn02"}}
	f.good()
	f.write(func(tx *sql.Tx) error {
		d := f.device("cn02")
		return f.st.DeleteDevice(context.Background(), tx, d.ID, d.Version, true)
	})
	f.good()
	f.want("without it", f.kept(), "reservation 192.0.2.200 device |cn02")
	f.wins = true
	f.good()
	if got := f.rows("SELECT d.name FROM ip_reservations r JOIN devices d ON d.id = r.device_id"); got != "cn02" {
		t.Errorf("the address is of %q", got)
	}
}

// The weight of a device and the weight a rack can carry follow NetBox as any other field, also over
// what an import before there were weights left without one.
func TestFollowWeights(t *testing.T) {
	f := follow(t, small())
	run(t, f.st, f.nb.convert().Document, Options{})
	f.good()
	kg := &nbChoice{"kg"}
	f.nb.types[0].Weight, f.nb.types[0].WeightUnit = ptr(30.5), kg
	f.nb.racks[0].MaxWeight, f.nb.racks[0].WeightUnit = ptr(1000.0), kg
	f.good()
	f.want("filled in", f.changes(), "rack S1/Hall/A01 updated max_weight_kg >1000", "device_model Dell R650 updated weight_kg >30.5", "device cn01 updated weight_kg >30.5", "device cn02 updated weight_kg >30.5", "device cn03 updated weight_kg >30.5")
	// One that a person weighed stays, the others are corrected.
	f.edit("cn02", func(in *model.DeviceInput) { in.WeightKG = ptr(28.0) })
	f.nb.types[0].Weight, f.nb.racks[0].MaxWeight = ptr(31.0), ptr(900.0)
	f.good()
	f.want("a person's", f.kept(), "device cn02 weight_kg 28|31")
	if got := f.rows("SELECT count(*) || '' FROM devices WHERE weight_kg = 31"); got != "2" || f.rep.ChangesTotal != 4 {
		t.Errorf("%s corrected, %q", got, f.changes())
	}
	// And they go as NetBox empties them.
	f.nb.types[0].Weight, f.nb.racks[0].MaxWeight = nil, nil
	f.good()
	if got := f.rows("SELECT name FROM devices WHERE weight_kg IS NOT NULL UNION ALL SELECT name FROM racks WHERE max_weight_kg IS NOT NULL"); got != "cn02" {
		t.Errorf("still have one: %s", got)
	}
	if f.good(); f.changed != 0 || f.rep.ChangesTotal+f.rep.KeptTotal != 0 {
		t.Errorf("%q, %q", f.changes(), f.kept())
	}
}
