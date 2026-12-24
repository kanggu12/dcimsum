package main

// The teams that racks and devices are of: what each has, what its devices drew over a month, and giving racks and
// devices to one.

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"text/tabwriter"
)

const teamsUsage = `Usage:
  dcimsum teams [list] [--json]         the teams with their racks, devices, units and power
  dcimsum teams show TEAM [--json]      one team, with its people and the places they see
  dcimsum teams usage [--month 2026-12] [--out FILE.csv|FILE.xlsx] [--json]
                                        what the devices of each team drew and took over a month,
                                        the one under way without --month
  dcimsum teams add TEAM [--mark ABC] [--description TEXT]
  dcimsum teams set TEAM [--name NEW] [--mark ABC] [--description TEXT] [--member USER]...
                    [--drop-member USER]... [--place PLACE[=viewer|operator]]... [--drop-place PLACE]...
                                        change a team; --place is a site, or SITE/ROOM, that its
                                        people see beside what is the team's own
  dcimsum teams give TEAM|none [--rack NAME]... [--room ROOM] [--device NAME]...
                                        give racks and devices to a team, all of them or none; none
                                        takes them from the one they are of. "A*" is every rack
                                        whose name starts with A
  dcimsum teams delete TEAM             delete a team; its racks and devices stay, of no team

A device in a rack of a team is of that team, unless it is given to another by itself.
`

// team is a team as the command line uses it.
type team struct {
	ID          int64        `json:"id"`
	Version     int64        `json:"version"`
	Name        string       `json:"name"`
	Mark        string       `json:"mark"`
	Description string       `json:"description"`
	Members     []teamMember `json:"members"`
	Groups      []struct {
		ProviderID int64  `json:"provider_id"`
		Name       string `json:"name"`
	} `json:"groups"`
	Places    []teamPlace `json:"places"`
	Racks     int64       `json:"racks"`
	RacksIn   int64       `json:"racks_in"`
	Devices   int64       `json:"devices"`
	UnitsUsed int64       `json:"units_used"`
	UnitsOwn  int64       `json:"units_own"`
	PowerW    *float64    `json:"power_w"`
	Critical  int64       `json:"critical"`
	Warning   int64       `json:"warning"`
}

// teamMember is somebody in a team.
type teamMember struct {
	UserID   int64  `json:"user_id"`
	Username string `json:"username"`
	Role     string `json:"role"`
	ByGroup  bool   `json:"by_group"`
}

// teamPlace is a site or a room that the people of a team see.
type teamPlace struct {
	SiteID   *int64 `json:"site_id"`
	RoomID   *int64 `json:"room_id"`
	SiteName string `json:"site_name"`
	RoomName string `json:"room_name"`
	Role     string `json:"role"`
}

func (p teamPlace) name() string { return strings.Trim(p.SiteName+"/"+p.RoomName, "/") }

// body is the team as the API takes it.
func (t *team) body() map[string]any {
	members, places := []int64{}, []map[string]any{}
	for _, m := range t.Members {
		// Those of a group are of the team by it.
		if !m.ByGroup {
			members = append(members, m.UserID)
		}
	}
	for _, p := range t.Places {
		one := map[string]any{"role": p.Role}
		if p.RoomID != nil {
			one["room_id"] = *p.RoomID
		} else {
			one["site_id"] = p.SiteID
		}
		places = append(places, one)
	}
	return map[string]any{"name": t.Name, "mark": t.Mark, "description": t.Description, "members": members, "groups": t.Groups, "places": places}
}

// teamNamed finds a team by its name, in any case.
func (c *apiClient) teamNamed(name string) (*team, error) {
	all, _, err := listOf[team](c, "/teams")
	if err != nil {
		return nil, err
	}
	for i := range all {
		if strings.EqualFold(all[i].Name, strings.TrimSpace(name)) {
			return &all[i], nil
		}
	}
	return nil, fmt.Errorf("there is no team %q", name)
}

// teamFlag adds the flag that narrows a list to the things of a team.
func teamFlag(fs *flag.FlagSet, what string) func(c *apiClient, q url.Values) error {
	name := fs.String("team", "", "only "+what+" of this team; none is those of no team")
	return func(c *apiClient, q url.Values) error {
		switch *name {
		case "":
		case "none":
			q.Set("no_team", "true")
		default:
			t, err := c.teamNamed(*name)
			if err != nil {
				return err
			}
			q.Set("team", strconv.FormatInt(t.ID, 10))
		}
		return nil
	}
}

