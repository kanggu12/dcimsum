package api

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// noBMCs is the collector of a server with no BMC to reach: it writes the order down, as the
// manager does, and leaves it open.
type noBMCs struct{ e *env }

func (noBMCs) CollectNow(context.Context, []int64, []string, *int64, string) (int64, error) {
	return 0, nil
}

func (noBMCs) Knock(context.Context, int64) ([]collect.ConnCheck, error) { return nil, nil }

// TryCredential takes the password "right" and no other.
func (noBMCs) TryCredential(_ context.Context, _ int64, c *model.Credential, sec vault.Secret) (*collect.Tried, error) {
	if sec.Secret != "right" {
		return &collect.Tried{Source: "ssh", Error: collect.AuthFailed, Detail: c.Username + " was refused"}, nil
	}
	return &collect.Tried{OK: true, Source: "ssh"}, nil
}

func (n noBMCs) Power(ctx context.Context, ids []int64, o collect.Order, userID *int64, actor string, with func(*sql.Tx, int64) error) (int64, error) {
	var job int64
	err := n.e.st.Write(ctx, func(tx *sql.Tx) (err error) {
		if job, err = n.e.st.CreateJob(ctx, tx, "power", userID, actor, int64(len(ids)), map[string]any{"device_ids": ids}); err != nil {
			return err
		}
		if err := with(tx, job); err != nil {
			return err
		}
		return n.e.st.OpenPowerActions(ctx, tx, job, ids, model.PowerAction{Action: o.Action, BootDevice: o.Device, BootAlways: o.Always, Actor: actor})
	})
	return job, err
}

func (n noBMCs) PutBack(ctx context.Context, ids []int64, userID *int64, actor string, with func(*sql.Tx, int64) error) (int64, error) {
	var job int64
	err := n.e.st.Write(ctx, func(tx *sql.Tx) (err error) {
		if job, err = n.e.st.CreateJob(ctx, tx, "put_back", userID, actor, int64(len(ids)), map[string]any{"device_ids": ids}); err != nil {
			return err
		}
		return with(tx, job)
	})
	return job, err
}

func (noBMCs) BMCNow(_ context.Context, d *model.Device) (string, *collect.BMCState, error) {
	if d.Name == "n2" {
		return "", nil, collect.Errorf(collect.Unreachable, "no answer")
	}
	return "ipmi", &collect.BMCState{Power: "on", BootDevice: "none", Actions: []string{"on"}}, nil
}

func powerServer(t *testing.T) (*env, *client) {
	e := newEnv(t)
	e.srv.collect = noBMCs{e}
	a := e.setup()
	for _, n := range []string{"n1", "n2", "n3"} {
		a.do("POST", "/devices", map[string]any{"name": n, "kind": "server"}).want(t, 201)
	}
	return e, a
}

// Who may give orders is the installation's choice: admins, or operators too. A viewer never may.
func TestPowerRole(t *testing.T) {
	e, a := powerServer(t)
	op, vw := e.user(a, "oh", "operator"), e.user(a, "vee", "viewer")
	on := map[string]any{"device_ids": []int{1}, "action": "identify_on"}
	if r := op.do("POST", "/power", on).want(t, 403, "forbidden"); !strings.Contains(r.body["detail"].(string), "admin role") {
		t.Errorf("the refusal: %v", r.body["detail"])
	}
	for c, want := range map[*client]bool{a: true, op: false, vw: false} {
		if got := c.do("GET", "/auth/me", nil).want(t, 200).body["can_power"]; got != want {
			t.Errorf("can_power is %v, want %v", got, want)
		}
	}
	set := func(role string, status int) {
		t.Helper()
		version := a.do("GET", "/settings", nil).want(t, 200).header.Get("ETag")
		a.do("PUT", "/settings", map[string]any{"values": map[string]any{"power.role": role}}, "If-Match", version).want(t, status)
	}
	set("viewer", 422)
	set("operator", 200)
	vw.do("POST", "/power", on).want(t, 403, "forbidden")
	op.do("POST", "/power", on).want(t, 202)
	if op.do("GET", "/auth/me", nil).want(t, 200).body["can_power"] != true {
		t.Error("an operator is not told that they may")
	}
	// Looking at what was done needs no more than any other look; asking the BMC does.
	vw.do("GET", "/power/actions", nil).want(t, 200)
	vw.do("GET", "/devices/1/power", nil).want(t, 403, "forbidden")
}

