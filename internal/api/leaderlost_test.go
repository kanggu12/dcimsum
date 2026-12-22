package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// stale is a server that was the leader of a term which is over, and does not know it yet.
type stale struct{}

func (stale) Forward(http.ResponseWriter, *http.Request, string) bool { return false }
func (stale) Passed(*http.Request) bool                               { return false }
func (stale) Client(*http.Request) (string, bool)                     { return "", false }
func (stale) Servers(context.Context) ([]model.Server, error)         { return nil, nil }
func (stale) Pass(http.ResponseWriter, *http.Request, string, model.Server, string) bool {
	return false
}
func (stale) Ask(context.Context, *http.Request, string, model.Server, string, any) error { return nil }
func (stale) Reaches(context.Context, model.Server) bool                                  { return true }
func (stale) Leading(ctx context.Context) context.Context                                 { return store.Leading(ctx, 7) }

// A server that was stopped for a while and goes on as if it led starts nothing that nobody would end:
// what it is asked for is refused, to be asked for again.
func TestAskedOfAFormerLeader(t *testing.T) {
	if !storetest.Server() {
		t.Skip("takes a database server")
	}
	r := newReachEnv(t)
	d := r.a.do("POST", "/devices", map[string]any{"name": "n1", "kind": "server", "height_u": 1, "status": "active", "host_ip": "192.0.2.1"}).want(t, 201)
	r.e.srv.cfg.Peers = stale{}
	r.a.do("POST", "/collect", map[string]any{"device_ids": []any{d.body["id"]}}).want(t, 503, "leader_away")
	if jobs := r.a.do("GET", "/jobs", nil).want(t, 200).body["items"].([]any); len(jobs) != 0 {
		t.Errorf("it left %v", jobs)
	}
}
