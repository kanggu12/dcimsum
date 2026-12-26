package store

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// sameFaults holds what is read of many devices at once against what is read of each alone, for all that there are.
func sameFaults(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.WithValue(Everything(context.Background()), asOfKey{}, model.Now())
	undo := errors.New("only looked at")
	err := s.Write(ctx, func(tx *sql.Tx) error {
		devs, err := ids(ctx, tx, "SELECT id FROM devices ORDER BY id")
		if err != nil || len(devs) == 0 {
			// A test that closed it, or took its tables away.
			return undo
		}
		all := map[int64]*faults{}
		for part := range slices.Chunk(devs, inOneGo) {
			// One of them is not there, as when it was deleted by the same write.
			some, err := faultsOfMany(ctx, tx, append(slices.Clone(part), 1<<40))
			if err != nil {
				t.Errorf("the faults of %d devices: %v", len(part), err)
				return undo
			}
			for id, f := range some {
				all[id] = f
			}
		}
		if len(all) != len(devs) {
			t.Errorf("%d devices read of %d", len(all), len(devs))
		}
		for _, id := range devs {
			alone, err := faultsOf(ctx, tx, id)
			if err != nil {
				t.Errorf("the faults of device %d: %v", id, err)
				return undo
			}
			for _, f := range []*faults{alone, all[id]} {
				slices.Sort(f.in.Wired)
			}
			if !reflect.DeepEqual(alone, all[id]) {
				t.Errorf("device %d alone\n%+v\nand among others\n%+v", id, alone, all[id])
			}
		}
		return undo
	})
	if err != nil && !errors.Is(err, undo) && !t.Failed() {
		t.Logf("not looked at: %v", err)
	}
}
