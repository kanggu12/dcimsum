package redfish

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
)

// longLog serves a log of n entries in pages, in the shape of the DMTF mockup's log entries,
// oldest or newest first, and notes which pages were asked for. Real BMC logs hold a few
// thousand entries; the mockups hold one or two, too few to see the paging.
type longLog struct {
	n, page     int
	newestFirst bool
	mu          sync.Mutex
	skips       []int
}

const logPath = "/redfish/v1/Systems/437XR1138R2/LogServices/Log1/Entries"

func (l *longLog) serve(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != logPath {
		return false
	}
	skip, _ := strconv.Atoi(r.URL.Query().Get("$skip"))
	l.mu.Lock()
	l.skips = append(l.skips, skip)
	l.mu.Unlock()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var members []map[string]any
	for i := skip; i < skip+l.page && i < l.n; i++ {
		id := i + 1
		if l.newestFirst {
			id = l.n - i
		}
		members = append(members, map[string]any{
			"@odata.id": fmt.Sprintf("%s/%d", logPath, id), "Id": strconv.Itoa(id), "Name": fmt.Sprintf("Log Entry %d", id),
			"EntryType": "SEL", "Severity": "OK", "Created": base.Add(time.Duration(id) * time.Minute).Format(time.RFC3339),
			"Message": fmt.Sprintf("event %d", id),
		})
	}
	body := map[string]any{"@odata.id": logPath, "Members": members, "Members@odata.count": l.n}
	if skip+l.page < l.n {
		body["Members@odata.nextLink"] = fmt.Sprintf("%s?$skip=%d", logPath, skip+l.page)
	}
	data, _ := json.Marshal(body)
	answer(w, http.StatusOK, string(data))
	return true
}

// asked says whether a page was asked for.
func (l *longLog) asked(skip int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, s := range l.skips {
		if s == skip {
			return true
		}
	}
	return false
}

// withTopSkip makes the fixture's service root say it can skip.
func withTopSkip(t *testing.T, f *fixture) {
	rec := f.responses["/redfish/v1/"]
	var root map[string]any
	if err := json.Unmarshal(rec.Body, &root); err != nil {
		t.Fatal(err)
	}
	root["ProtocolFeaturesSupported"].(map[string]any)["TopSkipQuery"] = true
	rec.Body, _ = json.Marshal(root)
	f.responses["/redfish/v1/"] = rec
}

func TestEventLogNewestEnd(t *testing.T) {
	cases := []struct {
		name        string
		newestFirst bool
		topSkip     bool
		// Pages that must and must not be asked for.
		asked, skipped []int
	}{
		// Oldest first, and the service can skip: straight to the newest 200.
		{"oldest first with skip", false, true, []int{0, 250, 400}, []int{50, 200}},
		// Oldest first without skip: every page, the newest kept.
		{"oldest first without skip", false, false, []int{0, 50, 400}, nil},
		// Newest first: the first 200 are the newest; the rest is not read.
		{"newest first", true, false, []int{0, 150}, []int{200, 400}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t, "rackmount1.json")
			if c.topSkip {
				withTopSkip(t, f)
			}
			l := &longLog{n: 450, page: 50, newestFirst: c.newestFirst}
			f.hook = l.serve
			res := read(t, f.target(), collect.Full)
			rows := table(res, "bmc.sel")
			if len(rows) != 200 {
				t.Fatalf("%d events, want 200", len(rows))
			}
			// Newest first: 450 down to 251.
			if rows[0]["id"] != "450" || rows[199]["id"] != "251" {
				t.Errorf("events run from %v to %v", rows[0]["id"], rows[199]["id"])
			}
			for _, s := range c.asked {
				if !l.asked(s) {
					t.Errorf("page at %d not read", s)
				}
			}
			for _, s := range c.skipped {
				if l.asked(s) {
					t.Errorf("page at %d read", s)
				}
			}
			f.done()
		})
	}
}

func TestEventLogEmpty(t *testing.T) {
	f := newFixture(t, "rackmount1.json")
	f.hook = (&longLog{n: 0, page: 50}).serve
	res := read(t, f.target(), collect.Full)
	// An empty log is a fact: no events. It is not missing.
	if rows, ok := res.Facts["bmc.sel"].([]map[string]any); !ok || len(rows) != 0 {
		t.Errorf("bmc.sel = %v", res.Facts["bmc.sel"])
	}
	f.done()
}

func TestKindAndUnit(t *testing.T) {
	cases := []struct {
		readingType, units, context, name string
		kind, unit                        string
	}{
		{"Temperature", "Cel", "Intake", "Inlet", bmc.Temperature, "celsius"},
		// The DMTF mockups leave ReadingType out of temperatures.
		{"", "Cel", "CPU", "CPU1", bmc.Temperature, "celsius"},
		{"Rotational", "RPM", "Fan", "Fan 1", bmc.Fan, "rpm"},
		{"Percent", "%", "CPU", "CPU #1 Fan Speed", bmc.Fan, "percent"},
		{"Percent", "%", "Battery", "State of Health", bmc.Other, "percent"},
		{"Voltage", "V", "PowerSupply", "12V", bmc.Voltage, "volts"},
		{"Current", "A", "PowerSupply", "Input Current", bmc.Current, "amps"},
		{"Power", "W", "Chassis", "Total", bmc.Power, "watts"},
		{"EnergykWh", "kW.h", "Chassis", "Energy", bmc.Other, "kwh"},
		{"Frequency", "Hz", "PowerSupply", "Frequency", bmc.Other, "hz"},
		{"Temperature", "", "CPU", "CPU", bmc.Temperature, "celsius"},
	}
	for _, c := range cases {
		k := kindOf(c.readingType, c.units, c.context, c.name)
		if k != c.kind || unitOf(c.units, k) != c.unit {
			t.Errorf("%v: kind %s unit %s", c, k, unitOf(c.units, k))
		}
	}
}

func TestFill(t *testing.T) {
	cases := map[string][]string{
		"Fan '%1' is at %2 RPM.|Fan 'FAN1' is at 900 RPM.": {"FAN1", "900"},
		"Fan '%1' is at %2 RPM.|Fan 'FAN1' is at %2 RPM.":  {"FAN1"},
		"Done.|Done.": nil,
		"100%|100%":   {"x"},
	}
	for c, args := range cases {
		in, want, _ := strings.Cut(c, "|")
		if got := fill(in, args); got != want {
			t.Errorf("fill(%q, %v) = %q, want %q", in, args, got, want)
		}
	}
}

func TestPowerAndHealthWords(t *testing.T) {
	for in, want := range map[string]string{"On": "on", "Off": "off", "PoweringOn": "on", "PoweringOff": "on", "Paused": "on"} {
		if got := powerWord(in); got != want {
			t.Errorf("powerWord(%s) = %s", in, got)
		}
	}
	for in, want := range map[string]string{"OK": bmc.OK, "Warning": bmc.Warning, "Critical": bmc.Critical, "": ""} {
		if got := healthOf(in); got != want {
			t.Errorf("healthOf(%s) = %s", in, got)
		}
	}
}
