package importer

// Following a source: a NetBox that is read again and again. What sets it apart from a file taken in
// once is that a person works on the same things here in between.
//
//   - A thing is known by what the source calls it inside (its ref, as device/74), so that one with
//     another name there is renamed here and not made a second time, and the other way round.
//   - Of every field the source fills, it is kept what the source said and what was stored then. A
//     field that is still as it was stored is the source's to change, or to empty once it says
//     nothing there any more. One that is not was changed by a person: it stays and is named, unless
//     the source is to win.
//   - A field that the source never filled is filled while it is empty here. A value that is there
//     already is a person's.
//   - Fields that make sense only together are one: the rack, unit, face and bay of a device.
//   - What the source has no more is named and stays. What a person deleted here is named and does
//     not come back, unless the source is to win.
//   - Each thing goes in whole or not at all, and one that is refused holds up no other, unless the
//     caller takes back everything when there is a problem.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Follow is what is known of a source from its runs before, and what comes out of this one.
type Follow struct {
	// Wins has the source's word stored also where a person changed it, and brings back what was
	// deleted here.
	Wins bool
	// Moved is a source whose address was changed since the last run. It is most often the same one
	// under another name, but it can be another, whose numbers mean other things: one that has not
	// the name it had is found by its name again.
	Moved bool
	// Items are the things the source had, by ref. Apply changes them; Changed and Dropped say which.
	Items map[string]*store.SourceItem
	// Has are the refs of everything the source has now, with what cannot be taken in. A kind alone, "tenant/", is one
	// whose list the source did not give: nothing is known to be gone of it.
	Has map[string]bool
	// Now is the time of the run.
	Now model.Millis

	// Changed are the items to store after the run, and Dropped the refs to forget.
	Changed map[string]bool
	Dropped []string
	// Report is what a person is told beside the counts and the problems.
	Report FollowReport
}

// mostNamed is how many things of one kind a report names; how many there are is said beside them.
const mostNamed = 1000

// FollowReport names what a run did and left, the first thousand of each.
type FollowReport struct {
	Changes      []NetBoxChange     `json:"changes" nullable:"false" doc:"What was created and changed, the first 1000."`
	ChangesTotal int                `json:"changes_total"`
	Kept         []NetBoxDifference `json:"kept" nullable:"false" doc:"Fields that were changed here and that NetBox has otherwise, the first 1000. They stay as they are here."`
	KeptTotal    int                `json:"kept_total"`
	Gone         []NetBoxLeft       `json:"gone" nullable:"false" doc:"What came from this NetBox and is not in it any more, the first 1000. Nothing is deleted here for it."`
	GoneTotal    int                `json:"gone_total"`
	Removed      []NetBoxLeft       `json:"removed" nullable:"false" doc:"What was deleted here and NetBox still has, the first 1000."`
	RemovedTotal int                `json:"removed_total"`
}

// NetBoxChange is one thing that a run created or changed.
type NetBoxChange struct {
	Entity string              `json:"entity" doc:"The kind of thing: site, room, role, team, rack, device, cable, prefix, reservation or device_model."`
	Key    string              `json:"key"`
	ID     int64               `json:"id" doc:"0 in a preview, for what would be created."`
	Did    string              `json:"did" enum:"created,updated"`
	Fields []NetBoxFieldChange `json:"fields,omitempty" doc:"What changed in it; left out for one that was created."`
}

// NetBoxFieldChange is one field before and after, as a person reads it.
type NetBoxFieldChange struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// NetBoxDifference is a field that a person changed here and the source has otherwise.
type NetBoxDifference struct {
	Entity string `json:"entity"`
	Key    string `json:"key"`
	ID     int64  `json:"id"`
	Field  string `json:"field"`
	Here   string `json:"here"`
	There  string `json:"there" doc:"What NetBox has."`
}

// NetBoxLeft is a thing that is on one side only.
type NetBoxLeft struct {
	Entity string       `json:"entity"`
	Key    string       `json:"key"`
	ID     int64        `json:"id,omitempty"`
	Since  model.Millis `json:"since,omitempty" doc:"When a run first missed it."`
}

// group is one field of a report, with the fields of the stored thing that it is made of. The first
// of them says whether there is anything there: a device without a rack has no place, whatever its face.
type group struct {
	name   string
	fields []string
	// empty is what the fields are once the source says nothing there any more. Without it they
	// stay: a device cannot be without a status.
	empty []string
}

// single is a field by itself.
func single(name, field string, empty ...string) group { return group{name, []string{field}, empty} }

