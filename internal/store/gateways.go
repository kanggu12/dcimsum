package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Gateways: programs in other networks that connect to dcimsum, and through which it reaches the devices there. What a
// gateway is an admin writes; how it is writes the server that leads, which has the connection.

var gatewayQuery = selectFrom[model.Gateway]("gateways")

// ListGateways lists the gateways by name.
func (s *Store) ListGateways(ctx context.Context, q querier) ([]model.Gateway, error) {
	out, err := queryAll[model.Gateway](ctx, q, gatewayQuery+" ORDER BY name")
	if err != nil {
		return nil, err
	}
	return out, fillGateways(ctx, q, out)
}

// GetGateway is one gateway.
func (s *Store) GetGateway(ctx context.Context, q querier, id int64) (*model.Gateway, error) {
	v, err := queryOne[model.Gateway](ctx, q, gatewayQuery+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	one := []model.Gateway{*v}
	err = fillGateways(ctx, q, one)
	return &one[0], err
}

// fillGateways adds what follows from the rows, and how much goes through each.
func fillGateways(ctx context.Context, q querier, list []model.Gateway) error {
	paths, err := countBy(ctx, q, "SELECT gateway_id, count(*) FROM access_paths WHERE gateway_id IS NOT NULL GROUP BY gateway_id")
	if err != nil {
		return err
	}
	// A device whose system and whose BMC are behind it is one device.
	devices, err := countBy(ctx, q, `SELECT p.gateway_id, count(DISTINCT d.id) FROM access_paths p JOIN devices d ON d.access_path_id = p.id OR d.bmc_access_path_id = p.id
		WHERE p.gateway_id IS NOT NULL GROUP BY p.gateway_id`)
	if err != nil {
		return err
	}
	for i := range list {
		g := &list[i]
		// Each token has the time it was made at, which those who see less are told as well: the token itself they are not.
		g.HasToken, g.Linked = g.TokenAt != nil, g.LinkedAt != nil
		g.Paths, g.Devices = paths[g.ID], devices[g.ID]
		if !g.Linked {
			g.ReadsNot = model.GatewayNotLinked
		}
		g.ReadsThere = g.ReadsNot == ""
		if g.Networks == nil {
			g.Networks = model.Tags{}
		}
		if g.Programs == nil {
			g.Programs = model.GatewayPrograms{}
		}
		if g.Addresses == nil {
			g.Addresses = model.GatewayAddresses{}
		}
	}
	return nil
}

// CreateGateway adds a gateway. Nothing connects as it before it has a token.
func (s *Store) CreateGateway(ctx context.Context, tx *sql.Tx, in *model.GatewayInput) (int64, error) {
	return insertRow(ctx, tx, "gateways", in)
}

// UpdateGateway replaces what an admin wrote of a gateway if it is still at version.
func (s *Store) UpdateGateway(ctx context.Context, tx *sql.Tx, id, version int64, in *model.GatewayInput) error {
	return updateRow(ctx, tx, "gateways", id, version, in, func() (any, error) { return s.GetGateway(ctx, seen{tx}, id) })
}

// DeleteGateway deletes a gateway that nothing is reached through, with the paths that begin at it and lead nowhere else,
// as the one that is made with it. It gives those paths, for the audit log.
func (s *Store) DeleteGateway(ctx context.Context, tx *sql.Tx, id, version int64) ([]model.AccessPath, error) {
	const bare = "NOT EXISTS (SELECT 1 FROM access_path_hops h WHERE h.path_id = p.id) AND NOT EXISTS (SELECT 1 FROM devices d WHERE d.access_path_id = p.id OR d.bmc_access_path_id = p.id)"
	blockers, err := refs(ctx, tx, "access_path", "SELECT p.id, p.name FROM access_paths p WHERE p.gateway_id = ? AND NOT ("+bare+") ORDER BY p.name", id)
	if err != nil {
		return nil, err
	}
	if len(blockers) > 0 {
		return nil, &InUseError{Detail: "access paths that are used, or go on to other hosts, still begin at this gateway", Blockers: blockers}
	}
	paths, err := s.ListAccessPaths(ctx, tx)
	if err != nil {
		return nil, err
	}
	paths = slices.DeleteFunc(paths, func(p model.AccessPath) bool { return p.GatewayID == nil || *p.GatewayID != id })
	for _, p := range paths {
		if err := s.DeleteAccessPath(ctx, tx, p.ID, p.Version); err != nil {
			return nil, err
		}
	}
	return paths, deleteRow(ctx, tx, "gateways", id, version, func() (any, error) { return s.GetGateway(ctx, seen{tx}, id) })
}

// SetGatewayToken gives a gateway another token, by its prefix and the hash of the rest. The one before is good for
// nothing from then on.
func (s *Store) SetGatewayToken(ctx context.Context, tx *sql.Tx, id int64, prefix, hash string) error {
	res, err := tx.ExecContext(ctx, "UPDATE gateways SET token_prefix = ?, token_hash = ?, token_at = ?, addresses = '[]', new_from_at = NULL, version = version + 1, updated_at = ? WHERE id = ?", prefix, hash, model.Now(), model.Now(), id)
	if err != nil {
		return mapError(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// GatewayByToken is the gateway that a token's prefix is of, with the hash that the rest of the token is held against.
func (s *Store) GatewayByToken(ctx context.Context, q querier, prefix string) (id int64, hash string, err error) {
	err = q.QueryRowContext(ctx, "SELECT id, token_hash FROM gateways WHERE token_prefix = ?", prefix).Scan(&id, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", ErrNotFound
	}
	return id, hash, err
}

// GatewayHashes are the hashes of the tokens of all gateways, by id: a connection made with another one is ended.
func (s *Store) GatewayHashes(ctx context.Context, q querier) (map[int64]string, error) {
	return namesBy(ctx, q, "SELECT id, token_hash FROM gateways")
}

// GatewayState is how a gateway is, as the server that has its connection writes it.
type GatewayState struct {
	LinkedAt *model.Millis `db:"linked_at"`
	SeenAt   *model.Millis `db:"seen_at"`
	LostAt   *model.Millis `db:"lost_at"`
	LostWhy  string        `db:"lost_why"`
	Address  string        `db:"address"`
	Host     string        `db:"host"`
	Program  string        `db:"program"`
	Networks model.Tags    `db:"networks"`
	// Programs are all of them that are connected.
	Programs    model.GatewayPrograms `db:"programs"`
	Links       int64                 `db:"links"`
	Connections int64                 `db:"connections"`
	ReadsNot    string                `db:"reads_not"`
	Waiting     int64                 `db:"waiting"`
	WaitingFrom *model.Millis         `db:"waiting_from"`
	HandedOver  int64                 `db:"handed_over"`
	HandedAt    *model.Millis         `db:"handed_at"`
}

// GatewayStateOf reads it.
func (s *Store) GatewayStateOf(ctx context.Context, q querier, id int64) (*GatewayState, error) {
	return queryOne[GatewayState](ctx, q, selectFrom[GatewayState]("gateways")+" WHERE id = ?", id)
}

// NoteGateway stores how a gateway is. Its version stays: whoever has it open to change it is not held up.
func (s *Store) NoteGateway(ctx context.Context, tx *sql.Tx, id int64, v *GatewayState) error {
	cols, args := values(v)
	set := ""
	for i, c := range cols {
		if i > 0 {
			set += ", "
		}
		set += c.name + " = ?"
	}
	_, err := tx.ExecContext(ctx, "UPDATE gateways SET "+set+" WHERE id = ?", append(args, id)...)
	return err
}

// addressesKept is how many of the addresses that a gateway connected from are kept.
const addressesKept = 20

// NoteGatewayFrom notes where a gateway connected from. One that it had not had before is told, but for the first since
// its token was made: it may be the token that is somewhere else.
func (s *Store) NoteGatewayFrom(ctx context.Context, tx *sql.Tx, id int64, address string) (fresh bool, err error) {
	var list model.GatewayAddresses
	if err := tx.QueryRowContext(ctx, "SELECT addresses FROM gateways WHERE id = ?", id).Scan(&list); err != nil {
		return false, err
	}
	now := model.Now()
	one := model.GatewayAddress{Address: address, FirstAt: now, LastAt: now}
	i := slices.IndexFunc(list, func(a model.GatewayAddress) bool { return a.Address == address })
	if i >= 0 {
		one.FirstAt = list[i].FirstAt
		list = slices.Delete(list, i, i+1)
	}
	fresh = i < 0 && len(list) > 0
	list = slices.Insert(list, 0, one)
	list = list[:min(len(list), addressesKept)]
	set, args := "addresses = ?", []any{list}
	if fresh {
		set, args = set+", new_from_at = ?", append(args, now)
	}
	_, err = tx.ExecContext(ctx, "UPDATE gateways SET "+set+" WHERE id = ?", append(args, id)...)
	return fresh, err
}

// gatewaysElsewhere is the SQL for the gateways that connected from another address than ever before, some time ago at
// most. It is open for a day: whoever moved the gateway, or has a line whose address changes, says that they know.
const gatewaysElsewhere = "SELECT name, '' FROM gateways WHERE new_from_at > ?"

// elsewhereFor is how long that is said.
const elsewhereFor = 24 * time.Hour

// UnlinkGateways notes that none is connected, for a server that begins to lead: whoever had the connections is gone.
// It gives those that were connected.
func (s *Store) UnlinkGateways(ctx context.Context) ([]int64, error) {
	var were []int64
	err := s.Write(ctx, func(tx *sql.Tx) (err error) {
		if were, err = ids(ctx, tx, "SELECT id FROM gateways WHERE linked_at IS NOT NULL ORDER BY id"); err != nil || len(were) == 0 {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE gateways SET linked_at = NULL, lost_at = ?, lost_why = ?, links = 0, connections = 0, programs = '[]' WHERE linked_at IS NOT NULL", model.Now(), model.GatewayServer)
		return err
	})
	return were, err
}

// GatewayGone is how long a gateway may be away before it is said: one that is started again, or finds the next server
// that leads, is back sooner. It is counted from when a server began to lead too (Watched.GatewaysUnknown).
const GatewayGone = 2 * time.Minute

// gatewaysOff finds the gateways that are not connected and that devices are reached through, for watch.
const gatewaysOff = `SELECT g.name, CASE g.lost_why WHEN '' THEN 'never' ELSE g.lost_why END FROM gateways g WHERE g.linked_at IS NULL AND coalesce(g.lost_at, g.token_at, g.created_at) < ?
	AND EXISTS (SELECT 1 FROM access_paths p JOIN devices d ON d.access_path_id = p.id OR d.bmc_access_path_id = p.id WHERE p.gateway_id = g.id AND d.collect_enabled = 1 AND d.status <> 'planned')`

// DevicesBehind are the ids of the devices with a path that begins at a gateway.
func (s *Store) DevicesBehind(ctx context.Context, q querier, gateway int64) ([]int64, error) {
	return ids(ctx, q, "SELECT DISTINCT d.id FROM access_paths p JOIN devices d ON d.access_path_id = p.id OR d.bmc_access_path_id = p.id WHERE p.gateway_id = ? ORDER BY d.id", gateway)
}

// LastRunSource is the protocol that the BMC of a device was read with last, empty when it never was. One that did not
// answer is not known by what it was asked with.
func (s *Store) LastRunSource(ctx context.Context, q querier, device int64) (string, error) {
	var source string
	err := q.QueryRowContext(ctx, "SELECT source FROM runs WHERE device_id = ? AND source IN ('redfish', 'ipmi') AND finished_at IS NOT NULL AND outcome <> 'failed' ORDER BY id DESC LIMIT 1", device).Scan(&source)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return source, err
}

// PlanStamp changes when anything on record does that what a gateway goes on with is made of: the devices behind it, how
// they are reached and with what, how often, and what is trusted there.
func (s *Store) PlanStamp(ctx context.Context, q querier, gateway int64) (string, error) {
	var out string
	err := q.QueryRowContext(ctx, `SELECT (SELECT count(*) || '.' || coalesce(sum(version), 0) FROM devices WHERE access_path_id IN (SELECT id FROM access_paths WHERE gateway_id = ?)) || ' ' ||
		(SELECT count(*) || '.' || coalesce(sum(version), 0) FROM devices WHERE bmc_access_path_id IN (SELECT id FROM access_paths WHERE gateway_id = ?)) || ' ' ||
		(SELECT count(*) || '.' || coalesce(sum(version), 0) || '.' || coalesce(max(secret_at), 0) FROM credentials) || ' ' ||
		(SELECT count(*) || '.' || coalesce(sum(version), 0) FROM credential_rules) || ' ' || (SELECT count(*) || '.' || coalesce(sum(credential_id), 0) FROM device_credentials) || ' ' ||
		(SELECT count(*) || '.' || coalesce(sum(version), 0) FROM access_paths) || ' ' || (SELECT count(*) || '.' || coalesce(sum(version), 0) FROM gateways) || ' ' ||
		(SELECT count(*) || '.' || coalesce(max(first_seen_at), 0) FROM host_keys) || ' ' || (SELECT count(*) || '.' || coalesce(max(first_seen_at), 0) FROM tls_pins) || ' ' ||
		(SELECT count(*) || '.' || coalesce(sum(version), 0) FROM snmp_definitions) || ' ' || coalesce((SELECT group_concat(key || value, ',' ORDER BY key) FROM settings WHERE key LIKE 'collect.%'), '')`, gateway, gateway).Scan(&out)
	return out, err
}

// PathGateways are the gateways that access paths begin at, by the path.
func (s *Store) PathGateways(ctx context.Context, q querier) (map[int64]model.GatewayRef, error) {
	return gatewaysOfPaths(ctx, q)
}

func gatewaysOfPaths(ctx context.Context, q querier) (map[int64]model.GatewayRef, error) {
	rows, err := q.QueryContext(ctx, "SELECT p.id, g.id, g.name, g.linked_at IS NOT NULL, g.lost_at FROM access_paths p JOIN gateways g ON g.id = p.gateway_id")
	if err != nil {
		return nil, err
	}
	out := map[int64]model.GatewayRef{}
	for rows.Next() {
		var path int64
		var g model.GatewayRef
		if err := rows.Scan(&path, &g.ID, &g.Name, &g.Linked, &g.LostAt); err != nil {
			rows.Close()
			return nil, err
		}
		if g.Linked {
			g.LostAt = nil
		}
		out[path] = g
	}
	return out, closeRows(rows)
}
