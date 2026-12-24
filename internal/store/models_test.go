package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// enter keeps what is entered of a model and gives its id.
func enter(t *testing.T, s *Store, maker, name string, spec model.ModelSpec) int64 {
	t.Helper()
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) {
		id, err = s.CreateStoredModel(context.Background(), tx, &model.DeviceModelInput{Manufacturer: maker, Model: name, ModelSpec: spec})
		return
	})
	return id
}

// of makes a device one of a model.
func of(maker, name string, more ...func(*model.DeviceInput)) func(*model.DeviceInput) {
	return func(in *model.DeviceInput) {
		in.RecordedManufacturer, in.RecordedModel = maker, name
		for _, f := range more {
			f(in)
		}
	}
}

func modelFacts(t *testing.T, s *Store, maker, name string) *model.ModelFacts {
	t.Helper()
	f, err := s.ModelFacts(context.Background(), s.Read(), maker, name)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// short is what is known of a model on one line, each value with where it is from.
func short(f *model.ModelFacts) string {
	var out []string
	add := func(field, v string) {
		if from := f.From[field]; from != "" {
			out = append(out, v+" "+from)
		}
	}
	num := func(n *int64) string {
		if n == nil {
			return "-"
		}
		return fmt.Sprint(*n)
	}
	add("kind", f.Kind)
	add("height_u", num(f.HeightU)+"U")
	add("weight_kg", kilos(f.WeightKG)+"kg")
	add("max_watts", num(f.MaxWatts)+"W")
	add("power_inlets", num(f.PowerInlets)+" inlets")
	return strings.Join(out, ", ")
}

// What is known of a model is what was entered here, before what its devices have, before what the library
// has; of its height the library goes before the devices.
func TestModelFacts(t *testing.T) {
	s := open(t)
	// Nobody has one here: the library's, by the name the machine has for itself.
	if got, want := short(modelFacts(t, s, "Dell Inc.", "PowerEdge R640")), "server library, 1U library, 29kg library, 750W library, 2 inlets library"; got != want {
		t.Errorf("of the library: %s, want %s", got, want)
	}
	// Two here, weighed, and in the one unit that a device has whose height nobody looked at.
	weighs := func(kg float64) func(*model.DeviceInput) { return func(in *model.DeviceInput) { in.WeightKG = &kg } }
	add(t, s, "a", "server", of("Dell", "PowerEdge R760", weighs(28.6)))
	add(t, s, "b", "storage", of("DELL", "POWEREDGE R760", weighs(28.6)))
	add(t, s, "c", "server", of("Dell", "PowerEdge R760"))
	if got, want := short(modelFacts(t, s, "Dell Inc.", "PowerEdge R760")), "server devices, 2U library, 28.6kg devices, 2 inlets library"; got != want {
		t.Errorf("of the devices: %s, want %s", got, want)
	}
	id := enter(t, s, "dell", "poweredge r760", model.ModelSpec{Kind: "storage", WeightKG: ptr(30.0), HeightU: ptr(int64(3)), MaxWatts: ptr(int64(1100)), PowerInlets: ptr(int64(4))})
	if got, want := short(modelFacts(t, s, "Dell", "PowerEdge R760")), "storage own, 3U own, 30kg own, 1100W own, 4 inlets own"; got != want {
		t.Errorf("entered here: %s, want %s", got, want)
	}
	// Also for a machine that spells its maker in another way than the record.
	if f := modelFacts(t, s, "Dell Inc.", "PowerEdge R760"); f.WeightKG == nil || *f.WeightKG != 30 {
		t.Errorf("by another spelling: %s", short(f))
	}
	// Forgotten, the others are there again.
	write(t, s, func(tx *sql.Tx) error { return s.DeleteStoredModel(context.Background(), tx, id, 1) })
	if f := modelFacts(t, s, "Dell", "PowerEdge R760"); *f.WeightKG != 28.6 || f.From["weight_kg"] != model.FromDevices {
		t.Errorf("forgotten: %s", short(f))
	}
	// A guess is said and nothing is taken from it.
	f := modelFacts(t, s, "Dell", "R640")
	if f.HeightU != nil || f.WeightKG != nil || len(f.From) != 0 || len(f.Likely) == 0 || f.Likely[0].Model != "PowerEdge R640" {
		t.Errorf("a guess: %+v", f)
	}
	// Until a person says that it is that one.
	enter(t, s, "Dell", "R640", model.ModelSpec{LibraryManufacturer: "dell", LibraryModel: "poweredge r640"})
	if f := modelFacts(t, s, "Dell", "R640"); short(f) != "server library, 1U library, 29kg library, 750W library, 2 inlets library" || f.Library.Model != "PowerEdge R640" {
		t.Errorf("chosen: %s", short(f))
	}
	// With no maker, the one of the name that is here.
	if f := modelFacts(t, s, "", "poweredge r760"); f.Manufacturer != "Dell" || f.Devices != 3 {
		t.Errorf("with no maker: %+v", f)
	}
	// Names that say nothing.
	for _, n := range []string{"", "To be filled by O.E.M.", "EX-2200"} {
		if f := modelFacts(t, s, "Example", n); len(f.From) != 0 || f.HeightU != nil || f.Bays != 1 {
			t.Errorf("%q: %+v", n, f)
		}
	}
	// The nodes of a chassis share its units, whatever the library has a node as.
	node := func(bay int64) func(*model.DeviceInput) {
		return func(in *model.DeviceInput) { in.HeightU, in.Bays, in.Bay = 2, 4, bay }
	}
	add(t, s, "n1", "server", of("Dell", "PowerEdge C6525", node(1)))
	if f := modelFacts(t, s, "Dell", "PowerEdge C6525"); f.HeightU == nil || *f.HeightU != 2 || f.Bays != 4 || f.From["height_u"] != model.FromDevices {
		t.Errorf("a node: %s in %d", short(f), f.Bays)
	}
}

func modelRow(t *testing.T, s *Store, seen bool, name string) *model.DeviceModel {
	t.Helper()
	list, err := s.DeviceModels(context.Background(), s.Read(), seen)
	if err != nil {
		t.Fatal(err)
	}
	for i := range list {
		if list[i].Model == name {
			return &list[i]
		}
	}
	return nil
}

// The list says how many devices of a model lack what is known of it, or have it otherwise.
func TestModelGaps(t *testing.T) {
	s := open(t)
	kg := func(v float64) func(*model.DeviceInput) { return func(in *model.DeviceInput) { in.WeightKG = &v } }
	high := func(u int64) func(*model.DeviceInput) { return func(in *model.DeviceInput) { in.HeightU = u } }
	add(t, s, "a", "server", of("Dell", "PowerEdge R760", high(2)))
	add(t, s, "b", "server", of("Dell", "PowerEdge R760", kg(25.1), high(2)))
	add(t, s, "c", "server", of("Dell", "PowerEdge R760", kg(31), func(in *model.DeviceInput) { in.PowerInlets = ptr(int64(2)) }))
	add(t, s, "x", "server", of("Example", "EX-1", kg(10)))
	add(t, s, "y", "server", of("Example", "EX-1"))
	gaps := func(m *model.DeviceModel) string {
		if m == nil {
			return "none"
		}
		return fmt.Sprintf("%d without, %d other weight, %d other height, %d no inlets, %d unrecorded", m.Unweighed, m.OtherWeight, m.OtherHeight, m.NoInlets, m.Unrecorded)
	}
	if got, want := gaps(modelRow(t, s, false, "PowerEdge R760")), "1 without, 1 other weight, 1 other height, 2 no inlets, 0 unrecorded"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
	// Of a model that nobody entered and the library has not, only what is not there is known.
	if got, want := gaps(modelRow(t, s, false, "EX-1")), "1 without, 0 other weight, 0 other height, 0 no inlets, 0 unrecorded"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
	// A device with no model on record that says it is one, in its own words for the maker.
	says := func(name, maker, product string) int64 {
		id := add(t, s, name, "server", func(*model.DeviceInput) {})
		ran(t, s, id, "ssh", "ok", &Observation{Facts: map[string]any{"system.manufacturer": maker, "system.product": product}})
		return id
	}
	says("d", "Dell Inc.", "PowerEdge R760")
	says("e", "HPE", "ProLiant DL380 Gen10")
	says("f", "Supermicro", "Super Server")
	if m := modelRow(t, s, false, "ProLiant DL380 Gen10"); m != nil || modelRow(t, s, false, "PowerEdge R760").Unrecorded != 0 {
		t.Error("what machines say is in the list without being asked for")
	}
	if m := modelRow(t, s, true, "PowerEdge R760"); m.Unrecorded != 1 || m.Devices != 3 {
		t.Errorf("%s of %d", gaps(m), m.Devices)
	}
	if m := modelRow(t, s, true, "ProLiant DL380 Gen10"); m == nil || m.Unrecorded != 1 || m.Devices != 0 || m.Manufacturer != "HPE" {
		t.Errorf("a model that only a machine has the name of: %+v", m)
	}
	if modelRow(t, s, true, "Super Server") != nil {
		t.Error("a name that says nothing is a model")
	}
}

// What is known goes into the devices that lack it, a height only where it fits, and only as asked.
func TestFillModel(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	at := func(u int64, more ...func(*model.DeviceInput)) func(*model.DeviceInput) {
		return of("Dell", "PowerEdge R760", append(more, func(in *model.DeviceInput) { in.RackID, in.PositionU = &rack, &u })...)
	}
	free := add(t, s, "free", "server", at(1))
	below := add(t, s, "below", "server", at(10))
	add(t, s, "above", "other", func(in *model.DeviceInput) { in.RackID, in.PositionU = &rack, ptr(int64(11)) })
	top := add(t, s, "top", "server", at(42))
	heavy := add(t, s, "heavy", "server", at(20, func(in *model.DeviceInput) { in.WeightKG, in.HeightU = ptr(31.0), 2 }))
	silent := add(t, s, "silent", "server", func(*model.DeviceInput) {})
	ran(t, s, silent, "ssh", "ok", &Observation{Facts: map[string]any{"system.manufacturer": "Dell Inc.", "system.product": "PowerEdge R760"}})

	fill := func(f model.ModelFill) (*model.ModelFilled, error) {
		t.Helper()
		var out *model.ModelFilled
		err := s.Write(ctx, func(tx *sql.Tx) (err error) {
			out, _, err = s.FillModel(ctx, tx, &f)
			return err
		})
		return out, err
	}
	said := func(list []model.ModelFilledDevice) string {
		var out []string
		for _, d := range list {
			var c []string
			for _, x := range d.Changes {
				c = append(c, x.Field+" "+x.From+">"+x.To)
			}
			out = append(out, strings.TrimSpace(d.Name+": "+strings.Join(c, ", ")+" "+d.Why))
		}
		return strings.Join(out, "; ")
	}
	got, err := fill(model.ModelFill{Manufacturer: "Dell", Model: "PowerEdge R760", Fields: []string{"height"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := "free: height_u 1>2"; said(got.Items) != want {
		t.Errorf("made higher: %s, want %s", said(got.Items), want)
	}
	if want := "below: height_u 1>2 above; top: height_u 1>2 the rack has 42 units; the device would reach unit 43"; said(got.Left) != want {
		t.Errorf("left: %s, want %s", said(got.Left), want)
	}
	if h := get(t, s, below).HeightU; h != 1 {
		t.Errorf("one with no room is %d units high", h)
	}
	// The weight, for those with none; and what was asked for with a height that does not fit goes in.
	if got, err = fill(model.ModelFill{Manufacturer: "dell", Model: "PowerEdge R760", Fields: []string{"weight", "height"}, Items: []model.ModelFillItem{{ID: top, Version: get(t, s, top).Version}}}); err != nil || said(got.Items) != "top: weight_kg >25.1" || len(got.Left) != 1 {
		t.Errorf("%v: %s and %s", err, said(got.Items), said(got.Left))
	}
	if got, err = fill(model.ModelFill{Manufacturer: "Dell", Model: "PowerEdge R760", Fields: []string{"weight", "inlets"}}); err != nil || said(got.Items) != "below: weight_kg >25.1, power_inlets >2; free: weight_kg >25.1, power_inlets >2; heavy: power_inlets >2; top: power_inlets >2" {
		t.Errorf("%v: %s", err, said(got.Items))
	}
	if d := get(t, s, heavy); *d.WeightKG != 31 {
		t.Errorf("a weight that was there became %v without being asked for", *d.WeightKG)
	}
	if got, err = fill(model.ModelFill{Manufacturer: "Dell", Model: "PowerEdge R760", Fields: []string{"other_weight"}}); err != nil || said(got.Items) != "heavy: weight_kg 31>25.1" {
		t.Errorf("%v: %s", err, said(got.Items))
	}
	// The one that only says so gets the model, and what else was asked for.
	if got, err = fill(model.ModelFill{Manufacturer: "Dell", Model: "PowerEdge R760", Fields: []string{"model", "weight"}}); err != nil || said(got.Items) != "silent: recorded_manufacturer >Dell, recorded_model >PowerEdge R760, weight_kg >25.1" {
		t.Errorf("%v: %s", err, said(got.Items))
	}
	if got, err = fill(model.ModelFill{Manufacturer: "Dell", Model: "PowerEdge R760", Fields: []string{"model", "weight", "other_weight", "inlets"}}); err != nil || said(got.Items) != "silent: power_inlets >2" {
		t.Errorf("a second time: %v: %s", err, said(got.Items))
	}
	// A device that changed since it was looked at stops the whole.
	_, err = fill(model.ModelFill{Manufacturer: "Dell", Model: "PowerEdge R760", Fields: []string{"height"}, Items: []model.ModelFillItem{{ID: below, Version: 1}}})
	var moved *ModelConflict
	if !errors.As(err, &moved) || len(moved.Devices) != 1 || moved.Devices[0].ID != below {
		t.Errorf("an old version: %v", err)
	}
	if v := get(t, s, free).HeightU; v != 2 {
		t.Errorf("%d", v)
	}
}

// A PDU is fed by its circuit and a patch panel by nothing: neither lacks a number of power inlets, and none
// goes into them, though the library counts the cord of a PDU as one.
func TestFillModelWithoutInlets(t *testing.T) {
	s := open(t)
	pdu := add(t, s, "pdu", "pdu", of("APC", "AP8941"))
	if m := modelRow(t, s, false, "AP8941"); m.NoInlets != 0 || m.Unweighed != 1 {
		t.Errorf("%d without inlets and %d without a weight, want 0 and 1", m.NoInlets, m.Unweighed)
	}
	var changed [][2]model.Device
	write(t, s, func(tx *sql.Tx) (err error) {
		_, changed, err = s.FillModel(context.Background(), tx, &model.ModelFill{Manufacturer: "APC", Model: "AP8941", Fields: []string{"weight", "inlets"}})
		return
	})
	if len(changed) != 1 || changed[0][1].ID != pdu || changed[0][1].WeightKG == nil || changed[0][1].PowerInlets != nil {
		t.Errorf("filled: %+v", changed)
	}
	in := model.DeviceInput{Kind: "server"}
	FillFrom(&in, modelFacts(t, s, "APC", "AP8941"), func(string) bool { return false })
	if in.Kind != "pdu" || in.PowerInlets != nil || in.PDUOutlets == nil {
		t.Errorf("a new one: %+v", in)
	}
}

// The weight that the others of a model have goes into one with none, where nobody entered one and the
// library has none either.
func TestFillModelFromTheOthers(t *testing.T) {
	s := open(t)
	add(t, s, "a", "server", of("Example", "EX-1", func(in *model.DeviceInput) { in.WeightKG = ptr(12.5) }))
	b := add(t, s, "b", "server", of("Example", "EX-1"))
	write(t, s, func(tx *sql.Tx) error {
		_, _, err := s.FillModel(context.Background(), tx, &model.ModelFill{Manufacturer: "Example", Model: "EX-1", Fields: []string{"weight"}})
		return err
	})
	if d := get(t, s, b); d.WeightKG == nil || *d.WeightKG != 12.5 {
		t.Errorf("%v", d.WeightKG)
	}
}

// Every kind that a device can have, a model can have: the list in the database is its own.
func TestModelOfEveryKind(t *testing.T) {
	s := open(t)
	for _, k := range model.DeviceKinds {
		write(t, s, func(tx *sql.Tx) error {
			_, err := s.CreateStoredModel(context.Background(), tx, &model.DeviceModelInput{Manufacturer: "X", Model: "of kind " + k, ModelSpec: model.ModelSpec{Kind: k}})
			if err != nil {
				err = fmt.Errorf("%s: %w", k, err)
			}
			return err
		})
	}
}

func TestModelSpecIsChecked(t *testing.T) {
	s := open(t)
	port := func(names ...string) model.ModelSpec {
		var l model.ModelPortList
		for _, n := range names {
			l = append(l, model.ModelPorts{Group: "network", Names: n})
		}
		return model.ModelSpec{Ports: l}
	}
	for _, c := range []struct {
		spec model.ModelSpec
		code string
	}{
		{port("Ethernet[1-48]", "Ethernet[49-54]"), ""},
		{port("Ethernet[1-48]", "ethernet48"), "taken"},
		{port("Ethernet[48-1]"), "invalid"},
		{port(" "), "invalid"},
		{port("a[1-4000]", "b[1-400]"), "too_many"},
		{model.ModelSpec{LibraryManufacturer: "Dell", LibraryModel: "PowerEdge R9999"}, "not_found"},
		{model.ModelSpec{LibraryManufacturer: "Dell", LibraryModel: "PowerEdge R760"}, ""},
	} {
		err := s.Write(context.Background(), func(tx *sql.Tx) error {
			_, err := s.CreateStoredModel(context.Background(), tx, &model.DeviceModelInput{Manufacturer: "X", Model: fmt.Sprintf("m%p", &c), ModelSpec: c.spec})
			return err
		})
		var fe *FieldError
		got := ""
		if errors.As(err, &fe) {
			got = fe.Code
		} else if err != nil {
			got = err.Error()
		}
		if got != c.code {
			t.Errorf("%+v: %q, want %q", c.spec, got, c.code)
		}
	}
}

// A switch, a PDU and a server that nothing is read from have the ports of their model; what is read goes
// before it.
func TestPortsOfAModel(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	ports := func(id int64) []DevicePort {
		t.Helper()
		l, err := s.DevicePorts(ctx, s.Read(), get(t, s, id), "", true)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	first := func(id int64) string {
		var out []string
		for _, p := range ports(id) {
			out = append(out, strings.TrimSpace(p.Port+" "+p.Type))
		}
		if len(out) > 4 {
			out = append(out[:2], "...", out[len(out)-1], fmt.Sprint(len(out)))
		}
		return strings.Join(out, ", ")
	}
	sw := add(t, s, "leaf", "switch", of("Cisco", "Nexus 93180YC-FX"))
	if got, want := first(sw), "console rj-45, Ethernet1/1 25gbase-x-sfp28, ..., usb1 usb-a, 59"; got != want {
		t.Errorf("a switch: %s, want %s", got, want)
	}
	// Once its own list is read, that is what it has.
	ran(t, s, sw, "snmp", "ok", &Observation{Facts: map[string]any{"switch.ports": []any{map[string]any{"port": "Ethernet1/1"}, map[string]any{"port": "Ethernet1/2"}}}})
	if got, want := first(sw), "Ethernet1/1, Ethernet1/2, PSU1, PSU2"; got != want {
		t.Errorf("a switch that is read: %s, want %s", got, want)
	}
	pdu := add(t, s, "pdu", "pdu", of("APC", "AP8941"))
	if got, want := first(pdu), "1 iec-60320-c13, 2 iec-60320-c13, ..., Serial rj-12, 26"; got != want {
		t.Errorf("a PDU: %s, want %s", got, want)
	}
	// As many outlets as a person counted, where that is another number.
	counted := add(t, s, "pdu-2", "pdu", of("APC", "AP8941", func(in *model.DeviceInput) { in.PDUOutlets = ptr(int64(2)) }))
	if got, want := first(counted), "1, 2, Network 100base-tx, Serial rj-12"; got != want {
		t.Errorf("a PDU of two outlets: %s, want %s", got, want)
	}
	// The ports on the back of a server have other names in its system: only one that is not reached has them.
	off := add(t, s, "srv", "server", of("Dell", "PowerEdge R640"))
	if got, want := first(off), "Gig-E 1 1000base-t, Gig-E 2 1000base-t, ..., Serial de-9, 8"; got != want {
		t.Errorf("a server with no address: %s, want %s", got, want)
	}
	on := add(t, s, "srv-2", "server", of("Dell", "PowerEdge R640", func(in *model.DeviceInput) { in.HostIP = ptr("192.0.2.7") }))
	if got, want := first(on), "PSU1, PSU2"; got != want {
		t.Errorf("a server that is reached: %s, want %s", got, want)
	}
	four := add(t, s, "srv-4", "server", of("Dell", "PowerEdge R640", func(in *model.DeviceInput) { in.HostIP, in.PowerInlets = ptr("192.0.2.8"), ptr(int64(4)) }))
	if got, want := first(four), "PSU1, PSU2, PSU3, PSU4"; got != want {
		t.Errorf("a server with four on record: %s, want %s", got, want)
	}
	// Ports entered here for the model go before the library's.
	enter(t, s, "Cisco", "Nexus 93180YC-FX", model.ModelSpec{Ports: model.ModelPortList{{Group: "network", Names: "Eth[1-2]", Type: "10gbase-t"}}})
	own := add(t, s, "leaf-2", "switch", of("cisco", "nexus 93180yc-fx"))
	if got, want := first(own), "Eth1 10gbase-t, Eth2 10gbase-t"; got != want {
		t.Errorf("a switch of a model entered here: %s, want %s", got, want)
	}
	// Free ports alone are asked for: without that, only those with something at them.
	if l, err := s.DevicePorts(ctx, s.Read(), get(t, s, own), "", false); err != nil || len(l) != 0 {
		t.Errorf("%v %v", l, err)
	}
}

// The highest power of each device is kept for 30 days, and looked for anew when it is older.
func TestPeaks(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	now := model.Millis(time.Date(2026, 6, 30, 12, 30, 0, 0, time.UTC).UnixMilli())
	hour := func(n int64) model.Millis { return now - model.Millis(n*hourMS) }
	a := add(t, s, "a", "server", of("Dell", "PowerEdge R760"))
	b := add(t, s, "b", "server", of("Dell", "PowerEdge R760"))
	pdu := add(t, s, "pdu", "pdu", of("APC", "AP8941"))
	drew(t, s, a, "bmc", hour(29*24), 700, 20)
	drew(t, s, a, "bmc", hour(5), 410, 20)
	drew(t, s, a, "bmc", hour(5)+1000, 430.5, 20)
	drew(t, s, a, "bmc", hour(40*24), 990, 20)
	drew(t, s, b, "bmc", hour(5), 300, 20)
	// The hour that is not over is not looked at.
	drew(t, s, b, "bmc", now, 5000, 20)
	drew(t, s, pdu, "snmp", hour(5), 6000, 0)
	roll := func(at model.Millis) {
		t.Helper()
		for range 200 {
			more, err := s.RollPeaks(ctx, at.Time())
			if err != nil {
				t.Fatal(err)
			}
			if !more {
				return
			}
		}
		t.Fatal("it never ends")
	}
	watts := func() string {
		t.Helper()
		rows, err := s.Read().Query("SELECT d.name, p.watts FROM device_peaks p JOIN devices d ON d.id = p.device_id ORDER BY d.name")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var n string
			var w float64
			if err := rows.Scan(&n, &w); err != nil {
				t.Fatal(err)
			}
			out = append(out, fmt.Sprintf("%s %g", n, w))
		}
		return strings.Join(out, ", ")
	}
	roll(now)
	if got, want := watts(), "a 700, b 300"; got != want {
		t.Errorf("%s, want %s: what a PDU measures is not its own", got, want)
	}
	if m := modelRow(t, s, false, "PowerEdge R760"); m.SeenWatts == nil || *m.SeenWatts != 700 {
		t.Errorf("the list says %v", m.SeenWatts)
	}
	// A new hour with less changes nothing, one with more does.
	drew(t, s, a, "bmc", now, 100, 20)
	drew(t, s, b, "bmc", now+1000, 5001, 20)
	roll(hour(-1))
	if got, want := watts(), "a 700, b 5001"; got != want {
		t.Errorf("an hour later: %s, want %s", got, want)
	}
	// Two days on, the 700 are more than 30 days ago, and the highest since then goes for it.
	roll(hour(-48))
	if got, want := watts(), "a 430.5, b 5001"; got != want {
		t.Errorf("two days later: %s, want %s", got, want)
	}
	// Hours that come in from before, as those of the example, are looked at.
	write(t, s, func(tx *sql.Tx) error { return s.forgetPlaces(ctx, tx) })
	drew(t, s, b, "bmc", hour(100), 7000, 20)
	roll(hour(-48))
	if got, want := watts(), "a 430.5, b 7000"; got != want {
		t.Errorf("with older hours: %s, want %s", got, want)
	}
}

// TestFillModelMeetsAReservation: one that would reach into units kept for others is left out, like one in the way of a device.
func TestFillModelMeetsAReservation(t *testing.T) {
	s := open(t)
	_, _, rack := fixture(t, s)
	_, mina := person(t, s, "Mina")
	_, olive := person(t, s, "Olive")
	m := model.DeviceModelInput{Manufacturer: "Example", Model: "EX-2U"}
	m.HeightU, m.WeightKG = ptr(int64(2)), ptr(20.0)
	write(t, s, func(tx *sql.Tx) error { _, err := s.CreateStoredModel(olive, tx, &m); return err })
	for i, u := range []int64{1, 5, 9} {
		in := at(rack, fmt.Sprintf("d%d", i), u, 1)
		in.RecordedManufacturer, in.RecordedModel = "Example", "EX-2U"
		write(t, s, func(tx *sql.Tx) error { _, err := s.CreateDevice(olive, tx, &in, false); return err })
	}
	reserve(t, mina, s, hold(rack, "batch", 10, 2, 2, 1))
	err := s.Write(olive, func(tx *sql.Tx) error {
		out, _, err := s.FillModel(olive, tx, &model.ModelFill{Manufacturer: "Example", Model: "EX-2U", Fields: []string{"height", "weight"}})
		if err == nil {
			if len(out.Left) != 1 || out.Left[0].Name != "d2" || out.Left[0].Why != "batch" {
				t.Errorf("left out: %+v", out.Left)
			}
		}
		return err
	})
	if err != nil {
		t.Errorf("the whole of it was refused: %v", err)
	}
}
