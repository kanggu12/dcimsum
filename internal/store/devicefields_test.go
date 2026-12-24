package store

import (
	"context"
	"database/sql"
	"reflect"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/drift"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Every field of a device is taken along when its rack is copied, or left out for a reason, and is held
// against that of other devices when they are compared, or left out for one. A new field has to be
// put on both lists: the pairs of a patch panel were on neither, and a copied panel had no ports.
func TestEveryFieldOfADevice(t *testing.T) {
	const which, reached, own = "says which machine it is", "is how it is reached, which is another for each", "is of this one device"
	notCopied := map[string]string{
		"status": "a copy is planned", "rack_id": "it is the copy's rack", "name": which, "description": own, "host_ip": reached, "access_path_id": reached,
		"bmc_address": reached, "bmc_access_path_id": reached, "snmp_enabled": reached, "snmp_address": reached, "collect_enabled": reached, "collect_interval_min": reached, "serial_log": reached,
		"recorded_serial": which, "recorded_hostname": which, "asset_tag": which, "bought_on": own, "warranty_ends": own, "support_contract": own, "support_number": own, "fields": own,
	}
	place := "is where it stands, which its page and the rack say"
	notCompared := map[string]string{
		"name": "heads the column", "rack_id": place, "position_u": place, "face": place, "bay": place, "bays": place, "full_depth": place, "stand_side": place,
		"ssh_port": reached, "bmc_tls": reached, "snmp_address": reached, "fields": "each is a line of its own, by its name",
	}
	// What the comparison calls a field by its name there instead of its number.
	as := map[string]string{"role_id": "role", "team_id": "team", "access_path_id": "access_path", "bmc_access_path_id": "bmc_access_path"}

	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	text, n, w := "x", int64(24), 12.5
	in := device("patch-1")
	in.Kind, in.PanelPorts, in.PositionU = "patch_panel", &n, ptrTo(int64(7))
	in.RackID, in.Bays, in.Bay, in.WeightKG, in.Face, in.FullDepth = &rack, 2, 2, &w, "rear", false
	in.RecordedManufacturer, in.RecordedModel, in.Tags, in.SSHPort, in.BMCProtocol, in.BMCTLS = text, text, []string{text}, 2222, "ipmi", "insecure"
	in.PDUVolts, in.PDUAmps, in.PDUPhases, in.PDUOutlets = ptrTo(int64(230)), ptrTo(int64(16)), 3, &n
	in.StandSide, in.BMCSSHPort = "right", ptrTo(int64(2222))
	var id int64
	var ids []int64
	write(t, s, func(tx *sql.Tx) (err error) {
		role, err := s.CreateRole(ctx, tx, &model.DeviceRoleInput{Name: "Panels"})
		if err != nil {
			return err
		}
		in.RoleID = &role
		if id, err = s.CreateDevice(ctx, tx, &in, false); err != nil {
			return err
		}
		_, ids, err = s.CopyRack(ctx, tx, rack, "A02", []DeviceCopy{{ID: id, Name: "patch-2"}})
		return err
	})
	first, err := s.GetStoredDevice(ctx, s.Read(), id)
	if err != nil {
		t.Fatal(err)
	}
	copied, err := s.GetStoredDevice(ctx, s.Read(), ids[0])
	if err != nil {
		t.Fatal(err)
	}
	compared := map[string]bool{}
	for _, f := range drift.CompareRecord {
		compared[f.Key] = true
	}
	a, b := reflect.ValueOf(first.DeviceInput), reflect.ValueOf(copied.DeviceInput)
	for _, f := range reflect.VisibleFields(a.Type()) {
		if f.Anonymous || f.Tag.Get("json") == "" {
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if _, left := notCopied[name]; !left {
			if x, y := a.FieldByIndex(f.Index).Interface(), b.FieldByIndex(f.Index).Interface(); !reflect.DeepEqual(x, y) {
				t.Errorf("%s of a copied device is %v, not %v: CopyRack leaves it out", name, y, x)
			}
		}
		key := strings.TrimPrefix(name, "recorded_")
		if to := as[key]; to != "" {
			key = to
		}
		if _, left := notCompared[name]; !left && !compared[key] {
			t.Errorf("%s is not compared (drift.CompareRecord)", name)
		}
	}
	// A comparison of two panels, one of 24 pairs and one of 48 with another warranty.
	other := device("patch-3")
	other.Kind, other.PanelPorts, other.WarrantyEnds = "patch_panel", ptrTo(int64(48)), ptrTo("2030-01-31")
	var third int64
	write(t, s, func(tx *sql.Tx) (err error) { third, err = s.CreateDevice(ctx, tx, &other, false); return err })
	got, err := s.Compare(ctx, s.Read(), []int64{id, third}, true)
	if err != nil {
		t.Fatal(err)
	}
	differs := map[string]bool{}
	for _, r := range got.Rows {
		differs[r.Key] = r.Differs
	}
	if !differs["record.panel_ports"] || !differs["record.warranty_ends"] {
		t.Errorf("two panels that differ in pairs and warranty: %v", differs)
	}
}