// The fields a source can fill, by kind of thing.
var groups = map[string][]group{
	"site": {single("name", "name"), single("description", "description", `""`)},
	"room": {single("name", "name"), single("site", "site_id"), single("description", "description", `""`)},
	"role": {single("name", "name"), single("color", "color", `""`), single("description", "description", `""`)},
	"team": {single("name", "name"), single("description", "description", `""`)},
	"rack": {single("name", "name"), single("room", "room_id"), single("height_u", "height_u"), single("status", "status"),
		single("max_weight_kg", "max_weight_kg", "null"), single("description", "description", `""`), single("tags", "tags", `[]`),
		single("team", "team_id", "null")},
	"device": {single("name", "name"), single("role", "role_id", "null"), single("team", "team_id", "null"), single("status", "status"),
		{"place", []string{"rack_id", "position_u", "face", "bays", "bay"}, []string{"null", "null", `"front"`, "1", "1"}},
		single("height_u", "height_u"), single("full_depth", "full_depth"), single("weight_kg", "weight_kg", "null"),
		single("host_ip", "host_ip", "null"), single("bmc_address", "bmc_address", "null"),
		single("manufacturer", "recorded_manufacturer", `""`), single("model", "recorded_model", `""`), single("serial", "recorded_serial", `""`),
		single("asset_tag", "asset_tag", `""`), single("description", "description", `""`), single("tags", "tags", `[]`),
		single("panel_ports", "panel_ports", "null")},
	"cable": {single("a", "a"), single("b", "b", "null"), single("kind", "kind"), single("status", "status"), single("length_m", "length_m", "null"),
		single("color", "color", `""`), single("label", "label", `""`), single("description", "description", `""`)},
	"prefix": {single("cidr", "cidr"), {"vlan", []string{"vlan", "vlan_name"}, []string{"null", `""`}}, single("site", "site_id", "null"),
		single("description", "description", `""`)},
	"reservation": {single("address", "address"), single("name", "name", `""`), single("device", "device_id", "null"), single("description", "description", `""`)},
	// A NetBox says when a device type is no longer supported, and not when it stops being sold.
	"device_model": {single("manufacturer", "manufacturer", `""`), single("model", "model"), single("end_of_support", "end_of_support", "null"),
		single("part_number", "part_number", `""`), single("height_u", "height_u", "null"), single("full_depth", "full_depth", "null"),
		single("weight_kg", "weight_kg", "null"), single("airflow", "airflow", `""`)},
}

// tables are where the things of a source are, to see at once which of them are there and unchanged.
var tables = map[string]string{"site": "sites", "room": "rooms", "role": "device_roles", "team": "teams", "rack": "racks", "device": "devices",
	"cable": "cables", "prefix": "prefixes", "reservation": "ip_reservations", "device_model": "device_models", "custom_field": "custom_fields"}

// follower is the applier's side of following a source.
type follower struct {
	*Follow
	// versions are the versions of everything there of a kind, by id, as the run began.
	versions map[string]map[int64]int64
	// owner finds the item of a thing by its id.
	owner map[string]map[int64]*store.SourceItem
	// ids are the things of this run by the name the source has for them: here they may have another.
	// 0 is one that was deleted here or refused.
	ids map[string]int64
	// deleted are those of them that were deleted here.
	deleted map[string]bool
	// at is the ref of the thing that is being taken in.
	at string
}

// turns is what is kept while things that stand in each other's way are taken in together
// (tryTogether). A thing is known by its ref in a source that is followed, and by its place in the list
// (at) in a file that is taken in once.
type turns struct {
	at string
	// moving is set while they are only moved out of each other's way, and aside are those that were, as
	// they were before.
	moving bool
	aside  map[string]aside
	// gives and wants are what each thing that is set aside gives up and takes, as claims has them.
	gives, wants map[string][]string
}

// aside is a thing that gave up its name, its place or its ports for the time, as it was before.
type aside struct {
	entity      string
	id, version int64
	was         any
}

// asideOnce is a thing of a file taken in once that was set aside in this turn.
func (a *applier) asideOnce(entity string) (aside, bool) {
	x, ok := a.turns.aside[a.turns.at]
	return x, ok && a.f == nil && x.entity == entity
}

// giveWay has a thing of a file taken in once give up what the file has otherwise.
func (a *applier) giveWay(entity string, id, version int64, before, in any) error {
	was, now := fieldsOf(before), fieldsOf(in)
	var changes []NetBoxFieldChange
	for _, g := range a.groupsOf(entity) {
		if g.pick(was) != g.pick(now) {
			changes = append(changes, NetBoxFieldChange{Field: g.name})
		}
	}
	at := a.turns.at
	a.turns.gives[at], a.turns.wants[at] = claims(entity, was, changes), claims(entity, now, changes)
	return a.setAside(entity, at, id, version, before, changes)
}

func newFollower(f *Follow) *follower {
	w := &follower{Follow: f, versions: map[string]map[int64]int64{}, owner: map[string]map[int64]*store.SourceItem{}, ids: map[string]int64{}, deleted: map[string]bool{}}
	f.Changed = map[string]bool{}
	f.Report = FollowReport{Changes: []NetBoxChange{}, Kept: []NetBoxDifference{}, Gone: []NetBoxLeft{}, Removed: []NetBoxLeft{}}
	for _, it := range f.Items {
		if w.owner[it.Entity] == nil {
			w.owner[it.Entity] = map[int64]*store.SourceItem{}
		}
		w.owner[it.Entity][it.ItemID] = it
	}
	return w
}

// version is the version a thing had when the run began, 0 for one that is not there.
func (a *applier) version(entity string, id int64) (int64, error) {
	m := a.f.versions[entity]
	if m == nil {
		m = map[int64]int64{}
		rows, err := a.tx.QueryContext(a.ctx, "SELECT id, version FROM "+tables[entity])
		if err != nil {
			return 0, err
		}
		defer rows.Close()
		for rows.Next() {
			var id, v int64
			if err := rows.Scan(&id, &v); err != nil {
				return 0, err
			}
			m[id] = v
		}
		if err := rows.Err(); err != nil {
			return 0, err
		}
		a.f.versions[entity] = m
	}
	return m[id], nil
}

