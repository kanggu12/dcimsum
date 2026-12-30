package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/catalog"
	"github.com/kanggu12/dcimsum/internal/firmware"
	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
)

// The firmware on the parts of the devices (device_firmware), which is worked out from the facts as they are stored, and
// the versions that are wanted (firmware_wants).

// maxFirmwareName is the most letters of a slot, a maker, a model and a version that are kept, for an index of every
// database.
const maxFirmwareName = 191

// firmwareKeys are the facts that the parts are found in, and those that say which model a device calls itself, as a list
// for SQL. They are the program's own words, never input.
var firmwareKeys = "'" + strings.Join(append(slices.Clone(firmware.Keys), "system.manufacturer", "system.product", "bmc.system.manufacturer", "bmc.system.model"), "', '") + "'"

// slot is where the firmware of a device is.
type slot struct{ part, name string }

// keptPart is a part as it is stored.
type keptPart struct {
	firmware.Part
	// mixed is whether the device has another part of the same model with another version.
	mixed bool
}

// keepFirmware works out the firmware of a device's parts from the facts there are of it now, from every way that it is
// read, and writes what is another than it was.
func keepFirmware(ctx context.Context, tx *sql.Tx, deviceID int64) error {
	var maker, name string
	if err := tx.QueryRowContext(ctx, "SELECT recorded_manufacturer, recorded_model FROM devices WHERE id = ?", deviceID).Scan(&maker, &name); err != nil {
		if err == sql.ErrNoRows {
			return nil
		}
		return err
	}
	read := map[string]firmware.Fact{}
	err := readRows(ctx, tx, "SELECT key, value, source, observed_at FROM facts WHERE device_id = ? AND key IN ("+firmwareKeys+")", []any{deviceID}, func(rows *sql.Rows) error {
		var key, value string
		var f firmware.Fact
		if err := rows.Scan(&key, &value, &f.Source, &f.Seen); err != nil {
			return err
		}
		f.Value = json.RawMessage(value)
		read[key] = f
		return nil
	})
	if err != nil {
		return err
	}
	was := map[slot]keptPart{}
	err = readRows(ctx, tx, "SELECT part, slot, source, manufacturer, model, version, mixed FROM device_firmware WHERE device_id = ?", []any{deviceID}, func(rows *sql.Rows) error {
		var p keptPart
		if err := rows.Scan(&p.Kind, &p.Slot, &p.Source, &p.Manufacturer, &p.Model, &p.Version, &p.mixed); err != nil {
			return err
		}
		was[slot{p.Kind, p.Slot}] = p
		return nil
	})
	if err != nil || len(read) == 0 && len(was) == 0 {
		return err
	}
	words := map[string]json.RawMessage{}
	for key, f := range read {
		words[key] = f.Value
	}
	maker, name = firmwareModel(maker, name, words)
	put := batch{tx: tx, into: "INSERT INTO device_firmware (device_id, part, slot, source, manufacturer, model, version, mixed)",
		after: " ON CONFLICT (device_id, part, slot) DO UPDATE SET source = excluded.source, manufacturer = excluded.manufacturer, model = excluded.model, version = excluded.version, mixed = excluded.mixed"}
	for _, p := range partsOf(read, asOf(ctx), maker, name) {
		at := slot{p.Kind, p.Slot}
		old, had := was[at]
		delete(was, at)
		if had && old == p {
			continue
		}
		if err := put.add(ctx, deviceID, p.Kind, p.Slot, p.Source, p.Manufacturer, p.Model, p.Version, p.mixed); err != nil {
			return err
		}
	}
	if err := put.write(ctx); err != nil {
		return err
	}
	// What is left was there and is not any more: a disk that was taken out.
	for at := range was {
		if _, err := tx.ExecContext(ctx, "DELETE FROM device_firmware WHERE device_id = ? AND part = ? AND slot = ?", deviceID, at.part, at.name); err != nil {
			return err
		}
	}
	return nil
}

