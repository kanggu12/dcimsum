package store

import (
	"cmp"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/kanggu12/dcimsum/internal/health"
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
	// all is of somebody who sees everything and asks for a part of it: what is there is there with all it has.
	all bool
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

// Operating is the context in which only that is there which stands in the places that the person is an operator of, for what
// takes that role: of those who see all of it, too.
func Operating(ctx context.Context) context.Context {
	v := accessingOf(ctx)
	if v == nil {
		return ctx
	}
	sees := v.access.of("operator", false)
	if sees != nil {
		sees.all = !v.access.Narrow()
	}
	return v.with(ctx, sees)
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

// Together is the context for an answer that is kept for all who see the same places, whoever of them asked first: what is
// of one person, as their own work, is in it for nobody.
func Together(ctx context.Context) context.Context {
	v := accessingOf(ctx)
	if v == nil || v.sees == nil {
		return ctx
	}
	sees := *v.sees
	sees.user = 0
	return v.with(ctx, &sees)
}

// ScopeKey tells answers that are kept for a while apart: two contexts with the same key see the same.
func ScopeKey(ctx context.Context) string {
	sc := scopeOf(ctx)
	if sc == nil {
		return ""
	}
	return fmt.Sprintf("s%s r%s t%s u%d %t", sc.sites, sc.rooms, sc.teams, sc.user, sc.all)
}

// scoping puts the rules into the SQL of one database.
type scoping struct {
	// here is the name of the schema the tables are in, with its dot, by which a view of the same name reaches them.
	here string
	// hint is what has the database put a view into the statement and not work it out by itself first.
	hint string
	// columns are those of the tables of which some are left empty.
	columns map[string][]string
	// said is told each statement, for a test that counts them.
	said func(query string)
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
	if c.said != nil {
		c.said(query)
	}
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
	if name := unruled(clean); name != "" {
		return "", fmt.Errorf("%w: it reads %s, which has no rule", errScope, name)
	}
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
		add(strings.ToLower(n))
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
			start := i + 1
			for i++; i < len(query) && query[i] != c; i++ {
			}
			if c == '"' {
				// A name all the same.
				names = append(names, query[start:min(i, len(query))])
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

// clauses are the words after which a statement names no table any more.
var clauses = []string{"SELECT", "WHERE", "GROUP", "ORDER", "HAVING", "LIMIT", "UNION", "INTERSECT", "EXCEPT", "WINDOW", "VALUES", "SET"}

// unruled is the first table that a statement reads and that has no rule, empty for none. A statement that reads a table
// which somebody has added without a rule is refused then, and does not give all of it. The tables stand after FROM and
// JOIN and the commas between them; a name that the statement gives to a query of its own is none.
func unruled(query string) string {
	type level struct{ from, next bool }
	at := []level{{}}
	last := ""
	for i := 0; i < len(query); {
		now := &at[len(at)-1]
		switch c := query[i]; {
		case c == '\'':
			for i++; i < len(query) && query[i] != c; i++ {
			}
			i++
		case c == '(':
			// A query of its own, or a join in brackets, which goes on with a table.
			at = append(at, level{from: now.next, next: now.next})
			at[len(at)-2].next = false
			i++
		case c == ')':
			if len(at) > 1 {
				at = at[:len(at)-1]
			}
			i++
		case c == ',':
			now.next = now.from
			i++
		case nameByte(c) || c == '"' || c == '`' || c == '[':
			start, end := i, i
			if nameByte(c) {
				for i < len(query) && nameByte(query[i]) {
					i++
				}
				end = i
			} else {
				if c == '[' {
					c = ']'
				}
				for i++; i < len(query) && query[i] != c; i++ {
				}
				start, end = start+1, min(i, len(query))
				i++
			}
			word := query[start:end]
			up := strings.ToUpper(word)
			switch {
			case up == "FROM" && last != "DISTINCT":
				now.from, now.next = true, true
			case up == "JOIN":
				now.from, now.next = true, true
			case slices.Contains(clauses, up):
				now.from, now.next = false, false
			case now.next && up != "LATERAL" && up != "ONLY":
				now.next = false
				rest := strings.TrimLeft(query[i:], " \t\n")
				name := strings.ToLower(word)
				if strings.HasPrefix(rest, "(") {
					// A function that gives rows.
					break
				}
				if _, ok := tableRules[name]; strings.HasPrefix(rest, ".") || !ok && !itsOwn(query, name) {
					return word
				}
			}
			last = up
		default:
			i++
		}
	}
	return ""
}

// itsOwn is whether a statement gives a name to a query of its own: name AS (, or name (columns) AS (.
func itsOwn(query, name string) bool {
	low := strings.ToLower(query)
	for from := 0; ; {
		i := strings.Index(low[from:], name)
		if i < 0 {
			return false
		}
		i += from
		from = i + len(name)
		if i > 0 && nameByte(low[i-1]) || from < len(low) && nameByte(low[from]) {
			continue
		}
		rest := strings.TrimLeft(low[from:], " \t\n")
		if strings.HasPrefix(rest, "(") {
			_, rest, _ = strings.Cut(rest, ")")
			rest = strings.TrimLeft(rest, " \t\n")
		}
		if word, after := cutWord(rest); word == "as" {
			if word, more := cutWord(after); word == "not" || word == "materialized" {
				if after = more; word == "not" {
					_, after = cutWord(after)
				}
			}
			if strings.HasPrefix(strings.TrimLeft(after, " \t\n"), "(") {
				return true
			}
		}
	}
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
	// told are the columns that every row has. empty are those that are left empty in a row for which shows is not so, with
	// what they have then, or for which their own condition in when is not. One that is in neither, as it is new, is null
	// there. The three are for a view that lists its columns ({*}).
	told  string
	shows string
	empty map[string]string
	when  map[string]string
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
		told:  "id room_id name row_label x_mm y_mm rotation width_mm depth_mm height_u status locked version created_at updated_at",
		shows: "t.id IN (SELECT id FROM my_racks)",
		empty: map[string]string{"description": "''", "tags": "'[]'", "power_budget_w": "NULL", "max_weight_kg": "NULL", "team_id": "NULL"}},
	"rooms": {needs: []string{"my_rooms", "racks"}, sql: "SELECT {*} FROM @rooms t WHERE id IN (SELECT id FROM my_rooms)/*seen*//*team*/ OR id IN (SELECT room_id FROM racks)/*end*//*end*/",
		told:  "id site_id name width_mm depth_mm tile_mm version created_at updated_at",
		shows: "t.id IN (SELECT id FROM my_rooms)", empty: map[string]string{"description": "''"}},
	"sites": {needs: []string{"rooms"}, sql: "SELECT {*} FROM @sites t WHERE id IN ({S})/*seen*/ OR id IN (SELECT site_id FROM rooms)/*end*/",
		told:  "id name version created_at updated_at",
		shows: "t.id IN ({S})", empty: map[string]string{"description": "''"}},
	"room_objects":  {needs: []string{"my_rooms"}, sql: "SELECT * FROM @room_objects WHERE room_id IN (SELECT id FROM my_rooms)"},
	"room_pictures": {needs: []string{"my_rooms"}, sql: "SELECT * FROM @room_pictures WHERE id IN (SELECT id FROM my_rooms)"},

	// A team is seen by its people, and by whoever sees something that is its own.
	"teams": {needs: []string{"devices", "racks"}, sql: "SELECT {*} FROM @teams t WHERE id IN ({T})/*seen*/ OR id IN (SELECT team_id FROM devices) OR id IN (SELECT team_id FROM racks)/*end*/",
		told:  "id name mark version created_at updated_at",
		shows: "t.id IN ({T})", empty: map[string]string{"description": "''"}},
	// Its people are seen by its people.
	"team_members": {sql: "SELECT * FROM @team_members WHERE team_id IN ({T}) OR user_id = {U}"},
	"team_groups":  nobody,
	"place_groups": nobody,
	"place_grants": {sql: "SELECT * FROM @place_grants WHERE user_id = {U} OR team_id IN ({T})"},
	// Those who work at the same places, or everywhere: who can be given work there.
	"users": {needs: []string{"my_rooms"}, sql: "SELECT * FROM @users WHERE id = {U}/*seen*/ OR everywhere = 1 OR id IN (SELECT user_id FROM @team_members WHERE team_id IN ({T}))" +
		" OR id IN (SELECT user_id FROM @place_grants WHERE site_id IN ({S}) OR room_id IN (SELECT id FROM my_rooms))/*end*/"},
	"sessions":       {sql: "SELECT * FROM @sessions WHERE user_id = {U}"},
	"tokens":         {sql: "SELECT * FROM @tokens WHERE user_id = {U}"},
	"second_steps":   {sql: "SELECT * FROM @second_steps WHERE user_id = {U}"},
	"recovery_codes": {sql: "SELECT * FROM @recovery_codes WHERE user_id = {U}"},
	"calendar_keys":  {sql: "SELECT * FROM @calendar_keys WHERE user_id = {U}"},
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
		told:  "id name kind side version created_at updated_at",
		shows: "NOT " + sourceShared("t.id"), empty: map[string]string{"description": "''", "rated_w": "NULL", "device_id": "NULL"},
		// Which UPS it is they are told when they see that.
		when: map[string]string{"device_id": "EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.device_id)"}},

	// What the facility of a site or a room took: of all of it, and so for whoever sees all of it.
	"energy_meters": {needs: []string{"my_rooms"}, sql: "SELECT * FROM @energy_meters WHERE site_id IN ({S}) OR room_id IN (SELECT id FROM my_rooms)"},
	"energy_hours":  {needs: []string{"energy_meters"}, sql: "SELECT * FROM @energy_hours WHERE meter_id IN (SELECT id FROM energy_meters)"},
	"energy_months": {needs: []string{"my_rooms"}, sql: "SELECT * FROM @energy_months WHERE site_id IN ({S}) OR room_id IN (SELECT id FROM my_rooms)"},

	// How dependable a device was is told to who sees it, and of one that is gone to who sees where it was.
	"reliability_devices": {needs: []string{"my_rooms", "my_devices"}, sql: "SELECT * FROM @reliability_devices t WHERE EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.id) OR gone_at IS NOT NULL AND (room_id IN (SELECT id FROM my_rooms)/*team*/ OR team_id IN ({T})/*end*/)"},
	"reliability_spans":   {needs: []string{"reliability_devices"}, sql: "SELECT t.* FROM @reliability_spans t WHERE EXISTS (SELECT 1 FROM reliability_devices v WHERE v.id = t.device_id)"},
	"reliability_issues":  {needs: []string{"reliability_devices"}, sql: "SELECT t.* FROM @reliability_issues t WHERE EXISTS (SELECT 1 FROM reliability_devices v WHERE v.id = t.device_id)"},
	// That of a site is the one of its rooms as well, for whoever has one of these.
	"reliability_targets": {needs: []string{"my_rooms"}, sql: "SELECT * FROM @reliability_targets WHERE site_id IN ({S}) OR room_id IN (SELECT id FROM my_rooms)/*team*/ OR team_id IN ({T})/*end*//*seen*/ OR site_id IN (SELECT site_id FROM @rooms WHERE id IN ({R}))/*end*/"},

	"spares":            {needs: []string{"my_rooms"}, sql: "SELECT * FROM @spares WHERE room_id IN (SELECT id FROM my_rooms)"},
	"rack_reservations": {needs: []string{"my_racks"}, sql: "SELECT * FROM @rack_reservations WHERE rack_id IN (SELECT id FROM my_racks)"},
	// The record of a device that leaves is of the room that it stood in, and of who sees the device while it is there.
	"disposals": {needs: []string{"my_rooms", "my_devices"}, sql: "SELECT * FROM @disposals t WHERE device_id IS NULL AND room_id IN (SELECT id FROM my_rooms) OR EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.device_id)"},
	// A return is seen by whoever sees all that goes back with it, and the room of what is of no device any more.
	"rmas": {needs: []string{"my_rooms", "my_devices"}, sql: "SELECT * FROM @rmas t WHERE EXISTS (SELECT 1 FROM @rma_items i WHERE i.rma_id = t.id) AND NOT EXISTS (SELECT 1 FROM @rma_items i WHERE i.rma_id = t.id AND NOT (" +
		"i.device_id IS NOT NULL AND EXISTS (SELECT 1 FROM my_devices v WHERE v.id = i.device_id) OR i.device_id IS NULL AND coalesce(i.room_id, 0) IN (SELECT id FROM my_rooms)))"},
	"rma_items": {needs: []string{"rmas"}, sql: "SELECT * FROM @rma_items WHERE rma_id IN (SELECT id FROM rmas)"},
	"rma_notes": {needs: []string{"rmas"}, sql: "SELECT * FROM @rma_notes WHERE rma_id IN (SELECT id FROM rmas)"},
	// A report of what went wrong is seen by whoever sees all that it is of, as a return is, and one of nothing yet by who
	// wrote it.
	"rcas": {needs: []string{"my_rooms", "my_devices"}, sql: "SELECT * FROM @rcas t WHERE (EXISTS (SELECT 1 FROM @rca_things i WHERE i.rca_id = t.id) OR t.user_id = {U}) AND NOT EXISTS (SELECT 1 FROM @rca_things i WHERE i.rca_id = t.id AND NOT (" +
		"i.device_id IS NOT NULL AND EXISTS (SELECT 1 FROM my_devices v WHERE v.id = i.device_id) OR i.device_id IS NULL AND coalesce(i.room_id, 0) IN (SELECT id FROM my_rooms)))"},
	"rca_things":     {needs: []string{"rcas"}, sql: "SELECT * FROM @rca_things WHERE rca_id IN (SELECT id FROM rcas)"},
	"rca_issues":     {needs: []string{"rcas"}, sql: "SELECT * FROM @rca_issues WHERE rca_id IN (SELECT id FROM rcas)"},
	"rca_causes":     {needs: []string{"rcas"}, sql: "SELECT * FROM @rca_causes WHERE rca_id IN (SELECT id FROM rcas)"},
	"rca_actions":    {needs: []string{"rcas"}, sql: "SELECT * FROM @rca_actions WHERE rca_id IN (SELECT id FROM rcas)"},
	"rca_entries":    {needs: []string{"rcas"}, sql: "SELECT * FROM @rca_entries WHERE rca_id IN (SELECT id FROM rcas)"},
	"disposal_disks": {needs: []string{"disposals"}, sql: "SELECT * FROM @disposal_disks WHERE disposal_id IN (SELECT id FROM disposals)"},
	// What fields of its own an installation has is the same for everybody; a value is of who sees the whole of its device or rack.
	"custom_fields": everyones,
	// Each is asked for by what nobody guesses, which stands in the text it is in.
	"text_pictures": everyones,
	"field_values":  {needs: []string{"my_racks", "my_devices"}, sql: "SELECT * FROM @field_values t WHERE EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.device_id) OR rack_id IN (SELECT id FROM my_racks)"},
	"photos":        {needs: []string{"my_racks", "my_devices"}, sql: "SELECT * FROM @photos t WHERE rack_id IN (SELECT id FROM my_racks) OR EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.device_id)"},
	"place_limits":  {needs: []string{"my_rooms", "my_devices"}, sql: "SELECT * FROM @place_limits t WHERE room_id IN (SELECT id FROM my_rooms) OR EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.device_id)"},

	// Faults of what the person sees whole. Those of dcimsum itself are for whoever runs it. A fault of the power names a
	// part of the chain, which can hang in another room, and says what it carries for others as well.
	"issues": {needs: []string{"my_racks", "my_rooms", "my_devices"},
		sql: "SELECT {*} FROM @issues t WHERE " + issueSeen,
		// is_open is there in MySQL alone, for its index of the faults that are not over.
		told: "id device_id rack_id room_id code level limit_value unit opened_at closed_at acked_at acked_by ack_note part_level part_id other_level other_id is_open",
		when: map[string]string{
			"subject": "t.code NOT IN " + chainCodes + " OR " + partSeen("part"),
			"detail":  "t.code <> '" + health.PowerFailoverOver + "' OR " + partSeen("other"),
			"value":   "t.code NOT IN ('" + health.PowerOver + "', '" + health.PowerFailoverOver + "') OR " + partAlone,
		},
		empty: map[string]string{"subject": "''", "detail": "''", "value": "NULL"}},
	"ticket_issues": {needs: []string{"issues"}, sql: "SELECT * FROM @ticket_issues WHERE issue_id IN (SELECT id FROM issues)"},
	// A ticket can be of faults in more places than one, and its title names them: also one that is deleted since, which is
	// in linked alone.
	"tickets": {needs: []string{"issues", "work_orders", "my_racks", "my_rooms", "my_devices"}, sql: "SELECT {*} FROM @tickets t WHERE EXISTS (SELECT 1 FROM @ticket_issues i JOIN issues f ON f.id = i.issue_id WHERE i.ticket_id = t.id) OR id IN (SELECT ticket_id FROM work_orders)",
		told:  "id channel_id kind ref remote_id ticket_key url state state_id phase back_to gone linked created_by created_at changed_at checked_at check_at",
		shows: "max(t.linked, (SELECT count(*) FROM @ticket_issues l WHERE l.ticket_id = t.id)) = (SELECT count(*) FROM @ticket_issues l JOIN (SELECT t.id FROM @issues t WHERE (" + issueSeen + ") AND " + issueWhole + ") f ON f.id = l.issue_id WHERE l.ticket_id = t.id)",
		empty: map[string]string{"title": "''"}},

	// A maintenance window holds for whoever has something in it, and one of everything for all.
	"quiet_times": {needs: []string{"my_racks", "my_rooms", "my_devices"}, sql: "SELECT * FROM @quiet_times t WHERE (" +
		"/*seen*/many = 0 AND coalesce(device_id, rack_id, room_id) IS NULL OR /*end*/" + quietSeen("t") + " OR EXISTS (SELECT 1 FROM @quiet_targets g WHERE g.quiet_time_id = t.id AND (" + quietSeen("g") + ")))" +
		"/*change*/ AND NOT EXISTS (SELECT 1 FROM @quiet_targets g WHERE g.quiet_time_id = t.id AND NOT (" + quietSeen("g") + "))/*end*/"},
	"quiet_targets": {needs: []string{"my_racks", "my_rooms", "my_devices"}, sql: "SELECT * FROM @quiet_targets t WHERE " + quietSeen("t")},

	// A work order is seen by whoever sees all that its steps name (workthings.go), and of what is deleted the room that it
	// stood in or the team that it was of. One that names nothing yet, or something of which nobody can say that any more, is
	// its maker's and of who is to do it.
	"work_orders": {needs: []string{"named_racks", "my_devices", "my_rooms"}, sql: "SELECT * FROM @work_orders t WHERE NOT EXISTS (SELECT 1 FROM @work_steps s WHERE s.work_order_id = t.id AND (s.things_known = 0 OR EXISTS (SELECT 1 FROM @work_step_things g" +
		" WHERE g.step_id = s.id AND (g.kind = 'device' AND NOT EXISTS (SELECT 1 FROM my_devices v WHERE v.id = g.thing_id) AND (NOT " + goneTheirs + " OR EXISTS (SELECT 1 FROM @devices d WHERE d.id = g.thing_id))" +
		" OR g.kind = 'rack' AND NOT EXISTS (SELECT 1 FROM named_racks v WHERE v.id = g.thing_id) AND (NOT " + goneTheirs + " OR EXISTS (SELECT 1 FROM @racks r WHERE r.id = g.thing_id))))))" +
		" AND (" + ownWork + " OR EXISTS (SELECT 1 FROM @work_step_things g JOIN @work_steps s ON s.id = g.step_id WHERE s.work_order_id = t.id))"},
	"work_step_things": {needs: []string{"work_orders"}, sql: "SELECT * FROM @work_step_things WHERE step_id IN (SELECT id FROM @work_steps WHERE work_order_id IN (SELECT id FROM work_orders))"},
	"work_steps":       {needs: []string{"work_orders"}, sql: "SELECT * FROM @work_steps WHERE work_order_id IN (SELECT id FROM work_orders)"},

	"rack_checks": {needs: []string{"my_racks"}, sql: "SELECT * FROM @rack_checks WHERE rack_id IN (SELECT id FROM my_racks)"},
	// A mark without a device is of what was found, or of a device that is deleted since: whose that was is not known, and
	// it is told to who has the room.
	"rack_check_items": {needs: []string{"rack_checks", "room_checks", "my_devices"}, sql: "SELECT * FROM @rack_check_items t WHERE rack_check_id IN (SELECT id FROM rack_checks)" +
		" AND (device_id IS NULL AND (verdict = 'added' OR rack_check_id IN (SELECT id FROM room_checks)) OR EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.device_id))"},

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
		"room_objects", "power_panels", "power_circuits", "ip_reservations", "disposals", "rmas", "rcas"},
		sql: "SELECT {*} FROM @audit t WHERE user_id = {U} OR entity = 'device' AND EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.entity_id)" +
			" OR entity = 'rack' AND entity_id IN (SELECT id FROM my_racks) OR entity = 'room' AND entity_id IN (SELECT id FROM my_rooms) OR entity = 'site' AND entity_id IN ({S})" +
			auditOf("cable", "both_ends") + auditOf("photo", "photos") + auditOf("spare", "spares") + auditOf("work_order", "work_orders") + auditOf("quiet_time", "all_quiet") +
			auditOf("rack_reservation", "rack_reservations") + auditOf("rack_check", "room_checks") + auditOf("prefix", "prefixes") + auditOf("room_picture", "my_rooms") +
			auditOf("room_object", "room_objects") + auditOf("power_panel", "power_panels") + auditOf("power_circuit", "power_circuits") + auditOf("reservation", "ip_reservations") + auditOf("disposal", "disposals") + auditOf("rma", "rmas") + auditOf("rca", "rcas"),
		told:  "id at user_id token_id actor action entity entity_id verb",
		shows: "t.user_id = {U}", empty: map[string]string{"before": "NULL", "after": "NULL", "ip": "''", "request_id": "''", "summary": "''"},
		// What an entry says of these is the name of the thing itself. Of the others it names what they were at or went
		// to, and they are called as they are now (nameEntries).
		when: map[string]string{"summary": "t.user_id = {U} OR t.entity IN ('device', 'rack', 'room', 'room_picture', 'site', 'prefix', 'power_panel')"}},
	// What was taken out of the spare parts and put back: how many of a part of theirs, by whomever. The names in it are
	// looked at one by one (ListSpareMoves).
	"spare_moves": {needs: []string{"spares"}, sql: "SELECT id, at, user_id, actor, verb, entity, entity_id, summary, after FROM @audit WHERE entity = 'spare' AND verb IN ('take', 'put') AND (user_id = {U} OR entity_id IN (SELECT id FROM spares))"},

	// A cluster is seen by its nodes, and where it is asked is not.
	"clusters": {needs: []string{"cluster_nodes"}, sql: "SELECT {*} FROM @clusters t WHERE 1 = 0/*seen*/ OR id IN (SELECT cluster_id FROM cluster_nodes)/*end*/",
		told:  "id name kind enabled issues drain software asked_at answered_at version created_at updated_at",
		shows: "1 = 0", empty: map[string]string{"url": "''", "ca": "''", "username": "''", "description": "''", "error": "''", "detail": "''", "labels": "'[]'", "device_id": "NULL", "has_secret": "0", "left_out": "0"}},
	"cluster_nodes": theirs,
	"cluster_picks": theirs,

	// The hours of the places a person sees. What they see in all is their rooms, or their teams' own, added up: for
	// somebody with both the two overlap, and hoursOfBoth puts them together.
	"place_hours": {needs: []string{"my_rooms", "my_racks"}, sql: "SELECT kind, place_id, hour, watts, peak, devices, metered, inlet, units, present FROM @place_hours" +
		" WHERE kind = 'room' AND place_id IN (SELECT id FROM my_rooms) OR kind = 'rack' AND place_id IN (SELECT id FROM my_racks) OR kind = 'team' AND place_id IN ({T})" +
		" UNION ALL SELECT 'all', 0, hour, sum(watts), sum(peak), CAST(sum(devices) AS INTEGER), CAST(sum(metered) AS INTEGER), max(inlet), CAST(sum(units) AS INTEGER), CAST(sum(present) AS INTEGER) FROM @place_hours" +
		" WHERE kind = 'room' AND place_id IN (SELECT id FROM my_rooms) OR kind = 'team' AND place_id IN ({T}) GROUP BY hour"},

	// The names that the devices are known by to their neighbors, and whether all that have one are the person's. They stand
	// in a view of their own, which is worked out once: a UNION within an IN is worked out for every row by MySQL.
	"short_names": {needs: []string{"my_devices"}, sql: "SELECT n, min(mine) AS mine FROM (SELECT " + shortOf("d.name") + " AS n, " + isMine + " AS mine FROM @devices d" +
		" UNION ALL SELECT " + shortOf("d.recorded_hostname") + ", " + isMine + " FROM @devices d WHERE d.recorded_hostname <> '') s WHERE n <> '' GROUP BY n"},
	// What LLDP saw leads to another device, and is there for whoever sees that one as well. It must not be one of others
	// too: an address that somebody writes down for a device of their own makes no neighbor theirs.
	"observed_neighbors": {needs: []string{"my_devices", "short_names"}, sql: "SELECT t.* FROM " + sawNeighbors + " WHERE EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.device_id) AND " + neighborTold},
	// What does not match at a port names what is on record there, beyond the patch panels, and one of those that are seen.
	"drift_items": {needs: []string{"my_devices", "short_names"}, sql: "SELECT i.* FROM @drift_items i WHERE EXISTS (SELECT 1 FROM my_devices v WHERE v.id = i.device_id) AND (i.kind NOT IN ('cable', 'neighbor')" +
		" OR EXISTS (SELECT 1 FROM " + sawNeighbors + " WHERE t.device_id = i.device_id AND t.local_port = i.field AND " + neighborTold + ")" +
		" AND NOT EXISTS (SELECT 1 FROM " + sawNeighbors + " WHERE t.device_id = i.device_id AND t.local_port = i.field AND NOT " + neighborTold + ")" +
		" AND (i.kind = 'neighbor' OR EXISTS (SELECT 1 FROM my_devices v WHERE v.id = i.peer_id))" +
		" AND NOT EXISTS (SELECT 1 FROM @cable_ends a JOIN @cable_ends b ON b.cable_id = a.cable_id AND b.side <> a.side WHERE a.device_id = i.device_id AND a.port = i.field AND NOT EXISTS (SELECT 1 FROM my_devices v WHERE v.id = b.device_id)))"},
	// The same as the device's own words, with the neighbors of others in them.
	"facts":        {needs: []string{"my_devices"}, sql: "SELECT t.* FROM @facts t WHERE EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.device_id) AND t.key NOT IN " + neighborFacts},
	"fact_changes": {needs: []string{"my_devices"}, sql: "SELECT t.* FROM @fact_changes t WHERE EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.device_id) AND t.key NOT IN " + neighborFacts},
	"raw_outputs":  nobody,

	"access_paths": {needs: []string{"devices"}, sql: "SELECT {*} FROM @access_paths t WHERE id IN (SELECT access_path_id FROM devices) OR id IN (SELECT bmc_access_path_id FROM devices)",
		told:  "id name gateway_id version created_at updated_at",
		shows: "1 = 0", empty: map[string]string{"description": "''"}},
	// Of a gateway that something of theirs is reached through they are told its name and whether it is connected. Where it
	// stands and what else it reaches is for those who see everything.
	"gateways": {needs: []string{"access_paths"}, sql: "SELECT {*} FROM @gateways t WHERE id IN (SELECT gateway_id FROM access_paths)",
		told:  "id name token_at linked_at seen_at lost_at version created_at updated_at",
		shows: "1 = 0", empty: map[string]string{"description": "''", "keep_reading": "0", "token_prefix": "NULL", "token_hash": "''", "lost_why": "''", "address": "''", "host": "''", "program": "''",
			"networks": "'[]'", "programs": "'[]'", "addresses": "'[]'", "new_from_at": "NULL", "links": "0", "connections": "0", "reads_not": "''", "waiting": "0", "waiting_from": "NULL", "handed_over": "0", "handed_at": "NULL"}},
	"gateway_taken": nobody,

	"device_credentials": theirs, "auth_strikes": theirs, "runs": theirs, "power_actions": theirs, "power_steps": theirs, "fact_missing": theirs,
	"observed_addresses": theirs, "observed_macs": theirs, "device_now": theirs, "samples": theirs, "sample_hours": theirs, "pdu_circuits": theirs,
	"snmp_definition_devices": theirs, "device_events": theirs, "bmc_now": theirs, "device_peaks": theirs, "serial_log": theirs,
	"device_firmware": theirs,

	"access_path_hops": nobody, "credentials": nobody, "credential_rules": nobody, "host_keys": nobody, "tls_pins": nobody, "secret_stores": nobody, "store_secrets": nobody,
	"scans": nobody, "scan_finds": nobody, "netboxes": nobody, "netbox_secrets": nobody, "netbox_items": nobody, "netbox_runs": nobody, "opendcims": nobody, "opendcim_secrets": nobody,
	"identity_providers": nobody, "identity_secrets": nobody, "saml_keys": nobody, "saml_answers": nobody, "saml_used": nobody, "cluster_secrets": nobody,
	"alert_channels": nobody, "alert_channel_rooms": nobody, "alert_secrets": nobody, "alert_told": nobody, "alert_sends": nobody, "example_items": nobody,

	// What is the same for every place: the settings, the roles and the models of devices, how the makers' devices are
	// read, and what the servers of dcimsum tell each other.
	"meta": everyones, "settings": everyones, "device_roles": everyones, "device_models": everyones, "firmware_wants": everyones, "label_templates": everyones, "label_printers": everyones, "snmp_definitions": everyones, "sample_series": everyones,
	"servers": everyones, "leader": everyones, "events": everyones, "storage_days": everyones,
}