// An order is in the audit log and in the list, and what cannot be is refused whole.
func TestOrderPower(t *testing.T) {
	_, a := powerServer(t)
	job := a.do("POST", "/power", map[string]any{"device_ids": []int{1, 2, 1}, "action": "boot", "boot_device": "network", "boot_always": true}).want(t, 202).body["job_id"]
	list := a.do("GET", "/power/actions?open=true", nil).want(t, 200).body
	if list["total"] != 2.0 {
		t.Fatalf("%v orders, want one for each of two devices", list["total"])
	}
	first := list["items"].([]any)[1].(map[string]any)
	if first["device_name"] != "n1" || first["action"] != "boot" || first["boot_device"] != "network" || first["boot_always"] != true || first["job_id"] != job || first["actor"] != "admin" || first["state"] != "queued" {
		t.Errorf("the order: %v", first)
	}
	log := a.do("GET", "/audit", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)
	if log["action"] != "device.power_boot" || !strings.Contains(log["summary"].(string), "n1, n2") {
		t.Errorf("the audit log: %v %v", log["action"], log["summary"])
	}

	if r := a.do("POST", "/power", map[string]any{"device_ids": []int{3, 2}, "action": "force_off"}).want(t, 409, "power_busy"); !strings.Contains(r.body["detail"].(string), "n2") {
		t.Errorf("the refusal does not say which device: %v", r.body["detail"])
	}
	for _, c := range []struct {
		body   map[string]any
		status int
		code   string
	}{
		{map[string]any{"device_ids": []int{3, 99}, "action": "on"}, 404, "not_found"},
		{map[string]any{"device_ids": []int{3}, "action": "boot"}, 422, "required"},
		{map[string]any{"device_ids": []int{3}, "action": "on", "boot_device": "disk"}, 422, "invalid"},
		{map[string]any{"device_ids": []int{3}, "action": "explode"}, 422, "invalid"},
		{map[string]any{"device_ids": []int{}, "action": "on"}, 422, "invalid"},
	} {
		a.do("POST", "/power", c.body).want(t, c.status, c.code)
	}
	if n := a.do("GET", "/power/actions?device_id=3", nil).want(t, 200).body["total"]; n != 0.0 {
		t.Errorf("a refused order left %v behind", n)
	}
}

// The state is asked of the BMC; one that does not answer is an answer too.
func TestDevicePower(t *testing.T) {
	e, a := powerServer(t)
	if b := a.do("GET", "/devices/1/power", nil).want(t, 200).body; b["power"] != "on" || b["source"] != "ipmi" || b["error_class"] != "" || b["boot_devices"] == nil {
		t.Errorf("%v", b)
	}
	if b := a.do("GET", "/devices/2/power", nil).want(t, 200).body; b["power"] != "" || b["error_class"] != "unreachable" {
		t.Errorf("%v", b)
	}
	a.do("GET", "/devices/99/power", nil).want(t, 404, "not_found")
	// A server that does not collect turns nothing off either.
	e.srv.collect = nil
	a.do("GET", "/devices/1/power", nil).want(t, 503, "stopping")
	a.do("POST", "/power", map[string]any{"device_ids": []int{1}, "action": "off"}).want(t, 422)
	a.do("POST", "/power", map[string]any{"device_ids": []int{1}, "action": "shutdown"}).want(t, 503, "stopping")
}

// A job of orders is stopped only by those who may give them: a restart stopped halfway leaves the
// machine off.
func TestStoppingOrders(t *testing.T) {
	e, a := powerServer(t)
	op := e.user(a, "oh", "operator")
	start := func(kind string) string {
		id, err := e.srv.jobs.Start(context.Background(), jobs.Spec{Kind: kind, Total: 1}, func(ctx context.Context, _ *jobs.Job) (any, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		})
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("/jobs/%d/cancel", id)
	}
	op.do("POST", start("collect"), nil).want(t, 202)
	orders := start(collect.PowerJob)
	op.do("POST", orders, nil).want(t, 403, "forbidden")
	a.do("POST", orders, nil).want(t, 202)
}
