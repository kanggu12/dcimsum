package store

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/hwparts"
	"github.com/kanggu12/dcimsum/internal/model"
)

// RMA: parts and devices that go back to their maker. A return is of the places that its items are of.

// RMAFilter narrows a list of returns. Zero values do not filter.
type RMAFilter struct {
	// State is open, closed, or late for those whose old part should have been sent back by now.
	State                     string
	RoomID, DeviceID, SpareID int64
	// Q is words that are each in the vendor, a number, the note, or what an item says of its device and part.
	Q string
}

// rmaText and rmaItemText are the columns that a word is looked for in.
var (
	rmaText     = []string{"t.vendor", "t.case_number", "t.rma_number", "t.contract", "t.sent_tracking", "t.received_tracking", "t.note"}
	rmaItemText = []string{"i.device_name", "i.device_serial", "i.asset_tag", "i.slot", "i.model", "i.part_number", "i.serial", "i.new_serial", "i.fault"}
)

// ListRMAs lists the returns that match f with their items: the open ones first, those with an old part to send back by
// its day, and then the others from the last.
func (s *Store) ListRMAs(ctx context.Context, q querier, f RMAFilter) ([]model.RMA, error) {
	day, err := today(ctx, q)
	if err != nil {
		return nil, err
	}
	var conds []string
	var args []any
	add := func(cond string, a ...any) { conds, args = append(conds, cond), append(args, a...) }
	item := func(cond string, a ...any) {
		add("EXISTS (SELECT 1 FROM rma_items i WHERE i.rma_id = t.id AND "+cond+")", a...)
	}
	switch f.State {
	case "open":
		add("t.closed_on IS NULL")
	case "closed":
		add("t.closed_on IS NOT NULL")
	case "late":
		add(rmaOwes+" AND t.return_due < ?", day)
	}
	if f.RoomID != 0 {
		item(isIn("i"), f.RoomID, f.RoomID)
	}
	if f.DeviceID != 0 {
		item("i.device_id = ?", f.DeviceID)
	}
	if f.SpareID != 0 {
		item("i.spare_id = ?", f.SpareID)
	}
	for _, w := range strings.Fields(f.Q) {
		own, a := anyIn([]string{w}, rmaText...)
		its, b := anyIn([]string{w}, rmaItemText...)
		add("("+own+" OR EXISTS (SELECT 1 FROM rma_items i WHERE i.rma_id = t.id AND "+its+"))", append(a, b...)...)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	out, err := queryAll[model.RMA](ctx, q, selectFrom[model.RMA]("rmas")+" t"+where, args...)
	if err != nil {
		return nil, err
	}
	if err := fillRMAs(ctx, q, out, day); err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b model.RMA) int {
		if (a.ClosedOn == nil) != (b.ClosedOn == nil) {
			if a.ClosedOn == nil {
				return -1
			}
			return 1
		}
		if a.ClosedOn != nil {
			return cmp.Or(cmp.Compare(*b.ClosedOn, *a.ClosedOn), cmp.Compare(b.ID, a.ID))
		}
		due := func(r *model.RMA) string {
			if r.Owes() {
				return *r.ReturnDue
			}
			return "9"
		}
		return cmp.Or(cmp.Compare(due(&a), due(&b)), cmp.Compare(b.ID, a.ID))
	})
	return out, nil
}

// rmaOwes is the SQL of a return, as t, whose old part is still to be sent back by a day (RMAInput.Owes).
const rmaOwes = "t.kind = 'advance' AND t.return_due IS NOT NULL AND t.sent_on IS NULL AND t.closed_on IS NULL"

