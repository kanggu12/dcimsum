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
	// Version is the thing's version when it was made; another version now is a thing someone
	// changed since. 0 is not known.
	Version int64 `json:"version,omitempty"`
}

// removeOrder is the order that leaves nothing pointing at a deleted thing: what points at
// others goes first. The example's checks of racks are not in it: an ended check is the record of
// what was found and is never deleted by itself, so those go with their racks.
var removeOrder = []string{"label_template", "rca", "rma", "disposal", "work_order", "alert_channel", "cluster", "power_circuit", "power_panel", "power_source", "reservation", "prefix", "cable", "rack_reservation", "device", "device_model", "firmware_want", "credential_rule", "access_path", "gateway",
	"credential", "room_object", "spare", "rack", "team", "custom_field", "role", "room", "site"}

// Remove deletes the things items name. A thing that is gone already is passed over. Someone's
// own things are a problem each, and the caller rolls the whole write back, as half an example
// left behind is worse than all of it: a thing of items that someone changed since it was made,
// a thing not in items that uses one that is (a device in an example rack, a cable to one of
// their own devices, a rule for an example room), and one that would go with it (a floor
// object drawn in an example room, an address set aside for an example device, a credential of
// their own given to an example device, a photo or a check of an example rack).
//
// It works in tx like Apply, and returns an error only for a failure of the database.
func Remove(ctx context.Context, env Env, tx *sql.Tx, items []Item) (*Result, error) {
	// The devices left are looked at once at the end, as in Apply: a cable is deleted one at a time,
	// and had both its ends looked at again each time.
	gathering, recheck := env.Store.GatherRechecks(ctx)
	r := &remover{ctx: gathering, env: env, st: env.Store, tx: tx, res: &Result{Counts: map[string]*Count{}, Problems: []Problem{}}}
	byEntity := map[string][]Item{}
	r.ours = map[string]map[int64]bool{}
	for _, it := range items {
		byEntity[it.Entity] = append(byEntity[it.Entity], it)
		if r.ours[it.Entity] == nil {
			r.ours[it.Entity] = map[int64]bool{}
		}
		r.ours[it.Entity][it.ID] = true
	}
	// What would go with the example without being in it is found before anything goes.
	if err := r.carriedAlong(); err != nil {
		return nil, err
	}
	for _, entity := range removeOrder {
		for _, it := range byEntity[entity] {
			if err := r.remove(it); err != nil {
				return nil, err
			}
		}
	}
	r.res.Applied = len(r.res.Problems) == 0
	if r.res.Applied {
		if err := recheck(tx); err != nil {
			return nil, err
		}
	}
	return r.res, nil
}

