package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Teams, and the places that people are given.

// SameGroup is whether a group that an admin wrote down is the one a provider of a kind names (sso.SameGroup).
type SameGroup func(kind, want, got string) bool

// AccessFor is what a user may see and change now.
func (s *Store) AccessFor(ctx context.Context, q querier, u *model.User, same SameGroup) (*Access, error) {
	a := &Access{User: u.ID}
	if u.Everywhere {
		a.Everywhere = u.Role
	}
	if u.Role == "admin" {
		return a, nil
	}
	// The teams they are put in, and the places that they and those teams are given.
	rows, err := q.QueryContext(ctx, `SELECT team_id, 0, 0, '' FROM team_members WHERE user_id = ?
		UNION ALL SELECT 0, coalesce(site_id, 0), coalesce(room_id, 0), role FROM place_grants WHERE user_id = ? OR team_id IN (SELECT team_id FROM team_members WHERE user_id = ?)`, u.ID, u.ID, u.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var g Grant
		if err := rows.Scan(&g.Team, &g.Site, &g.Room, &g.Role); err != nil {
			rows.Close()
			return nil, err
		}
		a.Grants = append(a.Grants, g)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	own := u.Role
	if u.ProviderID != nil {
		teams, groups, role, err := byGroups(ctx, q, u, same)
		if err != nil {
			return nil, err
		}
		if !u.Everywhere {
			// What their groups give them now, which can have changed since they signed in.
			own = higherRole("viewer", role)
		}
		for _, t := range teams {
			a.Grants = append(a.Grants, Grant{Team: t})
		}
		for _, w := range []struct {
			column string
			ids    []int64
		}{{"team_id", teams}, {"group_id", groups}} {
			if len(w.ids) == 0 {
				continue
			}
			rows, err := q.QueryContext(ctx, "SELECT coalesce(site_id, 0), coalesce(room_id, 0), role FROM place_grants WHERE "+w.column+" IN ("+inList(w.ids)+")")
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var g Grant
				if err := rows.Scan(&g.Site, &g.Room, &g.Role); err != nil {
					rows.Close()
					return nil, err
				}
				a.Grants = append(a.Grants, g)
			}
			if err := closeRows(rows); err != nil {
				return nil, err
			}
		}
	}
	for i := range a.Grants {
		if a.Grants[i].Team != 0 {
			a.Grants[i].Role = own
		}
	}
	return a, nil
}

// byGroups are the teams and the groups of places that a user is in by the groups their provider named, and the highest
// role of the latter.
func byGroups(ctx context.Context, q querier, u *model.User, same SameGroup) (teams, groups []int64, role string, err error) {
	var named []string
	if err := json.Unmarshal([]byte(u.SSOGroups), &named); err != nil || len(named) == 0 {
		return nil, nil, "", nil
	}
	rows, err := q.QueryContext(ctx, `SELECT g.team_id, 0, g.name, '', p.kind FROM team_groups g JOIN identity_providers p ON p.id = g.provider_id WHERE g.provider_id = ?
		UNION ALL SELECT 0, g.id, g.name, g.role, p.kind FROM place_groups g JOIN identity_providers p ON p.id = g.provider_id WHERE g.provider_id = ?`, *u.ProviderID, *u.ProviderID)
	if err != nil {
		return nil, nil, "", err
	}
	for rows.Next() {
		var team, group int64
		var name, gives, kind string
		if err := rows.Scan(&team, &group, &name, &gives, &kind); err != nil {
			rows.Close()
			return nil, nil, "", err
		}
		if !slices.ContainsFunc(named, func(got string) bool { return same(kind, name, got) }) {
			continue
		}
		if team != 0 {
			teams = append(teams, team)
		} else {
			groups, role = append(groups, group), higherRole(role, gives)
		}
	}
	return teams, groups, role, closeRows(rows)
}

// PlacesRole is the role of somebody in some groups of a provider who is in none that sees everything: that of the
// groups which are given places, and a viewer's for one who is in a team by a group. Empty lets them in to nothing.
func (s *Store) PlacesRole(ctx context.Context, q querier, p *model.IdentityProvider, groups []string, same SameGroup) (string, error) {
	b, err := json.Marshal(append([]string{}, groups...))
	if err != nil {
		return "", err
	}
	teams, _, role, err := byGroups(ctx, q, &model.User{ProviderID: &p.ID, SSOGroups: string(b)}, same)
	if role == "" && len(teams) > 0 {
		role = "viewer"
	}
	return role, err
}