// fillRMAs adds the items, who wrote each down and what the days say.
func fillRMAs(ctx context.Context, q querier, list []model.RMA, day string) error {
	if len(list) == 0 {
		return nil
	}
	people, err := namesBy(ctx, q, "SELECT id, username FROM users")
	if err != nil {
		return err
	}
	type row struct {
		Of int64 `db:"rma_id"`
		model.RMAItem
	}
	at := map[int64]*model.RMA{}
	ids := make([]int64, len(list))
	for i := range list {
		r := &list[i]
		r.Fill(day)
		if r.UserID != nil {
			r.By = people[*r.UserID]
		}
		r.Items, ids[i], at[r.ID] = []model.RMAItem{}, r.ID, r
	}
	for part := range slices.Chunk(ids, 1000) {
		rows, err := queryAll[row](ctx, q, selectFrom[row]("rma_items")+" WHERE rma_id IN ("+inList(slices.Clone(part))+") ORDER BY rma_id, seq")
		if err != nil {
			return err
		}
		var devices []int64
		for _, r := range rows {
			if r.DeviceID != nil {
				devices = append(devices, *r.DeviceID)
			}
		}
		where, err := standing(ctx, q, devices)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.DeviceID != nil {
				now := where[*r.DeviceID]
				r.RoomID, r.Place, r.TeamID = now.room, now.words, now.team
				if now.warranty != nil && at[r.Of].ClosedOn == nil {
					r.WarrantyEnds = now.warranty
				}
			}
			at[r.Of].Items = append(at[r.Of].Items, r.RMAItem)
		}
	}
	return nil
}

