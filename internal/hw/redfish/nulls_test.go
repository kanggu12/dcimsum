package redfish

import (
	"compress/gzip"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// A list of nulls is small on the wire and large once it is read: 12 KB of them, compressed, were
// 1.6 million sensors. The part is left out and the rest of the BMC is read.
func TestListOfNullsIsNotRead(t *testing.T) {
	f := newFixture(t, "rackmount1.json")
	nulls := strings.TrimSuffix(strings.Repeat("null,", 800_000), ",")
	f.hook = func(w http.ResponseWriter, r *http.Request) bool {
		p := strings.TrimSuffix(r.URL.Path, "/")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(p, "/Sensors"):
			w.Write([]byte(`{"Members":[]}`))
		case strings.HasSuffix(p, "/Thermal"):
			w.Header().Set("Content-Encoding", "gzip")
			g := gzip.NewWriter(w)
			g.Write([]byte(`{"Temperatures":[` + nulls + `],"Fans":[` + nulls + `]}`))
			g.Close()
		default:
			w.Header().Del("Content-Type")
			return false
		}
		return true
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	res, err := New(nil).Read(ctx, f.target(), collect.Full)
	if res == nil {
		t.Fatalf("nothing was read: %v", err)
	}
	rows, _ := res.Facts["bmc.sensors"].([]map[string]any)
	if !res.Partial || len(rows) > maxObjects || res.Facts["bmc.system.serial"] == nil {
		t.Errorf("partial %v, %d sensors, serial %v", res.Partial, len(rows), res.Facts["bmc.system.serial"])
	}
}
