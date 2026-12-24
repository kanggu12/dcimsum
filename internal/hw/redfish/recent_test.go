package redfish

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// asks are the requests a fixture got since the last call, sessions left out.
func (f *fixture) asks() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, r := range f.requests {
		if !strings.Contains(r, "/Sessions") {
			out = append(out, r)
		}
	}
	f.requests = nil
	return out
}

// TestShortReadAsksForNewEntriesOnly: a BMC is asked for its log every few minutes, by one question for whether
// it changed. Only when it did are entries read, and where the log is kept is found once.
func TestShortReadAsksForNewEntriesOnly(t *testing.T) {
	f := newFixture(t, "rackmount1.json")
	entries := []map[string]any{{"@odata.id": logPath + "/1", "Id": "1", "Name": "Log Entry 1", "Severity": "OK", "Created": "2026-12-01T00:00:00Z", "Message": "one"}}
	var log struct{ whole, one int }
	f.hook = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/redfish/v1/" || r.URL.Path == "/redfish/v1" {
			// A service that takes $top and $skip, as those of most makers do.
			var root map[string]any
			for _, uri := range []string{"/redfish/v1/", "/redfish/v1"} {
				json.Unmarshal(f.responses[uri].Body, &root)
			}
			root["ProtocolFeaturesSupported"].(map[string]any)["TopSkipQuery"] = true
			b, _ := json.Marshal(root)
			answer(w, http.StatusOK, string(b))
			return true
		}
		if r.URL.Path != logPath {
			return false
		}
		members := entries
		if r.URL.Query().Get("$top") == "1" {
			log.one++
			members = entries[:1]
		} else {
			log.whole++
		}
		b, _ := json.Marshal(map[string]any{"@odata.id": logPath, "Members": members, "Members@odata.count": len(entries)})
		answer(w, http.StatusOK, string(b))
		return true
	}
	r := New(nil)
	status := func() *collect.Result {
		t.Helper()
		res, err := r.Read(context.Background(), f.target(), collect.Status)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := status(); len(res.Events) != 1 || log.whole != 1 {
		t.Fatalf("first: %d entries, the log read %d times, asked %v", len(res.Events), log.whole, f.asks())
	}
	f.asks()
	if res := status(); len(res.Events) != 0 || log.whole != 1 || log.one != 2 {
		t.Fatalf("nothing new: %d entries, the log read %d times and asked %d times", len(res.Events), log.whole, log.one)
	}
	again := f.asks()
	roots := 0
	for _, a := range again {
		if strings.HasSuffix(strings.TrimSuffix(a, "/"), "/redfish/v1") {
			roots++
		}
		if strings.Contains(a, "LogServices") && !strings.Contains(a, "$top=1") && !strings.Contains(a, "%24top=1") {
			t.Errorf("asked again for %s", a)
		}
	}
	if roots != 1 {
		t.Errorf("the service root was asked for %d times", roots)
	}
	t.Logf("a short read with nothing new asks %d questions: %v", len(again), again)
	entries = append([]map[string]any{{"@odata.id": logPath + "/2", "Id": "2", "Name": "Log Entry 2", "Severity": "Critical", "Created": "2026-12-02T00:00:00Z", "Message": "two"}}, entries...)
	if res := status(); len(res.Events) != 2 || res.Events[0].ID != "2" || log.whole != 2 {
		t.Fatalf("one more: %v, the log read %d times", res.Events, log.whole)
	}
	f.done()
}

// TestShortReadLeavesASlowLogAlone: a BMC that cannot be asked how long its log is sends all of it each time,
// and is asked for it every quarter of an hour, or at once when the machine is in another state.
func TestShortReadLeavesASlowLogAlone(t *testing.T) {
	f := newFixture(t, "catfish.json")
	n := 0
	state := "On"
	f.hook = func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case strings.HasSuffix(r.URL.Path, "/Entries"):
			n++
		case state != "On" && strings.Contains(string(f.responses[r.URL.RequestURI()].Body), `"PowerState": "On"`):
			answer(w, http.StatusOK, strings.ReplaceAll(string(f.responses[r.URL.RequestURI()].Body), `"PowerState": "On"`, `"PowerState": "`+state+`"`))
			return true
		}
		return false
	}
	r := New(nil)
	// Its log comes in two pages.
	for i, want := range []int{2, 2, 4} {
		if i == 2 {
			state = "Off"
		}
		if _, err := r.Read(context.Background(), f.target(), collect.Status); err != nil {
			t.Fatal(err)
		}
		if n != want {
			t.Fatalf("read %d: the log was asked for %d times, want %d", i+1, n, want)
		}
	}
	// Long after, it is read again.
	for k, m := range r.marks.at {
		m.read = time.Now().Add(-logAnyway)
		r.marks.at[k] = m
	}
	if _, err := r.Read(context.Background(), f.target(), collect.Status); err != nil || n != 6 {
		t.Fatalf("a quarter of an hour later: %v, asked for %d times", err, n)
	}
}

