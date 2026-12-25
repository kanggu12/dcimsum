package api

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/kanggu12/dcimsum/internal/gateway"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// madeHub takes the connections of gateways and holds them until it is told to drop them.
type madeHub struct {
	mu      sync.Mutex
	links   []net.Conn
	from    []string
	dropped []int64
}

func (h *madeHub) Serve(_ context.Context, _ int64, _, from string, conn net.Conn) {
	h.mu.Lock()
	h.links, h.from = append(h.links, conn), append(h.from, from)
	h.mu.Unlock()
	b := make([]byte, 1)
	for {
		if _, err := conn.Read(b); err != nil {
			return
		}
	}
}

func (h *madeHub) Drop(id int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.dropped = append(h.dropped, id)
	for _, c := range h.links {
		c.Close()
	}
}

func (h *madeHub) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.links)
}

// dialLink connects as a gateway does, and gives the status when it is refused.
func (e *env) dialLink(token string) (*websocket.Conn, int) {
	c, res, err := websocket.Dial(e.t.Context(), "ws"+strings.TrimPrefix(e.ts.URL, "http")+"/gateway/link", &websocket.DialOptions{
		Subprotocols: []string{gateway.Protocol}, HTTPHeader: http.Header{"Authorization": {"Bearer " + token}}})
	if err != nil {
		if res == nil {
			e.t.Fatal(err)
		}
		return nil, res.StatusCode
	}
	e.t.Cleanup(func() { c.CloseNow() })
	return c, 101
}

// A gateway is added, given a token once, let in by it alone and cut off when it gets another.
func TestGateways(t *testing.T) {
	e := newEnv(t)
	hub := &madeHub{}
	e.srv.gateways = hub
	a := e.setup()
	o := e.user(a, "otto", "operator")
	in := map[string]any{"name": "Busan", "description": "the hall by the sea"}
	o.do("POST", "/gateways", in).want(t, 403)
	g := a.do("POST", "/gateways", in).want(t, 201)
	id := int64(g.body["id"].(float64))
	if g.body["linked"] != false || g.body["has_token"] != false || g.body["reads_not"] != "not_linked" || g.body["keep_reading"] != false {
		t.Errorf("%s", g.raw)
	}
	a.do("POST", "/gateways", in).want(t, 409, "taken")

	// A path begins at it, and then it is not deleted while a device is reached on it.
	p := a.do("POST", "/access-paths", map[string]any{"name": "by Busan", "gateway_id": id, "hops": []any{}}).want(t, 201)
	if p.body["gateway_name"] != "Busan" || p.body["gateway_id"] != float64(id) {
		t.Errorf("%s", p.raw)
	}
	a.do("POST", "/access-paths", map[string]any{"name": "nowhere", "hops": []any{}}).want(t, 422, "required")
	d := a.do("POST", "/devices", map[string]any{"name": "far-1", "kind": "server", "host_ip": "10.20.0.4", "access_path_id": p.body["id"]}).want(t, 201)
	if r := a.do("DELETE", fmt.Sprintf("/gateways/%d", id), nil, "If-Match", `"1"`).want(t, 409, "in_use"); !strings.Contains(string(r.raw), `"entity":"access_path"`) {
		t.Errorf("what is in the way is not said: %s", r.raw)
	}
	a.do("DELETE", fmt.Sprintf("/devices/%d", int64(d.body["id"].(float64))), nil, "If-Match", `"1"`).want(t, 204)

	// The token is in one answer, and in none of the others nor in the audit log.
	made := a.do("POST", fmt.Sprintf("/gateways/%d/token", id), nil).want(t, 201)
	token, _ := made.body["token"].(string)
	if !strings.HasPrefix(token, "dcg_") {
		t.Fatalf("%s", made.raw)
	}
	_, secret, _ := strings.Cut(strings.TrimPrefix(token, "dcg_"), "_")
	for _, path := range []string{"/gateways", fmt.Sprintf("/gateways/%d", id), "/audit?entity=gateway", "/export"} {
		if r := a.do("GET", path, nil).want(t, 200); strings.Contains(string(r.raw), secret) {
			t.Errorf("%s has the token", path)
		}
	}
	// It is no token of a user, and a user's is none of a gateway.
	script := e.client()
	script.token = token
	script.do("GET", "/devices", nil).want(t, 401)
	for _, wrong := range []string{"", "x", e.tokenOf(a, "admin").token, token[:len(token)-1] + "x", "dcg_aaaaaaaaaa_" + secret} {
		if _, status := e.dialLink(wrong); status != 401 {
			t.Errorf("%.12s is let in: %d", wrong, status)
		}
	}
	if hub.count() != 0 {
		t.Fatal("somebody is connected")
	}
	c, status := e.dialLink(token)
	if status != 101 || c.Subprotocol() != gateway.Protocol {
		t.Fatal(status)
	}
	for hub.count() == 0 {
		time.Sleep(time.Millisecond)
	}
	if hub.from[0] != "127.0.0.1" {
		t.Errorf("it comes from %q", hub.from[0])
	}
	// Another token: the connection made with the one before ends, and nothing is let in with it.
	a.do("POST", fmt.Sprintf("/gateways/%d/token", id), nil).want(t, 201)
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	if _, _, err := c.Read(ctx); err == nil || ctx.Err() != nil {
		t.Errorf("still connected: %v", err)
	}
	if _, status := e.dialLink(token); status != 401 {
		t.Errorf("the token before is let in: %d", status)
	}
	// A server that reaches no device takes none.
	e.srv.gateways = nil
	if _, status := e.dialLink(token); status != 503 {
		t.Errorf("without a hub: %d", status)
	}
	e.srv.gateways = hub
	a.do("DELETE", fmt.Sprintf("/access-paths/%v", p.body["id"]), nil, "If-Match", `"1"`).want(t, 204)
	a.do("DELETE", fmt.Sprintf("/gateways/%d", id), nil, "If-Match", a.do("GET", fmt.Sprintf("/gateways/%d", id), nil).header.Get("ETag")).want(t, 204)
	if hub.dropped[len(hub.dropped)-1] != id {
		t.Errorf("dropped %v", hub.dropped)
	}
}