func nameKey(entity, key string) string { return entity + "\x00" + nocase(key) }

// know keeps which thing a name of the source is.
func (w *follower) know(entity, key string, id int64) { w.ids[nameKey(entity, key)] = id }

// named finds a thing by the name the source has for it. known is false for a name that is none of
// its things. An id of 0 is one that was deleted here, or that was refused.
func (a *applier) named(entity, key string) (id int64, known bool) {
	if a.f == nil {
		return 0, false
	}
	id, known = a.f.ids[nameKey(entity, key)]
	return id, known
}

// lost notes a thing that is part of one which is not here. When it was here itself, it went with
// the other as a person deleted that, and is no problem.
func (a *applier) lost(entity, key, field, what, name string) error {
	why := "it could not be taken in itself"
	if a.f.deleted[nameKey(what, name)] {
		why = errDeletedHere.Error()
		if it := a.f.Items[a.f.at]; it != nil {
			v, err := a.version(entity, it.ItemID)
			if err != nil {
				return err
			}
			if v == 0 {
				a.delete(entity, key)
				return nil
			}
		}
	}
	a.res.Problems = append(a.res.Problems, Problem{Entity: entity, Key: key, Field: field, Code: "not_found", Message: what + " " + strconv.Quote(name) + ": " + why, Value: name})
	return nil
}

// without is whether a thing points at one that was deleted here. It then goes in without it, and
// that is named as any other field that is otherwise here. there is what the source has.
func (a *applier) without(src *source, field, what, name, there string) bool {
	if a.f == nil || !a.f.deleted[nameKey(what, name)] {
		return false
	}
	src.said[field] = false
	src.lacks = append(src.lacks, NetBoxDifference{Field: field, There: there})
	return true
}

// item is what is known of a thing of the source, nil for one that is new.
func (a *applier) item(entity, key, ref string) *store.SourceItem {
	it := a.f.Items[ref]
	if it != nil && a.f.Moved && nocase(it.Key) != nocase(key) {
		delete(a.f.Items, ref)
		delete(a.f.owner[entity], it.ItemID)
		a.f.Dropped = append(a.f.Dropped, ref)
		return nil
	}
	return it
}

// settled is whether a thing is as the last run left it on both sides, so that there is nothing to
// do: an hourly run over ten thousand devices reads their versions at once, and not each device.
func (a *applier) settled(entity, key, ref string, doc any) (bool, error) {
	if a.f == nil {
		return false, nil
	}
	a.f.at = ref
	it := a.item(entity, key, ref)
	if it == nil || it.Differs || it.Source != a.sourceOf(doc) {
		return false, nil
	}
	v, err := a.version(entity, it.ItemID)
	if err != nil || v == 0 || v != it.Version {
		return false, err
	}
	a.f.know(entity, key, it.ItemID)
	a.f.back(it)
	a.count(entity).Unchanged++
	return true, nil
}

// back notes that a thing is in the source, also one that was not for a while.
func (w *follower) back(it *store.SourceItem) {
	if it.GoneAt != nil {
		it.GoneAt = nil
		w.Changed[it.Ref] = true
	}
}

// sourceOf is a thing as the source has it, as text to compare, with what the names in it stand for
// here. Replaced under its name in NetBox, a rack is another one for what stands in it, though the
// text of each device is the same.
func (a *applier) sourceOf(doc any) string {
	b, _ := json.Marshal(doc)
	to := func(entity, key string) {
		id, _ := a.named(entity, key)
		b = strconv.AppendInt(append(b, ' '), id, 10)
	}
	switch v := doc.(type) {
	case Room:
		to("site", v.Site)
	case Rack:
		to("room", v.Site+"/"+v.Room)
		to("team", deref(v.Team))
	case Device:
		to("rack", strings.Trim(v.Site+"/"+v.Room+"/"+v.Rack, "/"))
		to("role", v.Role)
		to("team", v.Team)
	case Cable:
		to("device", v.A.Device)
		if v.B != nil {
			to("device", v.B.Device)
		}
	case Prefix:
		to("site", v.Site)
	case Reservation:
		to("device", v.Device)
	}
	return string(b)
}

// errDeletedHere is a thing that came from the source and that a person deleted.
var errDeletedHere = errors.New("it was deleted here")

// lookup finds the thing that one of the source's is: the one it was the last time, else by its name.
func (a *applier) lookup(entity, key, ref string, byName func() (int64, error)) (int64, error) {
	if a.f == nil {
		// A cable is found by its first end, which one that was set aside has no more.
		if x, ok := a.asideOnce(entity); ok {
			return x.id, nil
		}
		return byName()
	}
	if x, ok := a.turns.aside[ref]; ok {
		return x.id, nil
	}
	it := a.item(entity, key, ref)
	if it != nil {
		v, err := a.version(entity, it.ItemID)
		if err != nil {
			return 0, err
		}
		if v != 0 {
			return it.ItemID, nil
		}
	}
	id, err := byName()
	switch {
	case err == nil:
		// One that is another thing of the same source is not this one: it would be given two names
		// in turn. When the source has that other one no more, this is what came in its place, as
		// for a device that was deleted there and made again.
		if other := a.f.owner[entity][id]; other != nil && other.Ref != ref && a.f.Has[other.Ref] {
			return 0, store.ErrNotFound
		}
		return id, nil
	case errors.Is(err, store.ErrNotFound) && it != nil && !a.f.Wins:
		return 0, errDeletedHere
	}
	return 0, err
}