// partsOf are the parts of a device as they are kept: under the names of the device where the firmware is made for it.
func partsOf(read map[string]firmware.Fact, now model.Millis, maker, name string) []keptPart {
	var out []keptPart
	for _, p := range firmware.Of(read, int64(now-staleAfter)) {
		if firmware.OfDevice(p.Kind) {
			p.Manufacturer, p.Model = maker, name
		}
		p.Slot, p.Manufacturer, p.Model, p.Version = clip(p.Slot), clip(p.Manufacturer), clip(p.Model), clip(p.Version)
		out = append(out, keptPart{Part: p})
	}
	for i := range out {
		out[i].mixed = slices.ContainsFunc(out, func(o keptPart) bool {
			return o.Kind == out[i].Kind && o.Model == out[i].Model && o.Manufacturer == out[i].Manufacturer && o.Version != out[i].Version
		})
	}
	return out
}

// clip is as much of a name as is kept.
func clip(s string) string {
	if r := []rune(s); len(r) > maxFirmwareName {
		return strings.TrimSpace(string(r[:maxFirmwareName]))
	}
	return s
}

// firmwareModel is the model that a device's own firmware is counted under: the one on record, and else what the device
// says it is, as the list of models has it (saidModels).
func firmwareModel(maker, name string, facts map[string]json.RawMessage) (string, string) {
	if name != "" {
		return clip(maker), clip(name)
	}
	maker = strings.TrimSpace(firstOf(factString(facts, "system.manufacturer"), factString(facts, "bmc.system.manufacturer")))
	name = strings.TrimSpace(firstOf(factString(facts, "system.product"), factString(facts, "bmc.system.model")))
	if !catalog.Says(name) {
		return "", ""
	}
	if !catalog.Says(maker) {
		maker = ""
	}
	return clip(maker), clip(name)
}

// renameFirmware puts the firmware of a device's own under the model that it has now: another one was recorded for it, or
// it came to say what it is.
func renameFirmware(ctx context.Context, tx *sql.Tx, deviceID int64, maker, name string, facts map[string]json.RawMessage) error {
	maker, name = firmwareModel(maker, name, facts)
	_, err := tx.ExecContext(ctx, "UPDATE device_firmware SET manufacturer = ?, model = ? WHERE device_id = ? AND part IN ('bios', 'bmc', 'system') AND (manufacturer <> ? OR model <> ?)",
		maker, name, deviceID, maker, name)
	return err
}

// FillFirmware works out the firmware of the devices that have none in the table, from the facts that an older dcimsum
// stored. It goes on in writes of some hundred devices, between which others get their turn, and says how many have some
// now. Where all is there already it only looks.
func (s *Store) FillFirmware(ctx context.Context) (int, error) {
	filled := 0
	for after := int64(0); ; {
		// Devices with nothing in the facts are looked at with every start, which reads no more than that there are none.
		some, err := ids(ctx, s.Read(), `SELECT d.id FROM devices d WHERE d.id > ? AND NOT EXISTS (SELECT 1 FROM device_firmware f WHERE f.device_id = d.id)
			AND EXISTS (SELECT 1 FROM facts f WHERE f.device_id = d.id AND f.key IN (`+firmwareKeys+`)) ORDER BY d.id LIMIT `+itoa(inOneGo), after)
		if err != nil || len(some) == 0 {
			return filled, err
		}
		after = some[len(some)-1]
		err = s.Write(ctx, func(tx *sql.Tx) error {
			for _, id := range some {
				if err := keepFirmware(ctx, tx, id); err != nil {
					return err
				}
			}
			var n int
			err := tx.QueryRowContext(ctx, "SELECT count(DISTINCT device_id) FROM device_firmware WHERE device_id IN ("+inList(some)+")").Scan(&n)
			filled += n
			return err
		})
		if err != nil {
			return filled, err
		}
	}
}

// Wants

