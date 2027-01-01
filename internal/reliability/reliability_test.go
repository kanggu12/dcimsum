package reliability

import (
	"reflect"
	"testing"
	"time"
)

func spans(at ...int64) Spans {
	var out Spans
	for i := 0; i < len(at); i += 2 {
		out = append(out, Span{at[i], at[i+1]})
	}
	return out
}

func TestSpans(t *testing.T) {
	if got := Of(Span{5, 9}, Span{1, 3}, Span{3, 4}, Span{8, 12}, Span{20, 20}); !reflect.DeepEqual(got, spans(1, 4, 5, 12)) {
		t.Errorf("joined: %v", got)
	}
	a, b := spans(0, 10, 20, 30, 40, 50), spans(5, 25, 28, 29, 45, 60)
	if got := a.And(b); !reflect.DeepEqual(got, spans(5, 10, 20, 25, 28, 29, 45, 50)) {
		t.Errorf("in both: %v", got)
	}
	if got := a.Less(b); !reflect.DeepEqual(got, spans(0, 5, 25, 28, 29, 30, 40, 45)) {
		t.Errorf("in the first alone: %v", got)
	}
	// One that lies over several of them.
	if got := a.Less(spans(5, 45)); !reflect.DeepEqual(got, spans(0, 5, 45, 50)) {
		t.Errorf("under a long one: %v", got)
	}
	if got := a.In(Span{5, 22}); !reflect.DeepEqual(got, spans(5, 10, 20, 22)) {
		t.Errorf("in a time: %v", got)
	}
	// Whatever they are, what is in both and what is in the first alone are the first.
	if a.And(b).Len()+a.Less(b).Len() != a.Len() {
		t.Error("the two parts are not the whole")
	}
}

func TestWork(t *testing.T) {
	seoul, err := time.LoadLocation("Asia/Seoul")
	if err != nil {
		t.Skip(err)
	}
	at := func(s string) int64 {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, seoul)
		if err != nil {
			t.Fatal(err)
		}
		return v.UnixMilli()
	}
	day := &Work{Days: []int{1, 2, 3, 4, 5}, From: 9 * 60, To: 18 * 60, Zone: seoul}
	// The first of January 2027 was a Friday.
	got := day.In(Span{at("2027-01-01 12:00"), at("2027-01-05 10:00")})
	want := spans(at("2027-01-01 12:00"), at("2027-01-01 18:00"), at("2027-01-04 09:00"), at("2027-01-04 18:00"), at("2027-01-05 09:00"), at("2027-01-05 10:00"))
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%v, not %v", got, want)
	}
	// A night belongs to the day that it begins on.
	night := &Work{Days: []int{5}, From: 22 * 60, To: 6 * 60, Zone: seoul}
	if got := night.In(Span{at("2027-01-02 00:00"), at("2027-01-03 00:00")}); !reflect.DeepEqual(got, spans(at("2027-01-02 00:00"), at("2027-01-02 06:00"))) {
		t.Errorf("the night: %v", got)
	}
	all := &Work{Days: []int{0, 1, 2, 3, 4, 5, 6}, Zone: seoul}
	if got := all.In(Span{at("2027-01-01 03:00"), at("2027-01-09 05:00")}); len(got) != 1 {
		t.Errorf("all day, every day: %v", got)
	}
}

// What came and went outside of the hours of work is no issue of them: four outages on Saturdays, and one that was there on
// the Monday after.
func TestCountInHoursOfWork(t *testing.T) {
	zone := time.UTC
	at := func(s string) int64 {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, zone)
		if err != nil {
			t.Fatal(err)
		}
		return v.UnixMilli()
	}
	period := Span{at("2027-01-01 00:00"), at("2027-01-29 00:00")}
	r := rules()
	r.Now = period.To
	d := Device{Watched: Spans{period}}
	for i, day := range []string{"02", "09", "16", "23"} {
		d.Issues = append(d.Issues, Issue{ID: int64(i + 1), Code: "ssh", Opened: at("2027-01-" + day + " 12:00"), Critical: at("2027-01-" + day + " 12:00"), Closed: at("2027-01-" + day + " 13:00")})
	}
	count := func() Tally {
		hours := Spans{period}
		if r.Work != nil {
			hours = r.Work.In(period)
		}
		return d.Count(r, period, hours, d.Down(r))
	}
	if v := count(); v.Issues != 4 || v.Down != 240*minute || v.Between() != (28*24-4)*60*minute/4 {
		t.Errorf("of all hours: %+v", v)
	}
	r.Work = &Work{Days: []int{1, 2, 3, 4, 5}, From: 9 * 60, To: 18 * 60, Zone: zone}
	if v := count(); v.Issues != 0 || v.Down != 0 || len(v.Repair) != 0 || v.Between() != 0 {
		t.Errorf("of the hours of work: %+v", v)
	}
	d.Issues[3].Closed = at("2027-01-25 10:00")
	if v := count(); v.Issues != 1 || v.Down != 60*minute || v.Between() != (20*9-1)*60*minute {
		t.Errorf("with one that was there on a Monday: %+v", v)
	}
}

const minute = 60_000

func rules() *Rules {
	return &Rules{Measure: Answers, Brief: 5 * minute, Planned: true, Now: 1000 * minute, Counts: func(v *Issue) bool { return v.Critical != 0 }, Away: func(c string) bool { return c == "ssh" || c == "power_off" }}
}

