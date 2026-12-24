package importer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/importer/netboxtest"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// followed is an installation that follows a NetBox, whose objects the test changes between runs.
type followed struct {
	t  *testing.T
	st *store.Store
	nb *netboxData
	// id is the stored NetBox that the items are kept for.
	id int64
	// How the next run is made.
	wins, moved, whole bool
	mode               string
	now                model.Millis
	rep                FollowReport
	changed            int
	audits             []string
}

// small is a NetBox with one site, one location, two racks and three devices in the first of them,
// cabled, with a prefix and a reserved address. Its objects are written as NetBox answers them.
func small() *netboxData {
	site, room := nbRef{ID: 1, Name: "S1"}, &nbRef{ID: 5, Name: "Hall"}
	dev := func(id int64, name string, unit float64) nbDevice {
		return nbDevice{ID: id, Name: ptr(name), DeviceType: nbDeviceType{ID: 1, Slug: "r650", Model: "R650", Manufacturer: nbRef{ID: 1, Name: "Dell"}}, Role: &nbRef{ID: 3, Name: "Compute", Slug: "compute"},
			Status: nbChoice{"active"}, Site: site, Rack: &nbRef{ID: 7, Name: "A01"}, Position: ptr(unit), Face: &nbChoice{"front"},
			Serial: "SN-" + name, PrimaryIP4: &nbIP{Address: fmt.Sprintf("192.0.2.%d/24", id)}}
	}
	end := func(id int64, name, port string) []nbTermination {
		e := nbTermination{ObjectType: "dcim.interface", ObjectID: id * 10}
		e.Object.Name, e.Object.Device = port, &nbRef{ID: id, Name: name}
		return []nbTermination{e}
	}
	return &netboxData{version: "4.7.7",
		sites:     []nbSite{{ID: 1, Name: "S1", Description: "The site"}},
		locations: []nbLocation{{ID: 5, Name: "Hall", Site: site}},
		racks: []nbRack{{ID: 7, Name: "A01", Site: site, Location: room, Status: nbChoice{"active"}, UHeight: 42},
			{ID: 8, Name: "A02", Site: site, Location: room, Status: nbChoice{"active"}, UHeight: 42}},
		roles:     []nbRole{{ID: 3, Name: "Compute", Slug: "compute", Color: "607d8b"}},
		types:     []nbDeviceType{{ID: 1, Slug: "r650", Model: "R650", Manufacturer: nbRef{ID: 1, Name: "Dell"}, UHeight: 2, IsFullDepth: true}},
		devices:   []nbDevice{dev(21, "cn01", 10), dev(22, "cn02", 12), dev(23, "cn03", 20)},
		cables:    []nbCable{{ID: 31, Type: "cat6", Status: nbChoice{"connected"}, A: end(21, "cn01", "eth0"), B: end(22, "cn02", "eth0"), Label: "c1"}},
		prefixes:  []nbPrefix{{ID: 41, Prefix: "192.0.2.0/24", ScopeType: ptr("dcim.site"), Scope: &site, Description: "Servers"}},
		addresses: []nbAddress{{ID: 51, Address: "192.0.2.200/24", Status: nbChoice{"reserved"}, DNSName: "vip.example.net"}},
	}
}

func follow(t *testing.T, nb *netboxData) *followed {
	f := &followed{t: t, st: openStore(t), nb: nb, mode: "update", now: 1000}
	f.write(func(tx *sql.Tx) (err error) {
		f.id, err = f.st.CreateNetBox(context.Background(), tx, &model.NetBoxFields{Name: "nb", URL: "https://netbox.example.net", Partly: true})
		return err
	})
	return f
}

func (f *followed) write(do func(tx *sql.Tx) error) {
	f.t.Helper()
	if err := f.st.Write(context.Background(), do); err != nil {
		f.t.Fatal(err)
	}
}

