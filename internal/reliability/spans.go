// Package reliability works out how dependable devices were: for how much of the time that they were watched they
// answered, how long it took until somebody knew of an issue and until it was over, and how far apart issues were. It is
// arithmetic alone: what it is of is read by the store.
package reliability

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Span is a time from one moment to another, in milliseconds since 1970.
type Span struct{ From, To int64 }

// Len is how long it is.
func (s Span) Len() int64 { return max(0, s.To-s.From) }

// Spans are times in order, none of which touches another.
type Spans []Span

// Of puts times in order and joins those that touch.
func Of(list ...Span) Spans { return Near(0, list...) }

// Near is Of that joins those as well that are no further apart than gap.
func Near(gap int64, list ...Span) Spans {
	in := slices.Clone(list)
	slices.SortFunc(in, func(a, b Span) int { return int(min(1, max(-1, a.From-b.From))) })
	var out Spans
	for _, s := range in {
		if s.To <= s.From {
			continue
		}
		if n := len(out); n > 0 && s.From <= out[n-1].To+gap {
			out[n-1].To = max(out[n-1].To, s.To)
			continue
		}
		out = append(out, s)
	}
	return out
}

// Len is how long they are together.
func (l Spans) Len() (sum int64) {
	for _, s := range l {
		sum += s.Len()
	}
	return sum
}

// In is what of them lies in a time.
func (l Spans) In(p Span) Spans {
	// Most devices were watched all along: nothing is made for them.
	if len(l) == 1 && l[0].From >= p.From && l[0].To <= p.To {
		return l
	}
	var out Spans
	for _, s := range l {
		if a, b := max(s.From, p.From), min(s.To, p.To); b > a {
			out = append(out, Span{a, b})
		}
	}
	return out
}

// And is what lies in both.
func (l Spans) And(m Spans) Spans {
	var out Spans
	for i, j := 0, 0; i < len(l) && j < len(m); {
		if a, b := max(l[i].From, m[j].From), min(l[i].To, m[j].To); b > a {
			out = append(out, Span{a, b})
		}
		if l[i].To < m[j].To {
			i++
		} else {
			j++
		}
	}
	return out
}

// Less is what of them lies in none of the others.
func (l Spans) Less(m Spans) Spans {
	if len(m) == 0 {
		return l
	}
	var out Spans
	j := 0
	for _, s := range l {
		for j < len(m) && m[j].To <= s.From {
			j++
		}
		at := s.From
		for k := j; k < len(m) && m[k].From < s.To; k++ {
			if m[k].From > at {
				out = append(out, Span{at, m[k].From})
			}
			at = max(at, m[k].To)
		}
		if at < s.To {
			out = append(out, Span{at, s.To})
		}
	}
	return out
}

// days are the days of a week as the settings have them, 0 for Sunday.
var days = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

// Days reads days of the week that are written as mon,tue,wed.
func Days(text string) ([]int, error) {
	var out []int
	for name := range strings.SplitSeq(text, ",") {
		i := slices.Index(days, strings.TrimSpace(name))
		if i < 0 {
			return nil, fmt.Errorf("%q is not a list of days like mon,tue,wed", text)
		}
		if !slices.Contains(out, i) {
			out = append(out, i)
		}
	}
	return out, nil
}

// Work is the hours of a week in which something has to be there.
type Work struct {
	// Days are the days of the week, 0 for Sunday.
	Days []int
	// From and To are minutes of the day. One that is no later than From is of the next day.
	From, To int
	Zone     *time.Location
}

// In is those hours from one moment to another.
func (w *Work) In(p Span) Spans {
	if p.To <= p.From {
		return nil
	}
	// A day before, as the hours of a night begin on it.
	first := time.UnixMilli(p.From).In(w.Zone).AddDate(0, 0, -1)
	y, m, d := first.Date()
	var all []Span
	for n := 0; ; n++ {
		// By the calendar: a day is not always of 24 hours.
		at := func(day, minute int) time.Time { return time.Date(y, m, d+n+day, 0, minute, 0, 0, w.Zone) }
		if at(0, 0).UnixMilli() >= p.To {
			break
		}
		if !slices.Contains(w.Days, int(at(0, 12*60).Weekday())) {
			continue
		}
		next := 0
		if w.To <= w.From {
			next = 1
		}
		all = append(all, Span{at(0, w.From).UnixMilli(), at(next, w.To).UnixMilli()})
	}
	return Of(all...).In(p)
}
