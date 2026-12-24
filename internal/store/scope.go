package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store/dialect"
)

// Who sees what. A person may be given some sites and rooms and not everything, and be of a team with racks and
// devices of its own. What they do not see is not there for them: in no list, no count, no search and no graph.
//
// That is seen to in one place. Whose request it is stands in the context (WithAccess), and each statement that is
// run with it reads, under the name of every table, only the rows of it that this person sees: the statement gets a
// WITH in front that puts a view of the table's own name before the table (tableRules). A query that is written
// tomorrow is held to it as well, without its author knowing of this file. TestEveryTableHasARule fails for a table
// that has no rule here.
//
// What the program works out for everyone, as the issues and the drift of a device after a change, has to be worked
// out from everything, whoever made the change: such functions go on with Everything(ctx).

// Grant is a place or a team that somebody is given, and what they may do there. One of Site, Room and Team is set.
type Grant struct {
	Site, Room, Team int64
	Role             string
}

// Access is what a person may see and change.
type Access struct {
	User int64
	// Everywhere is their role in all places, and empty for somebody who is given some places alone.
	Everywhere string
	Grants     []Grant
}

// Narrow is whether there is something that the person does not see.
func (a *Access) Narrow() bool { return a != nil && model.RoleRank(a.Everywhere) < 0 }

// Role is the most that the person may do in any place, empty for nothing at all.
func (a *Access) Role() string {
	best := a.Everywhere
	for _, g := range a.Grants {
		best = higherRole(best, g.Role)
	}
	return best
}

func higherRole(a, b string) string {
	if model.RoleRank(b) > model.RoleRank(a) {
		return b
	}
	return a
}

// At is the same person with no more than a role, as a token of theirs may be made for less than they can do.
func (a *Access) At(role string) *Access {
	lower := func(r string) string {
		if model.RoleRank(r) > model.RoleRank(role) {
			return role
		}
		return r
	}
	out := &Access{User: a.User, Everywhere: lower(a.Everywhere)}
	for _, g := range a.Grants {
		g.Role = lower(g.Role)
		out.Grants = append(out.Grants, g)
	}
	return out
}

// OperatesAll is whether the person is an operator of all that they see.
func (a *Access) OperatesAll() bool {
	see, change := a.of("viewer", true), a.of("operator", true)
	return change == nil || see != nil && *see == *change
}

// Same is whether two people see and may change the same.
func (a *Access) Same(b *Access) bool {
	if a == nil || b == nil {
		return a == b
	}
	key := func(a *Access) string {
		see, change := a.of("viewer", false), a.of("operator", true)
		text := a.Everywhere
		for _, s := range []*scope{see, change} {
			if s != nil {
				text += fmt.Sprintf(" / %s %s %s", s.sites, s.rooms, s.teams)
			}
		}
		return text
	}
	return key(a) == key(b)
}

// scope is the part of everything that some rows are held against.
type scope struct {
	user int64
	// sites, rooms and teams are ids as a list for SQL. A list with nothing in it is NULL, which nothing is in.
	sites, rooms, teams string
	// whole leaves out what is shown only because something else is in it: the rack of somebody else that a device
	// of a team stands in, its room and its site. That is what the person may change something in.
	whole bool
}

// noTeams and noPlaces are whether the scope has none of them.
func (s *scope) noTeams() bool  { return s.teams == "NULL" }
func (s *scope) noPlaces() bool { return s.sites == "NULL" && s.rooms == "NULL" }

// of is the scope in which the person has at least a role, and nil where that is everything.
func (a *Access) of(role string, whole bool) *scope {
	if model.RoleRank(a.Everywhere) >= model.RoleRank(role) {
		return nil
	}
	var sites, rooms, teams []int64
	for _, g := range a.Grants {
		if model.RoleRank(g.Role) < model.RoleRank(role) {
			continue
		}
		switch {
		case g.Site != 0:
			sites = append(sites, g.Site)
		case g.Room != 0:
			rooms = append(rooms, g.Room)
		case g.Team != 0:
			teams = append(teams, g.Team)
		}
	}
	return &scope{user: a.User, sites: inList(sites), rooms: inList(rooms), teams: inList(teams), whole: whole}
}

// inList is ids for an IN. They are numbers of the database's own, so that they stand in the statement itself and
// its parameters stay as they are.
func inList(ids []int64) string {
	if len(ids) == 0 {
		return "NULL"
	}
	slices.Sort(ids)
	var b strings.Builder
	for i, id := range slices.Compact(ids) {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatInt(id, 10))
	}
	return b.String()
}

type accessKey struct{}

// accessing is what a context says of who asks.
type accessing struct {
	access *Access
	// sees is what statements are held to, nil for everything.
	sees *scope
	// write is what was found of the write that is under way (see MayChange).
	write *looked
}

// looked notes that somebody may change what a write changes.
type looked struct {
	mu   sync.Mutex
	some bool
}

