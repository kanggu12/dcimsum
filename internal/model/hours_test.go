package model

import (
	"testing"
	"time"
)

// The hours of a channel that begin while the clocks are set forward begin as they have been, and not a day later: counted minute
// by minute it is the same.
func TestHoursAsTheClocksAreSet(t *testing.T) {
	for zone, day := range map[string]string{"America/New_York": "2027-03-13", "Europe/Berlin": "2027-03-27", "Asia/Seoul": "2027-03-13", "America/Santiago": "2027-09-04"} {
		in, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		from, err := time.ParseInLocation("2006-01-02 15:04", day+" 12:00", in)
		if err != nil {
			t.Fatal(err)
		}
		to := from.Add(48 * time.Hour)
		for _, h := range [][2]string{{"02:00", "05:00"}, {"02:30", "06:00"}, {"02:10", "02:40"}, {"00:00", "01:30"}, {"00:20", "04:00"}, {"01:45", "03:15"}, {"22:00", "02:30"}} {
			a := AlertHours{Days: []int64{1, 2, 3, 4, 5, 6, 7}, From: h[0], To: h[1]}
			var want time.Time
			for at := from; at.Before(to); at = at.Add(time.Minute) {
				if a.On(at) {
					want = at
					break
				}
			}
			got, ok := a.First(from, to, false)
			if !ok || !got.Equal(want) {
				t.Errorf("%s %s-%s: %v %v, and counted %v", zone, h[0], h[1], got, ok, want)
			}
		}
	}
}
