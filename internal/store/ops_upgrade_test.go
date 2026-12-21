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
		// The secret as bytes, which each database writes its own way.
		if _, err := tx.ExecContext(ctx, "INSERT INTO credentials (id, name, kind, secret, created_at, updated_at) VALUES (3, 'pdu-read', 'snmp_v2c', ?, 1, 2)", []byte("\x00sealed")); err != nil {
			return err
		}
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
			// The tables that say what a credential is for, which SQLite makes again: a device's own
			// choice, and rules of which the last was deleted, whose number is not given again.
			"INSERT INTO devices (id, name, kind, host_ip, snmp_enabled, created_at, updated_at) VALUES (10, 'pdu-a1', 'pdu', '192.0.2.41', 1, 1, 2)",
			"INSERT INTO device_credentials (device_id, purpose, credential_id) VALUES (10, 'snmp', 3)",
			// Numbered by the database, as the store has them: rules 1 and 2.
			"INSERT INTO credential_rules (credential_id, purpose, match, value, priority, created_at, updated_at) VALUES (3, 'snmp', 'name_glob', 'pdu-*', 5, 1, 2)",
			"INSERT INTO credential_rules (credential_id, purpose, match, value, created_at, updated_at) VALUES (3, 'snmp', 'all', '', 1, 2)",
			"DELETE FROM credential_rules WHERE id = 2",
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

	// A credential for switching outlets can be given now, to a device and by a rule; a rule's
	// number goes on from the deleted one; and a purpose there is not is still refused.
	var rule int64
	write(t, s, func(tx *sql.Tx) (err error) {
		if err = s.SetDeviceCredential(ctx, tx, 10, "snmp_write", 3); err != nil {
			return err
		}
		rule, err = s.CreateCredentialRule(ctx, tx, &model.CredentialRuleInput{CredentialID: 3, Purpose: "snmp_write", Match: "name_glob", Value: "pdu-*"})
		return err
	})
	if rule != 3 {
		t.Errorf("the new rule is %d", rule)
	}
	creds, err := s.ResolveCredentials(ctx, s.Read(), 10)
	if err != nil || creds["snmp"].CredentialID != 3 || creds["snmp_write"].Via != "device" {
		t.Errorf("%+v %v", creds, err)
	}
	for _, st := range []string{
		"INSERT INTO device_credentials (device_id, purpose, credential_id) VALUES (9, 'telnet', 3)",
		"INSERT INTO credential_rules (credential_id, purpose, match, created_at, updated_at) VALUES (3, 'telnet', 'all', 1, 2)",
	} {
		if _, err := s.w.ExecContext(ctx, st); err == nil {
			t.Errorf("taken: %s", st)
		}
	}
}
