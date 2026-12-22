package api

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// switchingBMCs is opsBMCs that says outlets of PDUs named pdu-* can be switched.
type switchingBMCs struct {
	opsBMCs
}

func (s *switchingBMCs) CanSwitch(_ context.Context, pdu *model.Device) (string, string) {
	if strings.HasPrefix(pdu.Name, "pdu-") {
		return "", ""
	}
	return model.SwitchNoWriteCredential, pdu.Name + " has no SNMP credential for switching outlets (snmp_write)"
}

func (s *switchingBMCs) Switchable(ctx context.Context, list []model.PowerOutlet) error {
	for i := range list {
		list[i].WhyCode, list[i].Why = s.CanSwitch(ctx, &model.Device{DeviceInput: model.DeviceInput{Name: list[i].PDUName}})
		list[i].Switchable = list[i].WhyCode == ""
	}
	return nil
}

// Orders through outlets: the orders outlets take, one outlet of one PDU alone, kept in the audit log
// and given to the job; the outlets of a device, and the switch of a PDU's page, with the roles each
// needs.
func TestOutletOrdersAPI(t *testing.T) {
	e := newEnv(t)
	bmcs := &switchingBMCs{opsBMCs{noBMCs: noBMCs{e}}}
	e.srv.collect = bmcs
	a := e.setup()
	st := a.do("POST", "/devices", map[string]any{"name": "st01", "kind": "storage"}).want(t, 201).body["id"]
	pdu := a.do("POST", "/devices", map[string]any{"name": "pdu-a1", "kind": "pdu", "pdu_outlets": 8}).want(t, 201).body["id"]
	other := a.do("POST", "/devices", map[string]any{"name": "rpdu-b1", "kind": "pdu"}).want(t, 201).body["id"]
	for _, c := range []struct {
		port string
		pdu  any
		end  string
	}{{"PSU1", pdu, "3"}, {"PSU2", other, "5"}} {
		a.do("POST", "/cables", map[string]any{"kind": "power", "a": map[string]any{"device_id": st, "port": c.port}, "b": map[string]any{"device_id": c.pdu, "port": c.end}}).want(t, 201)
	}

	for _, bad := range []map[string]any{
		{"device_ids": []any{st}, "action": "shutdown", "via": "outlets"},
		{"device_ids": []any{st}, "action": "restart", "via": "outlets"},
		{"device_ids": []any{st}, "action": "boot", "boot_device": "disk", "via": "outlets"},
		{"device_ids": []any{st}, "action": "force_off", "outlet": "3"},
		{"device_ids": []any{pdu}, "action": "force_off", "via": "outlet"},
		{"device_ids": []any{pdu, other}, "action": "force_off", "via": "outlet", "outlet": "3"},
		{"device_ids": []any{st}, "action": "force_off", "via": "outlet", "outlet": "3"},
		{"device_ids": []any{st}, "action": "on", "via": "sideways"},
	} {
		a.do("POST", "/power", bad).want(t, 422)
	}
	// One outlet of a PDU drains nothing: the PDU is a node of no cluster, and the device in the
	// outlet is not looked for. The answer says to order the device itself.
	for field, bad := range map[string]map[string]any{
		"drain":    {"device_ids": []any{pdu}, "action": "force_off", "via": "outlet", "outlet": "3", "drain": true},
		"put_back": {"device_ids": []any{pdu}, "action": "force_restart", "via": "outlet", "outlet": "3", "put_back": true},
	} {
		r := a.do("POST", "/power", bad).want(t, 422)
		if !strings.Contains(string(r.raw), `"`+field+`"`) || !strings.Contains(string(r.raw), "via outlets") {
			t.Errorf("%s with one outlet: %s", field, r.raw)
		}
	}
	if bmcs.last != nil {
		t.Fatalf("an order went out: %+v", bmcs.last)
	}
	a.do("POST", "/power", map[string]any{"device_ids": []any{st}, "action": "force_restart", "via": "outlets", "drain": true}).want(t, 202)
	if o := bmcs.last.Options; o.Via != model.ViaOutlets || o.Outlet != "" || !o.Drain {
		t.Errorf("%+v", o)
	}
	finish := func() {
		e.st.Write(context.Background(), func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE power_actions SET finished_at = 1, state = 'confirmed'")
			return err
		})
	}
	finish()
	a.do("POST", "/power", map[string]any{"device_ids": []any{pdu}, "action": "force_off", "via": "outlet", "outlet": " 7 "}).want(t, 202)
	if o := bmcs.last.Options; o.Via != model.ViaOutlet || o.Outlet != "7" {
		t.Errorf("%+v", o)
	}
	items, err := e.st.ListAudit(context.Background(), e.st.Read(), store.AuditFilter{Entity: "device", EntityID: int64(pdu.(float64)), Limit: 1})
	if err != nil || len(items) != 1 || items[0].Action != "device.power_force_off" || !strings.Contains(string(items[0].After), `"via":"outlet"`) || !strings.Contains(string(items[0].After), `"outlet":"7"`) {
		t.Errorf("audit %v %+v", err, items)
	}
	finish()

	// The outlets of the device, and whether each can be switched; a viewer reads them too.
	viewer := e.user(a, "vera", "viewer")
	got := viewer.do("POST", "/power/outlets", map[string]any{"device_ids": []any{st}}).want(t, 200).body["items"].([]any)
	if len(got) != 2 {
		t.Fatalf("%v", got)
	}
	first, second := got[0].(map[string]any), got[1].(map[string]any)
	if first["pdu_name"] != "pdu-a1" || first["outlet"] != "3" || first["device_port"] != "PSU1" || first["switchable"] != true {
		t.Errorf("%v", first)
	}
	if second["pdu_name"] != "rpdu-b1" || second["switchable"] != false || !strings.Contains(second["why"].(string), "snmp_write") {
		t.Errorf("%v", second)
	}
	// The PDU's page knows whether it switches; a viewer may not switch it.
	if load := viewer.do("GET", fmt.Sprintf("/devices/%v/pdu", pdu), nil).want(t, 200).body; load["switchable"] != true {
		t.Errorf("%v", load)
	}
	if load := viewer.do("GET", fmt.Sprintf("/devices/%v/pdu", other), nil).want(t, 200).body; load["switchable"] != false || load["switch_why"] == "" || load["switch_why_code"] != "no_write_credential" {
		t.Errorf("%v", load)
	}
	viewer.do("POST", "/power", map[string]any{"device_ids": []any{pdu}, "action": "on", "via": "outlet", "outlet": "7"}).want(t, 403)
	// An operator, while power.role says admin.
	operator := e.user(a, "otto", "operator")
	operator.do("POST", "/power", map[string]any{"device_ids": []any{pdu}, "action": "on", "via": "outlet", "outlet": "7"}).want(t, 403)
}
