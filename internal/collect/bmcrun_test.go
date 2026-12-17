package collect

import (
	"database/sql"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// bmcDevice is a device with a BMC on auto and its credential.
func bmcDevice(e *env) int64 {
	b := e.cred("bmc", "bmc", "admin", "none", vault.Secret{Secret: "pw"})
	dev := e.device("node", func(d *model.DeviceInput) {
		d.BMCAddress = ptr("192.0.2.200")
		d.BMCProtocol = "auto"
	})
	e.give(dev, "bmc", b)
	return dev
}

// count is a number from one query.
func (e *env) count(query string, args ...any) int {
	e.t.Helper()
	var n int
	e.write(func(tx *sql.Tx) error { return tx.QueryRowContext(e.ctx, query, args...).Scan(&n) })
	return n
}

// A BMC on auto read over IPMI, then over Redfish with the same values: both report the same
// keys, so the history gains nothing, and a fact the complete Redfish read no longer reports is
// gone, as after any complete read.
func TestBMCProtocolSwitchKeepsHistory(t *testing.T) {
	e := newEnv(t)
	dev := bmcDevice(e)
	e.bmc.mu.Lock()
	e.bmc.source = "ipmi"
	e.bmc.fn = func(BMCTarget, BMCScope) (*Result, error) {
		return &Result{Facts: map[string]any{"bmc.power_state": "on", "bmc.system.serial": "SN-1", "bmc.ipmi_version": "2.0"}, Missing: map[string]string{}}, nil
	}
	e.bmc.mu.Unlock()
	e.collect([]int64{dev}, "bmc")
	n1 := e.count("SELECT count(*) FROM fact_changes WHERE device_id = ?", dev)

	e.bmc.mu.Lock()
	e.bmc.source = "redfish"
	e.bmc.fn = func(BMCTarget, BMCScope) (*Result, error) {
		return &Result{Facts: map[string]any{"bmc.power_state": "on", "bmc.system.serial": "SN-1"}, Missing: map[string]string{}}, nil
	}
	e.bmc.mu.Unlock()
	e.collect([]int64{dev}, "bmc")
	n2 := e.count("SELECT count(*) FROM fact_changes WHERE device_id = ?", dev)
	left := e.count("SELECT count(*) FROM facts WHERE device_id = ? AND key = 'bmc.ipmi_version'", dev)
	if r := e.runs(dev); r[0].Source != "redfish" || r[1].Source != "ipmi" {
		t.Fatalf("runs %+v", r)
	}
	// The history: the two facts, and the one that is gone.
	if n2 != n1+1 || left != 0 {
		t.Fatalf("history rows %d after IPMI, %d after Redfish; bmc.ipmi_version rows left %d", n1, n2, left)
	}
	if n := e.count("SELECT count(*) FROM facts WHERE device_id = ? AND source <> 'bmc'", dev); n != 0 {
		t.Fatalf("%d BMC facts not kept under the source bmc", n)
	}
}
