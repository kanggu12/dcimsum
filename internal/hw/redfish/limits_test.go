package redfish

import (
	"net/http"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
)

// A list answered with "null" costs that list: the rest of the BMC is read.
func TestNullList(t *testing.T) {
	for _, path := range []string{"EthernetInterfaces", "LogServices", "Sensors", "SimpleStorage", "Storage", "PowerSupplies"} {
		f := newFixture(t, "rackmount1.json")
		for uri, r := range f.responses {
			if strings.HasSuffix(uri, "/"+path) {
				r.Body = []byte("null")
				f.responses[uri] = r
			}
		}
		res := read(t, f.target(), collect.Full)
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
