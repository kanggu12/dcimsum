package alerts

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/health"
)

// PagerDuty, by its Events API v2: each issue is an alert of its own there, opened, acknowledged and resolved by
// events that share one key. An event that is sent twice changes nothing more, so a message that was cut off half way
// may begin again a little before where it stopped.

// pagerdutyServer is that of the service region of the US.
const pagerdutyServer = "https://events.pagerduty.com"

const (
	// eachAtOnce is how many issues one message to a channel is about that has something of its own for each. The
	// others come with the next.
	eachAtOnce = 200
	// PagerDuty cuts a summary past this many characters off, and refuses a key that is longer than the next.
	pagerdutySummary = 1024
	// pagerdutyPause is between two events: a service takes a few hundred a minute.
	pagerdutyPause = 200 * time.Millisecond
)

// pagerdutyEvent is one event.
type pagerdutyEvent struct {
	RoutingKey string            `json:"routing_key"`
	Action     string            `json:"event_action"`
	DedupKey   string            `json:"dedup_key"`
	Payload    *pagerdutyPayload `json:"payload,omitempty"`
	Links      []pagerdutyLink   `json:"links,omitempty"`
	Client     string            `json:"client,omitempty"`
	ClientURL  string            `json:"client_url,omitempty"`
}

type pagerdutyPayload struct {
	Summary   string         `json:"summary"`
	Source    string         `json:"source"`
	Severity  string         `json:"severity"`
	Timestamp string         `json:"timestamp,omitempty"`
	Component string         `json:"component,omitempty"`
	Group     string         `json:"group,omitempty"`
	Class     string         `json:"class,omitempty"`
	Details   map[string]any `json:"custom_details,omitempty"`
}

type pagerdutyLink struct {
	Href string `json:"href"`
	Text string `json:"text"`
}

// pagerdutyKey names an issue for PagerDuty, apart from those of another installation.
func pagerdutyKey(install, issue string) string { return "dcimsum/" + install + "/" + issue }

// pagerdutyEvents are the events of a message, in the order they are sent.
func pagerdutyEvents(d *Delivery) []pagerdutyEvent {
	m := &d.Message
	h := how{lang: d.Channel.Language, zone: d.Zone, line: d.Channel.LineTemplate}
	event := func(action, key string) pagerdutyEvent {
		return pagerdutyEvent{RoutingKey: d.Secret.Secret, Action: action, DedupKey: pagerdutyKey(d.Install, key)}
	}
	trigger := func(f *Fault, key string) pagerdutyEvent {
		e := event("trigger", key)
		one := entry{Fault: *f}
		line := one.line(opened, h)
		e.Payload = &pagerdutyPayload{Summary: cut(line.What, pagerdutySummary), Source: cmp.Or(f.Device, itself), Severity: "warning",
			Component: f.Subject, Group: place(f.Room, f.Rack), Class: f.Code,
			Details: map[string]any{"issue": one.name(h.lang), "details": one.detail(h.lang), "where": line.Where}}
		if f.Level == health.Critical {
			e.Payload.Severity = "critical"
		}
		if f.OpenedAt > 0 {
			e.Payload.Timestamp = f.OpenedAt.Time().UTC().Format(time.RFC3339)
		}
		if f.PassedBy != "" {
			e.Payload.Details["passed_by"] = f.PassedBy
		}
		e.Client = m.Site
		if m.URL != "" {
			e.ClientURL = m.URL
		}
		if f.URL != "" {
			e.Links = []pagerdutyLink{{f.URL, say(h.lang, "open")}}
		}
		return e
	}
	if m.Event == "test" {
		// Opened and resolved at once, so that nobody is left with it.
		e := event("trigger", "test/"+d.Key)
		t := d.words()
		e.Payload = &pagerdutyPayload{Summary: cut(t.Site+": "+t.Title, pagerdutySummary), Source: itself, Severity: "info"}
		e.Client, e.ClientURL = m.Site, m.URL
		return []pagerdutyEvent{e, event("resolve", "test/"+d.Key)}
	}
	var out []pagerdutyEvent
	key := func(f *Fault) string { return strconv.FormatInt(f.ID, 10) }
	for _, list := range [][]Fault{m.Opened, m.Again} {
		for i := range list {
			out = append(out, trigger(&list[i], key(&list[i])))
		}
	}
	for i := range m.Acked {
		out = append(out, event("acknowledge", key(&m.Acked[i])))
	}
	for i := range m.Ended {
		out = append(out, event("resolve", key(&m.Ended[i])))
	}
	return out
}

// pagerduty sends the events of a message one after the other, from where the last try stopped.
func (s *Sender) pagerduty(ctx context.Context, d *Delivery) outcome {
	at := cmp.Or(d.Channel.Server, pagerdutyServer) + "/v2/enqueue"
	events := pagerdutyEvents(d)
	began := time.Now()
	last := outcome{Step: d.Step}
	// Those that were refused, and what was said of the first of them.
	refused, why := refusedBefore(d.Said)
	for n := d.Step; n < int64(len(events)); n++ {
		if time.Since(began) > eachWait/3 {
			// The others go on at once, in a try of their own: this one could be cut off in the middle.
			last.More, last.Detail = true, refusedSaid(refused, n, why)
			return last
		}
		if n > d.Step {
			select {
			case <-ctx.Done():
				return outcome{Error: "timeout", Again: true, Step: n}
			case <-time.After(pagerdutyPause):
			}
		}
		a := s.send(ctx, d, at, nil, events[n])
		if a.out.Error == "" {
			var v struct {
				Status string `json:"status"`
			}
			if json.Unmarshal(a.said, &v) != nil || v.Status != "success" {
				a.out = outcome{Error: "protocol", Status: a.out.Status, Again: true, Detail: "this is not an answer of PagerDuty"}
			}
		}
		if a.out.Error != "" {
			if a.out.Status == http.StatusBadRequest && strings.Contains(a.out.Detail, "routing_key") {
				a.out.Error = "auth"
			}
			if a.out.Status == http.StatusBadRequest && a.out.Error == "status" {
				// Something in this event, which stays as it is however often it is sent. The others are of other issues.
				if refused++; why == "" {
					why = a.out.Detail
				}
				last = outcome{Status: a.out.Status, Step: n + 1}
				continue
			}
			a.out.Step = n
			return a.out
		}
		last = outcome{Status: a.out.Status, Step: n + 1}
	}
	if refused > 0 && refused == int64(len(events)) {
		return outcome{Error: "status", Status: http.StatusBadRequest, Detail: why}
	}
	if last.Detail = refusedSaid(refused, int64(len(events)), why); refused > 0 {
		// The last one may have been among them, and the message arrived all the same.
		last.Status = http.StatusAccepted
	}
	return last
}

// refusedSaid says how many events of a message were not taken, and refusedBefore reads that from a try before.
func refusedSaid(refused, all int64, why string) string {
	if refused == 0 {
		return ""
	}
	return strconv.FormatInt(refused, 10) + " of " + strconv.FormatInt(all, 10) + " events were refused: " + why
}

func refusedBefore(said string) (refused int64, why string) {
	n, rest, ok := strings.Cut(said, " of ")
	_, why, found := strings.Cut(rest, " events were refused: ")
	if refused, err := strconv.ParseInt(n, 10, 64); err == nil && ok && found {
		return refused, why
	}
	return 0, ""
}
