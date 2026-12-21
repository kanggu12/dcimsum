package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/kanggu12/dcimsum/examples"
	"github.com/kanggu12/dcimsum/internal/clusters"
	"github.com/kanggu12/dcimsum/internal/example"
)

// reading gives the server of a test an engine that reads clusters on this host, where the test's own
// are. It does not run: each reading is asked for.
func (e *env) reading() *clusters.Engine {
	en := clusters.New(clusters.Options{Store: e.st, Vault: e.srv.vault, Log: slog.New(slog.DiscardHandler), ThisHost: true,
		Changed: func(id int64, devices []int64) {
			e.srv.events.Changed("cluster", id)
			e.srv.events.ChangedAll("device", devices)
		}})
	e.srv.clusters, e.srv.cfg.AllowThisHost = en, true
	return en
}

// kube is a Kubernetes with two nodes, the second as the test sets it. It knows one token.
type kube struct {
	*httptest.Server
	ready  atomic.Bool
	tokens atomic.Int64
}

const kubeToken = "eyJhbGciOiJSUzI1NiJ9.very-secret"

func newKube(t *testing.T) *kube {
	k := &kube{}
	k.ready.Store(true)
	k.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+kubeToken {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprintf(w, `{"kind":"Status","message":"Unauthorized: %s"}`, r.Header.Get("Authorization"))
			return
		}
		k.tokens.Add(1)
		if r.URL.Path != "/api/v1/nodes" {
			http.NotFound(w, r)
			return
		}
		status, reason := "True", "KubeletReady"
		if !k.ready.Load() {
			status, reason = "Unknown", "NodeStatusUnknown"
		}
		item := func(name, status, reason string) string {
			return fmt.Sprintf(`{"metadata":{"name":%q},"spec":{},"status":{"addresses":[{"type":"InternalIP","address":"198.51.100.7"}],"conditions":[{"type":"Ready","status":%q,"reason":%q}]}}`, name, status, reason)
		}
		fmt.Fprintf(w, `{"kind":"NodeList","metadata":{},"items":[%s,%s]}`, item("gpu01", status, reason), item("k8s-cp01", "True", "KubeletReady"))
	}))
	t.Cleanup(k.Close)
	return k
}

