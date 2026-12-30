package example

import (
	"testing"
	"time"
)

// The main meter says more than the machines draw, by as much as a small server room does, and the bills are of what it
// would have said: of eleven months one after the other, warm ones over cold ones.
func TestMainMeter(t *testing.T) {
	w, _ := world(t)
	now := time.Date(2027, 3, 1, 0, 30, 0, 0, time.FixedZone("KST", 9*3600))
	machines := 0.0
	for _, m := range w.kinds {
		machines += m.watts(now)
	}
	if ratio := w.siteWatts(now) / machines; ratio < 1.2 || ratio > 1.5 {
		t.Errorf("the site takes %.2f times what its machines draw", ratio)
	}
	bills := w.Bills(now)
	if len(bills) != 11 || bills[0].Month != "2026-04" || bills[10].Month != "2027-02" {
		t.Fatalf("%+v", bills)
	}
	by := map[string]float64{}
	for _, b := range bills {
		if by[b.Month] = b.KWh; b.KWh <= 0 || b.Cost < b.KWh*0.15 || b.Cost > b.KWh*0.19 {
			t.Errorf("%+v", b)
		}
	}
	// Of 31 days both.
	if by["2026-07"] <= by["2026-12"] {
		t.Errorf("July %v, December %v", by["2026-07"], by["2026-12"])
	}
}