// state is what the applier knew at a point of the run, to go back to.
type state struct {
	counts   map[string]Count
	problems int
	report   FollowReport
}

func (a *applier) state() state {
	s := state{counts: map[string]Count{}, problems: len(a.res.Problems)}
	if a.f != nil {
		s.report = a.f.Report
	}
	for k, c := range a.res.Counts {
		s.counts[k] = *c
	}
	return s
}

// backTo forgets what was counted and told since.
func (a *applier) backTo(s state) {
	if a.f != nil {
		a.f.Report = s.report
	}
	for k, c := range a.res.Counts {
		*c = s.counts[k]
	}
}

// whole takes one thing in whole or not at all, with what was made for it on the way. Without a
// source that is followed it is do alone, as there any problem takes everything back, unless the
// import is to go on without what it cannot take in: a rack made for a device that is then refused is
// one that nobody asked for.
func (a *applier) whole(do func() error) error {
	if a.f == nil && !a.opts.Partly {
		return do()
	}
	before := a.state()
	if err := a.st.AllOrNone(a.ctx, a.tx, func() (bool, error) {
		err := do()
		return len(a.res.Problems) == before.problems, err
	}); err != nil {
		return err
	}
	if len(a.res.Problems) > before.problems {
		a.backTo(before)
	}
	return nil
}

// held is a thing of a list that was refused because another one is in its way: its place in the
// list and what was wrong.
type held struct {
	at       int
	problems []Problem
}

// each takes in the things of a list, but for those that settled says are as they were.
//
// One that is refused because something is in its way gets another turn once the others are in: when a
// rack is put in order again in NetBox, or in a sheet, the place of one device is free only after the
// next one has moved, and two that change places are each in the other's way.
func each[T any](a *applier, list []T, settled func(T) (bool, error), take func(T) error) error {
	var waiting []held
	for i, v := range list {
		if done, err := settled(v); err != nil {
			return err
		} else if done {
			continue
		}
		n := len(a.res.Problems)
		if err := a.whole(func() error { return take(v) }); err != nil {
			return err
		}
		is := func(codes ...string) bool {
			return slices.ContainsFunc(a.res.Problems[n:], func(p Problem) bool { return slices.Contains(codes, p.Code) })
		}
		panel := slices.ContainsFunc(a.res.Problems[n:], func(p Problem) bool { return p.Entity == "device" && p.Field == "panel_ports" })
		switch {
		case (a.f != nil || a.opts.Mode == "update") && is("taken", "overlap"):
			waiting = append(waiting, held{i, slices.Clone(a.res.Problems[n:])})
			a.res.Problems = a.res.Problems[:n]
		case a.f == nil && !panel:
			// Of an import made once, any other problem stays: with one, nothing is stored.
		case panel:
			// A panel that has pairs now while its cables are still in the ports as NetBox named them
			// before: the cables come over in the ports of the pairs, and then it can have them. An
			// import made once too: one by 0.2.1, which read no pairs, left the cables so. The panel's
			// write refuses before it changes anything, so the turn it had left nothing to undo.
			a.res.Problems = a.res.Problems[:n]
			a.later = append(a.later, func() error {
				if done, err := settled(v); err != nil || done {
					return err
				}
				return a.whole(func() error { return take(v) })
			})
		case is("too_short"):
			// A rack that is lower now than the devices in it: they may come down in this run.
			a.res.Problems = a.res.Problems[:n]
			a.later = append(a.later, func() error {
				if done, err := settled(v); err != nil || done {
					return err
				}
				return a.whole(func() error { return take(v) })
			})
		}
	}
	refused, err := rearrange(a, list, waiting, settled, take)
	if err != nil {
		return err
	}
	for _, h := range refused {
		a.res.Problems = append(a.res.Problems, h.problems...)
	}
	return nil
}

// rearrange takes in the things of a list that stand in each other's way, and gives those that stay
// refused. All of them first give up what they are to lose, and then each takes what it gets. Where
// one is still refused, because what is in its way is none of them, it has to stay where it is, and
// that can be in the way of another: it is all taken back and done again without that one.
func rearrange[T any](a *applier, list []T, waiting []held, settled func(T) (bool, error), take func(T) error) ([]held, error) {
	var refused []held
	// Every turn loses one at least. A row of thousands that push each other along, with the last one
	// stuck, is given up after as many again as the whole list has.
	for left := 2*len(list) + 2000; len(waiting) > 0 && left > 0; left -= 2 * len(waiting) {
		stuck, err := tryTogether(a, list, waiting, settled, take)
		if err != nil {
			return nil, err
		}
		if len(stuck) == 0 {
			waiting = nil
			break
		}
		waiting = slices.DeleteFunc(slices.Clone(waiting), func(h held) bool {
			if stuck[h.at] {
				refused = append(refused, h)
			}
			return stuck[h.at]
		})
	}
	refused = append(refused, waiting...)
	slices.SortFunc(refused, func(x, y held) int { return x.at - y.at })
	return refused, nil
}

