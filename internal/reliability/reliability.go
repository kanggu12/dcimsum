package reliability

import (
	"math"
	"slices"
)

// What a device is down by.
const (
	// Answers: it did not answer, by the way that it is used over, or was off while it is on record as in use.
	Answers = "answers"
	// Critical: it had any critical issue.
	Critical = "critical"
)

// Rules are what is counted and how.
type Rules struct {
	// Measure is what a device is down by.
	Measure string
	// Brief is how long an issue lasts at least to be counted: a shorter one went away by itself.
	Brief int64
	// Planned leaves maintenance out: what a device did in a quiet time counts neither for it nor against it.
	Planned bool
	// Work limits all of it to some hours of the week, and to the issues that were there in them; nil for all hours.
	Work *Work
	// Counts tells whether an issue is one of those that are asked for.
	Counts func(*Issue) bool
	// Away tells of a code whether it is that the device did not answer.
	Away func(code string) bool
	Now  int64
}

// Issue is something that was wrong with a device.
type Issue struct {
	ID     int64
	Code   string
	Opened int64
	// Acked is when somebody said that they knew of it, and Closed when it was over; 0 for not yet.
	Acked, Closed int64
	// Critical is from when on it was critical, 0 for never, and Eased when it was a warning again before it was over.
	Critical, Eased int64
	// Gone is one that ended as its device was deleted or taken out of use: nobody repaired it.
	Gone bool
}

// Device is what is known of a device over the time.
type Device struct {
	// Watched is when it was read at all, Planned when a quiet time held for it, and Off when its BMC said that it was off.
	Watched, Planned, Off Spans
	Issues                []Issue
}

// Down is when it was down, over all of what is known.
func (d *Device) Down(r *Rules) Spans {
	var list []Span
	for i := range d.Issues {
		if s, ok := r.Downs(&d.Issues[i]); ok {
			list = append(list, s)
		}
	}
	return Of(list...)
}

// Downs is when an issue has its device down; not ok when it never does.
func (r *Rules) Downs(v *Issue) (Span, bool) {
	if v.Critical == 0 || r.Measure != Critical && !r.Away(v.Code) {
		return Span{}, false
	}
	s := Span{v.Critical, v.end(r.Now)}
	if v.Eased != 0 {
		s.To = min(s.To, v.Eased)
	}
	return s, s.To > s.From
}

func (v *Issue) end(now int64) int64 {
	if v.Closed == 0 {
		return now
	}
	return v.Closed
}

// Tally is what was counted of some devices in some time. Times are in milliseconds, those of all devices added up.
type Tally struct {
	Devices int64
	// All is the time there was, and Measured what of it is counted: watched, and neither planned nor turned off.
	All, Measured, Down int64
	// What is not counted, and why.
	Planned, Off, Unwatched int64

	// Issues are those that began in the time and count; Brief, InPlanned and Open are beside them: those that went away by
	// themselves, those that began in a quiet time, and of Issues those that are not over.
	Issues, Brief, InPlanned, Open int64
	// Unacked are those that were over without anybody having said that they knew.
	Unacked int64
	// Repair and Ack are how long each took until it was over, and until somebody knew.
	Repair, Ack []int64
}

// Add puts another one to it.
func (t *Tally) Add(o *Tally) {
	t.Devices += o.Devices
	t.All, t.Measured, t.Down = t.All+o.All, t.Measured+o.Measured, t.Down+o.Down
	t.Planned, t.Off, t.Unwatched = t.Planned+o.Planned, t.Off+o.Off, t.Unwatched+o.Unwatched
	t.Issues, t.Brief, t.InPlanned, t.Open, t.Unacked = t.Issues+o.Issues, t.Brief+o.Brief, t.InPlanned+o.InPlanned, t.Open+o.Open, t.Unacked+o.Unacked
	t.Repair, t.Ack = append(t.Repair, o.Repair...), append(t.Ack, o.Ack...)
}

