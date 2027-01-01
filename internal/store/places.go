package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Sites

// ListSites lists every site, by name, with how many rooms each has.
func (s *Store) ListSites(ctx context.Context, q querier) ([]model.Site, error) {
	out, err := queryAll[model.Site](ctx, q, selectFrom[model.Site]("sites")+" ORDER BY name")
	if err != nil {
		return nil, err
	}
	counts, err := countBy(ctx, q, "SELECT site_id, count(*) FROM rooms GROUP BY site_id")
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Rooms = counts[out[i].ID]
	}
	return out, nil
}

// GetSite is one site.
func (s *Store) GetSite(ctx context.Context, q querier, id int64) (*model.Site, error) {
	v, err := queryOne[model.Site](ctx, q, selectFrom[model.Site]("sites")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	err = q.QueryRowContext(ctx, "SELECT count(*) FROM rooms WHERE site_id = ?", id).Scan(&v.Rooms)
	return v, err
}

// CreateSite adds a site.
func (s *Store) CreateSite(ctx context.Context, tx *sql.Tx, in *model.SiteInput) (int64, error) {
	return insertRow(ctx, tx, "sites", in)
}

// UpdateSite replaces a site's fields if it is still at version.
func (s *Store) UpdateSite(ctx context.Context, tx *sql.Tx, id, version int64, in *model.SiteInput) error {
	return updateRow(ctx, tx, "sites", id, version, in, func() (any, error) { return s.GetSite(ctx, seen{tx}, id) })
}

// DeleteSite deletes a site that has no rooms and no networks left.
func (s *Store) DeleteSite(ctx context.Context, tx *sql.Tx, id, version int64) error {
	blockers, err := refs(ctx, tx, "room", "SELECT id, name FROM rooms WHERE site_id = ? ORDER BY name", id)
	if err != nil {
		return err
	}
	nets, err := refs(ctx, tx, "prefix", "SELECT id, cidr FROM prefixes WHERE site_id = ? ORDER BY cidr", id)
	if err != nil {
		return err
	}
	if blockers = append(blockers, nets...); len(blockers) > 0 {
		return &InUseError{Detail: "the site still has server rooms or networks", Blockers: blockers}
	}
	return deleteRow(ctx, tx, "sites", id, version, func() (any, error) { return s.GetSite(ctx, seen{tx}, id) })
}

// Rooms

// roomQuery selects rooms; the names and counts are filled in by fillRooms.
var roomQuery = selectFrom[model.Room]("rooms")

// fillRooms adds each room's site name, rack count and picture.
func fillRooms(ctx context.Context, q querier, rooms []model.Room) error {
	sites, err := namesBy(ctx, q, "SELECT id, name FROM sites")
	if err != nil {
		return err
	}
	counts, err := countBy(ctx, q, "SELECT room_id, count(*) FROM racks GROUP BY room_id")
	if err != nil {
		return err
	}
	// Pictures are few and their rows without the files small: all of them are read, as the racks
	// are counted.
	pictures, err := queryAll[model.RoomPicture](ctx, q, pictureQuery)
	if err != nil {
		return err
	}
	of := make(map[int64]*model.RoomPicture, len(pictures))
	for i := range pictures {
		of[pictures[i].ID] = &pictures[i]
	}
	for i := range rooms {
		rooms[i].SiteName = sites[rooms[i].SiteID]
		rooms[i].Racks = counts[rooms[i].ID]
		rooms[i].Picture = of[rooms[i].ID]
	}
	return nil
}

// ListRooms lists the rooms, of one site when siteID is not 0, by site and name.
func (s *Store) ListRooms(ctx context.Context, q querier, siteID int64) ([]model.Room, error) {
	// By the site's name, as the sites themselves are listed: the front page showed the rooms in
	// the order their sites were made, and the plan's page in another.
	query, args := roomQuery+" ORDER BY (SELECT s.name FROM sites s WHERE s.id = site_id), name", []any{}
	if siteID != 0 {
		query, args = roomQuery+" WHERE site_id = ? ORDER BY name", []any{siteID}
	}
	out, err := queryAll[model.Room](ctx, q, query, args...)
	if err != nil {
		return nil, err
	}
	return out, fillRooms(ctx, q, out)
}

// GetRoom is one room.
func (s *Store) GetRoom(ctx context.Context, q querier, id int64) (*model.Room, error) {
	v, err := queryOne[model.Room](ctx, q, roomQuery+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	one := []model.Room{*v}
	err = fillRooms(ctx, q, one)
	return &one[0], err
}

// CreateRoom adds a room to a site.
func (s *Store) CreateRoom(ctx context.Context, tx *sql.Tx, in *model.RoomInput) (int64, error) {
	if err := mustExist(ctx, tx, "sites", &in.SiteID, "site_id"); err != nil {
		return 0, err
	}
	return insertRow(ctx, tx, "rooms", in)
}

// UpdateRoom replaces a room's fields if it is still at version.
func (s *Store) UpdateRoom(ctx context.Context, tx *sql.Tx, id, version int64, in *model.RoomInput) error {
	if err := mustExist(ctx, tx, "sites", &in.SiteID, "site_id"); err != nil {
		return err
	}
	// A room that goes to another site goes out of what the operators of the one have and into that of the other, with all
	// that is in it: it takes both.
	if limited(ctx) {
		if err := mayChange(ctx, tx, "rooms", id); err != nil {
			return err
		}
		var now int64
		if err := tx.QueryRowContext(ctx, "SELECT site_id FROM rooms WHERE id = ?", id).Scan(&now); err != nil {
			return err
		}
		if now != in.SiteID {
			if err := mayTakeFrom(ctx, tx, now, in.SiteID); err != nil {
				return err
			}
		}
	}
	return updateRow(ctx, tx, "rooms", id, version, in, func() (any, error) { return s.GetRoom(ctx, seen{tx}, id) })
}

// DeleteRoom deletes a room without racks or power panels that no credential rule names; its other
// floor objects go with it.
func (s *Store) DeleteRoom(ctx context.Context, tx *sql.Tx, id, version int64) error {
	blockers, err := refs(ctx, tx, "rack", "SELECT id, name FROM racks WHERE room_id = ? ORDER BY name", id)
	if err != nil {
		return err
	}
	// A rule left naming the room would name nothing, and a room made later with the same id.
	rules, err := rulesNaming(ctx, tx, "room", id)
	if err != nil {
		return err
	}
	// A channel limited to this room alone would be left with no limit, and tell of every room.
	channels, err := refs(ctx, tx, "alert_channel", "SELECT c.id, c.name FROM alert_channel_rooms a JOIN alert_channels c ON c.id = a.channel_id WHERE a.room_id = ? ORDER BY c.name", id)
	if err != nil {
		return err
	}
	// The spare parts kept there would be gone with nobody having said where they went (life.go).
	spares, err := refs(ctx, tx, "spare", "SELECT id, name FROM spares WHERE room_id = ? ORDER BY name", id)
	if err != nil {
		return err
	}
	// A panel is where it hangs, and what it feeds may be in other rooms.
	panels, err := refs(ctx, tx, "power_panel", "SELECT id, name FROM power_panels WHERE room_id = ? ORDER BY name", id)
	if err != nil {
		return err
	}
	if err := inUseError(inUse{blockers, "the room still has racks"}, inUse{panels, "the room still has power panels"}, inUse{rules, "credential rules name this room"},
		inUse{channels, "alert channels name this room"}, inUse{spares, "the room still keeps spare parts"}); err != nil {
		return err
	}
	if err := errors.Join(s.endQuietOf(ctx, tx, "room_id", id), s.leaving(ctx, tx, "room_id", id), loses(ctx, tx, "room", id)); err != nil {
		return err
	}
	return deleteRow(ctx, tx, "rooms", id, version, func() (any, error) { return s.GetRoom(ctx, seen{tx}, id) })
}

// Floor objects

// ListRoomObjects lists the objects on a room's floor, or on every floor when roomID is 0.
func (s *Store) ListRoomObjects(ctx context.Context, q querier, roomID int64) ([]model.RoomObject, error) {
	if roomID == 0 {
		return queryAll[model.RoomObject](ctx, q, selectFrom[model.RoomObject]("room_objects")+" ORDER BY room_id, id")
	}
	return queryAll[model.RoomObject](ctx, q, selectFrom[model.RoomObject]("room_objects")+" WHERE room_id = ? ORDER BY id", roomID)
}

// GetRoomObject is one floor object.
func (s *Store) GetRoomObject(ctx context.Context, q querier, id int64) (*model.RoomObject, error) {
	return queryOne[model.RoomObject](ctx, q, selectFrom[model.RoomObject]("room_objects")+" WHERE id = ?", id)
}

// CreateRoomObject adds an object to a floor.
func (s *Store) CreateRoomObject(ctx context.Context, tx *sql.Tx, in *model.RoomObjectInput) (int64, error) {
	if err := mustExist(ctx, tx, "rooms", &in.RoomID, "room_id"); err != nil {
		return 0, err
	}
	if err := checkObjectDevice(ctx, tx, in, nil); err != nil {
		return 0, err
	}
	sizeWords(in)
	return insertRow(ctx, tx, "room_objects", in)
}

// sizeWords gives a floor object that says nothing about its words the usual size of them, as a
// request to the API has from its description.
func sizeWords(in *model.RoomObjectInput) {
	if in.TextSize == "" {
		in.TextSize = "normal"
	}
}

// UpdateRoomObject replaces a floor object if it is still at version.
func (s *Store) UpdateRoomObject(ctx context.Context, tx *sql.Tx, id, version int64, in *model.RoomObjectInput) error {
	if err := mustExist(ctx, tx, "rooms", &in.RoomID, "room_id"); err != nil {
		return err
	}
	if err := mayChange(ctx, tx, "room_objects", id); err != nil {
		return err
	}
	was, err := s.GetRoomObject(ctx, tx, id)
	if err != nil {
		return err
	}
	if err := checkObjectDevice(ctx, tx, in, &was.RoomObjectInput); err != nil {
		return err
	}
	theirs := onTheFloor(ctx, tx, was.DeviceID)
	sizeWords(in)
	if err := updateRow(ctx, tx, "room_objects", id, version, in, func() (any, error) { return s.GetRoomObject(ctx, seen{tx}, id) }); err != nil {
		return err
	}
	return theirs()
}

// onTheFloor asks whether a device that the plan shows is the person's, and gives what asks it again once the plan is
// another: one that has no other place would be lost to them, and they could not put it back.
func onTheFloor(ctx context.Context, tx *sql.Tx, device *int64) func() error {
	if device == nil || !limited(ctx) || mayChange(ctx, tx, "devices", *device) != nil {
		return func() error { return nil }
	}
	return func() error {
		err := stays(ctx, tx, "devices", *device)
		var pe *PlaceError
		if errors.As(err, &pe) && pe.Homeless {
			return &PlaceError{Homeless: true, Detail: "The plan is the only place that its device has: it is in no rack, and of no team of yours. Off the plan it would be seen by those alone who see everything."}
		}
		return err
	}
}

// DeleteRoomObject deletes a floor object.
func (s *Store) DeleteRoomObject(ctx context.Context, tx *sql.Tx, id, version int64) error {
	var device *int64
	if err := tx.QueryRowContext(ctx, "SELECT device_id FROM room_objects WHERE id = ?", id).Scan(&device); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	theirs := onTheFloor(ctx, tx, device)
	if err := deleteRow(ctx, tx, "room_objects", id, version, func() (any, error) { return s.GetRoomObject(ctx, seen{tx}, id) }); err != nil {
		return err
	}
	return theirs()
}

// Racks

// rackQuery selects racks; fillRacks adds the rest.
var rackQuery = selectFrom[model.Rack]("racks")

// fillRacks adds each rack's room name, its device count and the units its devices take.
func fillRacks(ctx context.Context, q querier, racks []model.Rack) error {
	rooms, err := namesBy(ctx, q, "SELECT id, name FROM rooms")
	if err != nil {
		return err
	}
	// One rack reads only its own devices. An import compares each rack of a file with the one
	// stored, and reading every device for each took 12 s of the preview of 800 racks and 20,000
	// devices, all of it holding the write.
	only, args, one := "", []any{}, int64(0)
	if len(racks) == 1 {
		one = racks[0].ID
		only, args = " AND rack_id = ?", []any{one}
	} else if len(racks) <= FewRacks {
		// The search asks for the first few with each letter typed: 165 ms of each, with 20,000 devices.
		for i := range racks {
			if err := fillRacks(ctx, q, racks[i:i+1]); err != nil {
				return err
			}
		}
		return nil
	}
	draws, err := rackDraws(ctx, q, one, answering)
	if err != nil {
		return err
	}
	counts, err := countBy(ctx, q, "SELECT rack_id, count(*) FROM devices WHERE rack_id IS NOT NULL"+only+" GROUP BY rack_id", args...)
	if err != nil {
		return err
	}
	worst, err := worstStatuses(ctx, q, only, args...)
	if err != nil {
		return err
	}
	ill, err := worstHealth(ctx, q, only, args...)
	if err != nil {
		return err
	}
	own, err := rackOwnHealth(ctx, q, only, args...)
	if err != nil {
		return err
	}
	// Also those that devices of others take, which the person does not see: no unit is said to be free that is not.
	used, err := unitsUsed(Everything(ctx), q, only, args...)
	if err != nil {
		return err
	}
	heavy, err := rackWeights(ctx, q, only, args...)
	if err != nil {
		return err
	}
	kept, err := reservedIn(ctx, q, one)
	if err != nil {
		return err
	}
	for i := range racks {
		w := heavy[racks[i].ID]
		racks[i].WeightKG, racks[i].Unweighed = w.kg, w.without
		racks[i].RoomName = rooms[racks[i].RoomID]
		racks[i].Devices = counts[racks[i].ID]
		racks[i].UsedU = used[racks[i].ID]
		racks[i].WorstStatus = worst[racks[i].ID]
		racks[i].WorstHealth = ill[racks[i].ID]
		racks[i].OwnHealth, racks[i].OwnIssues = own[racks[i].ID].worst, nonNil(own[racks[i].ID].codes)
		k := kept[racks[i].ID]
		racks[i].Reservations, racks[i].ReservedU, racks[i].ReservedW, racks[i].ReservedKG = k.n, k.units, k.watts, k.kg
		if d := draws[racks[i].ID]; d != nil && d.metered {
			racks[i].PDUPowerW = &d.watts
		}
	}
	return fillRackOwners(ctx, q, racks)
}

// FewRacks is up to how many racks are read one by one, each its own devices, and not all devices for all.
const FewRacks = 12

// rackWeight is what the devices of a rack weigh together, nil when no weight is recorded, and how
// many of them have none.
type rackWeight struct {
	kg      *float64
	without int64
}

// rackWeights adds up the weights of the devices of each rack. Those that are planned count too: what
// is to come has to be carried as well.
func rackWeights(ctx context.Context, q querier, only string, args ...any) (map[int64]rackWeight, error) {
	rows, err := q.QueryContext(ctx, `SELECT rack_id, sum(weight_kg), count(*) - count(weight_kg) FROM devices WHERE rack_id IS NOT NULL`+only+" GROUP BY rack_id", args...)
	if err != nil {
		return nil, err
	}
	out := map[int64]rackWeight{}
	for rows.Next() {
		var rack int64
		var w rackWeight
		if err := rows.Scan(&rack, &w.kg, &w.without); err != nil {
			rows.Close()
			return nil, err
		}
		if w.kg != nil {
			*w.kg = model.Kilos(*w.kg)
		}
		out[rack] = w
	}
	return out, closeRows(rows)
}

// unitsUsed is how many units of each rack are in use: a full-depth device takes its units on both
// faces, a half-depth one on one face; a unit counts as used when either face has something in it.
func unitsUsed(ctx context.Context, q querier, only string, args ...any) (map[int64]int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT rack_id, position_u, height_u FROM devices WHERE rack_id IS NOT NULL AND position_u IS NOT NULL AND height_u > 0`+only, args...)
	if err != nil {
		return nil, err
	}
	used := map[int64]int64{}
	seen := map[[2]int64]bool{}
	for rows.Next() {
		var rack, pos, h int64
		if err := rows.Scan(&rack, &pos, &h); err != nil {
			rows.Close()
			return nil, err
		}
		for u := pos; u < pos+h; u++ {
			if k := [2]int64{rack, u}; !seen[k] {
				seen[k] = true
				used[rack]++
			}
		}
	}
	return used, closeRows(rows)
}

// worstStatuses is the worst status of the devices of each rack that has any.
func worstStatuses(ctx context.Context, q querier, only string, args ...any) (map[int64]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT DISTINCT rack_id, status FROM devices WHERE rack_id IS NOT NULL`+only, args...)
	if err != nil {
		return nil, err
	}
	out := map[int64]string{}
	for rows.Next() {
		var rack int64
		var status string
		if err := rows.Scan(&rack, &status); err != nil {
			rows.Close()
			return nil, err
		}
		if was, ok := out[rack]; !ok || slices.Index(model.WorstFirst, status) < slices.Index(model.WorstFirst, was) {
			out[rack] = status
		}
	}
	return out, closeRows(rows)
}

// worstHealth is the worst state of the devices of each rack that has any: by their open issues,
// critical for one recorded as failed, as everywhere else (see isCritical), and with nothing wrong
// ok or unknown, by whether anything was read of any: a rack nobody collects from is not well.
func worstHealth(ctx context.Context, q querier, only string, args ...any) (map[int64]string, error) {
	// Of one rack, each of its devices is looked up, and not every one that was read.
	read := "id IN (" + known + ")"
	if only != "" {
		read = "EXISTS (" + known + " AND device_id = devices.id)"
	}
	rows, err := q.QueryContext(ctx, `SELECT DISTINCT d.rack_id, i.level FROM issues i JOIN (SELECT id, rack_id FROM devices WHERE rack_id IS NOT NULL`+only+`) d ON d.id = i.device_id
		WHERE i.closed_at IS NULL AND i.acked_at IS NULL AND i.level IN ('critical', 'warning')
		UNION SELECT rack_id, 'critical' FROM devices WHERE rack_id IS NOT NULL AND status = 'failed'`+only+`
		UNION SELECT rack_id, CASE WHEN `+read+` THEN 'ok' ELSE 'unknown' END FROM devices WHERE rack_id IS NOT NULL`+only,
		slices.Concat(args, args, []any{seenSince()}, args)...)
	if err != nil {
		return nil, err
	}
	worse := []string{"", "unknown", "ok", "warning", "critical"}
	out := map[int64]string{}
	for rows.Next() {
		var rack int64
		var level string
		if err := rows.Scan(&rack, &level); err != nil {
			rows.Close()
			return nil, err
		}
		if slices.Index(worse, level) > slices.Index(worse, out[rack]) {
			out[rack] = level
		}
	}
	return out, closeRows(rows)
}

// ownHealth is what is open on a rack itself: the worst level, and the kinds.
type ownHealth struct {
	worst string
	codes []string
}

// rackOwnHealth is what is open on each rack itself, not on a device in it (a check at the rack
// overdue, checks.go, or a reservation whose day has passed), that nobody has said they know of.
func rackOwnHealth(ctx context.Context, q querier, only string, args ...any) (map[int64]ownHealth, error) {
	rows, err := q.QueryContext(ctx, `SELECT DISTINCT rack_id, level, code FROM issues WHERE rack_id IS NOT NULL AND device_id IS NULL
		AND closed_at IS NULL AND acked_at IS NULL AND level IN ('critical', 'warning')`+only+" ORDER BY rack_id, code", args...)
	if err != nil {
		return nil, err
	}
	out := map[int64]ownHealth{}
	for rows.Next() {
		var rack int64
		var level, code string
		if err := rows.Scan(&rack, &level, &code); err != nil {
			rows.Close()
			return nil, err
		}
		at := out[rack]
		if at.worst != "critical" {
			at.worst = level
		}
		at.codes = append(at.codes, code)
		out[rack] = at
	}
	return out, closeRows(rows)
}

// nonNil is a list that is never null in JSON.
func nonNil[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

// RackFilter is which racks ListRacks gives; what is empty leaves nothing out.
type RackFilter struct {
	RoomID int64
	// TeamID is racks of a team, and NoTeam those of none.
	TeamID int64
	NoTeam bool
	// Q is words that must each be in the rack's name, row, notes, tags or custom fields, or in its room's name.
	Q string
	// Fields narrow the list by custom fields, all of which have to hold (fields.go).
	Fields []FieldFilter
	Limit  int
}

// ListRacks lists racks by room and name. With words to find, those whose name starts with the
// first of them come before the rest, so that a list cut short has what was typed.
func (s *Store) ListRacks(ctx context.Context, q querier, f RackFilter) ([]model.Rack, error) {
	var conds []string
	var args []any
	if f.RoomID != 0 {
		conds, args = append(conds, "room_id = ?"), append(args, f.RoomID)
	}
	if f.TeamID != 0 {
		conds, args = append(conds, "team_id = ?"), append(args, f.TeamID)
	}
	if f.NoTeam {
		conds = append(conds, "team_id IS NULL")
	}
	words := strings.Fields(f.Q)
	for _, w := range words {
		like := "%" + likeEscape(w) + "%"
		conds = append(conds, `(name LIKE ? ESCAPE '\' OR row_label LIKE ? ESCAPE '\' OR description LIKE ? ESCAPE '\' OR tags LIKE ? ESCAPE '\'
			OR room_id IN (SELECT id FROM rooms WHERE name LIKE ? ESCAPE '\') OR `+inFields(model.OfRack, "id")+")")
		args = append(args, like, like, like, like, like, strings.ToLower(like))
	}
	by, more, err := fieldFilters(ctx, q, f.Fields, model.OfRack, "id")
	if err != nil {
		return nil, err
	}
	conds, args = append(conds, by...), append(args, more...)
	query := rackQuery
	if len(conds) > 0 {
		query += " WHERE " + strings.Join(conds, " AND ")
	}
	query += " ORDER BY "
	if len(words) > 0 {
		query, args = query+`name LIKE ? ESCAPE '\' DESC, `, append(args, likeEscape(words[0])+"%")
	}
	query += "room_id, name"
	if f.Limit > 0 {
		query, args = query+" LIMIT ?", append(args, f.Limit)
	}
	out, err := queryAll[model.Rack](ctx, q, query, args...)
	if err != nil {
		return nil, err
	}
	if err := fillRackFields(ctx, q, out); err != nil {
		return nil, err
	}
	return out, fillRacks(ctx, q, out)
}

// GetRack is one rack.
func (s *Store) GetRack(ctx context.Context, q querier, id int64) (*model.Rack, error) {
	v, err := queryOne[model.Rack](ctx, q, rackQuery+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	one := []model.Rack{*v}
	if err := fillRackFields(ctx, q, one); err != nil {
		return nil, err
	}
	err = fillRacks(ctx, q, one)
	return &one[0], err
}

// GetStoredRack is a rack as it is stored, without what GetRack adds of its devices: for comparing it with what a
// file says, which holds the write.
func (s *Store) GetStoredRack(ctx context.Context, q querier, id int64) (*model.Rack, error) {
	v, err := queryOne[model.Rack](ctx, q, rackQuery+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	one := []model.Rack{*v}
	return &one[0], fillRackFields(ctx, q, one)
}

// CreateRack adds a rack to a room.
func (s *Store) CreateRack(ctx context.Context, tx *sql.Tx, in *model.RackInput) (int64, error) {
	if err := mustExist(ctx, tx, "rooms", &in.RoomID, "room_id"); err != nil {
		return 0, err
	}
	if err := mayStandIn(ctx, tx, 0, in.RoomID); err != nil {
		return 0, err
	}
	if err := mustExist(ctx, tx, "teams", in.TeamID, "team_id"); err != nil {
		return 0, err
	}
	id, err := insertRow(ctx, tx, "racks", in)
	if err != nil {
		return 0, err
	}
	return id, setFields(ctx, tx, model.OfRack, id, in.Fields)
}

// UpdateRack replaces a rack's fields if it is still at version. A rack cannot be made shorter
// than its highest mounted device reaches.
func (s *Store) UpdateRack(ctx context.Context, tx *sql.Tx, id, version int64, in *model.RackInput) error {
	if err := mayChange(ctx, tx, "racks", id); err != nil {
		return err
	}
	if err := mustExist(ctx, tx, "rooms", &in.RoomID, "room_id"); err != nil {
		return err
	}
	if err := mayStandIn(ctx, tx, id, in.RoomID); err != nil {
		return err
	}
	if err := mayReshape(ctx, tx, id, in); err != nil {
		return err
	}
	if err := mustExist(ctx, tx, "teams", in.TeamID, "team_id"); err != nil {
		return err
	}
	var top sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT max(`+topUnitSQL+`) FROM devices WHERE rack_id = ? AND position_u IS NOT NULL`, id).Scan(&top)
	if err != nil {
		return err
	}
	if top.Valid && top.Int64 > in.HeightU {
		return &FieldError{Code: "too_short", Field: "height_u", Detail: fmt.Sprintf("devices are mounted up to unit %d", top.Int64)}
	}
	if err := tx.QueryRowContext(ctx, "SELECT max(position_u + height_u - 1) FROM rack_reservations WHERE rack_id = ?", id).Scan(&top); err != nil {
		return err
	}
	if top.Valid && top.Int64 > in.HeightU {
		return &FieldError{Code: "too_short", Field: "height_u", Detail: fmt.Sprintf("units are reserved up to unit %d", top.Int64)}
	}
	// A rack taken to another room takes its devices there, and a credential rule may pick by
	// room: someone who is not an admin moving it is a write of each device in it, judged the
	// same way (see Writer).
	moved, err := s.roomChange(ctx, tx, id, in.RoomID)
	if err != nil {
		return err
	}
	if err := updateRow(ctx, tx, "racks", id, version, in, func() (any, error) { return s.GetRack(ctx, seen{tx}, id) }); err != nil {
		return err
	}
	if err := setFields(ctx, tx, model.OfRack, id, in.Fields); err != nil {
		return err
	}
	for dev, before := range moved {
		marked, err := s.noteCredentials(ctx, tx, dev, before)
		if err != nil {
			return err
		}
		if !marked {
			continue
		}
		// The device row changes here and in no other write: its version counts up, so that a
		// confirmation made from a page that read it before the move is refused.
		if _, err := tx.ExecContext(ctx, "UPDATE devices SET version = version + 1, updated_at = ? WHERE id = ?", model.Now(), dev); err != nil {
			return err
		}
	}
	return nil
}

// roomChange is the credentials of the devices in a rack before it is moved to room, when
// someone who is not an admin moves it to another room than it is in; nil otherwise.
func (s *Store) roomChange(ctx context.Context, tx *sql.Tx, rack, room int64) (map[int64]map[string]int64, error) {
	if confirms(ctx) {
		return nil, nil
	}
	var now int64
	err := tx.QueryRowContext(ctx, "SELECT room_id FROM racks WHERE id = ?", rack).Scan(&now)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && now == room) {
		// No such rack (the update says so), or it stays in its room.
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.rackCredentials(ctx, tx, rack)
}

// DeleteRack deletes a rack that has no devices in it.
func (s *Store) DeleteRack(ctx context.Context, tx *sql.Tx, id, version int64) error {
	if err := mayChange(ctx, tx, "racks", id); err != nil {
		return err
	}
	blockers, err := refs(ctx, tx, "device", "SELECT id, name FROM devices WHERE rack_id = ? ORDER BY name", id)
	if err != nil {
		return err
	}
	if len(blockers) > 0 {
		return &InUseError{Detail: "devices are still mounted in the rack", Blockers: blockers}
	}
	// What somebody counts on to come into the rack is not taken away without a word either.
	if blockers, err = refs(ctx, tx, "rack_reservation", "SELECT id, name FROM rack_reservations WHERE rack_id = ? ORDER BY name, id", id); err != nil {
		return err
	}
	if len(blockers) > 0 {
		return &InUseError{Detail: "units of the rack are reserved", Blockers: blockers}
	}
	if err := errors.Join(s.endQuietOf(ctx, tx, "rack_id", id), s.leaving(ctx, tx, "rack_id", id), leavePlace(ctx, tx, "rack", id)); err != nil {
		return err
	}
	return deleteRow(ctx, tx, "racks", id, version, func() (any, error) { return s.GetRack(ctx, seen{tx}, id) })
}

// FreeRackNames gives the racks names nobody has, until each is renamed in the same write: a
// row numbered from its other end passes every name on, and each is taken until its rack lets
// go of it. The version stays, as the rename that follows counts it up.
func (s *Store) FreeRackNames(ctx context.Context, tx *sql.Tx, ids []int64) error {
	// Random, and not told apart by a character that does not show: MySQL passes over those.
	free := rand.Text()
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, "UPDATE racks SET name = ? WHERE id = ?", free+strconv.FormatInt(id, 10), id); err != nil {
			return mapError(err)
		}
	}
	return nil
}

// RackNamed is the rack of a room that has the name, as a blocker to show; nil when none has.
func (s *Store) RackNamed(ctx context.Context, q querier, room int64, name string) (*Ref, error) {
	b, err := refs(ctx, q, "rack", "SELECT id, name FROM racks WHERE room_id = ? AND name = ?", room, name)
	if err != nil || len(b) == 0 {
		return nil, err
	}
	return &b[0], nil
}

// Device roles

// ListRoles lists the device roles by name, with how many devices each has.
func (s *Store) ListRoles(ctx context.Context, q querier) ([]model.DeviceRole, error) {
	out, err := queryAll[model.DeviceRole](ctx, q, selectFrom[model.DeviceRole]("device_roles")+" ORDER BY name")
	if err != nil {
		return nil, err
	}
	counts, err := countBy(ctx, q, "SELECT role_id, count(*) FROM devices WHERE role_id IS NOT NULL GROUP BY role_id")
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Devices = counts[out[i].ID]
	}
	return out, nil
}

// GetRole is one role.
func (s *Store) GetRole(ctx context.Context, q querier, id int64) (*model.DeviceRole, error) {
	v, err := queryOne[model.DeviceRole](ctx, q, selectFrom[model.DeviceRole]("device_roles")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	err = q.QueryRowContext(ctx, "SELECT count(*) FROM devices WHERE role_id = ?", id).Scan(&v.Devices)
	return v, err
}

// CreateRole adds a role.
func (s *Store) CreateRole(ctx context.Context, tx *sql.Tx, in *model.DeviceRoleInput) (int64, error) {
	return insertRow(ctx, tx, "device_roles", in)
}

// UpdateRole replaces a role if it is still at version.
func (s *Store) UpdateRole(ctx context.Context, tx *sql.Tx, id, version int64, in *model.DeviceRoleInput) error {
	return updateRow(ctx, tx, "device_roles", id, version, in, func() (any, error) { return s.GetRole(ctx, seen{tx}, id) })
}

// DeleteRole deletes a role no device has.
func (s *Store) DeleteRole(ctx context.Context, tx *sql.Tx, id, version int64) error {
	blockers, err := refs(ctx, tx, "device", "SELECT id, name FROM devices WHERE role_id = ? ORDER BY name", id)
	if err != nil {
		return err
	}
	// A rule left naming the role would name nothing, and a role made later with the same id.
	rules, err := rulesNaming(ctx, tx, "role", id)
	if err != nil {
		return err
	}
	if err := inUseError(inUse{blockers, "devices still have this role"}, inUse{rules, "credential rules name this role"}); err != nil {
		return err
	}
	return deleteRow(ctx, tx, "device_roles", id, version, func() (any, error) { return s.GetRole(ctx, seen{tx}, id) })
}

// inUse is one kind of thing that may be in the way of a delete, and how to say that it is.
type inUse struct {
	there []Ref
	says  string
}

// inUseError says what is in the way of a delete, of all that may be; nil when nothing is.
func inUseError(kinds ...inUse) error {
	var says []string
	var blockers []Ref
	for _, k := range kinds {
		if len(k.there) > 0 {
			says, blockers = append(says, k.says), append(blockers, k.there...)
		}
	}
	if len(blockers) == 0 {
		return nil
	}
	return &InUseError{Detail: strings.Join(says, ", and "), Blockers: blockers}
}

// Helpers for the counts and names that lists show beside each row.

// countBy runs a query of (id, count) pairs into a map.
func countBy(ctx context.Context, q querier, query string, args ...any) (map[int64]int64, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int64{}
	for rows.Next() {
		var id, n int64
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// namesBy runs a query of (id, name) pairs into a map.
func namesBy(ctx context.Context, q querier, query string, args ...any) (map[int64]string, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = name
	}
	return out, rows.Err()
}

// refs runs a query of (id, name) pairs into Refs to entity, at most 50: an error that names
// thousands of devices helps nobody, and the count is in the detail.
func refs(ctx context.Context, q querier, entity, query string, args ...any) ([]Ref, error) {
	rows, err := q.QueryContext(ctx, query+" LIMIT 50", args...)
	if err != nil {
		return nil, err
	}
	var out []Ref
	for rows.Next() {
		r := Ref{Entity: entity}
		if err := rows.Scan(&r.ID, &r.Name); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, r)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	return unseen(ctx, q, out)
}
