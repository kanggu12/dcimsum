package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/hwparts"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Disposals: the devices that leave, which way and when, and what was done with their disks. A record outlives its
// device and says itself what that was.

// DeviceParts are the parts of a device that collection saw.
func (s *Store) DeviceParts(ctx context.Context, q querier, id int64) ([]hwparts.Part, error) {
	list, err := s.ListFacts(ctx, q, id)
	if err != nil {
		return nil, err
	}
	facts := make(map[string]json.RawMessage, len(list))
	for _, f := range list {
		facts[f.Key] = json.RawMessage(f.Value)
	}
	return hwparts.Of(facts), nil
}

// DisposalFilter narrows a list of disposals. Zero values do not filter.
type DisposalFilter struct {
	// State is open for those that are planned and done for those that have left.
	State            string
	RoomID, DeviceID int64
	// From and To are the days that they left on or between.
	From, To string
	// Q is words that are each in what the device was, the receiver, a paper's number, the note or a disk.
	Q string
}

// disposalText are the columns that a word is looked for in, of a disposal as t.
var disposalText = []string{"t.name", "t.serial", "t.asset_tag", "t.manufacturer", "t.model", "CASE WHEN t.device_id IS NULL THEN t.place ELSE '' END", "t.receiver", "t.document", "t.done_by", "t.note"}

