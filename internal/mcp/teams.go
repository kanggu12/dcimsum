package mcp

import (
	"context"
	"strings"
)

// teamTools look at the teams that racks and devices are of, and give them to one.
func teamTools() []*tool {
	return []*tool{
		define("list_teams", "List teams",
			"Lists the teams with what they have: racks, devices, units, what these draw now and how they are; or, with month, what the devices of each drew and took over that month, to share out the costs of a room.",
			reads, viewer, listTeams),
		define("save_team", "Add or change a team",
			"Adds a team, or changes the one of that name: what is left out stays. Its people see its racks and devices, and the places that it is given.",
			repeats, admin, saveTeam),
		define("give_to_team", "Give racks and devices to a team",
			"Gives racks and devices to a team, all of them or none. A device in a rack of a team is of that team unless it is given to another by itself. Without a team it takes them from the one they are of.",
			repeats, operator, giveToTeam),
	}
}

// ofTeam is the team of a rack or a device as the API has it.
type ofTeam struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// team is what the tools use of a team.
type team struct {
	ID          int64  `json:"id"`
	Version     int64  `json:"version"`
	Name        string `json:"name"`
	Mark        string `json:"mark"`
	Description string `json:"description"`
	Members     []struct {
		UserID   int64  `json:"user_id"`
		Username string `json:"username"`
		ByGroup  bool   `json:"by_group"`
	} `json:"members"`
	Places []struct {
		SiteID   *int64 `json:"site_id"`
		RoomID   *int64 `json:"room_id"`
		SiteName string `json:"site_name"`
		RoomName string `json:"room_name"`
		Role     string `json:"role"`
	} `json:"places"`
	Racks     int64    `json:"racks"`
	Devices   int64    `json:"devices"`
	UnitsUsed int64    `json:"units_used"`
	UnitsOwn  int64    `json:"units_own"`
	PowerW    *float64 `json:"power_w"`
	Critical  int64    `json:"critical"`
	Warning   int64    `json:"warning"`
}

// teamRow is a team in an answer.
type teamRow struct {
	ID          int64    `json:"id"`
	Team        string   `json:"team"`
	Mark        string   `json:"mark"`
	Description string   `json:"description"`
	Members     []string `json:"members"`
	Places      []string `json:"places"`
	Racks       int64    `json:"racks"`
	Devices     int64    `json:"devices"`
	UnitsUsed   int64    `json:"units_used"`
	UnitsOwn    int64    `json:"units_own"`
	PowerW      *float64 `json:"power_w"`
	Critical    int64    `json:"critical,omitempty"`
	Warning     int64    `json:"warning,omitempty"`
}

func (t *team) row() teamRow {
	r := teamRow{ID: t.ID, Team: t.Name, Mark: t.Mark, Description: t.Description, Members: []string{}, Places: []string{}, Racks: t.Racks, Devices: t.Devices,
		UnitsUsed: t.UnitsUsed, UnitsOwn: t.UnitsOwn, PowerW: rounded(t.PowerW), Critical: t.Critical, Warning: t.Warning}
	for _, m := range t.Members {
		r.Members = append(r.Members, m.Username)
	}
	for _, p := range t.Places {
		r.Places = append(r.Places, strings.Trim(p.SiteName+"/"+p.RoomName, "/")+" "+p.Role)
	}
	return r
}

type listTeamsInput struct {
	Month string `json:"month,omitempty" pattern:"^[0-9]{4}-(0[1-9]|1[0-2])$" doc:"A month, as 2026-12: give in place of what the teams have now what their devices drew and took in it."`
}

func listTeams(ctx context.Context, c *call, in *listTeamsInput) (any, error) {
	if in.Month != "" {
		var use struct {
			From  string           `json:"from"`
			To    string           `json:"to"`
			Items []map[string]any `json:"items"`
		}
		if err := c.get(ctx, "/teams/usage", query("month", in.Month), &use); err != nil {
			return nil, err
		}
		return &list{head: []any{"from", use.From, "to", use.To}, total: int64(len(use.Items)), rows: rows(use.Items)}, nil
	}
	var page paged[team]
	if err := c.get(ctx, "/teams", nil, &page); err != nil {
		return nil, err
	}
	out := make([]teamRow, len(page.Items))
	for i := range page.Items {
		out[i] = page.Items[i].row()
	}
	return &list{total: page.Total, rows: rows(out)}, nil
}

type saveTeamInput struct {
	Team        string    `json:"team" minLength:"1" maxLength:"100" doc:"The team's name; one that is there already is changed."`
	Name        *string   `json:"name,omitempty" minLength:"1" maxLength:"100" doc:"A new name for it."`
	Mark        *string   `json:"mark,omitempty" maxLength:"6" doc:"A few letters for it where its name has no room."`
	Description *string   `json:"description,omitempty"`
	Members     *[]string `json:"members,omitempty" maxItems:"1000" doc:"The users in it, by name; all of them, in place of those there are."`
}

