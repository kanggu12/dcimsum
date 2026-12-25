package store

import (
	"context"
	"database/sql"
	"net"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The SSH host keys and certificates are kept by the way that a machine is reached on, as one private address behind two
// jump hosts, or two gateways, is two machines. So a machine that is given another way is one that was never seen there,
// and the first key that is shown there would be trusted and given the password: by whoever stands on that way. It is
// held against what it was trusted with on the way before, which is put down for the new one as the way is changed. The
// same key then goes on without a word, and another one is a key that changed, for an admin to look at. A machine that was
// never read has none, and is trusted at first sight.

// via is a way: a gateway, 0 for none, and the jump hosts after it as host:port.
type via struct {
	gateway int64
	hosts   []string
}

// chain names the way as far as its host n (model.Chain).
func (v via) chain(n int) string { return model.Chain(v.gateway, v.hosts[:n:n]) }

func (v via) whole() string { return v.chain(len(v.hosts)) }

// viaOf is the way of an access path, nothing for 0.
func viaOf(ctx context.Context, q querier, path int64) (via, error) {
	var v via
	if path == 0 {
		return v, nil
	}
	var gateway sql.NullInt64
	if err := q.QueryRowContext(ctx, "SELECT gateway_id FROM access_paths WHERE id = ?", path).Scan(&gateway); err != nil {
		return v, err
	}
	v.gateway = gateway.Int64
	rows, err := q.QueryContext(ctx, "SELECT host, port FROM access_path_hops WHERE path_id = ? ORDER BY seq", path)
	if err != nil {
		return v, err
	}
	for rows.Next() {
		var host string
		var port int64
		if err := rows.Scan(&host, &port); err != nil {
			rows.Close()
			return v, err
		}
		v.hosts = append(v.hosts, net.JoinHostPort(host, itoa(int(port))))
	}
	return v, closeRows(rows)
}

// spot is where a machine is on a way. port is for the SSH of a host and is another one now, 0 for all ports as they are.
type spot struct {
	via, address string
	port         int64
}

// carry puts down for one place what is trusted at another. What is trusted there already stays.
func (s *Store) carry(ctx context.Context, tx *sql.Tx, from, to spot) error {
	if from.address == "" || to.address == "" || from.via == to.via {
		return nil
	}
	keys, err := queryAll[model.HostKey](ctx, tx, selectFrom[model.HostKey]("host_keys")+" WHERE via = ? AND address = ?", from.via, from.address)
	if err != nil {
		return err
	}
	there, err := queryAll[model.HostKey](ctx, tx, selectFrom[model.HostKey]("host_keys")+" WHERE via = ? AND address = ?", to.via, to.address)
	if err != nil {
		return err
	}
	has := map[int64]bool{}
	for _, k := range there {
		has[k.Port] = true
	}
	for _, k := range keys {
		port := k.Port
		if from.port != 0 && port == from.port {
			port = to.port
		}
		if has[port] {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO host_keys (via, address, port, key_type, fingerprint, public_key, first_seen_at, last_seen_at, state)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'trusted') ON CONFLICT (via, address, port, key_type) DO NOTHING`, to.via, to.address, port, k.KeyType, k.Fingerprint, k.PublicKey, k.FirstSeenAt, k.LastSeenAt); err != nil {
			return err
		}
	}
	pins, err := queryAll[model.TLSPin](ctx, tx, selectFrom[model.TLSPin]("tls_pins")+" WHERE via = ? AND address = ?", from.via, from.address)
	if err != nil {
		return err
	}
	for _, p := range pins {
		if _, err := tx.ExecContext(ctx, `INSERT INTO tls_pins (via, address, port, fingerprint, subject, first_seen_at, last_seen_at, state)
			VALUES (?, ?, ?, ?, ?, ?, ?, 'trusted') ON CONFLICT (via, address, port) DO NOTHING`, to.via, to.address, p.Port, p.Fingerprint, p.Subject, p.FirstSeenAt, p.LastSeenAt); err != nil {
			return err
		}
	}
	return nil
}

// carryHosts does so for the jump hosts that both ways have: they are asked for a password too.
func (s *Store) carryHosts(ctx context.Context, tx *sql.Tx, from, to via) error {
	for j, h := range to.hosts {
		for i, was := range from.hosts {
			if was != h {
				continue
			}
			host, _, err := net.SplitHostPort(h)
			if err != nil {
				return err
			}
			if err := s.carry(ctx, tx, spot{via: from.chain(i), address: host}, spot{via: to.chain(j), address: host}); err != nil {
				return err
			}
		}
	}
	return nil
}

// carryDevice is for a device whose way or address was changed. An address that is another one on the same way is not held
// against anything, as before: there it is known what stands at it.
func (s *Store) carryDevice(ctx context.Context, tx *sql.Tx, before, after reach) error {
	for _, side := range []struct {
		was, is  int64
		from, to spot
	}{
		{before.path, after.path, spot{address: before.host, port: before.port}, spot{address: after.host, port: after.port}},
		{before.bmcPath, after.bmcPath, spot{address: bmcHost(before.bmc)}, spot{address: bmcHost(after.bmc)}},
	} {
		if side.was == side.is || side.from.address == "" {
			continue
		}
		was, err := viaOf(ctx, tx, side.was)
		if err != nil {
			return err
		}
		is, err := viaOf(ctx, tx, side.is)
		if err != nil {
			return err
		}
		side.from.via, side.to.via = was.whole(), is.whole()
		if err := s.carry(ctx, tx, side.from, side.to); err != nil {
			return err
		}
		if err := s.carryHosts(ctx, tx, was, is); err != nil {
			return err
		}
	}
	return nil
}

// carryPath is for an access path that was changed, with the devices that are reached on it.
func (s *Store) carryPath(ctx context.Context, tx *sql.Tx, path int64, was via) error {
	is, err := viaOf(ctx, tx, path)
	if err != nil {
		return err
	}
	if was.whole() == is.whole() {
		return nil
	}
	if err := s.carryHosts(ctx, tx, was, is); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT coalesce(host_ip, '') FROM devices WHERE access_path_id = ? UNION SELECT coalesce(bmc_address, '') FROM devices WHERE bmc_access_path_id = ?`, path, path)
	if err != nil {
		return err
	}
	var hosts []string
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			rows.Close()
			return err
		}
		hosts = append(hosts, bmcHost(strings.TrimSpace(h)))
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	slices.Sort(hosts)
	hosts = slices.DeleteFunc(slices.Compact(hosts), func(h string) bool { return h == "" })
	return s.carryAll(ctx, tx, was.whole(), is.whole(), hosts)
}