// deviceSeen is the condition for a device: in a rack of a room that the person is given or on its floor, as a cooling unit
// that the plan shows there, or of one of their teams. One that has no team of its own is of the team that its rack is of.
const deviceSeen = "rack_id IN (SELECT id FROM room_racks) OR rack_id IS NULL AND id IN (SELECT o.device_id FROM @room_objects o WHERE o.device_id IS NOT NULL AND o.room_id IN (SELECT id FROM my_rooms))/*team*/ OR team_id IN ({T}) OR team_id IS NULL AND rack_id IN (SELECT id FROM @racks WHERE team_id IN ({T}))/*end*/"

// cordsOfOthers are the power cables of devices, by the end a, whose other end is at a device that the person does not see
// and that takes its power there, as the chain has it (readCords).
const cordsOfOthers = "@cable_ends a JOIN @cables c ON c.id = a.cable_id AND c.kind = 'power' AND c.status <> 'planned' JOIN @cable_ends b ON b.cable_id = a.cable_id AND b.side <> a.side" +
	" JOIN @devices d ON d.id = b.device_id AND d.kind NOT IN ('pdu', 'ups') WHERE NOT EXISTS (SELECT 1 FROM my_devices v WHERE v.id = d.id)"

// pduShared is the condition for a PDU that the person does not see, or that feeds something which they do not see: what it
// carries, and what is above it in the chain, is of others as well. It is asked of one PDU after the other: worked out for
// all of them at once, the list of the few sources took 350 ms with 20,000 devices in SQLite, and twice that in MySQL.
func pduShared(id string) string {
	return "(NOT EXISTS (SELECT 1 FROM my_devices v WHERE v.id = " + id + ") OR EXISTS (SELECT 1 FROM " + cordsOfOthers + " AND a.device_id = " + id + "))"
}

