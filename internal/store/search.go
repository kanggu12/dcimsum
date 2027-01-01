package store

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The search over everything that has a name or a label on it: what someone reads off a breaker, a
// cable or a box and types in. Devices and racks have searches of their own over all their fields
// (ListDevices, ListRacks); this one gives a few of each kind.

// wordsIn is the condition that each word of a text is in one of the columns, with its arguments.
func wordsIn(words []string, cols ...string) (string, []any) {
	var conds []string
	var args []any
	for _, w := range words {
		like := "%" + likeEscape(w) + "%"
		of := make([]string, len(cols))
		for i, c := range cols {
			of[i] = c + ` LIKE ? ESCAPE '\'`
			args = append(args, like)
		}
		conds = append(conds, "("+strings.Join(of, " OR ")+")")
	}
	return strings.Join(conds, " AND "), args
}

// anyIn is the condition that one word at least is in a column.
func anyIn(words []string, cols ...string) (string, []any) {
	var conds []string
	var args []any
	for _, w := range words {
		cond, a := wordsIn([]string{w}, cols...)
		conds, args = append(conds, cond), append(args, a...)
	}
	return "(" + strings.Join(conds, " OR ") + ")", args
}

// Search finds what has every word of a text in its name or label, limit of each of kinds (all of
// them with none given). Of each, the shortest names come first: the one named just so is the
// shortest that holds the text. more are the kinds that have others than those given.
func (s *Store) Search(ctx context.Context, q querier, text string, kinds []string, limit int) (hits []model.Hit, more []string, err error) {
	words := strings.Fields(text)
	hits, more = []model.Hit{}, []string{}
	if len(words) == 0 {
		return hits, more, nil
	}
	find := map[string]func(context.Context, querier, []string, int) ([]model.Hit, error){
		"team": findTeams, "room": findRooms, "rack": s.findRacks, "device": s.findDevices, "cable": findCables, "power_source": findSources, "power_panel": findPanels,
		"power_circuit": findCircuits, "work_order": s.findWork, "spare": findSpares, "rack_reservation": findReservations, "disposal": findDisposals, "rma": findRMAs, "rca": findRCAs,
	}
	for _, kind := range model.HitKinds {
		if len(kinds) > 0 && !slices.Contains(kinds, kind) {
			continue
		}
		// One more than is given says whether there are others, without counting them.
		found, err := find[kind](ctx, q, words, limit+1)
		if err != nil {
			return nil, nil, err
		}
		if len(found) > limit {
			found, more = found[:limit], append(more, kind)
		}
		hits = append(hits, found...)
	}
	return hits, more, nil
}

// hitsBy reads things found: their id, name, detail, place and state, in that order.
func hitsBy(ctx context.Context, q querier, entity, query string, args ...any) ([]model.Hit, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	var out []model.Hit
	for rows.Next() {
		h := model.Hit{Entity: entity}
		if err := rows.Scan(&h.ID, &h.Name, &h.Detail, &h.Where, &h.State); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, h)
	}
	return out, closeRows(rows)
}

func findTeams(ctx context.Context, q querier, words []string, limit int) ([]model.Hit, error) {
	cond, args := wordsIn(words, "t.name", "t.mark")
	return hitsBy(ctx, q, "team", "SELECT t.id, t.name, t.mark, '', '' FROM teams t WHERE "+cond+" ORDER BY length(t.name), t.name, t.id LIMIT ?", append(args, limit)...)
}

func findRooms(ctx context.Context, q querier, words []string, limit int) ([]model.Hit, error) {
	cond, args := wordsIn(words, "m.name")
	return hitsBy(ctx, q, "room", "SELECT m.id, m.name, '', s.name, '' FROM rooms m JOIN sites s ON s.id = m.site_id WHERE "+cond+
		" ORDER BY length(m.name), m.name, m.id LIMIT ?", append(args, limit)...)
}

func (s *Store) findRacks(ctx context.Context, q querier, words []string, limit int) ([]model.Hit, error) {
	racks, err := s.ListRacks(ctx, q, RackFilter{Q: strings.Join(words, " "), Limit: limit})
	if err != nil {
		return nil, err
	}
	out := make([]model.Hit, len(racks))
	for i, r := range racks {
		out[i] = model.Hit{Entity: "rack", ID: r.ID, Name: r.Name, Where: r.RoomName}
	}
	return out, nil
}

