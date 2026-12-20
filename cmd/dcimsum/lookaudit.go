package main

// The command of the Audit log page: what was changed, when and by whom.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// sinceTime reads how far back to look: a number of days or hours back from now ("7d", "12h"), or a
// day ("2026-12-01") of this machine's zone.
func sinceTime(s string, now time.Time) (time.Time, error) {
	if t, err := time.ParseInLocation("2006-01-02", s, time.Local); err == nil {
		return t, nil
	}
	if n, err := strconv.Atoi(strings.TrimSuffix(s, "d")); err == nil && strings.HasSuffix(s, "d") && n > 0 {
		return now.AddDate(0, 0, -n), nil
	}
	if d, err := time.ParseDuration(s); err == nil && d > 0 {
		return now.Add(-d), nil
	}
	return time.Time{}, fmt.Errorf("--since takes how far back, as 7d or 12h, or a day, as 2026-12-01, not %q", s)
}

// auditCmd lists the newest entries of the audit log.
func auditCmd(args []string, stdout, stderr io.Writer) error {
	l := newLook("audit", stdout, stderr)
	user := l.String("user", "", "only what this person changed, by the name the log has")
	entity := l.String("entity", "", "only changes to this kind of thing: device, rack, cable, ...")
	action := l.String("action", "", "only what was done: create, update, delete, ..., or device.update")
	since := l.String("since", "", "only entries since then: 7d, 12h or 2026-12-01")
	limit := l.Int("limit", 100, "how many entries at most")
	ofView := viewFlag(l.FlagSet, "audit")
	words, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if *limit < 1 {
		return fmt.Errorf("--limit has to be 1 or more")
	}
	q := url.Values{}
	for k, v := range map[string]string{"q": strings.Join(words, " "), "entity": *entity, "action": *action} {
		if v != "" {
			q.Set(k, v)
		}
	}
	if *since != "" {
		t, err := sinceTime(*since, time.Now())
		if err != nil {
			return err
		}
		q.Set("since", t.UTC().Format(time.RFC3339))
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	if *user != "" {
		// The log's own list of people: who is not in it has changed nothing.
		var all page
		if _, err := c.do(http.MethodGet, "/audit/actors", nil, &all); err != nil {
			return err
		}
		people, err := readAs[struct {
			UserID int64  `json:"user_id"`
			Name   string `json:"name"`
		}](all.Items)
		if err != nil {
			return err
		}
		for _, p := range people {
			if strings.EqualFold(p.Name, *user) {
				q.Set("user_id", strconv.FormatInt(p.UserID, 10))
			}
		}
		if q.Get("user_id") == "" {
			return fmt.Errorf("nobody named %q is in the audit log", *user)
		}
	}
	if q, _, err = ofView(c, q); err != nil {
		return err
	}
	// The log is paged by "entries older than this one".
	items := []json.RawMessage{}
	type entry struct {
		ID       int64  `json:"id"`
		At       string `json:"at"`
		Actor    string `json:"actor"`
		Action   string `json:"action"`
		Summary  string `json:"summary"`
		IP       string `json:"ip"`
		EntityID *int64 `json:"entity_id"`
	}
	list := []entry{}
	for len(items) < *limit {
		n := min(1000, *limit-len(items))
		q.Set("limit", strconv.Itoa(n))
		var p page
		if _, err := c.do(http.MethodGet, "/audit?"+q.Encode(), nil, &p); err != nil {
			return err
		}
		some, err := readAs[entry](p.Items)
		if err != nil {
			return err
		}
		items, list = append(items, p.Items...), append(list, some...)
		if len(some) < n {
			break
		}
		q.Set("before", strconv.FormatInt(some[len(some)-1].ID, 10))
	}
	if *l.asJSON {
		return l.json(items)
	}
	rows := make([][]string, 0, len(list))
	for _, e := range list {
		who := e.Actor
		if who == "" {
			who = "dcimsum"
		}
		rows = append(rows, []string{when(e.At), who, e.Action, e.Summary, e.IP})
	}
	if err := l.table([]string{"WHEN", "WHO", "DID", "WHAT", "FROM"}, rows); err != nil {
		return err
	}
	l.counted(len(rows), "entry", "entries")
	return nil
}
