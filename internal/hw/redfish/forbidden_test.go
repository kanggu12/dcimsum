package redfish

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// The login works and the sensor resources answer 403: the account's role may not read them.
// The read goes on, the part is noted as forbidden, and nothing says the credential was refused.
func TestForbiddenPart(t *testing.T) {
	f := newFixture(t, "catfish.json")
	f.hook = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/redfish/v1/Chassis/1/Thermal" || r.URL.Path == "/redfish/v1/Chassis/1/Power" {
			answer(w, http.StatusForbidden, `{"error":{"code":"Base.1.0.InsufficientPrivilege","message":"forbidden"}}`)
			return true
		}
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res, err := New(nil).Read(ctx, f.target(), collect.Status)
	if err != nil || res == nil {
		t.Fatalf("a signed-in read with one forbidden resource failed: class %s: %v", collect.ClassOf(err), err)
	}
	if !res.Partial || res.Missing["bmc.sensors"] != "forbidden" {
		t.Fatalf("partial %v, missing %v", res.Partial, res.Missing)
	}
	if res.Facts["bmc.power_state"] == nil {
		t.Fatalf("the other parts were not read: %v", res.Facts)
	}
	f.done()
}
