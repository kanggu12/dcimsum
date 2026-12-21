package clusters

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Hostlists as Slurm writes them, and those that are refused.
func TestHostlist(t *testing.T) {
	for in, want := range map[string]string{
		"lab1":                   "lab1",
		"lab[1-2]":               "lab1 lab2",
		"gpu[08-10,12],login1":   "gpu08 gpu09 gpu10 gpu12 login1",
		"r[1-2]-n[01-02]":        "r1-n01 r1-n02 r2-n01 r2-n02",
		"a[1-2]b,c":              "a1b a2b c",
		"n[007]":                 "n007",
		"x[9-11]":                "x9 x10 x11",
		"lab[1-2],lab[3],lab4,,": "lab1 lab2 lab3 lab4",
	} {
		got, ok := expandHosts(in, 100)
		if !ok || strings.Join(got, " ") != want {
			t.Errorf("%s: %v %v", in, got, ok)
		}
	}
	for _, in := range []string{"lab[1-", "lab]1", "lab[2-1]", "lab[a-b]", "lab[1-4000000000]", "a[1-9][1-9][1-9][1-9]"} {
		if got, ok := expandHosts(in, 1000); ok {
			t.Errorf("%s: %v", in, got)
		}
	}
}

// The jobs on each node, from what the lab Slurm said with four jobs at work: one on both nodes, two
// on lab1 and one on lab2. A node with none says 0, and a reading without the jobs says nothing.
func TestSlurmJobs(t *testing.T) {
	r, err := parseSlurm(recorded(t, "slurm-jobs.txt"), at)
	if err != nil {
		t.Fatal(err)
	}
	jobs := map[string]int64{}
	for _, n := range r.Nodes {
		if n.About.Jobs == nil {
			t.Fatalf("%s has no count", n.Name)
		}
		jobs[n.Name] = *n.About.Jobs
	}
	if jobs["lab1"] != 3 || jobs["lab2"] != 2 || jobs["lab3"] != 0 || jobs["lab4"] != 0 {
		t.Errorf("%v", jobs)
	}
	// Recorded before the jobs were asked: no count, and the rest as before.
	r, err = parseSlurm(recorded(t, "slurm.txt"), at)
	if err != nil || len(r.Nodes) != 4 || r.Nodes[0].About.Jobs != nil {
		t.Errorf("%v %+v", err, r)
	}
	// squeue failed, or printed what is no hostlist.
	for _, tail := range []string{"dcimsum-slurm jobs\nsqueue: error\ndcimsum-slurm jobs end 1\n", "dcimsum-slurm jobs\nlab[1-\ndcimsum-slurm jobs end 0\n", "dcimsum-slurm jobs\n"} {
		raw := strings.Replace(string(recorded(t, "slurm-jobs.txt")), "dcimsum-slurm jobs\nlab[1-2]\nlab1\nlab1\nlab2\ndcimsum-slurm jobs end 0\n", tail, 1)
		if r, err := parseSlurm([]byte(raw), at); err != nil || r.Nodes[0].About.Jobs != nil {
			t.Errorf("%q: %v", tail, err)
		}
	}
}

func byNameOf(list []model.NodeFields) map[string]model.NodeFields {
	out := map[string]model.NodeFields{}
	for _, n := range list {
		out[n.Name] = n
	}
	return out
}

// A drain that dcimsum gave is known by its reason, and only that one is dcimsum's.
func TestSlurmOurs(t *testing.T) {
	raw := strings.Replace(string(recorded(t, "slurm-jobs.txt")), "State=MIXED ThreadsPerCore",
		"State=MIXED+DRAIN ThreadsPerCore", 1)
	raw = strings.Replace(raw, "LastBusyTime=", "Reason=dcimsum: shutdown by kim [slurm@2026-12-21T08:20:00] LastBusyTime=", 1)
	r, err := parseSlurm([]byte(raw), at)
	if err != nil {
		t.Fatal(err)
	}
	got := byNameOf(r.Nodes)
	if n := got["lab1"]; !n.About.Ours || !n.About.Drained || n.Reason != "dcimsum: shutdown by kim" {
		t.Errorf("lab1: %+v %q", n.About, n.Reason)
	}
	r, _ = parseSlurm(recorded(t, "slurm.txt"), at)
	if n := byNameOf(r.Nodes)["lab2"]; n.About.Ours || !n.About.Drained {
		t.Errorf("lab2 was drained by root: %+v", n.About)
	}
}

