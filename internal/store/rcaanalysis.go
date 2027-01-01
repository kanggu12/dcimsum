package store

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// AnalyzeRCAs is what the reports of some time come to: what the causes were of, what was there again, and whether what was
// to be done about it is done. f.From and f.To are its beginning and its end.
func (s *Store) AnalyzeRCAs(ctx context.Context, q querier, f RCAFilter) (*model.RCAAnalysis, error) {
	zone, err := zoneOf(ctx, q)
	if err != nil {
		return nil, err
	}
	list, err := s.ListRCAs(ctx, q, f)
	if err != nil {
		return nil, err
	}
	out := &model.RCAAnalysis{From: *f.From, To: *f.To, Reports: int64(len(list)), States: map[string]int64{model.RCADraft: 0, model.RCAReview: 0, model.RCADone: 0},
		Months: []model.RCAMonth{}, Causes: []model.RCACauseCount{}, Repeats: []model.RCARepeat{}}
	months := map[string]*model.RCAMonth{}
	last := f.To.Time().In(zone)
	for at := firstOfMonth(f.From.Time().In(zone)); at.Before(last); at = at.AddDate(0, 1, 0) {
		out.Months = append(out.Months, model.RCAMonth{Month: at.Format("2006-01")})
	}
	for i := range out.Months {
		months[out.Months[i].Month] = &out.Months[i]
	}
	causes := map[string]*model.RCACauseCount{}
	repeats := map[string]*model.RCARepeat{}
	again := func(key string, r model.RCARepeat, of *model.RCA) {
		v := repeats[key]
		if v == nil {
			v = &r
			repeats[key] = v
		}
		if n := len(v.Reports); n == 0 || v.Reports[n-1].ID != of.ID {
			v.Reports = append(v.Reports, model.RCALink{ID: of.ID, Name: of.Title, State: of.State})
		}
	}
	var lasted, noticed []int64
	for i := range list {
		r := &list[i]
		out.States[r.State]++
		out.DownS += r.Numbers.DownS
		if m := months[r.StartedAt.Time().In(zone).Format("2006-01")]; m != nil {
			switch r.Severity {
			case "minor":
				m.Minor++
			case "critical":
				m.Critical++
			default:
				m.Major++
			}
		}
		if r.EndedAt != nil {
			lasted = append(lasted, r.Numbers.LastedS)
		}
		if r.Numbers.NoticedS != nil {
			noticed = append(noticed, *r.Numbers.NoticedS)
		}
		// By the kind, each report once.
		root := map[string]bool{}
		for _, c := range r.Causes {
			root[c.Kind] = root[c.Kind] || c.Role == "root"
		}
		for kind, is := range root {
			c := causes[kind]
			if c == nil {
				c = &model.RCACauseCount{Kind: kind}
				causes[kind] = c
			}
			c.Reports++
			c.DownS += r.Numbers.DownS
			if is {
				c.Root++
			}
		}
		out.Open, out.Late = out.Open+r.Numbers.Open, out.Late+r.Numbers.Late
		for _, a := range r.Actions {
			// One whose day has passed is not done in time, whether it is done by now or not.
			if a.DueOn != nil && (a.DoneOn != nil || a.Late) {
				out.Due++
			}
			if a.DoneOn == nil {
				continue
			}
			if out.Done++; a.DueOn != nil && *a.DoneOn <= *a.DueOn {
				out.InTime++
			}
		}
		called := map[int64]string{}
		for _, t := range r.Things {
			if t.DeviceID != nil {
				again("device:"+t.Name, model.RCARepeat{What: "device", Name: t.Name, DeviceID: t.DeviceID}, r)
				called[*t.DeviceID] = t.Model
			}
		}
		for _, v := range r.Issues {
			if v.Issue == nil {
				continue
			}
			if v.DeviceID != nil && called[*v.DeviceID] != "" {
				again("model:"+strings.ToLower(called[*v.DeviceID])+":"+v.Issue.Code, model.RCARepeat{What: "model", Name: called[*v.DeviceID], Code: v.Issue.Code}, r)
			}
			again("issue:"+v.Issue.Code, model.RCARepeat{What: "issue", Code: v.Issue.Code}, r)
		}
	}
	for _, c := range causes {
		out.Causes = append(out.Causes, *c)
	}
	slices.SortFunc(out.Causes, func(a, b model.RCACauseCount) int {
		return cmp.Or(cmp.Compare(b.Reports, a.Reports), cmp.Compare(b.DownS, a.DownS), cmp.Compare(a.Kind, b.Kind))
	})
	byModel := map[string]int{}
	for _, v := range repeats {
		if v.What == "model" {
			byModel[v.Code] = max(byModel[v.Code], len(v.Reports))
		}
	}
	for _, v := range repeats {
		// A kind of issue that was always of one model is said by the model.
		if len(v.Reports) > 1 && !(v.What == "issue" && byModel[v.Code] == len(v.Reports)) {
			out.Repeats = append(out.Repeats, *v)
		}
	}
	order := []string{"device", "model", "issue"}
	slices.SortFunc(out.Repeats, func(a, b model.RCARepeat) int {
		return cmp.Or(cmp.Compare(len(b.Reports), len(a.Reports)), cmp.Compare(slices.Index(order, a.What), slices.Index(order, b.What)), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Code, b.Code))
	})
	out.Repeats = out.Repeats[:min(len(out.Repeats), 20)]
	half := func(l []int64) *int64 {
		if len(l) == 0 {
			return nil
		}
		slices.Sort(l)
		return &l[(len(l)-1)/2]
	}
	out.LastedS, out.NoticedS = half(lasted), half(noticed)
	return out, nil
}

func firstOfMonth(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, t.Location())
}