// Somebody who sees everything and may change nothing is told which gateways there are and whether each is connected, and
// nothing of where they stand (what somebody of some places is told is in narrow_test.go).
func TestGatewaysForAViewer(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	id := int64(a.do("POST", "/gateways", map[string]any{"name": "Busan", "description": "secret words"}).want(t, 201).body["id"].(float64))
	now := model.Now()
	if err := e.st.Write(t.Context(), func(tx *sql.Tx) error {
		return e.st.NoteGateway(t.Context(), tx, id, &store.GatewayState{LinkedAt: &now, SeenAt: &now, Address: "203.0.113.77", Host: "secret-host", Networks: model.Tags{"10.44.0.0/16"}, Links: 1})
	}); err != nil {
		t.Fatal(err)
	}
	for who, c := range map[string]*client{"viewer": e.user(a, "vera", "viewer"), "operator": e.user(a, "otto", "operator")} {
		for _, path := range []string{"/gateways", fmt.Sprintf("/gateways/%d", id)} {
			r := string(c.do("GET", path, nil).want(t, 200).raw)
			if !strings.Contains(r, "Busan") || !strings.Contains(r, `"linked":true`) {
				t.Errorf("%s: %s", who, r)
			}
			for _, more := range []string{"secret words", "secret-host", "203.0.113.77", "10.44.0.0/16"} {
				if strings.Contains(r, more) != (who == "operator") {
					t.Errorf("%s and %q: %s", who, more, r)
				}
			}
		}
	}
}

