package importer

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/picture"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Options say how a file is taken in.
type Options struct {
	// Mode is create (add what is new, leave what exists alone) or update (also change what
	// exists to what the file says).
	Mode string `json:"mode" enum:"create,update" default:"create"`
	// DryRun works everything out and stores nothing: the result says what would happen.
	DryRun bool `json:"dry_run,omitempty"`
	// CreateMissing makes the sites, rooms, racks and roles that things in the file name but
	// that neither the file nor the installation has, instead of refusing those things.
	CreateMissing bool `json:"create_missing,omitempty"`
	// NewRoomSite is the site of the rooms that CreateMissing makes for things that name a room and no site: with several
	// sites none of them goes without saying.
	NewRoomSite string `json:"-"`
	// Partly keeps what could be taken in when other things could not.
	Partly bool `json:"-"`
	// Lenient is set for another DCIM, whose custom fields are its own: a value that the field here does not take is left
	// out and said in Result.Unfit, and the rest of its device or rack comes in.
	Lenient bool `json:"-"`
	// Follow is set for a source that is taken in again and again.
	Follow *Follow `json:"-"`
}

// Count is what happened to the things of one kind.
type Count struct {
	Created   int `json:"created"`
	Updated   int `json:"updated"`
	Unchanged int `json:"unchanged"`
	// Skipped are things that exist, left alone because the mode is create; in a removal, the
	// things of the example that it could not take out (changed since, or in use).
	Skipped int `json:"skipped"`
	// Deleted are things a removal took out.
	Deleted int `json:"deleted,omitempty"`
}

// Problem is one thing of the file that could not be taken in.
type Problem struct {
	Entity string `json:"entity" doc:"The kind of thing: site, room, rack, device, cable and so on."`
	// Key names it: its name, its place, or for a spreadsheet its row.
	Key string `json:"key"`
	// Row is said for each problem of a sheet, also of one that is known by the name of its device: whoever puts it
	// right has the sheet before them.
	Row     int    `json:"row,omitempty" doc:"The row of the sheet that it is about, for a spreadsheet."`
	Field   string `json:"field,omitempty"`
	Code    string `json:"code" doc:"not_found, ambiguous, taken, overlap, invalid, out_of_rack, too_short, in_use; of a cell of a sheet also not_number, not_units (no unit number and no units as 14-15), units_height (the units are more or fewer than the height) and duplicate."`
	Message string `json:"message"`
	// Value is the wrong value itself, for a problem about one: the page shows it beside its own
	// words, as the message's words are the schema's and do not say which value it was.
	Value string `json:"value,omitempty" doc:"The value that is not right, as the file or sheet had it: one refused, or a name that is not there or given twice; of an overlap what stands in the way."`
}

// Result is what an import did, or with DryRun what it would do.
type Result struct {
	// Applied is true when the changes were stored: there were no problems and it was not a
	// dry run. With any problem nothing is stored.
	Applied  bool              `json:"applied"`
	Counts   map[string]*Count `json:"counts"`
	Problems []Problem         `json:"problems" nullable:"false"`
	// Grown are the rooms that were there already and were made larger, for the racks this import
	// placed by itself: the counts say only that a room changed.
	Grown []Grown `json:"grown,omitempty" nullable:"false" doc:"Rooms made larger to hold the racks that were added to them."`
	// Filled is what new devices of a sheet got that the sheet does not say (models.go).
	Filled []Filled `json:"filled,omitempty" nullable:"false" doc:"What new devices of a spreadsheet got from what is known of their model, as the sheet does not say it: for each model how many of them, and which fields."`
	// Unfit says which custom fields and values of another DCIM were left out, with Options.Lenient.
	Unfit []Note `json:"-"`
	// NoToken are the secret stores that a file made or gave another address: a file has no token in it.
	NoToken []string `json:"no_token,omitempty" nullable:"false" doc:"Secret stores that have to be given their token now: new ones, and those whose address or way to sign in is another."`
}

// Grown is a room that an import made larger, with its size before and after.
type Grown struct {
	Room       string `json:"room"`
	WasWidthMM int64  `json:"was_width_mm"`
	WasDepthMM int64  `json:"was_depth_mm"`
	WidthMM    int64  `json:"width_mm"`
	DepthMM    int64  `json:"depth_mm"`
}

// Env is what an import needs from the server around it.
type Env struct {
	Store *store.Store
	// CheckSecret says whether a secret can be used (a private key that parses, with its
	// passphrase); Seal seals it for the credential with that id.
	CheckSecret func(kind, secret, passphrase string) error
	Seal        func(id int64, secret, passphrase string) ([]byte, error)
	// CheckStore checks a secret store as the form does, and writes its address the way it is kept. The
	// field that is wrong comes with what is wrong with it.
	CheckStore func(v *model.SecretStoreFields) (field, wrong string)
	// Audit records one change in the audit log, in the same write.
	Audit func(tx *sql.Tx, entity, action string, id int64, summary string, before, after any) error
	// Finish, when set, runs at the end of an import that is to be kept, in the same write.
	Finish func(tx *sql.Tx) error
}

// ErrUnknownFormat is a file that is not a dcimsum file, or of a version this build cannot read.
var ErrUnknownFormat = errors.New("not a dcimsum file of a version this build reads")

// CheckFormat refuses a document that is not one this build reads.
func CheckFormat(d *Document) error {
	if d.Format != Format || d.Version != Version {
		return fmt.Errorf("%w: format %q, version %d", ErrUnknownFormat, d.Format, d.Version)
	}
	return nil
}

// Apply takes a document into the database in tx. It goes on past a thing it cannot take in,
// so that the result lists every problem at once; the caller rolls tx back when there is any
// problem, or when it is a dry run. Only a failure of the database itself is returned as an
// error.
func Apply(ctx context.Context, env Env, tx *sql.Tx, d *Document, opts Options) (*Result, error) {
	if opts.Mode == "" {
		opts.Mode = "create"
	}
	// What drift and issues say of the devices follows from all of the file at once, and is worked out
	// when the rest is in.
	gathering, recheck := env.Store.GatherRechecks(ctx)
	a := &applier{ctx: gathering, env: env, st: env.Store, tx: tx, opts: opts,
		res: &Result{Counts: map[string]*Count{}, Problems: []Problem{}}, placed: map[int64]*slots{}, madeRooms: map[int64]bool{}, madeObjects: map[string]int64{}}
	if opts.Follow != nil {
		a.f = newFollower(opts.Follow)
	}
	d.tidyNames()
	steps := []func(*Document) error{a.sites, a.rooms, a.roles, a.teams, a.fields, a.racks, a.roomObjects, a.secretStores, a.credentials, a.gateways, a.accessPaths,
		a.credentialRules, a.models, a.firmware, a.devices, a.rackReservations, a.cables, a.prefixes, a.reservations, a.spares, a.powerSources, a.powerPanels, a.powerCircuits, a.objectDevices}
	for _, step := range steps {
		if err := step(d); err != nil {
			return nil, err
		}
	}
	for _, again := range a.later {
		if err := again(); err != nil {
			return nil, err
		}
	}
	if err := a.growRooms(); err != nil {
		return nil, err
	}
	if a.f != nil {
		if err := a.missing(); err != nil {
			return nil, err
		}
	}
	a.tellUnfit()
	d.nameRows(a.res.Problems)
	a.res.Applied = (len(a.res.Problems) == 0 || opts.Partly) && !opts.DryRun
	if a.res.Applied {
		if err := recheck(tx); err != nil {
			return nil, err
		}
	}
	if a.res.Applied && env.Finish != nil {
		if err := env.Finish(tx); err != nil {
			return nil, err
		}
	}
	return a.res, nil
}

type applier struct {
	ctx  context.Context
	env  Env
	st   *store.Store
	tx   *sql.Tx
	opts Options
	res  *Result
	// placed tracks, per room, where the next rack made for a missing name goes.
	placed map[int64]*slots
	// madeRooms are the rooms that grow to hold their racks: those this import made without a
	// size (true), and rooms there already that it placed racks in by itself (false).
	madeRooms map[int64]bool
	// madeObjects are the floor objects this import made, by their keys: only those are tied to the
	// devices they stand for, as one there already is left as it is.
	madeObjects map[string]int64
	// later are things to take in again once the rest is in: a patch panel that has pairs now while
	// its cables are still in the ports as its source named them before, and of a followed source a
	// rack made lower than the devices in it are now, which the run may move down.
	later []func() error
	// book is what is known of the models of devices, read when the first of a sheet needs it, and units
	// are those that the rows of a sheet name, by rack.
	book  *store.ModelBook
	units map[string]map[int64]bool
	// custom are the custom fields there are, and passed those whose values are passed over: a field that could not be
	// made, or that somebody deleted here (fields.go).
	custom []model.CustomField
	passed map[string]bool
	// unfit are the values that were left out of the devices and racks of another DCIM, in the order they came.
	unfit []*unfitValue
	// turns are kept while things that stand in each other's way are taken in together.
	turns turns
	// f is set when a source is followed.
	f *follower
}

func (a *applier) count(entity string) *Count {
	c := a.res.Counts[entity]
	if c == nil {
		c = &Count{}
		a.res.Counts[entity] = c
	}
	return c
}

func (a *applier) problem(entity, key, field, code, message string) {
	a.res.Problems = append(a.res.Problems, Problem{Entity: entity, Key: key, Field: field, Code: code, Message: message})
}

// unknown notes a name that leads to nothing, or to more than one thing. The name goes with it on
// its own, so that the page can say which one in its own language.
func (a *applier) unknown(entity, key, field, what, name string, err error) {
	a.res.Problems = append(a.res.Problems, Problem{Entity: entity, Key: key, Field: field, Code: codeOf(err),
		Message: fmt.Sprintf("%s %q: %s", what, name, messageOf(err)), Value: name})
}