// tryTogether is one turn of rearrange: it gives the places in the list of those that are still
// refused, and leaves everything as it was when there are any.
func tryTogether[T any](a *applier, list []T, waiting []held, settled func(T) (bool, error), take func(T) error) (map[int]bool, error) {
	ctx, before, forget := a.ctx, a.state(), func() {}
	if f := a.f; f != nil {
		items, changed, ids, deleted, dropped := maps.Clone(f.Items), maps.Clone(f.Changed), maps.Clone(f.ids), maps.Clone(f.deleted), len(f.Dropped)
		owner := map[string]map[int64]*store.SourceItem{}
		for k, m := range f.owner {
			owner[k] = maps.Clone(m)
		}
		forget = func() {
			f.Items, f.Changed, f.ids, f.deleted, f.owner, f.Dropped = items, changed, ids, deleted, owner, f.Dropped[:dropped]
		}
	}
	stuck, refs := map[int]bool{}, map[int]string{}
	defer func() { a.ctx, a.turns = ctx, turns{} }()
	a.turns = turns{aside: map[string]aside{}, gives: map[string][]string{}, wants: map[string][]string{}}
	err := a.st.Rearrange(ctx, a.tx, func(ctx context.Context) (bool, error) {
		a.ctx = ctx
		for _, a.turns.moving = range []bool{true, false} {
			for _, h := range waiting {
				if stuck[h.at] {
					continue
				}
				if a.f != nil {
					// What is taken in is known by its ref, which settled notes.
					a.f.at = ""
					if _, err := settled(list[h.at]); err != nil {
						return false, err
					}
					refs[h.at] = a.f.at
				} else {
					refs[h.at] = strconv.Itoa(h.at)
					a.turns.at = refs[h.at]
				}
				n := len(a.res.Problems)
				if err := a.whole(func() error { return take(list[h.at]) }); err != nil {
					return false, err
				}
				if len(a.res.Problems) > n {
					stuck[h.at], a.res.Problems = true, a.res.Problems[:n]
				}
			}
		}
		return len(stuck) == 0, nil
	})
	if err != nil {
		return nil, err
	}
	// One that stays as it is keeps what it was to give up, and those that want it cannot have it
	// either: found now, and not one in each turn, which for a long row took seconds of a write.
	for more := len(stuck) > 0; more; {
		more = false
		held := map[string]bool{}
		for at := range stuck {
			for _, k := range a.turns.gives[refs[at]] {
				held[k] = true
			}
		}
		for _, h := range waiting {
			if !stuck[h.at] && slices.ContainsFunc(a.turns.wants[refs[h.at]], func(k string) bool { return held[k] }) {
				stuck[h.at], more = true, true
			}
		}
	}
	if len(stuck) > 0 {
		a.backTo(before)
		forget()
	}
	return stuck, nil
}

// alone are the columns in which no two things of a kind can have the same, by the field of a report
// that goes with them.
var alone = map[string]map[string]string{
	"site": {"name": "name"},
	"room": {"name": "name", "site": "name"},
	"role": {"name": "name"},
	"team": {"name": "name"},
	"rack": {"name": "name", "room": "name"},
	"device": {"name": "name", "place": "rack_id", "height_u": "rack_id", "full_depth": "rack_id",
		"host_ip": "host_ip", "bmc_address": "bmc_address"},
	"cable":       {"a": "port", "b": "port"},
	"prefix":      {"cidr": "cidr"},
	"reservation": {"address": "address"},
}

// claims are what a thing has of what no two things of a kind can have at once, as far as the changes
// touch it: its name where it is, an address, the ports of a cable, the units of a device. Two
// things with one claim in common cannot both have what they say.
func claims(entity string, fields map[string]json.RawMessage, changes []NetBoxFieldChange) []string {
	text := func(f string) string {
		var s string
		if json.Unmarshal(fields[f], &s) != nil {
			return string(fields[f])
		}
		return nocase(s)
	}
	var out []string
	seen := map[string]bool{}
	for _, c := range changes {
		column := alone[entity][c.Field]
		if column == "" || seen[column] {
			continue
		}
		seen[column] = true
		switch column {
		case "name":
			// A room's name is the site's own, and a rack's the room's.
			out = append(out, strings.Join([]string{entity, column, text("site_id"), text("room_id"), text("name")}, "\x00"))
		case "port":
			for _, side := range []string{"a", "b"} {
				var e model.CableEnd
				if json.Unmarshal(fields[side], &e) == nil && e.DeviceID != 0 {
					out = append(out, fmt.Sprintf("port\x00%d\x00%s", e.DeviceID, nocase(e.Port)))
				}
			}
		case "rack_id":
			var p struct {
				Rack   *int64 `json:"rack_id"`
				At     *int64 `json:"position_u"`
				Height int64  `json:"height_u"`
				Face   string `json:"face"`
				Full   bool   `json:"full_depth"`
				Bays   int64  `json:"bays"`
			}
			b, _ := json.Marshal(fields)
			// The nodes of a chassis share their units, which is more than a unit says.
			if json.Unmarshal(b, &p) != nil || p.Rack == nil || p.At == nil || p.Bays > 1 {
				continue
			}
			faces := []string{cmp.Or(p.Face, "front")}
			if p.Full {
				faces = []string{"front", "rear"}
			}
			for u := *p.At; u < *p.At+p.Height; u++ {
				for _, face := range faces {
					out = append(out, fmt.Sprintf("unit\x00%d\x00%d\x00%s", *p.Rack, u, face))
				}
			}
		default:
			if v := text(column); !bare(fields[column]) {
				out = append(out, column+"\x00"+v)
			}
		}
	}
	return out
}

