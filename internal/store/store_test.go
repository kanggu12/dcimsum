package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store/dialect"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// open makes a new database in a folder of the test's own.
func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), storetest.Where(t, filepath.Join(t.TempDir(), "dcimsum.db")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// Whatever a test left there.
		sameFaults(t, s)
		sameFirmware(t, s)
		s.Close()
	})
	return s
}

// write runs fn in a write and fails the test on an error.
func write(t *testing.T, s *Store, fn func(tx *sql.Tx) error) {
	t.Helper()
	if err := s.Write(context.Background(), fn); err != nil {
		t.Fatal(err)
	}
}

// inOneHour waits for the next hour, and with it the next day, when this one is about to end: for a short test of what is
// counted by them.
func inOneHour() {
	if left := time.Until(time.Now().Truncate(time.Hour).Add(time.Hour)); left < 5*time.Second {
		time.Sleep(left + 10*time.Millisecond)
	}
}

func ptr[T any](v T) *T { return &v }

// TestEveryColumnHasAField is the contract between the schema and the types: a column that no
// field reads would be lost on every save, and a field without a column fails every query. The
// earlier tool broke its device list for a whole release with one column missed in one scan.
func TestEveryColumnHasAField(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	tables := map[string]reflect.Type{
		"sites":              typeFor[model.Site](),
		"rooms":              typeFor[model.Room](),
		"room_objects":       typeFor[model.RoomObject](),
		"racks":              typeFor[model.Rack](),
		"device_roles":       typeFor[model.DeviceRole](),
		"devices":            typeFor[model.Device](),
		"cables":             typeFor[model.Cable](),
		"prefixes":           typeFor[model.Prefix](),
		"ip_reservations":    typeFor[model.IPReservation](),
		"jobs":               typeFor[model.Job](),
		"runs":               typeFor[model.Run](),
		"power_actions":      typeFor[model.PowerAction](),
		"power_steps":        typeFor[model.PowerStep](),
		"facts":              typeFor[model.Fact](),
		"fact_changes":       typeFor[model.FactChange](),
		"fact_missing":       typeFor[model.FactMissing](),
		"audit":              typeFor[model.AuditEntry](),
		"users":              typeFor[model.User](),
		"host_keys":          typeFor[model.HostKey](),
		"tls_pins":           typeFor[model.TLSPin](),
		"credential_rules":   typeFor[model.CredentialRule](),
		"sessions":           typeFor[Session](),
		"drift_items":        typeFor[model.DriftItem](),
		"observed_addresses": typeFor[model.ObservedAddress](),
		"observed_neighbors": typeFor[model.ObservedNeighbor](),
		"observed_macs":      typeFor[model.ObservedMAC](),
		"scans":              typeFor[model.Scan](),
		"scan_finds":         typeFor[model.ScanFind](),
		"alert_channels":     typeFor[model.AlertChannel](),
		"alert_sends":        typeFor[AlertMessage](),
		"quiet_times":        typeFor[model.QuietTime](),
		"identity_providers": typeFor[model.IdentityProvider](),
		"saved_views":        typeFor[model.SavedView](),
		"teams":              typeFor[model.Team](),
		"clusters":           typeFor[model.Cluster](),
		"secret_stores":      typeFor[model.SecretStore](),
		"cluster_nodes":      typeFor[nodeRow](),
		"netboxes":           typeFor[model.NetBox](),
		"netbox_runs":        typeFor[model.NetBoxRun](),
		"work_orders":        typeFor[model.WorkOrder](),
		"work_steps":         typeFor[model.WorkStep](),
		"opendcims":          typeFor[model.OpenDCIM](),
		"device_models":      typeFor[model.StoredModel](),
		"firmware_wants":     typeFor[model.FirmwareWant](),
		"label_templates":    typeFor[model.LabelTemplate](),
		"label_printers":     typeFor[model.LabelPrinter](),
		"spares":             typeFor[model.Spare](),
		"disposals":          typeFor[model.Disposal](),
		"rmas":               typeFor[model.RMA](),
		"rcas":               typeFor[model.RCA](),
		"power_sources":      typeFor[model.PowerSource](),
		"power_panels":       typeFor[model.PowerPanel](),
		"power_circuits":     typeFor[model.PowerCircuit](),
		"rack_reservations":  typeFor[model.RackReservation](),
		"tickets":            typeFor[model.Ticket](),
		"custom_fields":      typeFor[model.CustomField](),
	}
	// Tables whose columns are written by hand-made queries, each listed with why.
	handMade := map[string]string{
		"meta":                "key and value only",
		"tokens":              "read by tokenQuery, written by CreateToken",
		"credentials":         "the secret never goes into a type that the API could send",
		"access_paths":        "read through model.AccessPath, hops are a table of their own",
		"access_path_hops":    "read by fillAccessPaths, written by writeHops",
		"device_credentials":  "read by ResolveCredentials, written by SetDeviceCredential",
		"cable_ends":          "read by fillCables, written by writeEnds",
		"raw_outputs":         "gzip'ed blobs, read by RawOutput",
		"room_pictures":       "the file is read by RoomPictureFile alone, the rest of it through model.RoomPicture",
		"photos":              "the files are read by PhotoFile alone, the rest of it through model.Photo",
		"text_pictures":       "the files are read by TextPictureFile alone, the rest of it through model.TextPicture",
		"settings":            "key and JSON value only",
		"example_items":       "kind and id only, read by ExampleItems",
		"auth_strikes":        "counts only, read by AuthPaused",
		"device_now":          "read by fillNow, written by noteSeen",
		"bmc_now":             "read by BMCs, written by noteBMC",
		"device_events":       "read by ListEvents with the names of their devices, written by saveEvents",
		"issues":              "read by ListIssues and fillNow, written by recomputeIssues and syncIssues",
		"second_steps":        "the secret never goes into a type that the API could send",
		"recovery_codes":      "hashes only, written by SetRecoveryCodes and read as one is used",
		"rma_notes":           "read by GetRMA, written by AddRMANote",
		"rma_items":           "read by fillRMAs, written by writeRMAItems",
		"rca_things":          "read by rcaPart and written by writeParts through model.RCAThing, in the order of seq",
		"rca_issues":          "read by rcaPart and written by writeParts through model.RCAIssue",
		"rca_causes":          "read by rcaPart and written by writeParts through model.RCACause, in the order of seq",
		"rca_actions":         "read by rcaPart and written by writeParts through model.RCAAction, in the order of seq",
		"rca_entries":         "read by GetRCA through model.RCAEntry, written by GatherRCA and AddRCAEntry",
		"disposal_disks":      "read by FillDisks, written by writeDisks",
		"alert_secrets":       "the address and secret never go into a type that the API could send",
		"identity_secrets":    "the secret never goes into a type that the API could send",
		"saml_keys":           "the private key never goes into a type that the API could send",
		"saml_answers":        "written by AddSAMLAnswer and read by GetSAMLAnswer, for a few minutes",
		"saml_used":           "a hash and a time only, written by UseAssertion",
		"field_values":        "read by fieldValues, written by setFields, with a column for each kind of value",
		"storage_days":        "written and read with the kinds of data as its rows",
		"gateways":            "the hash of the token never goes into a type that the API could send",
		"gateway_taken":       "numbers only, read and written by TakeKept",
		"store_secrets":       "the secret never goes into a type that the API could send",
		"cluster_secrets":     "the secret never goes into a type that the API could send",
		"netbox_secrets":      "the secret never goes into a type that the API could send",
		"opendcim_secrets":    "the secret never goes into a type that the API could send",
		"calendar_keys":       "the hash never goes into a type that the API could send",
		"netbox_items":        "read by NetBoxItems, written by SaveNetBoxItems",
		"cluster_picks":       "names and ids only, read by matchNodes, written by PickNode",
		"alert_channel_rooms": "ids only, read by fillAlertChannels, written by writeChannelRooms",
		"alert_told":          "read by AlertsDue, written by SettleAlerts, QueueAlert and EndAlert",
		"sample_series":       "read by seriesNames, written by seriesIDs",
		"samples":             "packed readings, read by DeviceGraph",
		"sample_hours":        "packed readings, read by DeviceGraph and GetPlaceGraph",
		"serial_log":          "written by AddSerial and read by SerialLog, which makes lines of it",
		"place_hours":         "sums of sample_hours, written by RollPlaces and read by hoursOfPlaces",
		"energy_meters":       "read as energyMeter, written by SetEnergyMeters and RollEnergy",
		"energy_hours":        "average power by the hour, written by RollEnergy and read by meterLine",
		"energy_months":       "read as model.EnergyBill, which leaves out when a row was made, written by SetEnergyBills",
		"reliability_devices": "read and written as reliabilityDevice, also of devices that are gone",
		"reliability_spans":   "when each device was watched, written by RollReliability and read by watchedDevices",
		"reliability_issues":  "read and written as reliabilityIssue, also of issues that are gone",
		"reliability_targets": "read as model.ReliabilityTarget, which leaves out when a row was made, written by SetReliabilityTarget",
		"device_peaks":        "the highest of sample_hours, written by RollPeaks and read by seenWatts",
		"rack_checks":         "read with its counts by ListChecks and GetCheck, written by StartCheck and EndCheck",
		"rack_check_items":    "read with the device's serial by checkItems, written by MarkDevice, AddFound and SettleItem",
		"servers":             "read by Servers with who leads, written by a Member",
		"leader":              "one row, read and written by a Member",
		"events":              "read by Told, written by Tell",
		"quiet_targets":       "ids only, read by fillQuiet, written by writeQuietTargets",
		"place_limits":        "read by ListPlaceLimits and limitsOf, written by SetPlaceLimits",
		"ticket_issues":       "ids only, read by issueTickets, written by LinkTicket",
		"team_members":        "ids only, read by fillTeams and AccessFor, written by writeTeam",
		"device_firmware":     "parts and versions, read by FirmwareModels and FirmwareDevices, written by keepFirmware",
		"team_groups":         "read by fillTeams and byGroups, written by writeTeam",
		"place_groups":        "read by fillPlaceGroups and byGroups, written by setPlaceGroups",
		"work_step_things":    "ids only, read by the rule of work_orders and written by noteThings",
		"place_grants":        "read by places and AccessFor, written by setPlaces",
		"pdu_circuits":        "ids only, read by fillCircuits and loadPowerPlan, written by SetPDUCircuit",

		"snmp_definitions":        "read and written as definitionRow, whose entries are JSON",
		"snmp_definition_devices": "ids only, read by ListSNMPDefinitions and SNMPDefinitionsFor, written by pickDevices",
	}
	// Fields worked out when a row is read, each listed with the readers that work it out: a plain
	// selectFrom of the type would ask for a column that is not there.
	computed := map[string]string{
		"audit.items": "a saved plan's moves, counted by ListAudit and GetAudit",
	}
	// Columns that only statements use.
	keys := []string{"observed_neighbors.id", "observed_addresses.id", "netbox_runs.report", "work_steps.things_known", "drift_items.peer_id", "tickets.linked", "prefixes.by_some"}
	for table, columns := range schemaOf(t, s) {
		typ, ok := tables[table]
		if !ok {
			if _, ok := handMade[table]; !ok {
				t.Errorf("table %s has no type and is not listed as hand-made", table)
			}
			continue
		}
		var cols, fields []string
		for _, c := range columns {
			cols = append(cols, c.name)
		}
		for _, c := range columnsOf(typ) {
			fields = append(fields, c.name)
		}
		for _, c := range cols {
			if !slices.Contains(fields, c) && !slices.Contains(keys, table+"."+c) {
				t.Errorf("%s.%s has no field in %s", table, c, typ)
			}
		}
		for _, f := range fields {
			if _, ok := computed[table+"."+f]; ok {
				continue
			}
			if !slices.Contains(cols, f) {
				t.Errorf("%s has field %s with no column in %s", typ, f, table)
			}
		}
	}
	// The columns of the hand-made credentials query are checked by reading one row.
	if _, err := s.ListCredentials(ctx, s.Read()); err != nil {
		t.Errorf("credentials: %v", err)
	}
}