// GetRMA is one return with its notes, and which of the numbers of each item collection sees in the device now.
func (s *Store) GetRMA(ctx context.Context, q querier, id int64) (*model.RMA, error) {
	r, err := queryOne[model.RMA](ctx, q, selectFrom[model.RMA]("rmas")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	day, err := today(ctx, q)
	if err != nil {
		return nil, err
	}
	one := []model.RMA{*r}
	if err := fillRMAs(ctx, q, one, day); err != nil {
		return nil, err
	}
	r = &one[0]
	if r.Notes, err = queryAll[model.RMANote](ctx, q, selectFrom[model.RMANote]("rma_notes")+" WHERE rma_id = ? ORDER BY at, id", id); err != nil {
		return nil, err
	}
	return r, s.fillFound(ctx, q, r.Items)
}

// fillFound says of each item with a device which of its two serial numbers is in there.
func (s *Store) fillFound(ctx context.Context, q querier, items []model.RMAItem) error {
	seen := map[int64]map[string][]string{}
	for i := range items {
		it := &items[i]
		if it.DeviceID == nil || it.Serial == "" && it.NewSerial == "" {
			continue
		}
		serials, ok := seen[*it.DeviceID]
		if !ok {
			var err error
			if serials, err = s.serialsIn(ctx, q, *it.DeviceID); err != nil {
				return err
			}
			seen[*it.DeviceID] = serials
		}
		there := serials[it.Part]
		if len(there) == 0 {
			continue
		}
		has := func(serial string) bool {
			return slices.ContainsFunc(there, func(v string) bool { return hwparts.Same(v, serial) })
		}
		it.Found = map[[2]bool]string{{true, false}: "old", {false, true}: "new", {true, true}: "both", {false, false}: "none"}[[2]bool{has(it.Serial), has(it.NewSerial)}]
	}
	return nil
}

// serialsIn are the serial numbers that collection sees in a device, by the kind of part.
func (s *Store) serialsIn(ctx context.Context, q querier, id int64) (map[string][]string, error) {
	out := map[string][]string{}
	d, err := s.GetDevice(ctx, q, id)
	if err != nil {
		return nil, err
	}
	if d.Observed.Serial != "" {
		out[hwparts.Device] = []string{d.Observed.Serial}
	}
	list, err := s.DeviceParts(ctx, q, id)
	for _, p := range list {
		if p.Serial != "" {
			out[p.Kind] = append(out[p.Kind], p.Serial)
		}
	}
	return out, err
}

// checkRMA tidies a return, and takes from the devices of its items what those do not say themselves.
func (s *Store) checkRMA(ctx context.Context, tx *sql.Tx, in *model.RMAInput, fresh bool) error {
	for _, v := range []*string{&in.Vendor, &in.CaseNumber, &in.RMANumber, &in.Contract, &in.Contact, &in.VendorContact, &in.ShipTo, &in.ReturnTo,
		&in.SentCarrier, &in.SentTracking, &in.ReceivedCarrier, &in.ReceivedTracking, &in.Note} {
		*v = strings.TrimSpace(*v)
	}
	if in.Vendor == "" {
		return &FieldError{Code: "required", Field: "vendor", Detail: "a return needs who it goes to"}
	}
	in.Kind = firstOf(in.Kind, "advance")
	now, err := today(ctx, tx)
	if err != nil {
		return err
	}
	for _, day := range []struct {
		at    **string
		field string
	}{{&in.RequestedOn, "requested_on"}, {&in.ApprovedOn, "approved_on"}, {&in.SentOn, "sent_on"}, {&in.ReceivedOn, "received_on"}, {&in.ClosedOn, "closed_on"}} {
		if err := doneDay(day.at, day.field, now); err != nil {
			return err
		}
	}
	if err := cleanDay(&in.ReturnDue, "return_due"); err != nil {
		return err
	}
	// How it ended is of one that has: opened again, it has not.
	if in.ClosedOn == nil {
		in.Outcome = ""
	} else {
		in.Outcome = firstOf(in.Outcome, in.Ends())
	}
	if len(in.Items) == 0 {
		return &FieldError{Code: "required", Field: "items", Detail: "a return needs something that goes back"}
	}
	for i := range in.Items {
		it := &in.Items[i]
		for _, v := range []*string{&it.DeviceName, &it.DeviceModel, &it.DeviceSerial, &it.AssetTag, &it.Place, &it.Slot, &it.Manufacturer, &it.Model, &it.PartNumber, &it.Serial, &it.Firmware, &it.Fault, &it.NewSerial} {
			*v = strings.TrimSpace(*v)
		}
		it.Evidence, it.Part = strings.TrimRight(it.Evidence, " \n\t\r"), firstOf(it.Part, hwparts.Other)
		if err := cleanDay(&it.WarrantyEnds, "warranty_ends"); err != nil {
			return err
		}
		if err := mustExist(ctx, tx, "rooms", it.RoomID, "room_id"); err != nil {
			return err
		}
		if err := mustExist(ctx, tx, "spares", it.SpareID, "spare_id"); err != nil {
			return err
		}
		if it.IssueID != nil {
			// One of another device would tell of that one here, and may be of a place that is not theirs to change.
			var n int
			if err := (seen{tx}).QueryRowContext(ctx, "SELECT count(*) FROM issues WHERE id = ? AND device_id = ?", *it.IssueID, it.DeviceID).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				return &FieldError{Code: "not_found", Field: "issue_id", Detail: fmt.Sprintf("the device has no issue with id %d", *it.IssueID)}
			}
		}
		if it.DeviceID == nil {
			continue
		}
		if err := mustExist(ctx, tx, "devices", it.DeviceID, "device_id"); err != nil {
			return err
		}
		if err := mayChange(ctx, tx, "devices", *it.DeviceID); err != nil {
			return err
		}
		d, err := s.GetDevice(ctx, seen{tx}, *it.DeviceID)
		if err != nil {
			return err
		}
		it.RoomID, it.Place = d.RoomID, stoodAt(d.RoomName, d.RackName, d.PositionU)
		maker, name, serial := firstOf(d.RecordedManufacturer, d.Observed.Manufacturer), firstOf(d.RecordedModel, d.Observed.Model), firstOf(d.RecordedSerial, d.Observed.Serial)
		it.DeviceName, it.DeviceModel, it.DeviceSerial = firstOf(it.DeviceName, d.Name), firstOf(it.DeviceModel, strings.TrimSpace(maker+" "+name)), firstOf(it.DeviceSerial, serial)
		it.AssetTag = firstOf(it.AssetTag, d.AssetTag)
		if d.WarrantyEnds != nil && (in.ClosedOn == nil || it.WarrantyEnds == nil) {
			it.WarrantyEnds = d.WarrantyEnds
		}
		if it.Part == hwparts.Device {
			it.Manufacturer, it.Model, it.Serial = firstOf(it.Manufacturer, maker), firstOf(it.Model, name), firstOf(it.Serial, serial)
		}
		if fresh && in.Contract == "" {
			in.Contract = strings.TrimSpace(d.SupportContract + " " + d.SupportNumber)
		}
	}
	return nil
}

// writeRMAItems replaces the items of a return.
func writeRMAItems(ctx context.Context, tx *sql.Tx, id int64, items []model.RMAItem) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM rma_items WHERE rma_id = ?", id); err != nil {
		return err
	}
	var b batch
	for i := range items {
		cols, args := values(&items[i])
		if i == 0 {
			b = batch{tx: tx, into: "INSERT INTO rma_items (" + names(cols) + ", rma_id, seq)"}
		}
		if err := b.add(ctx, append(args, id, i)...); err != nil {
			return err
		}
	}
	return b.write(ctx)
}