// setAside has a thing give up what the changes to come take from it, and keeps how it was.
func (a *applier) setAside(entity, ref string, id, version int64, was any, changes []NetBoxFieldChange) error {
	a.turns.aside[ref] = aside{entity, id, version, was}
	for _, c := range changes {
		if column := alone[entity][c.Field]; column != "" {
			if err := a.st.SetAside(a.ctx, a.tx, tables[entity], column, id); err != nil {
				return err
			}
		}
	}
	return nil
}

// stored is a thing as the run found it, also while it is set aside.
func (a *applier) stored(ref string, id int64, current func(id int64) (int64, any, error)) (int64, any, error) {
	if x, ok := a.turns.aside[ref]; ok {
		return x.version, x.was, nil
	}
	return current(id)
}

// fieldsOf is an input as its JSON fields.
func fieldsOf(in any) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	b, _ := json.Marshal(in)
	_ = json.Unmarshal(b, &out)
	spread(out)
	return out
}

// pick is the value of a group as one text. Nothing, null and an empty text or list are the same: a
// field that is left out when it is empty is not another value.
func (g group) pick(fields map[string]json.RawMessage) string {
	var b strings.Builder
	for i, f := range g.fields {
		if i > 0 {
			b.WriteByte('\n')
		}
		if v := fields[f]; !bare(v) {
			b.Write(v)
		}
	}
	return b.String()
}

func bare(v json.RawMessage) bool {
	switch string(v) {
	case "", "null", `""`, "[]":
		return true
	}
	return false
}

// none is whether a group's value has nothing in its first field.
func (g group) none(v string) bool {
	first, _, _ := strings.Cut(v, "\n")
	return first == ""
}

// merge puts what the source says over what is stored, field by field, and writes the outcome into
// in, a pointer to the input that has the source's word already. said has the fields the source
// fills. It gives the changes and what is kept against the source, and the fields to remember.
func (a *applier) merge(entity string, it *store.SourceItem, current, in any, src source) ([]NetBoxFieldChange, []NetBoxDifference, map[string]store.SourceField, error) {
	now, want, said := fieldsOf(current), fieldsOf(in), src.said
	merged := fieldsOf(current)
	var changes []NetBoxFieldChange
	var kept []NetBoxDifference
	fields := map[string]store.SourceField{}
	for _, g := range a.groupsOf(entity) {
		was, known := it.Fields[g.name]
		if src.unfit[g.name] {
			// Where what it said went with the choice, it is the source's again once the field takes it: what somebody
			// put there instead is theirs.
			if known && !g.none(g.pick(now)) {
				fields[g.name] = was
			}
			continue
		}
		has, wants := g.pick(now), g.pick(want)
		set := func(to map[string]json.RawMessage) error {
			for i, f := range g.fields {
				merged[f] = to[f]
				if to[f] == nil {
					merged[f] = json.RawMessage("null")
					if g.empty != nil {
						merged[f] = json.RawMessage(g.empty[i])
					}
				}
			}
			from, err := a.text(g, now)
			if err != nil {
				return err
			}
			next, err := a.text(g, to)
			changes = append(changes, NetBoxFieldChange{Field: g.name, From: from, To: next})
			return err
		}
		switch {
		case !said[g.name] && !known:
			// Never the source's.
		case !said[g.name]:
			// It said something here once and says nothing now. What it wrote goes; what a person
			// wrote since is theirs from here on.
			if g.empty != nil && has == was.Stored && !g.none(has) {
				if err := set(map[string]json.RawMessage{}); err != nil {
					return nil, nil, nil, err
				}
			}
		case has == wants:
			fields[g.name] = store.SourceField{Said: wants, Stored: has}
		case known && wants == was.Said && has == was.Stored:
			// The store writes it in a form of its own; neither side changed.
			fields[g.name] = was
		case !known && (g.name == "name" || g.name == "a" || g.name == "b") && strings.EqualFold(has, wants):
			// The name or the port it was found by, in other letters.
			fields[g.name] = store.SourceField{Said: wants, Stored: has}
		case a.f.Wins, !known && g.none(has), known && has == was.Stored:
			if err := set(want); err != nil {
				return nil, nil, nil, err
			}
			fields[g.name] = store.SourceField{Said: wants}
		default:
			here, err := a.text(g, now)
			if err != nil {
				return nil, nil, nil, err
			}
			there, err := a.text(g, want)
			if err != nil {
				return nil, nil, nil, err
			}
			kept = append(kept, NetBoxDifference{Field: g.name, Here: here, There: there})
			if known {
				fields[g.name] = was
			}
		}
	}
	if entity == model.OfDevice || entity == model.OfRack {
		gathered(merged)
	}
	b, err := json.Marshal(merged)
	if err != nil {
		return nil, nil, nil, err
	}
	// Into an empty one: what is read into a value that is there keeps what the text leaves out, and
	// writes through its pointers.
	v := reflect.ValueOf(in).Elem()
	v.Set(reflect.Zero(v.Type()))
	return changes, kept, fields, json.Unmarshal(b, in)
}

