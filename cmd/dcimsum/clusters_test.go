package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The clusters and their nodes from the command line: the example's two, and a Prometheus that is
// added, changed and removed. One alert fires there, in the form the API of Prometheus 3.1 has.
func TestClustersCommand(t *testing.T) {
	prom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer of-the-file" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/v1/alerts" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"status":"success","data":{"alerts":[{"labels":{"alertname":"HostHot","instance":"cn005:9100","severity":"warning"},"annotations":{"summary":"It is hot"},"state":"firing","activeAt":"2026-12-20T01:02:03.4Z","value":"1e+00"}]}}`)
	}))
	defer prom.Close()
	ownConfig(t)
	base := serverOf(t, nil, true)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", base); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	// says runs a command that has to end well and print every one of want.
	says := func(want []string, args ...string) string {
		t.Helper()
		out, errs, code := cli(t, "", args...)
		if code != 0 {
			t.Fatalf("%q: %d %s %s", args, code, out, errs)
		}
		for _, w := range want {
			if !strings.Contains(out+errs, w) {
				t.Errorf("%q does not say %q:\n%s%s", args, w, out, errs)
			}
		}
		return out
	}
	// fails runs one that has to end with 1 and say want.
	fails := func(want string, args ...string) {
		t.Helper()
		if out, errs, code := cli(t, "", args...); code != 1 || !strings.Contains(errs, "dcimsum: ") || !strings.Contains(errs, want) {
			t.Errorf("%q: %d %s %s, want %q", args, code, out, errs, want)
		}
	}

	says([]string{"k8s-gpu", "slurm-cn", "Slurm 24.", "2 clusters\n"}, "clusters", "list")
	says([]string{"cn007", "down", "no power, waiting for a board (ops)", "gpu03", "Ready,SchedulingDisabled", "(none found)"}, "clusters", "nodes")
	says([]string{"cn007", "3 nodes\n"}, "clusters", "nodes", "--cluster", "SLURM-CN", "--state", "down")
	var nodes []clusterNode
	if err := json.Unmarshal([]byte(says(nil, "clusters", "nodes", "--unmatched", "--json")), &nodes); err != nil || len(nodes) != 1 || nodes[0].Matched != "" {
		t.Fatalf("%v %+v", err, nodes)
	}
	stranger := nodes[0].Name
	says([]string{stranger + " of k8s-gpu is bastion."}, "clusters", "match", stranger, "--device", "bastion")
	says([]string{stranger + " of k8s-gpu is not a device."}, "clusters", "match", stranger, "--none", "--cluster", "k8s-gpu")
	says([]string{"(not a device)"}, "clusters", "nodes", stranger)
	says([]string{"No device was found for " + stranger}, "clusters", "match", stranger, "--auto")
	fails("one of --device NAME, --none and --auto", "clusters", "match", stranger)
	fails("one of --device NAME, --none and --auto", "clusters", "match", stranger, "--none", "--auto")
	fails("there is no node", "clusters", "match", "nobody", "--none")
	says([]string{"Kubernetes v1.", "8 nodes, 1 drained, 1 with no device."}, "clusters", "read", "k8s-gpu")

	// What the clusters say stands with the device, and narrows the list of devices.
	says([]string{"CLUSTER", "slurm-cn", "down", "no power, waiting for a board (ops)"}, "device", "cn007")
	says([]string{"cn007", "3 devices\n"}, "devices", "--cluster", "slurm-cn", "--node", "down")
	fails("there is no cluster", "devices", "--cluster", "nothing")

	// A Prometheus, tried first and then added. The token comes from a file, with the line ending an
	// editor leaves.
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte("of-the-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	add := []string{"clusters", "add", "monitoring", "--kind", "prometheus", "--address", prom.URL}
	fails("could not be read: auth", append(add, "--dry-run")...)
	says([]string{"Prometheus: alerts fire for 1 machine, 1 found among the devices. Nothing was stored."}, append(add, "--secret-file", file, "--dry-run")...)
	fails("there is no cluster", "clusters", "read", "monitoring")
	says([]string{"Added monitoring.", "alerts fire for 1 machine."}, append(add, "--secret-file", file)...)
	says([]string{"cn005", "firing", "It is hot"}, "clusters", "nodes", "cn005", "--state", "firing")
	// Another name keeps the token; another address asks for it again, as it goes only where it was
	// meant for.
	says([]string{"Changed alerts.", "alerts fire for 1 machine."}, "clusters", "set", "monitoring", "--name", "alerts", "--issues", "no", "--label", "instance,node")
	fails("again", "clusters", "set", "alerts", "--address", prom.URL+"/prometheus")
	says([]string{"Changed alerts."}, "clusters", "set", "alerts", "--off")
	var list []cluster
	if err := json.Unmarshal([]byte(says(nil, "clusters", "list", "--json")), &list); err != nil {
		t.Fatal(err)
	}
	if a := list[0]; a.Name != "alerts" || a.Enabled || a.Issues || strings.Join(a.Labels, " ") != "instance node" || a.URL != prom.URL {
		t.Errorf("%+v", a)
	}
	// Nothing is removed without an answer.
	fails("nobody answered", "clusters", "remove", "alerts")
	if out, errs, code := cli(t, "y\n", "clusters", "remove", "alerts"); code != 0 || out != "Deleted alerts.\n" {
		t.Errorf("%d %s %s", code, out, errs)
	}
	says([]string{"Deleted k8s-gpu."}, "clusters", "remove", "k8s-gpu", "--yes")

	for _, args := range [][]string{{}, {"nonsense"}, {"add"}, {"add", "x"}, {"add", "x", "--kind", "slurm"}, {"add", "x", "--kind", "slurm", "--device", "nothing"},
		{"add", "x", "--kind", "kubernetes", "--address", "https://203.0.113.10:6443", "--secret-file", "/nothing"}, {"set", "slurm-cn", "--on", "--off"},
		{"set", "slurm-cn", "--issues", "maybe"}, {"read"}, {"read", "nothing"}, {"remove"}, {"list", "more"}} {
		fails("", append([]string{"clusters"}, args...)...)
	}
	if out, _, code := cli(t, "", "clusters", "-h"); code != 0 || out != clustersUsage {
		t.Errorf("%d %s", code, out)
	}
}