// add gives the NetBox one more device like its first, with a name and unit of its own.
func (f *followed) add(id int64, name string, unit float64) {
	d := f.nb.devices[0]
	d.ID, d.Name, d.Position, d.Serial, d.PrimaryIP4 = id, &name, &unit, "", nil
	f.nb.devices = append(f.nb.devices, d)
}

// run makes one run over what the NetBox has now.
func (f *followed) run() *Result {
	f.t.Helper()
	return f.take(f.nb.convert())
}

// take makes one run over what was read, as the engine does, and keeps its report.
func (f *followed) take(read *NetBoxRead) *Result {
	f.t.Helper()
	ctx := context.Background()
	f.now += 1000
	var res *Result
	f.audits = nil
	err := f.st.Write(ctx, func(tx *sql.Tx) error {
		items, err := f.st.NetBoxItems(ctx, tx, f.id)
		if err != nil {
			return err
		}
		w := &Follow{Wins: f.wins, Moved: f.moved, Items: items, Has: read.Has, Now: f.now}
		env := Env{Store: f.st, Audit: func(_ *sql.Tx, entity, action string, _ int64, summary string, _, _ any) error {
			f.audits = append(f.audits, entity+" "+action+" "+summary)
			return nil
		}}
		if res, err = Apply(ctx, env, tx, read.Document, Options{Mode: f.mode, Partly: !f.whole, Lenient: true, Follow: w}); err != nil {
			return err
		}
		f.rep, f.changed = w.Report, len(w.Changed)
		if !res.Applied {
			return errRollback
		}
		var changed []*store.SourceItem
		for ref := range w.Changed {
			if it := w.Items[ref]; it != nil {
				changed = append(changed, it)
			}
		}
		return f.st.SaveNetBoxItems(ctx, tx, f.id, changed, w.Dropped)
	})
	if err != nil && !errors.Is(err, errRollback) {
		f.t.Fatal(err)
	}
	return res
}

// good is a run that took in everything.
func (f *followed) good() *Result {
	f.t.Helper()
	res := f.run()
	if !res.Applied || len(res.Problems) > 0 {
		f.t.Fatalf("%s", asJSON(f.t, res))
	}
	return res
}

func (f *followed) device(name string) *model.Device {
	f.t.Helper()
	ctx := context.Background()
	id, err := f.st.DeviceIDByName(ctx, f.st.Read(), name)
	if err != nil {
		f.t.Fatalf("%s: %v", name, err)
	}
	v, err := f.st.GetDevice(ctx, f.st.Read(), id)
	if err != nil {
		f.t.Fatal(err)
	}
	return v
}

// edit changes a device as a person does.
func (f *followed) edit(name string, do func(in *model.DeviceInput)) {
	f.t.Helper()
	v := f.device(name)
	f.write(func(tx *sql.Tx) error {
		d, err := f.st.GetStoredDevice(context.Background(), tx, v.ID)
		if err != nil {
			return err
		}
		do(&d.DeviceInput)
		return f.st.UpdateDevice(context.Background(), tx, v.ID, d.Version, &d.DeviceInput, false)
	})
}

// changes writes the report's changes short, as "device cn01 serial SN-1>SN-2".
func (f *followed) changes() []string {
	var out []string
	for _, c := range f.rep.Changes {
		s := c.Entity + " " + c.Key + " " + c.Did
		for _, v := range c.Fields {
			s += " " + v.Field + " " + v.From + ">" + v.To
		}
		out = append(out, s)
	}
	return out
}

// kept writes the report's differences short, as "device cn01 serial mine|theirs".
func (f *followed) kept() []string {
	var out []string
	for _, d := range f.rep.Kept {
		out = append(out, d.Entity+" "+d.Key+" "+d.Field+" "+d.Here+"|"+d.There)
	}
	return out
}

