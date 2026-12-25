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

	// A path begins at it, and then it is not deleted.
	p := a.do("POST", "/access-paths", map[string]any{"name": "by Busan", "gateway_id": id, "hops": []any{}}).want(t, 201)
	if p.body["gateway_name"] != "Busan" || p.body["gateway_id"] != float64(id) {
		t.Errorf("%s", p.raw)
	}
	a.do("POST", "/access-paths", map[string]any{"name": "nowhere", "hops": []any{}}).want(t, 422, "required")
	a.do("DELETE", fmt.Sprintf("/gateways/%d", id), nil, "If-Match", `"1"`).want(t, 409, "in_use")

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