// schemaColumn is a column that a table stores, with the value it has by itself.
type schemaColumn struct{ name, value string }

// schemaOf is the tables of a database and their columns, without those worked out from others.
func schemaOf(t *testing.T, s *Store) map[string][]schemaColumn {
	t.Helper()
	q := `SELECT m.name, p.name, ifnull(p.dflt_value, '') FROM sqlite_schema m, pragma_table_info(m.name) p
		WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%' ORDER BY m.name, p.cid`
	switch s.Kind() {
	case Postgres:
		// What gives a new row its id is no value that a column has by itself.
		q = dialect.Own + `SELECT table_name, column_name, coalesce(column_default, '') FROM information_schema.columns
			WHERE table_schema = current_schema() AND is_generated = 'NEVER' ORDER BY table_name, ordinal_position`
	case MySQL, MariaDB:
		// my_row_id is the key that a server gives a table without one, where it is set to.
		q = dialect.Own + `SELECT table_name, column_name, coalesce(nullif(column_default, 'NULL'), '') FROM information_schema.columns
			WHERE table_schema = database() AND coalesce(generation_expression, '') = '' AND column_name <> 'my_row_id' ORDER BY table_name, ordinal_position`
	}
	rows, err := s.Read().Query(q)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string][]schemaColumn{}
	for rows.Next() {
		var table string
		var c schemaColumn
		if err := rows.Scan(&table, &c.name, &c.value); err != nil {
			t.Fatal(err)
		}
		out[table] = append(out[table], c)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestNoDefaultOnTimes: a time column with a default fills in "now" where the truth is "not
// yet"; the earlier tool revoked every new token that way.
func TestNoDefaultOnTimes(t *testing.T) {
	s := open(t)
	n := 0
	for table, columns := range schemaOf(t, s) {
		for _, c := range columns {
			if !strings.HasSuffix(c.name, "_at") && c.name != "at" && c.name != "since" {
				continue
			}
			n++
			if c.value != "" {
				t.Errorf("%s.%s has default %s", table, c.name, c.value)
			}
		}
	}
	if n < 20 {
		t.Errorf("only %d time columns looked at; the query is wrong", n)
	}
}

// fixture makes a site, a room and a 42U rack.
func fixture(t *testing.T, s *Store) (site, room, rack int64) {
	t.Helper()
	ctx := context.Background()
	write(t, s, func(tx *sql.Tx) (err error) {
		if site, err = s.CreateSite(ctx, tx, &model.SiteInput{Name: "Main"}); err != nil {
			return err
		}
		if room, err = s.CreateRoom(ctx, tx, &model.RoomInput{SiteID: site, Name: "Hall A", WidthMM: 12000, DepthMM: 9000, TileMM: 600}); err != nil {
			return err
		}
		rack, err = s.CreateRack(ctx, tx, &model.RackInput{RoomID: room, Name: "A01", WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active", Tags: model.Tags{}})
		return err
	})
	return
}

// device is a device input with the defaults the API fills in.
func device(name string) model.DeviceInput {
	return model.DeviceInput{Name: name, Kind: "server", Status: "active", HeightU: 1, Face: "front", FullDepth: true, Bays: 1, Bay: 1, PDUPhases: 1,
		SSHPort: 22, BMCProtocol: "auto", BMCTLS: "pin", CollectEnabled: true, Tags: model.Tags{}}
}

func TestVersionConflict(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	site, _, _ := fixture(t, s)
	write(t, s, func(tx *sql.Tx) error {
		return s.UpdateSite(ctx, tx, site, 1, &model.SiteInput{Name: "Main", Description: "first"})
	})
	// A change made from version 1, which is gone: refused, with the row as it is now.
	err := s.Write(ctx, func(tx *sql.Tx) error {
		return s.UpdateSite(ctx, tx, site, 1, &model.SiteInput{Name: "Main", Description: "second"})
	})
	var ve *VersionError
	if !errors.As(err, &ve) {
		t.Fatalf("want a version error, got %v", err)
	}
	if cur := ve.Current.(*model.Site); cur.Version != 2 || cur.Description != "first" {
		t.Fatalf("current is %+v", cur)
	}
	// A thing that is not there is not found, not a conflict.
	err = s.Write(ctx, func(tx *sql.Tx) error { return s.UpdateSite(ctx, tx, 999, 1, &model.SiteInput{Name: "x"}) })
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("want not found, got %v", err)
	}
}

// TestConcurrentWritersOneWins: many writers change the same row from the same version at once;
// exactly one may win, and the database must not lock up (the earlier tool stopped every request
// when twenty placements came in at once).
func TestConcurrentWritersOneWins(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	site, _, _ := fixture(t, s)
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins, conflicts := 0, 0
	for i := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := s.Write(ctx, func(tx *sql.Tx) error {
				return s.UpdateSite(ctx, tx, site, 1, &model.SiteInput{Name: "Main", Description: strings.Repeat("x", i)})
			})
			mu.Lock()
			defer mu.Unlock()
			var ve *VersionError
			switch {
			case err == nil:
				wins++
			case errors.As(err, &ve):
				conflicts++
			default:
				t.Errorf("writer %d: %v", i, err)
			}
		}()
	}
	wg.Wait()
	if wins != 1 || conflicts != 39 {
		t.Fatalf("%d wins and %d conflicts", wins, conflicts)
	}
}