func TestCount(t *testing.T) {
	r := rules()
	d := &Device{
		Watched: spans(0, 600*minute, 700*minute, 1000*minute),
		Planned: spans(100*minute, 200*minute),
		Off:     spans(300*minute, 400*minute, 800*minute, 820*minute),
		Issues: []Issue{
			// In a quiet time, and ten minutes past it.
			{Code: "ssh", Critical: 150 * minute, Opened: 150 * minute, Closed: 210 * minute},
			// Too short to count as an issue, but the device was away all the same.
			{Code: "ssh", Critical: 250 * minute, Opened: 250 * minute, Closed: 252 * minute},
			// It was off, and ought not to have been.
			{Code: "power_off", Critical: 800 * minute, Opened: 800 * minute, Acked: 804 * minute, Closed: 820 * minute},
			// Critical, but it answered.
			{Code: "drive", Critical: 500 * minute, Opened: 500 * minute, Closed: 560 * minute},
			{Code: "clock", Opened: 510 * minute, Closed: 520 * minute},
			// Not over yet.
			{Code: "psu", Critical: 900 * minute, Opened: 900 * minute, Acked: 910 * minute},
			// Over as the device was deleted.
			{Code: "gpu", Critical: 950 * minute, Opened: 950 * minute, Closed: 990 * minute, Gone: true},
		},
	}
	p := Span{0, 1000 * minute}
	got := d.Count(r, p, Spans{p}, d.Down(r))
	want := Tally{Devices: 1, All: 1000 * minute, Measured: 700 * minute, Down: 32 * minute, Planned: 100 * minute, Off: 100 * minute, Unwatched: 100 * minute,
		Issues: 4, Brief: 1, InPlanned: 1, Open: 1, Unacked: 2, Repair: []int64{20 * minute, 60 * minute}, Ack: []int64{4 * minute, 10 * minute}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if got.Measured+got.Planned+got.Off+got.Unwatched != got.All {
		t.Error("the parts are not the whole")
	}
	if a, ok := got.Availability(); !ok || a < 95.42 || a > 95.43 {
		t.Errorf("available for %v", a)
	}
	if got.Between() != 167*minute {
		t.Errorf("%d minutes between two issues", got.Between()/minute)
	}
	// Without leaving the quiet time out it is down in it too.
	r.Planned = false
	if got := d.Count(r, p, Spans{p}, d.Down(r)); got.Down != 82*minute || got.Measured != 800*minute || got.InPlanned != 0 || got.Issues != 5 {
		t.Errorf("with the quiet time: %+v", got)
	}
	// By any critical issue.
	r = rules()
	r.Measure = Critical
	if got := d.Count(r, p, Spans{p}, d.Down(r)); got.Down != (10+2+60+20+100)*minute {
		t.Errorf("down for %d minutes by what is critical", got.Down/minute)
	}
}

// A month is the sum of its days, whatever lies over their edges.
func TestPartsAddUp(t *testing.T) {
	r := rules()
	d := &Device{Watched: spans(3, 517, 530, 1000), Planned: spans(90, 130), Off: spans(400, 440), Issues: []Issue{
		{Code: "ssh", Critical: 95, Opened: 95, Closed: 205}, {Code: "ssh", Critical: 410, Opened: 410, Closed: 420}, {Code: "ssh", Critical: 510, Opened: 510, Closed: 540},
	}}
	r.Now, r.Brief = 1000, 0
	down := d.Down(r)
	whole := Span{0, 1000}
	all := d.Count(r, whole, Spans{whole}, down)
	var sum Tally
	for at := int64(0); at < 1000; at += 100 {
		p := Span{at, at + 100}
		t := d.Count(r, p, Spans{p}, down)
		sum.Add(&t)
	}
	sum.Devices = 1
	if !reflect.DeepEqual(sum, all) {
		t.Errorf("the parts: %+v\nthe whole: %+v", sum, all)
	}
}

// One that got worse is down from then on, and until it is better again.
func TestWorse(t *testing.T) {
	r := rules()
	r.Measure = Critical
	d := &Device{Issues: []Issue{
		{Code: "disk", Opened: 10, Critical: 50, Eased: 70, Closed: 100},
		{Code: "disk", Opened: 200, Closed: 300},
		{Code: "disk", Opened: 400, Critical: 400, Closed: 450},
	}}
	if got := d.Down(r); !reflect.DeepEqual(got, spans(50, 70, 400, 450)) {
		t.Errorf("down in %v", got)
	}
	r.Measure = Answers
	if got := d.Down(r); got != nil {
		t.Errorf("a full disk answers: %v", got)
	}
}

func TestNear(t *testing.T) {
	if got := Near(5, Span{0, 10}, Span{15, 20}, Span{26, 30}); !reflect.DeepEqual(got, spans(0, 20, 26, 30)) {
		t.Errorf("%v", got)
	}
}

func TestLasted(t *testing.T) {
	if mean, median, p90 := Lasted([]int64{10, 1000, 20, 30, 40}); mean != 220 || median != 30 || p90 != 616 {
		t.Errorf("%d %d %d", mean, median, p90)
	}
	if mean, median, p90 := Lasted(nil); mean != 0 || median != 0 || p90 != 0 {
		t.Error("of none it says something")
	}
}
