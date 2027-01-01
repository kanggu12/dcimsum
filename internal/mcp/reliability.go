package mcp

import (
	"context"
	"strconv"
	"strings"
)

// reliabilityTools tell how dependable the devices were, and say what they are to be.
func reliabilityTools() []*tool {
	return []*tool{
		define("reliability_report", "How dependable the devices were",
			"Tells the availability of everything and of each site, room and team against its target, with MTTR, MTTA and MTBF, over a month, some months or the last days. "+
				"With it come the worst devices, models and kinds of issues and the longest outages. Times are in seconds. What was left out is said beside it.",
			reads, viewer, reliabilityReport),
		define("set_reliability_target", "Set a reliability target",
			"Gives a site, a room or a team a target of its own for how much of the time its devices are to be there, or takes it away. The target of everything else, what counts as down and the hours of work are settings (reliability.*).",
			repeats, operator, setReliabilityTarget),
	}
}

type lasted struct {
	Count   int64 `json:"count"`
	MeanS   int64 `json:"mean_s"`
	MedianS int64 `json:"median_s"`
	P90S    int64 `json:"p90_s"`
}

// dependable are the numbers of a place or a month in an answer.
type dependable struct {
	Devices      int64    `json:"devices"`
	Availability *float64 `json:"availability,omitempty"`
	Target       float64  `json:"target"`
	CountedS     int64    `json:"counted_s"`
	DownS        int64    `json:"down_s"`
	PlannedS     int64    `json:"planned_s,omitempty"`
	OffS         int64    `json:"off_s,omitempty"`
	UnwatchedS   int64    `json:"unwatched_s,omitempty"`
	DownEachS    float64  `json:"down_each_s"`
	AllowedEachS float64  `json:"allowed_each_s"`
	Burn         float64  `json:"burn"`
	Issues       int64    `json:"issues"`
	Open         int64    `json:"open,omitempty"`
	Brief        int64    `json:"brief,omitempty"`
	InPlanned    int64    `json:"in_planned,omitempty"`
	Unacked      int64    `json:"unacked,omitempty"`
	Repair       *lasted  `json:"repair,omitempty"`
	Ack          *lasted  `json:"ack,omitempty"`
	BetweenS     *int64   `json:"between_s,omitempty"`
}

type reliabilityInput struct {
	Month  string `json:"month,omitempty" pattern:"^[0-9]{4}-(0[1-9]|1[0-2])$" doc:"A month, as 2027-03, or the last of some."`
	Months int    `json:"months,omitempty" minimum:"1" maximum:"12" doc:"How many months up to it; one when left out."`
	Days   int    `json:"days,omitempty" minimum:"1" maximum:"366" doc:"The last days in place of a month; 30 when neither is given."`
	Place  string `json:"place,omitempty" doc:"Only the devices of this site or room, by name or SITE/ROOM."`
	Team   string `json:"team,omitempty" doc:"Only those of this team."`
	Kind   string `json:"kind,omitempty" enum:"server,switch,storage,pdu,patch_panel,ups,cooling,sensor,other"`
	Level  string `json:"level,omitempty" enum:"critical,all" doc:"Which issues count: those that were critical at any time, which it is when left out, or all."`
}

func reliabilityReport(ctx context.Context, c *call, in *reliabilityInput) (any, error) {
	whole := func(n int) string { return strconv.Itoa(n) }
	q := query("month", in.Month, "months", whole(in.Months), "days", whole(in.Days), "kind", in.Kind, "level", in.Level)
	if in.Place != "" {
		of, err := c.siteOrRoom(ctx, "place", in.Place)
		if err != nil {
			return nil, err
		}
		for k, v := range of {
			q.Set(strings.TrimSuffix(k, "_id"), strconv.FormatInt(v.(int64), 10))
		}
	}
	if in.Team != "" {
		id, err := c.teamID(ctx, in.Team)
		if err != nil {
			return nil, err
		}
		q.Set("team", strconv.FormatInt(id, 10))
	}
	type place struct {
		Kind     string `json:"kind"`
		Name     string `json:"name"`
		SiteName string `json:"site_name,omitempty"`
		dependable
	}
	type month struct {
		Month string `json:"month"`
		dependable
	}
	var r struct {
		From    string           `json:"from"`
		Until   string           `json:"until"`
		Zone    string           `json:"zone"`
		Level   string           `json:"level"`
		Since   string           `json:"since"`
		Filling bool             `json:"filling"`
		Rules   map[string]any   `json:"rules"`
		All     dependable       `json:"all"`
		Before  *dependable      `json:"before"`
		Months  []month          `json:"months"`
		Places  []place          `json:"places"`
		Devices []map[string]any `json:"devices"`
		Models  []map[string]any `json:"models"`
		Kinds   []map[string]any `json:"kinds"`
		Outages []map[string]any `json:"outages"`
		Unread  int64            `json:"unread"`
	}
	if err := c.get(ctx, "/reliability", q, &r); err != nil {
		return nil, err
	}
	first := func(l []map[string]any) []map[string]any { return l[:min(len(l), 10)] }
	// A month in which nothing was watched says so by not being there.
	var known []month
	for _, m := range r.Months {
		if m.CountedS > 0 {
			known = append(known, m)
		}
	}
	head := []any{"from", r.From, "until", r.Until, "zone", r.Zone, "level", r.Level, "rules", r.Rules, "all", r.All, "before", r.Before, "months", known,
		"worst_devices", first(r.Devices), "worst_models", first(r.Models), "kinds", first(r.Kinds), "longest_outages", first(r.Outages)}
	if r.Unread > 0 {
		head = append(head, "devices_never_read", r.Unread)
	}
	if r.Filling {
		head = append(head, "filling", true)
	}
	return &list{head: head, total: int64(len(r.Places)), rows: rows(r.Places), narrow: "place, team, kind, month"}, nil
}

type reliabilityTargetInput struct {
	Place  string  `json:"place,omitempty" doc:"The site, or the room as ROOM or SITE/ROOM."`
	Team   string  `json:"team,omitempty" doc:"The team, in place of a site or a room."`
	Target float64 `json:"target" minimum:"0" exclusiveMaximum:"100" doc:"In percent, as 99.95; 0 takes it away."`
}

func setReliabilityTarget(ctx context.Context, c *call, in *reliabilityTargetInput) (any, error) {
	if (in.Place == "") == (in.Team == "") {
		return nil, wrong("place", "Give a place or a team.")
	}
	body := map[string]any{"target": in.Target}
	name := in.Place
	if in.Team != "" {
		t, err := c.team(ctx, "team", in.Team)
		if err != nil {
			return nil, err
		}
		body["team_id"], name = t.ID, t.Name
	} else {
		of, err := c.siteOrRoom(ctx, "place", in.Place)
		if err != nil {
			return nil, err
		}
		for k, v := range of {
			body[k] = v
		}
	}
	var after struct {
		Target *float64 `json:"target"`
	}
	if err := c.send(ctx, "PUT", "/reliability/targets", nil, 0, body, &after); err != nil {
		return nil, err
	}
	return map[string]any{"place": name, "target": after.Target}, nil
}