func TestPlacement(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	place := func(name string, pos, h int64, face string, full bool, bays, bay int64, force bool) error {
		in := device(name)
		in.RackID, in.PositionU, in.HeightU, in.Face, in.FullDepth, in.Bays, in.Bay = &rack, &pos, h, face, full, bays, bay
		return s.Write(ctx, func(tx *sql.Tx) error { _, err := s.CreateDevice(ctx, tx, &in, force); return err })
	}
	if err := place("big", 10, 4, "front", true, 1, 1, false); err != nil {
		t.Fatal(err)
	}
	// Inside the big one's units: refused, naming it. The earlier tool drew such a device
	// nowhere.
	err := place("small", 12, 1, "front", true, 1, 1, false)
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Code != "overlap" || len(fe.Blockers) != 1 || fe.Blockers[0].Name != "big" {
		t.Fatalf("overlap: %v", err)
	}
	// Forced in: allowed, both are kept.
	if err := place("small", 12, 1, "front", true, 1, 1, true); err != nil {
		t.Fatal(err)
	}
	// Half-depth on the rear does not touch a half-depth on the front.
	if err := place("front-half", 20, 1, "front", false, 1, 1, false); err != nil {
		t.Fatal(err)
	}
	if err := place("rear-half", 20, 1, "rear", false, 1, 1, false); err != nil {
		t.Fatal(err)
	}
	// Left and right bays share a unit.
	if err := place("left", 30, 1, "front", true, 2, 1, false); err != nil {
		t.Fatal(err)
	}
	if err := place("right", 30, 1, "front", true, 2, 2, false); err != nil {
		t.Fatal(err)
	}
	if err := place("full", 30, 1, "front", true, 1, 1, false); err == nil {
		t.Fatal("a full-width device went into a unit with two half-width ones")
	}
	// Above the top of the rack: refused even when forced.
	err = place("tall", 41, 3, "front", true, 1, 1, true)
	if !errors.As(err, &fe) || fe.Code != "out_of_rack" {
		t.Fatalf("out of rack: %v", err)
	}
	// A rack cannot shrink below its devices.
	err = s.Write(ctx, func(tx *sql.Tx) error {
		r, _ := s.GetRack(ctx, tx, rack)
		in := r.RackInput
		in.HeightU = 20
		return s.UpdateRack(ctx, tx, rack, r.Version, &in)
	})
	if !errors.As(err, &fe) || fe.Code != "too_short" {
		t.Fatalf("shrinking: %v", err)
	}
	r, _ := s.GetRack(ctx, s.Read(), rack)
	// big 10-13 (4), small 12 (inside it), 20 (both faces), 30 (both bays): 4 + 1 + 1 = 6 units,
	// taken by big, small, front-half, rear-half, left and right; full and tall were refused.
	if r.UsedU != 6 || r.Devices != 6 {
		t.Fatalf("used %d units by %d devices", r.UsedU, r.Devices)
	}
	// The rack says the worst of what is in it, whatever it is itself.
	if r.WorstStatus != "active" {
		t.Fatalf("the worst of active devices is %q", r.WorstStatus)
	}
	for _, status := range []string{"planned", "failed", "offline"} {
		in := device("is-" + status)
		in.RackID, in.Status = &rack, status
		write(t, s, func(tx *sql.Tx) error { _, err := s.CreateDevice(ctx, tx, &in, false); return err })
	}
	all, err := s.ListRacks(ctx, s.Read(), RackFilter{})
	if err != nil || len(all) != 1 || all[0].WorstStatus != "failed" {
		t.Fatalf("racks with a failed device in one: %+v, %v", all, err)
	}
	// Recorded as failed is critical everywhere alike, though nothing was ever read of it: in the
	// rack's counts, the list and its filter, first in the order, in the overview and on the wall.
	list, n, err := s.ListDevices(ctx, s.Read(), DeviceFilter{Health: "critical", Limit: 10})
	if err != nil || n != 1 || len(list) != 1 || list[0].Name != "is-failed" || list[0].Health != "critical" {
		t.Fatalf("critical devices: %d %+v, %v", n, list, err)
	}
	if _, unknown, err := s.ListDevices(ctx, s.Read(), DeviceFilter{Health: "unknown", Limit: 10}); err != nil || unknown != all[0].Devices-1 {
		t.Fatalf("%d devices of unknown health among %d, %v", unknown, all[0].Devices, err)
	}
	if list, _, err = s.ListDevices(ctx, s.Read(), DeviceFilter{Sort: "-health", Limit: 10}); err != nil || list[0].Name != "is-failed" {
		t.Fatalf("the worst first: %s, %v", list[0].Name, err)
	}
	o, err := s.GetOverview(ctx, s.Read())
	if err != nil || o.Health["critical"] != 1 || o.Health["unknown"] != o.Devices-1 {
		t.Fatalf("health of all: %v, %v", o.Health, err)
	}
	stats, err := s.RackStatsOf(ctx, s.Read(), rack)
	if err != nil || stats[rack] == nil || stats[rack].Critical != 1 {
		t.Fatalf("the rack's counts: %+v, %v", stats[rack], err)
	}
}