// ListDisposals lists the disposals that match f: those that are planned by the day they are to leave, then those that
// have left, the last first. Disks are counted and not listed.
func (s *Store) ListDisposals(ctx context.Context, q querier, f DisposalFilter) ([]model.Disposal, error) {
	var conds []string
	var args []any
	add := func(cond string, a ...any) { conds, args = append(conds, cond), append(args, a...) }
	switch f.State {
	case "open":
		add("t.done_on IS NULL")
	case "done":
		add("t.done_on IS NOT NULL")
	}
	if f.RoomID != 0 {
		add(isIn("t"), f.RoomID, f.RoomID)
	}
	if f.DeviceID != 0 {
		add("t.device_id = ?", f.DeviceID)
	}
	if f.From != "" {
		add("t.done_on >= ?", f.From)
	}
	if f.To != "" {
		add("t.done_on <= ?", f.To)
	}
	for _, w := range strings.Fields(f.Q) {
		own, list := anyIn([]string{w}, disposalText...)
		disk, more := anyIn([]string{w}, "k.name", "k.model", "k.serial", "k.certificate")
		add("("+own+" OR EXISTS (SELECT 1 FROM disposal_disks k WHERE k.disposal_id = t.id AND "+disk+"))", append(list, more...)...)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	out, err := queryAll[model.Disposal](ctx, q, selectFrom[model.Disposal]("disposals")+" t"+where, args...)
	if err != nil {
		return nil, err
	}
	if err := fillDisposals(ctx, q, out); err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b model.Disposal) int {
		if (a.DoneOn == nil) != (b.DoneOn == nil) {
			if a.DoneOn == nil {
				return -1
			}
			return 1
		}
		if a.DoneOn != nil {
			return cmp.Or(cmp.Compare(*b.DoneOn, *a.DoneOn), naturalCompare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
		}
		// One without a day comes after those with one.
		return cmp.Or(cmp.Compare(dayOr(a.PlannedOn, "9"), dayOr(b.PlannedOn, "9")), naturalCompare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

func dayOr(day *string, other string) string {
	if day == nil {
		return other
	}
	return *day
}

// fillDisposals adds the names of the rooms and people, the counts of the disks and whether the day has passed.
func fillDisposals(ctx context.Context, q querier, list []model.Disposal) error {
	if len(list) == 0 {
		return nil
	}
	day, err := today(ctx, q)
	if err != nil {
		return err
	}
	rooms, err := namesBy(ctx, q, "SELECT id, name FROM rooms")
	if err != nil {
		return err
	}
	people, err := namesBy(ctx, q, "SELECT id, username FROM users")
	if err != nil {
		return err
	}
	var devices []int64
	for _, d := range list {
		if d.DeviceID != nil {
			devices = append(devices, *d.DeviceID)
		}
	}
	at, err := standing(ctx, q, devices)
	if err != nil {
		return err
	}
	counts, left := map[int64]int64{}, map[int64]int64{}
	rows, err := q.QueryContext(ctx, "SELECT disposal_id, count(*), sum(CASE WHEN erased = 'none' THEN 1 ELSE 0 END) FROM disposal_disks GROUP BY disposal_id")
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, n, none int64
		if err := rows.Scan(&id, &n, &none); err != nil {
			rows.Close()
			return err
		}
		counts[id], left[id] = n, none
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	for i := range list {
		d := &list[i]
		d.DiskCount, d.Unerased = counts[d.ID], left[d.ID]
		d.Late = d.DoneOn == nil && d.PlannedOn != nil && *d.PlannedOn < day
		if d.DeviceID != nil {
			now := at[*d.DeviceID]
			d.RoomID, d.Place, d.TeamID = now.room, now.words, now.team
		}
		if d.RoomID != nil {
			d.RoomName = rooms[*d.RoomID]
		}
		if d.UserID != nil {
			d.By = people[*d.UserID]
		}
	}
	return nil
}

// GetDisposal is one disposal with its disks.
func (s *Store) GetDisposal(ctx context.Context, q querier, id int64) (*model.Disposal, error) {
	d, err := queryOne[model.Disposal](ctx, q, selectFrom[model.Disposal]("disposals")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	one := []model.Disposal{*d}
	if err := fillDisposals(ctx, q, one); err != nil {
		return nil, err
	}
	if err := FillDisks(ctx, q, one); err != nil {
		return nil, err
	}
	return &one[0], s.fillUnlisted(ctx, q, &one[0])
}

// fillUnlisted says which disks are in a device that is to leave and not in its record.
func (s *Store) fillUnlisted(ctx context.Context, q querier, d *model.Disposal) error {
	if d.DeviceID == nil || d.DoneOn != nil {
		return nil
	}
	all, err := s.disksOf(ctx, q, *d.DeviceID)
	if err != nil {
		return err
	}
	for _, k := range all {
		if !slices.ContainsFunc(*d.Disks, func(v model.DisposalDisk) bool {
			// One without a number is the one in the same place.
			return hwparts.Same(v.Serial, k.Serial) || (v.Serial == "" || k.Serial == "") && strings.EqualFold(v.Name, k.Name)
		}) {
			d.Unlisted = append(d.Unlisted, k)
		}
	}
	return nil
}

// FillDisks adds the disks of each of some disposals.
func FillDisks(ctx context.Context, q querier, list []model.Disposal) error {
	type row struct {
		Of int64 `db:"disposal_id"`
		model.DisposalDisk
	}
	at := map[int64]*[]model.DisposalDisk{}
	ids := make([]int64, len(list))
	for i := range list {
		ids[i] = list[i].ID
		disks := []model.DisposalDisk{}
		list[i].Disks, at[list[i].ID] = &disks, &disks
	}
	for part := range slices.Chunk(ids, 1000) {
		rows, err := queryAll[row](ctx, q, selectFrom[row]("disposal_disks")+" WHERE disposal_id IN ("+inList(slices.Clone(part))+") ORDER BY disposal_id, seq")
		if err != nil {
			return err
		}
		for _, r := range rows {
			*at[r.Of] = append(*at[r.Of], r.DisposalDisk)
		}
	}
	return nil
}

// checkDisposal tidies a disposal, and takes from its device what it does not say itself.
func (s *Store) checkDisposal(ctx context.Context, tx *sql.Tx, in *model.DisposalInput, id int64) error {
	for _, v := range []*string{&in.Name, &in.Manufacturer, &in.Model, &in.Serial, &in.AssetTag, &in.Place, &in.Receiver, &in.Document, &in.DoneBy, &in.Note} {
		*v = strings.TrimSpace(*v)
	}
	for _, day := range []struct {
		at    **string
		field string
	}{{&in.BoughtOn, "bought_on"}, {&in.PlannedOn, "planned_on"}} {
		if err := cleanDay(day.at, day.field); err != nil {
			return err
		}
	}
	now, err := today(ctx, tx)
	if err != nil {
		return err
	}
	if err := doneDay(&in.DoneOn, "done_on", now); err != nil {
		return err
	}
	if err := mustExist(ctx, tx, "rooms", in.RoomID, "room_id"); err != nil {
		return err
	}
	if in.DeviceID != nil {
		if err := mustExist(ctx, tx, "devices", in.DeviceID, "device_id"); err != nil {
			return err
		}
		if err := mayChange(ctx, tx, "devices", *in.DeviceID); err != nil {
			return err
		}
		if in.DoneOn == nil {
			// One record at a time says how a device is to leave.
			there, err := refs(ctx, tx, "disposal", "SELECT id, name FROM disposals WHERE device_id = ? AND done_on IS NULL AND id <> ?", *in.DeviceID, id)
			if err != nil {
				return err
			}
			if len(there) > 0 {
				return &InUseError{Detail: "the device is to leave already", Blockers: there}
			}
		}
		d, err := s.GetDevice(ctx, seen{tx}, *in.DeviceID)
		if err != nil {
			return err
		}
		in.RoomID, in.Place = d.RoomID, stoodAt(d.RoomName, d.RackName, d.PositionU)
		in.Name, in.Kind = firstOf(in.Name, d.Name), firstOf(in.Kind, d.Kind)
		in.Manufacturer, in.Model = firstOf(in.Manufacturer, d.RecordedManufacturer, d.Observed.Manufacturer), firstOf(in.Model, d.RecordedModel, d.Observed.Model)
		in.Serial, in.AssetTag = firstOf(in.Serial, d.RecordedSerial, d.Observed.Serial), firstOf(in.AssetTag, d.AssetTag)
		if in.BoughtOn == nil {
			in.BoughtOn = d.BoughtOn
		}
		if in.Disks == nil && id == 0 {
			disks, err := s.disksOf(ctx, tx, d.ID)
			if err != nil {
				return err
			}
			in.Disks = &disks
		}
	}
	in.Kind, in.Way = firstOf(in.Kind, "server"), firstOf(in.Way, "recycled")
	if in.Name == "" {
		return &FieldError{Code: "required", Field: "name", Detail: "a device that is not on record here needs its name"}
	}
	if in.Disks == nil {
		return nil
	}
	for i := range *in.Disks {
		k := &(*in.Disks)[i]
		for _, v := range []*string{&k.Name, &k.Model, &k.Serial, &k.ErasedBy, &k.Certificate} {
			*v = strings.TrimSpace(*v)
		}
		if err := doneDay(&k.ErasedOn, "erased_on", now); err != nil {
			return err
		}
		switch k.Erased = firstOf(k.Erased, "none"); {
		case k.Erased == "none":
			// What was said of something that was not done after all is no proof of anything.
			k.ErasedOn, k.ErasedBy, k.Certificate = nil, "", ""
		case k.ErasedOn == nil:
			on := now
			if in.DoneOn != nil && *in.DoneOn < on {
				on = *in.DoneOn
			}
			k.ErasedOn = &on
		}
	}
	return nil
}

// stoodAt is where a device is, in words: its room, its rack and its unit.
func stoodAt(room, rack string, unit *int64) string {
	words := room
	if rack != "" {
		words = strings.TrimSpace(words + " " + rack)
	}
	if unit != nil {
		words += fmt.Sprintf(" U%d", *unit)
	}
	return words
}

// stand is where a device on record is now.
type stand struct {
	room, team *int64
	words      string
	warranty   *string
}

// standing is where devices are now. A record says that of a device on record, wherever that was when it was written down:
// whoever sees the device sees where it is, and not where it once was.
func standing(ctx context.Context, q querier, ids []int64) (map[int64]stand, error) {
	out := map[int64]stand{}
	slices.Sort(ids)
	for part := range slices.Chunk(slices.Compact(ids), 1000) {
		rows, err := q.QueryContext(ctx, "SELECT d.id, m.id, coalesce(m.name, ''), coalesce(r.name, ''), d.position_u, "+ofTeam+", d.warranty_ends FROM devices d LEFT JOIN racks r ON r.id = d.rack_id LEFT JOIN rooms m ON m.id = "+roomOf+" WHERE d.id IN ("+inList(slices.Clone(part))+")")
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var room, unit, team *int64
			var name, rack string
			var warranty *string
			if err := rows.Scan(&id, &room, &name, &rack, &unit, &team, &warranty); err != nil {
				rows.Close()
				return nil, err
			}
			out[id] = stand{room, team, stoodAt(name, rack, unit), warranty}
		}
		if err := closeRows(rows); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// isIn is the SQL of a record t in a room, which stands in it twice: that of its device now, or without one its own.
func isIn(t string) string {
	return "(" + t + ".device_id IS NULL AND " + t + ".room_id = ? OR " + t + ".device_id IN (SELECT d.id FROM devices d LEFT JOIN racks r ON r.id = d.rack_id WHERE " + roomOf + " = ?))"
}

// disksOf are the disks of a device as collection saw them, with nothing done with them yet.
func (s *Store) disksOf(ctx context.Context, q querier, id int64) ([]model.DisposalDisk, error) {
	all, err := s.DeviceParts(ctx, q, id)
	if err != nil {
		return nil, err
	}
	out := []model.DisposalDisk{}
	for _, p := range all {
		if p.Kind == hwparts.Disk {
			out = append(out, model.DisposalDisk{Name: p.Slot, Model: strings.TrimSpace(p.Manufacturer + " " + p.Model), Serial: p.Serial, SizeBytes: p.SizeBytes, Media: p.Media, Erased: "none"})
		}
	}
	// By their names, and not the one that is not well first: it is a list to go through at the machine.
	slices.SortStableFunc(out, func(a, b model.DisposalDisk) int { return naturalCompare(a.Name, b.Name) })
	return out, nil
}

// writeDisks replaces the disks of a disposal; nil leaves them.
func writeDisks(ctx context.Context, tx *sql.Tx, id int64, disks *[]model.DisposalDisk) error {
	if disks == nil {
		return nil
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM disposal_disks WHERE disposal_id = ?", id); err != nil {
		return err
	}
	b := batch{tx: tx, into: "INSERT INTO disposal_disks (disposal_id, seq, name, model, serial, size_bytes, media, erased, erased_on, erased_by, certificate)"}
	for i, k := range *disks {
		if err := b.add(ctx, id, i, k.Name, k.Model, k.Serial, k.SizeBytes, k.Media, k.Erased, k.ErasedOn, k.ErasedBy, k.Certificate); err != nil {
			return err
		}
	}
	return b.write(ctx)
}

// CreateDisposal writes down that a device leaves.
func (s *Store) CreateDisposal(ctx context.Context, tx *sql.Tx, in *model.DisposalInput) (int64, error) {
	if err := s.checkDisposal(ctx, tx, in, 0); err != nil {
		return 0, err
	}
	stored := struct {
		model.DisposalInput
		UserID *int64 `db:"user_id"`
	}{DisposalInput: *in}
	if w, ok := writerOf(ctx); ok && w.UserID != 0 {
		stored.UserID = &w.UserID
	}
	id, err := insertRow(ctx, tx, "disposals", &stored)
	if err != nil {
		return 0, err
	}
	return id, writeDisks(ctx, tx, id, in.Disks)
}

// UpdateDisposal replaces a disposal if it is still at version.
func (s *Store) UpdateDisposal(ctx context.Context, tx *sql.Tx, id, version int64, in *model.DisposalInput) error {
	if err := s.checkDisposal(ctx, tx, in, id); err != nil {
		return err
	}
	if err := updateRow(ctx, tx, "disposals", id, version, in, func() (any, error) { return s.GetDisposal(ctx, seen{tx}, id) }); err != nil {
		return err
	}
	return writeDisks(ctx, tx, id, in.Disks)
}

// DeleteDisposal deletes the record of a disposal, and leaves the device as it is.
func (s *Store) DeleteDisposal(ctx context.Context, tx *sql.Tx, id, version int64) error {
	return deleteRow(ctx, tx, "disposals", id, version, func() (any, error) { return s.GetDisposal(ctx, seen{tx}, id) })
}

// forgetDevice takes a device that is deleted out of the records that outlive it, and leaves in them where it was last.
// Their version changes with that: who has one open would take it for what it was.
func forgetDevice(ctx context.Context, tx *sql.Tx, id int64) error {
	at, err := standing(ctx, tx, []int64{id})
	if err != nil {
		return err
	}
	last := at[id]
	if _, err := tx.ExecContext(ctx, "UPDATE disposals SET device_id = NULL, room_id = ?, place = ?, version = version + 1, updated_at = ? WHERE device_id = ?", last.room, last.words, model.Now(), id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE rmas SET version = version + 1, updated_at = ? WHERE id IN (SELECT rma_id FROM rma_items WHERE device_id = ?)", model.Now(), id); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE rma_items SET device_id = NULL, room_id = ?, place = ?, warranty_ends = CASE WHEN rma_id IN (SELECT id FROM rmas WHERE closed_on IS NULL) THEN coalesce(?, warranty_ends) ELSE warranty_ends END WHERE device_id = ?", last.room, last.words, last.warranty, id)
	return err
}
