package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

// serverTools look after the installation itself.
func serverTools() []*tool {
	return []*tool{
		define("list_audit", "List the audit log",
			"Lists who changed what and when, newest first.",
			reads, operator, listAudit),
		define("list_users", "List users",
			"Lists the users with their roles, where these hold, and when they last signed in.",
			reads, admin, listUsers),
		define("get_settings", "Get the settings",
			"Shows the installation's settings with what each is for, its default and its limits.",
			reads, viewer, getSettings),
		define("update_settings", "Change the settings",
			"Changes settings by their keys; the others stay.",
			repeats, admin, updateSettings),
		define("list_servers", "List the servers",
			"Lists the servers of dcimsum that work on this installation's database together, which of them leads (collects, sends alerts, makes backups) and which are gone. Empty when the data is in a file, which has one server.",
			reads, viewer, listServers),
		define("list_backups", "List backups",
			"Lists the copies of the database on the server, newest first, and when the next one is due.",
			reads, admin, listBackups),
		define("make_backup", "Make a backup",
			"Makes a copy of the database on the server now.",
			0, admin, makeBackup),
	}
}

type listAuditInput struct {
	Query  string `json:"query,omitempty" maxLength:"200" doc:"Words in what was changed, who did it, the address it came from or the request's id."`
	User   string `json:"user,omitempty" doc:"Only what this user did, by the name the log has."`
	Entity string `json:"entity,omitempty" doc:"Only changes to this kind of thing: device, rack, cable, user and so on."`
	Action string `json:"action,omitempty" doc:"Only what was done: create, update, delete and so on, or device.update."`
	Since  string `json:"since,omitempty" doc:"Only entries from then on: 7d, 12h, 2026-12-01 or 2026-12-01T18:00:00Z."`
	Until  string `json:"until,omitempty" doc:"Only entries before then, written the same way."`
	Before int64  `json:"before,omitempty" minimum:"1" doc:"Only entries older than this id: next in the last answer says which."`
	Limit  int    `json:"limit,omitempty" minimum:"1" maximum:"500" default:"50"`
}

func listAudit(ctx context.Context, c *call, in *listAuditInput) (any, error) {
	if in.Limit == 0 {
		in.Limit = 50
	}
	q := query("q", in.Query, "entity", in.Entity, "action", in.Action, "before", num(in.Before), "limit", num(in.Limit))
	if err := since(q, "since", in.Since); err != nil {
		return nil, err
	}
	if err := since(q, "until", in.Until); err != nil {
		return nil, err
	}
	if in.User != "" {
		type actor struct {
			UserID int64  `json:"user_id"`
			Name   string `json:"name"`
		}
		var actors paged[actor]
		if err := c.get(ctx, "/audit/actors", nil, &actors); err != nil {
			return nil, err
		}
		a, err := pick("user", "user in the log", in.User, actors.Items, func(a *actor) int64 { return a.UserID },
			func(a *actor) bool { return same(a.Name, strings.TrimSpace(in.User)) }, func(a *actor) string { return a.Name })
		if err != nil {
			return nil, err
		}
		q.Set("user_id", num(a.UserID))
	}
	type row struct {
		ID        int64  `json:"id"`
		At        string `json:"at"`
		Actor     string `json:"actor"`
		Action    string `json:"action"`
		Entity    string `json:"entity"`
		EntityID  *int64 `json:"entity_id"`
		Summary   string `json:"summary"`
		IP        string `json:"ip"`
		RequestID string `json:"request_id"`
	}
	var page paged[row]
	if err := c.get(ctx, "/audit", q, &page); err != nil {
		return nil, err
	}
	return &list{total: -1, rows: rows(page.Items), before: func(i int) int64 { return page.Items[i].ID }, more: len(page.Items) == in.Limit,
		narrow: "limit, since, entity and action"}, nil
}

