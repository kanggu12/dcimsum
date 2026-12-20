package clusters

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Prometheus: the alerts that fire, each put on the machine that one of its labels names. The address
// may be a Prometheus (or what answers as one), or an Alertmanager, which leaves out what is silenced
// and inhibited there. Which of the two it is shows in what it answers.

// maxAlerts is the most alerts kept of one machine.
const maxAlerts = 50

// promAlert is one alert of either.
type promAlert struct {
	Labels      map[string]string `json:"labels"`
	Annotations map[string]string `json:"annotations"`
	// State and ActiveAt are Prometheus's, StartsAt is Alertmanager's.
	State    any       `json:"state"`
	ActiveAt time.Time `json:"activeAt"`
	StartsAt time.Time `json:"startsAt"`
}

// prometheus reads the alerts that fire.
func prometheus(ctx context.Context, src *Source) (*model.ClusterReading, error) {
	c, err := newClient(src)
	if err != nil {
		return nil, err
	}
	defer c.close()
	kept := src.Kept
	var alerts []promAlert
	software := "Prometheus"
	if !kept.known || !kept.alertmanager {
		var isOne bool
		alerts, isOne, err = c.promAlerts(ctx)
		switch {
		case err == nil && isOne:
			kept.known, kept.alertmanager = true, false
		case err != nil && (kept.known || !isOther(err)):
			return nil, err
		default:
			kept.alertmanager = true
		}
	}
	if kept.alertmanager {
		software = "Alertmanager"
		if alerts, err = c.managerAlerts(ctx); err != nil {
			// What it is has to be found out again.
			if isOther(err) {
				kept.known, kept.alertmanager = false, false
				return nil, collect.Errorf(collect.Protocol, "the address answers neither as a Prometheus nor as an Alertmanager does: there is no /api/v1/alerts and no /api/v2/alerts")
			}
			return nil, err
		}
		kept.known = true
	}
	out := &model.ClusterReading{Software: software}
	out.Nodes, out.LeftOut = byMachine(alerts, src.Fields.Labels)
	return out, nil
}

// notHere is the answer of an address that is of something else.
type notHere struct{ error }

func (e notHere) Unwrap() error { return e.error }

func isOther(err error) bool {
	_, ok := err.(notHere)
	return ok
}

// elsewhere turns an answer that says there is no such path into notHere. An Alertmanager of today
// has 410 for the first version of its API.
func (c *client) elsewhere(a *answer, what string) error {
	err := c.refusal(a, what)
	switch a.status {
	case http.StatusNotFound, http.StatusGone, http.StatusMethodNotAllowed:
		return notHere{err}
	}
	return err
}

// promAlerts reads the alerts of a Prometheus. isOne is false when what answers is none.
func (c *client) promAlerts(ctx context.Context) (alerts []promAlert, isOne bool, err error) {
	a, err := c.get(ctx, "/api/v1/alerts", nil, "application/json")
	if err != nil {
		return nil, false, err
	}
	if err := c.elsewhere(a, "/api/v1/alerts"); err != nil {
		return nil, false, err
	}
	var v struct {
		Data json.RawMessage `json:"data"`
	}
	if err := c.decode(a, "the alerts", &v); err != nil {
		return nil, false, notHere{err}
	}
	// An old Alertmanager has a list here, and its second version is the one that is read.
	var data struct {
		Alerts *[]promAlert `json:"alerts"`
	}
	if json.Unmarshal(v.Data, &data) != nil || data.Alerts == nil {
		return nil, false, notHere{collect.Errorf(collect.Protocol, "the address does not answer as a Prometheus does")}
	}
	// One that is pending may yet be nothing.
	firing := slices.DeleteFunc(*data.Alerts, func(p promAlert) bool { return p.State != "firing" })
	for i := range firing {
		firing[i].StartsAt = firing[i].ActiveAt
	}
	return firing, true, nil
}