// What scontrol update says when it does not do it, as Slurm 24.11 of lab/slurm said it, becomes
// the class of the failure.
func TestSlurmUpdateRefused(t *testing.T) {
	answer := ""
	src := &Source{Run: func(context.Context, string) ([]byte, error) {
		return []byte("dcimsum-slurm begin\n" + answer), nil
	}}
	for said, class := range map[string]string{
		"slurm_update error: Invalid user id\ndcimsum-slurm end 1\n":                  collect.Permission,
		"slurm_update error: Invalid node name specified\ndcimsum-slurm end 1\n":      collect.NotConfigured,
		"slurm_update error: Unable to contact slurm controller\ndcimsum-slurm end 1": collect.Unreachable,
		"slurm_update error: Invalid node state specified\ndcimsum-slurm end 1\n":     collect.Refused,
		"dcimsum-slurm none\n": collect.NotConfigured,
		"cut off":              collect.Protocol,
	} {
		answer = said
		if err := slurmUpdate(context.Background(), src, "NodeName='lab1'", "State=DRAIN"); collect.ClassOf(err) != class {
			t.Errorf("%q: %v", said, err)
		}
	}
	answer = "dcimsum-slurm end 0\n"
	if err := slurmUpdate(context.Background(), src, "NodeName='lab1'", "State=RESUME"); err != nil {
		t.Error(err)
	}
}

// What is run on the machine keeps every name one word, whatever it holds.
func TestSlurmQuoted(t *testing.T) {
	var scripts []string
	src := &Source{Run: func(_ context.Context, s string) ([]byte, error) {
		scripts = append(scripts, s)
		return []byte("dcimsum-slurm begin\ndcimsum-slurm end 0\n"), nil
	}}
	if err := slurmUpdate(context.Background(), src, "NodeName="+shellQuote("a'b; rm -rf /"), "Reason="+shellQuote("dcimsum: x by o'neil $(id)")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(scripts[0], `scontrol update NodeName='a'\''b; rm -rf /' Reason='dcimsum: x by o'\''neil $(id)' 2>&1`) {
		t.Errorf("%s", scripts[0])
	}
	if s := slurmNodeScript("lab$(x)"); strings.Count(s, "'lab$(x)'") != 2 {
		t.Errorf("%s", s)
	}
}

// Names that would lead elsewhere in the Kubernetes API are refused.
func TestKubernetesPathNames(t *testing.T) {
	for _, bad := range []string{"", ".", "..", "a/b", "a?b", "a%2fb", "a#b"} {
		if _, err := k8sPath("api", "v1", "nodes", bad); err == nil {
			t.Errorf("%q", bad)
		}
	}
	if p, err := k8sPath("api", "v1", "namespaces", "default", "pods", "web-1", "eviction"); err != nil || p != "api/v1/namespaces/default/pods/web-1/eviction" {
		t.Errorf("%s %v", p, err)
	}
	if got := names(slices.Repeat([]k8sPod{{}}, 7)); !strings.HasSuffix(got, "and 2 more") {
		t.Error(got)
	}
}

// What tells a start of a node's machine: Slurm's BootTime, which a node that never told one has as
// None, and the boot id that the kubelet gives.
func TestNodeBoot(t *testing.T) {
	raw := recorded(t, "slurm.txt")
	if got := slurmBoot(raw, "lab1"); got != "2026-12-01T08:00:00" {
		t.Errorf("lab1 %q", got)
	}
	if got := slurmBoot(raw, "lab3"); got != "" {
		t.Errorf("lab3 %q", got)
	}
	if got := slurmBoot(raw, "lab9"); got != "" {
		t.Errorf("lab9, which is not there, %q", got)
	}
	var list struct {
		Items []k8sNode `json:"items"`
	}
	if err := json.Unmarshal(recorded(t, "k8s-nodes.json"), &list); err != nil || len(list.Items) == 0 || list.Items[0].Status.NodeInfo.BootID == "" {
		t.Errorf("%v %+v", err, list.Items)
	}
}