func (s *Store) findDevices(ctx context.Context, q querier, words []string, limit int) ([]model.Hit, error) {
	devs, _, err := s.ListDevices(ctx, q, DeviceFilter{Q: strings.Join(words, " "), Limit: limit, NoFields: true})
	if err != nil {
		return nil, err
	}
	out := make([]model.Hit, len(devs))
	for i, d := range devs {
		out[i] = model.Hit{Entity: "device", ID: d.ID, Name: d.Name, Where: placeWords(d.RackName, d.PositionU)}
		if d.HostIP != nil {
			out[i].Detail = *d.HostIP
		}
	}
	return out, nil
}

// findCables finds cables by their labels, one by its number, as a cable without a label is shown as
// #12, and those in a port: "leaf-a02 Ethernet5", as somebody in front of a switch asks. Of the words
// for a port one at least is the port's and one the device's, or the name of a device would bring
// every cable that it has.
func findCables(ctx context.Context, q querier, words []string, limit int) ([]model.Hit, error) {
	cond, args := wordsIn(words, "c.label")
	if n, err := strconv.ParseInt(strings.TrimPrefix(words[0], "#"), 10, 64); err == nil && len(words) == 1 && words[0][0] == '#' {
		cond, args = "(("+cond+") OR c.id = ?)", append(args, n)
	}
	list, err := queryAll[model.Cable](ctx, q, selectFrom[model.Cable]("cables")+" c WHERE "+cond+" ORDER BY length(c.label), c.label, c.id LIMIT ?", append(args, limit)...)
	if err != nil {
		return nil, err
	}
	if left := limit - len(list); left > 0 && len(words) > 1 {
		in, err := cablesInPort(ctx, q, words, limit)
		if err != nil {
			return nil, err
		}
		for _, c := range in {
			if left > 0 && !slices.ContainsFunc(list, func(x model.Cable) bool { return x.ID == c.ID }) {
				list, left = append(list, c), left-1
			}
		}
	}
	if err := fillCables(ctx, q, list); err != nil {
		return nil, err
	}
	out := make([]model.Hit, len(list))
	for i := range list {
		c := &list[i]
		out[i] = model.Hit{Entity: "cable", ID: c.ID, Name: c.Label, Detail: c.EndNames(" ")}
		if c.Label == "" {
			out[i].Name = "#" + strconv.FormatInt(c.ID, 10)
		}
	}
	return out, nil
}

// cablesInPort are the cables with an end whose device and port have all of the words between them. The
// shortest port comes first: Ethernet5 before Ethernet50.
func cablesInPort(ctx context.Context, q querier, words []string, limit int) ([]model.Cable, error) {
	cond, args := wordsIn(words, "d.name", "e.port")
	port, more := anyIn(words, "e.port")
	args = append(args, more...)
	name, more := anyIn(words, "d.name")
	args = append(args, more...)
	found, err := ids(ctx, q, "SELECT e.cable_id FROM cable_ends e JOIN devices d ON d.id = e.device_id WHERE "+cond+" AND "+port+" AND "+name+
		// One that both ends of are found by is one cable.
		" GROUP BY e.cable_id ORDER BY min(length(e.port)), min(length(d.name)), min(d.name), min(e.port), e.cable_id LIMIT ?", append(args, limit)...)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	cables, err := queryAll[model.Cable](ctx, q, selectFrom[model.Cable]("cables")+" c WHERE c.id IN ("+inList(slices.Clone(found))+")")
	if err != nil {
		return nil, err
	}
	slices.SortFunc(cables, func(a, b model.Cable) int { return slices.Index(found, a.ID) - slices.Index(found, b.ID) })
	return cables, nil
}

func findSources(ctx context.Context, q querier, words []string, limit int) ([]model.Hit, error) {
	cond, args := wordsIn(words, "s.name")
	return hitsBy(ctx, q, "power_source", "SELECT s.id, s.name, '', '', '' FROM power_sources s WHERE "+cond+" ORDER BY length(s.name), s.name, s.id LIMIT ?", append(args, limit)...)
}

