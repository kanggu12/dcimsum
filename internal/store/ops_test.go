package store

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// What the clusters say of devices for the power dialog: the jobs or pods on each node, whether it
// takes work and whether dcimsum took it out, and only of clusters that are read.
func TestPowerNodes(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	var one, two int64
	write(t, s, func(tx *sql.Tx) (err error) {
		a, b := device("gpu01"), device("gpu02")
		if one, err = s.CreateDevice(ctx, tx, &a, false); err == nil {
			two, err = s.CreateDevice(ctx, tx, &b, false)
		}
		return err
	})
	id, read := cluster(t, s, "k8s")
	pods := int64(4)
	busy := node("gpu01", model.NodeReady)
	busy.About.Pods = &pods
	cordoned := node("gpu02", model.NodeDrained)
	cordoned.About.Drained, cordoned.About.Ours = true, true
	read(busy, cordoned)
	list, err := s.PowerNodes(ctx, s.Read(), []int64{two, one})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].DeviceID != two || list[1].DeviceID != one {
		t.Fatalf("%+v", list)
	}
	if n := list[0]; !n.OutOfWork || !n.Ours || n.CanDrain || n.Kind != "kubernetes" || n.AnsweredAt == nil || n.Stale {
		t.Errorf("%+v", n)
	}
	if n := list[1]; n.Pods == nil || *n.Pods != 4 || n.OutOfWork || n.Ours || n.Cluster != "k8s" {
		t.Errorf("%+v", n)
	}
	// Only those of clusters that let dcimsum take nodes out of work are an order's.
	if got, _ := s.DeviceNodesOf(ctx, s.Read(), one, true); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	c, _ := s.GetCluster(ctx, s.Read(), id)
	c.Drain = true
	write(t, s, func(tx *sql.Tx) error {
		_, err := s.UpdateCluster(ctx, tx, id, c.Version, &c.ClusterFields)
		return err
	})
	if got, _ := s.DeviceNodesOf(ctx, s.Read(), one, true); len(got) != 1 || !got[0].CanDrain {
		t.Errorf("%+v", got)
	}
	// A cluster that is not read says nothing.
	c, _ = s.GetCluster(ctx, s.Read(), id)
	c.Enabled = false
	write(t, s, func(tx *sql.Tx) error {
		_, err := s.UpdateCluster(ctx, tx, id, c.Version, &c.ClusterFields)
		return err
	})
	if got, _ := s.PowerNodes(ctx, s.Read(), []int64{one, two}); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

// Steps are written with their entry in the audit log, listed by job, order or device, and those of
// jobs that put nodes back on their own go with the audit log's age.
func TestPowerSteps(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	var dev, job int64
	write(t, s, func(tx *sql.Tx) (err error) {
		in := device("cn1")
		if dev, err = s.CreateDevice(ctx, tx, &in, false); err != nil {
			return err
		}
		job, err = s.CreateJob(ctx, tx, "put_back", nil, "kim", 1, nil)
		return err
	})
	long := strings.Repeat("x", 3000)
	write(t, s, func(tx *sql.Tx) error {
		for _, st := range []*model.PowerStep{
			{JobID: &job, DeviceID: dev, Step: model.StepDrain, Target: "hpc/cn1", State: model.StepDone, Detail: "dcimsum: shutdown by kim"},
			{JobID: &job, DeviceID: dev, Step: model.StepWait, Target: "hpc/cn1", State: model.StepTimeout, Detail: long},
		} {
			if err := s.AddPowerStep(ctx, tx, st, "kim", "cn1"); err != nil {
				return err
			}
		}
		return nil
	})
	got, err := s.ListPowerSteps(ctx, s.Read(), PowerStepFilter{JobID: job})
	if err != nil || len(got) != 2 || got[0].Step != model.StepDrain || got[1].State != model.StepTimeout || len(got[1].Detail) > 2000 {
		t.Fatalf("%v %+v", err, got)
	}
	if got, _ := s.ListPowerSteps(ctx, s.Read(), PowerStepFilter{DeviceID: dev, Limit: 1}); len(got) != 1 || got[0].Step != model.StepWait {
		t.Errorf("the newest of the device: %+v", got)
	}
	audit, _ := s.ListAudit(ctx, s.Read(), AuditFilter{Entity: "device", EntityID: dev, Limit: 10})
	var actions []string
	for _, a := range audit {
		actions = append(actions, a.Action+" "+a.Actor+" "+a.Summary)
	}
	if !slices.Equal(actions, []string{"device.power_wait kim cn1", "device.power_drain kim cn1"}) {
		t.Errorf("%v", actions)
	}
	// A step that is not of the list's words is refused by the database.
	err = s.Write(ctx, func(tx *sql.Tx) error {
		return s.AddPowerStep(ctx, tx, &model.PowerStep{DeviceID: dev, Step: "explode", State: model.StepDone}, "kim", "cn1")
	})
	if err == nil {
		t.Error("a step of no kind was written")
	}
	// Steps go with their device.
	write(t, s, func(tx *sql.Tx) error { _, err := tx.Exec("DELETE FROM devices WHERE id = ?", dev); return err })
	if got, _ := s.ListPowerSteps(ctx, s.Read(), PowerStepFilter{JobID: job}); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}
