package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Where a reading becomes a fault: the limits of the settings, and over them those of a room and of a
// device. A server whose work fills its memory has a limit of its own, and the others keep theirs.

// limitFields are the limits by the names of their settings, without "health.".
func limitFields(l *health.Limits) map[string]*float64 {
	return map[string]*float64{
		"disk_warning_percent": &l.DiskWarning, "disk_critical_percent": &l.DiskCritical, "disk_full_days": &l.DiskFullDays,
		"memory_warning_percent": &l.MemoryWarning, "inlet_warning_c": &l.InletWarning, "inlet_critical_c": &l.InletCritical,
		"gpu_warning_c": &l.GPUWarning, "gpu_critical_c": &l.GPUCritical, "ups_warning_percent": &l.UPSWarning, "ups_critical_percent": &l.UPSCritical,
		"bank_warning_percent": &l.BankWarning, "bank_critical_percent": &l.BankCritical,
		"certificate_days": &l.CertificateDays, "warranty_days": &l.WarrantyDays,
		"recover_percent": &l.RecoverPercent, "recover_c": &l.RecoverC,
	}
}

// Limits reads where a reading becomes a fault from the settings.
func Limits(ctx context.Context, q querier) (health.Limits, error) {
	l := health.DefaultLimits
	rows, err := q.QueryContext(ctx, "SELECT key, value FROM settings WHERE key LIKE 'health.%'")
	if err != nil {
		return l, err
	}
	into := limitFields(&l)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			rows.Close()
			return l, err
		}
		if p := into[k[len("health."):]]; p != nil {
			_ = json.Unmarshal([]byte(v), p)
		}
	}
	return l, closeRows(rows)
}

// limitsOf are those that hold for a device: the settings', over them its room's, and over those its own.
func limitsOf(ctx context.Context, q querier, deviceID int64) (health.Limits, error) {
	l, err := Limits(ctx, q)
	if err != nil {
		return l, err
	}
	rows, err := q.QueryContext(ctx, `SELECT p.limits FROM devices d LEFT JOIN racks r ON r.id = d.rack_id
		JOIN place_limits p ON p.device_id = d.id OR p.room_id = `+roomOf+` WHERE d.id = ? ORDER BY p.device_id IS NOT NULL`, deviceID)
	if err != nil {
		return l, err
	}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return l, err
		}
		putLimits(&l, v)
	}
	return l, closeRows(rows)
}

// putLimits puts those of a room or a device, as they are stored, over the ones there are.
func putLimits(l *health.Limits, stored string) {
	own := map[string]float64{}
	_ = json.Unmarshal([]byte(stored), &own)
	into := limitFields(l)
	for k, n := range own {
		if p := into[k]; p != nil {
			*p = n
		}
	}
}

// ListPlaceLimits are the rooms and devices with limits of their own, the rooms first; with a device, only
// those that hold for it.
func (s *Store) ListPlaceLimits(ctx context.Context, q querier, deviceID int64) ([]model.PlaceLimits, error) {
	where, args := "", []any{}
	if deviceID != 0 {
		where, args = ` WHERE l.device_id = ? OR l.room_id = (SELECT `+roomOf+` FROM devices d LEFT JOIN racks r ON r.id = d.rack_id WHERE d.id = ?)`, []any{deviceID, deviceID}
	}
	rows, err := q.QueryContext(ctx, `SELECT coalesce(l.room_id, l.device_id), l.room_id IS NOT NULL, coalesce(m.name, e.name, ''),
		coalesce(em.name || ' / ' || er.name, er.name, ''), l.limits, l.updated_by, l.updated_at
		FROM place_limits l LEFT JOIN rooms m ON m.id = l.room_id LEFT JOIN devices e ON e.id = l.device_id
		LEFT JOIN racks er ON er.id = e.rack_id LEFT JOIN rooms em ON em.id = er.room_id`+where+` ORDER BY l.room_id IS NULL, 3`, args...)
	if err != nil {
		return nil, err
	}
	out := []model.PlaceLimits{}
	for rows.Next() {
		var v model.PlaceLimits
		var room bool
		var limits string
		if err := rows.Scan(&v.ID, &room, &v.Name, &v.Place, &limits, &v.By, &v.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		if v.Scope = "device"; room {
			v.Scope = "room"
		}
		v.Version = int64(v.UpdatedAt)
		if err := json.Unmarshal([]byte(limits), &v.Limits); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, v)
	}
	return out, closeRows(rows)
}

// SetPlaceLimits gives a room or a device limits of its own in place of those it had, or with none takes
// them away. Their values are checked by who calls it, against the settings'. version is that of the limits the
// change was made from, 0 to change them whatever they are. It gives those it had.
func (s *Store) SetPlaceLimits(ctx context.Context, tx *sql.Tx, scope string, id, version int64, limits map[string]float64, by string) (map[string]float64, error) {
	table, column := "devices", "device_id"
	if scope == "room" {
		table, column = "rooms", "room_id"
	}
	if ok, err := exists(ctx, tx, table, id); err != nil {
		return nil, err
	} else if !ok {
		return nil, ErrNotFound
	}
	if err := mayChange(ctx, tx, table, id); err != nil {
		return nil, err
	}
	was := model.PlaceLimits{Scope: scope, ID: id, Limits: map[string]float64{}, Version: 1}
	var stored string
	switch err := tx.QueryRowContext(ctx, "SELECT limits, updated_by, updated_at FROM place_limits WHERE "+column+" = ?", id).Scan(&stored, &was.By, &was.UpdatedAt); {
	case err == nil:
		was.Version = int64(was.UpdatedAt)
		if err := json.Unmarshal([]byte(stored), &was.Limits); err != nil {
			return nil, err
		}
	case !errors.Is(err, sql.ErrNoRows):
		return nil, err
	}
	if version != 0 && version != was.Version {
		return nil, &VersionError{Current: was}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM place_limits WHERE "+column+" = ?", id); err != nil || len(limits) == 0 {
		return was.Limits, err
	}
	known := limitFields(&health.Limits{})
	for _, k := range slices.Sorted(maps.Keys(limits)) {
		if known[k] == nil {
			return nil, &FieldError{Code: "invalid", Field: k, Detail: "there is no limit of this name"}
		}
	}
	b, err := json.Marshal(limits)
	if err != nil {
		return nil, err
	}
	// Never the version it had: two in one millisecond are two versions.
	now := max(model.Now(), was.UpdatedAt+1)
	_, err = tx.ExecContext(ctx, "INSERT INTO place_limits ("+column+", limits, updated_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?)", id, string(b), by, now, now)
	return was.Limits, err
}

// RecheckPlace looks again at the devices that a room's or a device's limits hold for, and gives those whose
// faults changed.
func (s *Store) RecheckPlace(ctx context.Context, scope string, id int64) ([]int64, error) {
	if scope != "room" {
		return s.recheckDevices(ctx, []int64{id})
	}
	rows, err := s.Read().QueryContext(ctx, "SELECT d.id FROM devices d LEFT JOIN racks r ON r.id = d.rack_id WHERE "+roomOf+" = ? ORDER BY d.id", id)
	if err != nil {
		return nil, err
	}
	var devs []int64
	for rows.Next() {
		var d int64
		if err := rows.Scan(&d); err != nil {
			rows.Close()
			return nil, err
		}
		devs = append(devs, d)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	return s.recheckDevices(ctx, devs)
}
