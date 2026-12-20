package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
)

// The recordings in testdata are what real clusters answered to scripts/clustertest.sh: a Kubernetes
// 1.33 that kind made, with a worker that was cordoned and one whose kubelet was stopped, and the
// Slurm 24.11 of lab/slurm. The names and addresses are of the lab; the kernel, the sizes and the ids
// of the machine they ran on were replaced.
func recorded(t testing.TB, name string) []byte {
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// at is a little after the recordings were made.
var at = time.Date(2026, 12, 20, 17, 0, 0, 0, time.UTC)

// line is a node in one line, to compare.
func line(n model.NodeFields) string {
	s := fmt.Sprintf("%s %s %s", n.Name, n.State, n.Says)
	if n.Reason != "" {
		s += " (" + n.Reason + ")"
	}
	if n.SetBy != "" {
		s += " by " + n.SetBy
	}
	if n.Since != 0 {
		s += " since " + n.Since.Time().Format("15:04:05")
	}
	return s
}

func lines(r *model.ClusterReading) string {
	var out []string
	for _, n := range r.Nodes {
		out = append(out, line(n))
	}
	return strings.Join(out, "\n")
}

func same(t *testing.T, what, got, want string) {
	t.Helper()
	if got != strings.TrimSpace(want) {
		t.Errorf("%s:\n%s\nwant:\n%s", what, got, strings.TrimSpace(want))
	}
}

func TestSlurm(t *testing.T) {
	r, err := parseSlurm(append([]byte("Welcome to the login node.\n"), recorded(t, "slurm.txt")...), at)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "a Slurm at work", lines(r), `
lab1 ready MIXED
lab2 drained IDLE+DRAIN (disk sdb: SMART status=FAILED [see ticket 12]) by root since 16:45:27
lab3 down UNKNOWN+MAINTENANCE+RESERVED+NOT_RESPONDING
lab4 down DOWN+NOT_RESPONDING (no power) by root since 16:45:27`)
	if n := r.Nodes[0]; r.Software != "Slurm 24.11.5" || n.Hostname != "slurm" || n.About.CPUs != 8 || n.About.CPUsUsed != 3 || !slices.Equal(n.About.Partitions, []string{"batch", "debug"}) || n.About.Version != "24.11.5" || n.About.GRES != "" {
		t.Errorf("%s, %+v", r.Software, n)
	}
	// Someone reserved it for maintenance, which makes it less of a fault.
	if !r.Nodes[2].About.Drained || r.Nodes[3].About.Drained || r.Nodes[3].Addresses[0] != "192.0.2.4" {
		t.Errorf("%+v, %+v", r.Nodes[2], r.Nodes[3])
	}
	if r, err = parseSlurm(recorded(t, "slurm-later.txt"), at); err != nil {
		t.Fatal(err)
	}
	same(t, "after a slurmd was stopped", line(r.Nodes[0]), "lab1 down DOWN+NOT_RESPONDING (Not responding) by slurm since 16:46:07")
	for file, class := range map[string]string{"slurm-no-controller.txt": collect.Unreachable, "slurm-no-config.txt": collect.NotConfigured} {
		if _, err := parseSlurm(recorded(t, file), at); collect.ClassOf(err) != class {
			t.Errorf("%s: %v", file, err)
		}
	}
	for raw, class := range map[string]string{
		"": collect.Protocol, "This account is not available.\n": collect.Protocol,
		"dcimsum-slurm begin\ndcimsum-slurm none\n":                            collect.NotConfigured,
		"dcimsum-slurm begin\nslurm 24.11.5\ndcimsum-slurm nodes\nNodeName=a ": collect.Protocol,
	} {
		if _, err := parseSlurm([]byte(raw), at); collect.ClassOf(err) != class {
			t.Errorf("%q: %v", raw, err)
		}
	}
}

