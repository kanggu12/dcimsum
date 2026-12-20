//go:build lab

// The readers against real clusters, which scripts/clustertest.sh starts and names in the
// environment. The tests start nothing themselves.
package clusters

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/collect/sshx"
	"github.com/kanggu12/dcimsum/internal/model"
)

// given is a variable of the script's; without it the test is skipped.
func given(t *testing.T, name string) string {
	v := os.Getenv(name)
	if v == "" {
		t.Skip("run through scripts/clustertest.sh")
	}
	return v
}

// anyKey trusts every host key: the server is a container made for this run.
type anyKey struct{}

func (anyKey) Check(context.Context, string, int, string, []byte) error { return nil }

func byName(r *model.ClusterReading) map[string]model.NodeFields {
	out := map[string]model.NodeFields{}
	for _, n := range r.Nodes {
		out[n.Name] = n
	}
	return out
}

func TestLabSlurm(t *testing.T) {
	host := given(t, "DCIMSUM_LAB_SLURM")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	device := int64(1)
	ask := func(password string) (*model.ClusterReading, error) {
		return Read(ctx, Source{Fields: &model.ClusterFields{Kind: "slurm", DeviceID: &device}, Now: time.Now(), Run: func(ctx context.Context, script string) ([]byte, error) {
			return sshx.New().Run(ctx, collect.SSHTarget{Name: "slurm", Address: host, Port: 22, Auth: collect.Auth{Username: "ops", Password: password}}, anyKey{}, script, 1<<20)
		}})
	}
	r, err := ask("Lab-Slurm-Pass1")
	if err != nil {
		t.Fatal(err)
	}
	got := byName(r)
	if !strings.HasPrefix(r.Software, "Slurm 2") || len(got) != 4 {
		t.Fatalf("%s with %d nodes", r.Software, len(got))
	}
	for name, want := range map[string]string{"lab1": model.NodeReady, "lab2": model.NodeDrained, "lab4": model.NodeDown} {
		if got[name].State != want {
			t.Errorf("%s is %s (%s), want %s", name, got[name].State, got[name].Says, want)
		}
	}
	if n := got["lab2"]; n.Reason != "disk sdb: SMART status=FAILED [see ticket 12]" || n.SetBy != "root" || time.Since(n.Since.Time()).Abs() > 10*time.Minute {
		t.Errorf("lab2 was drained for %q by %q at %s", n.Reason, n.SetBy, n.Since.Time())
	}
	if n := got["lab4"]; n.Addresses[0] != "192.0.2.4" || !slices.Equal(n.About.Partitions, []string{"batch"}) {
		t.Errorf("lab4: %+v", n)
	}
	if _, err := ask("wrong"); collect.ClassOf(err) != collect.AuthFailed {
		t.Errorf("a wrong password: %v", err)
	}
}

