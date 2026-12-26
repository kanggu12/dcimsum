package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

const (
	// startGrace is how long after a start or a restart from here a device may go without
	// answering before that is a fault: large servers check their memory for minutes.
	startGrace = model.Millis(10 * 60 * 1000)
	// lateOff is how long after a shutdown that was not seen to work the device may still go
	// off because of it: an operating system that installs its updates first.
	lateOff = model.Millis(60 * 60 * 1000)
)

// PowerBusyError is for an order to devices that have one going on.
type PowerBusyError struct {
	// Names are the devices', in the order they were asked for.
	Names []string
}

func (e *PowerBusyError) Error() string {
	const shown = 10
	names := strings.Join(e.Names[:min(len(e.Names), shown)], ", ")
	if n := len(e.Names) - shown; n > 0 {
		names += " and " + itoa(n) + " more"
	}
	return "an order is already being carried out for " + names
}

// OpenPowerActions writes one order for each device, all or none of them: a device that has one
// going on refuses them all with a PowerBusyError, as half of what was asked for is not it.
func (s *Store) OpenPowerActions(ctx context.Context, tx *sql.Tx, jobID int64, deviceIDs []int64, a model.PowerAction) error {
	// All that have one going on, which are few.
	names, err := namesBy(ctx, tx, "SELECT id, name FROM devices WHERE id IN (SELECT device_id FROM power_actions WHERE finished_at IS NULL)")
	if err != nil {
		return err
	}
	busy := &PowerBusyError{}
	for _, id := range deviceIDs {
		if n, ok := names[id]; ok {
			busy.Names = append(busy.Names, n)
		}
	}
	if len(busy.Names) > 0 {
		return busy
	}
	// Outlets of a PDU are switched by one order at a time (outlets.go).
	if a.Via == model.ViaOutlets || a.Via == model.ViaOutlet {
		if busy.Names, err = s.outletsBusy(ctx, tx, deviceIDs, a.Via); err != nil {
			return err
		}
		if len(busy.Names) > 0 {
			return busy
		}
	}
	now := model.Now()
	for _, id := range deviceIDs {
		via := a.Via
		if via == "" {
			via = model.ViaBMC
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO power_actions (device_id, job_id, action, boot_device, boot_always, actor, created_at, via, outlet, drain, drain_wait, put_back) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			id, jobID, a.Action, a.BootDevice, a.BootAlways, a.Actor, now, via, a.Outlet, a.Drain, a.DrainWait, a.PutBack); err != nil {
			return err
		}
	}
	return nil
}

// DeviceNames are the names of devices, in the order of ids; one that is not there is
// ErrNotFound.
func (s *Store) DeviceNames(ctx context.Context, q querier, ids []int64) ([]string, error) {
	out := make([]string, 0, len(ids))
	// In parts, as a statement takes only so many values.
	for part := range slices.Chunk(ids, 500) {
		args := make([]any, len(part))
		for i, id := range part {
			args[i] = id
		}
		names, err := namesBy(ctx, q, "SELECT id, name FROM devices WHERE id IN ("+marks(len(args))+")", args...)
		if err != nil {
			return nil, err
		}
		for _, id := range part {
			n, ok := names[id]
			if !ok {
				return nil, ErrNotFound
			}
			out = append(out, n)
		}
	}
	return out, nil
}

// RunPowerAction says that an order's turn has come.
func (s *Store) RunPowerAction(ctx context.Context, tx *sql.Tx, id int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE power_actions SET state = 'running' WHERE id = ? AND finished_at IS NULL", id)
	return err
}

// turnsOff and turnsOn are the orders that leave a device off, and those that leave it on.
func turnsOff(action string) bool { return action == "shutdown" || action == "force_off" }
func turnsOn(action string) bool {
	return action == "on" || action == "restart" || action == "force_restart"
}

