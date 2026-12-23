package mcp

import (
	"context"
	"net/url"
	"strconv"
	"time"
)

// Span is the time a question is about: the last so many hours, or from one time to another.
type Span struct {
	Hours float64 `json:"hours,omitempty" minimum:"0" maximum:"87600" default:"24" doc:"The last so many hours."`
	From  string  `json:"from,omitempty" doc:"The start instead of hours, as 2026-12-01T18:00:00Z, 2026-12-01 or 7d."`
	To    string  `json:"to,omitempty" doc:"The end; now when left out."`
}

// into puts it into a query, as the graphs of the API take it.
func (s Span) into(q url.Values) error {
	if s.Hours > 0 {
		q.Set("hours", strconv.FormatFloat(s.Hours, 'f', -1, 64))
	}
	for name, text := range map[string]string{"from": s.From, "to": s.To} {
		if text == "" {
			continue
		}
		t, err := moment(name, text, time.Now(), false)
		if err != nil {
			return err
		}
		q.Set(name, num(t.UnixMilli()))
	}
	return nil
}

type timelineInput struct {
	Device string `json:"device" doc:"The device, by name or id."`
	Span
}

// stretch is a time in which a device was in one state.
type stretch struct {
	State string `json:"state"`
	From  string `json:"from"`
	To    string `json:"to"`
}

func getTimeline(ctx context.Context, c *call, in *timelineInput) (any, error) {
	at := Scope{Device: in.Device}
	device, _, _, err := at.ids(ctx, c)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if err := in.into(q); err != nil {
		return nil, err
	}
	var g struct {
		From time.Time `json:"from"`
		To   time.Time `json:"to"`
		Step int64     `json:"step"`
		Ways []struct {
			Source string    `json:"source"`
			States []*string `json:"states"`
		} `json:"ways"`
		Issues []issueRow `json:"issues"`
	}
	if err := c.get(ctx, byID("/devices", device, "/timeline"), q, &g); err != nil {
		return nil, err
	}
	// Told as the times it did not answer: a letter for each of 300 steps says less to a reader of words.
	type way struct {
		Source   string    `json:"source"`
		Answered float64   `json:"answered_percent"`
		Not      []stretch `json:"not_well"`
	}
	ways := []way{}
	for _, w := range g.Ways {
		out := way{Source: w.Source, Not: []stretch{}}
		read, well, last := 0, 0, ""
		for i, s := range w.States {
			state := ""
			if s != nil {
				state = *s
				read++
				if state == "ok" {
					well++
				}
			}
			if state != "" && state != "ok" {
				from := g.From.Add(time.Duration(int64(i)*g.Step) * time.Millisecond)
				to := from.Add(time.Duration(g.Step) * time.Millisecond)
				if to.After(g.To) {
					to = g.To
				}
				if n := len(out.Not); state == last && n > 0 {
					out.Not[n-1].To = to.UTC().Format(time.RFC3339)
				} else {
					out.Not = append(out.Not, stretch{state, from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339)})
				}
			}
			last = state
		}
		if read > 0 {
			p := 100 * float64(well) / float64(read)
			out.Answered = *rounded(&p)
		}
		ways = append(ways, out)
	}
	return &list{head: []any{"from", g.From.UTC().Format(time.RFC3339), "to", g.To.UTC().Format(time.RFC3339), "step_seconds", g.Step / 1000, "ways", ways},
		total: int64(len(g.Issues)), rows: rows(g.Issues), narrow: "hours, from and to"}, nil
}

type forecastInput struct {
	Device string `json:"device" doc:"The device, by name or id."`
}

func getForecast(ctx context.Context, c *call, in *forecastInput) (any, error) {
	at := Scope{Device: in.Device}
	device, _, _, err := at.ids(ctx, c)
	if err != nil {
		return nil, err
	}
	var page paged[struct {
		Mount  string   `json:"mount"`
		Used   float64  `json:"used_percent"`
		PerDay *float64 `json:"percent_per_day"`
		FullAt *string  `json:"full_at"`
		Since  *string  `json:"since"`
	}]
	if err := c.get(ctx, byID("/devices", device, "/forecast"), nil, &page); err != nil {
		return nil, err
	}
	return &list{total: int64(len(page.Items)), rows: rows(page.Items)}, nil
}

type serialInput struct {
	Device string `json:"device" doc:"The device, by name or id."`
	Find   string `json:"find,omitempty" maxLength:"200" doc:"Only lines with these words, out of all that is kept."`
	Lines  int    `json:"lines,omitempty" minimum:"1" maximum:"1000" doc:"How many of the last lines; 200 when left out."`
}

func getSerialLog(ctx context.Context, c *call, in *serialInput) (any, error) {
	at := Scope{Device: in.Device}
	device, _, _, err := at.ids(ctx, c)
	if err != nil {
		return nil, err
	}
	var page struct {
		Kept  bool    `json:"kept"`
		From  *string `json:"from"`
		Lines []struct {
			At   string `json:"at"`
			Text string `json:"text"`
		} `json:"lines"`
	}
	if err := c.get(ctx, byID("/devices", device, "/serial-log"), query("q", in.Find), &page); err != nil {
		return nil, err
	}
	n := in.Lines
	if n == 0 {
		n = 200
	}
	all := len(page.Lines)
	return &list{head: []any{"kept", page.Kept, "from", page.From}, total: int64(all), rows: rows(page.Lines[max(0, all-n):]), narrow: "find"}, nil
}

type countIssuesInput struct {
	Scope
	Level string `json:"level,omitempty" enum:"warning,critical"`
	Code  string `json:"code,omitempty" doc:"Only one kind, as in list_issues."`
	Span
}

func countIssues(ctx context.Context, c *call, in *countIssuesInput) (any, error) {
	device, rack, room, err := in.ids(ctx, c)
	if err != nil {
		return nil, err
	}
	q := query("level", in.Level, "code", in.Code, "device", num(device), "rack", num(rack), "room", num(room))
	if err := in.into(q); err != nil {
		return nil, err
	}
	var g struct {
		From     time.Time `json:"from"`
		Step     int64     `json:"step"`
		Critical []int     `json:"critical"`
		Warning  []int     `json:"warning"`
		Closed   []int     `json:"closed"`
	}
	if err := c.get(ctx, "/issues/graph", q, &g); err != nil {
		return nil, err
	}
	type step struct {
		From     string `json:"from"`
		Critical int    `json:"critical"`
		Warning  int    `json:"warning"`
		Ended    int    `json:"ended"`
	}
	var out []step
	var all step
	for i := range g.Critical {
		s := step{g.From.Add(time.Duration(int64(i)*g.Step) * time.Millisecond).UTC().Format(time.RFC3339), g.Critical[i], g.Warning[i], g.Closed[i]}
		all.Critical, all.Warning, all.Ended = all.Critical+s.Critical, all.Warning+s.Warning, all.Ended+s.Ended
		// What nothing happened in is left out.
		if s.Critical+s.Warning+s.Ended > 0 {
			out = append(out, s)
		}
	}
	return &list{head: []any{"from", g.From.UTC().Format(time.RFC3339), "step_seconds", g.Step / 1000, "critical", all.Critical, "warning", all.Warning, "ended", all.Ended}, total: -1, rows: rows(out)}, nil
}