// TestLaterReadsGoOnWithTheTLSSession: the second read of a BMC takes up the session of the first, which spares it
// a signature, and holds the certificate against the trusted one all the same.
func TestLaterReadsGoOnWithTheTLSSession(t *testing.T) {
	f := newFixture(t, "catfish.json")
	var mu sync.Mutex
	var resumed []bool
	f.hook = func(_ http.ResponseWriter, r *http.Request) bool {
		mu.Lock()
		defer mu.Unlock()
		resumed = append(resumed, r.TLS.DidResume)
		return false
	}
	r := New(nil)
	pins := newPins()
	tg := f.target()
	tg.Pins = pins
	for i := range 2 {
		if _, err := r.Read(context.Background(), tg, collect.Status); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		if last := resumed[len(resumed)-1]; last != (i == 1) {
			t.Errorf("read %d: resumed %v", i+1, last)
		}
		mu.Unlock()
	}
	// Another certificate is trusted for the address since: the session of the old one is no way around it.
	other := newPins()
	other.Check(context.Background(), "127.0.0.1", f.srv.Listener.Addr().(*net.TCPAddr).Port, newFixtureOwnCert(t, "catfish.json").srv.Certificate())
	tg.Pins = other
	_, err := r.Read(context.Background(), tg, collect.Status)
	if c := collect.ClassOf(err); c != collect.TLSPinChanged {
		t.Fatalf("with another certificate trusted: %v (%s)", err, c)
	}
}

// TestRecentAfterAFailure: entries that a BMC was too busy to give are asked for again at the next read.
func TestRecentAfterAFailure(t *testing.T) {
	f := newFixture(t, "rackmount1.json")
	entry := func(id, msg string) map[string]any {
		return map[string]any{"@odata.id": logPath + "/" + id, "Id": id, "Name": "Log Entry " + id, "Severity": "Critical", "Created": "2026-12-0" + id + "T00:00:00Z", "Message": msg}
	}
	entries := []map[string]any{entry("1", "one")}
	fail, whole := false, 0
	f.hook = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/redfish/v1/" || r.URL.Path == "/redfish/v1" {
			var root map[string]any
			for _, uri := range []string{"/redfish/v1/", "/redfish/v1"} {
				json.Unmarshal(f.responses[uri].Body, &root)
			}
			root["ProtocolFeaturesSupported"].(map[string]any)["TopSkipQuery"] = true
			b, _ := json.Marshal(root)
			answer(w, http.StatusOK, string(b))
			return true
		}
		if r.URL.Path != logPath {
			return false
		}
		members := entries
		if r.URL.Query().Get("$top") == "1" {
			members = entries[:1]
		} else {
			whole++
			if fail {
				answer(w, http.StatusInternalServerError, `{"error":{"code":"Base.1.0.GeneralError","message":"busy"}}`)
				return true
			}
		}
		b, _ := json.Marshal(map[string]any{"@odata.id": logPath, "Members": members, "Members@odata.count": len(entries)})
		answer(w, http.StatusOK, string(b))
		return true
	}
	r := New(nil)
	status := func() *collect.Result {
		t.Helper()
		res, err := r.Read(context.Background(), f.target(), collect.Status)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	status()
	entries = append([]map[string]any{entry("2", "Uncorrectable ECC")}, entries...)
	fail = true
	if res := status(); len(res.Events) != 0 {
		t.Fatalf("%v", res.Events)
	}
	fail = false
	if res := status(); len(res.Events) != 2 {
		t.Errorf("%d entries at the read after the failure", len(res.Events))
	}
	if res := status(); len(res.Events) != 0 || whole != 3 {
		t.Errorf("then %d entries, asked for them %d times in all", len(res.Events), whole)
	}
}
