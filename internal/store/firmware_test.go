package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/facts"
	"github.com/kanggu12/dcimsum/internal/firmware"
	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// partsKept are the parts of every device as they are stored, one a line.
func partsKept(t *testing.T, s *Store) string {
	t.Helper()
	var b strings.Builder
	err := readRows(context.Background(), s.Read(), "SELECT d.name, f.part, f.slot, f.source, f.manufacturer, f.model, f.version, f.mixed FROM device_firmware f JOIN devices d ON d.id = f.device_id ORDER BY d.name, f.part, f.slot", nil, func(rows *sql.Rows) error {
		var name, part, slot, source, maker, of, version string
		var mixed bool
		if err := rows.Scan(&name, &part, &slot, &source, &maker, &of, &version, &mixed); err != nil {
			return err
		}
		more := ""
		if mixed {
			more = " mixed"
		}
		fmt.Fprintf(&b, "%s %s[%s] %s %s/%s %s%s\n", name, part, slot, source, maker, of, version, more)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// sameFirmware holds the firmware that is stored of every device against what its facts say. Every test of the store ends
// with it, on whatever it left there.
func sameFirmware(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.Background()
	devs, err := ids(ctx, s.Read(), "SELECT id FROM devices ORDER BY id")
	if err != nil {
		// A test that closed it, or took its tables away.
		return
	}
	for _, id := range devs {
		var maker, name string
		if err := s.Read().QueryRow("SELECT recorded_manufacturer, recorded_model FROM devices WHERE id = ?", id).Scan(&maker, &name); err != nil {
			t.Error(err)
			return
		}
		read, words := map[string]firmware.Fact{}, map[string]json.RawMessage{}
		err := readRows(ctx, s.Read(), "SELECT key, value, source, observed_at FROM facts WHERE device_id = ?", []any{id}, func(rows *sql.Rows) error {
			var key, value string
			var f firmware.Fact
			if err := rows.Scan(&key, &value, &f.Source, &f.Seen); err != nil {
				return err
			}
			f.Value = json.RawMessage(value)
			read[key], words[key] = f, f.Value
			return nil
		})
		if err != nil {
			t.Error(err)
			return
		}
		maker, name = firmwareModel(maker, name, words)
		want := map[slot]keptPart{}
		for _, p := range partsOf(read, model.Now(), maker, name) {
			want[slot{p.Kind, p.Slot}] = p
		}
		have := map[slot]keptPart{}
		err = readRows(ctx, s.Read(), "SELECT part, slot, source, manufacturer, model, version, mixed FROM device_firmware WHERE device_id = ?", []any{id}, func(rows *sql.Rows) error {
			var p keptPart
			if err := rows.Scan(&p.Kind, &p.Slot, &p.Source, &p.Manufacturer, &p.Model, &p.Version, &p.mixed); err != nil {
				return err
			}
			have[slot{p.Kind, p.Slot}] = p
			return nil
		})
		if err != nil {
			t.Error(err)
			return
		}
		if !reflect.DeepEqual(have, want) {
			t.Errorf("the firmware of device %d is\n%v\nand its facts say\n%v", id, have, want)
		}
	}
}

// readFirmware is a run of a device by one way that saw some facts, and all that there is for that way when it is full.
func readFirmware(t *testing.T, s *Store, id int64, source string, full bool, saw map[string]any) {
	t.Helper()
	ctx := context.Background()
	scope, outcome := "full", "ok"
	if !full {
		scope, outcome = "status", "partial"
	}
	write(t, s, func(tx *sql.Tx) error {
		run, err := s.StartRun(ctx, tx, id, source, scope, nil)
		if err != nil {
			return err
		}
		obs := &Observation{Facts: saw, Partial: !full, Owned: func(key string) bool { return facts.OwnedBy(facts.SourceOf(source), key) }}
		return s.FinishRun(ctx, tx, run, id, source, obs, outcome, "", "", 10)
	})
}

type table = []map[string]any

// Each run leaves the firmware of the parts as the facts have it then, from every way together.
func TestFirmwareOfRuns(t *testing.T) {
	s := open(t)
	id := add(t, s, "cn1", "server", func(in *model.DeviceInput) {
		in.RecordedManufacturer, in.RecordedModel = "Dell", "PowerEdge R760"
	})
	is := func(what, want string) {
		t.Helper()
		if got := partsKept(t, s); got != want {
			t.Errorf("%s:\n%s\nwant\n%s", what, got, want)
		}
	}
	disk := func(name, serial, revision string) map[string]any {
		return map[string]any{"name": name, "model": "GOODDISK 7T", "serial": serial, "revision": revision, "transport": "nvme"}
	}
	linux := map[string]any{"bios.version": "2.9.4", "system.bmc_firmware": "7.0", "storage.disks": table{disk("nvme0n1", "a", "GDC5602Q"), disk("nvme1n1", "b", "GDC5602Q")}}
	readFirmware(t, s, id, "ssh", true, linux)
	is("over SSH", "cn1 bios[] ssh Dell/PowerEdge R760 2.9.4\ncn1 bmc[] ssh Dell/PowerEdge R760 7.0\ncn1 disk[nvme0n1] ssh /GOODDISK 7T GDC5602Q\ncn1 disk[nvme1n1] ssh /GOODDISK 7T GDC5602Q\n")
	// The BMC knows its own version better, and the BIOS is there once.
	readFirmware(t, s, id, "redfish", true, map[string]any{"bmc.bios.version": "2.9.4", "bmc.firmware": "7.00.00.171"})
	is("and over Redfish", "cn1 bios[] ssh Dell/PowerEdge R760 2.9.4\ncn1 bmc[] bmc Dell/PowerEdge R760 7.00.00.171\ncn1 disk[nvme0n1] ssh /GOODDISK 7T GDC5602Q\ncn1 disk[nvme1n1] ssh /GOODDISK 7T GDC5602Q\n")
	// A short read says nothing of the parts, and leaves them.
	readFirmware(t, s, id, "redfish", false, map[string]any{"bmc.power_state": "on"})
	is("after a short read", "cn1 bios[] ssh Dell/PowerEdge R760 2.9.4\ncn1 bmc[] bmc Dell/PowerEdge R760 7.00.00.171\ncn1 disk[nvme0n1] ssh /GOODDISK 7T GDC5602Q\ncn1 disk[nvme1n1] ssh /GOODDISK 7T GDC5602Q\n")
	// But for one that does: some of what it asked did not answer.
	readFirmware(t, s, id, "redfish", false, map[string]any{"bmc.firmware": "7.10.30.00"})
	// A disk was changed for another, and the other one flashed.
	linux["bios.version"], linux["storage.disks"] = "2.14.1", table{disk("nvme0n1", "a", "GDC7202Q"), disk("nvme2n1", "c", "GDC5602Q")}
	readFirmware(t, s, id, "ssh", true, linux)
	is("after an update", "cn1 bios[] ssh Dell/PowerEdge R760 2.14.1\ncn1 bmc[] bmc Dell/PowerEdge R760 7.10.30.00\ncn1 disk[nvme0n1] ssh /GOODDISK 7T GDC7202Q mixed\ncn1 disk[nvme2n1] ssh /GOODDISK 7T GDC5602Q mixed\n")
	// The operating system tells no disks any more.
	delete(linux, "storage.disks")
	readFirmware(t, s, id, "ssh", true, linux)
	is("with no disks", "cn1 bios[] ssh Dell/PowerEdge R760 2.14.1\ncn1 bmc[] bmc Dell/PowerEdge R760 7.10.30.00\n")
	// A run that failed leaves what was known.
	ctx := context.Background()
	write(t, s, func(tx *sql.Tx) error {
		run, err := s.StartRun(ctx, tx, id, "ssh", "full", nil)
		if err != nil {
			return err
		}
		return s.FinishRun(ctx, tx, run, id, "ssh", nil, "failed", "unreachable", "", 10)
	})
	is("after a failure", "cn1 bios[] ssh Dell/PowerEdge R760 2.14.1\ncn1 bmc[] bmc Dell/PowerEdge R760 7.10.30.00\n")
	// It goes with its device.
	write(t, s, func(tx *sql.Tx) error { return s.DeleteDevice(ctx, tx, id, get(t, s, id).Version, false) })
	is("deleted", "")
}

// The system was not read for more than a day, and the BMC says another BIOS since.
func TestFirmwareOfAQuietSystem(t *testing.T) {
	s := open(t)
	id := add(t, s, "cn1", "server", nil)
	readFirmware(t, s, id, "ssh", true, map[string]any{"bios.version": "2.9.4"})
	if _, err := s.w.Exec("UPDATE facts SET observed_at = observed_at - ?", int64(staleAfter)+1000); err != nil {
		t.Fatal(err)
	}
	readFirmware(t, s, id, "redfish", true, map[string]any{"bmc.bios.version": "2.14.1"})
	if got := partsKept(t, s); got != "cn1 bios[] bmc / 2.14.1\n" {
		t.Error(got)
	}
	readFirmware(t, s, id, "ssh", true, map[string]any{"bios.version": "2.15.0"})
	if got := partsKept(t, s); got != "cn1 bios[] ssh / 2.15.0\n" {
		t.Error(got)
	}
	// Quiet again, and the BMC says what it said all the time.
	if _, err := s.w.Exec("UPDATE facts SET observed_at = observed_at - ?", int64(staleAfter)+1000); err != nil {
		t.Fatal(err)
	}
	readFirmware(t, s, id, "redfish", true, map[string]any{"bmc.bios.version": "2.14.1"})
	if got := partsKept(t, s); got != "cn1 bios[] bmc / 2.14.1\n" {
		t.Error(got)
	}
}

// The firmware of a device's own follows the model that it is recorded with, by every way that it is changed, and that of
// its parts does not.
func TestFirmwareFollowsTheModel(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id := add(t, s, "cn1", "server", nil)
	is := func(what, maker, name string) {
		t.Helper()
		if got, want := partsKept(t, s), fmt.Sprintf("cn1 bios[] ssh %s/%s 2.9.4\ncn1 raid[c0] ssh /PERC H755 52.26.0-5179\n", maker, name); got != want {
			t.Errorf("%s:\n%s\nwant\n%s", what, got, want)
		}
	}
	saw := map[string]any{"bios.version": "2.9.4", "storage.raid_controllers": table{{"name": "c0", "model": "PERC H755", "firmware": "52.26.0-5179"}}}
	readFirmware(t, s, id, "ssh", true, saw)
	is("nothing says what it is", "", "")
	saw["system.manufacturer"], saw["system.product"] = "Dell Inc.", "PowerEdge R760"
	// A run that some of failed says it too.
	readFirmware(t, s, id, "ssh", false, saw)
	is("as it calls itself", "Dell Inc.", "PowerEdge R760")
	if err := change(s, id, func(in *model.DeviceInput) { in.RecordedManufacturer, in.RecordedModel = "Dell", "PowerEdge R750" }); err != nil {
		t.Fatal(err)
	}
	is("as it is recorded", "Dell", "PowerEdge R750")
	write(t, s, func(tx *sql.Tx) error {
		return s.AcceptDrift(ctx, tx, id, get(t, s, id).Version, map[string]string{"model": "PowerEdge R760"})
	})
	is("as it was seen", "Dell", "PowerEdge R760")
	if err := change(s, id, func(in *model.DeviceInput) { in.RecordedManufacturer, in.RecordedModel = "", "" }); err != nil {
		t.Fatal(err)
	}
	is("with none on record", "Dell Inc.", "PowerEdge R760")
	write(t, s, func(tx *sql.Tx) error {
		_, changed, err := s.FillModel(ctx, tx, &model.ModelFill{Manufacturer: "Dell", Model: "PowerEdge R760", Fields: []string{"model"}})
		if err == nil && len(changed) != 1 {
			t.Errorf("filled %d devices", len(changed))
		}
		return err
	})
	is("filled in", "Dell", "PowerEdge R760")
	// In a write that looks at its devices at the end.
	write(t, s, func(tx *sql.Tx) error {
		gathering, all := s.GatherRechecks(ctx)
		d, err := s.GetStoredDevice(gathering, tx, id)
		if err != nil {
			return err
		}
		in := d.DeviceInput
		in.RecordedModel = "PowerEdge R7625"
		if err := s.UpdateDevice(gathering, tx, id, d.Version, &in, false); err != nil {
			return err
		}
		return all(tx)
	})
	is("in one of many", "Dell", "PowerEdge R7625")
}

// The devices of an installation that stored no firmware get theirs from the facts, each once.
func TestFillFirmware(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	for i := range 7 {
		id := add(t, s, fmt.Sprintf("cn%d", i), "server", func(in *model.DeviceInput) { in.RecordedManufacturer, in.RecordedModel = "Dell", "PowerEdge R760" })
		readFirmware(t, s, id, "ssh", true, map[string]any{"bios.version": fmt.Sprintf("2.%d.1", i), "os.hostname": "x"})
	}
	// One that says nothing of firmware, and one that was never read.
	readFirmware(t, s, add(t, s, "vm", "server", nil), "ssh", true, map[string]any{"os.hostname": "vm", "system.product": "KVM"})
	add(t, s, "panel", "patch_panel", nil)
	want := partsKept(t, s)
	if _, err := s.w.Exec("DELETE FROM device_firmware"); err != nil {
		t.Fatal(err)
	}
	if n, err := s.FillFirmware(ctx); n != 7 || err != nil {
		t.Errorf("filled %d: %v", n, err)
	}
	if got := partsKept(t, s); got != want {
		t.Errorf("is\n%s\nand was\n%s", got, want)
	}
	if n, err := s.FillFirmware(ctx); n != 0 || err != nil {
		t.Errorf("filled %d again: %v", n, err)
	}
}

// wanted keeps a wanted version and looks at its devices, as the API does.
func wanted(t *testing.T, s *Store, in model.FirmwareWantInput) int64 {
	t.Helper()
	ctx := context.Background()
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) { id, err = s.CreateFirmwareWant(ctx, tx, &in); return })
	if _, err := s.RecheckFirmware(ctx, in.Part, in.Manufacturer, in.Model); err != nil {
		t.Fatal(err)
	}
	return id
}

// listed is the list of versions, one model a line.
func listed(t *testing.T, s *Store, ctx context.Context, f FirmwareFilter) string {
	t.Helper()
	list, err := s.FirmwareModels(ctx, s.Read(), f)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, m := range list {
		fmt.Fprintf(&b, "%s %s/%s %d devices %d parts:", m.Part, m.Manufacturer, m.Model, m.Devices, m.Parts)
		for _, v := range m.Versions {
			mark := ""
			if v.Differs {
				mark = "!"
			}
			if v.Wanted {
				mark += "*"
			}
			fmt.Fprintf(&b, " %s%s=%d/%d", mark, v.Version, v.Devices, v.Parts)
		}
		if m.Want != nil {
			fmt.Fprintf(&b, ", wants %s %s, %d differ", m.Want.Rule, m.Want.Firmware, m.Differ)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// fleet of three servers of one model in two spellings, one switch, and disks of which one server has two versions.
func firmwareFleet(t *testing.T, s *Store) (cn [3]int64, sw int64) {
	t.Helper()
	for i, v := range []string{"2.9.4", "2.14.1", "2.10.2"} {
		cn[i] = add(t, s, fmt.Sprintf("cn%d", i+1), "server", func(in *model.DeviceInput) {
			// One is known by what it calls itself.
			if i > 0 {
				in.RecordedManufacturer, in.RecordedModel = "Dell", "PowerEdge R760"
			}
		})
		disk := func(name, revision string) map[string]any {
			return map[string]any{"name": name, "model": "GOODDISK 7T", "serial": name + fmt.Sprint(i), "revision": revision}
		}
		disks := table{disk("sda", "GDC5602Q"), disk("sdb", "GDC5602Q")}
		if i == 2 {
			disks = table{disk("sda", "GDC5602Q"), disk("sdb", "GDC5702Q"), disk("sdc", "GDC7202Q")}
		}
		readFirmware(t, s, cn[i], "ssh", true, map[string]any{"system.manufacturer": "Dell Inc.", "system.product": "PowerEdge R760", "bios.version": v, "storage.disks": disks})
	}
	sw = add(t, s, "sw1", "switch", func(in *model.DeviceInput) {
		in.RecordedManufacturer, in.RecordedModel = "Cisco", "Nexus 93180YC-FX"
	})
	readFirmware(t, s, sw, "snmp", true, map[string]any{"snmp.firmware": "9.3(8)"})
	return cn, sw
}

func TestFirmwareModels(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	cn, _ := firmwareFleet(t, s)
	// The third is one device of the disk's three, though it is in each of two counts.
	want := "bios Dell/PowerEdge R760 3 devices 3 parts: 2.9.4=1/1 2.10.2=1/1 2.14.1=1/1\n" +
		"system Cisco/Nexus 93180YC-FX 1 devices 1 parts: 9.3(8)=1/1\n" +
		"disk /GOODDISK 7T 3 devices 7 parts: GDC5602Q=3/5 GDC5702Q=1/1 GDC7202Q=1/1\n"
	if got := listed(t, s, ctx, FirmwareFilter{}); got != want {
		t.Errorf("without a want:\n%s\nwant\n%s", got, want)
	}
	if got := listed(t, s, ctx, FirmwareFilter{Differ: true}); got != "" {
		t.Errorf("nothing is wanted and\n%s differs", got)
	}
	wanted(t, s, model.FirmwareWantInput{Part: "bios", Manufacturer: "Dell Inc.", Model: "poweredge r760", Firmware: "2.10.2"})
	disk := wanted(t, s, model.FirmwareWantInput{Part: "disk", Model: "GOODDISK 7T", Firmware: " GDC7202Q ", Rule: "exact"})
	wanted(t, s, model.FirmwareWantInput{Part: "gpu", Manufacturer: "NVIDIA", Model: "H100 80GB HBM3", Firmware: "96.00.89.00.01"})
	want = "bios Dell/PowerEdge R760 3 devices 3 parts: !2.9.4=1/1 *2.10.2=1/1 2.14.1=1/1, wants least 2.10.2, 1 differ\n" +
		"system Cisco/Nexus 93180YC-FX 1 devices 1 parts: 9.3(8)=1/1\n" +
		"gpu NVIDIA/H100 80GB HBM3 0 devices 0 parts: *96.00.89.00.01=0/0, wants least 96.00.89.00.01, 0 differ\n" +
		"disk /GOODDISK 7T 3 devices 7 parts: !GDC5602Q=3/5 !GDC5702Q=1/1 *GDC7202Q=1/1, wants exact GDC7202Q, 3 differ\n"
	if got := listed(t, s, ctx, FirmwareFilter{}); got != want {
		t.Errorf("with wants:\n%s\nwant\n%s", got, want)
	}
	lines := strings.SplitAfter(want, "\n")
	for _, c := range []struct {
		f    FirmwareFilter
		want string
	}{
		{FirmwareFilter{Differ: true}, lines[0] + lines[3]},
		{FirmwareFilter{Part: "disk"}, lines[3]},
		{FirmwareFilter{Q: "nexus CISCO"}, lines[1]},
		{FirmwareFilter{Q: "nexus dell"}, ""},
	} {
		if got := listed(t, s, ctx, c.f); got != c.want {
			t.Errorf("%+v:\n%s\nwant\n%s", c.f, got, c.want)
		}
	}
	// The devices behind a count are as many as it says.
	devices := func(f FirmwareFilter) string {
		t.Helper()
		list, err := s.FirmwareDevices(ctx, s.Read(), f)
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		for _, d := range list {
			mark := ""
			if d.Differs {
				mark = "!"
			}
			fmt.Fprintf(&b, "%s %s %s%s%s;", d.DeviceName, d.Part, mark, d.Version, d.Slots)
		}
		return b.String()
	}
	for _, c := range []struct {
		f    FirmwareFilter
		want string
	}{
		{FirmwareFilter{Part: "bios", Manufacturer: "Dell", Model: "PowerEdge R760"}, "cn1 bios !2.9.4[];cn2 bios 2.14.1[];cn3 bios 2.10.2[];"},
		{FirmwareFilter{Part: "bios", Manufacturer: "Dell", Model: "PowerEdge R760", Differ: true}, "cn1 bios !2.9.4[];"},
		{FirmwareFilter{Part: "disk", Model: "GOODDISK 7T", Version: "GDC5602Q"}, "cn1 disk !GDC5602Q[sda sdb];cn2 disk !GDC5602Q[sda sdb];cn3 disk !GDC5602Q[sda];"},
		{FirmwareFilter{DeviceID: cn[2]}, "cn3 bios 2.10.2[];cn3 disk !GDC5602Q[sda];cn3 disk !GDC5702Q[sdb];cn3 disk GDC7202Q[sdc];"},
		{FirmwareFilter{Q: "sw1"}, "sw1 system 9.3(8)[];"},
		{FirmwareFilter{Part: "bios", Model: "PowerEdge R1"}, ""},
		// The name alone is of any maker, and of none where that is asked for.
		{FirmwareFilter{Model: "poweredge r760", Differ: true}, "cn1 bios !2.9.4[];"},
		{FirmwareFilter{Model: "PowerEdge R760", NoMaker: true}, ""},
		{FirmwareFilter{Model: "GOODDISK 7T", NoMaker: true, Version: "GDC7202Q"}, "cn3 disk GDC7202Q[sdc];"},
	} {
		if got := devices(c.f); got != c.want {
			t.Errorf("devices of %+v:\n%s\nwant\n%s", c.f, got, c.want)
		}
	}
	// With the want gone nothing differs.
	write(t, s, func(tx *sql.Tx) error { return s.DeleteFirmwareWant(ctx, tx, disk, 1) })
	if got := devices(FirmwareFilter{Part: "disk", Differ: true}); got != "" {
		t.Errorf("still %s", got)
	}
}

func TestFirmwareWants(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	in := model.FirmwareWantInput{Part: "bios", Manufacturer: "Dell Inc.", Model: "PowerEdge R760", Firmware: "2.14.1", URL: "https://example.com/bios"}
	id := wanted(t, s, in)
	if w, err := s.GetFirmwareWant(ctx, s.Read(), id); err != nil || w.Rule != "least" || w.Firmware != "2.14.1" || w.Tell {
		t.Errorf("%+v %v", w, err)
	}
	if got, err := s.FirmwareWantID(ctx, s.Read(), "bios", "DELL", "poweredge r760"); got != id || err != nil {
		t.Errorf("found %d: %v", got, err)
	}
	if _, err := s.FirmwareWantID(ctx, s.Read(), "bmc", "Dell", "PowerEdge R760"); err != ErrNotFound {
		t.Errorf("found the BMC's: %v", err)
	}
	for field, bad := range map[string]model.FirmwareWantInput{
		"model":    {Part: "bios", Model: " ", Firmware: "1.0"},
		"firmware": {Part: "bios", Model: "X", Firmware: "N/A"},
		"url":      {Part: "bios", Model: "X", Firmware: "1.0", URL: "javascript:alert(1)"},
		// The same model, as another person writes its maker.
		"model ": {Part: "bios", Manufacturer: "Dell", Model: "PowerEdge R760", Firmware: "2.15.0"},
	} {
		err := s.Write(ctx, func(tx *sql.Tx) error { _, err := s.CreateFirmwareWant(ctx, tx, &bad); return err })
		var fe *FieldError
		if !errors.As(err, &fe) || fe.Field != strings.TrimSpace(field) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	in.Firmware, in.Rule = "2.15.0", "exact"
	write(t, s, func(tx *sql.Tx) error { return s.UpdateFirmwareWant(ctx, tx, id, 1, &in) })
	err := s.Write(ctx, func(tx *sql.Tx) error { return s.UpdateFirmwareWant(ctx, tx, id, 1, &in) })
	var old *VersionError
	if !errors.As(err, &old) || old.Current.(*model.FirmwareWant).Firmware != "2.15.0" {
		t.Errorf("a change from an old version: %v", err)
	}
	write(t, s, func(tx *sql.Tx) error { return s.DeleteFirmwareWant(ctx, tx, id, 2) })
	if list, err := s.ListFirmwareWants(ctx, s.Read()); err != nil || len(list) != 0 {
		t.Errorf("%v %v", list, err)
	}
}

// Only a wanted version that is to be told makes issues, and they follow what the devices have and what is wanted.
func TestFirmwareIssues(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	cn, sw := firmwareFleet(t, s)
	is := func(what string, id int64, want ...string) {
		t.Helper()
		var got []string
		for _, i := range get(t, s, id).Issues {
			if i.Code == health.Firmware {
				got = append(got, i.Level+" "+i.Subject+": "+i.Detail)
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	bios := model.FirmwareWantInput{Part: "bios", Manufacturer: "Dell", Model: "PowerEdge R760", Firmware: "2.10.2"}
	id := wanted(t, s, bios)
	is("not to be told", cn[0])
	set := func(change func(in *model.FirmwareWantInput)) []int64 {
		t.Helper()
		change(&bios)
		write(t, s, func(tx *sql.Tx) error {
			w, err := s.GetFirmwareWant(ctx, tx, id)
			if err != nil {
				return err
			}
			return s.UpdateFirmwareWant(ctx, tx, id, w.Version, &bios)
		})
		changed, err := s.RecheckFirmware(ctx, bios.Part, bios.Manufacturer, bios.Model)
		if err != nil {
			t.Fatal(err)
		}
		return changed
	}
	if changed := set(func(in *model.FirmwareWantInput) { in.Tell = true }); !slices.Equal(changed, cn[:1]) {
		t.Errorf("told of %v", changed)
	}
	is("older", cn[0], "warning BIOS: 2.9.4, wanted 2.10.2 or later")
	is("newer", cn[1])
	is("the same", cn[2])
	if changed := set(func(in *model.FirmwareWantInput) { in.Firmware, in.Rule = "2.14.1", "exact" }); len(changed) != 1 {
		t.Errorf("told of %v", changed)
	}
	is("another version is wanted", cn[0], "warning BIOS: 2.9.4, wanted 2.14.1")
	is("and this one", cn[1])
	is("not any more", cn[2], "warning BIOS: 2.10.2, wanted 2.14.1")
	// It is flashed.
	readFirmware(t, s, cn[0], "ssh", false, map[string]any{"bios.version": "2.14.1"})
	is("flashed", cn[0])
	// Being taken out, nobody updates it.
	if err := change(s, cn[2], func(in *model.DeviceInput) { in.Status = "decommissioning" }); err != nil {
		t.Fatal(err)
	}
	is("on its way out", cn[2])
	if err := change(s, cn[2], func(in *model.DeviceInput) { in.Status = "active" }); err != nil {
		t.Fatal(err)
	}
	is("back", cn[2], "warning BIOS: 2.10.2, wanted 2.14.1")
	// It turns out to be another model.
	if err := change(s, cn[2], func(in *model.DeviceInput) { in.RecordedModel = "PowerEdge R660" }); err != nil {
		t.Fatal(err)
	}
	is("another model", cn[2])
	if err := change(s, cn[2], func(in *model.DeviceInput) { in.RecordedModel = "PowerEdge R760" }); err != nil {
		t.Fatal(err)
	}
	// Two versions of one disk are one issue, and a switch has its own.
	disk := wanted(t, s, model.FirmwareWantInput{Part: "disk", Model: "GOODDISK 7T", Firmware: "GDC7202Q", Tell: true})
	wanted(t, s, model.FirmwareWantInput{Part: "system", Manufacturer: "Cisco", Model: "Nexus 93180YC-FX", Firmware: "10.2(3)F", Tell: true})
	is("two disks", cn[2], "warning BIOS: 2.10.2, wanted 2.14.1", "warning GOODDISK 7T: GDC5602Q, GDC5702Q, wanted GDC7202Q or later")
	is("a switch", sw, "warning : 9.3(8), wanted 10.2(3)F or later")
	// Forgotten, in a write that looks at its devices at the end.
	write(t, s, func(tx *sql.Tx) error {
		gathering, all := s.GatherRechecks(ctx)
		if err := s.DeleteFirmwareWant(gathering, tx, disk, 1); err != nil {
			return err
		}
		return all(tx)
	})
	is("forgotten", cn[2], "warning BIOS: 2.10.2, wanted 2.14.1")
	if changed := set(func(in *model.FirmwareWantInput) { in.Tell = false }); !slices.Equal(changed, cn[2:]) {
		t.Errorf("told of %v", changed)
	}
	is("not told any more", cn[2])
}

// Somebody of one room counts what is there, and is not told of a model that others have.
func TestFirmwareOfSomePlaces(t *testing.T) {
	s := open(t)
	_, _, racks := fixture(t, s)
	cn, _ := firmwareFleet(t, s)
	if err := change(s, cn[1], func(in *model.DeviceInput) { in.RackID, in.PositionU = &racks, ptr(int64(1)) }); err != nil {
		t.Fatal(err)
	}
	wanted(t, s, model.FirmwareWantInput{Part: "gpu", Model: "H100", Firmware: "96.00.89.00.01"})
	wanted(t, s, model.FirmwareWantInput{Part: "bios", Manufacturer: "Dell", Model: "PowerEdge R760", Firmware: "2.15.0"})
	room := *get(t, s, cn[1]).RoomID
	some := WithAccess(context.Background(), &Access{User: 1, Grants: []Grant{{Role: "viewer", Room: room}}})
	want := "bios Dell/PowerEdge R760 1 devices 1 parts: !2.14.1=1/1 *2.15.0=0/0, wants least 2.15.0, 1 differ\ndisk /GOODDISK 7T 1 devices 2 parts: GDC5602Q=1/2\n"
	if got := listed(t, s, some, FirmwareFilter{}); got != want {
		t.Errorf("%s\nwant\n%s", got, want)
	}
	if list, err := s.FirmwareDevices(some, s.Read(), FirmwareFilter{}); err != nil || len(list) != 2 {
		t.Errorf("%v %v", list, err)
	}
	if list, err := s.FirmwareDevices(some, s.Read(), FirmwareFilter{DeviceID: cn[0]}); err != nil || len(list) != 0 {
		t.Errorf("%v %v", list, err)
	}
}

// The list reads the index of the versions alone, and no row of a table that has one for each of some hundred thousand
// parts.
func TestFirmwareListReadsAnIndex(t *testing.T) {
	storetest.OnlySQLite(t)
	s := open(t)
	firmwareFleet(t, s)
	r := &recorder{querier: s.Read()}
	if _, err := s.FirmwareModels(context.Background(), r, FirmwareFilter{}); err != nil {
		t.Fatal(err)
	}
	got := plan(t, s, r.seen)
	for _, want := range []string{"SCAN device_firmware USING COVERING INDEX device_firmware_model", "USING COVERING INDEX device_firmware_mixed"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "TEMP B-TREE FOR GROUP BY") {
		t.Errorf("it sorts:\n%s", got)
	}
}