// A rack is found by its name, row, notes, tags and room, the one named so first.
func TestFindRacks(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, _ := fixture(t, s)
	for _, r := range []model.RackInput{
		{Name: "B01", RowLabel: "B", Description: "next to A01"},
		{Name: "B02", RowLabel: "B", Tags: model.Tags{"gpu"}},
		{Name: "100%", RowLabel: "C"},
	} {
		r.RoomID, r.WidthMM, r.DepthMM, r.HeightU, r.Status = room, 600, 1200, 42, "active"
		write(t, s, func(tx *sql.Tx) error { _, err := s.CreateRack(ctx, tx, &r); return err })
	}
	for _, c := range []struct {
		f    RackFilter
		want string
	}{
		{RackFilter{Q: "a01"}, "A01 B01"},
		{RackFilter{Q: "a01", Limit: 1}, "A01"},
		{RackFilter{Q: "gpu"}, "B02"},
		{RackFilter{Q: "hall b"}, "B01 B02"},
		// A sign of LIKE is a plain letter here.
		{RackFilter{Q: "0%"}, "100%"},
		{RackFilter{Q: "a01", RoomID: room + 1}, ""},
	} {
		racks, err := s.ListRacks(ctx, s.Read(), c.f)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, r := range racks {
			names = append(names, r.Name)
		}
		if got := strings.Join(names, " "); got != c.want {
			t.Errorf("%+v found %q, not %q", c.f, got, c.want)
		}
	}
}

// A device mounted over another on purpose is saved like any other while it stays there: turning
// its collection on was refused as an overlap nobody had asked to make again.
func TestSaveOfOverlappingDevice(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	pos := int64(10)
	in := device("under")
	in.RackID, in.PositionU = &rack, &pos
	write(t, s, func(tx *sql.Tx) error { _, err := s.CreateDevice(ctx, tx, &in, false); return err })
	over := in
	over.Name = "over"
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) { id, err = s.CreateDevice(ctx, tx, &over, true); return err })
	// The same place and another field: saved, without force.
	over.CollectEnabled, over.Description = false, "shares its unit"
	write(t, s, func(tx *sql.Tx) error { return s.UpdateDevice(ctx, tx, id, 1, &over, false) })
	// Two units high now, which is a place it did not have: judged again.
	taller := over
	taller.HeightU = 2
	err := s.Write(ctx, func(tx *sql.Tx) error { return s.UpdateDevice(ctx, tx, id, 2, &taller, false) })
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Code != "overlap" {
		t.Fatalf("a new place over another device: %v", err)
	}
	// Out to a free unit, and back over the other one: the way back is a new place as well.
	free := int64(20)
	away := over
	away.PositionU = &free
	write(t, s, func(tx *sql.Tx) error { return s.UpdateDevice(ctx, tx, id, 2, &away, false) })
	err = s.Write(ctx, func(tx *sql.Tx) error { return s.UpdateDevice(ctx, tx, id, 3, &over, false) })
	if !errors.As(err, &fe) || fe.Code != "overlap" {
		t.Fatalf("back over the other device: %v", err)
	}
}

func TestDeleteGuards(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	site, room, rack := fixture(t, s)
	in := device("node1")
	in.RackID = &rack
	write(t, s, func(tx *sql.Tx) error { _, err := s.CreateDevice(ctx, tx, &in, false); return err })
	var iu *InUseError
	for name, del := range map[string]func(tx *sql.Tx) error{
		"site": func(tx *sql.Tx) error { return s.DeleteSite(ctx, tx, site, 1) },
		"room": func(tx *sql.Tx) error { return s.DeleteRoom(ctx, tx, room, 1) },
		"rack": func(tx *sql.Tx) error { return s.DeleteRack(ctx, tx, rack, 1) },
	} {
		if err := s.Write(ctx, del); !errors.As(err, &iu) || len(iu.Blockers) == 0 {
			t.Errorf("deleting the %s with things in it: %v", name, err)
		}
	}
}