// checkWant tidies a wanted version, and refuses a second one for the same model in another spelling.
func checkWant(ctx context.Context, tx *sql.Tx, id int64, in *model.FirmwareWantInput) error {
	in.Manufacturer, in.Model, in.Note, in.URL = strings.TrimSpace(in.Manufacturer), strings.TrimSpace(in.Model), strings.TrimSpace(in.Note), strings.TrimSpace(in.URL)
	in.Firmware = firmware.Tidy(in.Firmware)
	in.Rule = cmp.Or(in.Rule, firmware.Least)
	// The API holds all of these to it, and a file that is taken in does not go through that.
	if !slices.Contains(firmware.Kinds, in.Part) {
		return &FieldError{Code: "invalid", Field: "part", Detail: "one of " + strings.Join(firmware.Kinds, ", ")}
	}
	if !slices.Contains(firmware.Rules, in.Rule) {
		return &FieldError{Code: "invalid", Field: "rule", Detail: "one of " + strings.Join(firmware.Rules, ", ")}
	}
	for field, v := range map[string]string{"manufacturer": in.Manufacturer, "model": in.Model, "firmware": in.Firmware} {
		if clip(v) != v {
			return &FieldError{Code: "invalid", Field: field, Detail: fmt.Sprintf("%d letters at most", maxFirmwareName)}
		}
	}
	if in.Model == "" {
		return &FieldError{Code: "required", Field: "model", Detail: "a wanted version needs the model it is for"}
	}
	if !firmware.Told(in.Firmware) {
		return &FieldError{Code: "invalid", Field: "firmware", Detail: "that is not a version"}
	}
	if in.URL != "" {
		// It is shown as a link.
		if u, err := url.Parse(in.URL); err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
			return &FieldError{Code: "invalid", Field: "url", Detail: "not an address from https:// or http://"}
		}
	}
	all, err := wantsBy(ctx, tx, "")
	if err != nil {
		return err
	}
	if w := all[wantKey(in.Part, in.Manufacturer, in.Model)]; w != nil && w.ID != id {
		return &FieldError{Code: "taken", Field: "model", Detail: "a version is wanted for this model already: " + w.Firmware}
	}
	return nil
}

// wantKey tells the model of one kind of part from another, whatever way its maker is written.
func wantKey(part, maker, name string) string { return part + "\x00" + catalog.Key(maker, name) }

// wantsBy reads the wanted versions by the models they are for (wantKey). There are as many as somebody entered.
func wantsBy(ctx context.Context, q querier, where string) (map[string]*model.FirmwareWant, error) {
	all, err := queryAll[model.FirmwareWant](ctx, q, selectFrom[model.FirmwareWant]("firmware_wants")+where+" ORDER BY id")
	if err != nil {
		return nil, err
	}
	out := make(map[string]*model.FirmwareWant, len(all))
	for i := range all {
		out[wantKey(all[i].Part, all[i].Manufacturer, all[i].Model)] = &all[i]
	}
	return out, nil
}

// ListFirmwareWants is every wanted version, by its model.
func (s *Store) ListFirmwareWants(ctx context.Context, q querier) ([]model.FirmwareWant, error) {
	return queryAll[model.FirmwareWant](ctx, q, selectFrom[model.FirmwareWant]("firmware_wants")+" ORDER BY model, manufacturer, part, id")
}

// GetFirmwareWant is one wanted version.
func (s *Store) GetFirmwareWant(ctx context.Context, q querier, id int64) (*model.FirmwareWant, error) {
	return queryOne[model.FirmwareWant](ctx, q, selectFrom[model.FirmwareWant]("firmware_wants")+" WHERE id = ?", id)
}

// FirmwareWantID finds the wanted version of a model, whatever way its maker is written.
func (s *Store) FirmwareWantID(ctx context.Context, q querier, part, maker, name string) (int64, error) {
	all, err := wantsBy(ctx, q, "")
	if err != nil {
		return 0, err
	}
	if w := all[wantKey(part, strings.TrimSpace(maker), strings.TrimSpace(name))]; w != nil {
		return w.ID, nil
	}
	return 0, ErrNotFound
}

// CreateFirmwareWant keeps the wanted version of a model. The issues of its devices are found by RecheckFirmware, which
// the caller calls once this is stored.
func (s *Store) CreateFirmwareWant(ctx context.Context, tx *sql.Tx, in *model.FirmwareWantInput) (int64, error) {
	if err := checkWant(ctx, tx, 0, in); err != nil {
		return 0, err
	}
	id, err := insertRow(ctx, tx, "firmware_wants", in)
	if err != nil {
		return 0, err
	}
	return id, gatherFirmware(ctx, tx, in.Part, in.Manufacturer, in.Model)
}

// UpdateFirmwareWant replaces a wanted version if it is still at version.
func (s *Store) UpdateFirmwareWant(ctx context.Context, tx *sql.Tx, id, version int64, in *model.FirmwareWantInput) error {
	if err := checkWant(ctx, tx, id, in); err != nil {
		return err
	}
	if err := updateRow(ctx, tx, "firmware_wants", id, version, in, func() (any, error) { return s.GetFirmwareWant(ctx, seen{tx}, id) }); err != nil {
		return err
	}
	return gatherFirmware(ctx, tx, in.Part, in.Manufacturer, in.Model)
}

