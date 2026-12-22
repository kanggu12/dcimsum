package example

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// A node of the example stops answering while its machine restarts, and answers again with a new
// boot, as a cluster tells a start: an order that puts it back waits for that.
func TestExampleNodeStarts(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, storetest.Where(t, filepath.Join(t.TempDir(), "dcimsum.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	w, machines := world(t)
	// A machine's second is 20 ms here. With one of 1 ms the node was silent for so short a time that a
	// busy machine, or a database server that took a moment to answer, never saw it.
	w.SetPace(20 * time.Millisecond)
	w.Know(st)
	var dev *model.Device
	err = st.Write(ctx, func(tx *sql.Tx) error {
		for _, d := range machines {
			if d.Name != "cn002" {
				continue
			}
			in := d.DeviceInput
			in.Status, in.CollectEnabled, in.HeightU, in.Face, in.Bays, in.Bay, in.PDUPhases, in.SSHPort, in.BMCProtocol, in.BMCTLS = "active", true, 1, "front", 1, 1, 1, 22, "auto", "pin"
			id, err := st.CreateDevice(ctx, tx, &in, false)
			if err != nil {
				return err
			}
			dev, err = st.GetDevice(ctx, tx, id)
			return err
		}
		return nil
	})
	if err != nil || dev == nil {
		t.Fatal(err)
	}
	slurm := &model.Cluster{ClusterFields: model.ClusterFields{Name: "slurm-cn", Kind: "slurm"}}
	before, err := w.Answers(ctx, slurm, "cn002")
	if err != nil || !before.Answers || before.Boot == "" {
		t.Fatalf("before: %+v %v", before, err)
	}
	if err := w.Control(dev).Send(ctx, collect.Order{Action: collect.OrderForceRestart}); err != nil {
		t.Fatal(err)
	}
	// look waits until the node answers or not, as asked.
	look := func(answers bool) collect.NodeSeen {
		t.Helper()
		for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
			if seen, err := w.Answers(ctx, slurm, "cn002"); err == nil && seen.Answers == answers {
				return seen
			}
		}
		t.Fatalf("it never answered %v", answers)
		return collect.NodeSeen{}
	}
	look(false)
	if after := look(true); after.Boot == before.Boot {
		t.Errorf("the same boot after a restart: %q", after.Boot)
	}
	if _, err := w.Answers(ctx, slurm, "cn099"); collect.ClassOf(err) != collect.NotConfigured {
		t.Errorf("a node that is not there: %v", err)
	}
}

// The example's nodes go out of work and back as a Slurm and a Kubernetes would take them, and what
// someone else set aside stays so.
func TestExampleDrain(t *testing.T) {
	w, _ := world(t)
	// A machine's second is a millisecond here, so the work of a node ends in 20 ms.
	w.SetPace(time.Millisecond)
	slurm := &model.Cluster{ClusterFields: model.ClusterFields{Name: "slurm-cn", Kind: "slurm"}}
	k8s := &model.Cluster{ClusterFields: model.ClusterFields{Name: "k8s-gpu", Kind: "kubernetes"}}

	if already, err := w.Drain(k8s, "gpu01", "dcimsum: shutdown by kim"); err != nil || already {
		t.Fatalf("drain gpu01: %v %v", already, err)
	}
	// Its pods are evicted after some time, and the DaemonSet's are not counted.
	if left, what, err := w.Left(k8s, "gpu01"); err != nil || left < 3 || what == "" {
		t.Errorf("at once: %d %q %v", left, what, err)
	}
	if already, _ := w.Drain(k8s, "gpu01", "dcimsum: shutdown by kim"); !already {
		t.Error("drained twice")
	}
	time.Sleep(25 * time.Millisecond)
	if left, what, err := w.Left(k8s, "gpu01"); err != nil || left != 0 || what != "" {
		t.Errorf("after: %d %q %v", left, what, err)
	}
	for _, n := range (&nodes{at: time.Now(), made: time.Now(), w: w}).kubernetes().Nodes {
		if n.Name == "gpu01" && (!n.About.Ours || !n.About.Drained || n.State != model.NodeDrained || *n.About.Pods != daemonPods || n.SetBy != "dcimsum: shutdown by kim") {
			t.Errorf("read: %+v %s %s", n.About, n.State, n.SetBy)
		}
	}
	if done, _, err := w.PutBack(k8s, "gpu01"); err != nil || !done {
		t.Errorf("put back: %v %v", done, err)
	}
	if done, why, _ := w.PutBack(k8s, "gpu01"); done || why != "it takes work already" {
		t.Errorf("put back twice: %v %q", done, why)
	}
	// Someone put it back while dcimsum waited.
	if _, _, err := w.Left(k8s, "gpu01"); collect.ClassOf(err) != collect.Refused {
		t.Errorf("left after a put back: %v", err)
	}

	// The GPU server that someone cordoned, and the compute node someone drained, are theirs.
	if already, err := w.Drain(k8s, lostGPU, "dcimsum: shutdown by kim"); err != nil || !already {
		t.Errorf("%s: %v %v", lostGPU, already, err)
	}
	if done, why, _ := w.PutBack(slurm, dyingDisk); done || why != "someone else set it aside: disk 2 to be replaced" {
		t.Errorf("%s: %v %q", dyingDisk, done, why)
	}
	if _, err := w.Drain(slurm, "cn061", "dcimsum: shutdown by kim"); collect.ClassOf(err) != collect.NotConfigured {
		t.Errorf("a node that is not there: %v", err)
	}
	// Slurm counts jobs; the reading says how many run on each node.
	for _, n := range (&nodes{at: noon, made: noon, w: w}).slurm().Nodes {
		if n.About.Jobs == nil || (n.State != model.NodeReady && *n.About.Jobs != 0) || (n.Says == "IDLE" && *n.About.Jobs != 0) || (n.Says == "ALLOCATED" && *n.About.Jobs == 0) {
			t.Errorf("%s %s with %v jobs", n.Name, n.Says, n.About.Jobs)
		}
	}
}