// sourceShared is the condition for a source that feeds something which the person does not see, whatever it stands for
// itself: of one that is not they are told what it can give and what it carries.
func sourceShared(id string) string {
	return "(EXISTS (SELECT 1 FROM @power_panels p LEFT JOIN @power_circuits c ON c.panel_id = p.id LEFT JOIN @pdu_circuits l ON l.circuit_id = c.id" +
		" WHERE p.source_id = " + id + " AND (p.room_id NOT IN (SELECT id FROM my_rooms) OR l.device_id IS NOT NULL AND " + pduShared("l.device_id") + "))" +
		// What is plugged into its UPS straight.
		" OR EXISTS (SELECT 1 FROM " + cordsOfOthers + " AND a.device_id = (SELECT s.device_id FROM @power_sources s WHERE s.id = " + id + ")))"
}

// ownWork is that a work order was made by the person, or is theirs to do.
const ownWork = "(coalesce(t.user_id, 0) = {U} OR coalesce(t.assignee_id, 0) = {U})"

// goneTheirs is that something which a step names and which is deleted stood in a room of the person, or was of a team of
// theirs, or that the work order is their own. It is never null, as its opposite is asked for.
const goneTheirs = "(" + ownWork + " OR coalesce(g.room_id, 0) IN (SELECT id FROM my_rooms)/*team*/ OR coalesce(g.team_id, 0) IN ({T})/*end*/)"