// SendPowerAction writes that an order goes out, before it does: a server that stops in the
// moment between leaves an order that may have been carried out, never one that was and is not
// known of. The device is off on purpose from now on, or no longer.
func (s *Store) SendPowerAction(ctx context.Context, tx *sql.Tx, a *model.PowerAction) error {
	now := model.Now()
	if a.SentAt == nil {
		a.SentAt = &now
	}
	if _, err := tx.ExecContext(ctx, "UPDATE power_actions SET sent_at = ?, source = ?, power_before = ? WHERE id = ?", a.SentAt, a.Source, a.PowerBefore, a.ID); err != nil {
		return err
	}
	// One outlet of a PDU switches what is plugged into it, and leaves the PDU on.
	if a.Via == model.ViaOutlet {
		return nil
	}
	switch {
	case turnsOff(a.Action):
		return setTurnedOff(ctx, tx, a.DeviceID, &now, a.Actor)
	case turnsOn(a.Action):
		return setTurnedOff(ctx, tx, a.DeviceID, nil, "")
	}
	return nil
}

func setTurnedOff(ctx context.Context, tx *sql.Tx, deviceID int64, at *model.Millis, by string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO device_now (device_id, turned_off_at, turned_off_by) VALUES (?, ?, ?)
		ON CONFLICT (device_id) DO UPDATE SET turned_off_at = excluded.turned_off_at, turned_off_by = excluded.turned_off_by`, deviceID, at, by)
	return err
}

// FinishPowerAction writes how an order ended (sent_at too: a BMC that said no took nothing), and finds the device's faults again: they depend
// on whether it is off on purpose.
func (s *Store) FinishPowerAction(ctx context.Context, tx *sql.Tx, a *model.PowerAction) error {
	now := model.Now()
	res, err := tx.ExecContext(ctx, `UPDATE power_actions SET state = ?, source = ?, power_before = ?, power_after = ?, error_class = ?, error_detail = ?, sent_at = ?, finished_at = ?
		WHERE id = ? AND finished_at IS NULL`, a.State, a.Source, a.PowerBefore, a.PowerAfter, a.ErrorClass, truncate(a.ErrorDetail, 2000), a.SentAt, now, a.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// The device was deleted meanwhile, and its orders with it.
		return nil
	}
	if turnsOff(a.Action) && a.State == "failed" {
		// The BMC said no: whatever turns the device off later is not this order.
		if err := setTurnedOff(ctx, tx, a.DeviceID, nil, ""); err != nil {
			return err
		}
	}
	return recheck(ctx, tx, a.DeviceID)
}

// notePower takes away that a device is off on purpose once its BMC says it is on. Only a run
// that began after the order counts, as one that was under way read the state before it; and
// after a shutdown that was not seen to work, only once that could no longer be what turns it
// off.
func notePower(ctx context.Context, tx *sql.Tx, runID, deviceID int64, obs *Observation, now model.Millis) error {
	if obs.Facts["bmc.power_state"] != "on" {
		return nil
	}
	_, err := tx.ExecContext(ctx, `UPDATE device_now SET turned_off_at = NULL, turned_off_by = '' WHERE device_id = ?
		AND turned_off_at < (SELECT started_at FROM runs WHERE id = ?)
		AND NOT EXISTS (SELECT 1 FROM power_actions WHERE device_id = ? AND action IN ('shutdown', 'force_off')
			AND (finished_at IS NULL OR state IN ('sent', 'interrupted') AND finished_at > ?))`, deviceID, runID, deviceID, now-lateOff)
	return err
}

// powerOrders is what orders from here mean for a device's faults: whether it is off on purpose,
// whether it is starting because of one, and whether its BMC is.
func powerOrders(ctx context.Context, q querier, deviceID int64) (off, starting, bmc bool, err error) {
	since := asOf(ctx) - startGrace
	err = q.QueryRowContext(ctx, "SELECT "+strings.ReplaceAll(powerOrdered, "{id}", strconv.FormatInt(deviceID, 10)), since, since).Scan(&off, &starting, &bmc)
	return off, starting, bmc, err
}

// powerOrdered is the SQL for what powerOrders tells of the device {id}.
const powerOrdered = `EXISTS (SELECT 1 FROM device_now WHERE device_id = {id} AND turned_off_at IS NOT NULL),
		EXISTS (SELECT 1 FROM power_actions WHERE device_id = {id} AND action IN ('on', 'restart', 'force_restart')
			AND (finished_at IS NULL AND sent_at IS NOT NULL OR state IN ('confirmed', 'sent') AND finished_at > ?)),
		EXISTS (SELECT 1 FROM power_actions WHERE device_id = {id} AND action = 'bmc_restart'
			AND (finished_at IS NULL AND sent_at IS NOT NULL OR state IN ('confirmed', 'sent') AND finished_at > ?))`

// Starting are the devices that are starting because of an order from here, as powerOrders has it.
func (s *Store) Starting(ctx context.Context) (map[int64]bool, error) {
	rows, err := s.Read().QueryContext(ctx, `SELECT DISTINCT device_id FROM power_actions WHERE action IN ('on', 'restart', 'force_restart')
		AND (finished_at IS NULL AND sent_at IS NOT NULL OR state IN ('confirmed', 'sent') AND finished_at > ?)`, model.Now()-startGrace)
	if err != nil {
		return nil, err
	}
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		out[id] = true
	}
	return out, closeRows(rows)
}

// PowerActionFilter selects orders.
type PowerActionFilter struct {
	DeviceID int64
	JobID    int64
	// Open keeps only those going on.
	Open   bool
	Limit  int
	Offset int
}

// ListPowerActions lists orders, the newest first, and how many there are in all.
func (s *Store) ListPowerActions(ctx context.Context, q querier, f PowerActionFilter) ([]model.PowerAction, int64, error) {
	var where []string
	var args []any
	add := func(cond string, v ...any) { where, args = append(where, cond), append(args, v...) }
	if f.DeviceID > 0 {
		add("device_id = ?", f.DeviceID)
	}
	if f.JobID > 0 {
		add("job_id = ?", f.JobID)
	}
	if f.Open {
		add("finished_at IS NULL")
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	// The newest first, but for one job: its devices stand as they were asked for.
	order := "id DESC"
	if f.JobID > 0 {
		order = "id"
	}
	var total int64
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM power_actions"+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	list, err := queryAll[model.PowerAction](ctx, q, selectFrom[model.PowerAction]("power_actions")+cond+" ORDER BY "+order+" LIMIT "+itoa(pageLimit(f.Limit, 100))+" OFFSET "+itoa(f.Offset), args...)
	if err != nil || len(list) == 0 {
		return list, total, err
	}
	ids := make([]any, len(list))
	for i, a := range list {
		ids[i] = a.DeviceID
	}
	names, err := namesBy(ctx, q, "SELECT id, name FROM devices WHERE id IN ("+marks(len(ids))+")", ids...)
	if err != nil {
		return nil, 0, err
	}
	for i := range list {
		list[i].DeviceName = names[list[i].DeviceID]
	}
	return list, total, nil
}

// JobPowerActions are all the orders of a job, for the job to carry out.
func (s *Store) JobPowerActions(ctx context.Context, q querier, jobID int64) ([]model.PowerAction, error) {
	return queryAll[model.PowerAction](ctx, q, selectFrom[model.PowerAction]("power_actions")+" WHERE job_id = ? ORDER BY id", jobID)
}

// interruptPowerActions ends the orders that were going on when the server stopped. None is sent
// again: whether the last one arrived is not known, and a second reset is another reset.
func interruptPowerActions(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `UPDATE power_actions SET state = 'interrupted', error_class = 'interrupted', error_detail = 'the server stopped before it was over; nothing was sent again', finished_at = ?
		WHERE finished_at IS NULL`, model.Now())
	if err != nil {
		return fmt.Errorf("ending interrupted orders: %w", err)
	}
	return nil
}