func (f *followed) want(what string, got []string, want ...string) {
	f.t.Helper()
	if !slices.Equal(got, want) {
		f.t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

func counted(res *Result) (created, updated, unchanged int) {
	for _, c := range res.Counts {
		created, updated, unchanged = created+c.Created, updated+c.Updated, unchanged+c.Unchanged
	}
	return
}

// The first run takes everything in, and one with nothing new changes nothing: not the things, not
// what is kept of them, and not the audit log.
func TestFollowTwice(t *testing.T) {
	f := follow(t, small())
	if c, u, n := counted(f.good()); c != 12 || u != 0 || n != 0 {
		t.Fatalf("created %d, updated %d, unchanged %d", c, u, n)
	}
	if d := f.device("cn01"); d.RecordedSerial != "SN-cn01" || *d.PositionU != 10 || d.RecordedModel != "R650" || *d.HostIP != "192.0.2.21" {
		t.Fatalf("%s", asJSON(t, d))
	}
	version := f.device("cn01").Version
	for range 2 {
		if c, u, n := counted(f.good()); c != 0 || u != 0 || n != 12 {
			t.Errorf("created %d, updated %d, unchanged %d", c, u, n)
		}
		if f.changed != 0 || len(f.audits) != 0 || f.rep.ChangesTotal != 0 || f.device("cn01").Version != version {
			t.Errorf("%d items changed, %q, %d changes", f.changed, f.audits, f.rep.ChangesTotal)
		}
	}
}

// What NetBox wrote is NetBox's to change until a person changes it; from then on it stays and is named.
func TestFollowWhoseField(t *testing.T) {
	f := follow(t, small())
	f.good()
	d := &f.nb.devices[0]
	d.Serial, d.Description = "SN-new", "from NetBox"
	f.edit("cn01", func(in *model.DeviceInput) { in.AssetTag, in.RecordedHostname = "mine", "cn01.example.net" })
	f.good()
	f.want("both sides changed other fields", f.changes(), "device cn01 updated serial SN-cn01>SN-new description >from NetBox")
	if v := f.device("cn01"); v.AssetTag != "mine" || v.RecordedHostname != "cn01.example.net" {
		t.Errorf("%s", asJSON(t, v))
	}
	// A person corrects the serial, and then NetBox changes its own again.
	f.edit("cn01", func(in *model.DeviceInput) { in.RecordedSerial = "SN-real" })
	f.good()
	f.want("a person's serial", f.kept(), "device cn01 serial SN-real|SN-new")
	d.Serial, d.AssetTag = "SN-newer", ptr("theirs")
	f.good()
	f.want("still the person's", f.kept(), "device cn01 serial SN-real|SN-newer", "device cn01 asset_tag mine|theirs")
	f.want("nothing else", f.changes())
	if res := f.good(); res.Counts["device"].Unchanged != 3 {
		t.Errorf("%s", asJSON(t, res.Counts))
	}
	f.want("named again every run", f.kept(), "device cn01 serial SN-real|SN-newer", "device cn01 asset_tag mine|theirs")
	// NetBox comes to say the same: it is the one who writes it from then on.
	d.Serial, d.AssetTag = "SN-real", ptr("mine")
	f.good()
	f.want("agreed", f.kept())
	d.Serial = "SN-last"
	f.good()
	f.want("NetBox's again", f.changes(), "device cn01 updated serial SN-real>SN-last")
	// And a person can give it back by writing what NetBox wrote.
	f.edit("cn01", func(in *model.DeviceInput) { in.RecordedSerial = "SN-odd" })
	d.Serial = "SN-x"
	f.good()
	f.edit("cn01", func(in *model.DeviceInput) { in.RecordedSerial = "SN-last" })
	f.good()
	f.want("given back", f.changes(), "device cn01 updated serial SN-last>SN-x")
}

// With NetBox winning, its word goes in also over a person's, and the fields it does not say stay.
func TestFollowNetBoxWins(t *testing.T) {
	f := follow(t, small())
	f.good()
	f.edit("cn01", func(in *model.DeviceInput) { in.RecordedSerial, in.Description = "SN-real", "mine" })
	f.good()
	f.wins = true
	// What the engine does when the setting is changed: everything is looked at again.
	f.write(func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE netbox_items SET version = 0")
		return err
	})
	f.good()
	f.want("won", f.changes(), "device cn01 updated serial SN-real>SN-cn01")
	f.want("won", f.kept())
	if v := f.device("cn01"); v.Description != "mine" {
		t.Errorf("a field that NetBox leaves empty: %q", v.Description)
	}
}

// What NetBox empties goes when NetBox wrote it and nobody changed it.
func TestFollowEmptied(t *testing.T) {
	f := follow(t, small())
	f.nb.devices[0].Description, f.nb.devices[1].Description, f.nb.devices[0].Tags = "a", "b", []nbTag{{"gpu"}}
	f.good()
	f.edit("cn02", func(in *model.DeviceInput) { in.Description = "mine" })
	for i := range f.nb.devices {
		d := &f.nb.devices[i]
		d.Description, d.Tags, d.Serial, d.Rack, d.Position, d.Face = "", nil, "", nil, nil, nil
	}
	f.good()
	f.want("emptied", f.changes(),
		"device cn01 updated place A01 U10> serial SN-cn01> description a> tags gpu>",
		"device cn02 updated place A01 U12> serial SN-cn02>",
		"device cn03 updated place A01 U20> serial SN-cn03>")
	if v := f.device("cn01"); v.RackID != nil || v.PositionU != nil || v.Status != "active" {
		t.Errorf("%s", asJSON(t, v))
	}
	if v := f.device("cn02"); v.Description != "mine" {
		t.Errorf("a person's description: %q", v.Description)
	}
	if f.good(); f.rep.ChangesTotal != 0 || f.rep.KeptTotal != 0 {
		t.Errorf("%s", asJSON(t, f.rep))
	}
}

// A thing is the same one under another name, on either side.
func TestFollowRenamed(t *testing.T) {
	f := follow(t, small())
	f.good()
	id := f.device("cn01").ID
	f.nb.devices[0].Name, f.nb.racks[0].Name, f.nb.sites[0].Name = ptr("gpu01"), "B01", "Seoul"
	for i := range f.nb.devices {
		f.nb.devices[i].Rack.Name = "B01"
	}
	f.good()
	f.want("renamed in NetBox", f.changes(), "site Seoul updated name S1>Seoul", "rack Seoul/Hall/B01 updated name A01>B01", "device gpu01 updated name cn01>gpu01")
	if f.device("gpu01").ID != id {
		t.Error("another device")
	}
	// Here a person names the rack and a device otherwise; what is in them still finds them.
	ctx := context.Background()
	f.edit("cn02", func(in *model.DeviceInput) { in.Name = "spare" })
	f.write(func(tx *sql.Tx) error {
		rack, err := f.st.GetRack(ctx, tx, *f.device("spare").RackID)
		if err != nil {
			return err
		}
		rack.Name = "Row B 1"
		return f.st.UpdateRack(ctx, tx, rack.ID, rack.Version, &rack.RackInput)
	})
	f.nb.devices[2].Position = ptr(30.0)
	f.nb.cables[0].Label = "c1b"
	f.add(24, "cn04", 34)
	f.good()
	f.want("what moved and came", f.changes(), "device cn03 updated place Row B 1 U20>Row B 1 U30", "device cn04 created", "cable gpu01 eth0 - cn02 eth0 updated label c1>c1b")
	f.want("the names given here", f.kept(), "rack Seoul/Hall/B01 name Row B 1|B01", "device cn02 name spare|cn02")
	if c := f.device("cn04"); c.RackName != "Row B 1" {
		t.Errorf("%s", asJSON(t, c))
	}
}

// What NetBox has no more stays and is named, since when, until it is deleted here too.
func TestFollowGone(t *testing.T) {
	f := follow(t, small())
	f.good()
	whole := f.nb.devices
	f.nb.devices, f.nb.cables = whole[:2], nil
	f.good()
	since := f.now
	gone := func() (out []string) {
		for _, g := range f.rep.Gone {
			out = append(out, fmt.Sprintf("%s %s %d", g.Entity, g.Key, g.Since-since))
		}
		return
	}
	f.want("gone", gone(), "cable cn01 eth0 - cn02 eth0 0", "device cn03 0")
	f.device("cn03")
	f.good()
	f.want("still since then", gone(), "cable cn01 eth0 - cn02 eth0 0", "device cn03 0")
	if f.changed != 0 {
		t.Errorf("%d items changed", f.changed)
	}
	// Back in NetBox, as it was.
	f.nb.devices = whole
	f.good()
	f.want("back", gone(), "cable cn01 eth0 - cn02 eth0 0")
	f.nb.devices = whole[:2]
	f.good()
	f.write(func(tx *sql.Tx) error {
		d := f.device("cn03")
		return f.st.DeleteDevice(context.Background(), tx, d.ID, d.Version, false)
	})
	f.good()
	f.want("deleted here too", gone(), "cable cn01 eth0 - cn02 eth0 0")
	// One that could not be carried over this time is in NetBox still.
	f.nb.devices[1].Name = nil
	if f.run(); f.rep.GoneTotal != 1 {
		t.Errorf("%s", asJSON(t, f.rep.Gone))
	}
}

// What a person deleted here does not come back, and what was in it goes on without it.
func TestFollowDeletedHere(t *testing.T) {
	f := follow(t, small())
	f.good()
	ctx := context.Background()
	f.write(func(tx *sql.Tx) error {
		d := f.device("cn02")
		if err := f.st.DeleteDevice(ctx, tx, d.ID, d.Version, true); err != nil {
			return err
		}
		for _, name := range []string{"cn01", "cn03"} {
			v, err := f.st.GetStoredDevice(ctx, tx, f.device(name).ID)
			if err != nil {
				return err
			}
			v.RackID, v.PositionU = nil, nil
			if err := f.st.UpdateDevice(ctx, tx, v.ID, v.Version, &v.DeviceInput, false); err != nil {
				return err
			}
		}
		rack, err := f.st.RackIDByName(ctx, tx, "S1", "Hall", "A01")
		if err != nil {
			return err
		}
		return f.st.DeleteRack(ctx, tx, rack, 1)
	})
	f.nb.devices[0].Serial = "SN-new"
	removed := func() (out []string) {
		for _, g := range f.rep.Removed {
			out = append(out, g.Entity+" "+g.Key)
		}
		return
	}
	for i := range 2 {
		f.good()
		f.want("not made again", removed(), "rack S1/Hall/A01", "device cn02", "cable cn01 eth0 - cn02 eth0")
		f.want("in no rack", f.kept(), "device cn01 place |A01 U10", "device cn03 place |A01 U20")
		if i == 0 {
			f.want("the rest goes on", f.changes(), "device cn01 updated serial SN-cn01>SN-new")
		}
	}
	// With NetBox winning everything is as it has it.
	f.wins = true
	f.good()
	if f.want("made again", removed()); f.device("cn01").RackName != "A01" || *f.device("cn02").PositionU != 12 {
		t.Errorf("%s", asJSON(t, f.rep))
	}
	f.wins = false
	if f.good(); f.rep.ChangesTotal+f.rep.KeptTotal != 0 {
		t.Errorf("%s", asJSON(t, f.rep))
	}
}

// Over what people recorded before, NetBox fills what is empty and leaves the rest.
func TestFollowOverRecords(t *testing.T) {
	f := follow(t, small())
	run(t, f.st, &Document{Format: Format, Version: Version,
		Sites: []Site{{Name: "s1"}}, Rooms: []Room{{Site: "s1", Name: "Hall"}},
		Racks:   []Rack{{Site: "s1", Room: "Hall", Name: "A01"}},
		Devices: []Device{{Name: "CN01", Kind: "storage", Status: "staged", Site: "s1", Room: "Hall", Rack: "A01", PositionU: ptr(int64(30)), Serial: "SN-mine"}, {Name: "cn02"}}}, Options{})
	res := f.good()
	if c := res.Counts["device"]; c.Created != 1 || c.Updated != 2 {
		t.Errorf("%s", asJSON(t, c))
	}
	f.want("a person's", f.kept(), "device cn01 status staged|active", "device cn01 place A01 U30|A01 U10", "device cn01 height_u 1|2", "device cn01 serial SN-mine|SN-cn01",
		"device cn02 height_u 1|2")
	v := f.device("CN01")
	if v.Kind != "storage" || v.RecordedModel != "R650" || *v.HostIP != "192.0.2.21" || v.Name != "CN01" {
		t.Errorf("%s", asJSON(t, v))
	}
	if v := f.device("cn02"); v.RackName != "A01" || *v.PositionU != 12 || v.RoleName != "Compute" {
		t.Errorf("%s", asJSON(t, v))
	}
}

// Devices that make room for each other all get their new places.
func TestFollowMakesRoom(t *testing.T) {
	f := follow(t, small())
	f.good()
	// Each goes where the next one is.
	f.nb.devices[0].Position, f.nb.devices[1].Position, f.nb.devices[2].Position = ptr(12.0), ptr(20.0), ptr(22.0)
	f.good()
	if *f.device("cn01").PositionU != 12 || *f.device("cn02").PositionU != 20 || *f.device("cn03").PositionU != 22 {
		t.Errorf("%q", f.changes())
	}
	// The same for names: gone round by one.
	f.nb.devices[0].Name, f.nb.devices[1].Name, f.nb.devices[2].Name = ptr("cn02"), ptr("cn03"), ptr("cn04")
	id := f.device("cn01").ID
	f.good()
	if f.device("cn02").ID != id {
		t.Errorf("%q", f.changes())
	}
}

// What is refused is left out with what hangs on it and says why; all the rest goes in, or nothing
// does when that is asked for.
func TestFollowRefused(t *testing.T) {
	nb := small()
	f := follow(t, nb)
	run(t, f.st, &Document{Format: Format, Version: Version, Devices: []Device{{Name: "other", Serial: "x"}}}, Options{})
	f.good()
	// A name that another device here has, and a serial past what can be stored.
	nb.devices[0].Name, nb.devices[0].Serial = ptr("other"), "SN-new"
	nb.devices[1].Serial = strings.Repeat("9", 300)
	nb.devices[2].Serial = "SN-3"
	f.add(24, "cn04", 20)
	cable := nbCable{ID: 32, A: slices.Clone(nb.cables[0].A)}
	cable.A[0].Object.Device = &nbRef{ID: 24, Name: "cn04"}
	nb.cables = append(nb.cables, cable)
	f.whole = true
	version := f.device("cn03").Version
	if res := f.run(); res.Applied || f.device("cn03").Version != version {
		t.Fatalf("stored with a problem: %s", asJSON(t, res))
	}
	f.whole = false
	res := f.run()
	var got []string
	for _, p := range res.Problems {
		got = append(got, p.Entity+" "+p.Key+" "+p.Field+" "+p.Code)
	}
	f.want("refused", got, "device cn02 recorded_serial invalid", "device other name taken", "device cn04 position_u overlap", "cable cn04 eth0 - ? a.device not_found")
	if !res.Applied || f.device("cn03").RecordedSerial != "SN-3" || f.device("cn01").RecordedSerial != "SN-cn01" {
		t.Errorf("%s", asJSON(t, res))
	}
	if c := res.Counts["device"]; c.Created != 0 || c.Updated != 1 {
		t.Errorf("%s", asJSON(t, c))
	}
	// Put right in NetBox, they go in.
	nb.devices[0].Name, nb.devices[1].Serial, nb.devices[3].Position = ptr("cn01"), "SN-2", ptr(30.0)
	f.good()
	if f.device("cn01").RecordedSerial != "SN-new" || *f.device("cn04").PositionU != 30 {
		t.Errorf("%q", f.changes())
	}
}

// A device that was deleted in NetBox and made again there is the same one here.
func TestFollowMadeAgain(t *testing.T) {
	f := follow(t, small())
	f.good()
	id := f.device("cn03").ID
	f.nb.devices[2].ID, f.nb.devices[2].Serial = 99, "SN-9"
	f.good()
	f.want("made again", f.changes(), "device cn03 updated serial SN-cn03>SN-9")
	if f.device("cn03").ID != id || f.rep.GoneTotal != 0 {
		t.Errorf("%s", asJSON(t, f.rep))
	}
	if f.good(); f.rep.GoneTotal != 0 || f.changed != 0 {
		t.Errorf("%s", asJSON(t, f.rep))
	}
}

// Behind another address may be another NetBox, whose numbers are of other things: those go by their
// names, and nothing is renamed into something else.
func TestFollowMoved(t *testing.T) {
	f := follow(t, small())
	f.good()
	id := f.device("cn01").ID
	f.nb.devices[0].ID, f.nb.devices[1].ID = 22, 21
	f.nb.cables = nil
	f.moved = true
	f.good()
	f.want("by name", f.changes())
	if f.device("cn01").ID != id {
		t.Error("another device")
	}
	f.moved = false
	if f.good(); f.rep.ChangesTotal != 0 {
		t.Errorf("%q", f.changes())
	}
}

// Asked only to add, it changes nothing that is there.
func TestFollowAddsOnly(t *testing.T) {
	f := follow(t, small())
	f.mode = "create"
	f.good()
	f.nb.devices[0].Serial = "SN-new"
	f.add(24, "cn04", 30)
	res := f.good()
	f.want("added", f.changes(), "device cn04 created")
	if c := res.Counts["device"]; c.Skipped+c.Unchanged != 3 || f.device("cn01").RecordedSerial != "SN-cn01" {
		t.Errorf("%s", asJSON(t, res.Counts))
	}
}

// A second NetBox over the same things fills what the first left empty, and neither undoes the other.
func TestFollowTwoNetBoxes(t *testing.T) {
	f := follow(t, small())
	f.good()
	first := f.id
	f.write(func(tx *sql.Tx) (err error) {
		f.id, err = f.st.CreateNetBox(context.Background(), tx, &model.NetBoxFields{Name: "other", URL: "https://other.example.net", Partly: true})
		return err
	})
	second, ours := f.id, f.nb
	theirs := small()
	theirs.devices[0].Serial, theirs.devices[0].Description = "SN-other", "from the other"
	for range 2 {
		f.id, f.nb = second, theirs
		f.good()
		f.want("the second", f.kept(), "device cn01 serial SN-cn01|SN-other")
		f.id, f.nb = first, ours
		f.good()
		f.want("the first", f.kept())
		f.want("the first", f.changes())
	}
	if v := f.device("cn01"); v.Description != "from the other" || v.RecordedSerial != "SN-cn01" {
		t.Errorf("%s", asJSON(t, v))
	}
}

// The recorded NetBox, with its chassis, half units, VRFs and unnamed devices, is settled after one
// run: what the store writes in a form of its own is not taken for a change.
func TestFollowRecorded(t *testing.T) {
	nb := netboxtest.Serve(t)
	c, err := newNetBoxClient(NetBoxSource{ThisHost: true, URL: nb.URL, Token: netboxtest.Token, PageSize: netboxtest.PageSize})
	if err != nil {
		t.Fatal(err)
	}
	data, err := c.fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	f := follow(t, data)
	res := f.good()
	made, _, _ := counted(res)
	f.write(func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE netbox_items SET version = 0")
		return err
	})
	res = f.good()
	if _, updated, unchanged := counted(res); updated != 0 || unchanged != made || f.rep.KeptTotal != 0 {
		t.Errorf("%d made, %d updated, %d unchanged; %q, %q", made, updated, unchanged, f.changes(), f.kept())
	}
	if f.good(); f.changed != 0 || f.rep.GoneTotal != 0 {
		t.Errorf("%d items changed, %d gone", f.changed, f.rep.GoneTotal)
	}
}