// chainCodes are the faults that name a part of the chain of power.
var chainCodes = "('" + strings.Join(health.ChainCodes, "', '") + "')"

// issueSeen is the condition for a fault: of a device, a rack or a room that the person sees the whole of.
const issueSeen = "EXISTS (SELECT 1 FROM my_devices v WHERE v.id = t.device_id) OR t.rack_id IN (SELECT id FROM my_racks) OR t.room_id IN (SELECT id FROM my_rooms)"

// partSeen is the condition for a fault whose part, or whose other one, the person sees by its name: a PDU of theirs, a
// circuit or a panel of a room of theirs, and a source that feeds such a panel.
func partSeen(which string) string {
	level, id := "t."+which+"_level = ", "t."+which+"_id"
	return "(" + level + "'pdu' AND EXISTS (SELECT 1 FROM my_devices v WHERE v.id = " + id + ")" +
		" OR " + level + "'circuit' AND EXISTS (SELECT 1 FROM @power_circuits c JOIN @power_panels p ON p.id = c.panel_id WHERE c.id = " + id + " AND p.room_id IN (SELECT id FROM my_rooms))" +
		" OR " + level + "'panel' AND EXISTS (SELECT 1 FROM @power_panels p WHERE p.id = " + id + " AND p.room_id IN (SELECT id FROM my_rooms))" +
		" OR " + level + "'source' AND EXISTS (SELECT 1 FROM @power_panels p WHERE p.source_id = " + id + " AND p.room_id IN (SELECT id FROM my_rooms)))"
}

