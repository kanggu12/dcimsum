//go:build lab

// Taking nodes out of work and putting them back, in the Slurm of the lab and in the Kubernetes that
// scripts/clustertest.sh makes. The tests start nothing themselves, and leave the nodes as they found
// them.
package clusters

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/collect/sshx"
	"github.com/kanggu12/dcimsum/internal/model"
)

// slurmAs is the lab Slurm, asked as an account of its machine.
func slurmAs(host, user, password string) *Source {
	device := int64(1)
	return &Source{Fields: &model.ClusterFields{Kind: "slurm", DeviceID: &device}, Now: time.Now(), Run: func(ctx context.Context, script string) ([]byte, error) {
		return sshx.New().Run(ctx, collect.SSHTarget{Name: "slurm", Address: host, Port: 22, Auth: collect.Auth{Username: user, Password: password}}, anyKey{}, script, 1<<20)
	}}
}

// until asks again until the answer is the one wanted, for a minute.
func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 120 {
		if ok() {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("waited a minute for %s", what)
}

func TestLabSlurmDrain(t *testing.T) {
	host := given(t, "DCIMSUM_LAB_SLURM")
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	ops, admin := slurmAs(host, "ops", "Lab-Slurm-Pass1"), slurmAs(host, "slurm", "Lab-Slurm-Pass2")
	run := func(src *Source, script string) string {
		t.Helper()
		out, err := src.Run(ctx, script)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	node := func(name string) *model.NodeFields {
		t.Helper()
		n, err := slurmOne(ctx, ops, name)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	// Whatever happens, lab1 takes work again after, and the job is gone.
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = ops.Run(ctx, "scancel -u ops")
		_, _ = admin.Run(ctx, "scontrol update NodeName=lab1 State=RESUME")
	})

	// An account that may not change the cluster is refused, and the node is as it was.
	if _, err := Drain(ctx, ops, "lab1", "dcimsum: shutdown by kim"); collect.ClassOf(err) != collect.Permission || !strings.Contains(err.Error(), "Invalid user id") {
		t.Fatalf("drained by ops: %v", err)
	}
	if n := node("lab1"); n.About.Drained {
		t.Fatalf("lab1 is drained after a refusal: %s", n.Says)
	}

	// A job runs on lab1; the SlurmUser drains it, and it is not empty until the job ends.
	if out := run(ops, "cd /tmp && sbatch -w lab1 -n1 --mem=100 --wrap 'sleep 600'"); !strings.Contains(out, "Submitted batch job") {
		t.Fatal(out)
	}
	until(t, "the job to run", func() bool { n := node("lab1"); return n.About.Jobs != nil && *n.About.Jobs == 1 })
	if already, err := Drain(ctx, admin, "lab1", "dcimsum: shutdown by kim"); err != nil || already {
		t.Fatalf("drain: %v %v", already, err)
	}
	if left, what, err := Left(ctx, admin, "lab1"); err != nil || left != 1 || what != "1 job" {
		t.Errorf("left %d %q %v", left, what, err)
	}
	r, err := Read(ctx, *ops)
	if err != nil {
		t.Fatal(err)
	}
	if n := byNameOf(r.Nodes)["lab1"]; !n.About.Ours || !n.About.Drained || n.Reason != "dcimsum: shutdown by kim" || n.SetBy != "slurm" {
		t.Errorf("read after the drain: %+v %q by %q", n.About, n.Reason, n.SetBy)
	}
	// Drained twice is drained once.
	if already, err := Drain(ctx, admin, "lab1", "dcimsum: shutdown by kim"); err != nil || !already {
		t.Errorf("again: %v %v", already, err)
	}
	run(ops, "scancel -u ops")
	until(t, "lab1 to empty", func() bool { left, _, err := Left(ctx, admin, "lab1"); return err == nil && left == 0 })

	// What someone else drained stays drained.
	if already, err := Drain(ctx, admin, "lab2", "dcimsum: shutdown by kim"); err != nil || !already {
		t.Errorf("lab2: %v %v", already, err)
	}
	if done, why, err := PutBack(ctx, admin, "lab2"); err != nil || done || !strings.Contains(why, "SMART") {
		t.Errorf("lab2 put back: %v %q %v", done, why, err)
	}
	if !node("lab2").About.Drained {
		t.Error("lab2 was resumed")
	}

	// dcimsum's own goes back, once the node answers.
	// slurmd tells the controller when its machine started.
	if seen, err := Answers(ctx, admin, "lab1"); !seen.Answers || seen.Boot == "" || err != nil {
		t.Errorf("lab1 answers: %+v %v", seen, err)
	}
	if seen, _ := Answers(ctx, admin, "lab4"); seen.Answers {
		t.Error("lab4, which does not exist, answers")
	}
	if done, _, err := PutBack(ctx, admin, "lab1"); err != nil || !done {
		t.Fatalf("put back: %v %v", done, err)
	}
	if n := node("lab1"); n.About.Drained {
		t.Errorf("lab1 after put back: %s", n.Says)
	}
	if done, why, err := PutBack(ctx, admin, "lab1"); err != nil || done || why != "it takes work already" {
		t.Errorf("put back twice: %v %q %v", done, why, err)
	}

	// Someone resumes it while dcimsum waits: the wait ends with a refusal.
	if _, err := Drain(ctx, admin, "lab1", "dcimsum: restart by kim"); err != nil {
		t.Fatal(err)
	}
	run(admin, "scontrol update NodeName=lab1 State=RESUME")
	if _, _, err := Left(ctx, admin, "lab1"); collect.ClassOf(err) != collect.Refused {
		t.Errorf("left after a resume: %v", err)
	}
	if _, err := Drain(ctx, admin, "lab9", "dcimsum: shutdown by kim"); collect.ClassOf(err) != collect.NotConfigured {
		t.Errorf("a node that is not there: %v", err)
	}
}

// The Kubernetes of scripts/clustertest.sh, in phases that the script prepares: a worker with a pod that
// no controller manages, two pods of a Deployment kept by a disruption budget, and a DaemonSet. The
// token has the rights for reading in phase 0, and those for taking out of work too from phase 1 on.
func TestLabKubernetesDrain(t *testing.T) {
	address := given(t, "DCIMSUM_LAB_KUBERNETES")
	prefix, phase := given(t, "DCIMSUM_LAB_PREFIX"), given(t, "DCIMSUM_LAB_DRAIN")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	drainer := &Source{Fields: &model.ClusterFields{Kind: "kubernetes", URL: address, CA: os.Getenv("DCIMSUM_LAB_CA")}, Secret: given(t, "DCIMSUM_LAB_TOKEN"), Now: time.Now()}
	worker, cordoned := prefix+"-worker2", prefix+"-worker"
	read := func() map[string]model.NodeFields {
		t.Helper()
		r, err := Read(ctx, *drainer)
		if err != nil {
			t.Fatal(err)
		}
		return byNameOf(r.Nodes)
	}
	switch phase {
	case "0":
		// The rights of reading alone do not cordon, and the node is as it was.
		if _, err := Drain(ctx, drainer, worker, "dcimsum: shutdown by kim"); collect.ClassOf(err) != collect.Permission || !strings.Contains(err.Error(), "403") {
			t.Fatalf("cordoned with the reader's rights: %v", err)
		}
		if read()[worker].About.Drained {
			t.Fatal("cordoned after a refusal")
		}
	case "1":
		if already, err := Drain(ctx, drainer, worker, "dcimsum: shutdown by kim"); err != nil || already {
			t.Fatalf("cordon: %v %v", already, err)
		}
		// The cordon is dcimsum's once the node lifecycle controller has put its taint on, moments
		// after: a read at once can come before it.
		var n model.NodeFields
		until(t, "the taint of the cordon", func() bool { n = read()[worker]; return n.About.Ours })
		if !n.About.Drained || n.SetBy != "dcimsum: shutdown by kim" {
			t.Errorf("read after the cordon: %+v by %q", n.About, n.SetBy)
		}
		// The pod that no controller manages stops it, by name, and nothing is evicted.
		if _, _, err := Left(ctx, drainer, worker); collect.ClassOf(err) != collect.Refused || !strings.Contains(err.Error(), "default/alone") {
			t.Errorf("left with a lone pod: %v", err)
		}
		// One that someone else cordoned is waited for, and is not dcimsum's to uncordon.
		if already, err := Drain(ctx, drainer, cordoned, "dcimsum: shutdown by kim"); err != nil || !already {
			t.Errorf("the cordoned worker: %v %v", already, err)
		}
		if done, why, err := PutBack(ctx, drainer, cordoned); err != nil || done || why != "someone else cordoned it" {
			t.Errorf("put back the cordoned worker: %v %q %v", done, why, err)
		}
	case "2":
		// The lone pod is gone: one pod of the Deployment is evicted, and the budget holds the other.
		var what string
		until(t, "one pod to go", func() bool {
			left, w, err := Left(ctx, drainer, worker)
			if err != nil {
				t.Fatal(err)
			}
			what = w
			return left == 1 && strings.Contains(w, "disruption budget")
		})
		if !strings.Contains(what, "default/web-") || strings.Contains(what, "kindnet") || strings.Contains(what, "kube-proxy") {
			t.Errorf("left: %s", what)
		}
	case "3":
		// Without the budget the last one goes; the DaemonSet's pods stay and do not count.
		until(t, "the node to empty", func() bool {
			left, _, err := Left(ctx, drainer, worker)
			if err != nil {
				t.Fatal(err)
			}
			return left == 0
		})
		// The kubelet gives the boot id of its machine.
		if seen, err := Answers(ctx, drainer, worker); !seen.Answers || seen.Boot == "" || err != nil {
			t.Errorf("answers: %+v %v", seen, err)
		}
		if done, _, err := PutBack(ctx, drainer, worker); err != nil || !done {
			t.Fatalf("uncordon: %v %v", done, err)
		}
		if n := read()[worker]; n.About.Drained || n.About.Ours {
			t.Errorf("read after the uncordon: %+v", n.About)
		}
		if done, why, err := PutBack(ctx, drainer, worker); err != nil || done || why != "it takes pods already" {
			t.Errorf("uncordon twice: %v %q %v", done, why, err)
		}
	default:
		t.Fatalf("no phase %q", phase)
	}
}