func findPanels(ctx context.Context, q querier, words []string, limit int) ([]model.Hit, error) {
	cond, args := wordsIn(words, "p.name")
	return hitsBy(ctx, q, "power_panel", `SELECT p.id, p.name, ifnull(s.name, ''), m.name, '' FROM power_panels p JOIN rooms m ON m.id = p.room_id
		LEFT JOIN power_sources s ON s.id = p.source_id WHERE `+cond+" ORDER BY length(p.name), p.name, p.id LIMIT ?", append(args, limit)...)
}

// findCircuits finds circuits by their names and breakers. A word may be the panel's, as people say
// PP-A1 A1-02, but one at least is the circuit's own: a panel's name alone would give all of its
// circuits.
func findCircuits(ctx context.Context, q querier, words []string, limit int) ([]model.Hit, error) {
	cond, args := wordsIn(words, "c.name", "c.breaker", "p.name")
	own, more := anyIn(words, "c.name", "c.breaker")
	return hitsBy(ctx, q, "power_circuit", `SELECT c.id, c.name, p.name, m.name, '' FROM power_circuits c JOIN power_panels p ON p.id = c.panel_id JOIN rooms m ON m.id = p.room_id
		WHERE `+cond+" AND "+own+" ORDER BY length(c.name), c.name, c.id LIMIT ?", append(append(args, more...), limit)...)
}

func findSpares(ctx context.Context, q querier, words []string, limit int) ([]model.Hit, error) {
	cond, args := wordsIn(words, "p.name", "p.part_number", "p.manufacturer")
	return hitsBy(ctx, q, "spare", "SELECT p.id, p.name, p.part_number, m.name, '' FROM spares p JOIN rooms m ON m.id = p.room_id WHERE "+cond+
		" ORDER BY length(p.name), p.name, p.id LIMIT ?", append(args, limit)...)
}

// findReservations finds reservations by what they are for and whom for, and by the devices that are to come: a name
// that is reserved for has no device yet.
func findReservations(ctx context.Context, q querier, words []string, limit int) ([]model.Hit, error) {
	cond, args := wordsIn(words, "v.name", "v.kept_by", "v.device_name", "v.model")
	list, err := queryAll[model.RackReservation](ctx, q, reservationQuery+" WHERE "+cond+" ORDER BY length(v.name), v.name, v.id LIMIT ?", append(args, limit)...)
	if err != nil {
		return nil, err
	}
	racks, err := namesBy(ctx, q, "SELECT id, name FROM racks WHERE id IN (SELECT rack_id FROM rack_reservations)")
	if err != nil {
		return nil, err
	}
	out := make([]model.Hit, len(list))
	for i := range list {
		r := &list[i]
		out[i] = model.Hit{Entity: "rack_reservation", ID: r.ID, Name: r.Name, Detail: r.KeptBy, Where: racks[r.RackID] + " " + unitsOf(&r.RackReservationInput)}
	}
	return out, nil
}

// findDisposals finds the devices that leave, or have left, by what they were called and by their numbers and those of
// their disks: a serial number that somebody asks about is of no device any more.
func findDisposals(ctx context.Context, q querier, words []string, limit int) ([]model.Hit, error) {
	cond, args := wordsIn(words, "t.name", "t.serial", "t.asset_tag")
	disk, more := wordsIn(words, "k.serial")
	return hitsBy(ctx, q, "disposal", "SELECT t.id, t.name, t.serial, coalesce(t.done_on, t.planned_on, ''), CASE WHEN t.done_on IS NULL THEN 'planned' ELSE 'done' END FROM disposals t WHERE ("+cond+
		" OR EXISTS (SELECT 1 FROM disposal_disks k WHERE k.disposal_id = t.id AND "+disk+")) ORDER BY length(t.name), t.name, t.id LIMIT ?", append(append(args, more...), limit)...)
}

// findRMAs finds the returns by their numbers, and by the devices and the serial numbers of what goes back and came.
func findRMAs(ctx context.Context, q querier, words []string, limit int) ([]model.Hit, error) {
	cond, args := wordsIn(words, "t.vendor", "t.rma_number", "t.case_number")
	// A vendor's name alone would give all that ever went there.
	own, more := anyIn(words, "t.rma_number", "t.case_number")
	item, its := wordsIn(words, "i.device_name", "i.serial", "i.new_serial")
	return hitsBy(ctx, q, "rma", `SELECT t.id, t.vendor || ' ' || CASE WHEN t.rma_number <> '' THEN t.rma_number WHEN t.case_number <> '' THEN t.case_number ELSE '#' || t.id END,
		coalesce((SELECT max(i.serial) FROM rma_items i WHERE i.rma_id = t.id), ''), coalesce((SELECT max(i.device_name) FROM rma_items i WHERE i.rma_id = t.id), ''),
		CASE WHEN t.closed_on IS NULL THEN 'open' ELSE 'closed' END FROM rmas t WHERE (`+cond+" AND "+own+" OR EXISTS (SELECT 1 FROM rma_items i WHERE i.rma_id = t.id AND "+item+")) ORDER BY t.id DESC LIMIT ?",
		append(append(append(args, more...), its...), limit)...)
}