// The devices behind a gateway are found by it, are given its path in one go, also to their BMCs, and are taken off it so.
func TestDevicesBehindAGateway(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	id := func(r reply) int64 { return int64(r.body["id"].(float64)) }
	path := func(name string, gateway any, hops ...any) int64 {
		if hops == nil {
			hops = []any{}
		}
		return id(a.do("POST", "/access-paths", map[string]any{"name": name, "gateway_id": gateway, "hops": hops}).want(t, 201))
	}
	busan := id(a.do("POST", "/gateways", map[string]any{"name": "Busan"}).want(t, 201))
	seoul := id(a.do("POST", "/gateways", map[string]any{"name": "Seoul"}).want(t, 201))
	cred := id(a.do("POST", "/credentials", map[string]any{"name": "jump", "kind": "ssh_password", "username": "ops", "secret": "x"}).want(t, 201))
	straight, inner := path("by Busan", busan), path("inner Busan", busan, map[string]any{"host": "10.20.0.1", "credential_id": cred})
	other := path("by Seoul", seoul)
	var items []any
	for i := range 4 {
		d := a.do("POST", "/devices", map[string]any{"name": fmt.Sprintf("n%d", i), "kind": "server", "host_ip": fmt.Sprintf("10.20.0.%d", 10+i), "bmc_address": fmt.Sprintf("10.20.1.%d", 10+i)}).want(t, 201)
		items = append(items, map[string]any{"id": d.body["id"], "version": d.body["version"]})
	}
	// bulk changes some of them, by their versions now.
	bulk := func(set map[string]any, which ...int) {
		t.Helper()
		var some []any
		for _, i := range which {
			some = append(some, items[i])
		}
		r := a.do("POST", "/devices/bulk", map[string]any{"items": some, "set": set}).want(t, 200)
		for n, x := range r.body["items"].([]any) {
			items[which[n]] = map[string]any{"id": x.(map[string]any)["id"], "version": x.(map[string]any)["after"].(map[string]any)["version"]}
		}
	}
	found := func(q, want string) {
		t.Helper()
		var names []string
		r := a.do("GET", "/devices?sort=name&"+q, nil).want(t, 200)
		for _, x := range r.body["items"].([]any) {
			names = append(names, x.(map[string]any)["name"].(string))
		}
		if got := strings.Join(names, " "); got != want || r.body["total"] != float64(len(names)) {
			t.Errorf("%s: %q of %v, and not %q", q, got, r.body["total"], want)
		}
	}
	bulk(map[string]any{"access_path_id": straight}, 0)
	bulk(map[string]any{"access_path_id": inner, "bmc_access_path_id": straight}, 1)
	bulk(map[string]any{"bmc_access_path_id": other}, 2)
	found(fmt.Sprintf("access_path=%d", straight), "n0 n1")
	found(fmt.Sprintf("access_path=%d", inner), "n1")
	found(fmt.Sprintf("gateway=%d", busan), "n0 n1")
	found(fmt.Sprintf("gateway=%d", seoul), "n2")
	found(fmt.Sprintf("gateway=%d&access_path=%d", seoul, straight), "")
	found("gateway=0", "n0 n1 n2 n3")
	// 0 takes the BMC off its path, and leaves the way to the machine as it is.
	bulk(map[string]any{"bmc_access_path_id": 0}, 1, 2)
	found(fmt.Sprintf("access_path=%d", straight), "n0")
	found(fmt.Sprintf("gateway=%d", busan), "n0 n1")
	found(fmt.Sprintf("gateway=%d", seoul), "")
}

// The path that was made with a gateway takes its new name, whoever gives it. One that has a name of its own, goes on to a
// host or would take the name of another stays as it is.
func TestGatewayRenamesItsPath(t *testing.T) {
	e := newEnv(t)
	e.srv.gateways = &madeHub{}
	a := e.setup()
	id := func(r reply) int64 { return int64(r.body["id"].(float64)) }
	g := id(a.do("POST", "/gateways", map[string]any{"name": "Plant 2"}).want(t, 201))
	path := func(name string, hops ...any) int64 {
		return id(a.do("POST", "/access-paths", map[string]any{"name": name, "gateway_id": g, "hops": append([]any{}, hops...)}).want(t, 201))
	}
	cred := id(a.do("POST", "/credentials", map[string]any{"name": "jump", "kind": "ssh_password", "username": "ops", "secret": "x"}).want(t, 201))
	own, other := path("Plant 2"), path("Behind the plant", map[string]any{"host": "10.20.0.1", "credential_id": cred})
	names := func() string {
		return fmt.Sprint(a.do("GET", fmt.Sprintf("/access-paths/%d", own), nil).want(t, 200).body["name"], ", ", a.do("GET", fmt.Sprintf("/access-paths/%d", other), nil).want(t, 200).body["name"])
	}
	version := 1
	call := func(name string) {
		t.Helper()
		version = int(a.do("PUT", fmt.Sprintf("/gateways/%d", g), map[string]any{"name": name, "description": "in the cage"}, "If-Match", fmt.Sprintf(`"%d"`, version)).want(t, 200).body["version"].(float64))
	}
	call("Plant 2")
	if r := a.do("GET", fmt.Sprintf("/access-paths/%d", own), nil); r.body["version"] != 1.0 {
		t.Errorf("a change of the notes changed the path: %s", r.raw)
	}
	call("plant 2")
	if got := names(); got != "plant 2, Behind the plant" {
		t.Errorf("written in small letters: %s", got)
	}
	call("Plant 2, management")
	if got := names(); got != "Plant 2, management, Behind the plant" {
		t.Errorf("renamed: %s", got)
	}
	log := string(a.do("GET", "/audit?action=update", nil).want(t, 200).raw)
	if strings.Count(log, `"entity":"access_path"`) != 2 || !strings.Contains(log, `"action":"access_path.update"`) {
		t.Errorf("the audit log: %s", log)
	}
	// The name is taken by another path: both stay.
	call("Behind the plant")
	if got := names(); got != "Plant 2, management, Behind the plant" {
		t.Errorf("a name that is taken: %s", got)
	}
	// Its name is its own by now, and the other one has the name of the gateway and goes on to a host.
	call("Plant 3")
	if got := names(); got != "Plant 2, management, Behind the plant" {
		t.Errorf("paths with a name of their own: %s", got)
	}
}

