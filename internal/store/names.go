package store

import (
	"context"
	"errors"
	"strings"
)

// Lookups by name, for imports: a file names a rack by its site, room and name, not by an id
// that only means something in the installation it came from.

// ErrAmbiguous is a name that matches more than one thing.
var ErrAmbiguous = errors.New("more than one matches")

// idBy runs a query that should find at most one id.
func idBy(ctx context.Context, q querier, query string, args ...any) (int64, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	if err := closeRows(rows); err != nil {
		return 0, err
	}
	switch len(ids) {
	case 0:
		return 0, ErrNotFound
	case 1:
		return ids[0], nil
	}
	return 0, ErrAmbiguous
}

// GatewayIDByName finds a gateway.
func (s *Store) GatewayIDByName(ctx context.Context, q querier, name string) (int64, error) {
	return idBy(ctx, q, "SELECT id FROM gateways WHERE name = ?", name)
}

// SiteIDByName finds a site.
func (s *Store) SiteIDByName(ctx context.Context, q querier, name string) (int64, error) {
	return idBy(ctx, q, "SELECT id FROM sites WHERE name = ?", name)
}

// RoomIDByName finds a room by its name and, when given, its site's. Without a site the room's
// name has to be the only one of that name.
func (s *Store) RoomIDByName(ctx context.Context, q querier, site, room string) (int64, error) {
	if site == "" {
		return idBy(ctx, q, "SELECT id FROM rooms WHERE name = ?", room)
	}
	return idBy(ctx, q, `SELECT r.id FROM rooms r JOIN sites s ON s.id = r.site_id
		WHERE s.name = ? AND r.name = ?`, site, room)
}

// RackIDByName finds a rack by its name and whatever of its room and site is given; what is
// left out has to be needed by no other rack of that name.
func (s *Store) RackIDByName(ctx context.Context, q querier, site, room, rack string) (int64, error) {
	query := []string{"SELECT k.id FROM racks k JOIN rooms r ON r.id = k.room_id JOIN sites s ON s.id = r.site_id WHERE k.name = ?"}
	args := []any{rack}
	if room != "" {
		query, args = append(query, "r.name = ?"), append(args, room)
	}
	if site != "" {
		query, args = append(query, "s.name = ?"), append(args, site)
	}
	return idBy(ctx, q, strings.Join(query, " AND "), args...)
}

// RoleIDByName finds a device role.
func (s *Store) RoleIDByName(ctx context.Context, q querier, name string) (int64, error) {
	return idBy(ctx, q, "SELECT id FROM device_roles WHERE name = ?", name)
}

// CredentialIDByName finds a credential.
func (s *Store) CredentialIDByName(ctx context.Context, q querier, name string) (int64, error) {
	return idBy(ctx, q, "SELECT id FROM credentials WHERE name = ?", name)
}

// SecretStoreIDByName finds a secret store.
func (s *Store) SecretStoreIDByName(ctx context.Context, q querier, name string) (int64, error) {
	return idBy(ctx, q, "SELECT id FROM secret_stores WHERE name = ?", name)
}

// AccessPathIDByName finds an access path.
func (s *Store) AccessPathIDByName(ctx context.Context, q querier, name string) (int64, error) {
	return idBy(ctx, q, "SELECT id FROM access_paths WHERE name = ?", name)
}

// PrefixIDByCIDR finds a network.
func (s *Store) PrefixIDByCIDR(ctx context.Context, q querier, cidr string) (int64, error) {
	// By the form it is stored in, whatever form it is written in.
	return idBy(ctx, q, "SELECT id FROM prefixes WHERE cidr = ?", CanonicalCIDR(cidr))
}

// ReservationIDByAddress finds a reservation.
func (s *Store) ReservationIDByAddress(ctx context.Context, q querier, address string) (int64, error) {
	// By the form it is stored in, whatever form it is written in.
	return idBy(ctx, q, "SELECT id FROM ip_reservations WHERE address = ?", CanonicalAddress(address))
}

// CableIDByEnd finds the cable plugged into a device's port.
func (s *Store) CableIDByEnd(ctx context.Context, q querier, deviceID int64, port string) (int64, error) {
	return idBy(ctx, q, "SELECT cable_id FROM cable_ends WHERE device_id = ? AND port = ?", deviceID, port)
}

// DeviceCredentialNames is, for every device that has credentials of its own, the name of each
// by purpose (ssh, bmc, snmp).
func (s *Store) DeviceCredentialNames(ctx context.Context, q querier) (map[int64]map[string]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT c.device_id, c.purpose, k.name FROM device_credentials c
		JOIN credentials k ON k.id = c.credential_id ORDER BY c.device_id`)
	if err != nil {
		return nil, err
	}
	out := map[int64]map[string]string{}
	for rows.Next() {
		var id int64
		var purpose, name string
		if err := rows.Scan(&id, &purpose, &name); err != nil {
			rows.Close()
			return nil, err
		}
		if out[id] == nil {
			out[id] = map[string]string{}
		}
		out[id][purpose] = name
	}
	return out, closeRows(rows)
}

// DeviceCredentialNamesOf is one device's own credentials by purpose.
func (s *Store) DeviceCredentialNamesOf(ctx context.Context, q querier, deviceID int64) (map[string]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT c.purpose, k.name FROM device_credentials c
		JOIN credentials k ON k.id = c.credential_id WHERE c.device_id = ?`, deviceID)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for rows.Next() {
		var purpose, name string
		if err := rows.Scan(&purpose, &name); err != nil {
			rows.Close()
			return nil, err
		}
		out[purpose] = name
	}
	return out, closeRows(rows)
}