// remember keeps what the source said of a thing and how it was stored, after it was created or
// changed, or found as it should be.
func (a *applier) remember(entity, key, ref string, id int64, doc any, version int64, stored any, fields map[string]store.SourceField, differs bool) {
	now := fieldsOf(stored)
	for _, g := range a.groupsOf(entity) {
		if f, ok := fields[g.name]; ok && f.Stored == "" {
			f.Stored = g.pick(now)
			fields[g.name] = f
		}
	}
	if fields == nil {
		fields = map[string]store.SourceField{}
	}
	next := &store.SourceItem{Ref: ref, Entity: entity, ItemID: id, Key: key, Source: a.sourceOf(doc), Version: version, Fields: fields, Differs: differs}
	if was := a.f.Items[ref]; was != nil && reflect.DeepEqual(was, next) {
		return
	}
	// What it takes the place of is not the source's any more.
	if other := a.f.owner[entity][id]; other != nil && other.Ref != ref {
		delete(a.f.Items, other.Ref)
		a.f.Dropped = append(a.f.Dropped, other.Ref)
	}
	if a.f.owner[entity] == nil {
		a.f.owner[entity] = map[int64]*store.SourceItem{}
	}
	a.f.Items[ref], a.f.owner[entity][id] = next, next
	a.f.Changed[ref] = true
}

// follow is put for a thing of a followed source that is there: id is the thing, in what the source
// has, with everything it does not say as it is stored.
func (a *applier) follow(entity, key string, src source, id int64, current func(id int64) (int64, any, error), update func(id, version int64) error, in any) (int64, string, error) {
	a.f.know(entity, key, id)
	version, before, err := a.stored(src.ref, id, current)
	if err != nil {
		return 0, "", a.fail(entity, key, err)
	}
	if src.turn != nil {
		src.turn(before)
	}
	it := a.f.Items[src.ref]
	if it == nil {
		it = &store.SourceItem{}
		// The one it takes the place of says what the source wrote.
		if other := a.f.owner[entity][id]; other != nil {
			it.Fields = other.Fields
		}
	}
	if a.opts.Mode != "update" {
		a.count(entity).Skipped++
		a.remember(entity, key, src.ref, id, src.doc, version, before, it.Fields, len(src.unfit) > 0)
		return id, skipped, nil
	}
	changes, kept, fields, err := a.merge(entity, it, before, in, src)
	if err != nil {
		return 0, "", err
	}
	if a.turns.moving {
		a.turns.gives[src.ref], a.turns.wants[src.ref] = claims(entity, fieldsOf(before), changes), claims(entity, fieldsOf(in), changes)
		return id, "", a.setAside(entity, src.ref, id, version, before, changes)
	}
	did := unchanged
	stored := before
	if len(changes) > 0 {
		if !a.valid(entity, key, in) {
			return 0, "", nil
		}
		if err := a.try(func() error { return update(id, version) }); err != nil {
			return 0, "", a.fail(entity, key, err)
		}
		if version, stored, err = current(id); err != nil {
			return 0, "", a.fail(entity, key, err)
		}
		did = updated
		a.count(entity).Updated++
		a.change(NetBoxChange{Entity: entity, Key: key, ID: id, Did: updated, Fields: changes})
		if err := a.env.Audit(a.tx, entity, "update", id, key, before, stored); err != nil {
			return 0, "", err
		}
	} else {
		a.count(entity).Unchanged++
	}
	for _, l := range src.lacks {
		i := slices.IndexFunc(a.groupsOf(entity), func(g group) bool { return g.name == l.Field })
		if l.Here, err = a.text(a.groupsOf(entity)[i], fieldsOf(stored)); err != nil {
			return 0, "", err
		}
		kept = append(kept, l)
	}
	a.keep(entity, key, id, kept)
	// One with a value that was left out is looked at again by every run: the field may take it by then.
	a.remember(entity, key, src.ref, id, src.doc, version, stored, fields, len(kept)+len(src.unfit) > 0)
	return id, did, nil
}

// keep names the fields that are not as the source has them.
func (a *applier) keep(entity, key string, id int64, kept []NetBoxDifference) {
	for _, d := range kept {
		d.Entity, d.Key, d.ID = entity, key, id
		if a.f.Report.KeptTotal++; len(a.f.Report.Kept) < mostNamed {
			a.f.Report.Kept = append(a.f.Report.Kept, d)
		}
	}
}

// born is what follows the making of a thing of a followed source.
func (a *applier) born(entity, key string, src source, id int64, current func(id int64) (int64, any, error), in any) error {
	version, stored, err := current(id)
	if err != nil {
		return err
	}
	want := fieldsOf(in)
	fields := map[string]store.SourceField{}
	for _, g := range a.groupsOf(entity) {
		if src.said[g.name] && !src.unfit[g.name] {
			fields[g.name] = store.SourceField{Said: g.pick(want)}
		}
	}
	a.f.know(entity, key, id)
	a.change(NetBoxChange{Entity: entity, Key: key, ID: id, Did: created})
	a.keep(entity, key, id, src.lacks)
	a.remember(entity, key, src.ref, id, src.doc, version, stored, fields, len(src.lacks)+len(src.unfit) > 0)
	return nil
}

func (a *applier) change(c NetBoxChange) {
	if a.f.Report.ChangesTotal++; len(a.f.Report.Changes) < mostNamed {
		a.f.Report.Changes = append(a.f.Report.Changes, c)
	}
}