// keptGroups is how many groups of a person are kept: they are read with every request of theirs.
const keptGroups = 200

// NoteGroups keeps the groups that a provider named when a user signed in: those that a team or a place is given to
// here first, and of the others as many as there is room for, as one of them may be given something before they sign in
// again.
func (s *Store) NoteGroups(ctx context.Context, tx *sql.Tx, u *model.User, groups []string, same SameGroup) error {
	given := map[string]bool{}
	for _, g := range groups {
		b, err := json.Marshal([]string{g})
		if err != nil {
			return err
		}
		teams, places, _, err := byGroups(ctx, tx, &model.User{ProviderID: u.ProviderID, SSOGroups: string(b)}, same)
		if err != nil {
			return err
		}
		given[g] = len(teams)+len(places) > 0
	}
	groups = slices.Clone(groups)
	slices.SortStableFunc(groups, func(a, b string) int {
		if given[a] == given[b] {
			return 0
		} else if given[a] {
			return -1
		}
		return 1
	})
	b, err := json.Marshal(append([]string{}, groups[:min(len(groups), keptGroups)]...))
	if err != nil || string(b) == u.SSOGroups {
		return err
	}
	u.SSOGroups = string(b)
	_, err = tx.ExecContext(ctx, "UPDATE users SET sso_groups = ? WHERE id = ?", u.SSOGroups, u.ID)
	return err
}

// checkPlaces makes sure that each place names one site or one room that is there, and none twice.
func checkPlaces(ctx context.Context, q querier, field string, places []model.PlaceInput) error {
	there := map[[2]int64]bool{}
	for i, p := range places {
		at := field + "[" + itoa(i) + "]"
		if (p.SiteID == nil) == (p.RoomID == nil) {
			return &FieldError{Code: "invalid", Field: at, Detail: "a place is a site or a room, and one of the two"}
		}
		if err := mustExist(ctx, q, "sites", p.SiteID, at+".site_id"); err != nil {
			return err
		}
		if err := mustExist(ctx, q, "rooms", p.RoomID, at+".room_id"); err != nil {
			return err
		}
		var k [2]int64
		if p.SiteID != nil {
			k[0] = *p.SiteID
		} else {
			k[1] = *p.RoomID
		}
		if there[k] {
			return &FieldError{Code: "taken", Field: at, Detail: "the place is there twice"}
		}
		there[k] = true
	}
	return nil
}

// setPlaces replaces the places of a holder: column is user_id, team_id or group_id.
func setPlaces(ctx context.Context, tx *sql.Tx, column string, id int64, places []model.PlaceInput) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM place_grants WHERE "+column+" = ?", id); err != nil {
		return err
	}
	for _, p := range places {
		if _, err := tx.ExecContext(ctx, "INSERT INTO place_grants ("+column+", site_id, room_id, role) VALUES (?, ?, ?, ?)", id, p.SiteID, p.RoomID, p.Role); err != nil {
			return mapError(err)
		}
	}
	return nil
}

// SetUserPlaces replaces the places that a user is given.
func (s *Store) SetUserPlaces(ctx context.Context, tx *sql.Tx, user int64, places []model.PlaceInput) error {
	if err := checkPlaces(ctx, tx, "places", places); err != nil {
		return err
	}
	return setPlaces(ctx, tx, "user_id", user, places)
}

// places are the places of the holders of a kind, by the holder's id, by site and room.
func places(ctx context.Context, q querier, column string) (map[int64][]model.Place, error) {
	rows, err := q.QueryContext(ctx, `SELECT g.`+column+`, g.site_id, g.room_id, g.role, s.name, coalesce(r.name, '') FROM place_grants g
		LEFT JOIN rooms r ON r.id = g.room_id JOIN sites s ON s.id = coalesce(g.site_id, r.site_id) WHERE g.`+column+` IS NOT NULL ORDER BY s.name, r.name IS NOT NULL, r.name`)
	if err != nil {
		return nil, err
	}
	out := map[int64][]model.Place{}
	for rows.Next() {
		var id int64
		var p model.Place
		if err := rows.Scan(&id, &p.SiteID, &p.RoomID, &p.Role, &p.SiteName, &p.RoomName); err != nil {
			rows.Close()
			return nil, err
		}
		out[id] = append(out[id], p)
	}
	return out, closeRows(rows)
}

