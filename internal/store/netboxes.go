package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// NetBoxes that are followed: their settings, what came from them, and their runs.

// netboxRunsKept is how many runs of each NetBox are kept: a week of one that is read every hour,
// with room for those by hand.
const netboxRunsKept = 200

// ListNetBoxes lists the NetBoxes by name, each with its last run.
func (s *Store) ListNetBoxes(ctx context.Context, q querier) ([]model.NetBox, error) {
	out, err := queryAll[model.NetBox](ctx, q, selectFrom[model.NetBox]("netboxes")+" ORDER BY name")
	if err != nil {
		return nil, err
	}
	for i := range out {
		if err := fillNetBox(ctx, q, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// GetNetBox is one NetBox.
func (s *Store) GetNetBox(ctx context.Context, q querier, id int64) (*model.NetBox, error) {
	v, err := queryOne[model.NetBox](ctx, q, selectFrom[model.NetBox]("netboxes")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	return v, fillNetBox(ctx, q, v)
}

func fillNetBox(ctx context.Context, q querier, v *model.NetBox) error {
	v.NextAt = v.Next()
	// A handful of NetBoxes at most, one look-up each.
	run, err := queryOne[model.NetBoxRun](ctx, q, selectFrom[model.NetBoxRun]("netbox_runs")+" WHERE netbox_id = ? ORDER BY id DESC LIMIT 1", v.ID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	v.LastRun = run
	return err
}

func tidyNetBox(in *model.NetBoxFields) {
	in.URL, in.CA = strings.TrimSpace(in.URL), strings.TrimSpace(in.CA)
	if in.Differences == "" {
		in.Differences = model.NetBoxKeep
	}
}

// CreateNetBox adds a NetBox without its token, which the caller seals with the new id bound in and
// stores with SetNetBoxSecret in the same write.
func (s *Store) CreateNetBox(ctx context.Context, tx *sql.Tx, in *model.NetBoxFields) (int64, error) {
	tidyNetBox(in)
	return insertRow(ctx, tx, "netboxes", in)
}

// UpdateNetBox replaces a NetBox's settings, not its token, if it is still at version.
func (s *Store) UpdateNetBox(ctx context.Context, tx *sql.Tx, id, version int64, in *model.NetBoxFields) error {
	tidyNetBox(in)
	cur, err := s.GetNetBox(ctx, tx, id)
	if err != nil {
		return err
	}
	if err := updateRow(ctx, tx, "netboxes", id, version, in, func() (any, error) { return s.GetNetBox(ctx, seen{tx}, id) }); err != nil {
		return err
	}
	if cur.URL != in.URL && cur.RunAt != nil {
		if _, err := tx.ExecContext(ctx, "UPDATE netboxes SET moved = 1 WHERE id = ?", id); err != nil {
			return err
		}
	}
	// With another rule for differences the next run looks at everything, also what neither side changed.
	_, err = tx.ExecContext(ctx, "UPDATE netbox_items SET version = 0 WHERE netbox_id = ?", id)
	return err
}

// DeleteNetBox stops following a NetBox. What came from it stays.
func (s *Store) DeleteNetBox(ctx context.Context, tx *sql.Tx, id, version int64) error {
	return deleteRow(ctx, tx, "netboxes", id, version, func() (any, error) { return s.GetNetBox(ctx, seen{tx}, id) })
}

// NetBoxSecret is a NetBox's sealed token; empty when it has none.
func (s *Store) NetBoxSecret(ctx context.Context, q querier, netbox int64) ([]byte, error) {
	var b []byte
	err := q.QueryRowContext(ctx, "SELECT sealed FROM netbox_secrets WHERE netbox_id = ?", netbox).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return b, err
}

// SetNetBoxSecret stores a NetBox's sealed token.
func (s *Store) SetNetBoxSecret(ctx context.Context, tx *sql.Tx, netbox int64, sealed []byte) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM netbox_secrets WHERE netbox_id = ?", netbox); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO netbox_secrets (netbox_id, sealed) VALUES (?, ?)", netbox, sealed); err != nil {
		return mapError(err)
	}
	_, err := tx.ExecContext(ctx, "UPDATE netboxes SET has_secret = 1 WHERE id = ?", netbox)
	return err
}

// SourceField is a field that a source fills: what it said, and how that was stored.
type SourceField struct {
	Said   string `json:"said"`
	Stored string `json:"stored,omitempty"`
}

// SourceItem is a thing that came from a source that is followed.
type SourceItem struct {
	// Ref is what the source calls it, as device/74.
	Ref string
	// Entity and ItemID are the thing here, which a person may have deleted since.
	Entity string
	ItemID int64
	// Key is its name there.
	Key string
	// Source is the thing as the source had it, and Version the version of the thing here after the
	// last run.
	Source  string
	Version int64
	Fields  map[string]SourceField
	// Differs is whether a field was kept against the source.
	Differs bool
	// GoneAt is when the source was first seen without it.
	GoneAt *model.Millis
}

// NetBoxItems are the things that came from a NetBox, by their refs.
func (s *Store) NetBoxItems(ctx context.Context, q querier, netbox int64) (map[string]*SourceItem, error) {
	rows, err := q.QueryContext(ctx, "SELECT ref, entity, item_id, name, source, version, fields, differs, gone_at FROM netbox_items WHERE netbox_id = ?", netbox)
	if err != nil {
		return nil, err
	}
	out := map[string]*SourceItem{}
	for rows.Next() {
		var it SourceItem
		var fields string
		if err := rows.Scan(&it.Ref, &it.Entity, &it.ItemID, &it.Key, &it.Source, &it.Version, &fields, &it.Differs, &it.GoneAt); err != nil {
			rows.Close()
			return nil, err
		}
		if err := json.Unmarshal([]byte(fields), &it.Fields); err != nil {
			rows.Close()
			return nil, err
		}
		out[it.Ref] = &it
	}
	return out, closeRows(rows)
}

// SaveNetBoxItems stores the items that a run changed and forgets those it dropped.
func (s *Store) SaveNetBoxItems(ctx context.Context, tx *sql.Tx, netbox int64, changed []*SourceItem, dropped []string) error {
	forget, err := tx.PrepareContext(ctx, "DELETE FROM netbox_items WHERE netbox_id = ? AND ref = ?")
	if err != nil {
		return err
	}
	defer forget.Close()
	add, err := tx.PrepareContext(ctx, "INSERT INTO netbox_items (netbox_id, ref, entity, item_id, name, source, version, fields, differs, gone_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)")
	if err != nil {
		return err
	}
	defer add.Close()
	for _, ref := range dropped {
		if _, err := forget.ExecContext(ctx, netbox, ref); err != nil {
			return err
		}
	}
	for _, it := range changed {
		if _, err := forget.ExecContext(ctx, netbox, it.Ref); err != nil {
			return err
		}
		fields, err := json.Marshal(it.Fields)
		if err != nil {
			return err
		}
		if _, err := add.ExecContext(ctx, netbox, it.Ref, it.Entity, it.ItemID, it.Key, it.Source, it.Version, string(fields), it.Differs, it.GoneAt); err != nil {
			return mapError(err)
		}
	}
	return nil
}

// EndNetBoxRun stores how a run went, if the NetBox is still at the version it was read with: the run
// with its report, and the NetBox's last state. software is empty when it did not answer. applied is
// whether anything of it was kept, after which the address is the one it is known by.
func (s *Store) EndNetBoxRun(ctx context.Context, tx *sql.Tx, version int64, r *model.NetBoxRun, software string, applied bool, report []byte) (int64, error) {
	r.Detail = truncate(r.Detail, 1000)
	res, err := tx.ExecContext(ctx, `UPDATE netboxes SET run_at = ?, outcome = ?, error = ?, detail = ?,
		software = CASE WHEN ? = '' THEN software ELSE ? END, moved = CASE WHEN ? = 1 THEN 0 ELSE moved END WHERE id = ? AND version = ?`,
		r.StartedAt, r.Outcome, r.Error, r.Detail, software, software, applied, r.NetBoxID, version)
	if err != nil {
		return 0, err
	}
	// No row is a NetBox that was changed or deleted in the meantime.
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return 0, errors.Join(err, ErrChanged)
	}
	id, err := insertPlain(ctx, tx, "netbox_runs", r)
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE netbox_runs SET report = ? WHERE id = ?", string(report), id); err != nil {
		return 0, err
	}
	// The oldest of those to keep, and everything before it goes.
	var oldest int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM netbox_runs WHERE netbox_id = ? ORDER BY id DESC LIMIT 1 OFFSET "+itoa(netboxRunsKept-1), r.NetBoxID).Scan(&oldest)
	if errors.Is(err, sql.ErrNoRows) {
		return id, nil
	}
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM netbox_runs WHERE netbox_id = ? AND id < ?", r.NetBoxID, oldest)
	return id, err
}

// ListNetBoxRuns lists the runs of a NetBox, the newest first, and how many are kept in all.
func (s *Store) ListNetBoxRuns(ctx context.Context, q querier, netbox int64, limit, offset int) ([]model.NetBoxRun, int64, error) {
	var total int64
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM netbox_runs WHERE netbox_id = ?", netbox).Scan(&total); err != nil {
		return nil, 0, err
	}
	out, err := queryAll[model.NetBoxRun](ctx, q, selectFrom[model.NetBoxRun]("netbox_runs")+" WHERE netbox_id = ? ORDER BY id DESC LIMIT "+itoa(pageLimit(limit, 50))+" OFFSET "+itoa(offset), netbox)
	return out, total, err
}

// GetNetBoxRun is one run with its report.
func (s *Store) GetNetBoxRun(ctx context.Context, q querier, id int64) (*model.NetBoxRun, []byte, error) {
	v, err := queryOne[model.NetBoxRun](ctx, q, selectFrom[model.NetBoxRun]("netbox_runs")+" WHERE id = ?", id)
	if err != nil {
		return nil, nil, err
	}
	var report []byte
	err = q.QueryRowContext(ctx, "SELECT report FROM netbox_runs WHERE id = ?", id).Scan(&report)
	return v, report, err
}