func TestCablesAndDeviceDelete(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, rack := fixture(t, s)
	var a, b int64
	write(t, s, func(tx *sql.Tx) (err error) {
		ia, ib := device("a"), device("b")
		if a, err = s.CreateDevice(ctx, tx, &ia, false); err != nil {
			return err
		}
		b, err = s.CreateDevice(ctx, tx, &ib, false)
		return err
	})
	cable := model.CableInput{Kind: "copper", Status: "connected", A: model.CableEnd{DeviceID: a, Port: "eno1"}, B: &model.CableEnd{DeviceID: b, Port: "eno1"}}
	write(t, s, func(tx *sql.Tx) error { _, err := s.CreateCable(ctx, tx, &cable); return err })
	// The same port again: refused, naming the cable in it.
	again := model.CableInput{Kind: "copper", Status: "connected", A: model.CableEnd{DeviceID: a, Port: "eno1"}, B: &model.CableEnd{DeviceID: b, Port: "eno2"}}
	err := s.Write(ctx, func(tx *sql.Tx) error { _, err := s.CreateCable(ctx, tx, &again); return err })
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Code != "taken" || fe.Field != "a.port" {
		t.Fatalf("second cable in a port: %v", err)
	}
	// A cable is found by the rack and the room at either end, and says where its ends are.
	in := device("c")
	in.RackID = &rack
	var c int64
	write(t, s, func(tx *sql.Tx) (err error) {
		if c, err = s.CreateDevice(ctx, tx, &in, false); err != nil {
			return err
		}
		_, err = s.CreateCable(ctx, tx, &model.CableInput{Kind: "fiber", Status: "connected", A: model.CableEnd{DeviceID: b, Port: "eno9"}, B: &model.CableEnd{DeviceID: c, Port: "eno9"}})
		return err
	})
	for _, f := range []CableFilter{{RackID: rack}, {RoomID: room}} {
		found, total, err := s.ListCables(ctx, s.Read(), f)
		if err != nil || total != 1 || len(found) != 1 || found[0].B.RackID != rack || found[0].B.RackName != "A01" || found[0].B.RoomID != room || found[0].A.RackID != 0 {
			t.Fatalf("cables by %+v: %d, %+v, %v", f, total, found, err)
		}
	}
	write(t, s, func(tx *sql.Tx) error { return s.DeleteDevice(ctx, tx, c, 1, true) })
	// A device with a cable is not deleted without saying so.
	err = s.Write(ctx, func(tx *sql.Tx) error { return s.DeleteDevice(ctx, tx, a, 1, false) })
	var iu *InUseError
	if !errors.As(err, &iu) || len(iu.Blockers) != 1 {
		t.Fatalf("delete with a cable: %v", err)
	}
	// An address set aside for it stays, and is another than before.
	var reserved int64
	write(t, s, func(tx *sql.Tx) (err error) {
		reserved, err = s.CreateReservation(ctx, tx, &model.IPReservationInput{Address: "192.0.2.9", DeviceID: &a})
		return err
	})
	write(t, s, func(tx *sql.Tx) error { return s.DeleteDevice(ctx, tx, a, 1, true) })
	if v, err := s.GetReservation(ctx, s.Read(), reserved); err != nil || v.DeviceID != nil || v.Version != 2 {
		t.Fatalf("%+v %v", v, err)
	}
	cables, total, err := s.ListCables(ctx, s.Read(), CableFilter{})
	if err != nil || total != 0 || len(cables) != 0 {
		t.Fatalf("cables left: %d, %v", total, err)
	}
}

func TestResolveCredentials(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, rack := fixture(t, s)
	var dev, shared, own, gpu, bmc, snmp int64
	write(t, s, func(tx *sql.Tx) (err error) {
		if shared, err = s.CreateCredential(ctx, tx, &model.CredentialInput{Name: "shared", Kind: "ssh_password", Sudo: "none"}); err != nil {
			return err
		}
		if own, err = s.CreateCredential(ctx, tx, &model.CredentialInput{Name: "own", Kind: "ssh_password", Sudo: "none"}); err != nil {
			return err
		}
		if gpu, err = s.CreateCredential(ctx, tx, &model.CredentialInput{Name: "gpu", Kind: "bmc", Sudo: "none"}); err != nil {
			return err
		}
		if bmc, err = s.CreateCredential(ctx, tx, &model.CredentialInput{Name: "bmc", Kind: "bmc", Sudo: "none"}); err != nil {
			return err
		}
		if snmp, err = s.CreateCredential(ctx, tx, &model.CredentialInput{Name: "snmp", Kind: "snmp_v2c", Sudo: "none"}); err != nil {
			return err
		}
		in := device("gpu01")
		in.RackID = &rack
		in.HostIP = ptr("10.1.2.3")
		in.BMCAddress = ptr("10.9.2.3")
		in.Tags = model.Tags{"gpu"}
		if dev, err = s.CreateDevice(ctx, tx, &in, false); err != nil {
			return err
		}
		for _, r := range []model.CredentialRuleInput{
			{CredentialID: shared, Purpose: "ssh", Match: "all", Priority: 0},
			{CredentialID: gpu, Purpose: "bmc", Match: "tag", Value: "gpu", Priority: 5},
			{CredentialID: bmc, Purpose: "bmc", Match: "cidr", Value: "10.9.0.0/16", Priority: 1},
			{CredentialID: snmp, Purpose: "snmp", Match: "room", Value: itoa(int(room)), Priority: 0},
		} {
			if _, err := s.CreateCredentialRule(ctx, tx, &r); err != nil {
				return err
			}
		}
		return nil
	})
	got, err := s.ResolveCredentials(ctx, s.Read(), dev)
	if err != nil {
		t.Fatal(err)
	}
	if got["ssh"].CredentialID != shared || got["ssh"].Via != "rule" {
		t.Errorf("ssh: %+v", got["ssh"])
	}
	// The tag rule has the higher priority than the network rule.
	if got["bmc"].CredentialID != gpu {
		t.Errorf("bmc: %+v", got["bmc"])
	}
	if got["snmp"].CredentialID != snmp {
		t.Errorf("snmp by room: %+v", got["snmp"])
	}
	// One of another kind is no credential for the purpose, by a rule or by the device's own choice.
	var wrong *FieldError
	for what, give := range map[string]func(tx *sql.Tx) error{
		"a device": func(tx *sql.Tx) error { return s.SetDeviceCredential(ctx, tx, dev, "ssh", gpu) },
		"a rule": func(tx *sql.Tx) error {
			_, err := s.CreateCredentialRule(ctx, tx, &model.CredentialRuleInput{CredentialID: shared, Purpose: "snmp_write", Match: "all"})
			return err
		},
	} {
		if err := s.Write(ctx, give); !errors.As(err, &wrong) || wrong.Field != "credential_id" || !strings.Contains(wrong.Detail, "not for") {
			t.Errorf("%s with one of another kind: %v", what, err)
		}
	}
	write(t, s, func(tx *sql.Tx) error { return s.SetDeviceCredential(ctx, tx, dev, "snmp_write", snmp) })
	// The device's own choice wins over every rule.
	write(t, s, func(tx *sql.Tx) error { return s.SetDeviceCredential(ctx, tx, dev, "ssh", own) })
	got, _ = s.ResolveCredentials(ctx, s.Read(), dev)
	if got["ssh"].CredentialID != own || got["ssh"].Via != "device" {
		t.Errorf("own ssh: %+v", got["ssh"])
	}
	// A credential in use is not deleted.
	err = s.Write(ctx, func(tx *sql.Tx) error { return s.DeleteCredential(ctx, tx, own, 1) })
	var iu *InUseError
	if !errors.As(err, &iu) {
		t.Errorf("deleting a credential in use: %v", err)
	}
}