// partAlone is the condition for a fault of a part that feeds nothing which the person does not see: they are told what
// it carries.
var partAlone = "NOT (t.part_level = 'pdu' AND " + pduShared("t.part_id") +
	" OR t.part_level = 'circuit' AND EXISTS (SELECT 1 FROM @pdu_circuits l WHERE l.circuit_id = t.part_id AND " + pduShared("l.device_id") + ")" +
	" OR t.part_level = 'panel' AND EXISTS (SELECT 1 FROM @power_circuits c JOIN @pdu_circuits l ON l.circuit_id = c.id WHERE c.panel_id = t.part_id AND " + pduShared("l.device_id") + ")" +
	" OR t.part_level = 'source' AND " + sourceShared("t.part_id") + " OR t.part_level = '')"

// issueWhole is the condition for a fault of which nothing is left out.
var issueWhole = "(t.code NOT IN " + chainCodes + " OR " + partSeen("part") + " AND (t.code = '" + health.PowerSingleSource + "' OR " + partAlone +
	" AND (t.code <> '" + health.PowerFailoverOver + "' OR " + partSeen("other") + ")))"

// neighborFacts are the facts that name other devices.
const neighborFacts = "('lldp.neighbors', 'ib.neighbors')"

// isMine is 1 for a device d that the person sees, and 0 for any other.
const isMine = "CASE WHEN EXISTS (SELECT 1 FROM my_devices v WHERE v.id = d.id) THEN 1 ELSE 0 END"