// fail turns an error of a store call into a problem of the thing, or returns it when it is a
// failure of the database: those stop the import.
func (a *applier) fail(entity, key string, err error) error {
	var fe *store.FieldError
	var iu *store.InUseError
	switch {
	case errors.As(err, &fe):
		a.problem(entity, key, fe.Field, fe.Code, fe.Detail)
		if names := make([]string, 0, len(fe.Blockers)); len(fe.Blockers) > 0 {
			for _, b := range fe.Blockers {
				names = append(names, b.Name)
			}
			a.res.Problems[len(a.res.Problems)-1].Value = strings.Join(names, ", ")
		}
	case errors.As(err, &iu):
		a.problem(entity, key, "", "in_use", iu.Error())
	case errors.Is(err, store.ErrNotFound):
		a.problem(entity, key, "", "not_found", "it is not there")
	case errors.Is(err, store.ErrAmbiguous):
		a.problem(entity, key, "", "ambiguous", "more than one matches")
	default:
		return err
	}
	return nil
}

// try is a store call that makes or changes a thing: refused, it becomes a problem of that thing,
// and the import goes on to find the others'.
func (a *applier) try(call func() error) error { return a.st.Try(a.ctx, a.tx, call) }

// valid checks a model input with the API's rules and notes what is wrong.
func (a *applier) valid(entity, key string, in any) bool {
	errs := check(in)
	for _, e := range errs {
		a.res.Problems = append(a.res.Problems, Problem{Entity: entity, Key: key, Field: e.Field, Code: "invalid", Message: e.Message, Value: valueText(e.Value)})
	}
	return len(errs) == 0
}

// valueText writes a value the schema refused as a person would type it: text as it is, a
// number without a fraction it does not have. A long one is cut, so that a problem list stays a
// list.
func valueText(v any) string {
	var s string
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		s = x
	case float64:
		s = strconv.FormatFloat(x, 'f', -1, 64)
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return ""
		}
		s = string(b)
	}
	if r := []rune(s); len(r) > 120 {
		s = string(r[:120]) + "..."
	}
	return s
}

// same says whether two inputs would store the same thing.
func same(x, y any) bool {
	bx, _ := json.Marshal(x)
	by, _ := json.Marshal(y)
	return string(bx) == string(by)
}

// What put did with a thing.
const (
	created   = "created"
	updated   = "updated"
	unchanged = "unchanged"
	skipped   = "skipped"
)

// put is the common path of a thing with a key: found, it is skipped (create mode), left as it
// is (no change), or updated; not found, it is created. It returns the thing's id and what it
// did; an id of 0 means the thing has a problem, noted in the result. input points at what create
// and update store: of a followed source, what people changed here goes into it first.
func (a *applier) put(entity, key string, src source, find func() (int64, error), create func() (int64, error),
	current func(id int64) (version int64, input any, err error), update func(id, version int64) error, input any) (int64, string, error) {
	id, err := find()
	if errors.Is(err, errDeletedHere) {
		a.delete(entity, key)
		return 0, "", nil
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		if a.f != nil {
			// Until it is there, what is part of it hears that it could not be taken in.
			a.f.know(entity, key, 0)
		}
		if a.turns.moving {
			return 0, "", nil
		}
		if !a.valid(entity, key, input) {
			return 0, "", nil
		}
		err := a.try(func() (err error) {
			id, err = create()
			return err
		})
		if err != nil {
			return 0, "", a.fail(entity, key, err)
		}
		a.count(entity).Created++
		if a.f != nil {
			if err := a.born(entity, key, src, id, current, input); err != nil {
				return 0, "", err
			}
		}
		return id, created, a.env.Audit(a.tx, entity, "create", id, key, nil, input)
	case err != nil:
		return 0, "", a.fail(entity, key, err)
	}
	if a.f != nil {
		return a.follow(entity, key, src, id, current, update, input)
	}
	if a.opts.Mode != "update" {
		a.count(entity).Skipped++
		return id, skipped, nil
	}
	version, before, err := current(id)
	if err != nil {
		return 0, "", a.fail(entity, key, err)
	}
	if x, ok := a.asideOnce(entity); ok {
		before = x.was
	} else if a.turns.moving {
		return id, "", a.giveWay(entity, id, version, before, input)
	}
	if same(before, input) {
		a.count(entity).Unchanged++
		return id, unchanged, nil
	}
	if !a.valid(entity, key, input) {
		return 0, "", nil
	}
	if err := a.try(func() error { return update(id, version) }); err != nil {
		return 0, "", a.fail(entity, key, err)
	}
	a.count(entity).Updated++
	return id, updated, a.env.Audit(a.tx, entity, "update", id, key, before, input)
}