func TestObservationHistoryAndDrift(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	in := device("node1")
	in.HostIP = ptr("10.0.0.5")
	in.RecordedSerial = "ABC123"
	var dev int64
	write(t, s, func(tx *sql.Tx) (err error) { dev, err = s.CreateDevice(ctx, tx, &in, false); return })
	run := func(facts map[string]any, missing map[string]string, partial bool) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) error {
			id, err := s.StartRun(ctx, tx, dev, "ssh", "full", nil)
			if err != nil {
				return err
			}
			obs := &Observation{Facts: facts, Missing: missing, Partial: partial,
				Owned:     func(k string) bool { return !strings.HasPrefix(k, "bmc.") },
				Addresses: []model.ObservedAddress{{Interface: "eno1", Address: "10.0.0.5/24", MAC: "AA:BB:CC:00:00:01"}}}
			outcome := "ok"
			if partial {
				outcome = "partial"
			}
			return s.FinishRun(ctx, tx, id, dev, "ssh", obs, outcome, "", "", 10)
		})
	}
	run(map[string]any{"os.hostname": "node1", "system.serial": "ABC123", "disks": []any{"sda"}, "bad": "x\xffy"}, nil, false)
	run(map[string]any{"os.hostname": "node1", "system.serial": "XYZ999"}, map[string]string{"memory.dimms": "needs_root"}, false)
	facts, _ := s.ListFacts(ctx, s.Read(), dev)
	keys := []string{}
	for _, f := range facts {
		keys = append(keys, f.Key)
		if f.Key == "bad" {
			t.Error("a fact the full run did not report stayed")
		}
	}
	if !slices.Equal(keys, []string{"os.hostname", "system.serial"}) {
		t.Errorf("facts after the second run: %v", keys)
	}
	changes, _ := s.ListFactChanges(ctx, s.Read(), dev, "", 0, 0)
	// First run: 4 new facts. Second: serial changed, disks and bad gone. The unchanged
	// hostname is not history.
	if len(changes) != 7 {
		for _, c := range changes {
			t.Logf("%s %s -> %s", c.Key, c.OldValue, c.NewValue)
		}
		t.Errorf("%d changes", len(changes))
	}
	missing, _ := s.ListMissing(ctx, s.Read(), dev)
	if len(missing) != 1 || missing[0].Reason != "needs_root" {
		t.Errorf("missing: %+v", missing)
	}
	// The serial disagrees with the record now.
	items, _ := s.ListDrift(ctx, s.Read(), dev)
	if len(items) != 1 || items[0].Field != "serial" || items[0].Observed != "XYZ999" {
		t.Errorf("drift: %+v", items)
	}
	d, _ := s.GetDevice(ctx, s.Read(), dev)
	if d.DriftCount != 1 || d.Observed.Hostname != "node1" || d.Observed.LastSSH != "ok" {
		t.Errorf("glance: %+v, drift %d", d.Observed, d.DriftCount)
	}
	// A partial run keeps what it did not see.
	run(map[string]any{"os.hostname": "node1"}, nil, true)
	facts, _ = s.ListFacts(ctx, s.Read(), dev)
	if len(facts) != 2 {
		t.Errorf("a partial run dropped facts: %d left", len(facts))
	}
	// Fixing the record clears the drift.
	write(t, s, func(tx *sql.Tx) error {
		cur, _ := s.GetDevice(ctx, tx, dev)
		in := cur.DeviceInput
		in.RecordedSerial = "xyz-999"
		return s.UpdateDevice(ctx, tx, dev, cur.Version, &in, false)
	})
	if items, _ := s.ListDrift(ctx, s.Read(), dev); len(items) != 0 {
		t.Errorf("drift after fixing the record: %+v", items)
	}
	// Searching finds the device by the MAC collection saw, in any case.
	found, total, err := s.ListDevices(ctx, s.Read(), DeviceFilter{Q: "aa:bb:cc"})
	if err != nil || total != 1 || found[0].ID != dev {
		t.Errorf("search by MAC: %d, %v", total, err)
	}
}

func TestInterruptedJobs(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	var job int64
	write(t, s, func(tx *sql.Tx) (err error) {
		job, err = s.CreateJob(ctx, tx, "collect", nil, "test", 3, map[string]any{})
		if err != nil {
			return err
		}
		return s.StartJob(ctx, tx, job)
	})
	write(t, s, func(tx *sql.Tx) error { _, err := s.InterruptJobs(ctx, tx); return err })
	j, _ := s.GetJob(ctx, s.Read(), job)
	if j.State != "interrupted" || j.FinishedAt == nil {
		t.Fatalf("job after a restart: %+v", j)
	}
}

func TestPrefixUse(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	write(t, s, func(tx *sql.Tx) error {
		if _, err := s.CreatePrefix(ctx, tx, &model.PrefixInput{CIDR: "10.0.0.7/24"}); err != nil {
			return err
		}
		if _, err := s.CreatePrefix(ctx, tx, &model.PrefixInput{CIDR: "10.0.10.0/24"}); err != nil {
			return err
		}
		if _, err := s.CreatePrefix(ctx, tx, &model.PrefixInput{CIDR: "10.0.2.0/24"}); err != nil {
			return err
		}
		in := device("n")
		in.HostIP, in.BMCAddress = ptr("10.0.0.5"), ptr("https://10.0.2.9:8443")
		_, err := s.CreateDevice(ctx, tx, &in, false)
		return err
	})
	ps, err := s.ListPrefixes(ctx, s.Read())
	if err != nil {
		t.Fatal(err)
	}
	// Sorted by address, not by text; canonical; counted.
	if ps[0].CIDR != "10.0.0.0/24" || ps[1].CIDR != "10.0.2.0/24" || ps[2].CIDR != "10.0.10.0/24" {
		t.Fatalf("order: %s %s %s", ps[0].CIDR, ps[1].CIDR, ps[2].CIDR)
	}
	if ps[0].Used != 1 || ps[1].Used != 1 || ps[0].Size != 256 {
		t.Fatalf("use: %d %d size %d", ps[0].Used, ps[1].Used, ps[0].Size)
	}
	// 64 runs of four addresses: .5 is in the second, .9 in the third.
	if len(ps[0].Spread) != 64 || ps[0].Spread[1] != 1 || ps[1].Spread[2] != 1 {
		t.Fatalf("spread: %v and %v", ps[0].Spread, ps[1].Spread)
	}
}