func (l *looked) set(v bool) {
	l.mu.Lock()
	l.some = v
	l.mu.Unlock()
}

func (l *looked) is() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.some
}

// WithAccess has everything that is done with the context seen and changed as a person may.
func WithAccess(ctx context.Context, a *Access) context.Context {
	return context.WithValue(ctx, accessKey{}, &accessing{access: a, sees: a.of("viewer", false), write: &looked{}})
}

func accessingOf(ctx context.Context) *accessing {
	v, _ := ctx.Value(accessKey{}).(*accessing)
	return v
}

// AccessOf is whose access a context has, nil for the program itself.
func AccessOf(ctx context.Context) *Access {
	if v := accessingOf(ctx); v != nil {
		return v.access
	}
	return nil
}

// with is the context with what it sees replaced.
func (v *accessing) with(ctx context.Context, sees *scope) context.Context {
	return context.WithValue(ctx, accessKey{}, &accessing{access: v.access, sees: sees, write: v.write})
}

// Everything is the context for work that needs all there is, whoever has it done: what is worked out for everyone,
// and whether a name or a unit is taken. What is found with it is told to nobody who does not see it.
func Everything(ctx context.Context) context.Context {
	if v := accessingOf(ctx); v != nil && v.sees != nil {
		return v.with(ctx, nil)
	}
	return ctx
}

// Program is the context for what dcimsum does itself on somebody's word, once it was seen that they may ask for it: it
// reads the credentials of a device to collect from it, which the person does not see.
func Program(ctx context.Context) context.Context {
	if accessingOf(ctx) == nil {
		return ctx
	}
	return context.WithValue(ctx, accessKey{}, (*accessing)(nil))
}

// seeing is the context in which what the person sees is there, also where Everything stands before it.
func seeing(ctx context.Context) context.Context {
	if v := accessingOf(ctx); v != nil && v.sees == nil && v.access.Narrow() {
		return v.with(ctx, v.access.of("viewer", false))
	}
	return ctx
}

// Wholly is the context in which only that is there which the person sees whole: not the rack of somebody else that a
// device of theirs stands in, of which they are shown the name.
func Wholly(ctx context.Context) context.Context {
	if v := accessingOf(ctx); v != nil && v.access.Narrow() {
		return v.with(ctx, v.access.of("viewer", true))
	}
	return ctx
}

// Changing is the context in which only what the person may change is there.
func Changing(ctx context.Context) context.Context {
	if v := accessingOf(ctx); v != nil {
		return v.with(ctx, v.access.of("operator", true))
	}
	return ctx
}

// scopeOf is what a statement with the context is held to, nil for everything.
func scopeOf(ctx context.Context) *scope {
	if v := accessingOf(ctx); v != nil {
		return v.sees
	}
	return nil
}

// seen reads within a write as the person sees it. A write itself reads everything, as what it works out is for
// everyone: whether a unit is free, or what is wrong with a device now. What is handed back is read through this.
type seen struct{ q querier }

// Seen is for a caller outside of this package that reads within a write what it then answers with.
func Seen(tx *sql.Tx) Querier { return seen{tx} }

type heldKey struct{}

func held(ctx context.Context) context.Context { return context.WithValue(ctx, heldKey{}, true) }

func (s seen) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return s.q.QueryContext(held(ctx), query, args...)
}

func (s seen) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return s.q.QueryRowContext(held(ctx), query, args...)
}

func (s seen) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return s.q.ExecContext(held(ctx), query, args...)
}

func (s seen) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	return s.q.PrepareContext(held(ctx), query)
}

// ScopeKey tells answers that are kept for a while apart: two contexts with the same key see the same.
func ScopeKey(ctx context.Context) string {
	sc := scopeOf(ctx)
	if sc == nil {
		return ""
	}
	return fmt.Sprintf("s%s r%s t%s u%d", sc.sites, sc.rooms, sc.teams, sc.user)
}

// scoping puts the rules into the SQL of one database.
type scoping struct {
	// here is the name of the schema the tables are in, with its dot, by which a view of the same name reaches them.
	here string
	// hint is what has the database put a view into the statement and not work it out by itself first.
	hint string
	// columns are those of the tables of which some are left empty.
	columns map[string][]string
}

// learnColumns looks up the columns of the tables of which a person may see some.
func (s *Store) learnColumns(ctx context.Context) error {
	found := map[string][]string{}
	for name, r := range tableRules {
		if !strings.Contains(r.sql, "{*}") {
			continue
		}
		rows, err := s.r.QueryContext(ctx, "SELECT * FROM "+name+" WHERE 1 = 0")
		if err != nil {
			return err
		}
		cols, err := rows.Columns()
		rows.Close()
		if err != nil {
			return err
		}
		found[name] = cols
	}
	s.scoping.columns = found
	return nil
}

