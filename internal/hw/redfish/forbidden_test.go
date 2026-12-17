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

// A BMC with no session service gets the password with every request, and no login says first
// whether it is right. Some answer a wrong one with 403: before any request signed with it was
// answered, that is the credential refused, and counted as such (three in a row pause the
// device, so that the BMC does not lock the account), not a part the role may not read.
func TestBasicAuthWrongPassword403(t *testing.T) {
	f := newFixture(t, "catfish.json")
	f.loginStatus = http.StatusNotFound
	f.hook = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodGet || r.URL.Path == "/redfish/v1/" || r.URL.Path == "/redfish/v1" {
			return false
		}
		if _, pass, ok := r.BasicAuth(); ok && pass != fxPass {
			answer(w, http.StatusForbidden, `{"error":{"code":"Base.1.0.InsufficientPrivilege","message":"forbidden"}}`)
			return true
		}
		return false
	}
	tg := f.target()
	tg.Password = "not-the-password"
	for _, scope := range []collect.BMCScope{collect.Status, collect.Full} {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		res, err := New(nil).Read(ctx, tg, scope)
		cancel()
		if collect.ClassOf(err) != collect.AuthFailed {
			t.Fatalf("scope %v: class %q, err %v, result %+v", scope, collect.ClassOf(err), err, res)
		}
	}
}

// The same BMC with the right password: once a signed request was answered, a 403 for one part
// is that part, as with a session.
func TestBasicAuthForbiddenPart(t *testing.T) {
	f := newFixture(t, "catfish.json")
	f.loginStatus = http.StatusNotFound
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
		t.Fatalf("a read with one forbidden resource failed: class %s: %v", collect.ClassOf(err), err)
	}
	if !res.Partial || res.Missing["bmc.sensors"] != "forbidden" || res.Facts["bmc.power_state"] == nil {
		t.Fatalf("partial %v, missing %v, facts %v", res.Partial, res.Missing, res.Facts)
	}
}