// teamsCmd lists, shows, adds, changes and deletes teams, and gives racks and devices to them.
func teamsCmd(args []string, stdout, stderr io.Writer) error {
	if asksHelp(args) {
		fmt.Fprint(stderr, teamsUsage)
		return flag.ErrHelp
	}
	what := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "list", "show", "usage", "add", "set", "give", "delete":
			what, args = args[0], args[1:]
		default:
			return fmt.Errorf("teams takes list, show, usage, add, set, give or delete, and not %q", args[0])
		}
	}
	fs := flag.NewFlagSet("dcimsum teams "+what, flag.ContinueOnError)
	fs.SetOutput(stderr)
	switch what {
	case "list":
		return listTeams(fs, args, stdout, stderr)
	case "show":
		return showTeam(fs, args, stdout)
	case "usage":
		return teamsUse(fs, args, stdout, stderr)
	case "give":
		return giveToTeam(fs, args, stdout)
	case "delete":
		names, err := parseFlags(fs, args)
		if err != nil {
			return err
		}
		if len(names) != 1 {
			return errors.New("name one team")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		t, err := c.teamNamed(names[0])
		if err != nil {
			return err
		}
		if _, err := c.ask(http.MethodDelete, "/teams/"+strconv.FormatInt(t.ID, 10), t.Version, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s is deleted. %d racks and what else was its own are of no team.\n", visible(t.Name), t.Racks)
		return nil
	}
	return saveTeam(fs, what == "add", args, stdout)
}

func listTeams(fs *flag.FlagSet, args []string, stdout, stderr io.Writer) error {
	asJSON := fs.Bool("json", false, "print JSON, one array, for scripts")
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	list, raw, err := listOf[team](c, "/teams")
	if err != nil {
		return err
	}
	if *asJSON {
		return printItems(stdout, raw)
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "TEAM\tMARK\tPEOPLE\tRACKS\tDEVICES\tUNITS TAKEN\tUNITS OF ITS RACKS\tKW\tCRITICAL\tWARNING")
	for _, t := range list {
		fmt.Fprintf(w, "%s\t%s\t%d\t%d\t%d\t%d\t%d\t%s\t%s\t%s\n", visible(t.Name), visible(t.Mark), len(t.Members), t.Racks, t.Devices, t.UnitsUsed, t.UnitsOwn, kw(t.PowerW), some(t.Critical), some(t.Warning))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "%d %s\n", len(list), plural(len(list), "team"))
	return nil
}

func showTeam(fs *flag.FlagSet, args []string, stdout io.Writer) error {
	asJSON := fs.Bool("json", false, "print JSON, for scripts")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("name one team")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	t, err := c.teamNamed(names[0])
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(stdout, t)
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	say := func(name, value string) {
		if value != "" {
			fmt.Fprintf(w, "%s\t%s\n", name, visible(value))
		}
	}
	say("team", t.Name)
	say("mark", t.Mark)
	say("description", t.Description)
	for _, m := range t.Members {
		by := ""
		if m.ByGroup {
			by = ", by a group"
		}
		say("member", m.Username+" ("+m.Role+by+")")
	}
	for _, g := range t.Groups {
		say("group", g.Name)
	}
	for _, p := range t.Places {
		say("place", p.name()+" ("+p.Role+")")
	}
	say("racks", fmt.Sprintf("%d of its own with %d units, devices in %d", t.Racks, t.UnitsOwn, t.RacksIn))
	say("devices", fmt.Sprintf("%d in %d units", t.Devices, t.UnitsUsed))
	if t.PowerW != nil {
		say("power", kw(t.PowerW)+" kW")
	}
	if t.Critical+t.Warning > 0 {
		say("health", fmt.Sprintf("%d critical, %d warning", t.Critical, t.Warning))
	}
	return w.Flush()
}

// teamsUse prints or saves what the devices of each team drew and took over a month.
func teamsUse(fs *flag.FlagSet, args []string, stdout, stderr io.Writer) error {
	month := fs.String("month", "", "the month, as 2026-12; the one under way when not given")
	out := fs.String("out", "", "write a spreadsheet into this file, .csv or .xlsx")
	asJSON := fs.Bool("json", false, "print JSON, for scripts")
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q := url.Values{}
	if *month != "" {
		q.Set("month", strings.TrimSpace(*month))
	}
	if *out != "" {
		q.Set("format", "csv")
		if strings.HasSuffix(strings.ToLower(*out), ".xlsx") {
			q.Set("format", "xlsx")
		}
		return download(c, "/teams/usage/export?"+q.Encode(), *out, stdout, stderr, nil)
	}
	var use struct {
		From  string `json:"from"`
		To    string `json:"to"`
		Items []struct {
			Name     string   `json:"name"`
			KWh      float64  `json:"kwh"`
			AverageW *float64 `json:"average_w"`
			PeakW    *float64 `json:"peak_w"`
			Hours    int64    `json:"hours"`
			Units    *float64 `json:"units_average"`
			Devices  *float64 `json:"devices_average"`
		} `json:"items"`
	}
	if *asJSON {
		var raw any
		if _, err := c.do(http.MethodGet, "/teams/usage?"+q.Encode(), nil, &raw); err != nil {
			return err
		}
		return printJSON(stdout, raw)
	}
	if _, err := c.do(http.MethodGet, "/teams/usage?"+q.Encode(), nil, &use); err != nil {
		return err
	}
	number := func(v *float64) string {
		if v == nil {
			return ""
		}
		return strconv.FormatFloat(*v, 'f', 1, 64)
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "TEAM\tKWH\tAVERAGE KW\tPEAK KW\tHOURS READ\tUNITS\tDEVICES")
	for _, t := range use.Items {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d\t%s\t%s\n", visible(t.Name), number(&t.KWh), kw(t.AverageW), kw(t.PeakW), t.Hours, number(t.Units), number(t.Devices))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "from %s to %s\n", visible(use.From), visible(use.To))
	return nil
}

// giveToTeam gives racks and devices to a team, or takes them from the one they are of.
func giveToTeam(fs *flag.FlagSet, args []string, stdout io.Writer) error {
	var racks, devices wordsFlag
	fs.Var(&racks, "rack", `a rack, or "A*" for every one whose name starts with A; may be given more than once`)
	room := fs.String("room", "", "the racks' room, as ROOM or SITE/ROOM; without --rack, all of its racks")
	fs.Var(&devices, "device", "a device; may be given more than once")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("name the team, or none to take them from the one they are of")
	}
	if len(racks)+len(devices) == 0 && *room == "" {
		return errors.New("name what to give it with --rack, --room or --device")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	body, whose := map[string]any{"team_id": 0}, "no team"
	if !strings.EqualFold(names[0], "none") {
		t, err := c.teamNamed(names[0])
		if err != nil {
			return err
		}
		body["team_id"], whose = t.ID, t.Name
	}
	if len(racks) > 0 || *room != "" {
		all, err := c.racks()
		if err != nil {
			return err
		}
		in := int64(0)
		if *room != "" {
			r, err := findRoom(c, *room)
			if err != nil {
				return err
			}
			in = r.ID
		}
		if len(racks) == 0 {
			racks = wordsFlag{"*"}
		}
		ids, rooms := []int64{}, map[int64]string{}
		for _, name := range racks {
			found := 0
			for _, r := range all {
				if in != 0 && r.RoomID != in {
					continue
				}
				if ok, err := matches(name, r.Name); err != nil {
					return fmt.Errorf("%q is no pattern: %w", name, err)
				} else if ok {
					ids, found = append(ids, r.ID), found+1
					rooms[r.RoomID] = r.RoomName
				}
			}
			if found == 0 {
				return fmt.Errorf("there is no rack %q", name)
			}
		}
		if in == 0 && len(rooms) > 1 {
			return errors.New("there are such racks in more rooms than one: say which with --room")
		}
		body["racks"] = ids
	}
	if len(devices) > 0 {
		list, err := c.devicesNamed(devices)
		if err != nil {
			return err
		}
		ids := make([]int64, len(list))
		for i, d := range list {
			ids[i] = d.ID
		}
		body["devices"] = ids
	}
	var done struct{ Racks, Devices int }
	if _, err := c.do(http.MethodPost, "/teams/assign", body, &done); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%d %s and %d %s are of %s now.\n", done.Racks, plural(done.Racks, "rack"), done.Devices, plural(done.Devices, "device"), visible(whose))
	return nil
}

// saveTeam adds a team or changes one.
func saveTeam(fs *flag.FlagSet, add bool, args []string, stdout io.Writer) error {
	var members, dropped, places, left wordsFlag
	name := fs.String("name", "", "a new name for it")
	mark := fs.String("mark", "", "a few letters for it where its name has no room")
	about := fs.String("description", "", "a line about it")
	fs.Var(&members, "member", "a user who is in it from now on; may be given more than once")
	fs.Var(&dropped, "drop-member", "a user who is in it no more; may be given more than once")
	fs.Var(&places, "place", "a site, or SITE/ROOM, that its people see, with =operator where they may change things; may be given more than once")
	fs.Var(&left, "drop-place", "a place that they see no more; may be given more than once")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("name one team")
	}
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if !add && len(given) == 0 {
		return errors.New("say what to change: --name, --mark, --description, --member, --drop-member, --place or --drop-place")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	t := &team{Name: strings.TrimSpace(names[0])}
	if !add {
		if t, err = c.teamNamed(names[0]); err != nil {
			return err
		}
	}
	if given["name"] {
		t.Name = strings.TrimSpace(*name)
	}
	if given["mark"] {
		t.Mark = strings.TrimSpace(*mark)
	}
	if given["description"] {
		t.Description = strings.TrimSpace(*about)
	}
	if err := t.people(c, members, dropped); err != nil {
		return err
	}
	if err := t.sees(c, places, left); err != nil {
		return err
	}
	var after team
	if add {
		_, err = c.do(http.MethodPost, "/teams", t.body(), &after)
	} else {
		_, err = c.ask(http.MethodPut, "/teams/"+strconv.FormatInt(t.ID, 10), t.Version, t.body(), &after)
	}
	if err != nil {
		return err
	}
	word := "changed"
	if add {
		word = "added"
	}
	fmt.Fprintf(stdout, "%s is %s.\n", visible(after.Name), word)
	return nil
}

// people puts users into a team and takes others out of it.
func (t *team) people(c *apiClient, in, out []string) error {
	if len(in)+len(out) == 0 {
		return nil
	}
	users, _, err := listOf[struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
	}](c, "/users")
	if err != nil {
		return err
	}
	find := func(name string) (int64, error) {
		for _, u := range users {
			if strings.EqualFold(u.Username, strings.TrimSpace(name)) {
				return u.ID, nil
			}
		}
		return 0, fmt.Errorf("there is no user %q", name)
	}
	at := func(id int64) int {
		for i, m := range t.Members {
			if m.UserID == id && !m.ByGroup {
				return i
			}
		}
		return -1
	}
	for _, name := range out {
		id, err := find(name)
		if err != nil {
			return err
		}
		i := at(id)
		if i < 0 {
			return fmt.Errorf("%s is not in %s", visible(name), visible(t.Name))
		}
		t.Members = append(t.Members[:i], t.Members[i+1:]...)
	}
	for _, name := range in {
		id, err := find(name)
		if err != nil {
			return err
		}
		if at(id) < 0 {
			t.Members = append(t.Members, teamMember{UserID: id, Username: name})
		}
	}
	return nil
}

// sees gives the people of a team places, and takes others from them.
func (t *team) sees(c *apiClient, in, out []string) error {
	drop := func(name string) bool {
		for i, p := range t.Places {
			if strings.EqualFold(p.name(), strings.TrimSpace(name)) || strings.EqualFold(p.RoomName, strings.TrimSpace(name)) {
				t.Places = append(t.Places[:i], t.Places[i+1:]...)
				return true
			}
		}
		return false
	}
	for _, name := range out {
		if !drop(name) {
			return fmt.Errorf("%s is given no place %q", visible(t.Name), name)
		}
	}
	for _, text := range in {
		name, role, said := strings.Cut(text, "=")
		if !said {
			role = "viewer"
		}
		if role != "viewer" && role != "operator" {
			return fmt.Errorf("a place is given as viewer or operator, not as %q", role)
		}
		sites, _, err := listOf[struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		}](c, "/sites")
		if err != nil {
			return err
		}
		p := teamPlace{Role: role}
		for _, s := range sites {
			if strings.EqualFold(s.Name, strings.TrimSpace(name)) {
				p.SiteID, p.SiteName = &s.ID, s.Name
			}
		}
		if p.SiteID == nil {
			r, err := findRoom(c, name)
			if err != nil {
				return err
			}
			p.RoomID, p.SiteName, p.RoomName = &r.ID, r.SiteName, r.Name
		}
		drop(p.name())
		t.Places = append(t.Places, p)
	}
	return nil
}
