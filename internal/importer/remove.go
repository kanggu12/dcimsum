package importer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/store"
)

// Remove deletes what a document names, in the order that leaves nothing pointing at a deleted
// thing: the example installation is taken out this way when someone is done looking around in
// it. A thing the document names that is no longer there is passed over. A thing that cannot go
// because something not in the document uses it (a device someone put in an example rack, a
// cable to one of their own devices) is a problem naming what is in the way, and the caller
// rolls the whole write back: half an example left behind is worse than all of it.
//
// It works in tx like Apply, and returns an error only for a failure of the database.
func Remove(ctx context.Context, env Env, tx *sql.Tx, d *Document) (*Result, error) {
	r := &remover{ctx: ctx, env: env, st: env.Store, tx: tx, res: &Result{Counts: map[string]*Count{}, Problems: []Problem{}}}
	steps := []func(*Document) error{r.reservations, r.prefixes, r.cables, r.devices, r.credentialRules, r.accessPaths,
		r.credentials, r.roomObjects, r.racks, r.roles, r.rooms, r.sites}
	for _, step := range steps {
		if err := step(d); err != nil {
			return nil, err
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

// remove finds a thing, reads its version and deletes it. Not found is fine: it was deleted
// already. A thing in use is a problem with what uses it.
func (r *remover) remove(entity, key string, find func() (int64, error), version func(id int64) (int64, any, error),
	del func(id, version int64) error) error {
	id, err := find()
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if errors.Is(err, store.ErrAmbiguous) {
		r.res.Problems = append(r.res.Problems, Problem{Entity: entity, Key: key, Code: "ambiguous", Message: "more than one has this name"})
		return nil
	}
	if err != nil {
		return err
	}
	v, before, err := version(id)
	if err != nil {
		return err
	}
	if err := del(id, v); err != nil {
		var iu *store.InUseError
		if errors.As(err, &iu) {
			r.res.Problems = append(r.res.Problems, Problem{Entity: entity, Key: key, Code: "in_use", Message: inUse(iu)})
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
	return r.env.Audit(r.tx, entity, "delete", id, key, before, nil)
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

func (r *remover) reservations(d *Document) error {
	for _, v := range d.Reservations {
		err := r.remove("reservation", v.Address,
			func() (int64, error) { return r.st.ReservationIDByAddress(r.ctx, r.tx, v.Address) },
			func(id int64) (int64, any, error) {
				x, err := r.st.GetReservation(r.ctx, r.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return x.Version, x, nil
			},
			func(id, version int64) error { return r.st.DeleteReservation(r.ctx, r.tx, id, version) })
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *remover) prefixes(d *Document) error {
	for _, v := range d.Prefixes {
		err := r.remove("prefix", v.CIDR,
			func() (int64, error) { return r.st.PrefixIDByCIDR(r.ctx, r.tx, v.CIDR) },
			func(id int64) (int64, any, error) {
				x, err := r.st.GetPrefix(r.ctx, r.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return x.Version, x, nil
			},
			func(id, version int64) error { return r.st.DeletePrefix(r.ctx, r.tx, id, version) })
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *remover) cables(d *Document) error {
	for _, v := range d.Cables {
		key := fmt.Sprintf("%s %s - %s %s", v.A.Device, v.A.Port, v.B.Device, v.B.Port)
		err := r.remove("cable", key,
			func() (int64, error) {
				dev, err := r.st.DeviceIDByName(r.ctx, r.tx, v.A.Device)
				if err != nil {
					return 0, err
				}
				return r.st.CableIDByEnd(r.ctx, r.tx, dev, v.A.Port)
			},
			func(id int64) (int64, any, error) {
				x, err := r.st.GetCable(r.ctx, r.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return x.Version, x, nil
			},
			func(id, version int64) error { return r.st.DeleteCable(r.ctx, r.tx, id, version) })
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *remover) devices(d *Document) error {
	for _, v := range d.Devices {
		err := r.remove("device", v.Name,
			func() (int64, error) { return r.st.DeviceIDByName(r.ctx, r.tx, v.Name) },
			func(id int64) (int64, any, error) {
				x, err := r.st.GetDevice(r.ctx, r.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return x.Version, x.DeviceInput, nil
			},
			// Without its cables: the document's own cables are gone already, so a cable left
			// is someone's own, and it stops the removal instead of going with the device.
			func(id, version int64) error { return r.st.DeleteDevice(r.ctx, r.tx, id, version, false) })
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *remover) credentialRules(d *Document) error {
	for _, v := range d.CredentialRules {
		key := fmt.Sprintf("%s for %s where %s %s", v.Credential, v.Purpose, v.Match, v.Value)
		err := r.remove("credential_rule", key,
			func() (int64, error) {
				cred, err := r.st.CredentialIDByName(r.ctx, r.tx, v.Credential)
				if err != nil {
					return 0, err
				}
				value := v.Value
				// The rule stores the id of the role or room the file names.
				switch v.Match {
				case "role":
					id, err := r.st.RoleIDByName(r.ctx, r.tx, v.Value)
					if err != nil {
						return 0, err
					}
					value = strconv.FormatInt(id, 10)
				case "room":
					site, room, _ := strings.Cut(v.Value, "/")
					if room == "" {
						site, room = "", site
					}
					id, err := r.st.RoomIDByName(r.ctx, r.tx, site, room)
					if err != nil {
						return 0, err
					}
					value = strconv.FormatInt(id, 10)
				}
				return idBy(r.ctx, r.tx, "SELECT id FROM credential_rules WHERE credential_id = ? AND purpose = ? AND match = ? AND value = ?",
					cred, v.Purpose, v.Match, value)
			},
			func(id int64) (int64, any, error) {
				x, err := r.st.GetCredentialRule(r.ctx, r.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return x.Version, x, nil
			},
			func(id, version int64) error { return r.st.DeleteCredentialRule(r.ctx, r.tx, id, version) })
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *remover) accessPaths(d *Document) error {
	for _, v := range d.AccessPaths {
		err := r.remove("access_path", v.Name,
			func() (int64, error) { return r.st.AccessPathIDByName(r.ctx, r.tx, v.Name) },
			func(id int64) (int64, any, error) {
				x, err := r.st.GetAccessPath(r.ctx, r.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return x.Version, x, nil
			},
			func(id, version int64) error { return r.st.DeleteAccessPath(r.ctx, r.tx, id, version) })
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *remover) credentials(d *Document) error {
	for _, v := range d.Credentials {
		err := r.remove("credential", v.Name,
			func() (int64, error) { return r.st.CredentialIDByName(r.ctx, r.tx, v.Name) },
			func(id int64) (int64, any, error) {
				x, err := r.st.GetCredential(r.ctx, r.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return x.Version, x, nil
			},
			func(id, version int64) error { return r.st.DeleteCredential(r.ctx, r.tx, id, version) })
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *remover) roomObjects(d *Document) error {
	for _, v := range d.RoomObjects {
		key := fmt.Sprintf("%s/%s %s at %d,%d", v.Site, v.Room, v.Kind, v.XMM, v.YMM)
		err := r.remove("room_object", key,
			func() (int64, error) {
				room, err := r.st.RoomIDByName(r.ctx, r.tx, v.Site, v.Room)
				if err != nil {
					return 0, err
				}
				// A floor object has no name; the same kind and label at the same place is it.
				return idBy(r.ctx, r.tx, "SELECT id FROM room_objects WHERE room_id = ? AND kind = ? AND label = ? AND x_mm = ? AND y_mm = ? LIMIT 1",
					room, v.Kind, v.Label, v.XMM, v.YMM)
			},
			func(id int64) (int64, any, error) {
				x, err := r.st.GetRoomObject(r.ctx, r.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return x.Version, x, nil
			},
			func(id, version int64) error { return r.st.DeleteRoomObject(r.ctx, r.tx, id, version) })
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *remover) racks(d *Document) error {
	for _, v := range d.Racks {
		key := strings.Trim(v.Site+"/"+v.Room+"/"+v.Name, "/")
		err := r.remove("rack", key,
			func() (int64, error) { return r.st.RackIDByName(r.ctx, r.tx, v.Site, v.Room, v.Name) },
			func(id int64) (int64, any, error) {
				x, err := r.st.GetRack(r.ctx, r.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return x.Version, x, nil
			},
			func(id, version int64) error { return r.st.DeleteRack(r.ctx, r.tx, id, version) })
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *remover) roles(d *Document) error {
	for _, v := range d.Roles {
		err := r.remove("role", v.Name,
			func() (int64, error) { return r.st.RoleIDByName(r.ctx, r.tx, v.Name) },
			func(id int64) (int64, any, error) {
				x, err := r.st.GetRole(r.ctx, r.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return x.Version, x, nil
			},
			func(id, version int64) error { return r.st.DeleteRole(r.ctx, r.tx, id, version) })
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *remover) rooms(d *Document) error {
	for _, v := range d.Rooms {
		key := v.Site + "/" + v.Name
		err := r.remove("room", key,
			func() (int64, error) { return r.st.RoomIDByName(r.ctx, r.tx, v.Site, v.Name) },
			func(id int64) (int64, any, error) {
				x, err := r.st.GetRoom(r.ctx, r.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return x.Version, x, nil
			},
			func(id, version int64) error { return r.st.DeleteRoom(r.ctx, r.tx, id, version) })
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *remover) sites(d *Document) error {
	for _, v := range d.Sites {
		err := r.remove("site", v.Name,
			func() (int64, error) { return r.st.SiteIDByName(r.ctx, r.tx, v.Name) },
			func(id int64) (int64, any, error) {
				x, err := r.st.GetSite(r.ctx, r.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return x.Version, x, nil
			},
			func(id, version int64) error { return r.st.DeleteSite(r.ctx, r.tx, id, version) })
		if err != nil {
			return err
		}
	}
	return nil
}
