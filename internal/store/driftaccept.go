package store

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"sort"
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

// AcceptDrift copies what collection saw into a device's record, if the device is still at
// version. seen holds each field taken with the value the person looked at: a field that no
// longer disagrees, or whose disagreement now shows another value, is ErrDriftGone. Collection
// does not move the device's version, so the version alone would let a newer collection's value
// in, one nobody saw; with an admin taking a host address, an address nobody saw would be
// confirmed for the admin's credentials. The write is the device's ordinary update, so
// everything that holds for an edit holds here: a host address taken by someone who is not an
// admin waits for an admin to confirm it, the same as one typed in the form, and the
// disagreement is worked out again after it.
func (s *Store) AcceptDrift(ctx context.Context, tx *sql.Tx, id, version int64, seen map[string]string) error {
	d, err := s.GetDevice(ctx, tx, id)
	if err != nil {
		return err
	}
	// The version first: a device someone changed since is shown to the person again, whatever
	// its disagreements are now.
	if d.Version != version {
		now, err := s.GetDevice(ctx, Seen(tx), id)
		if err != nil {
			return err
		}
		return &VersionError{Current: now}
	}
	now := map[[2]string]string{}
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
		now[[2]string{k, f}] = o
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	in := d.DeviceInput
	// In a fixed order, so that of two refusals the same one is said each time.
	fields := make([]string, 0, len(seen))
	for f := range seen {
		fields = append(fields, f)
	}
	sort.Strings(fields)
	for _, f := range fields {
		item, ok := driftItemOf[f]
		if !ok {
			return &FieldError{Code: "invalid", Field: f, Detail: "The field " + f + " cannot take what collection saw."}
		}
		v, ok := now[item]
		if !ok || v != seen[f] {
			return ErrDriftGone
		}
		// The schema's limit on the record's text fields: an import or an edit could not store
		// a longer one either.
		if f != "host_ip" && utf8.RuneCountInString(v) > 255 {
			return &FieldError{Code: "invalid", Field: f, Detail: "What collection saw is longer than a record holds (255 characters)."}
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
				return &FieldError{Code: "invalid", Field: "host_ip", Detail: "The system has several addresses; choose one in the device's form."}
			}
			a := strings.TrimSpace(v)
			if i := strings.IndexByte(a, '/'); i >= 0 {
				a = a[:i]
			}
			if net.ParseIP(a) == nil {
				return &FieldError{Code: "invalid", Field: "host_ip", Detail: "What collection saw is not an address: " + v}
			}
			in.HostIP = &a
		}
	}
	// Taking values moves nothing in a rack, so an overlap that is there already does not stop it.
	return s.UpdateDevice(ctx, tx, id, version, &in, true)
}