// The states are those of Slurm's documentation for sinfo and scontrol, in the forms that versions
// since 20.11 print them in.
func TestSlurmStates(t *testing.T) {
	for says, want := range map[string]string{
		"IDLE": "ready", "ALLOCATED": "ready", "MIXED+PLANNED": "ready", "COMPLETING": "ready", "IDLE+RESERVED": "ready",
		"IDLE+CLOUD+POWERED_DOWN": "ready", "IDLE~": "ready", "ALLOCATED+DRAIN": "drained", "MIXED+DRAIN": "drained", "IDLE+MAINTENANCE": "drained", "IDLE+FAIL": "drained",
		"DOWN": "down", "DOWN*": "down", "IDLE*": "down", "DOWN*+DRAIN": "down", "DOWN+DRAIN+NOT_RESPONDING": "down", "IDLE+NOT_RESPONDING": "down", "ERROR": "down",
		"DOWN+CLOUD+POWERED_DOWN": "down", "DOWN+CLOUD+POWERING_UP": "down", "IDLE*+CLOUD+POWERING_UP": "ready",
		"UNKNOWN": "unknown", "FUTURE": "unknown", "": "unknown",
	} {
		if got, _ := slurmState(says); got != want {
			t.Errorf("%s is %s, want %s", says, got, want)
		}
	}
}

// api answers as the recorded Kubernetes does, two nodes to a page.
type api struct {
	t     *testing.T
	nodes []json.RawMessage
	pods  []byte
	// gone has the second page answer once that the list is too old.
	gone bool
	// asked are the requests, and tokens what they signed in with.
	asked  []string
	tokens map[string]bool
}

func newAPI(t *testing.T) *api {
	var v struct{ Items []json.RawMessage }
	if err := json.Unmarshal(recorded(t, "k8s-nodes.json"), &v); err != nil {
		t.Fatal(err)
	}
	return &api{t: t, nodes: v.Items, pods: recorded(t, "k8s-pods.json"), tokens: map[string]bool{}}
}

func (a *api) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.asked = append(a.asked, r.URL.Path+" "+r.URL.Query().Get("continue"))
	a.tokens[r.Header.Get("Authorization")] = true
	fail := func(status int, says string) {
		w.WriteHeader(status)
		fmt.Fprintf(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","message":%q,"code":%d}`, says, status)
	}
	switch token := r.Header.Get("Authorization"); {
	case token == "Bearer of nobody":
		fail(http.StatusUnauthorized, "Unauthorized")
	case token == "Bearer of someone":
		fail(http.StatusForbidden, `nodes is forbidden: User "system:serviceaccount:default:default" cannot list resource "nodes" in API group "" at the cluster scope`)
	case r.URL.Path == "/version":
		w.Write(recorded(a.t, "k8s-version.json"))
	case r.URL.Path == "/api/v1/pods" && a.pods == nil:
		fail(http.StatusForbidden, "pods is forbidden")
	case r.URL.Path == "/api/v1/pods":
		w.Write(a.pods)
	case r.URL.Path == "/api/v1/nodes":
		page, next := a.nodes[:2], "more"
		if r.URL.Query().Get("continue") == "more" {
			if a.gone {
				a.gone = false
				fail(http.StatusGone, "The provided continue parameter is too old")
				return
			}
			page, next = a.nodes[2:], ""
		}
		json.NewEncoder(w).Encode(map[string]any{"kind": "NodeList", "apiVersion": "v1", "metadata": map[string]any{"continue": next}, "items": page})
	default:
		fail(http.StatusNotFound, "the server could not find the requested resource")
	}
}

// source is a cluster at a test server, which is on this host's own loopback address.
func source(kind, url, secret string) Source {
	return Source{Fields: &model.ClusterFields{Kind: kind, URL: url}, Secret: secret, ThisHost: true, Now: at}
}

