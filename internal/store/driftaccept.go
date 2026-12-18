package store

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"strings"
	"unicode/utf8"
)

// ErrDriftGone is a field that no longer disagrees with what collection saw: a newer collection,
// or a change of the record made some other way, settled it after the page showed it. Nothing is
// taken then, so that what is stored is never a value the person did not see.
var ErrDriftGone = errors.New("the value no longer differs from what collection saw")

// driftItemOf is the kind and field of the disagreement each record field is about: the fields
// that can take what collection saw. A cable's or a neighbor's disagreement is about cables, not
// the device, so it is not among them.
var driftItemOf = map[string][2]string{
	"serial":       {"identity", "serial"},
	"manufacturer": {"identity", "manufacturer"},
	"model":        {"identity", "model"},
	"hostname":     {"hostname", "hostname"},
	"host_ip":      {"address", "host_ip"},
}

// AcceptDrift copies what collection saw into a device's record, for the fields named, if the
// device is still at version. The value copied is the one the disagreement shows, which is the
// one the person looked at; a field that no longer disagrees is ErrDriftGone. The write is the
// device's ordinary update, so everything that holds for an edit holds here: a host address
// taken by someone who is not an admin waits for an admin to confirm it, the same as one typed
// in the form, and the disagreement is worked out again after it.
func (s *Store) AcceptDrift(ctx context.Context, tx *sql.Tx, id, version int64, fields []string) error {
	d, err := s.GetDevice(ctx, tx, id)
	if err != nil {
		return err
	}
	// The version first: a device someone changed since is shown to the person again, whatever
	// its disagreements are now.
	if d.Version != version {
		return &VersionError{Current: d}
	}
	seen := map[[2]string]string{}
	rows, err := tx.QueryContext(ctx, "SELECT kind, field, observed FROM drift_items WHERE device_id = ?", id)
	if err != nil {
		return err
	}
	for rows.Next() {
		var k, f, o string
		if err := rows.Scan(&k, &f, &o); err != nil {
			rows.Close()
			return err
		}
		seen[[2]string{k, f}] = o
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	in := d.DeviceInput
	for _, f := range fields {
		item, ok := driftItemOf[f]
		if !ok {
			return &FieldError{Code: "invalid", Field: "fields", Detail: f + " is not a field that can take what collection saw"}
		}
		v, ok := seen[item]
		if !ok {
			return ErrDriftGone
		}
		// The schema's limit on the record's text fields: an import or an edit could not store
		// a longer one either.
		if f != "host_ip" && utf8.RuneCountInString(v) > 255 {
			return &FieldError{Code: "invalid", Field: f, Detail: "what collection saw is longer than a record holds (255 characters)"}
		}
		switch f {
		case "serial":
			in.RecordedSerial = v
		case "manufacturer":
			in.RecordedManufacturer = v
		case "model":
			in.RecordedModel = v
		case "hostname":
			in.RecordedHostname = v
		case "host_ip":
			// The disagreement lists every address the system has. With one, it is the address;
			// with several, which one dcimsum should reach is the person's choice, made in the
			// device form.
			if strings.Contains(v, ",") {
				return &FieldError{Code: "invalid", Field: "host_ip", Detail: "the system has several addresses; choose one in the device's form"}
			}
			a := strings.TrimSpace(v)
			if i := strings.IndexByte(a, '/'); i >= 0 {
				a = a[:i]
			}
			if net.ParseIP(a) == nil {
				return &FieldError{Code: "invalid", Field: "host_ip", Detail: "what collection saw is not an address: " + v}
			}
			in.HostIP = &a
		}
	}
	// Taking values moves nothing in a rack, so an overlap that is there already does not stop it.
	return s.UpdateDevice(ctx, tx, id, version, &in, true)
}
