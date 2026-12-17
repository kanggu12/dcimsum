package store

import (
	"context"
	"database/sql"
	"testing"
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