// nameHere asks a server what the schema is called that the tables are in, before any view stands before them.
func (s *Store) nameHere(ctx context.Context, c driver.Connector) error {
	db := sql.OpenDB(c)
	defer db.Close()
	query := "SELECT database()"
	if s.kind == Postgres {
		query, s.scoping.hint = "SELECT current_schema()", "NOT MATERIALIZED "
	}
	var name sql.NullString
	if err := db.QueryRowContext(ctx, query).Scan(&name); err != nil {
		return plainConnect(err)
	}
	if !name.Valid {
		return errors.New("the database has no schema to keep its tables in (search_path)")
	}
	s.scoping.here = `"` + strings.ReplaceAll(name.String, `"`, `""`) + `".`
	return nil
}

// errScope is a statement that nobody has thought of for somebody who does not see everything.
var errScope = errors.New("this statement is not one that can be held to what a person sees")

// sql is a statement with the views it needs in front, for what a context sees. writes is of the connection that
// writes, which reads everything but for what is read through Seen.
func (c *scoping) sql(ctx context.Context, query string, writes bool) (string, error) {
	sc := scopeOf(ctx)
	if sc == nil || writes && ctx.Value(heldKey{}) == nil {
		return query, nil
	}
	if strings.HasPrefix(query, dialect.Own) {
		return "", errScope
	}
	first, rest := cutWord(query)
	switch strings.ToUpper(first) {
	case "SELECT":
	case "WITH":
	case "INSERT", "UPDATE", "DELETE", "SAVEPOINT", "RELEASE", "ROLLBACK":
		// What is written is looked at before and after (MayChange), and the rows that it needs are named by their ids.
		return query, nil
	default:
		return "", fmt.Errorf("%w: %s", errScope, first)
	}
	need := map[string]bool{}
	named, clean := namesIn(query)
	var add func(name string)
	add = func(name string) {
		if need[name] {
			return
		}
		r, ok := tableRules[name]
		if !ok || r.shared {
			return
		}
		need[name] = true
		for _, n := range r.needs {
			add(n)
		}
	}
	for _, n := range named {
		add(n)
	}
	if len(need) == 0 {
		return clean, nil
	}
	var b strings.Builder
	b.WriteString("WITH ")
	if strings.EqualFold(first, "WITH") {
		if next, after := cutWord(rest); strings.EqualFold(next, "RECURSIVE") {
			b.WriteString("RECURSIVE ")
			clean = clean[len(clean)-len(strings.TrimLeft(after, " \t\n")):]
		} else {
			clean = clean[len(clean)-len(strings.TrimLeft(rest, " \t\n")):]
		}
	}
	some := false
	for _, name := range order {
		if !need[name] {
			continue
		}
		if some {
			b.WriteString(", ")
		}
		some = true
		b.WriteString(name)
		b.WriteString(" AS ")
		b.WriteString(c.hint)
		b.WriteString("(")
		b.WriteString(c.view(name, sc))
		b.WriteString(")")
	}
	if strings.EqualFold(first, "WITH") {
		b.WriteString(", ")
	} else {
		b.WriteByte(' ')
	}
	b.WriteString(clean)
	return b.String(), nil
}

// cutWord is the first word of a statement and what is after it.
func cutWord(s string) (word, rest string) {
	s = strings.TrimLeft(s, " \t\n")
	i := 0
	for i < len(s) && nameByte(s[i]) {
		i++
	}
	return s[:i], s[i:]
}