// carriedAlong finds what deleting the example would delete or change with it that is not the
// example's: the database would take it without a word.
func (r *remover) carriedAlong() error {
	ctx, tx, st := r.ctx, r.tx, r.st
	ours := func(entity string, id int64) bool { return r.ours[entity][id] }
	// Floor objects go with their room.
	for id := range r.ours["room"] {
		room, err := st.GetRoom(ctx, tx, id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		objects, err := st.ListRoomObjects(ctx, tx, id)
		if err != nil {
			return err
		}
		// The example has no picture, so one under its plan is someone's own.
		if room.Picture != nil {
			r.problem("room_picture", room.Name, "in_use", "it lies under the plan of the example's room and is not part of the example")
		}
		for _, o := range objects {
			if !ours("room_object", o.ID) {
				r.problem("room_object", strings.TrimSpace(o.Kind+" "+o.Label), "in_use",
					fmt.Sprintf("it is drawn in the example's room %s and is not part of the example", room.Name))
			}
		}
	}
	// Someone's own racks and devices would be of no team without it.
	for id := range r.ours["team"] {
		team, err := st.GetTeamFields(ctx, tx, id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		racks, err := st.ListRacks(ctx, tx, store.RackFilter{TeamID: id})
		if err != nil {
			return err
		}
		for _, k := range racks {
			if !ours("rack", k.ID) {
				r.problem("rack", k.Name, "in_use", "it is of the example's team "+team.Name)
			}
		}
		devices, _, err := st.ListDevices(ctx, tx, store.DeviceFilter{TeamID: id})
		if err != nil {
			return err
		}
		for _, d := range devices {
			if d.TeamID != nil && !ours("device", d.ID) {
				r.problem("device", d.Name, "in_use", "it is of the example's team "+team.Name)
			}
		}
	}
	// Photos go with their rack or device, and the example has none.
	for from := 0; ; {
		photos, total, err := st.ListPhotos(ctx, tx, store.PhotoFilter{Offset: from})
		if err != nil {
			return err
		}
		for _, p := range photos {
			switch {
			case p.DeviceID != nil && ours("device", *p.DeviceID):
				r.problem("photo", p.DeviceName, "in_use", "it is of the example's device "+p.DeviceName+" and is not part of the example")
			case p.DeviceID == nil && p.RackID != nil && ours("rack", *p.RackID):
				r.problem("photo", p.RackName, "in_use", "it is of the example's rack "+p.RackName+" and is not part of the example")
			}
		}
		if from += len(photos); len(photos) == 0 || int64(from) >= total {
			break
		}
	}
	// A check goes with its rack too, marks and all. One that someone is doing at an example rack
	// keeps the example in until it is ended; an ended one is the record of a rack that goes, and
	// goes with it, as the example's own checks do.
	checks, _, err := st.ListChecks(ctx, tx, store.CheckFilter{})
	if err != nil {
		return err
	}
	for _, c := range checks {
		if ours("rack", c.RackID) && !ours("rack_check", c.ID) && c.EndedAt == nil {
			r.problem("rack_check", c.RackName, "in_use", "someone is checking the example's rack "+c.RackName)
		}
	}
	// A step of someone's own work order loses the device, rack or cable it is about.
	uses, err := st.WorkStepUses(ctx, tx)
	if err != nil {
		return err
	}
	for _, u := range uses {
		if ours("work_order", u.OrderID) {
			continue
		}
		for _, x := range []struct {
			entity string
			id     *int64
		}{{"device", u.DeviceID}, {"rack", u.RackID}, {"cable", u.CableID}} {
			if x.id != nil && ours(x.entity, *x.id) {
				r.problem("work_order", u.Title, "in_use", fmt.Sprintf("its step %d is about the example's %s with id %d", u.Seq, x.entity, *x.id))
			}
		}
	}
	// An address set aside for a device loses its device.
	reservations, err := st.ListReservations(ctx, tx)
	if err != nil {
		return err
	}
	for _, x := range reservations {
		if x.DeviceID != nil && ours("device", *x.DeviceID) && !ours("reservation", x.ID) {
			r.problem("reservation", x.Address, "in_use", fmt.Sprintf("it is set aside for the example's device %s", x.DeviceName))
		}
	}
	// A device's own credential goes with the device.
	creds, err := st.ListDeviceCredentials(ctx, tx)
	if err != nil {
		return err
	}
	for _, c := range creds {
		if ours("device", c.DeviceID) && !ours("credential", c.CredentialID) {
			r.problem("device", c.DeviceName, "in_use", fmt.Sprintf("it has the credential %s for %s, which is not part of the example", c.CredentialName, c.Purpose))
		}
	}
	return r.powerCarried()
}

// problem adds a problem with a thing.
func (r *remover) problem(entity, key, code, message string) {
	r.res.Problems = append(r.res.Problems, Problem{Entity: entity, Key: key, Code: code, Message: message})
}

type remover struct {
	ctx context.Context
	env Env
	st  *store.Store
	tx  *sql.Tx
	res *Result
	// ours are the ids of the things being removed, by kind.
	ours map[string]map[int64]bool
}

// thing is what remove needs of a stored thing: its version, a name for people, and what it
// was, for the audit log.
type thing struct {
	version int64
	name    string
	before  any
}

// remove reads a thing and deletes it. Not found is fine: it was deleted already. A thing
// changed since it was made, or in use, is a problem.
func (r *remover) remove(it Item) error {
	entity, id := it.Entity, it.ID
	t, del, err := r.find(entity, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	c := r.res.Counts[entity]
	if c == nil {
		c = &Count{}
		r.res.Counts[entity] = c
	}
	// What stays is still counted, as skipped: a page that says how much of the example is
	// there counted a changed rack as gone.
	if it.Version > 0 && t.version != it.Version {
		r.problem(entity, t.name, "changed", "it was changed after the example was loaded")
		c.Skipped++
		return nil
	}
	if err := del(t.version); err != nil {
		var iu *store.InUseError
		if errors.As(err, &iu) {
			r.problem(entity, t.name, "in_use", inUse(iu))
			c.Skipped++
			return nil
		}
		return err
	}
	c.Deleted++
	return r.env.Audit(r.tx, entity, "delete", id, t.name, t.before, nil)
}

// find reads one thing of a kind, and gives the delete for it.
func (r *remover) find(entity string, id int64) (thing, func(version int64) error, error) {
	ctx, tx, st := r.ctx, r.tx, r.st
	switch entity {
	case "work_order":
		x, err := st.GetWorkOrder(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		// Its steps go with it.
		return thing{x.Version, x.Title, x.WorkOrderInput}, func(v int64) error { return st.DeleteWorkOrder(ctx, tx, id, v) }, nil
	case "rca":
		x, err := st.GetRCA(ctx, tx, id, "", true)
		if err != nil {
			return thing{}, nil, err
		}
		// Its timeline goes with it.
		return thing{x.Version, x.Title, x.RCAInput}, func(v int64) error { return st.DeleteRCA(ctx, tx, id, v) }, nil
	case "label_template":
		x, err := st.GetLabelTemplate(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		return thing{x.Version, x.Name, x.LabelTemplateInput}, func(v int64) error { return st.DeleteLabelTemplate(ctx, tx, id, v) }, nil
	case "rma":
		x, err := st.GetRMA(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		// Its notes go with it.
		return thing{x.Version, x.Name, x.RMAInput}, func(v int64) error { return st.DeleteRMA(ctx, tx, id, v) }, nil
	case "disposal":
		x, err := st.GetDisposal(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		return thing{x.Version, x.Name, x.DisposalInput}, func(v int64) error { return st.DeleteDisposal(ctx, tx, id, v) }, nil
	case "alert_channel":
		c, err := st.GetAlertChannel(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		return thing{c.Version, c.Name, c.AlertChannelFields}, func(v int64) error {
			// Its tickets are of nothing once it is gone, as nobody opened them.
			return errors.Join(st.DropChannelTickets(ctx, tx, id), st.DeleteAlertChannel(ctx, tx, id, v))
		}, nil
	case "cluster":
		x, err := st.GetCluster(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		// Its nodes are read again every minute, and which device each is goes with it.
		return thing{x.Version, x.Name, x.ClusterFields}, func(v int64) error { _, err := st.DeleteCluster(ctx, tx, id, v); return err }, nil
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
		return thing{x.Version, x.EndNames(" "), x}, func(v int64) error { return st.DeleteCable(ctx, tx, id, v) }, nil
	case "device":
		x, err := st.GetDevice(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		// Without its cables: the example's own cables are gone already, so a cable left is
		// someone's own, and it stops the removal instead of going with the device.
		return thing{x.Version, x.Name, x.DeviceInput}, func(v int64) error { return st.DeleteDevice(ctx, tx, id, v, false) }, nil
	case "device_model":
		x, err := st.GetStoredModel(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		name := strings.TrimSpace(x.Manufacturer + " " + x.Model)
		return thing{x.Version, name, x.DeviceModelInput}, func(v int64) error { return st.DeleteStoredModel(ctx, tx, id, v) }, nil
	case "firmware_want":
		x, err := st.GetFirmwareWant(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		name := strings.TrimSpace(x.Manufacturer + " " + x.Model)
		return thing{x.Version, name, x.FirmwareWantInput}, func(v int64) error { return st.DeleteFirmwareWant(ctx, tx, id, v) }, nil
	case "rack_reservation":
		x, err := st.GetRackReservation(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		return thing{x.Version, store.ReservationName(x), x.RackReservationInput}, func(v int64) error { return st.DeleteRackReservation(ctx, tx, id, v) }, nil
	case "spare":
		x, err := st.GetSpare(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		return thing{x.Version, strings.Trim(x.RoomName+"/"+x.Name, "/"), x.SpareInput}, func(v int64) error { return st.DeleteSpare(ctx, tx, id, v) }, nil
	case "credential_rule":
		x, err := st.GetCredentialRule(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		name := fmt.Sprintf("%s for %s where %s %s", x.CredentialName, x.Purpose, x.Match, x.Value)
		return thing{x.Version, strings.TrimSpace(name), x}, func(v int64) error { return st.DeleteCredentialRule(ctx, tx, id, v) }, nil
	case "gateway":
		x, err := st.GetGateway(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		return thing{x.Version, x.Name, x}, func(v int64) error { _, err := st.DeleteGateway(ctx, tx, id, v); return err }, nil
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
	case "team":
		x, err := st.GetTeamFields(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		return thing{x.Version, x.Name, x}, func(v int64) error { return st.DeleteTeam(ctx, tx, id, v) }, nil
	case "custom_field":
		x, err := st.GetCustomField(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		// Its values on the example's devices and racks went with them: one that is left is someone's own.
		return thing{x.Version, x.Name, x.CustomFieldInput}, func(v int64) error { _, err := st.DeleteCustomField(ctx, tx, id, v, false); return err }, nil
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
	// The chain of power is read in power.go; a kind removal does not know is not there to remove.
	return r.findPower(entity, id)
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
