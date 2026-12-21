package store

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// schema021 is the schema of 0.2.1, the last release before the power steps.
const schema021 = 4

// A database of 0.2.1 with a cluster of each kind, a node of a device, and an order that was carried
// out comes up to date with every row it had: the clusters do not let dcimsum take nodes out of work,
// the orders went to the BMC without it, and steps are written for them from then on.
func TestUpgradeToPowerSteps(t *testing.T) {
	ctx := context.Background()
	s, _ := openAt(t, schema021)
	// Written as 0.2.1 wrote them, by the columns there were.
	write(t, s, func(tx *sql.Tx) error {
		for _, st := range []string{
			"INSERT INTO devices (id, name, kind, created_at, updated_at) VALUES (9, 'cn001', 'server', 1, 2)",
			"INSERT INTO jobs (id, kind, state, actor, created_at, started_at, finished_at, total, done, params) VALUES (4, 'power', 'done', 'admin', 1, 2, 3, 1, 1, '{\"action\":\"shutdown\"}')",
			"INSERT INTO power_actions (id, device_id, job_id, action, state, source, power_before, power_after, actor, created_at, sent_at, finished_at) VALUES (6, 9, 4, 'shutdown', 'confirmed', 'redfish', 'on', 'off', 'admin', 1, 2, 3)",
			"INSERT INTO power_actions (id, device_id, action, boot_device, boot_always, state, actor, created_at, finished_at) VALUES (7, 9, 'boot', 'network', 1, 'failed', 'admin', 4, 5)",
			"INSERT INTO clusters (id, name, kind, device_id, labels, description, created_at, updated_at) VALUES (2, 'slurm-cn', 'slurm', 9, '[\"hpc\"]', 'The compute nodes', 1, 2)",
			"INSERT INTO clusters (id, name, kind, url, has_secret, software, answered_at, created_at, updated_at) VALUES (3, 'k8s-gpu', 'kubernetes', 'https://198.51.100.90:6443', 1, 'Kubernetes v1.35.0', 7, 1, 2)",
			"INSERT INTO clusters (id, name, kind, url, enabled, created_at, updated_at) VALUES (5, 'metrics', 'prometheus', 'http://203.0.113.90:9090', 0, 1, 2)",
			"INSERT INTO cluster_nodes (cluster_id, name, addresses, device_id, matched, state, says, since, reason, set_by, about) VALUES (2, 'cn001', '[]', 9, 'name', 'drained', 'IDLE+DRAIN', 5, 'memory upgrade', 'ops', '{\"cpus\":64,\"drained\":true}')",
			"INSERT INTO cluster_nodes (cluster_id, name, addresses, matched, state, since) VALUES (3, 'k8s-cp01', '[\"198.51.100.90\"]', 'none', 'ready', 6)",
		} {
			if _, err := tx.ExecContext(ctx, st); err != nil {
				return fmt.Errorf("%s: %w", st, err)
			}
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO cluster_secrets (cluster_id, sealed) VALUES (3, ?)", []byte("\x00sealed\xff"))
		return err
	})
	had := schemaOf(t, s)
	before := everything(t, s, had)
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	after := everything(t, s, had)
	delete(before, "meta")
	delete(after, "meta")
	if !reflect.DeepEqual(before, after) {
		t.Errorf("was\n%v\nand is\n%v", before, after)
	}
	if len(before["power_actions"]) != 2 || len(before["clusters"]) != 3 || len(before["cluster_nodes"]) != 2 {
		t.Fatalf("the rows were not read: %v", before)
	}

	// What is new has the values that keep things as they were.
	for _, id := range []int64{2, 3, 5} {
		if c, err := s.GetCluster(ctx, s.Read(), id); err != nil || c.Drain {
			t.Errorf("cluster %d: %+v %v", id, c, err)
		}
	}
	actions, _, err := s.ListPowerActions(ctx, s.Read(), PowerActionFilter{DeviceID: 9})
	if err != nil || len(actions) != 2 {
		t.Fatalf("%+v %v", actions, err)
	}
	for _, a := range actions {
		if a.Via != model.ViaBMC || a.Outlet != "" || a.Drain || a.DrainWait != 0 || a.PutBack {
			t.Errorf("order %d: %+v", a.ID, a.PowerOptions)
		}
	}
	// The node someone drained in 0.2.1 is theirs, and is not one dcimsum may put back.
	nodes, err := s.PowerNodes(ctx, s.Read(), []int64{9})
	if err != nil || len(nodes) != 1 || !nodes[0].OutOfWork || nodes[0].Ours || nodes[0].CanDrain || nodes[0].Jobs != nil {
		t.Errorf("%+v %v", nodes, err)
	}
	// An order of before has steps from now on, and they go with it.
	job, action := int64(4), int64(6)
	write(t, s, func(tx *sql.Tx) error {
		return s.AddPowerStep(ctx, tx, &model.PowerStep{JobID: &job, DeviceID: 9, PowerActionID: &action, At: 8, Step: model.StepPutBack, Target: "slurm-cn/cn001", State: model.StepSkipped, Detail: "someone else drained it"}, "admin", "cn001")
	})
	if got, err := s.ListPowerSteps(ctx, s.Read(), PowerStepFilter{ActionID: action}); err != nil || len(got) != 1 || got[0].DeviceName != "cn001" {
		t.Errorf("%+v %v", got, err)
	}
}