func TestKubernetes(t *testing.T) {
	a := newAPI(t)
	a.gone = true
	srv := httptest.NewServer(a)
	defer srv.Close()
	src := source("kubernetes", srv.URL, "the-token")
	src.Kept = &Kept{}
	r, err := Read(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "a Kubernetes", lines(r), `
lab-control-plane ready Ready since 16:50:39
lab-worker drained Ready,SchedulingDisabled since 16:50:40
lab-worker2 down NotReady (NodeStatusUnknown: Kubelet stopped posting node status) since 16:51:39`)
	first := r.Nodes[0]
	if r.Software != "Kubernetes v1.33.1" || !slices.Equal(first.About.Roles, []string{"control-plane"}) || first.About.Version != "v1.33.1" || len(first.Addresses) != 1 || first.About.Pods == nil || *first.About.Pods == 0 {
		t.Errorf("%s, %+v", r.Software, first)
	}
	if n := r.Nodes[1]; !slices.Equal(n.About.Taints, []string{"example.net/gpu=broken:NoExecute", "node.kubernetes.io/unschedulable:NoSchedule"}) || !n.About.Drained {
		t.Errorf("%+v", n)
	}
	// The second page was too old once, so the list was read again from its beginning.
	if want := []string{"/api/v1/nodes ", "/api/v1/nodes more", "/api/v1/nodes ", "/api/v1/nodes more", "/version ", "/api/v1/pods "}; !slices.Equal(a.asked, want) {
		t.Errorf("asked %q, want %q", a.asked, want)
	}
	// A minute later the pods are not counted again, and their number is still there.
	a.asked = nil
	src.Now = at.Add(time.Minute)
	if r, err = Read(context.Background(), src); err != nil || len(a.asked) != 2 || r.Nodes[0].About.Pods == nil || r.Software != "Kubernetes v1.33.1" {
		t.Errorf("a minute later: %q, %+v, %v", a.asked, r, err)
	}
	// A token that may not list pods has the nodes all the same, and no number.
	a.pods, src.Kept = nil, nil
	if r, err = Read(context.Background(), src); err != nil || r.Nodes[0].About.Pods != nil {
		t.Errorf("without pods: %+v, %v", r, err)
	}
}

// A node that is short of something is ready and says so; its time is not the time in the future of a
// clock that is ahead.
func TestKubernetesPressure(t *testing.T) {
	var n k8sNode
	if err := json.Unmarshal([]byte(`{"metadata":{"name":"a"},"status":{"conditions":[
		{"type":"DiskPressure","status":"True","reason":"KubeletHasDiskPressure","message":"kubelet has disk pressure"},
		{"type":"Ready","status":"True","lastTransitionTime":"2027-01-01T00:00:00Z"}]}}`), &n); err != nil {
		t.Fatal(err)
	}
	same(t, "disk pressure", line(n.fields(at)), "a ready Ready (DiskPressure: kubelet has disk pressure)")
}

// What others than the kubelet say of a node can be good news as well: the etcd of k3s and RKE2 says
// on each of its members that it has a vote, and the agent of EKS says what is ready.
func TestKubernetesConditionsOfOthers(t *testing.T) {
	for conditions, want := range map[string]string{
		`{"type":"EtcdIsVoter","status":"True","reason":"MemberNotLearner","message":"Node is a voting member of the etcd cluster"}`:                          "a ready Ready",
		`{"type":"AcceleratedHardwareReady","status":"True","reason":"Ready","message":"all GPUs are healthy"}`:                                               "a ready Ready",
		`{"type":"AcceleratedHardwareReady","status":"False","reason":"NvidiaXID79Error","message":"a GPU has fallen off the bus"}`:                           "a ready Ready (NvidiaXID79Error: a GPU has fallen off the bus)",
		`{"type":"KernelDeadlock","status":"True","reason":"DockerHung","message":"task docker:7 blocked for more than 300 seconds."}`:                        "a ready Ready (KernelDeadlock: task docker:7 blocked for more than 300 seconds)",
		`{"type":"NetworkUnavailable","status":"True","reason":"NoRouteCreated","message":"the route is not there"}`:                                          "a ready Ready (NetworkUnavailable: the route is not there)",
		`{"type":"NetworkUnavailable","status":"False","reason":"RouteCreated","message":"the route is there"},{"type":"Custom","status":"True","reason":""}`: "a ready Ready",
		`{"type":"StorageNotReady","status":"False","reason":"VolumesAttached","message":"all volumes are there"}`:                                            "a ready Ready",
	} {
		var n k8sNode
		if err := json.Unmarshal([]byte(`{"metadata":{"name":"a"},"status":{"conditions":[`+conditions+`,{"type":"Ready","status":"True"}]}}`), &n); err != nil {
			t.Fatal(err)
		}
		same(t, conditions, line(n.fields(at)), want)
	}
}