// sawNeighbors is what LLDP saw, with whose the names are.
const sawNeighbors = "@observed_neighbors t LEFT JOIN short_names x ON x.n = t.short_name"

// neighborTold is the condition for a neighbor that is a device of theirs, by its name, its MAC or its address, and by none
// of the three one of others. The MACs and the addresses are looked up in their indexes; it is never null, as its opposite
// is asked for as well.
var neighborTold = func() string {
	const seen, unseen = "EXISTS (SELECT 1 FROM my_devices v WHERE v.id = ", "NOT EXISTS (SELECT 1 FROM my_devices v WHERE v.id = "
	byMAC := func(whose string) string {
		return "t.chassis_key <> '' AND EXISTS (SELECT 1 FROM @observed_addresses a WHERE a.mac = t.chassis_key AND " + whose + "a.device_id))"
	}
	byAddress := func(column, whose string) string {
		return "t.mgmt_address <> '' AND EXISTS (SELECT 1 FROM @devices d WHERE d." + column + " = t.mgmt_address AND " + whose + "d.id))"
	}
	// The address that it answers SNMP at several may have, and it makes none of them the neighbor.
	return "((coalesce(x.mine, 0) = 1 OR " + byMAC(seen) + " OR " + byAddress("host_ip", seen) + " OR " + byAddress("bmc_address", seen) + ")" +
		" AND NOT (coalesce(x.mine, 1) = 0 OR " + byMAC(unseen) + " OR " + byAddress("host_ip", unseen) + " OR " + byAddress("bmc_address", unseen) + " OR " + byAddress("snmp_address", unseen) + "))"
}()