func TestClusters(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	en := e.reading()
	k := newKube(t)
	device := a.do("POST", "/devices", map[string]any{"name": "gpu01", "kind": "server"}).want(t, 201)
	spare := a.do("POST", "/devices", map[string]any{"name": "vmhost", "kind": "server"}).want(t, 201)
	in := map[string]any{"name": "k8s", "kind": "kubernetes", "enabled": true, "issues": true, "url": k.URL + "/", "secret": kubeToken}

	// Tried before it is stored, with what is wrong in words of collection.
	bad := map[string]any{"name": "k8s", "kind": "kubernetes", "enabled": true, "issues": true, "url": k.URL, "secret": "of nobody"}
	if r := a.do("POST", "/clusters/test", bad).want(t, 200); r.body["ok"] != false || r.body["error"] != "auth" || strings.Contains(string(r.raw), "of nobody") {
		t.Errorf("a wrong token: %s", r.raw)
	}
	if r := a.do("POST", "/clusters/test", in).want(t, 200); r.body["ok"] != true || r.body["nodes"] != 2.0 || r.body["matched"] != 1.0 || fmt.Sprint(r.body["unmatched"]) != "[k8s-cp01]" {
		t.Errorf("the try: %s", r.raw)
	}
	if r := a.do("GET", "/clusters", nil).want(t, 200); r.body["total"] != 0.0 {
		t.Errorf("a try was stored: %s", r.raw)
	}

	made := a.do("POST", "/clusters", in).want(t, 201)
	if made.body["has_secret"] != true || made.body["url"] != k.URL || made.body["asked_at"] != nil {
		t.Fatalf("%s", made.raw)
	}
	id := int64(made.body["id"].(float64))
	path := fmt.Sprintf("/clusters/%d", id)
	a.do("POST", "/clusters", in).want(t, 409, "taken")
	if err := en.ReadNow(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	got := a.do("GET", path, nil).want(t, 200)
	if n := got.body["nodes"].(map[string]any); got.body["error"] != "" || n["total"] != 2.0 || n["ready"] != 2.0 || n["unmatched"] != 1.0 || got.body["software"] != "Kubernetes" {
		t.Errorf("after a reading: %s", got.raw)
	}

	// The node goes down: the device has the state and an issue, and is found by both.
	k.ready.Store(false)
	o := e.user(a, "op", "operator")
	if r := o.do("POST", path+"/read", nil).want(t, 200); r.body["nodes"].(map[string]any)["down"] != 1.0 {
		t.Errorf("read by hand: %s", r.raw)
	}
	gpu := o.do("GET", fmt.Sprintf("/devices/%v", device.body["id"]), nil).want(t, 200)
	node := gpu.body["nodes"].([]any)[0].(map[string]any)
	if node["cluster"] != "k8s" || node["state"] != "down" || node["says"] != "NotReady" || node["stale"] != false || gpu.body["health"] != "critical" {
		t.Errorf("the device: %v, health %v", node, gpu.body["health"])
	}
	for _, q := range []string{"node=down", fmt.Sprintf("cluster=%d", id), "issue=cluster_node", "q=gpu01", "sort=-cluster&limit=1"} {
		if r := o.do("GET", "/devices?"+q, nil).want(t, 200); len(r.body["items"].([]any)) != 1 || r.body["items"].([]any)[0].(map[string]any)["name"] != "gpu01" {
			t.Errorf("%s: %s", q, r.raw)
		}
	}
	if r := o.do("GET", "/devices?node=none", nil).want(t, 200); r.body["total"] != 1.0 {
		t.Errorf("node=none: %s", r.raw)
	}
	if r := o.do("GET", "/issues?code=cluster_node", nil).want(t, 200); r.body["total"] != 1.0 {
		t.Errorf("the issues: %s", r.raw)
	}
	if r := o.do("GET", "/overview", nil).want(t, 200); r.body["clusters"] != 1.0 || r.body["nodes"].(map[string]any)["down"] != 1.0 || r.body["nodes_unmatched"] != 1.0 || r.body["clusters_failing"] != 0.0 {
		t.Errorf("the overview: %s", r.raw)
	}

	// The node that is no device is given one, and is said to be none after that.
	list := o.do("GET", "/cluster-nodes?unmatched=true", nil).want(t, 200)
	cp := list.body["items"].([]any)[0].(map[string]any)
	if list.body["total"] != 1.0 || cp["name"] != "k8s-cp01" || cp["matched"] != "" {
		t.Fatalf("what matches nothing: %s", list.raw)
	}
	pick := fmt.Sprintf("/cluster-nodes/%v/device", cp["id"])
	if r := o.do("PUT", pick, map[string]any{"device_id": spare.body["id"]}).want(t, 200); r.body["device_name"] != "vmhost" || r.body["matched"] != "picked" {
		t.Errorf("picked: %s", r.raw)
	}
	if r := o.do("PUT", pick, map[string]any{"none": true}).want(t, 200); r.body["device_id"] != nil || r.body["matched"] != "none" {
		t.Errorf("none: %s", r.raw)
	}
	if r := o.do("PUT", pick, map[string]any{}).want(t, 200); r.body["matched"] != "" {
		t.Errorf("taken back: %s", r.raw)
	}
	o.do("PUT", pick, map[string]any{"device_id": spare.body["id"], "none": true}).want(t, 422, "invalid")
	o.do("PUT", pick, map[string]any{"device_id": 999}).want(t, 422)
	o.do("PUT", "/cluster-nodes/999/device", map[string]any{"none": true}).want(t, 404)
	if r := o.do("GET", "/audit?entity=cluster_node", nil).want(t, 200); len(r.body["items"].([]any)) != 3 || !strings.Contains(string(r.raw), "k8s k8s-cp01") {
		t.Errorf("the audit log of the picks: %s", r.raw)
	}

	// The token is in nothing that comes out, and does not follow the cluster to another address.
	for _, p := range []string{path, "/clusters", "/cluster-nodes", "/audit"} {
		if r := a.do("GET", p, nil); strings.Contains(string(r.raw), kubeToken) {
			t.Errorf("%s gives the token away", p)
		}
	}
	delete(in, "secret")
	in["issues"], in["url"] = false, k.URL
	if r := a.do("PUT", path, in, "If-Match", `"1"`).want(t, 200); r.body["has_secret"] != true {
		t.Errorf("%s", r.raw)
	}
	if r := o.do("GET", "/issues?code=cluster_node", nil).want(t, 200); r.body["total"] != 0.0 {
		t.Errorf("issues of a cluster without: %s", r.raw)
	}
	a.do("PUT", path, in, "If-Match", `"1"`).want(t, 409, "version_conflict")
	other := newKube(t)
	in["url"] = other.URL
	a.do("PUT", path, in, "If-Match", `"2"`).want(t, 422, "required")
	in["id"] = id
	a.do("POST", "/clusters/test", in).want(t, 422, "required")
	if other.tokens.Load() != 0 {
		t.Error("the stored token went to another address")
	}
	in["url"] = k.URL
	if r := a.do("POST", "/clusters/test", in).want(t, 200); r.body["ok"] != true {
		t.Errorf("with the stored token: %s", r.raw)
	}
	// Nor to the same address under a certificate authority of someone's own, which would trust a
	// server that only takes the address's name.
	in["ca"] = testCA(t)
	if r := a.do("POST", "/clusters/test", in).want(t, 422, "required"); r.field() != "secret" {
		t.Errorf("another authority: %s", r.raw)
	}
	delete(in, "id")
	if r := a.do("PUT", path, in, "If-Match", `"2"`).want(t, 422, "required"); r.field() != "secret" {
		t.Errorf("another authority: %s", r.raw)
	}
	in["id"] = id
	delete(in, "ca")
	delete(in, "id")

	// Changing a cluster is for admins, and looking at one for everyone.
	v := e.user(a, "val", "viewer")
	for _, r := range []reply{o.do("POST", "/clusters", in), o.do("PUT", path, in, "If-Match", `"2"`), o.do("DELETE", path, nil, "If-Match", `"2"`), o.do("POST", "/clusters/test", in),
		v.do("POST", path+"/read", nil), v.do("PUT", pick, map[string]any{"none": true})} {
		r.want(t, 403)
	}
	v.do("GET", "/cluster-nodes", nil).want(t, 200)

	a.do("DELETE", path, nil, "If-Match", `"2"`).want(t, 204)
	if r := a.do("GET", fmt.Sprintf("/devices/%v", device.body["id"]), nil).want(t, 200); len(r.body["nodes"].([]any)) != 0 {
		t.Errorf("the cluster is gone and the device says %v", r.body["nodes"])
	}
	a.do("POST", path+"/read", nil).want(t, 404)
	// With --no-collect there is nothing that reads.
	e.srv.clusters = nil
	a.do("POST", "/clusters/test", in).want(t, 409, "not_running")
}

// What is wrong with a cluster is said at its field.
func TestClusterFieldsChecked(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	e.reading()
	e.srv.cfg.AllowThisHost = false
	for field, change := range map[string]map[string]any{
		"url":       {"url": "http://127.0.0.1:6443"},
		"ca":        {"ca": "not a certificate"},
		"secret":    {"secret": nil},
		"device_id": {"kind": "slurm"},
	} {
		body := map[string]any{"name": "x", "kind": "kubernetes", "enabled": true, "issues": true, "url": "https://203.0.113.10:6443", "secret": "t"}
		for k, v := range change {
			if body[k] = v; v == nil {
				delete(body, k)
			}
		}
		r := a.do("POST", "/clusters", body).want(t, 422)
		if f, _ := r.body["fields"].([]any); len(f) != 1 || f[0].(map[string]any)["field"] != field {
			t.Errorf("%s: %s", field, r.raw)
		}
	}
	for _, url := range []string{"ftp://203.0.113.10", "https://user:pw@203.0.113.10", "http://169.254.169.254/latest", "nonsense"} {
		a.do("POST", "/clusters", map[string]any{"name": "x", "kind": "prometheus", "enabled": true, "issues": true, "url": url}).want(t, 422)
	}
}

// The example has a Kubernetes and a Slurm, whose nodes are its machines, and is taken out with them.
func TestExampleClusters(t *testing.T) {
	e := newEnv(t)
	world, err := example.New(examples.Example, e.st.MadeByExample)
	if err != nil {
		t.Fatal(err)
	}
	world.Know(e.st)
	e.srv.cfg.Example, e.srv.cfg.Machines = examples.Example, world
	e.srv.clusters = clusters.New(clusters.Options{Store: e.st, Vault: e.srv.vault, Log: slog.New(slog.DiscardHandler), Standin: world})
	a := e.client()
	r := a.do("POST", "/setup/admin", map[string]any{"code": testCode, "username": "admin", "password": "correct horse battery"}).want(t, 200)
	a.csrf = r.body["csrf"].(string)
	a.do("POST", "/setup/finish", map[string]any{"start": "example"}).want(t, 200)
	list := a.do("GET", "/clusters", nil).want(t, 200)
	if list.body["total"] != 2.0 {
		t.Fatalf("%s", list.raw)
	}
	for _, c := range list.body["items"].([]any) {
		r := a.do("POST", fmt.Sprintf("/clusters/%v/read", c.(map[string]any)["id"]), nil).want(t, 200)
		n := r.body["nodes"].(map[string]any)
		if r.body["error"] != "" || n["drained"] == 0.0 || n["ready"].(float64) < 5 {
			t.Errorf("%s", r.raw)
		}
	}
	r = a.do("GET", "/cluster-nodes?limit=1000", nil).want(t, 200)
	var page struct {
		Items []struct{ Name, State, Matched, Cluster_name string }
	}
	if err := json.Unmarshal(r.raw, &page); err != nil {
		t.Fatal(err)
	}
	var loose, down []string
	for _, n := range page.Items {
		if n.Matched == "" {
			loose = append(loose, n.Name)
		}
		if n.State == "down" {
			down = append(down, n.Name)
		}
	}
	if len(page.Items) != 68 || !slices.Equal(loose, []string{"k8s-cp01"}) || !slices.Equal(down, []string{"cn007", "cn019", "cn023"}) {
		t.Errorf("%d nodes, without a device %v, down %v", len(page.Items), loose, down)
	}
	a.do("POST", "/example/remove", nil).want(t, 200)
	if r := a.do("GET", "/clusters", nil).want(t, 200); r.body["total"] != 0.0 {
		t.Errorf("after the example is gone: %s", r.raw)
	}
}