func TestRefusals(t *testing.T) {
	a := newAPI(t)
	srv := httptest.NewServer(a)
	defer srv.Close()
	got := func(src Source) string {
		_, err := Read(context.Background(), src)
		if err == nil {
			return "no error"
		}
		var e *collect.Error
		if !errors.As(err, &e) {
			t.Errorf("%v has no class", err)
		}
		return collect.ClassOf(err) + ": " + err.Error()
	}
	for _, c := range []struct{ secret, want string }{
		{"of nobody", "auth: reading the nodes was answered with 401: Unauthorized"},
		{"of someone", "permission: reading the nodes was answered with 403: nodes is forbidden"},
		{"", "not_configured: the cluster has no token"},
	} {
		if v := got(source("kubernetes", srv.URL, c.secret)); !strings.HasPrefix(v, c.want) {
			t.Errorf("%q: %s", c.secret, v)
		}
	}
	// This host's own addresses are for those who were let in.
	closed := source("kubernetes", srv.URL, "x")
	closed.ThisHost = false
	if v := got(closed); !strings.HasPrefix(v, "not_configured: ") || !strings.Contains(v, "--allow-this-host") {
		t.Errorf("loopback: %s", v)
	}
	link := source("kubernetes", "http://169.254.169.254", "x")
	if v := got(link); !strings.HasPrefix(v, "not_configured: ") {
		t.Errorf("link-local: %s", v)
	}
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	if v := got(source("kubernetes", gone.URL, "x")); !strings.HasPrefix(v, "unreachable: ") {
		t.Errorf("nothing there: %s", v)
	}
	// A page that is no cluster's.
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("<html>sign in</html>")) }))
	defer page.Close()
	for _, kind := range []string{"kubernetes", "prometheus"} {
		if v := got(source(kind, page.URL, "x")); !strings.HasPrefix(v, "protocol: ") {
			t.Errorf("a web page as %s: %s", kind, v)
		}
	}
	tls := httptest.NewTLSServer(a)
	defer tls.Close()
	if v := got(source("kubernetes", tls.URL, "x")); !strings.HasPrefix(v, "certificate: ") {
		t.Errorf("an unknown authority: %s", v)
	}
}

// The token goes to the address it was given for and nowhere else.
func TestNoRedirect(t *testing.T) {
	a := newAPI(t)
	other := httptest.NewServer(a)
	defer other.Close()
	srv := httptest.NewServer(http.RedirectHandler(other.URL+"/?token=the-token", http.StatusFound))
	defer srv.Close()
	_, err := Read(context.Background(), source("kubernetes", srv.URL, "the-token"))
	if collect.ClassOf(err) != collect.Protocol || !strings.Contains(err.Error(), other.URL) || strings.Contains(err.Error(), "the-token") {
		t.Errorf("%v", err)
	}
	if len(a.asked) > 0 {
		t.Errorf("the other server was asked %q", a.asked)
	}
}

