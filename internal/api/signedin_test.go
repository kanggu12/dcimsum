package api

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// saw is a run of a device that told these facts.
func (e *env) saw(id int64, obs *store.Observation) {
	e.t.Helper()
	ctx := context.Background()
	if err := e.srv.store.Write(ctx, func(tx *sql.Tx) error {
		run, err := e.srv.store.StartRun(ctx, tx, id, "ssh", "full", nil)
		if err != nil {
			return err
		}
		obs.Owned = func(string) bool { return true }
		return e.srv.store.FinishRun(ctx, tx, run, id, "ssh", obs, "ok", "", "", 1)
	}); err != nil {
		e.t.Fatal(err)
	}
}

// TestSignedIn: who is signed in is told of many devices at once, each person once, and only to
// those who may give orders; the same names are kept from a viewer in the facts.
func TestSignedIn(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	id := func(name string) int64 {
		return int64(a.do("POST", "/devices", map[string]any{"name": name, "kind": "server"}).want(t, 201).body["id"].(float64))
	}
	busy, idle, unread := id("cn01"), id("cn02"), id("cn03")
	session := func(n int, user string) map[string]any {
		return map[string]any{"session": fmt.Sprint(n), "user": user, "terminal": "pts/0", "from": "198.51.100.7", "since": "2026-12-20T10:00:00Z", "service": "sshd"}
	}
	e.saw(busy, &store.Observation{Facts: map[string]any{"sessions.signed_in": []any{session(1, "lee"), session(2, "kim"), session(3, "lee")}}})
	e.saw(idle, &store.Observation{Facts: map[string]any{"sessions.signed_in": []any{}}})
	ask := map[string]any{"device_ids": []int64{idle, unread, busy, busy}}
	r := a.do("POST", "/power/signed-in", ask).want(t, 200)
	items := r.body["items"].([]any)
	if len(items) != 2 || !strings.Contains(string(r.raw), `"users":["kim","lee"],"sessions":3`) || !strings.Contains(string(r.raw), `"users":[],"sessions":0`) {
		t.Fatalf("signed in: %s", r.raw)
	}
	a.do("POST", "/power/signed-in", map[string]any{"device_ids": []int64{}}).want(t, 422)

	v := e.user(a, "vera", "viewer")
	v.do("POST", "/power/signed-in", ask).want(t, 403)
	raw := string(v.do("GET", fmt.Sprintf("/devices/%d/facts", busy), nil).want(t, 200).raw)
	if strings.Contains(raw, "kim") || strings.Contains(raw, "198.51.100.7") || !strings.Contains(raw, "pts/0") {
		t.Errorf("a viewer gets %s", raw)
	}
}

// TestConnectInfiniBand: of many links recorded in one request, one over InfiniBand is a cable of that
// kind and the others are of the kind asked for.
func TestConnectInfiniBand(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	id := func(name, kind string) int64 {
		return int64(a.do("POST", "/devices", map[string]any{"name": name, "kind": kind}).want(t, 201).body["id"].(float64))
	}
	ib, leaf, gpu := id("ib-01", "switch"), id("leaf-01", "switch"), id("gpu01", "server")
	e.saw(gpu, &store.Observation{Facts: map[string]any{"os.kernel": "6.12"},
		Neighbors:   []model.ObservedNeighbor{{LocalPort: "eth0", SystemName: "leaf-01", PortID: "Ethernet1"}},
		IBNeighbors: []model.ObservedNeighbor{{LocalPort: "ib0", LocalAlias: "mlx5_0/1", SystemName: "ib-01", PortID: "5", ChassisID: "0x0000000000200000"}}})
	r := a.do("GET", "/cables/links", nil).want(t, 200)
	var links []any
	for _, x := range r.body["items"].([]any) {
		l := x.(map[string]any)
		pair := map[string]any{"a": map[string]any{"device_id": gpu, "port": l["a"].(map[string]any)["port"]}, "b": map[string]any{"device_id": leaf, "port": l["b"].(map[string]any)["port"]}}
		if l["medium"] == "infiniband" {
			pair["kind"], pair["b"].(map[string]any)["device_id"] = "infiniband", ib
		}
		links = append(links, pair)
	}
	if len(links) != 2 {
		t.Fatalf("links: %s", r.raw)
	}
	a.do("POST", "/cables/connect", map[string]any{"kind": "dac", "links": links}).want(t, 200)
	kinds := map[string]string{}
	for _, x := range a.do("GET", "/cables", nil).want(t, 200).body["items"].([]any) {
		c := x.(map[string]any)
		kinds[c["a"].(map[string]any)["port"].(string)] = c["kind"].(string)
	}
	if kinds["eth0"] != "dac" || kinds["ib0"] != "infiniband" {
		t.Errorf("kinds: %v", kinds)
	}
	ports := a.do("GET", fmt.Sprintf("/devices/%d/ports", ib), nil).want(t, 200)
	if !strings.Contains(string(ports.raw), `"state":"matches"`) || !strings.Contains(string(ports.raw), `"medium":"infiniband"`) {
		t.Errorf("the switch's ports: %s", ports.raw)
	}
}