func nameByte(c byte) bool {
	return c == '_' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

// namesIn are the words of a statement outside of texts, and the statement without its INDEXED BY: a view has no
// index of its own, and SQLite refuses the hint there.
func namesIn(query string) (names []string, clean string) {
	var b strings.Builder
	last, skip := 0, 0
	for i := 0; i < len(query); {
		switch c := query[i]; {
		case c == '\'' || c == '"':
			for i++; i < len(query) && query[i] != c; i++ {
			}
			i++
		case nameByte(c):
			start := i
			for i < len(query) && nameByte(query[i]) {
				i++
			}
			w := query[start:i]
			switch {
			case skip == 2:
				// BY
				skip = 1
			case skip == 1:
				// The name of the index.
				skip, last = 0, i
			case strings.EqualFold(w, "INDEXED"):
				b.WriteString(query[last:start])
				skip = 2
			default:
				names = append(names, w)
			}
		default:
			i++
		}
	}
	if last == 0 {
		return names, query
	}
	b.WriteString(query[last:])
	return names, b.String()
}

// rule is what a person sees of a table, as the text of a view with the table's name.
type rule struct {
	// shared is a table that has nothing of a place in it: everybody sees all of it.
	shared bool
	// needs are the views that this one reads.
	needs []string
	// sql is the view. In it, @ stands before the name of a table itself, {S}, {R} and {T} are the sites, the rooms and
	// the teams of the person and {U} is their own id. What is from /*team*/ to /*end*/ is there for a person with a
	// team, from /*seen*/ on when it is asked what they see, and from /*change*/ on when what they may change.
	sql string
	// empty are the columns that are left empty in the rows that show nots, with what they have then; shows is the
	// condition for a row that is shown with all it has.
	shows string
	empty map[string]string
}

// theirs is the rule for a table whose rows are of a device.
var theirs = rule{needs: []string{"my_devices"}, sql: "SELECT t.* FROM @%s t WHERE EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.device_id)"}

// nobody is the rule for what is no place's and shown to those alone who see everything: how devices are signed in to,
// and what dcimsum itself is connected to.
var nobody = rule{sql: "SELECT t.* FROM @%s t WHERE 1 = 0"}

// everyones is the rule for what is the same for every place.
var everyones = rule{shared: true}

// tableRules has the rule of every table, and of the views that these read.
var tableRules = map[string]rule{
	// The rooms that a person is given, the racks in them, and the racks whose devices are all theirs to see but for
	// those of another team.
	"my_rooms":   {sql: "SELECT id FROM @rooms WHERE site_id IN ({S}) OR id IN ({R})"},
	"room_racks": {needs: []string{"my_rooms"}, sql: "SELECT id FROM @racks WHERE room_id IN (SELECT id FROM my_rooms)"},
	"my_racks":   {needs: []string{"room_racks"}, sql: "SELECT id FROM @racks WHERE id IN (SELECT id FROM room_racks)/*team*/ OR team_id IN ({T})/*end*/"},
	// With those of others that a device of theirs stands in, of which they are told the name.
	"named_racks": {needs: []string{"my_racks"}, sql: "SELECT id FROM @racks WHERE id IN (SELECT id FROM my_racks)/*team*/ OR id IN (SELECT rack_id FROM @devices WHERE team_id IN ({T}))/*end*/"},
	"my_devices":  {needs: []string{"room_racks"}, sql: "SELECT id FROM @devices WHERE " + deviceSeen},

	"devices": {needs: []string{"room_racks"}, sql: "SELECT * FROM @devices WHERE " + deviceSeen},
	"racks": {needs: []string{"my_racks"}, sql: "SELECT {*} FROM @racks t WHERE id IN (SELECT id FROM my_racks)/*seen*//*team*/ OR id IN (SELECT rack_id FROM @devices WHERE team_id IN ({T}))/*end*//*end*/",
		shows: "t.id IN (SELECT id FROM my_racks)",
		empty: map[string]string{"description": "''", "tags": "'[]'", "power_budget_w": "NULL", "max_weight_kg": "NULL", "team_id": "NULL"}},
	"rooms": {needs: []string{"my_rooms", "racks"}, sql: "SELECT {*} FROM @rooms t WHERE id IN (SELECT id FROM my_rooms)/*seen*//*team*/ OR id IN (SELECT room_id FROM racks)/*end*//*end*/",
		shows: "t.id IN (SELECT id FROM my_rooms)", empty: map[string]string{"description": "''"}},
	"sites": {needs: []string{"rooms"}, sql: "SELECT {*} FROM @sites t WHERE id IN ({S})/*seen*/ OR id IN (SELECT site_id FROM rooms)/*end*/",
		shows: "t.id IN ({S})", empty: map[string]string{"description": "''"}},
	"room_objects":  {needs: []string{"my_rooms"}, sql: "SELECT * FROM @room_objects WHERE room_id IN (SELECT id FROM my_rooms)"},
	"room_pictures": {needs: []string{"my_rooms"}, sql: "SELECT * FROM @room_pictures WHERE id IN (SELECT id FROM my_rooms)"},

	// A team is seen by its people, and by whoever sees something that is its own.
	"teams": {needs: []string{"devices", "racks"}, sql: "SELECT {*} FROM @teams t WHERE id IN ({T})/*seen*/ OR id IN (SELECT team_id FROM devices) OR id IN (SELECT team_id FROM racks)/*end*/",
		shows: "t.id IN ({T})", empty: map[string]string{"description": "''"}},
	// Its people are seen by its people.
	"team_members": {sql: "SELECT * FROM @team_members WHERE team_id IN ({T}) OR user_id = {U}"},
	"team_groups":  nobody,
	"place_groups": nobody,
	"place_grants": {sql: "SELECT * FROM @place_grants WHERE user_id = {U} OR team_id IN ({T})"},
	// Those who work at the same places, or everywhere: who can be given work there.
	"users": {needs: []string{"my_rooms"}, sql: "SELECT * FROM @users WHERE id = {U}/*seen*/ OR everywhere = 1 OR id IN (SELECT user_id FROM @team_members WHERE team_id IN ({T}))" +
		" OR id IN (SELECT user_id FROM @place_grants WHERE site_id IN ({S}) OR room_id IN (SELECT id FROM my_rooms))/*end*/"},
	"sessions":      {sql: "SELECT * FROM @sessions WHERE user_id = {U}"},
	"tokens":        {sql: "SELECT * FROM @tokens WHERE user_id = {U}"},
	"calendar_keys": {sql: "SELECT * FROM @calendar_keys WHERE user_id = {U}"},
	// One that somebody shared has the names of places in it.
	"saved_views": {sql: "SELECT * FROM @saved_views WHERE user_id = {U}"},

	// A cable is seen by whoever sees one of its ends, and only that end of it; to change it takes both.
	"cables": {needs: []string{"my_devices"}, sql: "SELECT * FROM @cables t WHERE EXISTS (SELECT 1 FROM @cable_ends e WHERE e.cable_id = t.id AND EXISTS (SELECT 1 FROM my_devices v WHERE v.id = e.device_id))" +
		"/*change*/ AND NOT EXISTS (SELECT 1 FROM @cable_ends e WHERE e.cable_id = t.id AND NOT EXISTS (SELECT 1 FROM my_devices v WHERE v.id = e.device_id))/*end*/"},
	"cable_ends": theirs,

	// A network is of a site, and seen by whoever has a room there. One without a site is no place's.
	"prefixes":        {sql: "SELECT * FROM @prefixes WHERE site_id IN ({S})/*seen*/ OR site_id IN (SELECT site_id FROM @rooms WHERE id IN ({R}))/*end*/"},
	"ip_reservations": theirs,

	// The chain of the power: the panels of a room with their circuits, and by name what feeds them.
	"power_panels":   {needs: []string{"my_rooms"}, sql: "SELECT * FROM @power_panels WHERE room_id IN (SELECT id FROM my_rooms)"},
	"power_circuits": {needs: []string{"power_panels"}, sql: "SELECT * FROM @power_circuits WHERE panel_id IN (SELECT id FROM power_panels)"},
	"power_sources": {needs: []string{"power_panels", "my_rooms", "my_devices"}, sql: "SELECT {*} FROM @power_sources t WHERE 1 = 0/*seen*/ OR id IN (SELECT source_id FROM power_panels)/*end*/",
		shows: sourceAlone, empty: map[string]string{"description": "''", "rated_w": "NULL", "device_id": "NULL"}},

	"spares":            {needs: []string{"my_rooms"}, sql: "SELECT * FROM @spares WHERE room_id IN (SELECT id FROM my_rooms)"},
	"rack_reservations": {needs: []string{"my_racks"}, sql: "SELECT * FROM @rack_reservations WHERE rack_id IN (SELECT id FROM my_racks)"},
	// What fields of its own an installation has is the same for everybody; a value is of who sees the whole of its device or rack.
	"custom_fields": everyones,
	"field_values":  {needs: []string{"my_racks", "my_devices"}, sql: "SELECT * FROM @field_values t WHERE EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.device_id) OR rack_id IN (SELECT id FROM my_racks)"},
	"photos":        {needs: []string{"my_racks", "my_devices"}, sql: "SELECT * FROM @photos t WHERE rack_id IN (SELECT id FROM my_racks) OR EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.device_id)"},
	"place_limits":  {needs: []string{"my_rooms", "my_devices"}, sql: "SELECT * FROM @place_limits t WHERE room_id IN (SELECT id FROM my_rooms) OR EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.device_id)"},

	// Faults of what the person sees whole. Those of dcimsum itself are for whoever runs it.
	"issues":        {needs: []string{"my_racks", "my_rooms", "my_devices"}, sql: "SELECT * FROM @issues t WHERE EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.device_id) OR rack_id IN (SELECT id FROM my_racks) OR room_id IN (SELECT id FROM my_rooms)"},
	"ticket_issues": {needs: []string{"issues"}, sql: "SELECT * FROM @ticket_issues WHERE issue_id IN (SELECT id FROM issues)"},
	// A ticket can be of faults in more places than one, and its title names them.
	"tickets": {needs: []string{"issues", "work_orders"}, sql: "SELECT {*} FROM @tickets t WHERE EXISTS (SELECT 1 FROM @ticket_issues i JOIN issues f ON f.id = i.issue_id WHERE i.ticket_id = t.id) OR id IN (SELECT ticket_id FROM work_orders)",
		shows: "NOT EXISTS (SELECT 1 FROM @ticket_issues i WHERE i.ticket_id = t.id AND i.issue_id NOT IN (SELECT id FROM issues))", empty: map[string]string{"title": "''"}},

	// A maintenance window holds for whoever has something in it, and one of everything for all.
	"quiet_times": {needs: []string{"my_racks", "my_rooms", "my_devices"}, sql: "SELECT * FROM @quiet_times t WHERE (" +
		"/*seen*/many = 0 AND coalesce(device_id, rack_id, room_id) IS NULL OR /*end*/" + quietSeen("t") + " OR EXISTS (SELECT 1 FROM @quiet_targets g WHERE g.quiet_time_id = t.id AND (" + quietSeen("g") + ")))" +
		"/*change*/ AND NOT EXISTS (SELECT 1 FROM @quiet_targets g WHERE g.quiet_time_id = t.id AND NOT (" + quietSeen("g") + "))/*end*/"},
	"quiet_targets": {needs: []string{"my_racks", "my_rooms", "my_devices"}, sql: "SELECT * FROM @quiet_targets t WHERE " + quietSeen("t")},

	// A work order is seen by whoever sees all that its steps name (workthings.go). One that names nothing yet is its
	// maker's and of who is to do it.
	"work_orders": {needs: []string{"named_racks", "my_devices"}, sql: "SELECT * FROM @work_orders t WHERE NOT EXISTS (SELECT 1 FROM @work_steps s WHERE s.work_order_id = t.id AND (s.things_known = 0 OR EXISTS (SELECT 1 FROM @work_step_things g" +
		" WHERE g.step_id = s.id AND (g.kind = 'device' AND EXISTS (SELECT 1 FROM @devices d WHERE d.id = g.thing_id) AND NOT EXISTS (SELECT 1 FROM my_devices v WHERE v.id = g.thing_id)" +
		" OR g.kind = 'rack' AND EXISTS (SELECT 1 FROM @racks r WHERE r.id = g.thing_id) AND NOT EXISTS (SELECT 1 FROM named_racks v WHERE v.id = g.thing_id)))))" +
		" AND (user_id = {U} OR assignee_id = {U} OR EXISTS (SELECT 1 FROM @work_step_things g JOIN @work_steps s ON s.id = g.step_id WHERE s.work_order_id = t.id))"},
	"work_step_things": {needs: []string{"work_orders"}, sql: "SELECT * FROM @work_step_things WHERE step_id IN (SELECT id FROM @work_steps WHERE work_order_id IN (SELECT id FROM work_orders))"},
	"work_steps":       {needs: []string{"work_orders"}, sql: "SELECT * FROM @work_steps WHERE work_order_id IN (SELECT id FROM work_orders)"},

	"rack_checks":      {needs: []string{"my_racks"}, sql: "SELECT * FROM @rack_checks WHERE rack_id IN (SELECT id FROM my_racks)"},
	"rack_check_items": {needs: []string{"rack_checks", "my_devices"}, sql: "SELECT * FROM @rack_check_items t WHERE rack_check_id IN (SELECT id FROM rack_checks) AND (device_id IS NULL OR EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.device_id))"},

	// Work that runs for a while names the devices it is of: everybody has their own.
	"jobs": {sql: "SELECT * FROM @jobs WHERE created_by = {U}"},

	// What a line of the audit log may name: a cable by both of its ends, and a maintenance window by all that it is of.
	"both_ends": {needs: []string{"my_devices"}, sql: "SELECT id FROM @cables t WHERE NOT EXISTS (SELECT 1 FROM @cable_ends e WHERE e.cable_id = t.id AND NOT EXISTS (SELECT 1 FROM my_devices v WHERE v.id = e.device_id))"},
	"all_quiet": {needs: []string{"quiet_times", "my_racks", "my_rooms", "my_devices"}, sql: "SELECT id FROM quiet_times q WHERE NOT EXISTS (SELECT 1 FROM @quiet_targets g WHERE g.quiet_time_id = q.id AND NOT (" + quietSeen("g") + "))"},
	// A mark of a check is of a device, which can be somebody else's in a rack of their team.
	"room_checks": {needs: []string{"room_racks"}, sql: "SELECT id FROM @rack_checks WHERE rack_id IN (SELECT id FROM room_racks)"},
	// What the person did, and that something was done to what they see and by whom, without what it was before: that
	// can name another place.
	"audit": {needs: []string{"my_devices", "my_racks", "my_rooms", "both_ends", "photos", "spares", "work_orders", "all_quiet", "rack_reservations", "room_checks", "prefixes",
		"room_objects", "power_panels", "power_circuits", "ip_reservations"},
		sql: "SELECT {*} FROM @audit t WHERE user_id = {U} OR entity = 'device' AND EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.entity_id)" +
			" OR entity = 'rack' AND entity_id IN (SELECT id FROM my_racks) OR entity = 'room' AND entity_id IN (SELECT id FROM my_rooms) OR entity = 'site' AND entity_id IN ({S})" +
			auditOf("cable", "both_ends") + auditOf("photo", "photos") + auditOf("spare", "spares") + auditOf("work_order", "work_orders") + auditOf("quiet_time", "all_quiet") +
			auditOf("rack_reservation", "rack_reservations") + auditOf("rack_check", "room_checks") + auditOf("prefix", "prefixes") + auditOf("room_picture", "my_rooms") +
			auditOf("room_object", "room_objects") + auditOf("power_panel", "power_panels") + auditOf("power_circuit", "power_circuits") + auditOf("reservation", "ip_reservations"),
		shows: "t.user_id = {U}", empty: map[string]string{"before": "NULL", "after": "NULL", "ip": "''", "request_id": "''"}},

	// A cluster is seen by its nodes, and where it is asked is not.
	"clusters": {needs: []string{"cluster_nodes"}, sql: "SELECT {*} FROM @clusters t WHERE 1 = 0/*seen*/ OR id IN (SELECT cluster_id FROM cluster_nodes)/*end*/",
		shows: "1 = 0", empty: map[string]string{"url": "''", "ca": "''", "username": "''", "description": "''", "error": "''", "detail": "''"}},
	"cluster_nodes": theirs,
	"cluster_picks": theirs,

	// The hours of the places a person sees. What they see in all is their rooms, or their teams' own, added up: for
	// somebody with both the two overlap, and it is added up from the devices each time (hoursOfPlaces).
	"place_hours": {needs: []string{"my_rooms", "my_racks"}, sql: "SELECT kind, place_id, hour, watts, peak, devices, metered, inlet, units, present FROM @place_hours" +
		" WHERE kind = 'room' AND place_id IN (SELECT id FROM my_rooms) OR kind = 'rack' AND place_id IN (SELECT id FROM my_racks) OR kind = 'team' AND place_id IN ({T})" +
		" UNION ALL SELECT 'all', 0, hour, sum(watts), sum(peak), CAST(sum(devices) AS INTEGER), CAST(sum(metered) AS INTEGER), max(inlet), CAST(sum(units) AS INTEGER), CAST(sum(present) AS INTEGER) FROM @place_hours" +
		" WHERE kind = 'room' AND place_id IN (SELECT id FROM my_rooms) OR kind = 'team' AND place_id IN ({T}) GROUP BY hour"},

	// What LLDP saw leads to another device, and is there for whoever sees that one as well.
	"observed_neighbors": {needs: []string{"my_devices", "devices"}, sql: "SELECT t.* FROM @observed_neighbors t WHERE EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.device_id) AND " +
		"(t.short_name <> '' AND t.short_name IN (SELECT " + shortOf("name") + " FROM devices UNION SELECT " + shortOf("recorded_hostname") + " FROM devices)" +
		" OR t.chassis_key <> '' AND t.chassis_key IN (SELECT a.mac FROM @observed_addresses a WHERE EXISTS (SELECT 1 FROM my_devices v WHERE v.id = a.device_id))" +
		" OR t.mgmt_address <> '' AND t.mgmt_address IN (SELECT host_ip FROM devices WHERE host_ip IS NOT NULL UNION SELECT bmc_address FROM devices WHERE bmc_address IS NOT NULL UNION SELECT snmp_address FROM devices WHERE snmp_address IS NOT NULL))"},
	"drift_items": {needs: []string{"my_devices", "observed_neighbors"}, sql: "SELECT t.* FROM @drift_items t WHERE EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.device_id) AND (t.kind NOT IN ('cable', 'neighbor')" +
		" OR EXISTS (SELECT 1 FROM observed_neighbors n WHERE n.device_id = t.device_id AND n.local_port = t.field)" +
		" AND NOT EXISTS (SELECT 1 FROM @cable_ends a JOIN @cable_ends b ON b.cable_id = a.cable_id AND b.side <> a.side WHERE a.device_id = t.device_id AND a.port = t.field AND NOT EXISTS (SELECT 1 FROM my_devices v WHERE v.id = b.device_id)))"},
	// The same as the device's own words, with the neighbors of others in them.
	"facts":        {needs: []string{"my_devices"}, sql: "SELECT t.* FROM @facts t WHERE EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.device_id) AND t.key NOT IN " + neighborFacts},
	"fact_changes": {needs: []string{"my_devices"}, sql: "SELECT t.* FROM @fact_changes t WHERE EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.device_id) AND t.key NOT IN " + neighborFacts},
	"raw_outputs":  nobody,

	"access_paths": {needs: []string{"devices"}, sql: "SELECT {*} FROM @access_paths t WHERE id IN (SELECT access_path_id FROM devices) OR id IN (SELECT bmc_access_path_id FROM devices)",
		shows: "1 = 0", empty: map[string]string{"description": "''"}},

	"device_credentials": theirs, "auth_strikes": theirs, "runs": theirs, "power_actions": theirs, "power_steps": theirs, "fact_missing": theirs,
	"observed_addresses": theirs, "observed_macs": theirs, "device_now": theirs, "samples": theirs, "sample_hours": theirs, "pdu_circuits": theirs,
	"snmp_definition_devices": theirs, "device_events": theirs, "bmc_now": theirs, "device_peaks": theirs, "serial_log": theirs,

	"access_path_hops": nobody, "credentials": nobody, "credential_rules": nobody, "host_keys": nobody, "tls_pins": nobody, "secret_stores": nobody, "store_secrets": nobody,
	"scans": nobody, "scan_finds": nobody, "netboxes": nobody, "netbox_secrets": nobody, "netbox_items": nobody, "netbox_runs": nobody, "opendcims": nobody, "opendcim_secrets": nobody,
	"identity_providers": nobody, "identity_secrets": nobody, "saml_keys": nobody, "saml_answers": nobody, "saml_used": nobody, "cluster_secrets": nobody,
	"alert_channels": nobody, "alert_channel_rooms": nobody, "alert_secrets": nobody, "alert_told": nobody, "alert_sends": nobody, "example_items": nobody,

	// What is the same for every place: the settings, the roles and the models of devices, how the makers' devices are
	// read, and what the servers of dcimsum tell each other.
	"meta": everyones, "settings": everyones, "device_roles": everyones, "device_models": everyones, "snmp_definitions": everyones, "sample_series": everyones,
	"servers": everyones, "leader": everyones, "events": everyones, "storage_days": everyones,
}

// deviceSeen is the condition for a device: in a rack of a room that the person is given, or of one of their teams. One
// that has no team of its own is of the team that its rack is of.
const deviceSeen = "rack_id IN (SELECT id FROM room_racks)/*team*/ OR team_id IN ({T}) OR team_id IS NULL AND rack_id IN (SELECT id FROM @racks WHERE team_id IN ({T}))/*end*/"

// sourceAlone is a source that feeds nothing which the person does not see: they are told what it can give as well.
const sourceAlone = "(t.device_id IS NULL OR EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.device_id)) AND NOT EXISTS (SELECT 1 FROM @power_panels p WHERE p.source_id = t.id AND (p.room_id NOT IN (SELECT id FROM my_rooms)" +
	" OR EXISTS (SELECT 1 FROM @power_circuits c JOIN @pdu_circuits l ON l.circuit_id = c.id WHERE c.panel_id = p.id AND NOT EXISTS (SELECT 1 FROM my_devices v WHERE v.id = l.device_id))))"

// neighborFacts are the facts that name other devices.
const neighborFacts = "('lldp.neighbors', 'ib.neighbors')"

// quietSeen is the condition for a row that names a device, a rack or a room, or none of them. It is never null, as its
// opposite is asked for as well.
func quietSeen(t string) string {
	return "EXISTS (SELECT 1 FROM my_devices v WHERE v.id = " + t + ".device_id) OR EXISTS (SELECT 1 FROM my_racks v WHERE v.id = " + t + ".rack_id) OR EXISTS (SELECT 1 FROM my_rooms v WHERE v.id = " + t + ".room_id)"
}

// auditOf is the condition for the entries of what is in a table.
func auditOf(entity, table string) string {
	return " OR entity = '" + entity + "' AND entity_id IN (SELECT id FROM " + table + ")"
}

// shortOf is a name up to its first dot in small letters, as short_name of what LLDP saw.
func shortOf(column string) string {
	return "lower(substr(" + column + ", 1, instr(" + column + " || '.', '.') - 1))"
}

// order has a view after those that it reads.
var order = func() []string {
	var out []string
	done := map[string]bool{}
	var add func(name string)
	add = func(name string) {
		if done[name] {
			return
		}
		done[name] = true
		for _, n := range tableRules[name].needs {
			add(n)
		}
		out = append(out, name)
	}
	for _, name := range sortedKeys(tableRules) {
		add(name)
	}
	return out
}()

// view is the text of a rule for one scope.
func (c *scoping) view(name string, sc *scope) string {
	r := tableRules[name]
	text := r.sql
	if strings.Contains(text, "%s") {
		text = fmt.Sprintf(text, name)
	}
	if strings.Contains(text, "{*}") {
		text = strings.Replace(text, "{*}", c.columnsOf(name, r), 1)
	}
	text = parts(text, map[string]bool{"/*team*/": !sc.noTeams(), "/*seen*/": !sc.whole, "/*change*/": sc.whole})
	return strings.NewReplacer("@", c.here, "{S}", sc.sites, "{R}", sc.rooms, "{T}", sc.teams, "{U}", strconv.FormatInt(sc.user, 10)).Replace(text)
}

// columnsOf are the columns of a table, those that are left empty with the condition for that.
func (c *scoping) columnsOf(name string, r rule) string {
	cols := c.columns[name]
	out := make([]string, len(cols))
	for i, col := range cols {
		out[i] = "t." + col
		if v, ok := r.empty[col]; ok {
			out[i] = "CASE WHEN " + r.shows + " THEN t." + col + " ELSE " + v + " END AS " + col
		}
	}
	return strings.Join(out, ", ")
}

// parts keeps or drops what stands between a mark and its end. One can stand in another.
func parts(text string, keep map[string]bool) string {
	var b strings.Builder
	var kept []bool
	for {
		at := strings.Index(text, "/*")
		if at < 0 {
			b.WriteString(text)
			return b.String()
		}
		if !slices.Contains(kept, false) {
			b.WriteString(text[:at])
		}
		end := at + strings.Index(text[at:], "*/") + 2
		if mark := text[at:end]; mark == "/*end*/" {
			kept = kept[:len(kept)-1]
		} else {
			kept = append(kept, keep[mark])
		}
		text = text[end:]
	}
}
