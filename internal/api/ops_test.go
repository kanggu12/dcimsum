package api

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// opsBMCs is noBMCs that keeps the last order it was given and puts nodes back as a job.
type opsBMCs struct {
	noBMCs
	last *collect.Order
}

func (o *opsBMCs) Power(ctx context.Context, ids []int64, order collect.Order, userID *int64, actor string, with func(*sql.Tx, int64) error) (int64, error) {
	o.last = &order
	return o.noBMCs.Power(ctx, ids, order, userID, actor, with)
}

func (o *opsBMCs) PutBack(ctx context.Context, ids []int64, userID *int64, actor string, with func(*sql.Tx, int64) error) (int64, error) {
	var job int64
	err := o.e.st.Write(ctx, func(tx *sql.Tx) (err error) {
		if job, err = o.e.st.CreateJob(ctx, tx, collect.PutBackJob, userID, actor, int64(len(ids)), map[string]any{"device_ids": ids}); err != nil {
			return err
		}
		return with(tx, job)
	})
	return job, err
}

// The options of an order: only with the orders they mean something for, kept in the audit log and
// given to the job.
func TestOrderDrainOptions(t *testing.T) {
	e := newEnv(t)
	bmcs := &opsBMCs{noBMCs: noBMCs{e}}
	e.srv.collect = bmcs
	a := e.setup()
	a.do("POST", "/devices", map[string]any{"name": "n1", "kind": "server"}).want(t, 201)
	order := func(body map[string]any) map[string]any {
		body["device_ids"] = []int{1}
		return body
	}
	for _, bad := range []map[string]any{
		{"action": "on", "drain": true},
		{"action": "identify_on", "drain": true},
		{"action": "shutdown", "drain_wait_min": 5},
		{"action": "shutdown", "drain": true, "drain_wait_min": 1441},
		{"action": "shutdown", "put_back": true},
		{"action": "force_off", "put_back": true},
	} {
		a.do("POST", "/power", order(bad)).want(t, 422)
	}
	if bmcs.last != nil {
		t.Fatalf("an order went out: %+v", bmcs.last)
	}
	a.do("POST", "/power", order(map[string]any{"action": "shutdown", "drain": true})).want(t, 202)
	if o := bmcs.last.Options; !o.Drain || o.DrainWait != 3600 || o.PutBack {
		t.Errorf("%+v", o)
	}
	items, err := e.st.ListAudit(context.Background(), e.st.Read(), store.AuditFilter{Entity: "device", EntityID: 1, Limit: 1})
	if err != nil || len(items) != 1 || items[0].Action != "device.power_shutdown" || !strings.Contains(string(items[0].After), `"drain_wait_min":60`) {
		t.Errorf("audit %v %+v", err, items)
	}
	e.st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE power_actions SET finished_at = 1, state = 'failed'")
		return err
	})
	a.do("POST", "/power", order(map[string]any{"action": "restart", "drain": true, "drain_wait_min": 5, "put_back": true})).want(t, 202)
	if o := bmcs.last.Options; !o.Drain || o.DrainWait != 300 || !o.PutBack {
		t.Errorf("%+v", o)
	}
}

// What the clusters say of devices before they are switched off, and putting nodes back, with the
// roles each needs.
func TestPowerNodesAndPutBack(t *testing.T) {
	e := newEnv(t)
	bmcs := &opsBMCs{noBMCs: noBMCs{e}}
	e.srv.collect = bmcs
	a := e.setup()
	en := e.reading()
	k := newKube(t)
	gpu := a.do("POST", "/devices", map[string]any{"name": "gpu01", "kind": "server"}).want(t, 201)
	id := int64(gpu.body["id"].(float64))
	made := a.do("POST", "/clusters", map[string]any{"name": "k8s", "kind": "kubernetes", "enabled": true, "issues": true, "drain": true, "url": k.URL, "secret": kubeToken}).want(t, 201)
	if made.body["drain"] != true {
		t.Errorf("%s", made.raw)
	}
	if err := en.ReadNow(context.Background(), int64(made.body["id"].(float64))); err != nil {
		t.Fatal(err)
	}
	op, vw := e.user(a, "oh", "operator"), e.user(a, "vee", "viewer")
	// A viewer reads them as the cluster pages show them.
	vw.do("POST", "/power/nodes", map[string]any{"device_ids": []int64{id}}).want(t, 200)
	r := op.do("POST", "/power/nodes", map[string]any{"device_ids": []int64{id, id}}).want(t, 200)
	items := r.body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("%s", r.raw)
	}
	if n := items[0].(map[string]any); n["node"] != "gpu01" || n["kind"] != "kubernetes" || n["can_drain"] != true || n["ours"] != false || n["answered_at"] == nil || n["stale"] != false {
		t.Errorf("%v", n)
	}
	// A Prometheus has no nodes to take out of work.
	prom := a.do("POST", "/clusters", map[string]any{"name": "alerts", "kind": "prometheus", "enabled": false, "issues": true, "drain": true, "url": k.URL}).want(t, 201)
	if prom.body["drain"] == true {
		t.Errorf("%s", prom.raw)
	}

	// Putting back needs the role that orders need.
	op.do("POST", "/power/put-back", map[string]any{"device_ids": []int64{id}}).want(t, 403, "forbidden")
	job := a.do("POST", "/power/put-back", map[string]any{"device_ids": []int64{id}}).want(t, 202)
	if got := e.audits(t, id); !strings.Contains(fmt.Sprint(got), "device.power_put_back") {
		t.Errorf("audit %v", got)
	}
	// Its steps, and those of a device, for anyone who may look.
	if err := e.st.Write(context.Background(), func(tx *sql.Tx) error {
		j := int64(job.body["job_id"].(float64))
		return e.st.AddPowerStep(context.Background(), tx, &model.PowerStep{JobID: &j, DeviceID: id, Step: model.StepPutBack, Target: "k8s/gpu01", State: model.StepDone, Detail: "uncordoned"}, "admin", "gpu01")
	}); err != nil {
		t.Fatal(err)
	}
	vw.do("GET", "/power/steps", nil).want(t, 422)
	for _, q := range []string{fmt.Sprintf("job_id=%v", job.body["job_id"]), fmt.Sprintf("device_id=%d", id)} {
		r := vw.do("GET", "/power/steps?"+q, nil).want(t, 200)
		if s := r.body["items"].([]any); len(s) != 1 || s[0].(map[string]any)["target"] != "k8s/gpu01" || s[0].(map[string]any)["state"] != "done" {
			t.Errorf("%s: %s", q, r.raw)
		}
	}
	// A server that does not collect says so.
	e.srv.collect = nil
	a.do("POST", "/power/put-back", map[string]any{"device_ids": []int64{id}}).want(t, 503)
}