func (a *applier) sites(d *Document) error {
	return each(a, d.Sites, func(s Site) (bool, error) { return a.settled("site", s.Name, s.Ref, s) }, func(s Site) error {
		in := model.SiteInput{Name: s.Name, Description: s.Description}
		src := source{ref: s.Ref, doc: s, said: says("name", s.Name, "description", s.Description)}
		_, _, err := a.put("site", s.Name, src,
			func() (int64, error) {
				return a.lookup("site", s.Name, s.Ref, func() (int64, error) { return a.st.SiteIDByName(a.ctx, a.tx, s.Name) })
			},
			func() (int64, error) { return a.st.CreateSite(a.ctx, a.tx, &in) },
			func(id int64) (int64, any, error) {
				v, err := a.st.GetSite(a.ctx, a.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return v.Version, v.SiteInput, nil
			},
			func(id, version int64) error { return a.st.UpdateSite(a.ctx, a.tx, id, version, &in) }, &in)
		return err
	})
}

// key is a room's name in the file, and in problems.
func (r *Room) key() string { return r.Site + "/" + r.Name }

func (k *Rack) key() string { return strings.Trim(k.Site+"/"+k.Room+"/"+k.Name, "/") }

func (c *Cable) key() string {
	in := model.CableInput{A: model.CableEnd{DeviceName: c.A.Device, Port: c.A.Port}}
	if c.B != nil {
		in.B = &model.CableEnd{DeviceName: c.B.Device, Port: c.B.Port}
	}
	return in.EndNames(" ")
}

// siteID finds a site, or makes it when missing names may be made. An empty name stands for the
// only site there is.
func (a *applier) siteID(entity, key, name string) (int64, error) {
	if name == "" {
		id, err := idOfOnly(a.ctx, a.tx, "SELECT id FROM sites")
		switch {
		case errors.Is(err, store.ErrNotFound):
			a.problem(entity, key, "site", "required", "there is no site yet: name one")
		case errors.Is(err, store.ErrAmbiguous):
			a.problem(entity, key, "site", "ambiguous", "there is more than one site: name one")
		case err != nil:
			return 0, err
		}
		return id, nil
	}
	if id, known := a.named("site", name); known {
		if id == 0 {
			return 0, a.lost(entity, key, "site", "site", name)
		}
		return id, nil
	}
	id, err := a.st.SiteIDByName(a.ctx, a.tx, name)
	if errors.Is(err, store.ErrNotFound) && a.opts.CreateMissing {
		in := model.SiteInput{Name: name}
		if !a.valid("site", name, &in) {
			return 0, nil
		}
		if err = a.try(func() (err error) {
			id, err = a.st.CreateSite(a.ctx, a.tx, &in)
			return err
		}); err != nil {
			return 0, a.fail("site", name, err)
		}
		a.count("site").Created++
		return id, a.env.Audit(a.tx, "site", "create", id, name, nil, in)
	}
	if err != nil {
		a.unknown(entity, key, "site", "site", name, err)
		return 0, nil
	}
	return id, nil
}

// siteOfNewRoom is the site that a room to be made is in: the one it is named with, or the one chosen for those named with
// none. That one has to be there. It is not of the file but typed beside it, and a slip in it made a site.
func (a *applier) siteOfNewRoom(entity, key, site string) (int64, error) {
	if site != "" || a.opts.NewRoomSite == "" {
		return a.siteID(entity, key, site)
	}
	id, err := a.st.SiteIDByName(a.ctx, a.tx, a.opts.NewRoomSite)
	if err != nil {
		a.unknown(entity, key, "site", "site", a.opts.NewRoomSite, err)
		return 0, nil
	}
	return id, nil
}

func (a *applier) rooms(d *Document) error {
	return each(a, d.Rooms, func(r Room) (bool, error) { return a.settled("room", r.key(), r.Ref, r) }, func(r Room) error {
		key := r.key()
		siteID, err := a.siteID("room", key, r.Site)
		if err != nil {
			return err
		}
		// A room of a site that is not there is a problem noted; the other rooms go on.
		if siteID == 0 {
			return nil
		}
		find := func() (int64, error) { return a.st.RoomIDByName(a.ctx, a.tx, r.Site, r.Name) }
		if a.f != nil {
			// The site may have another name here.
			find = func() (int64, error) {
				return a.lookup("room", key, r.Ref, func() (int64, error) {
					return idBy(a.ctx, a.tx, "SELECT id FROM rooms WHERE site_id = ? AND name = ?", siteID, r.Name)
				})
			}
		}
		in := model.RoomInput{SiteID: siteID, Name: r.Name, WidthMM: r.WidthMM, DepthMM: r.DepthMM, TileMM: orInt(r.TileMM, 600), Description: r.Description}
		sized := r.WidthMM > 0 && r.DepthMM > 0
		if !sized {
			// No size given: a new room starts at the common size and grows to hold its racks.
			in.WidthMM, in.DepthMM = orInt(r.WidthMM, 12000), orInt(r.DepthMM, 9000)
		}
		if id, err := find(); err == nil {
			// A room there already keeps the size and tiles the file leaves out: they are what
			// people drew, and a file from a source that does not know them must not undo it.
			v, err := a.st.GetRoom(a.ctx, a.tx, id)
			if err != nil {
				return err
			}
			if !sized {
				in.WidthMM, in.DepthMM = orInt(r.WidthMM, v.WidthMM), orInt(r.DepthMM, v.DepthMM)
			}
			in.TileMM = orInt(r.TileMM, v.TileMM)
		}
		src := source{ref: r.Ref, doc: r, said: says("name", r.Name, "site", siteID, "description", r.Description)}
		id, did, err := a.put("room", key, src, find,
			func() (int64, error) { return a.st.CreateRoom(a.ctx, a.tx, &in) },
			func(id int64) (int64, any, error) {
				v, err := a.st.GetRoom(a.ctx, a.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return v.Version, v.RoomInput, nil
			},
			func(id, version int64) error { return a.st.UpdateRoom(a.ctx, a.tx, id, version, &in) }, &in)
		if err != nil {
			return err
		}
		if !sized && did == created {
			a.madeRooms[id] = true
		}
		if id != 0 && r.Picture != nil {
			return a.picture(id, key, r.Picture)
		}
		return nil
	})
}

// laid is a picture as put compares it and the audit log keeps it: where it lies, and its file by
// what it is known by.
type laid struct {
	model.RoomPictureInput
	Hash string `json:"hash"`
}

// picture puts the file's picture under a room's plan.
func (a *applier) picture(roomID int64, key string, p *Picture) error {
	room, err := a.st.GetRoom(a.ctx, a.tx, roomID)
	if err != nil {
		return err
	}
	info, err := picture.Read(p.File)
	if err != nil {
		a.problem("room_picture", key, "file", "invalid", err.Error())
		return nil
	}
	in := laid{store.FitPicture(room, info.W, info.H), store.PictureHash(p.File)}
	for to, v := range map[*int64]*int64{&in.XMM: p.XMM, &in.YMM: p.YMM, &in.WidthMM: p.WidthMM, &in.Opacity: p.Opacity} {
		if v != nil {
			*to = *v
		}
	}
	_, _, err = a.put("room_picture", key, source{},
		func() (int64, error) {
			if room.Picture == nil {
				return 0, store.ErrNotFound
			}
			return roomID, nil
		},
		func() (int64, error) {
			return roomID, a.st.CreateRoomPicture(a.ctx, a.tx, roomID, p.File, &in.RoomPictureInput)
		},
		func(int64) (int64, any, error) {
			return room.Picture.Version, laid{room.Picture.RoomPictureInput, room.Picture.Hash}, nil
		},
		func(id, version int64) error {
			return a.st.UpdateRoomPicture(a.ctx, a.tx, id, version, p.File, &in.RoomPictureInput)
		}, &in)
	return err
}

// roomID finds a room, or makes it when missing names may be made. An empty name stands for the
// only room there is (of the site, when the site is named).
func (a *applier) roomID(entity, key, site, room string) (int64, error) {
	if room == "" {
		q, args := "SELECT r.id FROM rooms r", []any{}
		if site != "" {
			q, args = "SELECT r.id FROM rooms r JOIN sites s ON s.id = r.site_id WHERE s.name = ?", []any{site}
		}
		id, err := idOfOnly(a.ctx, a.tx, q, args...)
		switch {
		case errors.Is(err, store.ErrNotFound):
			a.problem(entity, key, "room", "required", "there is no room yet: name one")
		case errors.Is(err, store.ErrAmbiguous):
			a.problem(entity, key, "room", "ambiguous", "there is more than one room: name one")
		case err != nil:
			return 0, err
		}
		return id, nil
	}
	if id, known := a.named("room", site+"/"+room); known {
		if id == 0 {
			return 0, a.lost(entity, key, "room", "room", site+"/"+room)
		}
		return id, nil
	}
	id, err := a.st.RoomIDByName(a.ctx, a.tx, site, room)
	if errors.Is(err, store.ErrNotFound) && a.opts.CreateMissing {
		siteID, err := a.siteOfNewRoom(entity, key, site)
		if err != nil || siteID == 0 {
			return 0, err
		}
		// A made room starts at a common size and grows to hold the racks made in it.
		in := model.RoomInput{SiteID: siteID, Name: room, WidthMM: 12000, DepthMM: 9000, TileMM: 600}
		if !a.valid("room", room, &in) {
			return 0, nil
		}
		if err = a.try(func() (err error) {
			id, err = a.st.CreateRoom(a.ctx, a.tx, &in)
			return err
		}); err != nil {
			return 0, a.fail("room", room, err)
		}
		a.madeRooms[id] = true
		a.count("room").Created++
		return id, a.env.Audit(a.tx, "room", "create", id, room, nil, in)
	}
	if err != nil {
		a.unknown(entity, key, "room", "room", strings.Trim(site+"/"+room, "/"), err)
		return 0, nil
	}
	return id, nil
}

func (a *applier) roles(d *Document) error {
	return each(a, d.Roles, func(r Role) (bool, error) { return a.settled("role", r.Name, r.Ref, r) }, func(r Role) error {
		in := model.DeviceRoleInput{Name: r.Name, Color: r.Color, Description: r.Description}
		src := source{ref: r.Ref, doc: r, said: says("name", r.Name, "color", r.Color, "description", r.Description)}
		_, _, err := a.put("role", r.Name, src,
			func() (int64, error) {
				return a.lookup("role", r.Name, r.Ref, func() (int64, error) { return a.st.RoleIDByName(a.ctx, a.tx, r.Name) })
			},
			func() (int64, error) { return a.st.CreateRole(a.ctx, a.tx, &in) },
			func(id int64) (int64, any, error) {
				v, err := a.st.GetRole(a.ctx, a.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return v.Version, v.DeviceRoleInput, nil
			},
			func(id, version int64) error { return a.st.UpdateRole(a.ctx, a.tx, id, version, &in) }, &in)
		return err
	})
}

// roleID finds a role, or makes it when missing names may be made.
func (a *applier) roleID(entity, key, name string) (int64, error) {
	if id, known := a.named("role", name); known {
		if id == 0 {
			return 0, a.lost(entity, key, "role", "role", name)
		}
		return id, nil
	}
	id, err := a.st.RoleIDByName(a.ctx, a.tx, name)
	if errors.Is(err, store.ErrNotFound) && a.opts.CreateMissing {
		in := model.DeviceRoleInput{Name: name}
		if !a.valid("role", name, &in) {
			return 0, nil
		}
		if err = a.try(func() (err error) {
			id, err = a.st.CreateRole(a.ctx, a.tx, &in)
			return err
		}); err != nil {
			return 0, a.fail("role", name, err)
		}
		a.count("role").Created++
		return id, a.env.Audit(a.tx, "role", "create", id, name, nil, in)
	}
	if err != nil {
		a.unknown(entity, key, "role", "role", name, err)
		return 0, nil
	}
	return id, nil
}

func (a *applier) teams(d *Document) error {
	return each(a, d.Teams, func(t Team) (bool, error) { return a.settled("team", t.Name, t.Ref, t) }, func(t Team) error {
		find := func() (int64, error) {
			return a.lookup("team", t.Name, t.Ref, func() (int64, error) { return a.st.TeamIDByName(a.ctx, a.tx, t.Name) })
		}
		in := model.TeamFields{Name: t.Name, Mark: t.Mark, Description: t.Description}
		if id, err := find(); err == nil && t.Mark == "" {
			v, err := a.st.GetTeamFields(a.ctx, a.tx, id)
			if err != nil {
				return err
			}
			in.Mark = v.Mark
		}
		src := source{ref: t.Ref, doc: t, said: says("name", t.Name, "description", t.Description)}
		_, _, err := a.put("team", t.Name, src, find,
			func() (int64, error) { return a.st.CreateTeam(a.ctx, a.tx, &model.TeamInput{TeamFields: in}) },
			func(id int64) (int64, any, error) {
				v, err := a.st.GetTeamFields(a.ctx, a.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return v.Version, v.TeamFields, nil
			},
			func(id, version int64) error { return a.st.UpdateTeamFields(a.ctx, a.tx, id, version, &in) }, &in)
		return err
	})
}

// teamID finds a team, or makes it when missing names may be made.
func (a *applier) teamID(entity, key, name string) (int64, error) {
	if id, known := a.named("team", name); known {
		if id == 0 {
			return 0, a.lost(entity, key, "team", "team", name)
		}
		return id, nil
	}
	id, err := a.st.TeamIDByName(a.ctx, a.tx, name)
	if errors.Is(err, store.ErrNotFound) && a.opts.CreateMissing {
		in := model.TeamFields{Name: name}
		if !a.valid("team", name, &in) {
			return 0, nil
		}
		if err = a.try(func() (err error) {
			id, err = a.st.CreateTeam(a.ctx, a.tx, &model.TeamInput{TeamFields: in})
			return err
		}); err != nil {
			return 0, a.fail("team", name, err)
		}
		a.count("team").Created++
		return id, a.env.Audit(a.tx, "team", "create", id, name, nil, in)
	}
	if err != nil {
		a.unknown(entity, key, "team", "team", name, err)
		return 0, nil
	}
	return id, nil
}

func (a *applier) racks(d *Document) error {
	// A rack that has to wait for another one keeps the place it was given.
	given := map[string][2]int64{}
	slot := func(k *Rack, roomID int64) (x, y int64, err error) {
		at := fmt.Sprint(roomID, " ", k.Ref)
		if p, ok := given[at]; ok && k.Ref != "" {
			return p[0], p[1], nil
		}
		x, y, err = a.slot(roomID)
		given[at] = [2]int64{x, y}
		return x, y, err
	}
	return each(a, d.Racks, func(k Rack) (bool, error) { return a.settled("rack", k.key(), k.Ref, k) }, func(k Rack) error {
		key := k.key()
		roomID, err := a.roomID("rack", key, k.Site, k.Room)
		if err != nil {
			return err
		}
		// A rack of a room that is not there is a problem noted; the other racks go on.
		if roomID == 0 {
			return nil
		}
		find := func() (int64, error) { return a.st.RackIDByName(a.ctx, a.tx, k.Site, k.Room, k.Name) }
		if a.f != nil {
			// The room and its site may have other names here.
			find = func() (int64, error) {
				return a.lookup("rack", key, k.Ref, func() (int64, error) {
					return idBy(a.ctx, a.tx, "SELECT id FROM racks WHERE room_id = ? AND name = ?", roomID, k.Name)
				})
			}
		}
		// What the file leaves out takes the common values for a new rack. A rack there already
		// keeps its own: they are what people drew, and a file from a source that does not know
		// them (a sheet, NetBox) must not undo it.
		var was *model.Rack
		in := model.RackInput{RoomID: roomID, Name: k.Name, RowLabel: deref(k.RowLabel), Rotation: deref(k.Rotation),
			WidthMM: orInt(k.WidthMM, 600), DepthMM: orInt(k.DepthMM, 1200), HeightU: orInt(k.HeightU, 42),
			Status: orStr(k.Status, "active"), PowerBudgetW: limit(k.PowerBudgetW), MaxWeightKG: limit(k.MaxWeightKG), Description: k.Description, Tags: orTags(k.Tags), Locked: deref(k.Locked)}
		src := source{ref: k.Ref, doc: k, said: saysFields(says("name", k.Name, "room", roomID, "height_u", k.HeightU, "status", k.Status, "max_weight_kg", k.MaxWeightKG,
			"description", k.Description, "tags", k.Tags, "team", deref(k.Team)), k.Fields)}
		if k.Team != nil && *k.Team != "" && !a.without(&src, "team", "team", *k.Team, *k.Team) {
			id, err := a.teamID("rack", key, *k.Team)
			if err != nil || id == 0 {
				return err
			}
			in.TeamID = &id
		}
		stored, err := find()
		switch {
		case err == nil:
			v, err := a.st.GetStoredRack(a.ctx, a.tx, stored)
			if err != nil {
				return err
			}
			was = v
			in.XMM, in.YMM = v.XMM, v.YMM
			if k.RowLabel == nil {
				in.RowLabel = v.RowLabel
			}
			if k.Rotation == nil {
				in.Rotation = v.Rotation
			}
			if k.PowerBudgetW == nil {
				in.PowerBudgetW = v.PowerBudgetW
			}
			if k.MaxWeightKG == nil {
				in.MaxWeightKG = v.MaxWeightKG
			}
			in.WidthMM, in.DepthMM, in.HeightU = orInt(k.WidthMM, v.WidthMM), orInt(k.DepthMM, v.DepthMM), orInt(k.HeightU, v.HeightU)
			in.Status = orStr(k.Status, v.Status)
			if k.Locked == nil {
				in.Locked = v.Locked
			}
			if k.Team == nil {
				in.TeamID = v.TeamID
			}
			in.Fields = v.Fields
		case !errors.Is(err, store.ErrNotFound) && !errors.Is(err, errDeletedHere):
			return err
		}
		var good bool
		if in.Fields, src.unfit, good = a.valued("rack", key, model.OfRack, in.Fields, k.Fields); !good {
			return nil
		}
		if k.XMM != nil && k.YMM != nil {
			in.XMM, in.YMM = *k.XMM, *k.YMM
		} else if errors.Is(err, store.ErrNotFound) {
			if in.XMM, in.YMM, err = slot(&k, roomID); err != nil {
				return err
			}
		}
		update := func(id, version int64) (err error) {
			// Taken to another room, it stands where a new one would: its old place can be another
			// rack's there, or outside the room.
			if was != nil && in.RoomID != was.RoomID && (k.XMM == nil || k.YMM == nil) {
				if in.XMM, in.YMM, err = slot(&k, in.RoomID); err != nil {
					return err
				}
			}
			return a.st.UpdateRack(a.ctx, a.tx, id, version, &in)
		}
		_, _, err = a.put("rack", key, src, find,
			func() (int64, error) { return a.st.CreateRack(a.ctx, a.tx, &in) },
			func(id int64) (int64, any, error) {
				v, err := a.st.GetStoredRack(a.ctx, a.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return v.Version, v.RackInput, nil
			}, update, &in)
		return err
	})
}

// slots is where racks made for missing names go in a room: rows of ten, left to right, in a new
// row behind the racks already there, with an aisle between rows.
type slots struct {
	baseY int64
	n     int64
}

// slot is the next free place for a rack this import places itself: rows of ten, behind every
// rack already in the room. The room is then grown to hold it, if it has to.
func (a *applier) slot(roomID int64) (x, y int64, err error) {
	sl := a.placed[roomID]
	if sl == nil {
		var maxY sql.NullInt64
		if err := a.tx.QueryRowContext(a.ctx, "SELECT max(y_mm + depth_mm) FROM racks WHERE room_id = ?", roomID).Scan(&maxY); err != nil {
			return 0, 0, err
		}
		sl = &slots{baseY: 1200}
		if maxY.Valid {
			sl.baseY = maxY.Int64 + 1200
		}
		a.placed[roomID] = sl
	}
	x, y = 1200+(sl.n%10)*600, sl.baseY+(sl.n/10)*2400
	sl.n++
	if _, ok := a.madeRooms[roomID]; !ok {
		a.madeRooms[roomID] = false
	}
	return x, y, nil
}

// rackID finds a rack by whatever of its place is given, or makes it in the room when missing
// names may be made.
func (a *applier) rackID(entity, key, site, room, rack string) (int64, error) {
	if id, known := a.named("rack", strings.Trim(site+"/"+room+"/"+rack, "/")); known {
		if id == 0 {
			return 0, a.lost(entity, key, "rack", "rack", strings.Trim(site+"/"+room+"/"+rack, "/"))
		}
		return id, nil
	}
	id, err := a.st.RackIDByName(a.ctx, a.tx, site, room, rack)
	if errors.Is(err, store.ErrNotFound) && a.opts.CreateMissing {
		roomID, err := a.roomID(entity, key, site, room)
		if err != nil || roomID == 0 {
			return 0, err
		}
		x, y, err := a.slot(roomID)
		if err != nil {
			return 0, err
		}
		in := model.RackInput{RoomID: roomID, Name: rack, XMM: x, YMM: y,
			WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active", Tags: model.Tags{}}
		if !a.valid("rack", rack, &in) {
			return 0, nil
		}
		if err = a.try(func() (err error) {
			id, err = a.st.CreateRack(a.ctx, a.tx, &in)
			return err
		}); err != nil {
			return 0, a.fail("rack", rack, err)
		}
		a.count("rack").Created++
		return id, a.env.Audit(a.tx, "rack", "create", id, rack, nil, in)
	}
	if err != nil {
		a.unknown(entity, key, "rack", "rack", strings.Trim(site+"/"+room+"/"+rack, "/"), err)
		return 0, nil
	}
	return id, nil
}

// growRooms makes the rooms this import made big enough for the racks it put in them.
func (a *applier) growRooms() error {
	for id, made := range a.madeRooms {
		r, err := a.st.GetRoom(a.ctx, a.tx, id)
		if errors.Is(err, store.ErrNotFound) && (a.f != nil || a.opts.Partly) {
			// Made for a thing that was then refused, and taken back with it.
			continue
		}
		if err != nil {
			return err
		}
		var w, dp sql.NullInt64
		if err := a.tx.QueryRowContext(a.ctx, "SELECT max(x_mm + width_mm), max(y_mm + depth_mm) FROM racks WHERE room_id = ?", id).Scan(&w, &dp); err != nil {
			return err
		}
		in := r.RoomInput
		in.WidthMM, in.DepthMM = max(in.WidthMM, w.Int64+1200), max(in.DepthMM, dp.Int64+1200)
		if in != r.RoomInput {
			if err := a.st.UpdateRoom(a.ctx, a.tx, id, r.Version, &in); err != nil {
				return err
			}
			// A room that was there already changed: say so, in the counts and the log.
			if !made {
				a.count("room").Updated++
				a.res.Grown = append(a.res.Grown, Grown{Room: r.Name, WasWidthMM: r.WidthMM, WasDepthMM: r.DepthMM, WidthMM: in.WidthMM, DepthMM: in.DepthMM})
				if err := a.env.Audit(a.tx, "room", "update", id, r.Name, r.RoomInput, in); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (a *applier) roomObjects(d *Document) error {
	for _, o := range d.RoomObjects {
		key := fmt.Sprintf("%s/%s %s at %d,%d", o.Site, o.Room, o.Kind, o.XMM, o.YMM)
		roomID, err := a.roomID("room_object", key, o.Site, o.Room)
		if err != nil {
			return err
		}
		// An object of a room that is not there is a problem noted; the other objects go on.
		if roomID == 0 {
			continue
		}
		in := model.RoomObjectInput{RoomID: roomID, Kind: o.Kind, Label: o.Label, XMM: o.XMM, YMM: o.YMM, WMM: o.WMM, DMM: o.DMM, Rotation: o.Rotation, Locked: o.Locked, TextSize: orStr(o.TextSize, "normal")}
		// A floor object has no name; the same kind at the same place is the same object.
		var existing int64
		err = a.tx.QueryRowContext(a.ctx, "SELECT count(*) FROM room_objects WHERE room_id = ? AND kind = ? AND label = ? AND x_mm = ? AND y_mm = ?",
			roomID, o.Kind, o.Label, o.XMM, o.YMM).Scan(&existing)
		if err != nil {
			return err
		}
		if existing > 0 {
			a.count("room_object").Unchanged++
			continue
		}
		if !a.valid("room_object", key, &in) {
			continue
		}
		var id int64
		if err := a.try(func() (err error) {
			id, err = a.st.CreateRoomObject(a.ctx, a.tx, &in)
			return err
		}); err != nil {
			if err := a.fail("room_object", key, err); err != nil {
				return err
			}
			continue
		}
		a.madeObjects[o.made()] = id
		a.count("room_object").Created++
		if err := a.env.Audit(a.tx, "room_object", "create", id, key, nil, in); err != nil {
			return err
		}
	}
	return nil
}

// secretStores takes in the stores that credentials name. A token goes only where it was given for: one
// whose address or way to sign in is another in the file loses its token, and has it given anew.
func (a *applier) secretStores(d *Document) error {
	for _, v := range d.SecretStores {
		if a.env.CheckStore != nil {
			if field, wrong := a.env.CheckStore(&v); wrong != "" {
				a.problem("secret_store", v.Name, field, "invalid", wrong)
				continue
			}
		}
		other := false
		id, did, err := a.put("secret_store", v.Name, source{},
			func() (int64, error) { return a.st.SecretStoreIDByName(a.ctx, a.tx, v.Name) },
			func() (int64, error) { return a.st.CreateSecretStore(a.ctx, a.tx, &v) },
			func(id int64) (int64, any, error) {
				had, err := a.st.GetSecretStore(a.ctx, a.tx, id)
				if err != nil {
					return 0, nil, err
				}
				other = !had.SameDoor(&v)
				return had.Version, had.SecretStoreFields, nil
			},
			func(id, version int64) error { return a.st.UpdateSecretStore(a.ctx, a.tx, id, version, &v) }, v)
		if err != nil {
			return err
		}
		if did == updated && other {
			if err := a.st.SetSecretStoreSecret(a.ctx, a.tx, id, nil); err != nil {
				return err
			}
		}
		if did == created || did == updated && other {
			a.res.NoToken = append(a.res.NoToken, v.Name)
		}
	}
	return nil
}

// placeOf is where a file's credential has its secret, when it is not in the file.
func (a *applier) placeOf(c *Credential) (model.SecretPlace, bool, error) {
	if c.Store == "" {
		if c.Secret != "" {
			return model.SecretPlace{}, true, nil
		}
		// A file that says nothing of it, as one from before there were stores, changes nothing.
		id, err := a.st.CredentialIDByName(a.ctx, a.tx, c.Name)
		if errors.Is(err, store.ErrNotFound) {
			return model.SecretPlace{}, true, nil
		} else if err != nil {
			return model.SecretPlace{}, false, err
		}
		v, err := a.st.GetCredential(a.ctx, a.tx, id)
		if err != nil {
			return model.SecretPlace{}, false, err
		}
		return v.SecretPlace, true, nil
	}
	if c.Secret != "" {
		a.problem("credential", c.Name, "secret", "invalid", "the secret is in the store "+c.Store+"; the file cannot have one beside it")
		return model.SecretPlace{}, false, nil
	}
	if !strings.Contains(c.StorePath, "/") {
		a.problem("credential", c.Name, "store_path", "invalid", "give the secret with its mount in front, as secret/dc/bmc")
		return model.SecretPlace{}, false, nil
	}
	if c.StoreField == "" && !(c.Kind == "snmp_v3" && c.AuthProtocol == "") {
		a.problem("credential", c.Name, "store_field", "required", "say which field of it is the secret")
		return model.SecretPlace{}, false, nil
	}
	if c.Kind == "snmp_v3" && c.PrivProtocol != "" && c.PassphraseField == "" {
		a.problem("credential", c.Name, "store_passphrase_field", "required", "say which field of it is the privacy password")
		return model.SecretPlace{}, false, nil
	}
	id, err := a.st.SecretStoreIDByName(a.ctx, a.tx, c.Store)
	if err != nil {
		a.unknown("credential", c.Name, "store", "secret store", c.Store, err)
		return model.SecretPlace{}, false, nil
	}
	return model.SecretPlace{StoreID: &id, Path: c.StorePath, Field: c.StoreField, PassphraseField: c.PassphraseField}, true, nil
}

func (a *applier) credentials(d *Document) error {
	for _, c := range d.Credentials {
		place, ok, err := a.placeOf(&c)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		in := model.CredentialInput{Name: c.Name, Kind: c.Kind, Username: c.Username, Sudo: orStr(c.Sudo, "none"), Description: c.Description,
			AuthProtocol: c.AuthProtocol, PrivProtocol: c.PrivProtocol, Secret: c.Secret, Passphrase: c.Passphrase, SecretPlace: place}
		if c.Secret != "" {
			if err := a.env.CheckSecret(c.Kind, c.Secret, c.Passphrase); err != nil {
				a.problem("credential", c.Name, "secret", "invalid", err.Error())
				continue
			}
		}
		// The audit log never sees the secret.
		logged := in
		logged.Secret, logged.Passphrase = "", ""
		id, did, err := a.put("credential", c.Name, source{},
			func() (int64, error) { return a.st.CredentialIDByName(a.ctx, a.tx, c.Name) },
			func() (int64, error) { return a.st.CreateCredential(a.ctx, a.tx, &in) },
			func(id int64) (int64, any, error) {
				v, err := a.st.GetCredential(a.ctx, a.tx, id)
				if err != nil {
					return 0, nil, err
				}
				cur := model.CredentialInput{Name: v.Name, Kind: v.Kind, Username: v.Username, Sudo: v.Sudo, AuthProtocol: v.AuthProtocol, PrivProtocol: v.PrivProtocol, Description: v.Description, SecretPlace: v.SecretPlace}
				// A secret in the file is always a change: the stored one cannot be compared.
				if c.Secret != "" {
					cur.Secret = "\x00"
				}
				return v.Version, cur, nil
			},
			func(id, version int64) error { return a.st.UpdateCredential(a.ctx, a.tx, id, version, &in) }, &logged)
		if err != nil {
			return err
		}
		if place.StoreID != nil && did == updated {
			if err := a.st.ForgetCredentialSecret(a.ctx, a.tx, id); err != nil {
				return err
			}
		}
		// The secret is sealed with the credential's id bound in, so it goes in after the row.
		if c.Secret != "" && (did == created || did == updated) {
			sealed, err := a.env.Seal(id, c.Secret, c.Passphrase)
			if err != nil {
				return err
			}
			if err := a.st.SetCredentialSecret(a.ctx, a.tx, id, sealed); err != nil {
				return err
			}
		}
	}
	return nil
}

// credentialID finds a credential by name.
func (a *applier) credentialID(entity, key, field, name string) int64 {
	id, err := a.st.CredentialIDByName(a.ctx, a.tx, name)
	if err != nil {
		a.unknown(entity, key, field, "credential", name, err)
		return 0
	}
	return id
}

func (a *applier) gateways(d *Document) error {
	for _, g := range d.Gateways {
		_, _, err := a.put("gateway", g.Name, source{},
			func() (int64, error) { return a.st.GatewayIDByName(a.ctx, a.tx, g.Name) },
			func() (int64, error) { return a.st.CreateGateway(a.ctx, a.tx, &g) },
			func(id int64) (int64, any, error) {
				v, err := a.st.GetGateway(a.ctx, a.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return v.Version, v.GatewayInput, nil
			},
			func(id, version int64) error { return a.st.UpdateGateway(a.ctx, a.tx, id, version, &g) }, g)
		if err != nil {
			return err
		}
	}
	return nil
}

// gatewayOf is the gateway that a file's path begins at, and whether it could be told.
func (a *applier) gatewayOf(p *AccessPath) (*int64, bool, error) {
	if p.Gateway == nil {
		id, err := a.st.AccessPathIDByName(a.ctx, a.tx, p.Name)
		if errors.Is(err, store.ErrNotFound) {
			return nil, true, nil
		} else if err != nil {
			return nil, false, err
		}
		v, err := a.st.GetAccessPath(a.ctx, a.tx, id)
		if err != nil {
			return nil, false, err
		}
		return v.GatewayID, true, nil
	}
	if *p.Gateway == "" {
		return nil, true, nil
	}
	id, err := a.st.GatewayIDByName(a.ctx, a.tx, *p.Gateway)
	if err != nil {
		a.unknown("access_path", p.Name, "gateway", "gateway", *p.Gateway, err)
		return nil, false, nil
	}
	return &id, true, nil
}

func (a *applier) accessPaths(d *Document) error {
	for _, p := range d.AccessPaths {
		in := model.AccessPathInput{Name: p.Name, Description: p.Description, Hops: []model.Hop{}}
		var ok bool
		var err error
		if in.GatewayID, ok, err = a.gatewayOf(&p); err != nil {
			return err
		}
		for i, h := range p.Hops {
			id := a.credentialID("access_path", p.Name, fmt.Sprintf("hops[%d].credential", i), h.Credential)
			ok = ok && id != 0
			in.Hops = append(in.Hops, model.Hop{Host: h.Host, Port: orInt(h.Port, 22), CredentialID: id})
		}
		if !ok {
			continue
		}
		_, _, err = a.put("access_path", p.Name, source{},
			func() (int64, error) { return a.st.AccessPathIDByName(a.ctx, a.tx, p.Name) },
			func() (int64, error) { return a.st.CreateAccessPath(a.ctx, a.tx, &in) },
			func(id int64) (int64, any, error) {
				v, err := a.st.GetAccessPath(a.ctx, a.tx, id)
				if err != nil {
					return 0, nil, err
				}
				cur := v.AccessPathInput
				for i := range cur.Hops {
					cur.Hops[i].CredentialName = ""
				}
				return v.Version, cur, nil
			},
			func(id, version int64) error { return a.st.UpdateAccessPath(a.ctx, a.tx, id, version, &in) }, &in)
		if err != nil {
			return err
		}
	}
	return nil
}

func (a *applier) credentialRules(d *Document) error {
	for _, r := range d.CredentialRules {
		key := fmt.Sprintf("%s for %s where %s %s", r.Credential, r.Purpose, r.Match, r.Value)
		credID := a.credentialID("credential_rule", key, "credential", r.Credential)
		if credID == 0 {
			continue
		}
		value := r.Value
		// The file names the role or the room; the rule stores its id.
		switch r.Match {
		case "role":
			id, err := a.roleID("credential_rule", key, r.Value)
			if err != nil {
				return err
			}
			if id == 0 {
				continue
			}
			value = strconv.FormatInt(id, 10)
		case "room":
			site, room, _ := strings.Cut(r.Value, "/")
			if room == "" {
				site, room = "", site
			}
			id, err := a.roomID("credential_rule", key, site, room)
			if err != nil {
				return err
			}
			if id == 0 {
				continue
			}
			value = strconv.FormatInt(id, 10)
		}
		in := model.CredentialRuleInput{CredentialID: credID, Purpose: r.Purpose, Match: r.Match, Value: value, Priority: r.Priority}
		_, _, err := a.put("credential_rule", key, source{},
			func() (int64, error) {
				return idBy(a.ctx, a.tx, "SELECT id FROM credential_rules WHERE credential_id = ? AND purpose = ? AND match = ? AND value = ?",
					credID, r.Purpose, r.Match, value)
			},
			func() (int64, error) { return a.st.CreateCredentialRule(a.ctx, a.tx, &in) },
			func(id int64) (int64, any, error) {
				v, err := a.st.GetCredentialRule(a.ctx, a.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return v.Version, v.CredentialRuleInput, nil
			},
			func(id, version int64) error { return a.st.UpdateCredentialRule(a.ctx, a.tx, id, version, &in) }, &in)
		if err != nil {
			return err
		}
	}
	return nil
}

// pathID finds an access path by name; empty is none.
func (a *applier) pathID(entity, key, field, name string) (*int64, bool) {
	if name == "" {
		return nil, true
	}
	id, err := a.st.AccessPathIDByName(a.ctx, a.tx, name)
	if err != nil {
		a.unknown(entity, key, field, "access path", name, err)
		return nil, false
	}
	return &id, true
}

func (a *applier) devices(d *Document) error {
	// A name the file gives more than one device: the second was dropped (create) or took the
	// place of the first (update) without a word. Names are compared as the store compares them,
	// without case.
	names := map[string]int{}
	for _, v := range d.Devices {
		names[nocase(v.Name)]++
	}
	a.noteUnits(d.Devices)
	said := map[string]bool{}
	settled := func(v Device) (bool, error) {
		if names[nocase(v.Name)] > 1 {
			return false, nil
		}
		return a.settled("device", v.Name, v.Ref, v)
	}
	return each(a, d.Devices, settled, func(v Device) error {
		if n := names[nocase(v.Name)]; n > 1 {
			// Said once for the name, and none of them goes in.
			if !said[nocase(v.Name)] {
				a.problem("device", v.Name, "name", "duplicate", fmt.Sprintf("the file has %d devices of this name", n))
			}
			said[nocase(v.Name)] = true
			return nil
		}
		return a.device(v)
	})
}

// saysOf are the fields that a source fills of a device, as groups calls them.
func (v *Device) saysOf() map[string]bool {
	has := func(field string) bool { return v.Has == nil || v.Has[field] }
	return saysFields(map[string]bool{"name": true, "role": has("role") && v.Role != "", "team": has("team") && v.Team != "", "status": has("status") && v.Status != "",
		"place": has("rack") && v.Rack != "", "height_u": has("height_u") && v.HeightU != nil, "full_depth": has("full_depth") && v.FullDepth != nil, "weight_kg": has("weight_kg") && v.WeightKG != nil,
		"host_ip": has("host_ip") && v.HostIP != "", "bmc_address": has("bmc_address") && v.BMCAddress != "",
		"manufacturer": has("manufacturer") && v.Manufacturer != "", "model": has("model") && v.Model != "", "serial": has("serial") && v.Serial != "",
		"asset_tag": has("asset_tag") && v.AssetTag != "", "description": has("description") && v.Description != "", "tags": has("tags") && len(v.Tags) > 0,
		"panel_ports": has("panel_ports") && v.PanelPorts != nil}, v.Fields)
}

func (a *applier) device(v Device) error {
	key := v.Name
	id, err := a.lookup("device", key, v.Ref, func() (int64, error) { return a.st.DeviceIDByName(a.ctx, a.tx, v.Name) })
	if errors.Is(err, errDeletedHere) {
		a.delete("device", key)
		return nil
	}
	exists := err == nil
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if exists && a.opts.Mode != "update" && a.f == nil {
		a.count("device").Skipped++
		return nil
	}
	var src source
	if a.f != nil {
		src = source{ref: v.Ref, doc: v, said: v.saysOf()}
		a.f.know("device", key, id)
	}
	// A new device starts from the API's defaults; an update from what is stored, and only the
	// fields the file has are changed.
	in := model.DeviceInput{Kind: "server", Status: "active", HeightU: 1, Face: "front", FullDepth: true, Bays: 1, Bay: 1, PDUPhases: 1, SSHPort: 22,
		BMCProtocol: "auto", BMCTLS: "pin", CollectEnabled: true, Tags: model.Tags{}}
	var before *model.Device
	if exists {
		if before, err = a.st.GetStoredDevice(a.ctx, a.tx, id); err != nil {
			return err
		}
		if x, ok := a.asideOnce("device"); ok {
			before.DeviceInput = x.was.(model.DeviceInput)
		} else if a.f != nil {
			if x, ok := a.turns.aside[v.Ref]; ok {
				before.DeviceInput = x.was.(model.DeviceInput)
			}
		}
		in = before.DeviceInput
	} else if a.turns.moving {
		return nil
	}
	has := func(field string) bool { return v.Has == nil || v.Has[field] }
	in.Name = v.Name
	// A guessed kind is for a new device: one there already keeps the kind people gave it.
	if has("kind") && v.Kind != "" && (!exists || !v.KindGuessed) {
		in.Kind = v.Kind
	}
	if has("status") && v.Status != "" {
		in.Status = v.Status
	}
	ok := true
	if has("role") {
		in.RoleID = nil
		if v.Role != "" && !a.without(&src, "role", "role", v.Role, v.Role) {
			rid, err := a.roleID("device", key, v.Role)
			if err != nil {
				return err
			}
			ok = ok && rid != 0
			in.RoleID = &rid
		}
	}
	if has("team") {
		in.TeamID = nil
		if v.Team != "" && !a.without(&src, "team", "team", v.Team, v.Team) {
			id, err := a.teamID("device", key, v.Team)
			if err != nil {
				return err
			}
			ok = ok && id != 0
			in.TeamID = &id
		}
	}
	// The place changes only when the file names a rack, or names none at all.
	if has("rack") {
		in.RackID = nil
		if v.Rack != "" && !a.without(&src, "place", "rack", strings.Trim(v.Site+"/"+v.Room+"/"+v.Rack, "/"), v.place()) {
			rid, err := a.rackID("device", key, v.Site, v.Room, v.Rack)
			if err != nil {
				return err
			}
			ok = ok && rid != 0
			in.RackID = &rid
		}
	}
	if v.row != 0 && in.TeamID != nil && in.RackID != nil && (before == nil || before.TeamID == nil) {
		// A sheet names the team of the rack for the devices in it as well: they stay of the one that their rack is of.
		k, err := a.st.GetStoredRack(a.ctx, a.tx, *in.RackID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		if err == nil && k.TeamID != nil && *k.TeamID == *in.TeamID {
			in.TeamID = nil
		}
	}
	if has("position_u") {
		in.PositionU = v.PositionU
	}
	if in.RackID == nil {
		in.PositionU = nil
	}
	if has("height_u") && v.HeightU != nil {
		in.HeightU = *v.HeightU
	}
	if has("face") && v.Face != "" {
		in.Face = v.Face
	}
	if has("full_depth") && v.FullDepth != nil {
		in.FullDepth = *v.FullDepth
	}
	if has("stand_side") {
		// An export leaves the usual out, and a file of everything says it by that.
		if in.StandSide = v.StandSide; in.StandSide == "" {
			in.StandSide = "auto"
		}
	}
	// The two are one value, said together: a file with neither leaves the bay as it is.
	if (has("bay") || has("bays")) && (v.Bays != 0 || v.Bay != 0) {
		in.Bays, in.Bay = max(v.Bays, 1), max(v.Bay, 1)
	}
	if has("weight_kg") {
		in.WeightKG = v.WeightKG
	}
	if has("host_ip") {
		in.HostIP = orNil(v.HostIP)
	}
	if has("ssh_port") && v.SSHPort != 0 {
		in.SSHPort = v.SSHPort
	}
	if has("access_path") {
		p, good := a.pathID("device", key, "access_path", v.AccessPath)
		ok, in.AccessPathID = ok && good, p
	}
	if has("bmc_address") {
		in.BMCAddress = orNil(v.BMCAddress)
	}
	if has("bmc_protocol") && v.BMCProtocol != "" {
		in.BMCProtocol = v.BMCProtocol
	}
	if has("bmc_tls") && v.BMCTLS != "" {
		in.BMCTLS = v.BMCTLS
	}
	if has("bmc_access_path") {
		p, good := a.pathID("device", key, "bmc_access_path", v.BMCAccessPath)
		ok, in.BMCAccessPathID = ok && good, p
	}
	if has("bmc_ssh_port") {
		in.BMCSSHPort = v.BMCSSHPort
	}
	if has("snmp_enabled") && v.SNMPEnabled != nil {
		in.SNMPEnabled = *v.SNMPEnabled
	}
	if has("snmp_address") {
		in.SNMPAddress = orNil(v.SNMPAddress)
	}
	if has("hostname") {
		in.RecordedHostname = v.Hostname
	}
	if has("manufacturer") {
		in.RecordedManufacturer = v.Manufacturer
	}
	if has("model") {
		in.RecordedModel = v.Model
	}
	if has("serial") {
		in.RecordedSerial = v.Serial
	}
	if has("asset_tag") {
		in.AssetTag = v.AssetTag
	}
	v.life(&in.DeviceLife, has)
	if has("description") {
		in.Description = v.Description
	}
	if has("tags") {
		in.Tags = orTags(v.Tags)
	}
	if has("collect_enabled") && v.CollectEnabled != nil {
		in.CollectEnabled = *v.CollectEnabled
	}
	if has("serial_log") {
		in.SerialLog = v.SerialLog
	}
	if has("collect_interval_min") {
		in.CollectIntervalMin = v.CollectIntervalMin
	}
	if has("pdu_volts") {
		in.PDUVolts = v.PDUVolts
	}
	if has("pdu_amps") {
		in.PDUAmps = v.PDUAmps
	}
	if has("pdu_phases") && v.PDUPhases != 0 {
		in.PDUPhases = v.PDUPhases
	}
	if has("pdu_outlets") {
		in.PDUOutlets = v.PDUOutlets
	}
	if has("power_inlets") {
		in.PowerInlets = v.PowerInlets
	}
	// Only a patch panel has pairs: a NetBox device that is one there and another kind here keeps
	// the kind people gave it, and no pairs.
	if has("panel_ports") && (in.Kind == "patch_panel" || !v.KindGuessed) {
		in.PanelPorts = v.PanelPorts
	}
	custom, unfit, good := a.valued("device", key, model.OfDevice, in.Fields, v.Fields)
	ok, in.Fields, src.unfit = ok && good, custom, unfit
	// What the sheet does not say of a new device is taken from its model.
	var filled []string
	if !exists && v.row > 0 {
		if filled, err = a.fillModel(&v, &in); err != nil {
			return err
		}
	}
	// As the store keeps it, so that a device of no height that a file or another DCIM has at a unit is
	// not changed again by every import.
	store.Standing(&in)
	// The device's own credentials, by name.
	creds := map[string]int64{}
	if has("credentials") {
		for purpose, name := range v.Credentials {
			if name == "" {
				creds[purpose] = 0
				continue
			}
			cid := a.credentialID("device", key, "credentials."+purpose, name)
			ok = ok && cid != 0
			creds[purpose] = cid
		}
	}
	if ok && exists && a.f != nil {
		_, _, err := a.follow("device", key, src, id, a.storedDevice, func(id, version int64) error {
			return a.updateDevice(id, version, key, &in, v.Force)
		}, &in)
		return err
	}
	if !ok || !a.valid("device", key, &in) {
		return nil
	}
	if a.turns.moving {
		return a.giveWay("device", id, before.Version, before.DeviceInput, in)
	}
	// The device's own credentials are a change of their own: a file can change only those.
	credsChanged := false
	var current map[string]string
	if len(creds) > 0 {
		if exists {
			if current, err = a.st.DeviceCredentialNamesOf(a.ctx, a.tx, id); err != nil {
				return err
			}
		}
		for purpose, name := range v.Credentials {
			credsChanged = credsChanged || current[purpose] != name
		}
	}
	switch {
	case !exists:
		// A device mounted over another on purpose, as the API allows, says so in the file.
		create := func() (err error) {
			id, err = a.st.CreateDevice(a.ctx, a.tx, &in, v.Force)
			return err
		}
		if err = a.try(create); err != nil {
			// The height was not the sheet's: where it does not fit, the device is one unit high, as it is for
			// a model nobody knows.
			if at := slices.Index(filled, "height_u"); at >= 0 && noRoom(err) {
				filled = slices.DeleteFunc(filled, func(f string) bool { return f == "height_u" || f == "full_depth" })
				in.HeightU, in.FullDepth = 1, true
				err = a.try(create)
			}
			if err != nil {
				return a.fail("device", key, err)
			}
		}
		a.count("device").Created++
		a.noteFilled(&in, filled)
		if a.f != nil {
			if err := a.born("device", key, src, id, a.storedDevice, &in); err != nil {
				return err
			}
		}
		if err := a.env.Audit(a.tx, "device", "create", id, key, nil, in); err != nil {
			return err
		}
	case same(before.DeviceInput, in) && !credsChanged:
		a.count("device").Unchanged++
		return nil
	case same(before.DeviceInput, in):
		a.count("device").Updated++
		if err := a.env.Audit(a.tx, "device", "update", id, key, nil, map[string]any{"credentials": v.Credentials}); err != nil {
			return err
		}
	default:
		if err := a.try(func() error { return a.updateDevice(id, before.Version, key, &in, v.Force) }); err != nil {
			return a.fail("device", key, err)
		}
		a.count("device").Updated++
		if err := a.env.Audit(a.tx, "device", "update", id, key, before.DeviceInput, in); err != nil {
			return err
		}
	}
	if !credsChanged {
		return nil
	}
	// An entry of its own beside the device's: which secret goes to a device is what the log is
	// read for, and the device's fields do not name it.
	if !exists || !same(before.DeviceInput, in) {
		was := map[string]string{}
		for purpose := range v.Credentials {
			was[purpose] = current[purpose]
		}
		if err := a.env.Audit(a.tx, "device", "credential", id, key, was, v.Credentials); err != nil {
			return err
		}
	}
	for purpose, cid := range creds {
		if err := a.try(func() error { return a.st.SetDeviceCredential(a.ctx, a.tx, id, purpose, cid) }); err != nil {
			if err := a.fail("device", key, err); err != nil {
				return err
			}
		}
	}
	return nil
}

// storedDevice is a device with its version, as follow compares it.
func (a *applier) storedDevice(id int64) (int64, any, error) {
	v, err := a.st.GetStoredDevice(a.ctx, a.tx, id)
	if err != nil {
		return 0, nil, err
	}
	return v.Version, v.DeviceInput, nil
}

// place is where a device is in the source's words.
func (v *Device) place() string {
	if v.PositionU == nil {
		return v.Rack
	}
	return v.Rack + " U" + strconv.FormatInt(*v.PositionU, 10)
}

// deviceID finds a device by name.
func (a *applier) deviceID(entity, key, field, name string) (int64, error) {
	if id, known := a.named("device", name); known {
		if id == 0 {
			return 0, a.lost(entity, key, field, "device", name)
		}
		return id, nil
	}
	id, err := a.st.DeviceIDByName(a.ctx, a.tx, name)
	if err != nil {
		a.unknown(entity, key, field, "device", name, err)
		return 0, nil
	}
	return id, nil
}

// updateDevice changes a device, with an entry for what its new kind makes it let go of: the circuit it
// was plugged into, and the objects of the plan that stood for it.
func (a *applier) updateDevice(id, version int64, name string, in *model.DeviceInput, force bool) error {
	was, err := a.st.GetStoredDevice(a.ctx, a.tx, id)
	if err != nil {
		return err
	}
	lost := &store.KindTies{}
	if was.Kind != in.Kind {
		if lost, err = a.st.TiesLost(a.ctx, a.tx, id, in.Kind); err != nil {
			return err
		}
	}
	if err := a.st.UpdateDevice(a.ctx, a.tx, id, version, in, force); err != nil {
		return err
	}
	if lost.Circuit != nil {
		if err := a.env.Audit(a.tx, "device", "circuit", id, name, map[string]*int64{"circuit_id": lost.Circuit}, map[string]*int64{"circuit_id": nil}); err != nil {
			return err
		}
	}
	for _, o := range lost.Objects {
		if err := a.env.Audit(a.tx, "room_object", "update", o.ID, o.Name, map[string]*int64{"device_id": &id}, map[string]*int64{"device_id": nil}); err != nil {
			return err
		}
	}
	return nil
}

func (a *applier) cables(d *Document) error {
	return each(a, d.Cables, func(c Cable) (bool, error) { return a.settled("cable", c.key(), c.Ref, c) }, func(c Cable) error {
		in := model.CableInput{Kind: c.Kind, Status: orStr(c.Status, "connected"), LengthM: c.LengthM, Color: c.Color,
			Label: c.Label, Description: c.Description}
		key := c.key()
		da, err := a.deviceID("cable", key, "a.device", c.A.Device)
		if err != nil {
			return err
		}
		in.A = model.CableEnd{DeviceID: da, Port: c.A.Port}
		// Followed, a cable that went with the device at its first end is named once.
		if c.B != nil && (da != 0 || a.f == nil) {
			db, err := a.deviceID("cable", key, "b.device", c.B.Device)
			if err != nil || db == 0 {
				return err
			}
			in.B = &model.CableEnd{DeviceID: db, Port: c.B.Port}
		}
		if da == 0 {
			return nil
		}
		src := source{ref: c.Ref, doc: c, said: says("a", true, "b", c.B != nil, "kind", c.Kind, "status", c.Status, "length_m", c.LengthM,
			"color", c.Color, "label", c.Label, "description", c.Description)}
		// A cable has no direction: one on record with its ends the other way round is the same, and
		// what it keeps of them is compared with the end that it is.
		src.turn = func(stored any) {
			was := stored.(model.CableInput)
			if !otherWay(&was, &in) {
				return
			}
			// One end left of a cable whose first end came from NetBox: that end was taken off, and
			// what is left is no longer the first. Turned, the first end here counted as one NetBox
			// says nothing of, and stayed in its port for good.
			if it := a.f.Items[c.Ref]; in.B == nil && it != nil {
				if _, theirs := it.Fields["a"]; theirs {
					return
				}
			}
			near := in.A
			if in.A = was.A; in.B != nil {
				in.A = *in.B
			}
			in.B = &near
			src.said["a"], src.said["b"] = src.said["b"], src.said["a"]
		}
		_, _, err = a.put("cable", key, src,
			func() (int64, error) {
				return a.lookup("cable", key, c.Ref, func() (int64, error) { return a.cableAt(da, c, &in) })
			},
			func() (int64, error) { return a.st.CreateCable(a.ctx, a.tx, &in) },
			func(id int64) (int64, any, error) {
				v, err := a.st.GetCable(a.ctx, a.tx, id)
				if err != nil {
					return 0, nil, err
				}
				cur := v.CableInput
				// A file that does not say the kind leaves the one on record: it is worked out from the
				// ends for a new cable alone.
				if c.Kind == "" {
					in.Kind = cur.Kind
				}
				// Only what a cable's end is made of: its names and places are read with it.
				cur.A = model.CableEnd{DeviceID: cur.A.DeviceID, Port: cur.A.Port}
				if cur.B != nil {
					cur.B = &model.CableEnd{DeviceID: cur.B.DeviceID, Port: cur.B.Port}
				}
				return v.Version, cur, nil
			},
			func(id, version int64) error { return a.st.UpdateCable(a.ctx, a.tx, id, version, &in) }, &in)
		return err
	})
}

// cableAt finds a cable of the file here by its first end. One whose port the file names otherwise
// than its source does (a NetBox panel's port by its pair) is also found where the source's name put
// it, at either end: a dcimsum that did not read pairs took it in so, and made anew it would be a
// second cable in the panel, whose far port the first one takes.
func (a *applier) cableAt(da int64, c Cable, in *model.CableInput) (int64, error) {
	id, err := a.st.CableIDByEnd(a.ctx, a.tx, da, c.A.Port)
	// Found, or a failure of the database: either is the answer.
	if !errors.Is(err, store.ErrNotFound) {
		return id, err
	}
	// The first end under the source's name of its port.
	if c.AWas != "" {
		if id, err = a.st.CableIDByEnd(a.ctx, a.tx, da, c.AWas); !errors.Is(err, store.ErrNotFound) {
			return id, err
		}
	}
	// The other end under the source's name, when the first end's port has no cable here at all.
	if c.BWas != "" && in.B != nil {
		return a.st.CableIDByEnd(a.ctx, a.tx, in.B.DeviceID, c.BWas)
	}
	// Plugged into another port of the same device: the cable at its other end is this one, and stood in
	// its own way as one of its own.
	if a.f == nil && a.opts.Mode == "update" && in.B != nil {
		other, err := a.st.CableIDByEnd(a.ctx, a.tx, in.B.DeviceID, in.B.Port)
		if err != nil {
			return 0, err
		}
		v, err := a.st.GetCable(a.ctx, a.tx, other)
		if err != nil {
			return 0, err
		}
		if v.A.DeviceID == da || v.B != nil && v.B.DeviceID == da {
			return other, nil
		}
		return 0, store.ErrNotFound
	}
	return id, err
}

// otherWay is whether the ends of in are those of was when they are taken the other way round: both
// of them, or the one of them that did not move.
func otherWay(was, in *model.CableInput) bool {
	same := func(x, y *model.CableEnd) bool {
		return x != nil && y != nil && x.DeviceID == y.DeviceID && strings.EqualFold(x.Port, y.Port)
	}
	return (same(&was.A, in.B) || same(was.B, &in.A)) && !same(&was.A, &in.A) && !same(was.B, in.B)
}

func (a *applier) prefixes(d *Document) error {
	return each(a, d.Prefixes, func(p Prefix) (bool, error) { return a.settled("prefix", store.CanonicalCIDR(p.CIDR), p.Ref, p) }, func(p Prefix) error {
		// Found and compared as it is stored: 10.0.0.1/24 is 10.0.0.0/24, and 2001:DB8::/64 is
		// 2001:db8::/64.
		src := source{ref: p.Ref, doc: p, said: says("cidr", p.CIDR, "vlan", p.VLAN, "site", p.Site, "description", p.Description)}
		p.CIDR = store.CanonicalCIDR(p.CIDR)
		in := model.PrefixInput{CIDR: p.CIDR, Name: p.Name, VLAN: p.VLAN, VLANName: p.VLANName, Gateway: store.CanonicalAddress(p.Gateway),
			DHCPStart: store.CanonicalAddress(p.DHCPStart), DHCPEnd: store.CanonicalAddress(p.DHCPEnd), DNS: model.Tags{}, Description: p.Description}
		for _, v := range p.DNS {
			in.DNS = append(in.DNS, store.CanonicalAddress(v))
		}
		if p.Site != "" && !a.without(&src, "site", "site", p.Site, p.Site) {
			sid, err := a.siteID("prefix", p.CIDR, p.Site)
			if err != nil || sid == 0 {
				return err
			}
			in.SiteID = &sid
		}
		_, _, err := a.put("prefix", p.CIDR, src,
			func() (int64, error) {
				return a.lookup("prefix", p.CIDR, p.Ref, func() (int64, error) { return a.st.PrefixIDByCIDR(a.ctx, a.tx, p.CIDR) })
			},
			func() (int64, error) { return a.st.CreatePrefix(a.ctx, a.tx, &in) },
			func(id int64) (int64, any, error) {
				v, err := a.st.GetStoredPrefix(a.ctx, a.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return v.Version, v.PrefixInput, nil
			},
			func(id, version int64) error { return a.st.UpdatePrefix(a.ctx, a.tx, id, version, &in) }, &in)
		return err
	})
}

func (a *applier) reservations(d *Document) error {
	return each(a, d.Reservations, func(r Reservation) (bool, error) {
		return a.settled("reservation", store.CanonicalAddress(r.Address), r.Ref, r)
	}, func(r Reservation) error {
		// Found and compared as it is stored: 2001:DB8::1 is 2001:db8::1.
		src := source{ref: r.Ref, doc: r, said: says("address", r.Address, "name", r.Name, "device", r.Device, "description", r.Description)}
		r.Address = store.CanonicalAddress(r.Address)
		in := model.IPReservationInput{Address: r.Address, Name: r.Name, Description: r.Description}
		if r.Device != "" && !a.without(&src, "device", "device", r.Device, r.Device) {
			id, err := a.deviceID("reservation", r.Address, "device", r.Device)
			if err != nil || id == 0 {
				return err
			}
			in.DeviceID = &id
		}
		_, _, err := a.put("reservation", r.Address, src,
			func() (int64, error) {
				return a.lookup("reservation", r.Address, r.Ref, func() (int64, error) { return a.st.ReservationIDByAddress(a.ctx, a.tx, r.Address) })
			},
			func() (int64, error) { return a.st.CreateReservation(a.ctx, a.tx, &in) },
			func(id int64) (int64, any, error) {
				v, err := a.st.GetReservation(a.ctx, a.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return v.Version, v.IPReservationInput, nil
			},
			func(id, version int64) error { return a.st.UpdateReservation(a.ctx, a.tx, id, version, &in) }, &in)
		return err
	})
}

// idBy runs a query that finds at most one id.
func idBy(ctx context.Context, tx *sql.Tx, query string, args ...any) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx, query, args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, store.ErrNotFound
	}
	return id, err
}

// idOfOnly is the id a query finds when it finds exactly one.
func idOfOnly(ctx context.Context, tx *sql.Tx, query string, args ...any) (int64, error) {
	rows, err := tx.QueryContext(ctx, query+" LIMIT 2", args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	switch len(ids) {
	case 0:
		return 0, store.ErrNotFound
	case 1:
		return ids[0], nil
	}
	return 0, store.ErrAmbiguous
}

func codeOf(err error) string {
	if errors.Is(err, store.ErrAmbiguous) {
		return "ambiguous"
	}
	return "not_found"
}

func messageOf(err error) string {
	if errors.Is(err, store.ErrAmbiguous) {
		return "more than one has this name; name its room and site too"
	}
	if errors.Is(err, store.ErrNotFound) {
		return "there is none of this name"
	}
	return err.Error()
}

func orInt(v, def int64) int64 {
	if v == 0 {
		return def
	}
	return v
}

func orStr(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func orNil(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

func orTags(t model.Tags) model.Tags {
	if t == nil {
		return model.Tags{}
	}
	return t
}

// deref is what p points at, or the zero value for nil.
func deref[T any](p *T) T {
	var v T
	if p != nil {
		v = *p
	}
	return v
}

// limit is a file's limit of a rack, of power or of weight, for the store: 0 says the rack has none.
func limit[T int64 | float64](v *T) *T {
	if v == nil || *v == 0 {
		return nil
	}
	return v
}
