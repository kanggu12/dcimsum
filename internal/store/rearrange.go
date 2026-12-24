package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"maps"
	"slices"

	"github.com/kanggu12/dcimsum/internal/model"
)

// rearranging is what a part of a write that Rearrange runs keeps on its way.
type rearranging struct {
	// free is the beginning of names that nothing has. It is random, and not told apart by a
	// character that does not show: MySQL passes over those.
	free string
	// recheck are the devices to look at again at the end, and was how each that was set aside was
	// reached before, with the credentials it got.
	recheck map[int64]bool
	was     map[int64]reached
}

type reached struct {
	reach       *reach
	place       *model.DeviceInput
	credentials map[string]int64
}

type rearrangingKey struct{}

// rearrangingOf is nil in any other write.
func rearrangingOf(ctx context.Context) *rearranging {
	r, _ := ctx.Value(rearrangingKey{}).(*rearranging)
	return r
}

// Rearrange runs a part of a write in which things change places with each other: SetAside frees what
// each of them has, and then each is written with what it gets. It is kept as a whole or taken back
// as a whole, and may have AllOrNone in it. What drift and issues say of the devices is worked out at
// its end: on the way, a device can be without its name or its rack.
func (s *Store) Rearrange(ctx context.Context, tx *sql.Tx, part func(ctx context.Context) (keep bool, err error)) error {
	return allOrNone(ctx, tx, "rearranged", func() (bool, error) {
		r := &rearranging{free: rand.Text(), recheck: map[int64]bool{}, was: map[int64]reached{}}
		keep, err := part(context.WithValue(ctx, rearrangingKey{}, r))
		if err != nil || !keep {
			return false, err
		}
		return true, recomputeFor(ctx, tx, slices.Sorted(maps.Keys(r.recheck))...)
	})
}

// SetAside frees what no two rows of a table can have, for another one to take it: the name or the
// address in a column, a device's place in its rack (rack_id), or the ports of a cable (port). It is
// for Rearrange alone, where the row is then written as a whole, and leaves the row's version.
func (s *Store) SetAside(ctx context.Context, tx *sql.Tx, table, column string, id int64) error {
	r := rearrangingOf(ctx)
	if _, ok := r.was[id]; !ok && table == "devices" {
		// Whether the write that follows changes where its secrets go is judged by what it was: its
		// place and its name can be what a credential rule goes by.
		before, err := storedReach(ctx, tx, id)
		if err != nil {
			return err
		}
		creds, err := s.credentialsOf(ctx, tx, id)
		if err != nil {
			return err
		}
		place, err := placeOf(ctx, tx, id)
		if err != nil {
			return err
		}
		r.was[id] = reached{before, place, creds}
	}
	free := r.free + itoa(int(id))
	q, args := "UPDATE "+table+" SET "+column+" = ? WHERE id = ?", []any{free, id}
	switch column {
	case "rack_id":
		// Without a rack there is no unit.
		q, args = "UPDATE devices SET rack_id = NULL, position_u = NULL WHERE id = ?", []any{id}
	case "host_ip", "bmc_address":
		q, args = "UPDATE devices SET "+column+" = NULL WHERE id = ?", []any{id}
	case "port":
		// Both ends can be at one device.
		q = "UPDATE cable_ends SET port = ? || side WHERE cable_id = ?"
	}
	_, err := tx.ExecContext(ctx, q, args...)
	return mapError(err)
}