// managerAlerts reads the alerts of an Alertmanager that nobody silenced.
func (c *client) managerAlerts(ctx context.Context) ([]promAlert, error) {
	a, err := c.get(ctx, "/api/v2/alerts", url.Values{"active": {"true"}, "silenced": {"false"}, "inhibited": {"false"}}, "application/json")
	if err != nil {
		return nil, err
	}
	if err := c.elsewhere(a, "/api/v2/alerts"); err != nil {
		return nil, err
	}
	var out []promAlert
	if err := c.decode(a, "the alerts", &out); err != nil {
		return nil, notHere{err}
	}
	return out, nil
}

// byMachine puts the alerts on the machines that their labels name, and counts those that name none.
func byMachine(alerts []promAlert, labels []string) ([]model.NodeFields, int64) {
	if len(labels) == 0 {
		labels = []string{"instance"}
	}
	by := map[string]*model.NodeFields{}
	var loose int64
	for _, a := range alerts {
		named := ""
		for _, l := range labels {
			if named = strings.TrimSpace(a.Labels[l]); named != "" {
				break
			}
		}
		host := machineOf(named)
		if host == "" {
			loose++
			continue
		}
		n := by[host]
		if n == nil {
			n = &model.NodeFields{Name: host, State: model.NodeFiring, Addresses: model.Tags{}}
			if ip, err := netip.ParseAddr(host); err == nil {
				n.Addresses = model.Tags{ip.Unmap().String()}
			}
			by[host] = n
		}
		one := model.ClusterAlert{Name: short(cmp.Or(a.Labels["alertname"], "alert"), maxName), Severity: short(a.Labels["severity"], 50),
			Summary: short(cmp.Or(a.Annotations["summary"], a.Annotations["description"], a.Annotations["message"]), maxText), Since: model.Millis(a.StartsAt.UnixMilli())}
		one.Level = levelOf(one.Severity)
		if a.StartsAt.IsZero() {
			one.Since = 0
		}
		n.About.Alerts = append(n.About.Alerts, one)
	}
	out := make([]model.NodeFields, 0, len(by))
	for _, n := range by {
		summarize(n)
		out = append(out, *n)
	}
	return out, loose
}

// summarize says of a machine what its alerts come to: their names, the oldest of their times and the
// words of the worst.
func summarize(n *model.NodeFields) {
	rank := map[string]int{health.Critical: 0, health.Warning: 1, "": 2}
	alerts := n.About.Alerts
	slices.SortStableFunc(alerts, func(a, b model.ClusterAlert) int {
		return cmp.Or(cmp.Compare(rank[a.Level], rank[b.Level]), strings.Compare(a.Name, b.Name), strings.Compare(a.Summary, b.Summary), cmp.Compare(a.Since, b.Since))
	})
	var names []string
	seen := map[string]bool{}
	for _, a := range alerts {
		if !seen[a.Name] {
			seen[a.Name], names = true, append(names, a.Name)
		}
		if a.Since > 0 && (n.Since == 0 || a.Since < n.Since) {
			n.Since = a.Since
		}
	}
	n.Says, n.Reason = strings.Join(names, ","), alerts[0].Summary
	n.About.Alerts = alerts[:min(len(alerts), maxAlerts)]
}

// machineOf is the machine that a label's value names: a host with a port, as a scrape has it, or the
// address of a page, as a probe has it.
func machineOf(v string) string {
	if _, rest, ok := strings.Cut(v, "://"); ok {
		v, _, _ = strings.Cut(rest, "/")
	} else if i := strings.IndexByte(v, '/'); i >= 0 {
		v = v[:i]
	}
	// An IPv6 address in brackets, with or without a port, or without either.
	if strings.HasPrefix(v, "[") {
		host, _, _ := strings.Cut(v[1:], "]")
		return host
	}
	if strings.Count(v, ":") == 1 {
		v, _, _ = strings.Cut(v, ":")
	}
	return v
}

// levelOf is the level of the issue an alert is, by the label people give it: the word differs from
// place to place, and info and none are of alerts that are only for looking at.
func levelOf(severity string) string {
	switch strings.ToLower(severity) {
	case "critical", "crit", "page", "emergency", "fatal", "disaster":
		return health.Critical
	case "info", "information", "informational", "none", "ok", "debug", "notice":
		return ""
	}
	return health.Warning
}