// SetUserTeams puts a user into teams and takes them out of the others. Each team that has another list of people for it is
// a newer one: somebody who has its form open is told, and does not put the list back that was there before.
func (s *Store) SetUserTeams(ctx context.Context, tx *sql.Tx, user int64, teams []int64) error {
	was, err := ids(ctx, tx, "SELECT team_id FROM team_members WHERE user_id = ?", user)
	if err != nil {
		return err
	}
	touch := func(team int64, query string) error {
		if _, err := tx.ExecContext(ctx, query, team, user); err != nil {
			return mapError(err)
		}
		_, err := tx.ExecContext(ctx, "UPDATE teams SET version = version + 1, updated_at = ? WHERE id = ?", model.Now(), team)
		return err
	}
	for i, t := range teams {
		if err := mustExist(ctx, tx, "teams", &t, "team_ids["+itoa(i)+"]"); err != nil {
			return err
		}
		if slices.Contains(was, t) || slices.Contains(teams[:i], t) {
			continue
		}
		if err := touch(t, "INSERT INTO team_members (team_id, user_id) VALUES (?, ?)"); err != nil {
			return err
		}
	}
	for _, t := range was {
		if !slices.Contains(teams, t) {
			if err := touch(t, "DELETE FROM team_members WHERE team_id = ? AND user_id = ?"); err != nil {
				return err
			}
		}
	}
	return nil
}

// FillUsers adds to users the places they are given and the teams they are of.
func (s *Store) FillUsers(ctx context.Context, q querier, same SameGroup, users []model.User) error {
	of, err := places(ctx, q, "user_id")
	if err != nil {
		return err
	}
	teams, err := teamRefs(ctx, q)
	if err != nil {
		return err
	}
	rows, err := q.QueryContext(ctx, "SELECT user_id, team_id FROM team_members")
	if err != nil {
		return err
	}
	in := map[int64][]int64{}
	for rows.Next() {
		var user, team int64
		if err := rows.Scan(&user, &team); err != nil {
			rows.Close()
			return err
		}
		in[user] = append(in[user], team)
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	steps, err := ids(ctx, q, "SELECT user_id FROM second_steps WHERE on_since IS NOT NULL")
	if err != nil {
		return err
	}
	for i := range users {
		u := &users[i]
		u.SecondStep = slices.Contains(steps, u.ID)
		if u.Places = of[u.ID]; u.Places == nil {
			u.Places = []model.Place{}
		}
		u.Teams = []model.TeamRef{}
		add := func(id int64, byGroup bool) {
			if t := teams[id]; t != nil && !slices.ContainsFunc(u.Teams, func(o model.TeamRef) bool { return o.ID == id }) {
				ref := *t
				ref.ByGroup = byGroup
				u.Teams = append(u.Teams, ref)
			}
		}
		for _, id := range in[u.ID] {
			add(id, false)
		}
		if u.ProviderID != nil {
			more, _, _, err := byGroups(ctx, q, u, same)
			if err != nil {
				return err
			}
			for _, id := range more {
				add(id, true)
			}
		}
		slices.SortFunc(u.Teams, func(a, b model.TeamRef) int { return strings.Compare(a.Name, b.Name) })
	}
	return nil
}

// The groups of a provider that are given places

func fillPlaceGroups(ctx context.Context, q querier, list []model.IdentityProvider) error {
	of, err := places(ctx, q, "group_id")
	if err != nil {
		return err
	}
	for i := range list {
		list[i].PlaceGroups = []model.PlaceGroup{}
		rows, err := q.QueryContext(ctx, "SELECT id, name, role FROM place_groups WHERE provider_id = ? ORDER BY name", list[i].ID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			g := model.PlaceGroup{Places: []model.PlaceInput{}}
			if err := rows.Scan(&id, &g.Name, &g.Role); err != nil {
				rows.Close()
				return err
			}
			for _, p := range of[id] {
				g.Places = append(g.Places, p.PlaceInput)
			}
			list[i].PlaceGroups = append(list[i].PlaceGroups, g)
		}
		if err := closeRows(rows); err != nil {
			return err
		}
	}
	return nil
}

func setPlaceGroups(ctx context.Context, tx *sql.Tx, provider int64, groups []model.PlaceGroup) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM place_groups WHERE provider_id = ?", provider); err != nil {
		return err
	}
	for i := range groups {
		g := &groups[i]
		at := "place_groups[" + itoa(i) + "]"
		if g.Name = strings.TrimSpace(g.Name); g.Name == "" {
			return &FieldError{Code: "required", Field: at + ".name", Detail: "the group has no name"}
		}
		if err := checkPlaces(ctx, tx, at+".places", g.Places); err != nil {
			return err
		}
		id, err := insertID(ctx, tx, "INSERT INTO place_groups (provider_id, name, role) VALUES (?, ?, ?)", provider, g.Name, g.Role)
		if err != nil {
			var fe *FieldError
			if errors.As(err, &fe) && fe.Code == "taken" {
				return &FieldError{Code: "taken", Field: at + ".name", Detail: "the group is there twice"}
			}
			return err
		}
		if err := setPlaces(ctx, tx, "group_id", id, g.Places); err != nil {
			return err
		}
	}
	return nil
}