// DeleteFirmwareWant has any version of a model be as good as another again.
func (s *Store) DeleteFirmwareWant(ctx context.Context, tx *sql.Tx, id, version int64) error {
	was, err := s.GetFirmwareWant(ctx, tx, id)
	if err != nil {
		return err
	}
	if err := deleteRow(ctx, tx, "firmware_wants", id, version, func() (any, error) { return s.GetFirmwareWant(ctx, seen{tx}, id) }); err != nil {
		return err
	}
	return gatherFirmware(ctx, tx, was.Part, was.Manufacturer, was.Model)
}

// gatherFirmware notes the devices of a model for the look at the end of a write that changes many things (GatherRechecks).
func gatherFirmware(ctx context.Context, tx *sql.Tx, part, maker, name string) error {
	later := gatheredOf(ctx)
	if later == nil {
		return nil
	}
	some, err := toldOfFirmware(ctx, tx, part, maker, name)
	for _, id := range some {
		if _, there := later[id]; !there {
			later[id] = false
		}
	}
	return err
}

// RecheckFirmware finds the issues again of the devices with a part of a model, after a change of the version that is
// wanted for it, and gives the devices whose issues changed. It goes on in writes of some hundred devices: a model can be
// that of twenty thousand.
func (s *Store) RecheckFirmware(ctx context.Context, part, maker, name string) ([]int64, error) {
	some, err := toldOfFirmware(ctx, s.Read(), part, maker, name)
	if err != nil {
		return nil, err
	}
	return s.recheckDevices(ctx, some)
}