// delete notes a thing that the source has and that was deleted here.
func (a *applier) delete(entity, key string) {
	a.f.know(entity, key, 0)
	a.f.deleted[nameKey(entity, key)] = true
	a.f.Report.RemovedTotal++
	if len(a.f.Report.Removed) < mostNamed {
		a.f.Report.Removed = append(a.f.Report.Removed, NetBoxLeft{Entity: entity, Key: key})
	}
}

// missing names what came from the source and is not in it any more.
func (a *applier) missing() error {
	var gone []*store.SourceItem
	for ref, it := range a.f.Items {
		if kind, _, _ := strings.Cut(ref, "/"); a.f.Has[ref] || a.f.Has[kind+"/"] {
			// Also what is there and could not be taken in this time.
			a.f.back(it)
			continue
		}
		v, err := a.version(it.Entity, it.ItemID)
		if err != nil {
			return err
		}
		// Deleted on both sides, or the room made here for racks that now have one of their own.
		if v == 0 || strings.HasSuffix(ref, mainRef) {
			a.f.Dropped = append(a.f.Dropped, ref)
			delete(a.f.Items, ref)
			continue
		}
		if it.GoneAt == nil {
			now := a.f.Now
			it.GoneAt = &now
			a.f.Changed[ref] = true
		}
		gone = append(gone, it)
	}
	// The latest first, and then by kind and name, so that two runs say the same.
	slices.SortFunc(gone, func(x, y *store.SourceItem) int {
		if *x.GoneAt != *y.GoneAt {
			return int(min(max(int64(*y.GoneAt)-int64(*x.GoneAt), -1), 1))
		}
		if x.Entity != y.Entity {
			return strings.Compare(x.Entity, y.Entity)
		}
		if model.NaturalLess(x.Key, y.Key) {
			return -1
		}
		return 1
	})
	for _, it := range gone {
		if a.f.Report.GoneTotal++; len(a.f.Report.Gone) < mostNamed {
			a.f.Report.Gone = append(a.f.Report.Gone, NetBoxLeft{Entity: it.Entity, Key: it.Key, ID: it.ItemID, Since: *it.GoneAt})
		}
	}
	return nil
}

// text is the value of a group for a person: names where the fields have ids.
func (a *applier) text(g group, fields map[string]json.RawMessage) (string, error) {
	name := func(query string, id json.RawMessage) (string, error) {
		n, err := strconv.ParseInt(string(id), 10, 64)
		if err != nil {
			return "", nil
		}
		var s string
		err = a.tx.QueryRowContext(a.ctx, query, n).Scan(&s)
		return s, err
	}
	v := fields[g.fields[0]]
	if bare(v) {
		return "", nil
	}
	switch g.name {
	case "site":
		return name("SELECT name FROM sites WHERE id = ?", v)
	case "room":
		return name("SELECT name FROM rooms WHERE id = ?", v)
	case "role":
		return name("SELECT name FROM device_roles WHERE id = ?", v)
	case "team":
		return name("SELECT name FROM teams WHERE id = ?", v)
	case "device":
		return name("SELECT name FROM devices WHERE id = ?", v)
	case "place":
		s, err := name("SELECT name FROM racks WHERE id = ?", v)
		if err != nil {
			return "", err
		}
		if u := fields["position_u"]; !bare(u) {
			s += " U" + string(u)
		}
		if n := fields["bays"]; !bare(n) && string(n) != "1" {
			s += " " + string(fields["bay"]) + "/" + string(n)
		}
		if string(fields["face"]) == `"rear"` {
			s += " rear"
		}
		return s, nil
	case "vlan":
		var n string
		_ = json.Unmarshal(fields["vlan_name"], &n)
		return strings.TrimSpace(string(v) + " " + n), nil
	case "a", "b":
		var e struct {
			DeviceID json.RawMessage `json:"device_id"`
			Port     string          `json:"port"`
		}
		if err := json.Unmarshal(v, &e); err != nil {
			return "", err
		}
		s, err := name("SELECT name FROM devices WHERE id = ?", e.DeviceID)
		return strings.TrimSpace(s + " " + e.Port), err
	case "tags":
		var tags []string
		if err := json.Unmarshal(v, &tags); err != nil {
			return "", err
		}
		return strings.Join(tags, ", "), nil
	}
	var s string
	if bytes.HasPrefix(v, []byte(`"`)) && json.Unmarshal(v, &s) == nil {
		return s, nil
	}
	return string(v), nil
}

// source is where a thing comes from: its ref, the thing as the source has it, and the fields that
// the source fills. It is empty for what comes from a file.
type source struct {
	ref  string
	doc  any
	said map[string]bool
	// unfit are the custom fields, as fields.KEY, in which the source has something that the field here does not take:
	// they stay as they are.
	unfit map[string]bool
	// lacks are the fields that point at something deleted here.
	lacks []NetBoxDifference
	// turn puts what the source has the way round that the stored thing is, for a thing that can be
	// said in two ways. It is called before the two are compared.
	turn func(stored any)
}

// says lists the fields that have something, from pairs of a name and a value.
func says(pairs ...any) map[string]bool {
	out := map[string]bool{}
	for i := 0; i < len(pairs); i += 2 {
		v := reflect.ValueOf(pairs[i+1])
		out[pairs[i].(string)] = v.IsValid() && !v.IsZero() && (v.Kind() != reflect.Slice || v.Len() > 0)
	}
	return out
}
