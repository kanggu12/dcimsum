package store

import (
	"context"
	"database/sql"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// More devices than SQLite takes variables in one statement: the list the schedule reads every
// minute still comes back whole.
func TestListMoreDevicesThanVariables(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	const n = 33000
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < ?)
			INSERT INTO devices (name, kind, created_at, updated_at) SELECT 'node-' || n, 'server', 1, 1 FROM i`, n)
		return err
	})
	devs, total, err := s.ListDevices(ctx, s.Read(), DeviceFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != n || total != n {
		t.Fatalf("%d devices listed, total %d", len(devs), total)
	}
}

// More cables than SQLite takes variables in one statement: the export and the cable list that
// asks for all of them still come back whole. Their ends were looked up with every cable id in
// one IN list, and a site with 40,000 cables could not be exported.
func TestListMoreCablesThanVariables(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	const n = 33000
	write(t, s, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO devices (name, kind, created_at, updated_at) VALUES ('leaf', 'switch', 1, 1), ('spine', 'switch', 1, 1)`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < ?)
			INSERT INTO cables (label, created_at, updated_at) SELECT 'c' || n, 1, 1 FROM i`, n); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO cable_ends (cable_id, side, device_id, port)
			SELECT id, 'a', 1, 'p' || id FROM cables UNION ALL SELECT id, 'b', 2, 'p' || id FROM cables`)
		return err
	})
	cables, total, err := s.ListCables(ctx, s.Read(), CableFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(cables) != n || total != n {
		t.Fatalf("%d cables listed, total %d", len(cables), total)
	}
	for _, c := range []model.Cable{cables[0], cables[n-1]} {
		if c.A.DeviceName != "leaf" || c.B.DeviceName != "spine" || c.A.Port != c.B.Port {
			t.Fatalf("cable %d has ends %+v and %+v", c.ID, c.A, c.B)
		}
	}
}