func TestLabPrometheus(t *testing.T) {
	address, manager := given(t, "DCIMSUM_LAB_PROMETHEUS"), given(t, "DCIMSUM_LAB_ALERTMANAGER")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	check := func(what string, f *model.ClusterFields, secret, software string) {
		t.Helper()
		var r *model.ClusterReading
		var err error
		// The alert fires some seconds after the start, and is sent on a little later.
		for ctx.Err() == nil {
			if r, err = Read(ctx, Source{Fields: f, Secret: secret, Now: time.Now()}); err == nil && len(r.Nodes) == 2 {
				break
			}
			time.Sleep(time.Second)
		}
		if err != nil || len(r.Nodes) != 2 {
			t.Fatalf("%s: %+v, %v", what, r, err)
		}
		got := byName(r)
		n := got["cn001.example.net"]
		if n.State != model.NodeFiring || n.Says != "HostDown" || n.Reason != "cn001.example.net:9100 does not answer" || len(n.About.Alerts) != 1 || n.About.Alerts[0].Level != "critical" {
			t.Errorf("%s: %+v", what, n)
		}
		if n.Since == 0 || time.Since(n.Since.Time()).Abs() > 10*time.Minute {
			t.Errorf("%s: since %s", what, n.Since.Time())
		}
		if got["198.51.100.12"].Addresses[0] != "198.51.100.12" {
			t.Errorf("%s: the one with an address: %+v", what, got["198.51.100.12"])
		}
		// Watchdog names no machine, and NotYet only waits to fire. Prometheus may have sent the former
		// before it knew of the Alertmanager, and sends it again after a minute.
		if r.LeftOut > 1 || r.LeftOut < 1 && software == "Prometheus" || r.Software != software {
			t.Errorf("%s: %s with %d left out", what, r.Software, r.LeftOut)
		}
	}
	check("a Prometheus", &model.ClusterFields{Kind: "prometheus", URL: address, Username: "reader"}, "lab-prometheus", "Prometheus")
	check("an Alertmanager", &model.ClusterFields{Kind: "prometheus", URL: manager}, "", "Alertmanager")
	if _, err := Read(ctx, Source{Fields: &model.ClusterFields{Kind: "prometheus", URL: address, Username: "reader"}, Secret: "wrong", Now: time.Now()}); collect.ClassOf(err) != collect.AuthFailed {
		t.Errorf("a wrong password: %v", err)
	}
	if _, err := Read(ctx, Source{Fields: &model.ClusterFields{Kind: "kubernetes", URL: address}, Secret: "wrong", Now: time.Now()}); err == nil {
		t.Error("a Prometheus passed for a Kubernetes")
	}
}

func TestLabKubernetes(t *testing.T) {
	address, prefix := given(t, "DCIMSUM_LAB_KUBERNETES"), os.Getenv("DCIMSUM_LAB_PREFIX")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	fields := &model.ClusterFields{Kind: "kubernetes", URL: address, CA: os.Getenv("DCIMSUM_LAB_CA")}
	r, err := Read(ctx, Source{Fields: fields, Secret: os.Getenv("DCIMSUM_LAB_TOKEN"), Now: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	got := byName(r)
	if !strings.HasPrefix(r.Software, "Kubernetes v1.") || len(got) != 3 {
		t.Fatalf("%s with %d nodes", r.Software, len(got))
	}
	plane := got[prefix+"-control-plane"]
	if plane.State != model.NodeReady || plane.Says != "Ready" || !slices.Equal(plane.About.Roles, []string{"control-plane"}) || plane.About.Pods == nil || *plane.About.Pods < 5 || len(plane.Addresses) == 0 {
		t.Errorf("the control plane: %+v", plane)
	}
	worker := got[prefix+"-worker"]
	if worker.State != model.NodeDrained || worker.Says != "Ready,SchedulingDisabled" || !slices.Contains(worker.About.Taints, "example.net/gpu=broken:NoExecute") || worker.Since == 0 {
		t.Errorf("the cordoned worker: %+v", worker)
	}
	second, want := got[prefix+"-worker2"], model.NodeReady
	if os.Getenv("DCIMSUM_LAB_PHASE") == "2" {
		want = model.NodeDown
		if second.Says != "NotReady" || !strings.Contains(second.Reason, "Kubelet stopped posting node status") || time.Since(second.Since.Time()).Abs() > 10*time.Minute {
			t.Errorf("the worker without a kubelet: %+v", second)
		}
	}
	if second.State != want {
		t.Errorf("the second worker is %s, want %s", second.State, want)
	}
	for secret, class := range map[string]string{"wrong": collect.AuthFailed, os.Getenv("DCIMSUM_LAB_NO_RIGHTS"): collect.Permission} {
		if _, err := Read(ctx, Source{Fields: fields, Secret: secret, Now: time.Now()}); collect.ClassOf(err) != class {
			t.Errorf("want %s: %v", class, err)
		}
	}
	// Without the authority's certificate it is not who it says it is.
	if _, err := Read(ctx, Source{Fields: &model.ClusterFields{Kind: "kubernetes", URL: address}, Secret: "x", Now: time.Now()}); collect.ClassOf(err) != collect.Certificate {
		t.Errorf("an unknown authority: %v", err)
	}
}