// What a server sends back of the secret is not in the message that is kept and shown.
func TestSecretHidden(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprintf(w, "bad header: %s", r.Header.Get("Authorization"))
	}))
	defer srv.Close()
	for _, user := range []string{"", "reader"} {
		src := source("prometheus", srv.URL, "hunter2hunter2")
		src.Fields.Username = user
		_, err := Read(context.Background(), src)
		if err == nil || strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), "cmVhZGVy") || !strings.Contains(err.Error(), "[hidden]") {
			t.Errorf("user %q: %v", user, err)
		}
	}
}

// A secret at the place where a long message is cut is not left by half.
func TestSecretHiddenBeforeTheCut(t *testing.T) {
	for _, before := range []int{0, 400, 480, 490, 600} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			json.NewEncoder(w).Encode(map[string]string{"message": strings.Repeat("x", before) + " " + r.Header.Get("Authorization") + strings.Repeat("y", 1000)})
		}))
		_, err := Read(context.Background(), source("kubernetes", srv.URL, "hunter2hunter2hunter2"))
		srv.Close()
		if err == nil || strings.Contains(err.Error(), "hunt") || len(err.Error()) > maxText+100 {
			t.Errorf("after %d: %v", before, err)
		}
	}
}

// A token that may not ask for the version has the pods counted as seldom as any other.
func TestKubernetesVersionRefused(t *testing.T) {
	a := newAPI(t)
	asked := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked[r.URL.Path]++
		if r.URL.Path == "/version" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		a.ServeHTTP(w, r)
	}))
	defer srv.Close()
	src := source("kubernetes", srv.URL, "the-token")
	src.Kept = &Kept{}
	for i := range 6 {
		src.Now = at.Add(time.Duration(i) * time.Minute)
		r, err := Read(context.Background(), src)
		if err != nil || r.Software != "Kubernetes" || r.Nodes[0].About.Pods == nil {
			t.Fatalf("%+v, %v", r, err)
		}
	}
	if asked["/api/v1/pods"] != 2 || asked["/version"] != 2 {
		t.Errorf("in six minutes: %v", asked)
	}
}

// Alerts of a hundred thousand names on one machine are put together within the time of a reading.
func TestPrometheusManyNames(t *testing.T) {
	alerts := make([]promAlert, 150_000)
	for i := range alerts {
		alerts[i].Labels = map[string]string{"alertname": fmt.Sprintf("a%06d", i/2), "instance": "cn001:9100"}
	}
	start := time.Now()
	nodes, _ := byMachine(alerts, nil)
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("it took %s", took)
	}
	if len(nodes) != 1 || len(nodes[0].About.Alerts) != maxAlerts || !strings.HasPrefix(nodes[0].Says, "a000000,a000001,a000002,") {
		t.Errorf("%d machines", len(nodes))
	}
}

