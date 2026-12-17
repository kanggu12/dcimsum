package collect

import "testing"

// A status read every few minutes leaves alone what only the full read knows: why an
// inventory fact is missing, and the full read's raw output.
func TestStatusReadKeepsTheFullRead(t *testing.T) {
	e := newEnv(t)
	dev := bmcDevice(e)
	e.bmc.mu.Lock()
	e.bmc.fn = func(_ BMCTarget, scope BMCScope) (*Result, error) {
		if scope == Full {
			return &Result{Facts: map[string]any{"bmc.power_state": "on", "bmc.system.serial": "SN-1"},
				Missing: map[string]string{"bmc.firmware": "unsupported", "bmc.sensors": "error"}, Raw: []byte(`{"read":"full"}`)}, nil
		}
		return &Result{Facts: map[string]any{"bmc.power_state": "on", "bmc.sensors": []any{}}, Missing: map[string]string{}, Raw: []byte(`{"read":"status"}`)}, nil
	}
	e.bmc.mu.Unlock()
	e.collect([]int64{dev}, "bmc")
	// A status read, as the schedule does.
	e.m.collectOne(e.ctx, dev, SourceBMC, false, nil, true, false)
	missing, err := e.s.ListMissing(e.ctx, e.s.Read(), dev)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, m := range missing {
		got[m.Key] = m.Reason
	}
	// The firmware is still missing as the full read said; the sensors were read since.
	if got["bmc.firmware"] != "unsupported" || got["bmc.sensors"] != "" {
		t.Fatalf("missing after a status read: %v", got)
	}
	full, _, err := e.s.RawOutput(e.ctx, e.s.Read(), dev, "redfish", "")
	if err != nil || string(full) != `{"read":"full"}` {
		t.Fatalf("raw output after a status read: %q %v", full, err)
	}
	status, _, err := e.s.RawOutput(e.ctx, e.s.Read(), dev, "redfish", "status")
	if err != nil || string(status) != `{"read":"status"}` {
		t.Fatalf("the status read's raw output: %q %v", status, err)
	}
}
