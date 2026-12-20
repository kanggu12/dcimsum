package redfish

import (
	"bytes"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
)

// A list answered with "null" costs that list: the rest of the BMC is read.
func TestNullList(t *testing.T) {
	const system = "/redfish/v1/Systems/437XR1138R2"
	for _, path := range []string{"EthernetInterfaces", "LogServices", "Sensors", "SimpleStorage", "PowerSupplies", "Storage", "Managers", "Chassis"} {
		f := newFixture(t, "rackmount1.json")
		// The recorded system has no Storage, and names its manager and its chassis, so that the
		// lists of all of them are not asked for: told otherwise here.
		for uri, r := range f.responses {
			if !strings.HasPrefix(uri, "/redfish/v1/Systems?") {
				continue
			}
			switch path {
			case "Storage":
				r.Body = bytes.Replace(r.Body, []byte(`"SimpleStorage"`), []byte(`"Storage":{"@odata.id":"`+system+`/Storage"},"SimpleStorage"`), 1)
			case "Managers":
				r.Body = bytes.Replace(r.Body, []byte(`"ManagedBy"`), []byte(`"NotManagedBy"`), 1)
			case "Chassis":
				r.Body = bytes.Replace(r.Body, []byte(`"Chassis"`), []byte(`"NotChassis"`), 1)
			}
			f.responses[uri] = r
		}
		// By the path alone: what is asked for ends with ?$expand=.
		var nulls atomic.Int64
		f.hook = func(w http.ResponseWriter, r *http.Request) bool {
			if r.Method != http.MethodGet || !strings.HasSuffix(strings.TrimSuffix(r.URL.Path, "/"), "/"+path) {
				return false
			}
			nulls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte("null"))
			return true
		}
		res := read(t, f.target(), collect.Full)
		if nulls.Load() == 0 {
			t.Errorf("%s was not asked for: nothing was tried", path)
		}
		if res.Facts["bmc.power_state"] == nil || res.Facts["bmc.system.serial"] == nil {
			t.Errorf("%s null: the rest was lost: %v", path, res.Facts)
		}
	}
}

// An answer with more in it than any BMC has to say is refused before anything is made of it,
// and a list whose next page never ends is left after a while; the rest is read.
func TestTooMuch(t *testing.T) {
	f := newFixture(t, "rackmount1.json")
	huge := []byte(`{"Members":[` + strings.Repeat("{},", 400_000) + `{}]}`)
	f.hook = func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, "/EthernetInterfaces") {
			return false
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(huge)
		return true
	}
	res := read(t, f.target(), collect.Full)
	if res.Facts["bmc.system.serial"] == nil || !res.Partial {
		t.Fatalf("partial %v: %v", res.Partial, res.Facts["bmc.system.serial"])
	}
	pages := 0
	f.hook = func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, "/EthernetInterfaces") {
			return false
		}
		pages++
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"Members":[],"Members@odata.nextLink":"` + r.URL.Path + `?page=` + strings.Repeat("1", pages%7+1) + `"}`))
		return true
	}
	read(t, f.target(), collect.Full)
	if pages > maxReplies {
		t.Fatalf("%d pages were asked for", pages)
	}
}

// Rounding never makes a number infinite.
func TestRoundHuge(t *testing.T) {
	if v := bmc.Round(1e307); v != 1e307 {
		t.Fatal(v)
	}
	if v := bmc.Round(12.34567); v != 12.346 {
		t.Fatal(v)
	}
}

// A scan asks many addresses at once, and whatever answers has not been signed in to: an answer far
// larger than a service root is not read to its end.
func TestLookReadsLittle(t *testing.T) {
	f := newFixture(t, "rackmount1.json")
	if s, err := New(nil).Look(t.Context(), f.target().Address, nil); err != nil || s == nil {
		t.Fatalf("a BMC was not seen: %v, %v", s, err)
	}
	// The handler may still write when the read has had enough.
	var sent atomic.Int64
	f.hook = func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"RedfishVersion":"1.9.0","Vendor":"`))
		block := []byte(strings.Repeat("x", 64<<10))
		for range 1024 {
			n, err := w.Write(block)
			if sent.Add(int64(n)); err != nil {
				break
			}
		}
		w.Write([]byte(`"}`))
		return true
	}
	s, err := New(nil).Look(t.Context(), f.target().Address, nil)
	if s != nil || err != nil {
		t.Errorf("64 MB of an answer gave %v, %v", s, err)
	}
	// What was written beyond the limit is what the sockets held.
	if n := sent.Load(); n > 32<<20 {
		t.Errorf("%d bytes were taken", n)
	}
}