// The alerts are in the form that the API of Prometheus 3.1 gives them, as scripts/clustertest.sh
// reads it from a real one.
func TestPrometheus(t *testing.T) {
	const alerts = `{"status":"success","data":{"alerts":[
		{"labels":{"alertname":"HostDown","instance":"cn001.example.net:9100","job":"node","severity":"page"},"annotations":{"summary":"cn001 does not answer"},"state":"firing","activeAt":"2026-12-20T16:10:00Z","value":"0e+00"},
		{"labels":{"alertname":"DiskFull","instance":"cn001.example.net:9100","mountpoint":"/var","severity":"warning"},"annotations":{"description":"/var is full"},"state":"firing","activeAt":"2026-12-20T15:00:00Z","value":"1"},
		{"labels":{"alertname":"Slow","instance":"https://[2001:db8::7]:443/status","severity":"info"},"annotations":{},"state":"firing","activeAt":"2026-12-20T15:00:00Z","value":"1"},
		{"labels":{"alertname":"HostDown","instance":"198.51.100.12:9100"},"annotations":{},"state":"pending","activeAt":"2026-12-20T16:59:00Z","value":"0"},
		{"labels":{"alertname":"NodeNotReady","instance":"10.0.0.5:8080","node":"gpu01"},"annotations":{},"state":"firing","activeAt":"2026-12-20T16:59:00Z","value":"0"},
		{"labels":{"alertname":"Watchdog","severity":"none"},"annotations":{},"state":"firing","activeAt":"2026-12-01T00:00:00Z","value":"1"}]}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/prometheus/api/v1/alerts" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(alerts))
	}))
	defer srv.Close()
	src := source("prometheus", srv.URL+"/prometheus/", "")
	src.Fields.Labels = model.Tags{"node", "instance"}
	r, err := Read(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "the alerts by machine", lines(r), `
2001:db8::7 firing Slow since 15:00:00
cn001.example.net firing HostDown,DiskFull (cn001 does not answer) since 15:00:00
gpu01 firing NodeNotReady since 16:59:00`)
	if r.LeftOut != 1 || r.Software != "Prometheus" {
		t.Errorf("%s, %d left out", r.Software, r.LeftOut)
	}
	var levels []string
	for _, n := range r.Nodes {
		for _, a := range n.About.Alerts {
			levels = append(levels, a.Name+"="+a.Level)
		}
	}
	if want := "Slow= HostDown=critical DiskFull=warning NodeNotReady=warning"; strings.Join(levels, " ") != want {
		t.Errorf("levels %s, want %s", levels, want)
	}
}

// An address that is an Alertmanager's is found out once and asked as one from then on.
func TestAlertmanager(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		if r.URL.Path != "/api/v2/alerts" {
			// As Alertmanager 0.28 answers for the API it had before.
			w.WriteHeader(http.StatusGone)
			return
		}
		if r.URL.Query().Get("silenced") != "false" {
			t.Error("the silenced ones were asked for")
		}
		w.Write([]byte(`[{"annotations":{"summary":"down"},"endsAt":"2026-12-20T17:04:00Z","startsAt":"2026-12-20T16:10:00Z","status":{"inhibitedBy":[],"silencedBy":[],"state":"active"},"labels":{"alertname":"HostDown","instance":"cn001:9100"}}]`))
	}))
	defer srv.Close()
	src := source("prometheus", srv.URL, "")
	src.Kept = &Kept{}
	for range 2 {
		r, err := Read(context.Background(), src)
		if err != nil || r.Software != "Alertmanager" {
			t.Fatalf("%+v, %v", r, err)
		}
		same(t, "its alerts", lines(r), "cn001 firing HostDown (down) since 16:10:00")
	}
	if want := []string{"/api/v1/alerts", "/api/v2/alerts", "/api/v2/alerts"}; !slices.Equal(asked, want) {
		t.Errorf("asked %q", asked)
	}
}

// Texts from outside are held to what is stored and shown.
func TestTidy(t *testing.T) {
	r := &model.ClusterReading{Nodes: []model.NodeFields{
		{Name: "b", Reason: strings.Repeat("é", 400)}, {Name: "a", Reason: "one\ntwo\x00\u202e!", State: "down"}, {Name: "a", State: "ready"}, {Name: " "}}}
	for i := range 200_000 {
		r.Nodes[0].Addresses = append(r.Nodes[0].Addresses, fmt.Sprint("10.0.0.", i, strings.Repeat("0", 300)))
	}
	tidy(r)
	if a := r.Nodes[1].Addresses; len(a) != 50 || len(a[0]) > maxName {
		t.Errorf("%d addresses, the first of %d bytes", len(a), len(a[0]))
	}
	if len(r.Nodes) != 2 || r.Nodes[0].Reason != "one two!" || r.Nodes[0].State != "down" || len(r.Nodes[1].Reason) > maxText || !strings.HasSuffix(r.Nodes[1].Reason, "é...") || r.Nodes[0].Addresses == nil {
		t.Errorf("%+v", r.Nodes)
	}
}