// carryAtOnce is how many addresses are carried in one statement.
const carryAtOnce = 500

// carryAll is carry for many addresses, each with all its ports as they are: some thousand devices may be reached on one
// path, and nobody else writes meanwhile.
func (s *Store) carryAll(ctx context.Context, tx *sql.Tx, from, to string, hosts []string) error {
	for some := range slices.Chunk(hosts, carryAtOnce) {
		args := []any{to, from, to}
		for _, h := range some {
			args = append(args, h)
		}
		in := "(?" + strings.Repeat(", ?", len(some)-1) + ")"
		// A key of any kind that is trusted there already stays the one of its port.
		if _, err := tx.ExecContext(ctx, `INSERT INTO host_keys (via, address, port, key_type, fingerprint, public_key, first_seen_at, last_seen_at, state)
			SELECT ?, k.address, k.port, k.key_type, k.fingerprint, k.public_key, k.first_seen_at, k.last_seen_at, 'trusted' FROM host_keys k
			WHERE k.via = ? AND NOT EXISTS (SELECT 1 FROM host_keys h WHERE h.via = ? AND h.address = k.address AND h.port = k.port) AND k.address IN `+in, args...); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO tls_pins (via, address, port, fingerprint, subject, first_seen_at, last_seen_at, state)
			SELECT ?, p.address, p.port, p.fingerprint, p.subject, p.first_seen_at, p.last_seen_at, 'trusted' FROM tls_pins p
			WHERE p.via = ? AND NOT EXISTS (SELECT 1 FROM tls_pins t WHERE t.via = ? AND t.address = p.address AND t.port = p.port) AND p.address IN `+in, args...); err != nil {
			return err
		}
	}
	return nil
}
