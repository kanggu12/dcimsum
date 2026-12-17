package redfish

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// A link in the BMC's JSON written as "@host:port/path" is glued to the endpoint by gofish
// ("https://bmc:443" + "@other/..."), which names another host. No request with the session
// token or the password goes there; the part is read as not readable.
func TestLinkToAnotherHost(t *testing.T) {
	for _, mode := range []string{"token", "basic"} {
		t.Run(mode, func(t *testing.T) {
			var mu sync.Mutex
			var asked []string
			other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				asked = append(asked, r.URL.Path+" token="+r.Header.Get("X-Auth-Token")+" auth="+r.Header.Get("Authorization"))
				mu.Unlock()
				answer(w, 200, `{"Temperatures":[]}`)
			}))
			defer other.Close()
			f := newFixture(t, "catfish.json")
			if mode == "basic" {
				// No session service: every request carries the password.
				f.loginStatus = http.StatusNotFound
			}
			ch := f.responses["/redfish/v1/Chassis/1"]
			body := strings.Replace(string(ch.Body), `"/redfish/v1/Chassis/1/Thermal"`, `"@`+other.Listener.Addr().String()+`/redfish/v1/Chassis/1/Thermal"`, 1)
			if body == string(ch.Body) {
				t.Fatal("the fixture has no Thermal link to change")
			}
			ch.Body = []byte(body)
			f.responses["/redfish/v1/Chassis/1"] = ch
			tg := f.target()
			tg.TLS = "insecure"
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			res, err := New(nil).Read(ctx, tg, collect.Status)
			mu.Lock()
			defer mu.Unlock()
			if len(asked) > 0 {
				t.Fatalf("requests went to another host than the BMC: %v", asked)
			}
			if err != nil || res == nil || !res.Partial {
				t.Fatalf("read: %v, result %+v", err, res)
			}
		})
	}
}