// TestSpreadOfNetworks: a network smaller than the runs has one for each address, and one too big
// to count has none.
func TestSpreadOfNetworks(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	write(t, s, func(tx *sql.Tx) error {
		for _, cidr := range []string{"10.0.0.0/30", "10.0.0.0/16", "2001:db8::/120", "2001:db8::/64"} {
			if _, err := s.CreatePrefix(ctx, tx, &model.PrefixInput{CIDR: cidr}); err != nil {
				return err
			}
		}
		for name, ip := range map[string]string{"a": "10.0.0.2", "b": "10.0.255.255", "c": "2001:db8::ff"} {
			in := device(name)
			in.HostIP = ptr(ip)
			if _, err := s.CreateDevice(ctx, tx, &in, false); err != nil {
				return err
			}
		}
		return nil
	})
	ps, err := s.ListPrefixes(ctx, s.Read())
	if err != nil {
		t.Fatal(err)
	}
	by := map[string][]int64{}
	for _, p := range ps {
		by[p.CIDR] = p.Spread
	}
	if got := by["10.0.0.0/30"]; !slices.Equal(got, []int64{0, 0, 1, 0}) {
		t.Errorf("a /30: %v", got)
	}
	if got := by["10.0.0.0/16"]; len(got) != 64 || got[0] != 1 || got[63] != 1 {
		t.Errorf("a /16: %v", got)
	}
	if got := by["2001:db8::/120"]; len(got) != 64 || got[63] != 1 {
		t.Errorf("a /120: %v", got)
	}
	if got := by["2001:db8::/64"]; got == nil || len(got) != 0 {
		t.Errorf("a /64: %v", got)
	}
}

// TestTakenNamesTheField: a name in use is reported on the field, so that the form marks the
// right box.
func TestTakenNamesTheField(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	write(t, s, func(tx *sql.Tx) error { _, err := s.CreateSite(ctx, tx, &model.SiteInput{Name: "Main"}); return err })
	err := s.Write(ctx, func(tx *sql.Tx) error { _, err := s.CreateSite(ctx, tx, &model.SiteInput{Name: "MAIN"}); return err })
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Code != "taken" || fe.Field != "name" {
		t.Fatalf("got %#v", err)
	}
}

func TestBackup(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	fixture(t, s)
	dest := filepath.Join(t.TempDir(), "copy.db")
	if err := s.Backup(ctx, dest); err != nil {
		t.Fatal(err)
	}
	// The copy opens as a database of its own with the same things in it.
	c, err := Open(ctx, dest)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	sites, err := c.ListSites(ctx, c.Read())
	if err != nil || len(sites) != 1 || sites[0].Name != "Main" {
		t.Fatalf("copy: %v, %v", sites, err)
	}
	// A backup does not overwrite.
	if err := s.Backup(ctx, dest); err == nil {
		t.Fatal("a backup overwrote a file")
	}
}

func TestOverview(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	write(t, s, func(tx *sql.Tx) error {
		for i, pos := range []int64{1, 2, 2} {
			in := device("n" + itoa(i))
			p := pos
			in.RackID, in.PositionU, in.HeightU = &rack, &p, 2
			address := "192.0.2." + itoa(i+1)
			switch i {
			case 0:
				in.HostIP = &address
			case 1:
				in.BMCAddress = &address
			default:
				in.SNMPAddress = &address
			}
			if _, err := s.CreateDevice(ctx, tx, &in, true); err != nil {
				return err
			}
		}
		in := device("loose")
		in.Status = "planned"
		_, err := s.CreateDevice(ctx, tx, &in, false)
		return err
	})
	o, err := s.GetOverview(ctx, s.Read())
	if err != nil {
		t.Fatal(err)
	}
	// Units 1-2, 2-3, 2-3: three distinct units of 42. The one without an address waits for no collection, and neither does the one that is only planned.
	never, n, err := s.ListDevices(ctx, s.Read(), DeviceFilter{Never: true, Limit: 10})
	if err != nil || n != 2 || len(never) != 2 {
		t.Fatalf("never collected: %d %v", n, err)
	}
	if o.Devices != 4 || o.ByStatus["active"] != 3 || o.ByStatus["planned"] != 1 || o.ByStatus["failed"] != 0 ||
		o.Unplaced != 1 || o.UnitsUsed != 3 || o.UnitsTotal != 42 || o.Power["unknown"] != 4 || o.NeverCollected != 2 {
		t.Fatalf("%+v", o)
	}
	// The two lists the numbers of the page lead to: in a rack, and in none.
	for _, f := range []struct {
		f    DeviceFilter
		want int
	}{{DeviceFilter{Mounted: true}, 3}, {DeviceFilter{Unplaced: true}, 1}} {
		if l, _, err := s.ListDevices(ctx, s.Read(), f.f); err != nil || len(l) != f.want {
			t.Errorf("%+v: %d, want %d (%v)", f.f, len(l), f.want, err)
		}
	}
	if o.InletMaxC != nil {
		t.Errorf("warmest air of nothing read: %v", *o.InletMaxC)
	}
	// The warmest air is of every device: one in no rack too, which the racks' figures leave out.
	inlet := func(name string, temp float64) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) error {
			dev, err := s.DeviceIDByName(ctx, tx, name)
			if err != nil {
				return err
			}
			id, err := s.StartRun(ctx, tx, dev, "redfish", "full", nil)
			if err != nil {
				return err
			}
			obs := &Observation{Facts: map[string]any{
				"bmc.inlet_temp_c": temp,
				"bmc.sensors":      []any{map[string]any{"name": "Inlet", "kind": "temperature", "value": temp, "status": "ok"}},
			}, Owned: func(k string) bool { return strings.HasPrefix(k, "bmc.") }}
			return s.FinishRun(ctx, tx, id, dev, "redfish", obs, "ok", "", "", 10)
		})
	}
	inlet("n0", 22.5)
	inlet("loose", 30.5)
	if o, err = s.GetOverview(ctx, s.Read()); err != nil {
		t.Fatal(err)
	}
	if o.InletMaxC == nil || *o.InletMaxC != 30.5 || o.InletMaxDevice != "loose" {
		t.Fatalf("warmest air %v of %q, want 30.5 of loose", o.InletMaxC, o.InletMaxDevice)
	}
}