func listUsers(ctx context.Context, c *call, _ *nothing) (any, error) {
	var page paged[struct {
		ID          int64  `json:"id"`
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Role        string `json:"role"`
		// Everywhere is whether the role holds for everything; without it, for their teams and the places.
		Everywhere bool `json:"everywhere"`
		Places     []struct {
			SiteName string `json:"site_name,omitempty"`
			RoomName string `json:"room_name,omitempty"`
			Role     string `json:"role"`
		} `json:"places,omitempty"`
		Disabled    bool   `json:"disabled"`
		LastLoginAt string `json:"last_login_at"`
		CreatedAt   string `json:"created_at"`
	}]
	if err := c.get(ctx, "/users", nil, &page); err != nil {
		return nil, err
	}
	return &list{total: page.Total, rows: rows(page.Items)}, nil
}

// settingsView is the settings as the API has them.
type settingsView struct {
	Version int64 `json:"version"`
	Items   []struct {
		Key     string   `json:"key"`
		Value   any      `json:"value"`
		Default any      `json:"default"`
		Type    string   `json:"type"`
		Doc     string   `json:"doc"`
		Min     *int64   `json:"min,omitempty"`
		Max     *int64   `json:"max,omitempty"`
		Options []string `json:"options,omitempty"`
	} `json:"items"`
}

type getSettingsInput struct {
	Query string `json:"query,omitempty" doc:"Only settings with this text in their key or in what they are for."`
}

func getSettings(ctx context.Context, c *call, in *getSettingsInput) (any, error) {
	var v settingsView
	if err := c.get(ctx, "/settings", nil, &v); err != nil {
		return nil, err
	}
	text := strings.ToLower(strings.TrimSpace(in.Query))
	items := v.Items[:0]
	for _, it := range v.Items {
		if strings.Contains(strings.ToLower(it.Key+"\n"+it.Doc), text) {
			items = append(items, it)
		}
	}
	return &list{total: int64(len(items)), rows: rows(items)}, nil
}

type updateSettingsInput struct {
	Values map[string]any `json:"values" doc:"The new values by key, as {\"collect.ssh_interval_min\": 30}."`
}

func updateSettings(ctx context.Context, c *call, in *updateSettingsInput) (any, error) {
	if len(in.Values) == 0 {
		return nil, wrong("values", "Nothing to change was given.")
	}
	var v settingsView
	if err := c.get(ctx, "/settings", nil, &v); err != nil {
		return nil, err
	}
	if err := c.send(ctx, http.MethodPut, "/settings", nil, v.Version, map[string]any{"values": in.Values}, &v); err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, it := range v.Items {
		if _, set := in.Values[it.Key]; set {
			out[it.Key] = it.Value
		}
	}
	return map[string]any{"settings": out}, nil
}

func listBackups(ctx context.Context, c *call, _ *nothing) (any, error) {
	var v struct {
		Folder   string            `json:"folder"`
		NextAt   *string           `json:"next_at"`
		Failed   string            `json:"failed"`
		FailedAt string            `json:"failed_at"`
		Items    []json.RawMessage `json:"items"`
	}
	if err := c.get(ctx, "/backups", nil, &v); err != nil {
		return nil, err
	}
	head := []any{"folder", v.Folder, "next_at", v.NextAt}
	if v.Failed != "" {
		head = append(head, "last_daily_failed", v.Failed, "failed_at", v.FailedAt)
	}
	return &list{head: head, total: int64(len(v.Items)), rows: rows(v.Items)}, nil
}

func makeBackup(ctx context.Context, c *call, _ *nothing) (any, error) {
	var b json.RawMessage
	if err := c.post(ctx, "/backups", nil, &b); err != nil {
		return nil, err
	}
	return map[string]any{"made": b}, nil
}

func listServers(ctx context.Context, c *call, _ *struct{}) (any, error) {
	var page paged[json.RawMessage]
	if err := c.get(ctx, "/servers", nil, &page); err != nil {
		return nil, err
	}
	return &list{total: int64(len(page.Items)), rows: rows(page.Items)}, nil
}
