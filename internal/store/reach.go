package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Writer is who a write to the devices is made for. It decides one thing: whether a change to
// how a device is reached is confirmed. Collection sends credentials, passwords included, to
// the addresses a device names, so an address that someone who is not an admin chose gets
// nothing until an admin confirms it; otherwise an operator could point a device at a machine
// of their own and read an admin's password off the wire.
type Writer struct {
	// Name is who made the change, as the audit log names them; a device that waits for a
	// confirmation shows it.
	Name string
	// Admin says that the change is confirmed as it is made: an admin's, or one dcimsum makes
	// by itself.
	Admin bool
}

// writerKey keys the Writer in a context.
type writerKey struct{}

// WithWriter is ctx for writes made for w. The device writes read it from there, so that every
// way of writing a device (the API, an import, a spreadsheet) passes it on without each having
// to remember to.
func WithWriter(ctx context.Context, w Writer) context.Context {
	return context.WithValue(ctx, writerKey{}, w)
}

// AsSystem is ctx for a write dcimsum makes by itself, named name: the example data, a command
// run on the data folder. Such a write is confirmed.
func AsSystem(ctx context.Context, name string) context.Context {
	return WithWriter(ctx, Writer{Name: name, Admin: true})
}

// writerOf is the Writer of ctx. A context without one is a write nobody said the source of,
// and its change to how a device is reached is not confirmed: there is no fallback to trust.
func writerOf(ctx context.Context) (Writer, bool) {
	w, ok := ctx.Value(writerKey{}).(Writer)
	return w, ok
}

// reach is how a device is reached: the fields whose change has to be confirmed.
type reach struct {
	host     string
	port     int64
	path     int64
	bmc      string
	protocol string
	tls      string
	bmcPath  int64
}

// reachOf is the reach of a device's fields. A missing address and an empty one are the same:
// both reach nothing.
func reachOf(in *model.DeviceInput) reach {
	r := reach{port: in.SSHPort, protocol: in.BMCProtocol, tls: in.BMCTLS}
	if in.HostIP != nil {
		r.host = strings.TrimSpace(*in.HostIP)
	}
	if in.BMCAddress != nil {
		r.bmc = strings.TrimSpace(*in.BMCAddress)
	}
	if in.AccessPathID != nil {
		r.path = *in.AccessPathID
	}
	if in.BMCAccessPathID != nil {
		r.bmcPath = *in.BMCAccessPathID
	}
	return r
}

// any tells whether there is an address to reach at all.
func (r reach) any() bool { return r.host != "" || r.bmc != "" }

// storedReach is the reach of the device as it is stored; nil when there is no such device
// (the write that follows then says so).
func storedReach(ctx context.Context, tx *sql.Tx, id int64) (*reach, error) {
	var in model.DeviceInput
	err := tx.QueryRowContext(ctx, `SELECT host_ip, ssh_port, access_path_id, bmc_address, bmc_protocol, bmc_tls, bmc_access_path_id
		FROM devices WHERE id = ?`, id).Scan(&in.HostIP, &in.SSHPort, &in.AccessPathID, &in.BMCAddress, &in.BMCProtocol, &in.BMCTLS, &in.BMCAccessPathID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r := reachOf(&in)
	return &r, nil
}

// noteReach marks or clears a device's mark after a write. before is the reach before the write,
// nil for a new device. Only a change of the reach does anything: an admin's change is the
// admin choosing it, and clears the mark; anyone else's marks the device with their name. A
// device left with no address has nothing to send to and keeps the mark it had.
func noteReach(ctx context.Context, tx *sql.Tx, id int64, before *reach, after reach) error {
	changed := after.any()
	if before != nil {
		changed = *before != after
	}
	if !changed {
		return nil
	}
	w, ok := writerOf(ctx)
	if ok && w.Admin {
		_, err := tx.ExecContext(ctx, "UPDATE devices SET reach_unconfirmed = 0, reach_changed_by = '' WHERE id = ?", id)
		return err
	}
	if !after.any() {
		return nil
	}
	_, err := tx.ExecContext(ctx, "UPDATE devices SET reach_unconfirmed = 1, reach_changed_by = ? WHERE id = ?", w.Name, id)
	return err
}

// ErrNotAdmin is a confirmation of how a device is reached asked for by someone who is not an
// admin. The API lets only admins ask; this is the same rule kept where the mark is written.
var ErrNotAdmin = errors.New("only an admin confirms how a device is reached")

// ConfirmReach clears a device's mark, if the device is still at version: an admin confirms the
// address they looked at, and a change made since is not confirmed by it. The version counts up,
// as the device a page holds is no longer the one stored.
func (s *Store) ConfirmReach(ctx context.Context, tx *sql.Tx, id, version int64) error {
	if w, ok := writerOf(ctx); !ok || !w.Admin {
		return ErrNotAdmin
	}
	res, err := tx.ExecContext(ctx, `UPDATE devices SET reach_unconfirmed = 0, reach_changed_by = '', version = version + 1, updated_at = ?
		WHERE id = ? AND version = ?`, model.Now(), id, version)
	if err != nil {
		return err
	}
	return checkOne(res, func() (any, error) { return s.GetDevice(ctx, tx, id) })
}