// toldOfFirmware are the devices whose issues a wanted version can change: those that have another one, when there is to
// be an issue for it, and those that have such an issue now.
func toldOfFirmware(ctx context.Context, q querier, part, maker, name string) ([]int64, error) {
	open, err := ids(ctx, q, "SELECT device_id FROM issues WHERE code = ? AND subject = ? AND closed_at IS NULL", health.Firmware, health.Short(firmwareSubject(part, name)))
	if err != nil {
		return nil, err
	}
	all, err := wantsBy(ctx, q, " WHERE tell = 1")
	if err != nil {
		return nil, err
	}
	if w := all[wantKey(part, maker, name)]; w != nil {
		names, err := spelledAs(ctx, q, part, ofModel(maker, name))
		if err != nil {
			return nil, err
		}
		good := map[string]bool{}
		for _, n := range names {
			err := readRows(ctx, q, "SELECT device_id, version FROM device_firmware WHERE part = ? AND manufacturer = ? AND model = ?", []any{part, n[0], n[1]}, func(rows *sql.Rows) error {
				var id int64
				var version string
				if err := rows.Scan(&id, &version); err != nil {
					return err
				}
				ok, known := good[version]
				if !known {
					ok = firmware.Meets(w.Rule, w.Firmware, version)
					good[version] = ok
				}
				if !ok {
					open = append(open, id)
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
		}
	}
	slices.Sort(open)
	return slices.Compact(open), nil
}

// ofModel is whether a maker and a name are those of one model, in any spelling.
func ofModel(maker, name string) func(maker, name string) bool {
	key := catalog.Key(maker, name)
	return func(m, n string) bool { return m == maker && n == name || catalog.Key(m, n) == key }
}

// ofAnyMaker is whether a name is that of a model, whoever makes it.
func ofAnyMaker(name string) func(maker, name string) bool {
	return func(m, n string) bool { return n == name || catalog.Key(m, n) == catalog.Key(m, name) }
}

// spelledAs are the makers and names that the parts of one model are kept with: Dell Inc. and Dell.
func spelledAs(ctx context.Context, q querier, part string, is func(maker, name string) bool) ([][2]string, error) {
	var out [][2]string
	err := readRows(ctx, q, "SELECT DISTINCT manufacturer, model FROM device_firmware WHERE part = ?", []any{part}, func(rows *sql.Rows) error {
		var n [2]string
		if err := rows.Scan(&n[0], &n[1]); err != nil {
			return err
		}
		if is(n[0], n[1]) {
			out = append(out, n)
		}
		return nil
	})
	return out, err
}

// firmwareSubject is what an issue of a version is about: the BIOS or the BMC of the device, nothing for the device itself,
// and the model of a part.
func firmwareSubject(part, name string) string {
	switch part {
	case firmware.BIOS:
		return "BIOS"
	case firmware.BMC:
		return "BMC"
	case firmware.System:
		return ""
	}
	return name
}

// firmwareOff is what some devices have in another version than is wanted, where that is to be an issue. The devices are a
// list for SQL.
func firmwareOff(ctx context.Context, tx *sql.Tx, devices string) (map[int64][]health.Off, error) {
	wants, err := wantsBy(ctx, tx, " WHERE tell = 1")
	if err != nil || len(wants) == 0 {
		return nil, err
	}
	out := map[int64][]health.Off{}
	err = readRows(ctx, tx, "SELECT device_id, part, manufacturer, model, version FROM device_firmware WHERE device_id IN ("+devices+") ORDER BY device_id, part, slot", nil, func(rows *sql.Rows) error {
		var id int64
		var part, maker, name, version string
		if err := rows.Scan(&id, &part, &maker, &name, &version); err != nil {
			return err
		}
		w := wants[wantKey(part, maker, name)]
		if w == nil || firmware.Meets(w.Rule, w.Firmware, version) {
			return nil
		}
		subject := firmwareSubject(part, w.Model)
		at := slices.IndexFunc(out[id], func(o health.Off) bool { return o.Subject == subject })
		if at < 0 {
			out[id], at = append(out[id], health.Off{Subject: subject, Want: w.Firmware, Newer: w.Rule == firmware.Least}), len(out[id])
		}
		if o := &out[id][at]; !slices.Contains(o.Have, version) {
			o.Have = append(o.Have, version)
		}
		return nil
	})
	return out, err
}

// Lists

// FirmwareFilter narrows the list of versions, and that of the devices that have them. Zero values do not filter.
type FirmwareFilter struct {
	Part string
	// Q is words to find in the maker and the model, and for devices in their names as well.
	Q string
	// Differ keeps only what is another version than the wanted one.
	Differ bool
	// These are for the devices: one model, or those with none, one version of it, and where the device is or which it is.
	// A model without a maker is of any, and with NoMaker of those that say none.
	Manufacturer, Model, Version string
	NoMaker, NoModel             bool
	RoomID, DeviceID             int64
}

// has is whether a text has every word of the filter.
func (f *FirmwareFilter) has(text string) bool {
	text = strings.ToLower(text)
	for _, w := range strings.Fields(strings.ToLower(f.Q)) {
		if !strings.Contains(text, w) {
			return false
		}
	}
	return true
}

// firmwareGroup is one model as the list of versions counts it.
type firmwareGroup struct {
	model.FirmwareModel
	names tally[[2]string]
	at    map[string]int
}

// FirmwareModels lists the versions of the firmware there are of each model, with the wanted one, in the order of the kinds
// of parts and in each the model of the most devices first.
func (s *Store) FirmwareModels(ctx context.Context, q querier, f FirmwareFilter) ([]model.FirmwareModel, error) {
	wants, err := wantsBy(ctx, q, "")
	if err != nil {
		return nil, err
	}
	groups := map[string]*firmwareGroup{}
	group := func(part, maker, name string) *firmwareGroup {
		key := wantKey(part, maker, name)
		g := groups[key]
		if g == nil {
			g = &firmwareGroup{FirmwareModel: model.FirmwareModel{Part: part, Versions: []model.FirmwareVersion{}, Want: wants[key]}, names: tally[[2]string]{}, at: map[string]int{}}
			groups[key] = g
		}
		return g
	}
	where, args := "", []any{}
	if f.Part != "" {
		where, args = " WHERE part = ?", append(args, f.Part)
	}
	// In the order of the index, which has all of it: no row of the table is read.
	err = readRows(ctx, q, `SELECT part, manufacturer, model, version, count(*), count(DISTINCT device_id) FROM device_firmware`+where+` GROUP BY part, manufacturer, model, version`, args, func(rows *sql.Rows) error {
		var part, maker, name, version string
		var parts, devices int64
		if err := rows.Scan(&part, &maker, &name, &version, &parts, &devices); err != nil {
			return err
		}
		g := group(part, maker, name)
		g.names[[2]string{maker, name}] += parts
		i, ok := g.at[version]
		if !ok {
			i = len(g.Versions)
			g.at[version] = i
			g.Versions = append(g.Versions, model.FirmwareVersion{Version: version})
			if w := g.Want; w != nil {
				v := &g.Versions[i]
				// The wanted one as a part writes it, which may leave out the day or a zero.
				v.Differs, v.Wanted = !firmware.Meets(w.Rule, w.Firmware, version), firmware.Meets(firmware.Exact, w.Firmware, version)
			}
		}
		v := &g.Versions[i]
		v.Parts, v.Devices = v.Parts+parts, v.Devices+devices
		g.Parts, g.Devices = g.Parts+parts, g.Devices+devices
		if v.Differs {
			g.Differ += devices
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// A device with two disks of one model that have two versions was counted with each, and is one device.
	type at struct {
		of     *firmwareGroup
		device int64
	}
	versions := map[at][2]int64{}
	where = " WHERE mixed = 1" + strings.Replace(where, " WHERE", " AND", 1)
	err = readRows(ctx, q, "SELECT DISTINCT part, manufacturer, model, device_id, version FROM device_firmware"+where, args, func(rows *sql.Rows) error {
		var part, maker, name, version string
		var device int64
		if err := rows.Scan(&part, &maker, &name, &device, &version); err != nil {
			return err
		}
		g := groups[wantKey(part, maker, name)]
		if g == nil {
			// It came between the two questions.
			return nil
		}
		k := at{g, device}
		n := versions[k]
		if n[0]++; n[0] > 1 {
			g.Devices--
		}
		if i, ok := g.at[version]; ok && g.Versions[i].Differs {
			if n[1]++; n[1] > 1 {
				g.Differ--
			}
		}
		versions[k] = n
		return nil
	})
	if err != nil {
		return nil, err
	}
	// A model that a version is wanted for and that nothing is of here is there to be changed, but not for somebody who sees
	// some places: it may be of another.
	if scopeOf(ctx) == nil {
		for _, w := range wants {
			if f.Part == "" || f.Part == w.Part {
				if g := group(w.Part, w.Manufacturer, w.Model); len(g.names) == 0 {
					g.names[[2]string{w.Manufacturer, w.Model}]++
				}
			}
		}
	}
	out := make([]model.FirmwareModel, 0, len(groups))
	for _, key := range slices.Sorted(maps.Keys(groups)) {
		g := groups[key]
		name, _ := g.names.most(func(a, b [2]string) int { return cmp.Or(cmp.Compare(a[1], b[1]), cmp.Compare(a[0], b[0])) })
		g.Manufacturer, g.Model = name[0], name[1]
		if f.Differ && g.Differ == 0 || !f.has(g.Manufacturer+" "+g.Model) {
			continue
		}
		// Where it stands among the others is seen also when nothing has it yet.
		if w := g.Want; w != nil && !slices.ContainsFunc(g.Versions, func(v model.FirmwareVersion) bool { return v.Wanted }) {
			g.Versions = append(g.Versions, model.FirmwareVersion{Version: w.Firmware, Wanted: true})
		}
		firmware.Sort(g.Versions, func(v model.FirmwareVersion) string { return v.Version })
		out = append(out, g.FirmwareModel)
	}
	slices.SortStableFunc(out, func(a, b model.FirmwareModel) int {
		return cmp.Or(cmp.Compare(slices.Index(firmware.Kinds, a.Part), slices.Index(firmware.Kinds, b.Part)), cmp.Compare(b.Devices, a.Devices), naturalCompare(a.Model, b.Model), naturalCompare(a.Manufacturer, b.Manufacturer))
	})
	return out, nil
}

// FirmwareDevices lists the parts that match f by the devices they are in: those of one device that are of one model and
// have one version are one entry.
func (s *Store) FirmwareDevices(ctx context.Context, q querier, f FirmwareFilter) ([]model.FirmwareDevice, error) {
	wants, err := wantsBy(ctx, q, "")
	if err != nil {
		return nil, err
	}
	var conds []string
	var args []any
	where := func(cond string, arg ...any) { conds, args = append(conds, cond), append(args, arg...) }
	if f.DeviceID != 0 {
		where("f.device_id = ?", f.DeviceID)
	}
	if f.Part != "" {
		where("f.part = ?", f.Part)
	}
	if f.Version != "" {
		where("f.version = ?", f.Version)
	}
	if f.RoomID != 0 {
		where(roomOf+" = ?", f.RoomID)
	}
	if f.NoModel {
		where("f.model = ''")
	}
	// The models that it can be, each in all its spellings.
	type models struct {
		part string
		is   func(maker, name string) bool
	}
	var of []models
	if f.Model != "" {
		is := ofModel(f.Manufacturer, f.Model)
		if f.Manufacturer == "" && !f.NoMaker {
			is = ofAnyMaker(f.Model)
		}
		for _, part := range firmware.Kinds {
			if f.Part == "" || f.Part == part {
				of = append(of, models{part, is})
			}
		}
	} else if f.Differ {
		// Nothing differs but from a wanted version: the parts of the other models are not read.
		for _, w := range wants {
			if f.Part == "" || f.Part == w.Part {
				of = append(of, models{w.Part, ofModel(w.Manufacturer, w.Model)})
			}
		}
	}
	if f.Model != "" || f.Differ {
		var any []string
		for _, m := range of {
			names, err := spelledAs(ctx, q, m.part, m.is)
			if err != nil {
				return nil, err
			}
			for _, n := range names {
				any = append(any, "f.part = ? AND f.manufacturer = ? AND f.model = ?")
				args = append(args, m.part, n[0], n[1])
			}
		}
		if len(any) == 0 {
			return []model.FirmwareDevice{}, nil
		}
		conds = append(conds, "("+strings.Join(any, " OR ")+")")
	}
	query := `SELECT f.device_id, d.name, m.id, ifnull(m.name, ''), r.id, ifnull(r.name, ''), d.position_u, f.part, f.manufacturer, f.model, f.version, f.slot
		FROM device_firmware f JOIN devices d ON d.id = f.device_id LEFT JOIN racks r ON r.id = d.rack_id LEFT JOIN rooms m ON m.id = ` + roomOf
	if len(conds) > 0 {
		query += " WHERE " + strings.Join(conds, " AND ")
	}
	out := []model.FirmwareDevice{}
	type at struct {
		device                     int64
		part, maker, name, version string
	}
	seen := map[at]int{}
	// The same few models and versions come thousands of times.
	keys := map[[3]string]*model.FirmwareWant{}
	err = readRows(ctx, q, query, args, func(rows *sql.Rows) error {
		var v model.FirmwareDevice
		var slot string
		if err := rows.Scan(&v.DeviceID, &v.DeviceName, &v.RoomID, &v.RoomName, &v.RackID, &v.RackName, &v.PositionU, &v.Part, &v.Manufacturer, &v.Model, &v.Version, &slot); err != nil {
			return err
		}
		k := at{v.DeviceID, v.Part, v.Manufacturer, v.Model, v.Version}
		if i, ok := seen[k]; ok {
			if slot != "" {
				out[i].Slots = append(out[i].Slots, slot)
			}
			return nil
		}
		of := [3]string{v.Part, v.Manufacturer, v.Model}
		w, ok := keys[of]
		if !ok {
			w = wants[wantKey(v.Part, v.Manufacturer, v.Model)]
			keys[of] = w
		}
		if w != nil {
			v.Wanted, v.Rule, v.Differs = w.Firmware, w.Rule, !firmware.Meets(w.Rule, w.Firmware, v.Version)
		}
		if f.Differ && !v.Differs || !f.has(v.DeviceName+" "+v.RackName+" "+v.Manufacturer+" "+v.Model+" "+v.Version) {
			return nil
		}
		v.Slots = []string{}
		if slot != "" {
			v.Slots = append(v.Slots, slot)
		}
		seen[k] = len(out)
		out = append(out, v)
		return nil
	})
	if err != nil {
		return nil, err
	}
	for i := range out {
		slices.SortFunc(out[i].Slots, naturalCompare)
	}
	slices.SortFunc(out, func(a, b model.FirmwareDevice) int {
		return cmp.Or(naturalCompare(a.DeviceName, b.DeviceName), cmp.Compare(a.DeviceID, b.DeviceID), cmp.Compare(slices.Index(firmware.Kinds, a.Part), slices.Index(firmware.Kinds, b.Part)),
			naturalCompare(a.Model, b.Model), naturalCompare(a.Manufacturer, b.Manufacturer), naturalCompare(a.Version, b.Version))
	})
	return out, nil
}
