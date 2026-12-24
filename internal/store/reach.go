package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Writer is who a write to the devices is made for. It decides one thing: whether a change to
// how a device is reached, or to which credential it gets, is confirmed. Collection sends
// credentials, passwords included, to the addresses a device names, so an address that someone
// who is not an admin chose gets nothing until an admin confirms it; otherwise an operator could
// point a device at a machine of their own and read an admin's password off the wire. The
// credential rules pick by fields an operator may change (tags, role, room, name), so a write
// of those that gives a device another credential waits the same way: otherwise an operator
// could have the strongest password sent to a confirmed device that is a machine of their own.
type Writer struct {
	// Name is who made the change, as the audit log names them; a device that waits for a
	// confirmation shows it.
	Name string
	// UserID is the user, 0 for dcimsum itself and for a step of a work order: the units a user reserved
	// take that user's devices (reservations.go).
	UserID int64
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
	// bmcSSH is 0 for the usual port. The BMC's account goes to it as it does to the others.
	bmcSSH int64
	// snmp is where SNMP goes: empty with it off, snmpAtHost when it goes to host.
	snmp string
}

// snmpAtHost stands for the host's address in reach.snmp. No address has a space in it.
const snmpAtHost = "host address"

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
	if in.BMCSSHPort != nil {
		r.bmcSSH = *in.BMCSSHPort
	}
	if in.SNMPEnabled {
		r.snmp = snmpAtHost
		if in.SNMPAddress != nil && strings.TrimSpace(*in.SNMPAddress) != "" {
			r.snmp = strings.TrimSpace(*in.SNMPAddress)
		}
	}
	return r
}

// any tells whether there is an address to reach at all.
func (r reach) any() bool {
	return r.host != "" || r.bmc != "" || r.snmp != "" && r.snmp != snmpAtHost
}

// storedReach is the reach of the device as it is stored; nil when there is no such device
// (the write that follows then says so).
func storedReach(ctx context.Context, tx *sql.Tx, id int64) (*reach, error) {
	var in model.DeviceInput
	err := tx.QueryRowContext(ctx, `SELECT host_ip, ssh_port, access_path_id, bmc_address, bmc_protocol, bmc_tls, bmc_access_path_id, bmc_ssh_port, snmp_enabled, snmp_address
		FROM devices WHERE id = ?`, id).Scan(&in.HostIP, &in.SSHPort, &in.AccessPathID, &in.BMCAddress, &in.BMCProtocol, &in.BMCTLS, &in.BMCAccessPathID, &in.BMCSSHPort, &in.SNMPEnabled, &in.SNMPAddress)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r := reachOf(&in)
	return &r, nil
}

// keeps tells whether r still has one of the addresses in before: one this write did not choose.
func (r reach) keeps(before reach) bool {
	return r.host != "" && r.host == before.host || r.bmc != "" && r.bmc == before.bmc ||
		r.snmp != "" && r.snmp != snmpAtHost && r.snmp == before.snmp
}

// noteReach marks or clears a device's mark after a write. before is the reach before the write,
// nil for a new device. Only a change of the reach does anything. Anyone's but an admin's marks
// the device with their name. An admin's is the admin choosing where the device is, and clears
// the mark, but only when it chose every address: an admin who turned SNMP on for a hundred
// devices at once, or filled in their BMCs from a sheet, has not looked at the host address
// someone else gave one of them, and that one still waits. A device left with no address has
// nothing to send to and keeps the mark it had.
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
		if before != nil && after.keeps(*before) {
			return nil
		}
		_, err := tx.ExecContext(ctx, "UPDATE devices SET reach_unconfirmed = 0, reach_changed_by = '' WHERE id = ?", id)
		return err
	}
	if !after.any() {
		return nil
	}
	_, err := tx.ExecContext(ctx, "UPDATE devices SET reach_unconfirmed = 1, reach_changed_by = ? WHERE id = ?", w.Name, id)
	return err
}

// confirms tells whether ctx's writes are confirmed as they are made: an admin's, or dcimsum's.
func confirms(ctx context.Context) bool {
	w, ok := writerOf(ctx)
	return ok && w.Admin
}

// credentialsOf is the credential a device gets for each purpose, by id. A write is judged on
// it alone: which secret would go to the device, not which rule gave it.
func (s *Store) credentialsOf(ctx context.Context, q querier, id int64) (map[string]int64, error) {
	resolved, err := s.ResolveCredentials(ctx, q, id)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(resolved))
	for purpose, c := range resolved {
		out[purpose] = c.CredentialID
	}
	return out, nil
}

// noteCredentials marks a device after a write that someone who is not an admin made, when the
// write gave it a credential for a purpose that it did not get before. before is what
// credentialsOf said before the write. A purpose left with no credential sends nothing and is
// not counted. It tells whether the device was marked.
func (s *Store) noteCredentials(ctx context.Context, tx *sql.Tx, id int64, before map[string]int64) (bool, error) {
	after, err := s.credentialsOf(ctx, tx, id)
	if err != nil {
		return false, err
	}
	for purpose, cred := range after {
		// Ids start at 1, so a purpose that had none (0) and now has one differs too.
		if before[purpose] != cred {
			who, _ := writerOf(ctx)
			_, err := tx.ExecContext(ctx, "UPDATE devices SET reach_unconfirmed = 1, reach_changed_by = ? WHERE id = ?", who.Name, id)
			return true, err
		}
	}
	return false, nil
}

// rackCredentials is credentialsOf for each device in a rack that has an address: the devices
// a move of the rack to another room could give another credential. Those without an address
// have nothing it could be sent to.
func (s *Store) rackCredentials(ctx context.Context, tx *sql.Tx, rack int64) (map[int64]map[string]int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM devices WHERE rack_id = ?
		AND (trim(coalesce(host_ip, '')) <> '' OR trim(coalesce(bmc_address, '')) <> '' OR snmp_enabled = 1 AND trim(coalesce(snmp_address, '')) <> '')`, rack)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	out := make(map[int64]map[string]int64, len(ids))
	for _, id := range ids {
		if out[id], err = s.credentialsOf(ctx, tx, id); err != nil {
			return nil, err
		}
	}
	return out, nil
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
	return checkOne(res, func() (any, error) { return s.GetDevice(ctx, seen{tx}, id) })
}