func saveTeam(ctx context.Context, c *call, in *saveTeamInput) (any, error) {
	var page paged[team]
	if err := c.get(ctx, "/teams", nil, &page); err != nil {
		return nil, err
	}
	var is *team
	for i := range page.Items {
		if t := &page.Items[i]; same(t.Name, strings.TrimSpace(in.Team)) || num(t.ID) == strings.TrimSpace(in.Team) {
			is = t
		}
	}
	set := map[string]any{}
	for name, v := range map[string]*string{"name": in.Name, "mark": in.Mark, "description": in.Description} {
		if v != nil {
			set[name] = strings.TrimSpace(*v)
		}
	}
	if in.Members != nil {
		var users paged[struct {
			ID       int64  `json:"id"`
			Username string `json:"username"`
		}]
		if err := c.get(ctx, "/users", nil, &users); err != nil {
			return nil, err
		}
		members := []int64{}
		for _, name := range *in.Members {
			found := int64(0)
			for _, u := range users.Items {
				if same(u.Username, strings.TrimSpace(name)) || num(u.ID) == strings.TrimSpace(name) {
					found = u.ID
				}
			}
			if found == 0 {
				return nil, wrong("members", "There is no user "+name+".")
			}
			members = append(members, found)
		}
		set["members"] = members
	}
	var after team
	if is == nil {
		if set["name"] == nil {
			set["name"] = strings.TrimSpace(in.Team)
		}
		if err := c.post(ctx, "/teams", set, &after); err != nil {
			return nil, err
		}
		return after.row(), nil
	}
	err := c.replace(ctx, byID("/teams", is.ID), "TeamInput", func(record map[string]any) {
		// The answer has the people with their names, those of a group among them, and the change takes ids.
		members := []int64{}
		for _, m := range is.Members {
			if !m.ByGroup {
				members = append(members, m.UserID)
			}
		}
		places := []map[string]any{}
		for _, p := range is.Places {
			one := map[string]any{"role": p.Role}
			if p.RoomID != nil {
				one["room_id"] = *p.RoomID
			} else {
				one["site_id"] = p.SiteID
			}
			places = append(places, one)
		}
		record["members"], record["places"] = members, places
		for k, v := range set {
			record[k] = v
		}
	}, &after)
	if err != nil {
		return nil, err
	}
	return after.row(), nil
}

type giveToTeamInput struct {
	Team    string   `json:"team,omitempty" doc:"The team, by name or id; left out, they are of none after it."`
	Racks   []string `json:"racks,omitempty" maxItems:"5000" doc:"Racks, by name, ROOM/RACK or id."`
	Devices []string `json:"devices,omitempty" maxItems:"5000" doc:"Devices, by name or id."`
}

func giveToTeam(ctx context.Context, c *call, in *giveToTeamInput) (any, error) {
	body := map[string]any{"team_id": 0}
	if strings.TrimSpace(in.Team) != "" {
		t, err := c.team(ctx, "team", in.Team)
		if err != nil {
			return nil, err
		}
		body["team_id"] = t.ID
	}
	if len(in.Racks) > 0 {
		all, err := c.racks(ctx, nil)
		if err != nil {
			return nil, err
		}
		ids := make([]int64, len(in.Racks))
		for i, name := range in.Racks {
			r, err := rackOf("racks", name, all)
			if err != nil {
				return nil, err
			}
			ids[i] = r.ID
		}
		body["racks"] = ids
	}
	if len(in.Devices) > 0 {
		devs, err := c.devices(ctx, "devices", in.Devices)
		if err != nil {
			return nil, err
		}
		ids := make([]int64, len(devs))
		for i, d := range devs {
			ids[i] = d.ID
		}
		body["devices"] = ids
	}
	var done map[string]any
	if err := c.post(ctx, "/teams/assign", body, &done); err != nil {
		return nil, err
	}
	return map[string]any{"changed": done}, nil
}

// team finds a team by its name or id.
func (c *call) team(ctx context.Context, field, name string) (*named, error) {
	return c.named(ctx, field, "team", "/teams", name)
}

// teamID is the id of a team that a list is narrowed by, 0 for none given.
func (c *call) teamID(ctx context.Context, name string) (int64, error) {
	if strings.TrimSpace(name) == "" {
		return 0, nil
	}
	t, err := c.team(ctx, "team", name)
	if err != nil {
		return 0, err
	}
	return t.ID, nil
}