// Teams

// teamRefs are the names of all teams, by id.
func teamRefs(ctx context.Context, q querier) (map[int64]*model.TeamRef, error) {
	rows, err := q.QueryContext(ctx, "SELECT id, name, mark FROM teams")
	if err != nil {
		return nil, err
	}
	out := map[int64]*model.TeamRef{}
	for rows.Next() {
		t := &model.TeamRef{}
		if err := rows.Scan(&t.ID, &t.Name, &t.Mark); err != nil {
			rows.Close()
			return nil, err
		}
		if t.Mark == "" {
			t.Mark = t.Name
		}
		out[t.ID] = t
	}
	return out, closeRows(rows)
}

// ofTeam is the SQL for the team of a device d in the rack r: its own, or that of the rack.
const ofTeam = "coalesce(d.team_id, r.team_id)"

// ListTeams lists the teams by name, with what they have.
func (s *Store) ListTeams(ctx context.Context, q querier) ([]model.Team, error) {
	out, err := queryAll[model.Team](ctx, q, selectFrom[model.Team]("teams"))
	if err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b model.Team) int { return cmp.Or(naturalCompare(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) })
	return out, s.fillTeams(ctx, q, out)
}

// GetTeam is one team.
func (s *Store) GetTeam(ctx context.Context, q querier, id int64) (*model.Team, error) {
	v, err := queryOne[model.Team](ctx, q, selectFrom[model.Team]("teams")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	one := []model.Team{*v}
	err = s.fillTeams(ctx, q, one)
	return &one[0], err
}

// RoomIDsOf are the rooms of a site.
func (s *Store) RoomIDsOf(ctx context.Context, q querier, site int64) ([]int64, error) {
	return ids(ctx, q, "SELECT id FROM rooms WHERE site_id = ? ORDER BY id", site)
}

// GetTeamFields is a team as it is stored, without what it has: for comparing it with what a file says.
func (s *Store) GetTeamFields(ctx context.Context, q querier, id int64) (*model.Team, error) {
	return queryOne[model.Team](ctx, q, selectFrom[model.Team]("teams")+" WHERE id = ?", id)
}

// UpdateTeamFields replaces the name and the words of a team if it is still at version, and leaves who is in it and what
// it is given.
func (s *Store) UpdateTeamFields(ctx context.Context, tx *sql.Tx, id, version int64, in *model.TeamFields) error {
	return updateRow(ctx, tx, "teams", id, version, in, func() (any, error) { return s.GetTeam(ctx, seen{tx}, id) })
}

// TeamIDByName finds a team by its name.
func (s *Store) TeamIDByName(ctx context.Context, q querier, name string) (int64, error) {
	return idBy(ctx, q, "SELECT id FROM teams WHERE name = ?", name)
}

func (s *Store) fillTeams(ctx context.Context, q querier, teams []model.Team) error {
	if len(teams) == 0 {
		return nil
	}
	at := map[int64]*model.Team{}
	for i := range teams {
		t := &teams[i]
		t.Members, t.Groups, t.Places = []model.TeamMember{}, []model.ProviderGroup{}, []model.Place{}
		at[t.ID] = t
	}
	where, args := "", []any{}
	if len(teams) == 1 {
		where, args = " = ?", []any{teams[0].ID}
	}
	one := func(column string) string {
		if where == "" {
			return ""
		}
		return " AND " + column + where
	}
	rows, err := q.QueryContext(ctx, "SELECT m.team_id, u.id, u.username, u.display_name, u.role, u.everywhere FROM team_members m JOIN users u ON u.id = m.user_id WHERE 1 = 1"+one("m.team_id")+" ORDER BY u.username", args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var m model.TeamMember
		if err := rows.Scan(&id, &m.UserID, &m.Username, &m.DisplayName, &m.Role, &m.Everywhere); err != nil {
			rows.Close()
			return err
		}
		if t := at[id]; t != nil {
			t.Members = append(t.Members, m)
		}
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	if rows, err = q.QueryContext(ctx, "SELECT team_id, provider_id, name FROM team_groups WHERE 1 = 1"+one("team_id")+" ORDER BY provider_id, name", args...); err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var g model.ProviderGroup
		if err := rows.Scan(&id, &g.ProviderID, &g.Name); err != nil {
			rows.Close()
			return err
		}
		if t := at[id]; t != nil {
			t.Groups = append(t.Groups, g)
		}
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	given, err := places(ctx, q, "team_id")
	if err != nil {
		return err
	}
	for id, list := range given {
		if t := at[id]; t != nil {
			t.Places = list
		}
	}
	return teamUse(ctx, q, at, one, args)
}

// teamUse adds what the racks and the devices of teams come to now.
func teamUse(ctx context.Context, q querier, at map[int64]*model.Team, one func(string) string, args []any) error {
	rows, err := q.QueryContext(ctx, "SELECT team_id, count(*), sum(height_u) FROM racks WHERE team_id IS NOT NULL"+one("team_id")+" GROUP BY team_id", args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, n, units int64
		if err := rows.Scan(&id, &n, &units); err != nil {
			rows.Close()
			return err
		}
		if t := at[id]; t != nil {
			t.Racks, t.UnitsOwn = n, units
		}
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	const devices = " FROM devices d LEFT JOIN racks r ON r.id = d.rack_id"
	units, racks, count, err := teamUnits(ctx, q, one(ofTeam), args)
	if err != nil {
		return err
	}
	for id, t := range at {
		t.UnitsUsed, t.RacksIn, t.Devices = units[id], racks[id], count[id]
	}
	if rows, err = q.QueryContext(ctx, "SELECT "+ofTeam+", count(n.power_watts), sum(n.power_watts)"+devices+" JOIN device_now n ON n.device_id = d.id WHERE "+ofTeam+" IS NOT NULL AND n.power_ok = 1 AND n.power_seen_at >= ?"+one(ofTeam)+" GROUP BY "+ofTeam,
		append([]any{seenSince()}, args...)...); err != nil {
		return err
	}
	for rows.Next() {
		var id, n int64
		var w *float64
		if err := rows.Scan(&id, &n, &w); err != nil {
			rows.Close()
			return err
		}
		if t := at[id]; t != nil {
			t.PowerRead, t.PowerW = n, w
		}
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	for _, c := range []struct {
		cond string
		set  func(*model.Team, int64)
	}{{isCritical, func(t *model.Team, n int64) { t.Critical = n }}, {isWarning, func(t *model.Team, n int64) { t.Warning = n }}} {
		counts, err := countBy(ctx, q, "SELECT "+ofTeam+", count(*)"+devices+" WHERE "+ofTeam+" IS NOT NULL AND "+c.cond+one(ofTeam)+" GROUP BY "+ofTeam, args...)
		if err != nil {
			return err
		}
		for id, n := range counts {
			if t := at[id]; t != nil {
				c.set(t, n)
			}
		}
	}
	return nil
}

// teamUnits are the rack units that the devices of each team take, each unit once however many of them share it, in
// how many racks, and how many devices there are. where begins with AND.
func teamUnits(ctx context.Context, q querier, where string, args []any) (units, racks, devices map[int64]int64, err error) {
	rows, err := q.QueryContext(ctx, "SELECT "+ofTeam+", coalesce(d.rack_id, 0), coalesce(d.position_u, 0), d.height_u FROM devices d LEFT JOIN racks r ON r.id = d.rack_id WHERE "+ofTeam+" IS NOT NULL"+where, args...)
	if err != nil {
		return nil, nil, nil, err
	}
	units, racks, devices = map[int64]int64{}, map[int64]int64{}, map[int64]int64{}
	taken, in := map[[3]int64]bool{}, map[[2]int64]bool{}
	for rows.Next() {
		var team, rack, pos, h int64
		if err := rows.Scan(&team, &rack, &pos, &h); err != nil {
			rows.Close()
			return nil, nil, nil, err
		}
		devices[team]++
		if rack == 0 {
			continue
		}
		if !in[[2]int64{team, rack}] {
			in[[2]int64{team, rack}] = true
			racks[team]++
		}
		for u := pos; pos > 0 && u < pos+h; u++ {
			if k := [3]int64{team, rack, u}; !taken[k] {
				taken[k] = true
				units[team]++
			}
		}
	}
	return units, racks, devices, closeRows(rows)
}

// writeTeam stores who is in a team and what it is given.
func writeTeam(ctx context.Context, tx *sql.Tx, id int64, in *model.TeamInput) error {
	was, err := ids(ctx, tx, "SELECT user_id FROM team_members WHERE team_id = ?", id)
	if err != nil {
		return err
	}
	for _, q := range []string{"DELETE FROM team_members WHERE team_id = ?", "DELETE FROM team_groups WHERE team_id = ?"} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	for i, u := range in.Members {
		if err := mustExist(ctx, tx, "users", &u, "members["+itoa(i)+"]"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO team_members (team_id, user_id) VALUES (?, ?) ON CONFLICT DO NOTHING", id, u); err != nil {
			return mapError(err)
		}
	}
	// Whoever came or went is a newer one: the form of a user has their teams, and one that was open before would take them
	// out again without a word.
	for _, u := range append(slices.Clone(was), in.Members...) {
		if slices.Contains(was, u) == slices.Contains(in.Members, u) {
			continue
		}
		if _, err := tx.ExecContext(ctx, "UPDATE users SET version = version + 1, updated_at = ? WHERE id = ?", model.Now(), u); err != nil {
			return err
		}
	}
	for i, g := range in.Groups {
		at := "groups[" + itoa(i) + "]"
		name := strings.TrimSpace(g.Name)
		if name == "" {
			return &FieldError{Code: "required", Field: at + ".name", Detail: "the group has no name"}
		}
		if err := mustExist(ctx, tx, "identity_providers", &g.ProviderID, at+".provider_id"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO team_groups (team_id, provider_id, name) VALUES (?, ?, ?) ON CONFLICT DO NOTHING", id, g.ProviderID, name); err != nil {
			return mapError(err)
		}
	}
	if err := checkPlaces(ctx, tx, "places", in.Places); err != nil {
		return err
	}
	return setPlaces(ctx, tx, "team_id", id, in.Places)
}

// CreateTeam adds a team.
func (s *Store) CreateTeam(ctx context.Context, tx *sql.Tx, in *model.TeamInput) (int64, error) {
	in.Mark = strings.TrimSpace(in.Mark)
	id, err := insertRow(ctx, tx, "teams", &in.TeamFields)
	if err != nil {
		return 0, err
	}
	return id, writeTeam(ctx, tx, id, in)
}

// UpdateTeam replaces a team if it is still at version.
func (s *Store) UpdateTeam(ctx context.Context, tx *sql.Tx, id, version int64, in *model.TeamInput) error {
	in.Mark = strings.TrimSpace(in.Mark)
	if err := updateRow(ctx, tx, "teams", id, version, &in.TeamFields, func() (any, error) { return s.GetTeam(ctx, seen{tx}, id) }); err != nil {
		return err
	}
	return writeTeam(ctx, tx, id, in)
}

// DeleteTeam deletes a team that no alert channel picks by. Its racks and devices stay and are nobody's, which is a change
// of each of them.
func (s *Store) DeleteTeam(ctx context.Context, tx *sql.Tx, id, version int64) error {
	// A channel for this team alone would tell nobody of anything from then on, and look as if it did.
	channels, err := s.ListAlertChannels(ctx, tx)
	if err != nil {
		return err
	}
	var blockers []Ref
	for _, c := range channels {
		if slices.Contains(c.Only.TeamIDs, id) || slices.Contains(c.Except.TeamIDs, id) {
			blockers = append(blockers, Ref{Entity: "alert_channel", ID: c.ID, Name: c.Name})
		}
	}
	if len(blockers) > 0 {
		return &InUseError{Detail: "alert channels pick by this team", Blockers: blockers}
	}
	for _, t := range []string{"racks", "devices"} {
		if _, err := tx.ExecContext(ctx, "UPDATE "+t+" SET team_id = NULL, version = version + 1, updated_at = ? WHERE team_id = ?", model.Now(), id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM place_hours WHERE kind = 'team' AND place_id = ? OR kind = 'part' AND place_id >= ? AND place_id < ?", id, partID(id, 0), partID(id+1, 0)); err != nil {
		return err
	}
	return deleteRow(ctx, tx, "teams", id, version, func() (any, error) { return s.GetTeam(ctx, seen{tx}, id) })
}

// What is not seen of a rack

// fillRackOwners adds to racks whose they are, and what somebody who does not see everything is not shown of them.
func fillRackOwners(ctx context.Context, q querier, racks []model.Rack) error {
	if len(racks) == 0 {
		return nil
	}
	teams, err := teamRefs(ctx, q)
	if err != nil {
		return err
	}
	at := make(map[int64]*model.Rack, len(racks))
	list := make([]int64, len(racks))
	for i := range racks {
		if racks[i].TeamID != nil {
			racks[i].Team = teams[*racks[i].TeamID]
		}
		at[racks[i].ID], list[i] = &racks[i], racks[i].ID
	}
	sc := scopeOf(ctx)
	if sc == nil || sc.noTeams() {
		// Who has no team sees whole rooms.
		return nil
	}
	for part := range slices.Chunk(list, 1000) {
		in := inList(slices.Clone(part))
		whole, err := ids(Wholly(ctx), q, "SELECT id FROM racks WHERE id IN ("+in+")")
		if err != nil {
			return err
		}
		mine, err := ids(ctx, q, "SELECT id FROM devices WHERE rack_id IN ("+in+")")
		if err != nil {
			return err
		}
		all, see := map[int64]bool{}, map[int64]bool{}
		for _, id := range whole {
			all[id] = true
		}
		for _, id := range mine {
			see[id] = true
		}
		for _, id := range part {
			at[id].NameOnly = !all[id]
		}
		// Everything, for the units alone: of what is not theirs to see neither the id nor the name is taken along.
		rows, err := q.QueryContext(Everything(ctx), "SELECT id, rack_id, position_u, height_u, face, full_depth, bays, bay FROM devices WHERE position_u IS NOT NULL AND height_u > 0 AND rack_id IN ("+in+") ORDER BY rack_id, position_u, bay")
		if err != nil {
			return err
		}
		for rows.Next() {
			var id, rack int64
			var t model.TakenUnits
			if err := rows.Scan(&id, &rack, &t.PositionU, &t.HeightU, &t.Face, &t.FullDepth, &t.Bays, &t.Bay); err != nil {
				rows.Close()
				return err
			}
			if !see[id] {
				at[rack].Taken = takeUnits(at[rack].Taken, t)
			}
		}
		if err := closeRows(rows); err != nil {
			return err
		}
	}
	return nil
}

// takeUnits adds units to those that others take in a rack, in one with those right under them: how many devices there are
// is not said.
func takeUnits(all []model.TakenUnits, t model.TakenUnits) []model.TakenUnits {
	for i := range all {
		if x := &all[i]; x.Bays <= 1 && t.Bays <= 1 && x.Face == t.Face && x.FullDepth == t.FullDepth && x.PositionU+x.HeightU == t.PositionU {
			x.HeightU += t.HeightU
			return all
		}
	}
	return append(all, t)
}