// devicesOf are the devices of some items, each once.
func devicesOf(items ...[]model.RMAItem) []int64 {
	var out []int64
	for _, list := range items {
		for _, it := range list {
			if it.DeviceID != nil && !slices.Contains(out, *it.DeviceID) {
				out = append(out, *it.DeviceID)
			}
		}
	}
	return out
}

// CreateRMA writes down a return.
func (s *Store) CreateRMA(ctx context.Context, tx *sql.Tx, in *model.RMAInput) (int64, error) {
	if err := s.checkRMA(ctx, tx, in, true); err != nil {
		return 0, err
	}
	keepMoved(in.Items, nil)
	stored := struct {
		model.RMAInput
		UserID *int64 `db:"user_id"`
	}{RMAInput: *in}
	if w, ok := writerOf(ctx); ok && w.UserID != 0 {
		stored.UserID = &w.UserID
	}
	id, err := insertPart(ctx, tx, "rmas", &stored)
	if err != nil {
		return 0, err
	}
	if err := writeRMAItems(ctx, tx, id, in.Items); err != nil {
		return 0, err
	}
	// It is of the places of its items, which are there from here on.
	if err := stays(ctx, tx, "rmas", id); err != nil {
		return 0, err
	}
	return id, recheckAll(ctx, tx, devicesOf(in.Items))
}

// keepMoved gives items what was done with their spare parts, from those they take the place of: the same part for the same
// device. Whoever writes the items says nothing of it, or another count would be put back than was taken.
func keepMoved(items, was []model.RMAItem) {
	same := func(a, b *int64) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
	left := slices.Clone(was)
	for i := range items {
		it := &items[i]
		it.SpareMoved = ""
		if it.SpareID == nil {
			continue
		}
		if n := slices.IndexFunc(left, func(o model.RMAItem) bool { return same(o.SpareID, it.SpareID) && same(o.DeviceID, it.DeviceID) }); n >= 0 {
			it.SpareMoved = left[n].SpareMoved
			left = slices.Delete(left, n, n+1)
		}
	}
}

// MarkSpares writes down that one of the spare part of each item was taken out of its room, or put back.
func (s *Store) MarkSpares(ctx context.Context, tx *sql.Tx, id int64, moved string) error {
	_, err := tx.ExecContext(ctx, "UPDATE rma_items SET spare_moved = ? WHERE rma_id = ? AND spare_id IS NOT NULL", moved, id)
	return err
}