// Times counts the time of a device in a period, without its issues. hours is the part of the period that is asked for: the
// hours of work, or all of it. down is Down of the device.
func (d *Device) Times(r *Rules, hours, down Spans) (t Tally) {
	t.Devices, t.All = 1, hours.Len()
	watched := d.Watched.And(hours)
	t.Unwatched = t.All - watched.Len()
	counted := watched
	if r.Planned && len(d.Planned) > 0 {
		counted = watched.Less(d.Planned)
		t.Planned = watched.Len() - counted.Len()
	}
	if len(d.Off) > 0 {
		// One that is down because it is off is down: only somebody who turned it off on purpose has it left out.
		left := counted.Less(d.Off.Less(down))
		t.Off = counted.Len() - left.Len()
		counted = left
	}
	t.Measured = counted.Len()
	if len(down) > 0 {
		t.Down = counted.And(down).Len()
	}
	return t
}

// Class is what becomes of an issue in a period.
type Class int

const (
	// Outside: it began at another time, is not of those that are asked for, or was never there in the hours of work.
	Outside Class = iota
	// InPlanned: it began in a quiet time. Brief: it went away by itself. Counts: it is one.
	InPlanned
	Brief
	Counts
)

// Class says how an issue of the device counts in a period.
func (d *Device) Class(r *Rules, v *Issue, period Span) Class {
	switch {
	case v.Opened < period.From || v.Opened >= period.To || !r.Counts(v) || !r.works(v):
		return Outside
	case r.Planned && d.Planned.has(v.Opened):
		return InPlanned
	case v.Closed != 0 && v.Closed-v.Opened < r.Brief:
		return Brief
	}
	return Counts
}

// works is whether an issue was there in the hours of work, where only these are asked for: what came and went in a night
// took nothing from them. Within eight days each of them comes round.
func (r *Rules) works(v *Issue) bool {
	if r.Work == nil {
		return true
	}
	return r.Work.In(Span{v.Opened, max(v.Opened+1, min(v.end(r.Now), v.Opened+8*24*60*60_000))}).Len() > 0
}

// Count counts all of a device in a period.
func (d *Device) Count(r *Rules, period Span, hours, down Spans) Tally {
	t := d.Times(r, hours, down)
	for i := range d.Issues {
		v := &d.Issues[i]
		switch d.Class(r, v, period) {
		case InPlanned:
			t.InPlanned++
		case Brief:
			t.Brief++
		case Counts:
			t.Issues++
			switch {
			case v.Closed == 0:
				t.Open++
			case !v.Gone:
				t.Repair = append(t.Repair, v.Closed-v.Opened)
			}
			if v.Acked != 0 {
				t.Ack = append(t.Ack, max(0, v.Acked-v.Opened))
			} else if v.Closed != 0 {
				t.Unacked++
			}
		}
	}
	return t
}

// has is whether a moment lies in one of them.
func (l Spans) has(at int64) bool {
	for _, s := range l {
		if at >= s.From && at < s.To {
			return true
		}
	}
	return false
}

// Availability is for how much of the time that is counted the devices were there, in percent; not ok for none.
func (t *Tally) Availability() (percent float64, ok bool) {
	if t.Measured == 0 {
		return 0, false
	}
	return 100 * float64(t.Measured-t.Down) / float64(t.Measured), true
}

// Between is how long the devices ran between two issues, on average; 0 with no issue.
func (t *Tally) Between() int64 {
	if t.Issues == 0 {
		return 0
	}
	return (t.Measured - t.Down) / t.Issues
}

// Lasted says of some times how long they were: on average, the middle one, and what nine in ten were no longer than.
func Lasted(list []int64) (mean, median, p90 int64) {
	if len(list) == 0 {
		return 0, 0, 0
	}
	in := slices.Sorted(slices.Values(list))
	sum := 0.0
	for _, v := range in {
		sum += float64(v)
	}
	return int64(sum / float64(len(in))), at(in, 0.5), at(in, 0.9)
}

// at is the value that a share of them is no higher than, between two of them where it falls there.
func at(in []int64, share float64) int64 {
	x := share * float64(len(in)-1)
	lo := int(math.Floor(x))
	hi := min(lo+1, len(in)-1)
	return in[lo] + int64(math.Round((x-float64(lo))*float64(in[hi]-in[lo])))
}
