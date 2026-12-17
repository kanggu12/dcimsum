package importer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/kanggu12/dcimsum/internal/store"
)

// Item is one thing an import created, by its kind and id: what the example installation
// records of itself, so that taking it out again deletes exactly that and nothing someone
// made later under the same name. Ids are never used twice (the tables count up), so an id
// recorded here cannot come to mean someone else's thing.
type Item struct {
	Entity string `json:"entity"`
	ID     int64  `json:"id"`
}

// removeOrder is the order that leaves nothing pointing at a deleted thing: what points at
// others goes first.
var removeOrder = []string{"reservation", "prefix", "cable", "device", "credential_rule", "access_path",
	"credential", "room_object", "rack", "role", "room", "site"}

// Remove deletes the things items name. A thing that is gone already is passed over. A thing
// that cannot go because something not in items uses it (a device someone put in an example
// rack, a cable to one of their own devices) is a problem naming what is in the way, and the
// caller rolls the whole write back: half an example left behind is worse than all of it.
//
// It works in tx like Apply, and returns an error only for a failure of the database.
func Remove(ctx context.Context, env Env, tx *sql.Tx, items []Item) (*Result, error) {
	r := &remover{ctx: ctx, env: env, st: env.Store, tx: tx, res: &Result{Counts: map[string]*Count{}, Problems: []Problem{}}}
	byEntity := map[string][]int64{}
	for _, it := range items {
		byEntity[it.Entity] = append(byEntity[it.Entity], it.ID)
	}
	for _, entity := range removeOrder {
		for _, id := range byEntity[entity] {
			if err := r.remove(entity, id); err != nil {
				return nil, err
			}
		}
	}
	r.res.Applied = len(r.res.Problems) == 0
	return r.res, nil
}

type remover struct {
	ctx context.Context
	env Env
	st  *store.Store
	tx  *sql.Tx
	res *Result
}

// thing is what remove needs of a stored thing: its version, a name for people, and what it
// was, for the audit log.
type thing struct {
	version int64
	name    string
	before  any
}

// remove reads a thing and deletes it. Not found is fine: it was deleted already. A thing in
// use is a problem with what uses it.
func (r *remover) remove(entity string, id int64) error {
	t, del, err := r.find(entity, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := del(t.version); err != nil {
		var iu *store.InUseError
		if errors.As(err, &iu) {
			r.res.Problems = append(r.res.Problems, Problem{Entity: entity, Key: t.name, Code: "in_use", Message: inUse(iu)})
			return nil
		}
		return err
	}
	c := r.res.Counts[entity]
	if c == nil {
		c = &Count{}
		r.res.Counts[entity] = c
	}
	c.Deleted++
	return r.env.Audit(r.tx, entity, "delete", id, t.name, t.before, nil)
}

// find reads one thing of a kind, and gives the delete for it.
func (r *remover) find(entity string, id int64) (thing, func(version int64) error, error) {
	ctx, tx, st := r.ctx, r.tx, r.st
	switch entity {
	case "reservation":
		x, err := st.GetReservation(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		return thing{x.Version, x.Address, x}, func(v int64) error { return st.DeleteReservation(ctx, tx, id, v) }, nil
	case "prefix":
		x, err := st.GetPrefix(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		return thing{x.Version, x.CIDR, x}, func(v int64) error { return st.DeletePrefix(ctx, tx, id, v) }, nil
	case "cable":
		x, err := st.GetCable(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		name := fmt.Sprintf("%s %s - %s %s", x.A.DeviceName, x.A.Port, x.B.DeviceName, x.B.Port)
		return thing{x.Version, name, x}, func(v int64) error { return st.DeleteCable(ctx, tx, id, v) }, nil
	case "device":
		x, err := st.GetDevice(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		// Without its cables: the example's own cables are gone already, so a cable left is
		// someone's own, and it stops the removal instead of going with the device.
		return thing{x.Version, x.Name, x.DeviceInput}, func(v int64) error { return st.DeleteDevice(ctx, tx, id, v, false) }, nil
	case "credential_rule":
		x, err := st.GetCredentialRule(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		name := fmt.Sprintf("%s for %s where %s %s", x.CredentialName, x.Purpose, x.Match, x.Value)
		return thing{x.Version, strings.TrimSpace(name), x}, func(v int64) error { return st.DeleteCredentialRule(ctx, tx, id, v) }, nil
	case "access_path":
		x, err := st.GetAccessPath(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		return thing{x.Version, x.Name, x}, func(v int64) error { return st.DeleteAccessPath(ctx, tx, id, v) }, nil
	case "credential":
		x, err := st.GetCredential(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		return thing{x.Version, x.Name, x}, func(v int64) error { return st.DeleteCredential(ctx, tx, id, v) }, nil
	case "room_object":
		x, err := st.GetRoomObject(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		name := strings.TrimSpace(x.Kind + " " + x.Label)
		return thing{x.Version, name, x}, func(v int64) error { return st.DeleteRoomObject(ctx, tx, id, v) }, nil
	case "rack":
		x, err := st.GetRack(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		return thing{x.Version, strings.Trim(x.RoomName+"/"+x.Name, "/"), x}, func(v int64) error { return st.DeleteRack(ctx, tx, id, v) }, nil
	case "role":
		x, err := st.GetRole(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		return thing{x.Version, x.Name, x}, func(v int64) error { return st.DeleteRole(ctx, tx, id, v) }, nil
	case "room":
		x, err := st.GetRoom(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		return thing{x.Version, strings.Trim(x.SiteName+"/"+x.Name, "/"), x}, func(v int64) error { return st.DeleteRoom(ctx, tx, id, v) }, nil
	case "site":
		x, err := st.GetSite(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		return thing{x.Version, x.Name, x}, func(v int64) error { return st.DeleteSite(ctx, tx, id, v) }, nil
	}
	// A kind removal does not know is not there to remove.
	return thing{}, nil, store.ErrNotFound
}

// inUse names what is in the way, the first few of it.
func inUse(e *store.InUseError) string {
	if len(e.Blockers) == 0 {
		return e.Detail
	}
	var names []string
	for i, b := range e.Blockers {
		if i == 5 {
			names = append(names, fmt.Sprintf("and %d more", len(e.Blockers)-5))
			break
		}
		names = append(names, b.Entity+" "+b.Name)
	}
	return e.Detail + ": " + strings.Join(names, ", ")
}