// quietSeen is the condition for a row that names a device, a rack or a room, or none of them. It is never null, as its
// opposite is asked for as well.
func quietSeen(t string) string {
	return "EXISTS (SELECT 1 FROM my_devices v WHERE v.id = " + t + ".device_id) OR EXISTS (SELECT 1 FROM my_racks v WHERE v.id = " + t + ".rack_id) OR EXISTS (SELECT 1 FROM my_rooms v WHERE v.id = " + t + ".room_id)"
}

// auditOf is the condition for the entries of what is in a table.
func auditOf(entity, table string) string {
	return " OR entity = '" + entity + "' AND entity_id IN (SELECT id FROM " + table + ")"
}

// shortOf is a name up to its first dot in small letters, as short_name of what LLDP saw. The databases join by an index of
// what they worked out, and where they make none they go through all names for every neighbor: SQLite makes one for what
// is said to be text, and MariaDB for texts of so many characters, which no name of a machine has.
func shortOf(column string) string {
	return "CAST(substr(lower(substr(" + column + ", 1, instr(" + column + " || '.', '.') - 1)), 1, 200) AS TEXT)"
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
	text = strings.Replace(text, "{*}", c.columnsOf(name, r, sc), 1)
	text = parts(text, map[string]bool{"/*team*/": !sc.noTeams(), "/*seen*/": !sc.whole, "/*change*/": sc.whole})
	return strings.NewReplacer("@", c.here, "{S}", sc.sites, "{R}", sc.rooms, "{T}", sc.teams, "{U}", strconv.FormatInt(sc.user, 10)).Replace(text)
}

// columnsOf are the columns of a table, those that are left empty with the condition for that.
func (c *scoping) columnsOf(name string, r rule, sc *scope) string {
	cols := c.columns[name]
	out := make([]string, len(cols))
	for i, col := range cols {
		out[i] = "t." + col
		if sc.all || slices.Contains(strings.Fields(r.told), col) {
			continue
		}
		v, ok := r.empty[col]
		if !ok {
			// One that nobody has thought of.
			v = "NULL"
		}
		out[i] = "CASE WHEN " + cmp.Or(r.when[col], r.shows, "1 = 0") + " THEN t." + col + " ELSE " + v + " END AS " + col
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