// findRCAs finds the reports of what went wrong by their titles, and by the devices that they are of.
func findRCAs(ctx context.Context, q querier, words []string, limit int) ([]model.Hit, error) {
	cond, args := wordsIn(words, "t.title")
	thing, more := wordsIn(words, "i.name")
	return hitsBy(ctx, q, "rca", "SELECT t.id, t.title, '', coalesce((SELECT max(i.name) FROM rca_things i WHERE i.rca_id = t.id), ''), t.state FROM rcas t WHERE ("+cond+
		" OR EXISTS (SELECT 1 FROM rca_things i WHERE i.rca_id = t.id AND "+thing+")) ORDER BY t.started_at DESC, t.id DESC LIMIT ?", append(append(args, more...), limit)...)
}

// workDevices is how many devices of a name are looked for in the plans of steps.
const workDevices = 20

// findWork finds work orders by their titles and tickets, and by the devices of their steps: one to
// move, one a cable goes to, and one to put in, which is no device yet and has its name in the
// step's plan alone. Those still to be done come first, the last made before the others.
func (s *Store) findWork(ctx context.Context, q querier, words []string, limit int) ([]model.Hit, error) {
	cond, args := wordsIn(words, "w.title", "w.ticket_url")
	text := strings.Join(words, " ")
	like := "%" + likeEscape(text) + "%"
	conds := []string{"(" + cond + ")",
		`w.id IN (SELECT t.work_order_id FROM work_steps t JOIN devices d ON d.id = t.device_id WHERE d.name LIKE ? ESCAPE '\')`,
		`w.id IN (SELECT t.work_order_id FROM work_steps t JOIN cable_ends e ON e.cable_id = t.cable_id JOIN devices d ON d.id = e.device_id WHERE d.name LIKE ? ESCAPE '\')`,
		`w.id IN (SELECT t.work_order_id FROM work_steps t WHERE t.kind = 'install' AND t.plan LIKE ? ESCAPE '\')`}
	// The plan is JSON that begins with the device's name and has its kind after that.
	name, err := json.Marshal(text)
	if err != nil {
		return nil, err
	}
	args = append(args, like, like, `{"name":"%`+likeEscape(string(name[1:len(name)-1]))+`%","kind":%`)
	// A cable to connect names the devices of its ends by their ids.
	ids, err := namesBy(ctx, q, `SELECT id, name FROM devices WHERE name LIKE ? ESCAPE '\' ORDER BY length(name), id LIMIT `+itoa(workDevices), like)
	if err != nil {
		return nil, err
	}
	for id := range ids {
		conds, args = append(conds, "w.id IN (SELECT t.work_order_id FROM work_steps t WHERE t.kind = 'connect' AND t.plan LIKE ?)"), append(args, `%"device_id":`+strconv.FormatInt(id, 10)+`,%`)
	}
	out, err := hitsBy(ctx, q, "work_order", "SELECT w.id, w.title, '', '', w.state FROM work_orders w WHERE "+strings.Join(conds, " OR ")+
		" ORDER BY CASE WHEN w.state IN "+closedStates+" THEN 1 ELSE 0 END, w.id DESC LIMIT ?", append(args, limit)...)
	if err != nil {
		return nil, err
	}
	// One whose title says nothing of what was typed says by which of its steps it was found.
	low := strings.ToLower(text)
	for i := range out {
		if strings.Contains(strings.ToLower(out[i].Name), low) {
			continue
		}
		steps, err := s.WorkSteps(ctx, q, out[i].ID)
		if err != nil {
			return nil, err
		}
		for _, st := range steps {
			if strings.Contains(strings.ToLower(st.Subject), low) {
				out[i].Detail = st.Subject
				break
			}
		}
	}
	return out, nil
}