// A gateway that nothing is reached through goes with the path that was made for it, and one whose path has more to it is
// not taken away by the way.
func TestGatewayGoesWithItsPath(t *testing.T) {
	e := newEnv(t)
	e.srv.gateways = &madeHub{}
	a := e.setup()
	id := func(r reply) int64 { return int64(r.body["id"].(float64)) }
	g := id(a.do("POST", "/gateways", map[string]any{"name": "Busan"}).want(t, 201))
	own := id(a.do("POST", "/access-paths", map[string]any{"name": "Busan", "gateway_id": g, "hops": []any{}}).want(t, 201))
	cred := id(a.do("POST", "/credentials", map[string]any{"name": "jump", "kind": "ssh_password", "username": "ops", "secret": "x"}).want(t, 201))
	inner := id(a.do("POST", "/access-paths", map[string]any{"name": "inner", "gateway_id": g, "hops": []any{map[string]any{"host": "10.20.0.1", "credential_id": cred}}}).want(t, 201))
	r := a.do("DELETE", fmt.Sprintf("/gateways/%d", g), nil, "If-Match", `"1"`).want(t, 409, "in_use")
	if s := string(r.raw); !strings.Contains(s, `"name":"inner"`) || strings.Contains(s, `"name":"Busan"`) {
		t.Errorf("%s", s)
	}
	a.do("GET", fmt.Sprintf("/access-paths/%d", own), nil).want(t, 200)
	a.do("DELETE", fmt.Sprintf("/access-paths/%d", inner), nil, "If-Match", `"1"`).want(t, 204)
	a.do("DELETE", fmt.Sprintf("/gateways/%d", g), nil, "If-Match", `"1"`).want(t, 204)
	a.do("GET", fmt.Sprintf("/access-paths/%d", own), nil).want(t, 404)
	// Both are in the audit log.
	log := string(a.do("GET", "/audit?action=delete", nil).want(t, 200).raw)
	if strings.Count(log, `"entity":"access_path"`) != 2 || !strings.Contains(log, `"entity":"gateway"`) {
		t.Errorf("%s", log)
	}
}

// Somebody of one room is told of a gateway that a device there is reached through whether it has a token, as everybody
// is who sees it, and nothing of the token.
func TestGatewayTokenForSomebodyOfARoom(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	id := func(r reply) int64 { return int64(r.body["id"].(float64)) }
	g := id(a.do("POST", "/gateways", map[string]any{"name": "Busan"}).want(t, 201))
	p := id(a.do("POST", "/access-paths", map[string]any{"name": "Busan", "gateway_id": g, "hops": []any{}}).want(t, 201))
	site := id(a.do("POST", "/sites", map[string]any{"name": "Busan"}).want(t, 201))
	room := id(a.do("POST", "/rooms", map[string]any{"name": "R1", "site_id": site, "width_mm": 9000, "depth_mm": 9000}).want(t, 201))
	rack := id(a.do("POST", "/racks", map[string]any{"name": "A1", "room_id": room, "height_u": 42, "width_mm": 600, "depth_mm": 1000, "x_mm": 1000, "y_mm": 1000}).want(t, 201))
	a.do("POST", "/devices", map[string]any{"name": "n1", "kind": "server", "host_ip": "10.20.0.10", "access_path_id": p, "rack_id": rack, "position_u": 1, "height_u": 1}).want(t, 201)
	a.do("POST", "/users", map[string]any{"username": "rita", "password": "a long password", "role": "operator", "everywhere": false, "places": []any{map[string]any{"room_id": room, "role": "operator"}}}).want(t, 201)
	c := e.client()
	c.csrf = c.do("POST", "/auth/login", map[string]any{"username": "rita", "password": "a long password"}).want(t, 200).body["csrf"].(string)
	for _, has := range []bool{false, true} {
		if has {
			a.do("POST", fmt.Sprintf("/gateways/%d/token", g), nil).want(t, 201)
		}
		for who, x := range map[string]*client{"an admin": a, "an operator of one room": c} {
			v := x.do("GET", fmt.Sprintf("/gateways/%d", g), nil).want(t, 200)
			if v.body["has_token"] != has {
				t.Errorf("%s: has_token is %v and not %v", who, v.body["has_token"], has)
			}
			if x == c && v.body["token_at"] != nil {
				t.Errorf("since when is for who may set it up: %s", v.raw)
			}
		}
	}
}