func recheckAll(ctx context.Context, tx *sql.Tx, ids []int64) error {
	for _, id := range ids {
		if err := recheck(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

// UpdateRMA replaces a return if it is still at version.
func (s *Store) UpdateRMA(ctx context.Context, tx *sql.Tx, id, version int64, in *model.RMAInput) error {
	if err := mayChange(ctx, tx, "rmas", id); err != nil {
		return err
	}
	was, err := s.GetRMA(ctx, seen{tx}, id)
	if err != nil {
		return err
	}
	if was.Version != version {
		return &VersionError{Current: was}
	}
	if err := s.checkRMA(ctx, tx, in, false); err != nil {
		return err
	}
	keepMoved(in.Items, was.Items)
	if err := writeRMAItems(ctx, tx, id, in.Items); err != nil {
		return err
	}
	if err := updateAsked(ctx, tx, "rmas", id, version, in, func() (any, error) { return s.GetRMA(ctx, seen{tx}, id) }); err != nil {
		return err
	}
	return recheckAll(ctx, tx, devicesOf(was.Items, in.Items))
}

// StepRMA says that a step of a return is done, with what is known from then on.
func (s *Store) StepRMA(ctx context.Context, tx *sql.Tx, id, version int64, step *model.RMAStep) error {
	r, err := s.GetRMA(ctx, seen{tx}, id)
	if err != nil {
		return err
	}
	in := r.RMAInput
	if !in.Has(step.Step) {
		return &FieldError{Code: "invalid", Field: "step", Detail: "a return of this kind has no such step"}
	}
	day := step.On
	if day == "" {
		if day, err = today(ctx, tx); err != nil {
			return err
		}
	}
	in.SetDay(step.Step, day)
	in.CaseNumber, in.RMANumber = firstOf(step.CaseNumber, in.CaseNumber), firstOf(step.RMANumber, in.RMANumber)
	if step.ReturnDue != "" {
		in.ReturnDue = &step.ReturnDue
	}
	switch step.Step {
	case model.RMASent:
		in.SentCarrier, in.SentTracking = firstOf(step.Carrier, in.SentCarrier), firstOf(step.Tracking, in.SentTracking)
	case model.RMAApproved, model.RMAReceived:
		// What is on its way has a number as soon as the vendor sends it.
		in.ReceivedCarrier, in.ReceivedTracking = firstOf(step.Carrier, in.ReceivedCarrier), firstOf(step.Tracking, in.ReceivedTracking)
	case model.RMAClosed:
		in.Outcome = firstOf(step.Outcome, in.Outcome)
	}
	if len(step.NewSerials) > len(in.Items) {
		return &FieldError{Code: "invalid", Field: "new_serials", Detail: "more serial numbers than items"}
	}
	for i, serial := range step.NewSerials {
		in.Items[i].NewSerial = firstOf(strings.TrimSpace(serial), in.Items[i].NewSerial)
	}
	return s.UpdateRMA(ctx, tx, id, version, &in)
}

// DeleteRMA deletes a return with its items and notes.
func (s *Store) DeleteRMA(ctx context.Context, tx *sql.Tx, id, version int64) error {
	was, err := s.GetRMA(ctx, seen{tx}, id)
	if err != nil {
		return err
	}
	if err := loses(ctx, tx, "rma", id); err != nil {
		return err
	}
	if err := deleteRow(ctx, tx, "rmas", id, version, func() (any, error) { return s.GetRMA(ctx, seen{tx}, id) }); err != nil {
		return err
	}
	return recheckAll(ctx, tx, devicesOf(was.Items))
}

// AddRMANote writes something down about a return. Its version stays: whoever has it open to change it loses nothing.
func (s *Store) AddRMANote(ctx context.Context, tx *sql.Tx, id int64, actor, text string) error {
	if err := mayChange(ctx, tx, "rmas", id); err != nil {
		return err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return &FieldError{Code: "required", Field: "text", Detail: "a note needs its text"}
	}
	var by *int64
	if w, ok := writerOf(ctx); ok && w.UserID != 0 {
		by = &w.UserID
	}
	_, err := insertID(ctx, tx, "INSERT INTO rma_notes (rma_id, at, user_id, actor, text) VALUES (?, ?, ?, ?, ?)", id, model.Now(), by, actor, text)
	return err
}

// DeleteRMANote deletes a note of a return.
func (s *Store) DeleteRMANote(ctx context.Context, tx *sql.Tx, id, note int64) error {
	if err := mayChange(ctx, tx, "rmas", id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, "DELETE FROM rma_notes WHERE id = ? AND rma_id = ?", note, id)
	if err != nil {
		return err
	}
	return checkOne(res, func() (any, error) { return nil, ErrNotFound })
}

// owedBy are the old parts that devices still have to send back by a day, by device.
func owedBy(ctx context.Context, q querier, ids []int64) (map[int64][]health.Return, error) {
	out := map[int64][]health.Return{}
	for part := range slices.Chunk(ids, 1000) {
		rows, err := q.QueryContext(ctx, "SELECT DISTINCT i.device_id, t.id, t.vendor, t.case_number, t.rma_number, t.return_due FROM rma_items i JOIN rmas t ON t.id = i.rma_id WHERE i.device_id IN ("+
			inList(slices.Clone(part))+") AND "+rmaOwes+" ORDER BY t.id")
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var device int64
			var r model.RMA
			var due string
			if err := rows.Scan(&device, &r.ID, &r.Vendor, &r.CaseNumber, &r.RMANumber, &due); err != nil {
				rows.Close()
				return nil, err
			}
			r.Fill("")
			out[device] = append(out[device], health.Return{Name: r.Name, Due: due})
		}
		if err := closeRows(rows); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ExampleNote writes something down about a return of the example, as of a day before.
func (s *Store) ExampleNote(ctx context.Context, tx *sql.Tx, id int64, actor string, at model.Millis, text string) error {
	_, err := insertID(ctx, tx, "INSERT INTO rma_notes (rma_id, at, user_id, actor, text) VALUES (?, ?, NULL, ?, ?)", id, at, actor, text)
	return err
}