// Readings that move on every run keep their value up to date and add nothing to the history,
// while a change that matters in the same fact (a sensor going critical) still does.
func TestVolatileFactsKeepNoHistory(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	in := device("node1")
	var dev int64
	write(t, s, func(tx *sql.Tx) (err error) { dev, err = s.CreateDevice(ctx, tx, &in, false); return })
	run := func(watts float64, temp float64, status string) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) error {
			id, err := s.StartRun(ctx, tx, dev, "redfish", "full", nil)
			if err != nil {
				return err
			}
			obs := &Observation{Facts: map[string]any{
				"bmc.power_watts": watts,
				"bmc.sensors":     []any{map[string]any{"name": "Inlet", "kind": "temperature", "value": temp, "status": status, "upper_critical": 45}},
			}, Owned: func(k string) bool { return strings.HasPrefix(k, "bmc.") }}
			return s.FinishRun(ctx, tx, id, dev, "redfish", obs, "ok", "", "", 10)
		})
	}
	run(310, 22.5, "ok")
	run(355, 23, "ok")
	run(298, 24.5, "ok")
	changes, _ := s.ListFactChanges(ctx, s.Read(), dev, "", 0, 0)
	if len(changes) != 2 {
		t.Fatalf("%d changes after three readings, want the first two only", len(changes))
	}
	got, _ := s.ListFacts(ctx, s.Read(), dev)
	for _, f := range got {
		if f.Key == "bmc.power_watts" && string(f.Value) != "298" {
			t.Errorf("the reading was not kept up to date: %s", f.Value)
		}
	}
	run(300, 47, "critical")
	changes, _ = s.ListFactChanges(ctx, s.Read(), dev, "", 0, 0)
	if len(changes) != 3 || changes[0].Key != "bmc.sensors" {
		t.Fatalf("a sensor going critical is history: %d changes", len(changes))
	}
}

// Clean-up keeps each device's last finished run of each source, however old: without it a
// device collected long ago showed as never collected, and its addresses were not compared.
func TestPruneKeepsTheLastRuns(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	var a, b int64
	write(t, s, func(tx *sql.Tx) (err error) {
		both := func(name string) *model.DeviceInput {
			in := device(name)
			bothWays(&in, name)
			return &in
		}
		if a, err = s.CreateDevice(ctx, tx, both("a"), false); err != nil {
			return err
		}
		b, err = s.CreateDevice(ctx, tx, both("b"), false)
		return err
	})
	run := func(dev int64, source, outcome string) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) error {
			id, err := s.StartRun(ctx, tx, dev, source, "full", nil)
			if err != nil {
				return err
			}
			var obs *Observation
			if outcome != "failed" {
				obs = &Observation{Facts: map[string]any{source + ".seen": outcome}}
			}
			return s.FinishRun(ctx, tx, id, dev, source, obs, outcome, "", "", 10)
		})
	}
	run(a, "ssh", "failed")
	run(a, "ssh", "ok")
	run(a, "redfish", "ok")
	run(a, "ipmi", "failed")
	run(b, "ssh", "failed")
	before, err := s.GetOverview(ctx, s.Read())
	if err != nil {
		t.Fatal(err)
	}
	// Every run is older than the cut-off.
	if _, err := s.Prune(ctx, Ends{Runs: model.Now() + 3600_000}); err != nil {
		t.Fatal(err)
	}
	after, err := s.GetOverview(ctx, s.Read())
	if err != nil {
		t.Fatal(err)
	}
	if after.NeverCollected != 0 || after.Failing != before.Failing || before.Failing != 2 {
		t.Fatalf("before %+v, after %+v", before, after)
	}
	d, _ := s.GetDevice(ctx, s.Read(), a)
	if d.Observed.LastSSH != "ok" || d.Observed.LastBMC != "failed" {
		t.Fatalf("%+v", d.Observed)
	}
	runs, err := s.ListRuns(ctx, s.Read(), RunFilter{DeviceID: a})
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, r := range runs {
		kept = append(kept, r.Source+" "+*r.Outcome)
	}
	if !slices.Equal(kept, []string{"ipmi failed", "redfish ok", "ssh ok"}) {
		t.Fatalf("runs of a: %v", kept)
	}
	if runs, _ := s.ListRuns(ctx, s.Read(), RunFilter{DeviceID: b}); len(runs) != 1 {
		t.Fatalf("runs of b: %d", len(runs))
	}
}

// A network counts the addresses inside it, and only those, also next to a larger network
// that holds it and for IPv6.
func TestPrefixUseCountsByRange(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	write(t, s, func(tx *sql.Tx) error {
		for _, c := range []string{"10.0.0.0/16", "10.0.1.0/24", "10.0.2.0/24", "10.1.0.0/24", "fd00::/64"} {
			if _, err := s.CreatePrefix(ctx, tx, &model.PrefixInput{CIDR: c}); err != nil {
				return err
			}
		}
		for i, a := range []string{"10.0.1.1", "10.0.1.255", "10.0.2.0", "10.0.3.4", "9.255.255.255", "10.1.1.0", "fd00::1", "fd00:0:0:1::1"} {
			in := device("n" + itoa(i))
			in.HostIP = ptr(a)
			if _, err := s.CreateDevice(ctx, tx, &in, false); err != nil {
				return err
			}
		}
		return nil
	})
	ps, err := s.ListPrefixes(ctx, s.Read())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, p := range ps {
		got[p.CIDR] = p.Used
	}
	want := map[string]int64{"10.0.0.0/16": 4, "10.0.1.0/24": 2, "10.0.2.0/24": 1, "10.1.0.0/24": 0, "fd00::/64": 1}
	for c, n := range want {
		if got[c] != n {
			t.Errorf("%s uses %d, want %d", c, got[c], n)
		}
	}
}

// A write goes on after a part of it was refused, and keeps the rest.
func TestTry(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	write(t, s, func(tx *sql.Tx) error {
		refused := 0
		for _, name := range []string{"North", "north", "South", "SOUTH", "West"} {
			err := s.Try(ctx, tx, func() error {
				_, err := s.CreateSite(ctx, tx, &model.SiteInput{Name: name})
				return err
			})
			var fe *FieldError
			if errors.As(err, &fe) && fe.Code == "taken" && fe.Field == "name" {
				refused++
			} else if err != nil {
				return err
			}
		}
		if refused != 2 {
			t.Errorf("%d refused", refused)
		}
		return nil
	})
	if sites, err := s.ListSites(ctx, s.Read()); err != nil || len(sites) != 3 {
		t.Fatalf("%d sites, %v", len(sites), err)
	}
}
