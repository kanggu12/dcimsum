package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// maxSteps is how many steps one work order has at most. A work order for a whole row of racks
// has a few hundred; the limit keeps a script that went wrong from filling the table.
const maxSteps = 1000

// Reader is what a work order is read through: the database, or a write that is under way.
type Reader = querier

// ClosedError is a change to a work order that is over, or to a step that is done: what was done
// stays as it was done.
type ClosedError struct{ Detail string }

func (e *ClosedError) Error() string { return e.Detail }

// WorkFilter narrows the list of work orders.
type WorkFilter struct {
	States []string
	// Open is only those still to be done: neither done nor called off.
	Open       bool
	AssigneeID int64
	// RackID is only those with a step at the rack: a device to be moved there or out of it, put in
	// or taken out.
	RackID        int64
	Query         string
	Limit, Offset int
}

// workColumns are the columns of a work order with the table's letter, for a query that joins.
func workColumns() string {
	var cols []string
	for _, c := range columnsOf(typeFor[model.WorkOrder]()) {
		cols = append(cols, "w."+c.name)
	}
	return strings.Join(cols, ", ")
}

// closedStates are the states in which a work order is over.
const closedStates = "('done', 'called_off')"

// ListWorkOrders lists work orders: those still to be done first, the soonest first, then those
// that are over, the last done first.
func (s *Store) ListWorkOrders(ctx context.Context, q querier, f WorkFilter) ([]model.WorkOrder, int64, error) {
	var conds []string
	var args []any
	add := func(cond string, of ...any) { conds, args = append(conds, cond), append(args, of...) }
	if len(f.States) > 0 {
		of := make([]any, len(f.States))
		for i, v := range f.States {
			of[i] = v
		}
		add("w.state IN ("+marks(len(of))+")", of...)
	}
	if f.Open {
		add("w.state NOT IN " + closedStates)
	}
	if f.AssigneeID != 0 {
		add("w.assignee_id = ?", f.AssigneeID)
	}
	if f.RackID != 0 {
		// A step that is done has moved its device already: the rack it came from is in was only.
		add(`w.id IN (SELECT s.work_order_id FROM work_steps s LEFT JOIN devices d ON d.id = s.device_id
			WHERE s.rack_id = ? OR s.kind IN ('move', 'remove') AND s.done_at IS NULL AND d.rack_id = ?)`, f.RackID, f.RackID)
	}
	for _, w := range strings.Fields(f.Query) {
		like := "%" + likeEscape(w) + "%"
		add(`(w.title LIKE ? ESCAPE '\' OR w.ticket_url LIKE ? ESCAPE '\' OR w.notes LIKE ? ESCAPE '\')`, like, like, like)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	var total int64
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM work_orders w"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	// Those to be done by when they start, those without a time after them; those that are over by
	// when they ended, the last first. A large number stands for no time, as databases put nulls
	// first or last each in their own way.
	order := ` ORDER BY CASE WHEN w.state IN ` + closedStates + ` THEN 1 ELSE 0 END,
		CASE WHEN w.state IN ` + closedStates + ` THEN 0 - coalesce(w.done_at, w.updated_at)
		ELSE coalesce(w.starts_at, (SELECT t.starts_at FROM quiet_times t WHERE t.id = w.quiet_time_id), 9007199254740991) END, w.id DESC`
	out, err := queryAll[model.WorkOrder](ctx, q, "SELECT "+workColumns()+" FROM work_orders w"+where+order+
		" LIMIT "+itoa(pageLimit(f.Limit, MaxPage))+" OFFSET "+itoa(max(f.Offset, 0)), args...)
	if err != nil {
		return nil, 0, err
	}
	return out, total, fillWork(ctx, q, out)
}

// GetWorkOrder is one work order, without its steps.
func (s *Store) GetWorkOrder(ctx context.Context, q querier, id int64) (*model.WorkOrder, error) {
	w, err := queryOne[model.WorkOrder](ctx, q, selectFrom[model.WorkOrder]("work_orders")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	one := []model.WorkOrder{*w}
	if err := fillWork(ctx, q, one); err != nil {
		return nil, err
	}
	return &one[0], nil
}

// fillWork adds to work orders what is read from elsewhere: the assignee's name, the time of the
// window, how many steps there are and are done, and the racks the steps are at. A page of the list
// is at most MaxPage long, which is one query each.
func fillWork(ctx context.Context, q querier, list []model.WorkOrder) error {
	if len(list) == 0 {
		return nil
	}
	at := map[int64]*model.WorkOrder{}
	ids := make([]any, len(list))
	for i := range list {
		w := &list[i]
		at[w.ID], ids[i] = w, w.ID
		w.Racks = []model.RackRef{}
		// Its own time, which a window replaces below.
		w.From, w.To = w.StartsAt, w.EndsAt
	}
	in := " IN (" + marks(len(ids)) + ")"
	names, err := namesBy(ctx, q, "SELECT id, iif(display_name <> '', display_name, username) FROM users WHERE id IN (SELECT assignee_id FROM work_orders WHERE id"+in+")", ids...)
	if err != nil {
		return err
	}
	for i := range list {
		if list[i].AssigneeID != nil {
			list[i].Assignee = names[*list[i].AssigneeID]
		}
	}
	rows, err := q.QueryContext(ctx, "SELECT w.id, t.starts_at, t.ends_at, t.reason FROM work_orders w JOIN quiet_times t ON t.id = w.quiet_time_id WHERE w.id"+in, ids...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var from, to model.Millis
		var reason string
		if err := rows.Scan(&id, &from, &to, &reason); err != nil {
			rows.Close()
			return err
		}
		w := at[id]
		w.From, w.To, w.Window = &from, &to, reason
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	rows, err = q.QueryContext(ctx, "SELECT work_order_id, count(*), count(done_at) FROM work_steps WHERE work_order_id"+in+" GROUP BY work_order_id", ids...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, n, done int64
		if err := rows.Scan(&id, &n, &done); err != nil {
			rows.Close()
			return err
		}
		at[id].StepCount, at[id].StepsDone = n, done
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	// The racks devices go to, and those they leave while the step is still to be done.
	rows, err = q.QueryContext(ctx, `SELECT s.work_order_id, r.id, r.name FROM work_steps s JOIN racks r ON r.id = s.rack_id WHERE s.work_order_id`+in+`
		UNION SELECT s.work_order_id, r.id, r.name FROM work_steps s JOIN devices d ON d.id = s.device_id JOIN racks r ON r.id = d.rack_id
		WHERE s.work_order_id`+in+` AND s.kind IN ('move', 'remove') AND s.done_at IS NULL`, append(ids, ids...)...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var r model.RackRef
		if err := rows.Scan(&id, &r.ID, &r.Name); err != nil {
			rows.Close()
			return err
		}
		at[id].Racks = append(at[id].Racks, r)
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	for i := range list {
		slices.SortFunc(list[i].Racks, func(a, b model.RackRef) int { return naturalCompare(a.Name, b.Name) })
	}
	return fillWorkTickets(ctx, q, list)
}

// WorkPeople are the users a work order can be given to: operators and admins who may sign in,
// as marking its steps done changes the records. With all come those too who may not any more, whose
// names stand in what they did.
func (s *Store) WorkPeople(ctx context.Context, q querier, all bool) ([]model.WorkPerson, error) {
	may := " AND disabled = 0"
	if all {
		may = ""
	}
	rows, err := q.QueryContext(ctx, "SELECT id, username, iif(display_name <> '', display_name, username) FROM users WHERE role IN ('operator', 'admin')"+may+" ORDER BY 3, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.WorkPerson{}
	for rows.Next() {
		var p model.WorkPerson
		if err := rows.Scan(&p.ID, &p.Username, &p.Name); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// workRow is what is stored of a work order besides what a client sends.
type workRow struct {
	model.WorkOrderInput
	DoneAt *model.Millis `db:"done_at"`
}

// checkWorkOrder tidies a work order and checks what it points at.
func checkWorkOrder(ctx context.Context, q querier, in *model.WorkOrderInput) error {
	in.Title, in.TicketURL = strings.TrimSpace(in.Title), strings.TrimSpace(in.TicketURL)
	if in.Title == "" {
		return &FieldError{Code: "required", Field: "title", Detail: "a work order needs a title"}
	}
	if strings.ContainsFunc(in.Title, hidden) {
		return &FieldError{Code: "invalid", Field: "title", Detail: "the title has a line break or another character that does not show"}
	}
	if in.QuietTimeID != nil && (in.StartsAt != nil || in.EndsAt != nil) {
		return &FieldError{Code: "invalid", Field: "starts_at", Detail: "a work order in a maintenance window has the window's time"}
	}
	if in.EndsAt != nil && in.StartsAt == nil {
		return &FieldError{Code: "required", Field: "starts_at", Detail: "an end needs a start"}
	}
	if in.EndsAt != nil && *in.EndsAt <= *in.StartsAt {
		return &FieldError{Code: "invalid", Field: "ends_at", Detail: "the end is not after the start"}
	}
	if err := mustExist(ctx, q, "quiet_times", in.QuietTimeID, "quiet_time_id"); err != nil {
		return err
	}
	return mustExist(ctx, q, "users", in.AssigneeID, "assignee_id")
}

// CreateWorkOrder adds a work order, made by who.
func (s *Store) CreateWorkOrder(ctx context.Context, tx *sql.Tx, in *model.WorkOrderInput, by string) (int64, error) {
	if err := checkWorkOrder(ctx, tx, in); err != nil {
		return 0, err
	}
	row := struct {
		workRow
		By     string `db:"created_by"`
		UserID *int64 `db:"user_id"`
	}{workRow{*in, nil}, by, nil}
	if w, ok := writerOf(ctx); ok && w.UserID != 0 {
		row.UserID = &w.UserID
	}
	if in.State == "done" {
		row.DoneAt = ptrTo(model.Now())
	}
	return insertRow(ctx, tx, "work_orders", &row)
}

// UpdateWorkOrder replaces a work order if it is still at version. One that becomes done is done
// now; one that is done no more has no time it was done.
func (s *Store) UpdateWorkOrder(ctx context.Context, tx *sql.Tx, id, version int64, in *model.WorkOrderInput) error {
	if err := checkWorkOrder(ctx, tx, in); err != nil {
		return err
	}
	cur, err := s.GetWorkOrder(ctx, tx, id)
	if err != nil {
		return err
	}
	row := workRow{*in, cur.DoneAt}
	switch {
	case in.State == "done" && cur.State != "done":
		row.DoneAt = ptrTo(model.Now())
	case in.State != "done":
		row.DoneAt = nil
	}
	return updateRow(ctx, tx, "work_orders", id, version, &row, func() (any, error) { return s.GetWorkOrder(ctx, seen{tx}, id) })
}

// DeleteWorkOrder deletes a work order with its steps. What its steps changed stays changed, and an action of a report that
// it has done stays done, on the day that it was.
func (s *Store) DeleteWorkOrder(ctx context.Context, tx *sql.Tx, id, version int64) error {
	works, err := workLinks(Everything(ctx), tx, []int64{id})
	if err != nil {
		return err
	}
	if w := works[id]; w.State == "done" {
		if _, err := tx.ExecContext(ctx, "UPDATE rca_actions SET done_on = ? WHERE work_order_id = ? AND done_on IS NULL", w.day, id); err != nil {
			return err
		}
	}
	if err := loses(ctx, tx, "work", id); err != nil {
		return err
	}
	return deleteRow(ctx, tx, "work_orders", id, version, func() (any, error) { return s.GetWorkOrder(ctx, seen{tx}, id) })
}

// openWorkOrder is the work order of a step that is to change, refused when it is over.
func (s *Store) openWorkOrder(ctx context.Context, q querier, id int64) (*model.WorkOrder, error) {
	w, err := s.GetWorkOrder(ctx, q, id)
	if err != nil {
		return nil, err
	}
	if w.State == "done" || w.State == "called_off" {
		return nil, &ClosedError{Detail: "the work order is " + strings.ReplaceAll(w.State, "_", " ") + "; its steps stay as they are"}
	}
	return w, nil
}

// stepWas is what the records were when a step was planned, kept as JSON in was.
type stepWas struct {
	// Device is the device's name, for when it is gone.
	Device string `json:"device,omitempty"`
	// Place is where the device stood: rack, unit, face and part of the width.
	Rack  *int64 `json:"rack,omitempty"`
	Unit  *int64 `json:"unit,omitempty"`
	Face  string `json:"face,omitempty"`
	Bay   int64  `json:"bay,omitempty"`
	Where string `json:"where,omitempty"`
	// InWay are the devices that stood in the units a device goes to. They are known to the plan:
	// a step before may move them away.
	InWay []int64 `json:"in_way,omitempty"`
	// Kept are the reservations that held those units then, and For those of them that whoever planned the
	// step made: its device comes for them, whoever marks the step done.
	Kept []int64 `json:"kept,omitempty"`
	For  []int64 `json:"for,omitempty"`
	// Ports are the cables in the ports of a new cable, A then B, 0 for none, and At the names of
	// the devices those are of, for when one is gone.
	Ports []int64  `json:"ports,omitempty"`
	At    []string `json:"at,omitempty"`
	// Ends are the ends of a cable to disconnect, in words and as device and port.
	Ends    string           `json:"ends,omitempty"`
	EndList []model.CableEnd `json:"end_list,omitempty"`
	// From is where a device that was moved or taken out stood when the step was done; a done
	// step shows it, as the device stands elsewhere since.
	From *model.StepPlace `json:"from,omitempty"`
	// Made says the step made its change when it was marked done and kept what taking it back
	// needs: From for a move (none for a device that was in no rack, whose face is in FromFace),
	// and for a connect the version the cable it made had then. The example's done steps changed
	// nothing and have none.
	Made     bool   `json:"made,omitempty"`
	FromFace string `json:"from_face,omitempty"`
	// Over are the devices that took some of the space at From then, as of two that change places: it
	// may go back over them.
	Over         []int64 `json:"over,omitempty"`
	CableVersion int64   `json:"cable_version,omitempty"`
}

// stepDevice is a device as a step sees it: where it stands and what a drawing of it needs.
type stepDevice struct {
	ID        int64
	Name      string
	RackID    *int64
	RackName  string
	PositionU *int64
	HeightU   int64
	Face      string
	FullDepth bool
	Bays, Bay int64
	Version   int64
}

// deviceOfStep reads a device for a step; nil when it is gone.
func deviceOfStep(ctx context.Context, q querier, id *int64) (*stepDevice, error) {
	if id == nil {
		return nil, nil
	}
	var d stepDevice
	err := q.QueryRowContext(ctx, `SELECT d.id, d.name, d.rack_id, coalesce(r.name, ''), d.position_u, d.height_u, d.face, d.full_depth, d.bays, d.bay, d.version
		FROM devices d LEFT JOIN racks r ON r.id = d.rack_id WHERE d.id = ?`, *id).
		Scan(&d.ID, &d.Name, &d.RackID, &d.RackName, &d.PositionU, &d.HeightU, &d.Face, &d.FullDepth, &d.Bays, &d.Bay, &d.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &d, err
}

// placeWords is a place in words, as people say it at the rack: R03 U12, the rack alone for a device
// in none of its units, and nothing for one in no rack.
func placeWords(rack string, unit *int64) string {
	if rack == "" {
		return ""
	}
	if unit == nil {
		return rack
	}
	return fmt.Sprintf("%s U%d", rack, *unit)
}

// place is d's place as a step shows it; nil for a device in no rack.
func (d *stepDevice) place() *model.StepPlace {
	if d == nil || d.RackID == nil {
		return nil
	}
	return &model.StepPlace{RackID: *d.RackID, RackName: d.RackName, PositionU: d.PositionU, HeightU: d.HeightU, Face: d.Face, FullDepth: d.FullDepth, Bays: d.Bays, Bay: d.Bay}
}

// rackNameOf is a rack's name, "" when it is gone.
func rackNameOf(ctx context.Context, q querier, id *int64) (string, error) {
	if id == nil {
		return "", nil
	}
	var name string
	err := q.QueryRowContext(ctx, "SELECT name FROM racks WHERE id = ?", *id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return name, err
}

// inWayOf are the devices that take some of the space p takes in the rack, other than p's own.
func inWayOf(ctx context.Context, q querier, rack int64, p Placement) ([]Ref, error) {
	if p.HeightU == 0 || p.PositionU == 0 {
		return nil, nil
	}
	rows, err := q.QueryContext(ctx, `SELECT id, name, position_u, height_u, face, full_depth, bays, bay FROM devices
		WHERE rack_id = ? AND position_u IS NOT NULL AND id <> ?`, rack, p.ID)
	if err != nil {
		return nil, err
	}
	var out []Ref
	for rows.Next() {
		var o Placement
		if err := rows.Scan(&o.ID, &o.Name, &o.PositionU, &o.HeightU, &o.Face, &o.FullDepth, &o.Bays, &o.Bay); err != nil {
			rows.Close()
			return nil, err
		}
		if Overlaps(p, o) {
			out = append(out, Ref{Entity: "device", ID: o.ID, Name: o.Name})
		}
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	return unseen(ctx, q, out)
}

// target is where a move or an install puts its device, as a placement to compare with others.
func target(st *model.WorkStep, d *stepDevice) (Placement, bool) {
	if st.RackID == nil || st.PositionU == nil {
		return Placement{}, false
	}
	switch {
	case st.Kind == "install" && st.Device != nil:
		in := st.Device
		return Placement{PositionU: *st.PositionU, HeightU: in.HeightU, Face: in.Face, FullDepth: in.FullDepth, Bays: in.Bays, Bay: in.Bay}, true
	case st.Kind == "move" && d != nil:
		return Placement{ID: d.ID, PositionU: *st.PositionU, HeightU: d.HeightU, Face: st.Face, FullDepth: d.FullDepth, Bays: d.Bays, Bay: d.Bay}, true
	}
	return Placement{}, false
}

// refIDs are the ids of refs.
func refIDs(list []Ref) []int64 {
	out := make([]int64, len(list))
	for i, r := range list {
		out[i] = r.ID
	}
	return out
}

// tidyStep keeps of a step only the fields of its kind, so that what is stored is what is done.
func tidyStep(in *model.WorkStepInput) {
	in.Text = strings.TrimSpace(in.Text)
	keep := func(device, rack, cable, plan bool) {
		if !device {
			in.DeviceID = nil
		}
		if !rack {
			in.RackID, in.PositionU, in.Face = nil, nil, "front"
		}
		if !cable {
			in.CableID = nil
		}
		if !plan {
			in.Device, in.Cable = nil, nil
		}
	}
	switch in.Kind {
	case "move":
		keep(true, true, false, false)
	case "install":
		keep(false, true, false, true)
		in.Cable = nil
	case "remove":
		keep(true, false, false, false)
	case "connect":
		keep(false, false, false, true)
		in.Device = nil
	case "disconnect":
		keep(false, false, true, false)
	default:
		keep(false, false, false, false)
	}
	if in.Kind != "remove" {
		in.DeleteRecord = false
	}
}

// planStep checks a step of a work order against the records as they are and says what it was
// planned against.
func planStep(ctx context.Context, tx *sql.Tx, order int64, in *model.WorkStepInput) (plan, was string, err error) {
	tidyStep(in)
	var w stepWas
	var body any
	switch in.Kind {
	case "note":
		if in.Text == "" {
			return "", "", &FieldError{Code: "required", Field: "text", Detail: "a note step needs its words"}
		}
	case "move", "remove":
		if in.DeviceID == nil {
			return "", "", &FieldError{Code: "required", Field: "device_id", Detail: "the step needs its device"}
		}
		d, err := deviceOfStep(ctx, seen{tx}, in.DeviceID)
		if err != nil {
			return "", "", err
		}
		if d == nil {
			return "", "", &FieldError{Code: "not_found", Field: "device_id", Detail: fmt.Sprintf("there is no device with id %d", *in.DeviceID)}
		}
		if in.Kind == "remove" && !in.DeleteRecord {
			// Said when it is planned, and not at the rack by whoever is to do it.
			if err := mayKeep(ctx, tx, d.ID); err != nil {
				return "", "", err
			}
		}
		w.Device, w.Rack, w.Unit, w.Face, w.Bay, w.Where = d.Name, d.RackID, d.PositionU, d.Face, d.Bay, placeWords(d.RackName, d.PositionU)
		if in.Kind == "move" {
			if in.RackID == nil {
				return "", "", &FieldError{Code: "required", Field: "rack_id", Detail: "a move needs the rack the device goes to"}
			}
			// A device of no height stands beside the units, in none of them.
			if d.HeightU == 0 {
				in.PositionU = nil
			} else if in.PositionU == nil {
				return "", "", &FieldError{Code: "required", Field: "position_u", Detail: "a move needs the unit the device goes to"}
			}
			p := &model.DeviceInput{RackID: in.RackID, PositionU: in.PositionU, HeightU: d.HeightU, Face: in.Face, FullDepth: d.FullDepth, Bays: d.Bays, Bay: d.Bay}
			// Inside the rack; what stands there is the plan's to settle.
			if err := checkPlacement(ctx, tx, d.ID, p, true); err != nil {
				return "", "", err
			}
			if err := mayChange(ctx, tx, "racks", *in.RackID); err != nil {
				return "", "", err
			}
			st := &model.WorkStep{WorkStepInput: *in}
			if t, ok := target(st, d); ok {
				way, err := inWayOf(ctx, tx, *in.RackID, t)
				if err != nil {
					return "", "", err
				}
				w.InWay = refIDs(way)
				if err := w.keeps(ctx, tx, *in.RackID, t); err != nil {
					return "", "", err
				}
			}
		}
	case "install":
		if in.Device == nil {
			return "", "", &FieldError{Code: "required", Field: "device", Detail: "the step needs the new device"}
		}
		dev := in.Device
		dev.Name = strings.TrimSpace(dev.Name)
		Standing(dev)
		if dev.Name == "" {
			return "", "", &FieldError{Code: "required", Field: "device.name", Detail: "the new device needs a name"}
		}
		if err := checkDeviceRefs(ctx, tx, dev); err != nil {
			return "", "", under("device.", err)
		}
		var taken int64
		switch err := tx.QueryRowContext(ctx, "SELECT id FROM devices WHERE name = ?", dev.Name).Scan(&taken); {
		case err == nil:
			way, err := unseen(ctx, tx, []Ref{{Entity: "device", ID: taken, Name: dev.Name}})
			if err != nil {
				return "", "", err
			}
			return "", "", &FieldError{Code: "taken", Field: "device.name", Detail: "another device has this name", Blockers: way}
		case !errors.Is(err, sql.ErrNoRows):
			return "", "", err
		}
		if err := checkPlacement(ctx, tx, 0, dev, true); err != nil {
			return "", "", under("device.", err)
		}
		in.RackID, in.PositionU, in.Face = dev.RackID, dev.PositionU, dev.Face
		if in.RackID != nil {
			if err := mayChange(ctx, tx, "racks", *in.RackID); err != nil {
				return "", "", err
			}
		}
		st := &model.WorkStep{WorkStepInput: *in}
		if t, ok := target(st, nil); ok {
			way, err := inWayOf(ctx, tx, *in.RackID, t)
			if err != nil {
				return "", "", err
			}
			w.InWay = refIDs(way)
			if err := w.keeps(ctx, tx, *in.RackID, t); err != nil {
				return "", "", err
			}
		}
		body = dev
	case "connect":
		if in.Cable == nil {
			return "", "", &FieldError{Code: "required", Field: "cable", Detail: "the step needs the new cable"}
		}
		c := in.Cable
		feeds := false
		for i, e := range c.Ends() {
			side := []string{"a", "b"}[i]
			e.Port, e.DeviceName = strings.TrimSpace(e.Port), ""
			if e.Port == "" {
				return "", "", &FieldError{Code: "required", Field: "cable." + side + ".port", Detail: "the end needs its port"}
			}
			// A patch panel with paired ports takes them in one form, F3 and R3, as a cable does
			// (cables.go): a port it does not have is said when the step is planned, not when it is done.
			var pairs int64
			var name, kind string
			if e.StepID != 0 {
				put, err := installOf(ctx, tx, order, e.StepID)
				if err != nil {
					return "", "", err
				}
				if put == nil {
					return "", "", &FieldError{Code: "not_found", Field: "cable." + side + ".step_id", Detail: fmt.Sprintf("no step with id %d of this work order puts a device in", e.StepID)}
				}
				e.DeviceID, name, kind = 0, put.device.Name, put.device.Kind
				if put.made != nil {
					// Done already: the end is at the device it made, as at any other.
					e.DeviceID, e.StepID = *put.made, 0
				} else if put.device.Kind == "patch_panel" && put.device.PanelPorts != nil {
					pairs = *put.device.PanelPorts
				}
			} else if e.DeviceID == 0 {
				return "", "", &FieldError{Code: "required", Field: "cable." + side + ".device_id", Detail: "the end needs its device"}
			}
			if e.DeviceID != 0 {
				if err := mustExist(ctx, tx, "devices", &e.DeviceID, "cable."+side+".device_id"); err != nil {
					return "", "", err
				}
				if pairs, err = pairsOf(ctx, tx, e.DeviceID); err != nil {
					return "", "", err
				}
				if err := tx.QueryRowContext(ctx, "SELECT name, kind FROM devices WHERE id = ?", e.DeviceID).Scan(&name, &kind); err != nil {
					return "", "", err
				}
			}
			feeds = feeds || inOutlet(kind, e.Port)
			if pairs > 0 {
				if e.Port, err = cleanPanelPort(e.Port, pairs); err != nil {
					return "", "", &FieldError{Code: "invalid", Field: "cable." + side + ".port", Detail: err.Error()}
				}
			}
			var at int64
			if e.DeviceID != 0 {
				if at, err = plugged(ctx, tx, e.DeviceID, e.Port); err != nil {
					return "", "", err
				}
			}
			w.Ports, w.At = append(w.Ports, at), append(w.At, name)
		}
		if c.B != nil && c.A.DeviceID == c.B.DeviceID && c.A.StepID == c.B.StepID && portKey("", c.A.Port) == portKey("", c.B.Port) {
			return "", "", &FieldError{Code: "invalid", Field: "cable.b.port", Detail: "both ends are the same port"}
		}
		// Not said, it is what its ends say, as for a cable that is recorded at once (kindOfCable).
		if c.Kind == "" {
			if c.Kind = "copper"; feeds {
				c.Kind = "power"
			}
		}
		body = c
	case "disconnect":
		if in.CableID == nil {
			return "", "", &FieldError{Code: "required", Field: "cable_id", Detail: "the step needs its cable"}
		}
		ends, list, err := cableEnds(ctx, tx, *in.CableID)
		if err != nil {
			return "", "", err
		}
		if there, err := exists(ctx, seen{tx}, "cables", *in.CableID); err != nil {
			return "", "", err
		} else if list == nil || !there {
			return "", "", &FieldError{Code: "not_found", Field: "cable_id", Detail: fmt.Sprintf("there is no cable with id %d", *in.CableID)}
		}
		w.Ends, w.EndList = ends, list
	}
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return "", "", err
		}
		plan = string(b)
	}
	b, err := json.Marshal(w)
	return plan, string(b), err
}

// keeps notes which reservations hold the units a step's device goes to.
func (w *stepWas) keeps(ctx context.Context, q querier, rack int64, at Placement) error {
	list, err := reservationsAt(ctx, q, rack, at, 0)
	if err != nil {
		return err
	}
	for i := range list {
		w.Kept = append(w.Kept, list[i].ID)
		if comesFor(ctx, &list[i]) {
			w.For = append(w.For, list[i].ID)
		}
	}
	return nil
}

// StepReservations are the reservations that the device of a step comes for.
func (s *Store) StepReservations(ctx context.Context, q querier, id int64) ([]int64, error) {
	var was string
	if err := q.QueryRowContext(ctx, "SELECT was FROM work_steps WHERE id = ?", id).Scan(&was); err != nil {
		return nil, err
	}
	return wasOf(&model.WorkStep{Was: was}).For, nil
}

// putIn is a device that an install step puts in: the device as it is planned, and the one on
// record once the step is done.
type putIn struct {
	seq    int64
	device model.DeviceInput
	done   bool
	made   *int64
}

// installOf is the device an install step of a work order puts in; nil when there is no such step,
// or it is one of another kind. seq is the number the step has in the list.
func installOf(ctx context.Context, q querier, order, id int64) (*putIn, error) {
	var out putIn
	var plan string
	var at *model.Millis
	err := q.QueryRowContext(ctx, `SELECT s.plan, s.done_at, s.device_id, (SELECT count(*) FROM work_steps b WHERE b.work_order_id = s.work_order_id AND (b.seq < s.seq OR b.seq = s.seq AND b.id <= s.id))
		FROM work_steps s WHERE s.id = ? AND s.work_order_id = ? AND s.kind = 'install'`, id, order).Scan(&plan, &at, &out.made, &out.seq)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out.done = at != nil
	if err := json.Unmarshal([]byte(plan), &out.device); err != nil {
		return nil, err
	}
	return &out, nil
}

// under names a field error's field as one inside another, such as device.name for the name of a
// step's new device.
func under(prefix string, err error) error {
	var fe *FieldError
	if !errors.As(err, &fe) {
		return err
	}
	c := *fe
	c.Field = prefix + strings.TrimPrefix(c.Field, "items[0].")
	return &c
}

// cableEnds are a cable's ends in words ("cn01 eth0 - sw01 7") and as devices and ports, in the
// order of their sides; nil when the cable is gone.
func cableEnds(ctx context.Context, q querier, id int64) (string, []model.CableEnd, error) {
	rows, err := q.QueryContext(ctx, "SELECT e.device_id, d.name, e.port FROM cable_ends e JOIN devices d ON d.id = e.device_id WHERE e.cable_id = ? ORDER BY e.side", id)
	if err != nil {
		return "", nil, err
	}
	defer rows.Close()
	var list []model.CableEnd
	var words []string
	for rows.Next() {
		var e model.CableEnd
		if err := rows.Scan(&e.DeviceID, &e.DeviceName, &e.Port); err != nil {
			return "", nil, err
		}
		list, words = append(list, e), append(words, e.DeviceName+" "+e.Port)
	}
	if err := rows.Err(); err != nil {
		return "", nil, err
	}
	if len(words) == 1 {
		words = append(words, "?")
	}
	return strings.Join(words, " - "), list, nil
}

// WorkSteps are the steps of a work order in their order, each with what it is about as the
// records have it now and what changed since it was planned.
func (s *Store) WorkSteps(ctx context.Context, q querier, order int64) ([]model.WorkStep, error) {
	list, err := queryAll[model.WorkStep](ctx, q, selectFrom[model.WorkStep]("work_steps")+" WHERE work_order_id = ? ORDER BY seq, id", order)
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].Seq = int64(i + 1)
		if err := fillStep(ctx, q, &list[i]); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// GetWorkStep is one step of a work order.
func (s *Store) GetWorkStep(ctx context.Context, q querier, order, id int64) (*model.WorkStep, error) {
	st, err := queryOne[model.WorkStep](ctx, q, selectFrom[model.WorkStep]("work_steps")+" WHERE id = ? AND work_order_id = ?", id, order)
	if err != nil {
		return nil, err
	}
	// Its place among the others, counted as the list counts it.
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM work_steps WHERE work_order_id = ? AND (seq < ? OR seq = ? AND id <= ?)", order, st.Seq, st.Seq, st.ID).Scan(&st.Seq); err != nil {
		return nil, err
	}
	return st, fillStep(ctx, q, st)
}

// cableOf reads the cable a connect step plans.
func cableOf(st *model.WorkStep) (*model.StepCable, error) {
	var c model.StepCable
	if err := json.Unmarshal([]byte(st.Plan), &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// wasOf reads what a step was planned against.
func wasOf(st *model.WorkStep) stepWas {
	var w stepWas
	if st.Was != "" {
		// What this program wrote; a part it cannot read is a part it does not compare.
		_ = json.Unmarshal([]byte(st.Was), &w)
	}
	return w
}

// fillStep adds to a step what it is about as the records have it now, and what changed since it
// was planned.
func fillStep(ctx context.Context, q querier, st *model.WorkStep) error {
	st.Changes, st.Plugged, st.WaitsFor = []model.StepChange{}, []model.StepPlug{}, []model.StepRef{}
	switch st.Kind {
	case "install":
		st.Device = &model.DeviceInput{}
		if json.Unmarshal([]byte(st.Plan), st.Device) != nil {
			st.Device = nil
		}
	case "connect":
		// A plan that cannot be read is a step with no cable to show.
		st.Cable, _ = cableOf(st)
	}
	w := wasOf(st)
	d, err := deviceOfStep(ctx, q, st.DeviceID)
	if err != nil {
		return err
	}
	switch st.Kind {
	case "move", "remove", "install":
		st.Subject = w.Device
		if st.Kind == "install" && st.Device != nil {
			st.Subject = st.Device.Name
		}
		if d != nil {
			st.Subject = d.Name
			st.From = d.place()
			if leaves(st, d) {
				if st.Plugged, err = plugsOf(ctx, q, st.WorkOrderID, d.ID); err != nil {
					return err
				}
				st.Cables = int64(len(st.Plugged))
			}
			if d.RackID != nil && st.Kind == "remove" {
				n, err := q.QueryContext(ctx, "SELECT count(DISTINCT cable_id) FROM cable_ends WHERE device_id = ?", d.ID)
				if err != nil {
					return err
				}
				for n.Next() {
					if err := n.Scan(&st.Cables); err != nil {
						n.Close()
						return err
					}
				}
				if err := closeRows(n); err != nil {
					return err
				}
			}
		}
	case "connect":
		if st.Cable != nil {
			if err := nameEnds(ctx, q, st, w); err != nil {
				return err
			}
			st.Subject = st.Cable.EndNames(" ")
		}
	case "disconnect":
		st.Subject = w.Ends
		if st.CableID != nil {
			ends, _, err := cableEnds(ctx, q, *st.CableID)
			if err != nil {
				return err
			}
			if ends != "" {
				st.Subject = ends
			}
		}
	}
	if st.DoneAt != nil && (st.Kind == "move" || st.Kind == "remove") {
		// Where it stood when the step was done; nothing for a device that came from no rack.
		st.From = w.From
	}
	if st.Kind == "move" || st.Kind == "install" {
		name, err := rackNameOf(ctx, q, st.RackID)
		if err != nil {
			return err
		}
		if name != "" {
			to := &model.StepPlace{RackID: *st.RackID, RackName: name, PositionU: st.PositionU, Face: st.Face, Bays: 1, Bay: 1, FullDepth: true}
			switch {
			case st.Kind == "install" && st.Device != nil:
				to.HeightU, to.FullDepth, to.Bays, to.Bay = st.Device.HeightU, st.Device.FullDepth, st.Device.Bays, st.Device.Bay
			case d != nil:
				to.HeightU, to.FullDepth, to.Bays, to.Bay = d.HeightU, d.FullDepth, d.Bays, d.Bay
			}
			st.To = to
		}
	}
	// A step that is done was done to the records as they were then. Whether it can be taken back
	// is whether they are still as it left them.
	if st.DoneAt != nil {
		err := undoBlock(ctx, q, st, w, d)
		var ue *UndoError
		if err != nil && !errors.As(err, &ue) {
			return err
		}
		st.Undoable = err == nil
		return nil
	}
	changes, err := stepChanges(ctx, q, st, w, d)
	if err != nil {
		return err
	}
	st.Changes = changes
	return nil
}

// nameEnds fills in the names of the devices at the ends of a connect step's cable. An end at a
// device that another step puts in is at the one it made once it is done; until then this step
// waits for it. One that is gone has the name it had when the step was planned.
func nameEnds(ctx context.Context, q querier, st *model.WorkStep, w stepWas) error {
	for i, e := range st.Cable.Ends() {
		// Of a step planned before the names were kept, nothing says what is gone.
		e.DeviceName = "?"
		if i < len(w.At) {
			e.DeviceName = w.At[i]
		}
		if e.StepID != 0 {
			put, err := installOf(ctx, q, st.WorkOrderID, e.StepID)
			if err != nil {
				return err
			}
			switch {
			case put == nil:
				// Deleted since: stepChanges says so.
				continue
			case !put.done:
				e.DeviceName = put.device.Name
				if st.DoneAt == nil {
					st.WaitsFor = append(st.WaitsFor, model.StepRef{ID: e.StepID, Seq: put.seq, Name: put.device.Name})
				}
				continue
			}
			// The end is at a device now, on record or deleted since.
			e.StepID = 0
			if put.made != nil {
				e.DeviceID = *put.made
			}
		}
		var name string
		switch err := q.QueryRowContext(ctx, "SELECT name FROM devices WHERE id = ?", e.DeviceID).Scan(&name); {
		case err == nil:
			e.DeviceName = name
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
	}
	return nil
}

// stepChanges are what is different in the records from when the step was planned: the device is
// gone or stands elsewhere, the rack is gone, other devices took the units, a port got a cable,
// the cable is gone or joins other ports, the name was taken.
func stepChanges(ctx context.Context, q querier, st *model.WorkStep, w stepWas, d *stepDevice) ([]model.StepChange, error) {
	out := []model.StepChange{}
	add := func(c model.StepChange) { out = append(out, c) }
	switch st.Kind {
	case "move", "remove":
		if d == nil {
			add(model.StepChange{Code: "device_gone", Detail: fmt.Sprintf("%s was deleted after the step was planned.", w.Device), Was: w.Device})
			return out, nil
		}
		now := placeWords(d.RackName, d.PositionU)
		if !samePtr(d.RackID, w.Rack) || !samePtr(d.PositionU, w.Unit) || d.Face != w.Face || d.Bay != w.Bay {
			add(model.StepChange{Code: "device_moved", Detail: fmt.Sprintf("%s was at %s when the step was planned and is at %s now.", d.Name, orNone(w.Where), orNone(now)), Was: w.Where, Now: now})
		}
	}
	switch st.Kind {
	case "move", "install":
		if st.RackID == nil {
			// The plan named a rack (a move always does, an install may not): its column is null
			// now because the rack was deleted.
			if st.Kind == "move" || st.Device != nil && st.Device.RackID != nil {
				add(model.StepChange{Code: "rack_gone", Detail: "The rack the device was to go to was deleted."})
			}
			break
		}
		t, ok := target(st, d)
		if !ok {
			break
		}
		way, err := inWayOf(ctx, q, *st.RackID, t)
		if err != nil {
			return nil, err
		}
		var names []string
		for _, r := range way {
			if !slices.Contains(w.InWay, r.ID) {
				names = append(names, r.Name)
			}
		}
		if len(names) > 0 {
			name, err := rackNameOf(ctx, q, st.RackID)
			if err != nil {
				return nil, err
			}
			at := placeWords(name, st.PositionU)
			add(model.StepChange{Code: "units_taken", Detail: fmt.Sprintf("%s was put at %s after the step was planned.", strings.Join(names, ", "), at), Now: at, Names: names})
		}
		// Units that somebody reserved since, for something else than what this work order puts in.
		held, err := reservationsAt(ctx, q, *st.RackID, t, 0)
		if err != nil {
			return nil, err
		}
		for i := range held {
			if r := &held[i]; !slices.Contains(w.Kept, r.ID) {
				add(model.StepChange{Code: "units_reserved", Detail: fmt.Sprintf("%s was reserved for %s after the step was planned.", unitsOf(&r.RackReservationInput), r.Name), Now: unitsOf(&r.RackReservationInput), Names: []string{r.Name}})
			}
		}
		if st.Kind == "install" && st.Device != nil {
			var other int64
			switch err := q.QueryRowContext(ctx, "SELECT id FROM devices WHERE name = ?", st.Device.Name).Scan(&other); {
			case err == nil:
				add(model.StepChange{Code: "name_taken", Detail: fmt.Sprintf("Another device was named %s after the step was planned.", st.Device.Name), Names: []string{st.Device.Name}})
			case !errors.Is(err, sql.ErrNoRows):
				return nil, err
			}
		}
	case "connect":
		if st.Cable == nil {
			break
		}
		for i, e := range st.Cable.Ends() {
			if e.StepID != 0 {
				// Not done yet, it is waited for; deleted, there is nothing to connect.
				if !slices.ContainsFunc(st.WaitsFor, func(r model.StepRef) bool { return r.ID == e.StepID }) {
					add(model.StepChange{Code: "step_gone", Detail: fmt.Sprintf("The step that was to put in %s was deleted.", e.DeviceName), Was: e.DeviceName})
				}
				continue
			}
			ok, err := exists(ctx, q, "devices", e.DeviceID)
			if err != nil {
				return nil, err
			}
			if !ok {
				add(model.StepChange{Code: "device_gone", Detail: fmt.Sprintf("%s, at an end of the cable, was deleted after the step was planned.", e.DeviceName), Was: e.DeviceName})
				continue
			}
			at, err := plugged(ctx, q, e.DeviceID, e.Port)
			if err != nil {
				return nil, err
			}
			if at != 0 && (i >= len(w.Ports) || w.Ports[i] != at) {
				words, _, err := cableEnds(ctx, q, at)
				if err != nil {
					return nil, err
				}
				port := e.DeviceName + " " + e.Port
				add(model.StepChange{Code: "port_taken", Detail: fmt.Sprintf("A cable was plugged into %s after the step was planned: %s.", port, words), Now: port, Names: []string{words}})
			}
		}
	case "disconnect":
		if st.CableID == nil {
			add(model.StepChange{Code: "cable_gone", Detail: fmt.Sprintf("The cable %s was deleted after the step was planned.", w.Ends), Was: w.Ends})
			break
		}
		words, list, err := cableEnds(ctx, q, *st.CableID)
		if err != nil {
			return nil, err
		}
		if !sameEnds(list, w.EndList) {
			add(model.StepChange{Code: "cable_changed", Detail: fmt.Sprintf("The cable joined %s when the step was planned and joins %s now.", w.Ends, words), Was: w.Ends, Now: words})
		}
	}
	return out, nil
}

// sameEnds is whether two lists of a cable's ends name the same ports of the same devices.
func sameEnds(a, b []model.CableEnd) bool {
	return slices.EqualFunc(a, b, func(x, y model.CableEnd) bool { return x.DeviceID == y.DeviceID && x.Port == y.Port })
}

// samePtr is whether two optional numbers are the same, both absent included.
func samePtr(a, b *int64) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// orNone is a place, or "no rack" for none.
func orNone(s string) string {
	if s == "" {
		return "no rack"
	}
	return s
}

// stepRow is a step as it is stored.
type stepRow struct {
	model.WorkStepInput
	Plan string `db:"plan"`
	Was  string `db:"was"`
}

// AddWorkStep plans a step at the end of a work order, or at seq when it is given.
func (s *Store) AddWorkStep(ctx context.Context, tx *sql.Tx, order int64, in *model.WorkStepInput) (int64, error) {
	if _, err := s.openWorkOrder(ctx, tx, order); err != nil {
		return 0, err
	}
	var n, last int64
	if err := tx.QueryRowContext(ctx, "SELECT count(*), coalesce(max(seq), 0) FROM work_steps WHERE work_order_id = ?", order).Scan(&n, &last); err != nil {
		return 0, err
	}
	if n >= maxSteps {
		return 0, &FieldError{Code: "too_many", Field: "kind", Detail: "the work order has " + itoa(maxSteps) + " steps, which is as many as it can have"}
	}
	plan, was, err := planStep(ctx, tx, order, in)
	if err != nil {
		return 0, err
	}
	id, err := insertPart(ctx, tx, "work_steps", &struct {
		stepRow
		Order int64 `db:"work_order_id"`
		Seq   int64 `db:"seq"`
	}{stepRow{*in, plan, was}, order, last + 1})
	if err != nil {
		return 0, err
	}
	if err := noteThings(ctx, tx, id); err != nil {
		return 0, err
	}
	return id, stays(ctx, tx, "work_steps", id)
}

// UpdateWorkStep plans a step again, if it is still at version and not done: what it is planned
// against is the records as they are now.
func (s *Store) UpdateWorkStep(ctx context.Context, tx *sql.Tx, order, id, version int64, in *model.WorkStepInput) error {
	if _, err := s.openWorkOrder(ctx, tx, order); err != nil {
		return err
	}
	cur, err := s.GetWorkStep(ctx, tx, order, id)
	if err != nil {
		return err
	}
	if cur.DoneAt != nil {
		return &ClosedError{Detail: "the step is done; what it did stays as it was done"}
	}
	plan, was, err := planStep(ctx, tx, order, in)
	if err != nil {
		return err
	}
	if err := updateRow(ctx, tx, "work_steps", id, version, &stepRow{*in, plan, was}, func() (any, error) { return s.GetWorkStep(ctx, seen{tx}, order, id) }); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM work_step_things WHERE step_id = ?", id); err != nil {
		return err
	}
	if err := noteThings(ctx, tx, id); err != nil {
		return err
	}
	return stays(ctx, tx, "work_steps", id)
}

// WriteWorkStep changes the words of a step that is not done, as where a box in them is ticked. What it was planned against
// stays, and so does what changed since.
func (s *Store) WriteWorkStep(ctx context.Context, tx *sql.Tx, order, id, version int64, text string) error {
	if _, err := s.openWorkOrder(ctx, tx, order); err != nil {
		return err
	}
	cur, err := s.GetWorkStep(ctx, tx, order, id)
	if err != nil {
		return err
	}
	if cur.DoneAt != nil {
		return &ClosedError{Detail: "the step is done; what it did stays as it was done"}
	}
	if cur.Kind == "note" && strings.TrimSpace(text) == "" {
		return &FieldError{Code: "required", Field: "text", Detail: "a note says what is to be done"}
	}
	return updateRow(ctx, tx, "work_steps", id, version, &struct {
		Text string `db:"text"`
	}{text}, func() (any, error) { return s.GetWorkStep(ctx, seen{tx}, order, id) })
}

// DeleteWorkStep deletes a step that is not done.
func (s *Store) DeleteWorkStep(ctx context.Context, tx *sql.Tx, order, id, version int64) error {
	if _, err := s.openWorkOrder(ctx, tx, order); err != nil {
		return err
	}
	cur, err := s.GetWorkStep(ctx, tx, order, id)
	if err != nil {
		return err
	}
	if cur.DoneAt != nil {
		return &ClosedError{Detail: "the step is done; what it did stays as it was done"}
	}
	return deleteRow(ctx, tx, "work_steps", id, version, func() (any, error) { return s.GetWorkStep(ctx, seen{tx}, order, id) })
}

// OrderWorkSteps puts the steps of a work order in the order of ids, which names each of them once,
// if the work order is still at version. The work order gets a new version, as its order changed.
func (s *Store) OrderWorkSteps(ctx context.Context, tx *sql.Tx, order, version int64, list []int64) error {
	if _, err := s.openWorkOrder(ctx, tx, order); err != nil {
		return err
	}
	var have []int64
	rows, err := tx.QueryContext(ctx, "SELECT id FROM work_steps WHERE work_order_id = ?", order)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		have = append(have, id)
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	want := slices.Clone(list)
	slices.Sort(have)
	slices.Sort(want)
	if !slices.Equal(have, want) {
		return &FieldError{Code: "invalid", Field: "steps", Detail: "the list does not name every step of the work order once"}
	}
	if err := mayChange(ctx, tx, "work_orders", order); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, "UPDATE work_orders SET version = version + 1, updated_at = ? WHERE id = ? AND version = ?", model.Now(), order, version)
	if err != nil {
		return err
	}
	if err := checkOne(res, func() (any, error) { return s.GetWorkOrder(ctx, seen{tx}, order) }); err != nil {
		return err
	}
	for i, id := range list {
		if _, err := tx.ExecContext(ctx, "UPDATE work_steps SET seq = ? WHERE id = ?", i+1, id); err != nil {
			return err
		}
	}
	return nil
}

// ClaimWorkStep marks a step done by who, if it is still at version and not done: of two people
// who mark it at once, the second finds it done. The caller makes the change in the same write.
func (s *Store) ClaimWorkStep(ctx context.Context, tx *sql.Tx, order, id, version int64, by string) error {
	// The step first: the second of two is told the step is done, by whom, before it is told the
	// work order is (which the first may have made it).
	res, err := tx.ExecContext(ctx, "UPDATE work_steps SET done_at = ?, done_by = ?, version = version + 1, updated_at = ? WHERE id = ? AND work_order_id = ? AND version = ? AND done_at IS NULL",
		model.Now(), by, model.Now(), id, order, version)
	if err != nil {
		return err
	}
	if err := checkOne(res, func() (any, error) { return s.GetWorkStep(ctx, seen{tx}, order, id) }); err != nil {
		return err
	}
	// One of a work order that is over is not done after all: the caller's write is undone.
	if _, err = s.openWorkOrder(ctx, tx, order); err != nil {
		return err
	}
	// Where a device stands before it is moved or taken out is kept with the step, which shows it
	// once the device stands elsewhere.
	var kind, was string
	var device *int64
	if err := tx.QueryRowContext(ctx, "SELECT kind, device_id, was FROM work_steps WHERE id = ?", id).Scan(&kind, &device, &was); err != nil {
		return err
	}
	if kind != "move" && kind != "remove" {
		return nil
	}
	d, err := deviceOfStep(ctx, tx, device)
	if err != nil {
		return err
	}
	w := wasOf(&model.WorkStep{Was: was})
	// A device gone by now was not moved: the step made no change to take back.
	w.From, w.Made = d.place(), d != nil
	if d != nil && w.From == nil {
		w.FromFace = d.Face
	}
	way, err := inWayOfFrom(ctx, tx, d, w.From)
	if err != nil {
		return err
	}
	w.Over = refIDs(way)
	return setWas(ctx, tx, id, w)
}

// inWayOfFrom are the devices that take some of the space d would take back at the place it came from.
func inWayOfFrom(ctx context.Context, q querier, d *stepDevice, from *model.StepPlace) ([]Ref, error) {
	if d == nil || from == nil || from.PositionU == nil {
		return nil, nil
	}
	return inWayOf(ctx, q, from.RackID, Placement{ID: d.ID, PositionU: *from.PositionU, HeightU: d.HeightU, Face: from.Face, FullDepth: d.FullDepth, Bays: max(from.Bays, 1), Bay: max(from.Bay, 1)})
}

// setWas stores what a step keeps of the records.
func setWas(ctx context.Context, tx *sql.Tx, id int64, w stepWas) error {
	b, err := json.Marshal(w)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE work_steps SET was = ? WHERE id = ?", string(b), id); err != nil {
		return err
	}
	return noteThings(ctx, tx, id)
}

// UndoError is a step that is not taken back. Code says why: not_done, it is not done;
// cannot_undo, its kind is changed back by hand, or it kept nothing to do it with; changed_since,
// the records are no longer as the step left them.
type UndoError struct{ Code, Detail string }

func (e *UndoError) Error() string { return e.Detail }

// undoBlock says why a step that is done cannot be taken back now, nil when it can: a note always
// can; a move while its device stands where the step put it and its place in the rack it came from is free;
// a connect while the cable it made is as it made it. d is the step's device as it is now.
func undoBlock(ctx context.Context, q querier, st *model.WorkStep, w stepWas, d *stepDevice) error {
	changed := func(f string, a ...any) error { return &UndoError{Code: "changed_since", Detail: fmt.Sprintf(f, a...)} }
	switch st.Kind {
	case "note":
		return nil
	case "move":
		if !w.Made {
			return &UndoError{Code: "cannot_undo", Detail: "the step kept no record of where the device stood"}
		}
		if d == nil {
			return changed("the device %s was deleted after the step was done", w.Device)
		}
		// Where the step put it: its rack, unit and face. The rack of a step is null once that
		// rack is deleted, which moved the device out of it as well.
		if st.RackID == nil || !samePtr(d.RackID, st.RackID) || !samePtr(d.PositionU, st.PositionU) || d.Face != st.Face {
			return changed("the device %s was moved after the step was done, and is at %s now", d.Name, orNone(placeWords(d.RackName, d.PositionU)))
		}
		if w.From != nil {
			ok, err := exists(ctx, q, "racks", w.From.RackID)
			if err != nil {
				return err
			}
			if !ok {
				return changed("the rack %s stood in was deleted after the step was done", d.Name)
			}
			way, err := inWayOfFrom(ctx, q, d, w.From)
			if err != nil {
				return err
			}
			for _, r := range way {
				if !slices.Contains(w.Over, r.ID) {
					return changed("the place %s stood in, %s, holds %s now", d.Name, placeWords(w.From.RackName, w.From.PositionU), cmp.Or(r.Name, "another device"))
				}
			}
		}
		return nil
	case "connect":
		if !w.Made || w.CableVersion == 0 {
			return &UndoError{Code: "cannot_undo", Detail: "the step kept no record of the cable it made"}
		}
		// The step's cable is null once the cable it made is deleted.
		var version int64
		err := sql.ErrNoRows
		if st.CableID != nil {
			err = q.QueryRowContext(ctx, "SELECT version FROM cables WHERE id = ?", *st.CableID).Scan(&version)
		}
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return changed("the cable %s was deleted after the step was done", st.Subject)
		case err != nil:
			return err
		case version != w.CableVersion:
			return changed("the cable %s was changed after the step was done", st.Subject)
		}
		return nil
	}
	return &UndoError{Code: "cannot_undo", Detail: "the step changed the records in a way that is changed back by hand"}
}

// StepUndone is what taking a step back put back, for the audit log: the device as it stood
// before it was moved back, or the cable that was deleted.
type StepUndone struct {
	Device *model.Device
	Cable  *model.Cable
}

// UndoWorkStep takes back a step that is done, if it is still at version: a note is marked not
// done; a move puts its device back where it stood, and a connect deletes the cable it made, while
// the records are as the step left them (otherwise an *UndoError, and nothing changes). Any other
// step changed the records in a way that is changed back by hand. The device is moved as ctx's
// writer moves it.
func (s *Store) UndoWorkStep(ctx context.Context, tx *sql.Tx, order, id, version int64) (*StepUndone, error) {
	cur, err := s.GetWorkStep(ctx, tx, order, id)
	if err != nil {
		return nil, err
	}
	if w, err := s.GetWorkOrder(ctx, tx, order); err != nil {
		return nil, err
	} else if w.State == "called_off" {
		return nil, &ClosedError{Detail: "the work order is called off; its steps stay as they are"}
	}
	// Of two people who take it back at once, the second finds it changed, before anything is put
	// back twice.
	if cur.Version != version {
		now, err := s.GetWorkStep(ctx, seen{tx}, order, id)
		if err != nil {
			return nil, err
		}
		return nil, &VersionError{Current: now}
	}
	if cur.DoneAt == nil {
		return nil, &UndoError{Code: "not_done", Detail: "the step is not done"}
	}
	w := wasOf(cur)
	d, err := deviceOfStep(ctx, tx, cur.DeviceID)
	if err != nil {
		return nil, err
	}
	if err := undoBlock(ctx, tx, cur, w, d); err != nil {
		return nil, err
	}
	out := &StepUndone{}
	switch cur.Kind {
	case "move":
		if out.Device, err = s.GetDevice(ctx, tx, d.ID); err != nil {
			return nil, err
		}
		// Back where it stood, or out of any rack when it was in none, with the face it had then: a
		// step done before that was kept has the one it was planned against.
		m := Move{ID: d.ID, Version: d.Version, Face: d.Face, Bays: d.Bays, Bay: d.Bay}
		if f := w.From; f != nil {
			m.RackID, m.PositionU, m.Face, m.Bays, m.Bay = &f.RackID, f.PositionU, f.Face, f.Bays, f.Bay
		} else if w.FromFace != "" {
			m.Face = w.FromFace
		} else if w.Face != "" {
			m.Face = w.Face
		}
		// What is in its way there was so before the step: undoBlock saw to that.
		if err := s.MoveDevices(ctx, tx, []Move{m}, true); err != nil {
			// The rack is lower now.
			var fe *FieldError
			if errors.As(err, &fe) {
				return nil, &UndoError{Code: "changed_since", Detail: "it cannot go back where it stood: " + fe.Detail}
			}
			return nil, err
		}
	case "connect":
		if out.Cable, err = s.GetCable(ctx, tx, *cur.CableID); err != nil {
			return nil, err
		}
		if err := s.DeleteCable(ctx, tx, out.Cable.ID, out.Cable.Version); err != nil {
			return nil, err
		}
	}
	// What it kept for being taken back goes with it; marked done again, it keeps it anew. A
	// connect names no cable while it is not done.
	w.From, w.FromFace, w.Over, w.Made, w.CableVersion = nil, "", nil, false, 0
	if err := setWas(ctx, tx, id, w); err != nil {
		return nil, err
	}
	cable := "cable_id"
	if cur.Kind == "connect" {
		cable = "NULL"
	}
	res, err := tx.ExecContext(ctx, "UPDATE work_steps SET done_at = NULL, done_by = '', cable_id = "+cable+", version = version + 1, updated_at = ? WHERE id = ? AND work_order_id = ? AND version = ?",
		model.Now(), id, order, version)
	if err != nil {
		return nil, err
	}
	return out, checkOne(res, func() (any, error) { return s.GetWorkStep(ctx, seen{tx}, order, id) })
}

// SetStepMade names what a step that was done made: the device it put in, the cable it connected.
// Of a cable it keeps the version it has now, which taking the step back looks for.
func (s *Store) SetStepMade(ctx context.Context, tx *sql.Tx, id int64, device, cable *int64) error {
	if _, err := tx.ExecContext(ctx, "UPDATE work_steps SET device_id = coalesce(?, device_id), cable_id = coalesce(?, cable_id) WHERE id = ?", device, cable, id); err != nil {
		return err
	}
	if err := noteThings(ctx, tx, id); err != nil {
		return err
	}
	if cable == nil {
		return nil
	}
	var was string
	var version int64
	if err := tx.QueryRowContext(ctx, "SELECT s.was, c.version FROM work_steps s, cables c WHERE s.id = ? AND c.id = ?", id, *cable).Scan(&was, &version); err != nil {
		return err
	}
	w := wasOf(&model.WorkStep{Was: was})
	w.Made, w.CableVersion = true, version
	return setWas(ctx, tx, id, w)
}

// FollowWorkOrder moves a work order on after its steps changed: begun once a step is done, done
// once all of them are, begun again when one is undone (undone), and planned again when none is
// done any more. It says whether the work order changed.
func (s *Store) FollowWorkOrder(ctx context.Context, tx *sql.Tx, order int64, undone bool) (bool, error) {
	var n, done int64
	if err := tx.QueryRowContext(ctx, "SELECT count(*), count(done_at) FROM work_steps WHERE work_order_id = ?", order).Scan(&n, &done); err != nil {
		return false, err
	}
	w, err := s.GetWorkOrder(ctx, tx, order)
	if err != nil {
		return false, err
	}
	state, at := w.State, w.DoneAt
	switch {
	case w.State == "called_off":
		return false, nil
	case n > 0 && done == n:
		if state != "done" {
			state, at = "done", ptrTo(model.Now())
		}
	case done > 0 && (state == "draft" || state == "planned" || state == "done"):
		state, at = "under_way", nil
	case undone && done == 0 && (state == "done" || state == "under_way"):
		// Its last step that was done was taken back: left done, it was out of the list of those to
		// do, and the step could not be marked done again. One that a person set under way before
		// its first step stays so while no step is taken back.
		state, at = "planned", nil
	}
	if state == w.State {
		return false, nil
	}
	_, err = tx.ExecContext(ctx, "UPDATE work_orders SET state = ?, done_at = ?, version = version + 1, updated_at = ? WHERE id = ?", state, at, model.Now(), order)
	return err == nil, err
}

// StepUse is what a step of a work order is about.
type StepUse struct {
	OrderID                   int64
	Title                     string
	Seq                       int64
	DeviceID, RackID, CableID *int64
}

// WorkStepUses are the devices, racks and cables the steps of all work orders are about, for what
// takes those away with others: the steps would lose them.
func (s *Store) WorkStepUses(ctx context.Context, q querier) ([]StepUse, error) {
	rows, err := q.QueryContext(ctx, `SELECT o.id, o.title, (SELECT count(*) FROM work_steps b WHERE b.work_order_id = o.id AND b.seq <= t.seq),
		t.device_id, t.rack_id, t.cable_id FROM work_steps t JOIN work_orders o ON o.id = t.work_order_id
		WHERE t.device_id IS NOT NULL OR t.rack_id IS NOT NULL OR t.cable_id IS NOT NULL ORDER BY o.id, t.seq`)
	if err != nil {
		return nil, err
	}
	var out []StepUse
	for rows.Next() {
		var u StepUse
		if err := rows.Scan(&u.OrderID, &u.Title, &u.Seq, &u.DeviceID, &u.RackID, &u.CableID); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, u)
	}
	return out, closeRows(rows)
}

// ExampleWorkDone marks every step of one of the example's work orders done at a time past, and the
// work order with it, without changing the records: the example's records are already as its
// steps left them. A connect step is given the cable that is in its ports.
func (s *Store) ExampleWorkDone(ctx context.Context, tx *sql.Tx, order int64, by string, at model.Millis) error {
	steps, err := s.WorkSteps(ctx, tx, order)
	if err != nil {
		return err
	}
	// Made some days before it was done, as work orders are.
	made := at - 3*24*60*60*1000
	for _, st := range steps {
		var cable *int64
		if st.Kind == "connect" && st.Cable != nil {
			id, err := plugged(ctx, tx, st.Cable.A.DeviceID, st.Cable.A.Port)
			if err != nil {
				return err
			}
			if id != 0 {
				cable = &id
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE work_steps SET done_at = ?, done_by = ?, cable_id = coalesce(?, cable_id), created_at = ?, updated_at = ? WHERE id = ?",
			at, by, cable, made, at, st.ID); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, "UPDATE work_orders SET state = 'done', done_at = ?, created_at = ?, updated_at = ? WHERE id = ?", at, made, at, order)
	return err
}

// ptrTo is a pointer to a copy of v.
func ptrTo[T any](v T) *T { return &v }
