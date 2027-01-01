package backup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/examples"
	"github.com/kanggu12/dcimsum/internal/example"
	"github.com/kanggu12/dcimsum/internal/importer"
	"github.com/kanggu12/dcimsum/internal/metrics"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/dialect"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// A backup of one database put into another brings every row over as it was: from SQLite's file to a
// server, which is how an installation moves there, and back.
func TestMovesBetweenDatabases(t *testing.T) {
	if !storetest.Server() {
		t.Skip("takes a database server")
	}
	ctx := context.Background()
	was := filled(t)
	dir := t.TempDir()
	copied := filepath.Join(dir, "from-file.db")
	if err := was.Backup(ctx, copied); err != nil {
		t.Fatal(err)
	}
	address := storetest.Where(t, filepath.Join(dir, "dcimsum.db"))
	done, err := Restore(ctx, copied, dir, address, "test")
	if err != nil {
		t.Fatal(err)
	}
	if done.Devices < 20 || done.Before != "" {
		t.Fatalf("%+v", done)
	}
	st, err := store.Open(ctx, address)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	sameRows(t, was, st)
	// An id is not given twice, also not that of the last row, which was gone before the copy.
	var site int64
	if err := st.Write(ctx, func(tx *sql.Tx) (err error) {
		site, err = st.CreateSite(ctx, tx, &model.SiteInput{Name: "Later"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if site != goneSite+1 {
		t.Errorf("the next site has id %d, want %d", site, goneSite+1)
	}
	// Nor one that is there, in the table whose ids SQLite keeps no count of.
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		return st.AddSamples(ctx, tx, 1, "ssh", model.Now(), []metrics.Reading{{Series: metrics.Series{Metric: "filesystem.used", Label: "/new"}, Value: 1}})
	}); err != nil {
		t.Errorf("a new series of readings: %v", err)
	}

	// Back into a file, in a folder of its own.
	path, err := Make(ctx, st, dir, Kind{})
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	file := filepath.Join(home, "dcimsum.db")
	if _, err := Restore(ctx, path, home, file, "test"); err != nil {
		t.Fatal(err)
	}
	back, err := store.Open(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	defer back.Close()
	sameRows(t, st, back)
	if v, err := back.SchemaVersion(ctx); err != nil || v == 0 {
		t.Fatalf("schema %d, %v", v, err)
	}

	// Over what is there, of which a backup is made first. Not while a server has it.
	member, err := st.Join(ctx, model.Server{Name: "one at work"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(ctx, copied, dir, address, "test"); !errors.Is(err, store.ErrHeld) {
		t.Fatalf("a restore into a database in use: %v", err)
	}
	member.Leave()
	if done, err = Restore(ctx, copied, dir, address, "test"); err != nil || done.Before == "" {
		t.Fatalf("%+v, %v", done, err)
	}
	if info, err := os.Stat(done.Before); err != nil || info.Size() == 0 {
		t.Fatalf("the backup of what was there: %v", err)
	}
	sameRows(t, was, st)
	if left, _ := filepath.Glob(filepath.Join(dir, "dcimsum.db*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

// The same into another file, which needs no server: a table that filled leaves empty is found by the tests of every
// commit and not by those of a release alone.
func TestMovesIntoAnotherFile(t *testing.T) {
	ctx := context.Background()
	was := filled(t)
	copied := filepath.Join(t.TempDir(), "copy.db")
	if err := was.Backup(ctx, copied); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	file := filepath.Join(home, "dcimsum.db")
	if _, err := Restore(ctx, copied, home, file, "test"); err != nil {
		t.Fatal(err)
	}
	back, err := store.Open(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	defer back.Close()
	sameRows(t, was, back)
}

// Names that SQLite tells apart and a server does not are told with the name, and what the server had
// stays.
func TestNamesThatAreOne(t *testing.T) {
	if !storetest.Server() {
		t.Skip("takes a database server")
	}
	ctx := context.Background()
	dir := t.TempDir()
	was, err := store.Open(ctx, filepath.Join(dir, "from.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer was.Close()
	address := storetest.Where(t, filepath.Join(dir, "dcimsum.db"))
	st, err := store.Open(ctx, address)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, add := range []struct {
		to   *store.Store
		name string
	}{{was, "École"}, {was, "école"}, {st, "Before"}} {
		if err := add.to.Write(ctx, func(tx *sql.Tx) error {
			_, err := add.to.CreateSite(ctx, tx, &model.SiteInput{Name: add.name})
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	copied := filepath.Join(dir, "copy.db")
	if err := was.Backup(ctx, copied); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(ctx, copied, dir, address, "test"); err == nil || !strings.Contains(strings.ToLower(err.Error()), `copying sites: "école" is there twice for this database`) {
		t.Errorf("the message is %v", err)
	}
	if sites, err := st.ListSites(ctx, st.Read()); err != nil || len(sites) != 1 || sites[0].Name != "Before" {
		t.Errorf("the sites are %v, %v", sites, err)
	}
}

// goneSite is the id of the last site in filled, which is deleted again.
const goneSite = 2

// A backup that an older version made is put back like any other: nobody is signed in by it, also not
// who had signed out since, and the audit log says that it was done.
func TestRestoresAnOlderVersion(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	old := filepath.Join(dir, "old.db")
	first, err := os.ReadFile("../store/migrations/sqlite/0001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", old)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{string(first), "PRAGMA user_version = 1",
		"INSERT INTO users (id, username, role, password_hash, created_at, updated_at) VALUES (1, 'admin', 'admin', 'x', 1, 1)",
		"INSERT INTO sessions (token_hash, user_id, csrf, created_at, last_seen_at, expires_at) VALUES ('h', 1, 'c', 1, 1, 9999999999999)"} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	at := storetest.Where(t, filepath.Join(dir, "dcimsum.db"))
	if _, err := Restore(ctx, old, dir, at, "ops"); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, at)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var users, sessions, said int
	if err := st.Read().QueryRowContext(ctx, "SELECT (SELECT count(*) FROM users), (SELECT count(*) FROM sessions), (SELECT count(*) FROM audit WHERE action = 'backup.restore' AND actor = 'ops')").Scan(&users, &sessions, &said); err != nil {
		t.Fatal(err)
	}
	if users != 1 || sessions != 0 || said != 1 {
		t.Errorf("%d users, %d sessions, %d entries of the restore; want 1, 0 and 1", users, sessions, said)
	}
}

// filled is a database in a file with something in nearly every table.
func filled(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "dcimsum.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	var doc importer.Document
	if err := json.Unmarshal(examples.Example, &doc); err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.Write(ctx, func(tx *sql.Tx) error {
		res, err := importer.Apply(ctx, importer.Env{
			Store:       st,
			CheckSecret: func(kind, secret, passphrase string) error { return nil },
			Seal:        func(id int64, secret, passphrase string) ([]byte, error) { return []byte(secret), nil },
			Audit:       func(tx *sql.Tx, entity, action string, id int64, summary string, before, after any) error { return nil },
		}, tx, &doc, importer.Options{})
		if err == nil && len(res.Problems) > 0 {
			err = fmt.Errorf("%+v", res.Problems)
		}
		return err
	}))
	world, err := example.New(examples.Example, func(context.Context, int64) bool { return true })
	must(err)
	devices, _, err := st.ListDevices(ctx, st.Read(), store.DeviceFilter{})
	must(err)
	must(world.Load(ctx, st, devices, time.Now()))
	// The rest by hand, with what a database could take for something else: text in another script,
	// spaces at its end, bytes of every value, numbers at the end of their range.
	every := make([]byte, 256)
	for i := range every {
		every[i] = byte(i)
	}
	must(st.Write(ctx, func(tx *sql.Tx) error {
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{"INSERT INTO sites (id, name, created_at, updated_at) VALUES (?, 'Gone', 1, 1)", []any{goneSite}},
			{"DELETE FROM sites WHERE id = ?", []any{goneSite}},
			{"INSERT INTO users (username, display_name, role, password_hash, created_at, updated_at) VALUES ('Kim', '김 \U0001F95F ''quoted'' \\back', 'admin', 'x', 1, 9007199254740993)", nil},
			{"INSERT INTO sessions (token_hash, user_id, csrf, created_at, last_seen_at, expires_at) VALUES ('h', 1, 'c', 1, 1, 9999999999999)", nil},
			{"INSERT INTO tokens (user_id, name, prefix, secret_hash, scope, created_at) VALUES (1, 'script', 'p', 's', 'viewer', 1)", nil},
			{"INSERT INTO credentials (name, kind, username, secret, created_at, updated_at) VALUES ('bytes', 'ssh_password', 'ops', ?, 1, 1)", []any{every}},
			{"INSERT INTO secret_stores (id, name, url, auth, has_secret, created_at, updated_at) VALUES (1, 'Vault  서울', 'https://vault.example', 'token', 1, 1, 1)", nil},
			{"INSERT INTO store_secrets (store_id, sealed) VALUES (1, ?)", []any{every}},
			{"INSERT INTO credentials (name, kind, username, secret, store_id, store_path, store_field, secret_at, created_at, updated_at) VALUES ('elsewhere', 'bmc', 'ops', ?, 1, 'secret/a#b', '비밀 ', 9007199254740993, 1, 1)", []any{[]byte{}}},
			{"INSERT INTO place_hours (kind, place_id, hour, watts, peak, devices, metered, inlet) VALUES ('rack', 1, 494000, 1.5, 2.25, 3, 1, 24.125)", nil},
			{"INSERT INTO gateways (id, name, description, token_prefix, token_hash, token_at, networks, created_at, updated_at) VALUES (1, 'Busan  부산', '', 'p', 'h', 9007199254740993, '[\"10.20.0.0/16\"]', 1, 1)", nil},
			{"INSERT INTO gateway_taken (stream, device_id, source, upto, at) SELECT '0123456789abcdef', min(id), 'snmp', 9007199254740993, 1 FROM devices", nil},
			{"INSERT INTO serial_log (device_id, at, data) SELECT min(id), 9007199254740993, ? FROM devices", []any{every}},
			{"INSERT INTO issues (room_id, code, subject, level, limit_value, opened_at) VALUES (1, 'spare.low', '부품', 'warning', 1.5, 1)", nil},
			{"INSERT INTO place_limits (device_id, limits, created_at, updated_at) SELECT min(id), '{\"memory_warning_percent\": 99}', 1, 1 FROM devices", nil},
			{"INSERT INTO storage_days (day, kind, bytes, row_count) VALUES ('2026-12-23', 'readings', 9007199254740993, 1)", nil},
			{"INSERT INTO settings (key, value, updated_at) VALUES ('install.name', '\"a  \"', 1)", nil},
			{"INSERT INTO alert_channels (name, kind, created_at, updated_at) VALUES ('team', 'slack', 1, 1)", nil},
			{"INSERT INTO alert_sends (channel_id, kind, key, title, content, state, created_at) VALUES (1, 'test', 'k', 'line\nand line', '', 'sent', 1)", nil},
			{"INSERT INTO quiet_times (device_id, starts_at, ends_at, reason, created_at, updated_at) VALUES (1, 1, 2, 'trailing  ', 1, 1)", nil},
			{"INSERT INTO quiet_targets (quiet_time_id, rack_id) SELECT min(q.id), min(r.id) FROM quiet_times q, racks r", nil},
			{"INSERT INTO photos (device_id, caption, type, w_px, h_px, bytes, hash, created_at, updated_at, thumb, data) VALUES (1, '앞면', 'image/jpeg', 4, 3, 256, 'h', 1, 1, ?, ?)", []any{[]byte{}, every}},
			{"INSERT INTO meta (key, value) VALUES ('example', '1')", nil},
			{"INSERT INTO example_items (entity, id, version) VALUES ('device', 1, 3)", nil},
			{"INSERT INTO device_credentials (device_id, purpose, credential_id) VALUES (1, 'ssh', 1)", nil},
			{"INSERT INTO auth_strikes (device_id, credential_id, failures, last_at) VALUES (1, 1, 2, 1)", nil},
			{"INSERT INTO host_keys (address, port, key_type, fingerprint, public_key, first_seen_at, last_seen_at, state, offered_key) VALUES ('2001:db8::1', 22, 'ssh-ed25519', 'SHA256:x', ?, 1, 2, 'changed', ?)", []any{every, every}},
			{"INSERT INTO tls_pins (address, port, fingerprint, subject, first_seen_at, last_seen_at) VALUES ('192.0.2.1', 443, 'x', 'CN=bmc, O=서버', 1, 2)", nil},
			{"INSERT INTO identity_providers (id, name, kind, admin_groups, bind_dn, has_secret, created_at, updated_at) VALUES (1, 'AD', 'ldap', '[\"CN=Admins,DC=example\"]', 'CN=bind\\, er', 1, 1, 1)", nil},
			{"INSERT INTO identity_secrets (provider_id, sealed) VALUES (1, ?)", []any{every}},
			{"INSERT INTO alert_secrets (channel_id, sealed) VALUES (1, ?)", []any{every}},
			{"INSERT INTO alert_channel_rooms (channel_id, room_id) VALUES (1, 1)", nil},
			{"INSERT INTO alert_told (channel_id, issue_id, level, told) SELECT 1, min(id), 'critical', 1 FROM issues", nil},
			{"INSERT INTO jobs (id, kind, state, created_by, actor, created_at, params, summary) VALUES (1, 'scan', 'done', 1, 'Kim', 1, '{\"n\":1e3}', '{}')", nil},
			{"INSERT INTO power_actions (device_id, job_id, action, state, error_detail, created_at) VALUES (1, 1, 'restart', 'failed', 'a \t tab', 1)", nil},
			{"INSERT INTO scans (id, job_id, targets, addresses, ssh, bmc) VALUES (1, 1, '192.0.2.0/24', 254, 1, 0)", nil},
			{"INSERT INTO scan_finds (scan_id, side, address, port, public_key) VALUES (1, 'ssh', '192.0.2.9', 22, ?)", []any{every}},
			{"INSERT INTO room_pictures (id, type, w_px, h_px, hash, x_mm, y_mm, width_mm, created_at, updated_at, data) VALUES (1, 'image/png', 2, 2, 'h', -600, 0, 6000, 1, 1, ?)", []any{every}},
			{"INSERT INTO calendar_keys (user_id, key_hash, locale, created_at) VALUES (1, 'k', 'ko', 1)", nil},
			{"INSERT INTO saved_views (user_id, page, name, query, shared, created_at, updated_at) VALUES (1, 'devices', '내 서버 ', 'q=gpu&sort=-name', 1, 1, 1)", nil},
			{"INSERT INTO clusters (id, name, kind, url, labels, device_id, has_secret, created_at, updated_at) VALUES (1, 'prod', 'kubernetes', 'https://k8s.example:6443', '[\"role\"]', 1, 1, 1, 1)", nil},
			{"INSERT INTO cluster_secrets (cluster_id, sealed) VALUES (1, ?)", []any{every}},
			{"INSERT INTO cluster_nodes (cluster_id, name, addresses, device_id, matched, state, since, reason, about) VALUES (1, 'cn001', '[\"192.0.2.1\"]', 1, 'name', 'drained', 1, 'PSU 교체', '{\"cpus\":128}')", nil},
			{"INSERT INTO cluster_picks (cluster_id, node, device_id) VALUES (1, 'CN001 ', NULL)", nil},
			{"INSERT INTO netboxes (id, name, url, has_secret, created_at, updated_at) VALUES (1, 'NetBox', 'https://netbox.example', 1, 1, 1)", nil},
			{"INSERT INTO netbox_secrets (netbox_id, sealed) VALUES (1, ?)", []any{every}},
			{"INSERT INTO netbox_items (netbox_id, ref, entity, item_id, name, source, version, fields) VALUES (1, 'dcim.device:1', 'device', 1, 'cn001', 'x', 1, '{\"position_u\":3}')", nil},
			{"INSERT INTO netbox_runs (netbox_id, job_id, started_at, finished_at, outcome, report) VALUES (1, 1, 1, 2, 'partly', '{\"items\":[]}')", nil},
			{"INSERT INTO work_orders (id, title, kind, state, assignee_id, starts_at, ends_at, ticket_url, notes, created_by, created_at, updated_at) VALUES (1, 'A03 이전 ''급함''', 'move', 'under_way', 1, 1, 2, 'https://tickets.example/42', 'trailing  ', 'Kim', 1, 1)", nil},
			{"INSERT INTO work_steps (work_order_id, seq, kind, device_id, rack_id, position_u, face, plan, was, done_at, done_by, created_at, updated_at, things_known) VALUES (1, 1, 'move', 1, 1, 40, 'rear', '{\"position_u\":40}', '{\"position_u\":1}', 2, 'Kim', 1, 2, 1)", nil},
			{"INSERT INTO work_steps (work_order_id, seq, kind, text, created_at, updated_at, things_known) VALUES (1, 2, 'note', 'line\nand line', 1, 1, 1)", nil},
			{"INSERT INTO work_step_things (step_id, kind, thing_id) SELECT min(id), 'device', 1 FROM work_steps", nil},
			{"INSERT INTO work_step_things (step_id, kind, thing_id) SELECT min(id), 'rack', 1 FROM work_steps", nil},
			{"INSERT INTO rack_checks (id, rack_id, started_by, ended_at, ended_by, created_at, updated_at) VALUES (1, 1, 'Kim', 2, 'Kim', 1, 2)", nil},
			{"INSERT INTO rack_checks (id, rack_id, open_rack, created_at, updated_at) VALUES (2, 2, 2, 1, 1)", nil},
			{"INSERT INTO rack_check_items (rack_check_id, device_id, verdict, serial, note, settled_at, settled_by, settled_how, created_at, updated_at) VALUES (1, 1, 'different', 'SN  ', '앞면 라벨', 2, 'Kim', 'left', 1, 2)", nil},
			{"INSERT INTO rack_check_items (rack_check_id, verdict, name, position_u, created_at, updated_at) VALUES (1, 'added', 'unknown 1U', 41, 1, 1)", nil},
			{"INSERT INTO power_steps (job_id, device_id, at, step, target, state, detail) VALUES (1, 1, 1, 'outlet_off', 'pdu-a01-a/1', 'done', 'a \t tab')", nil},
			{"INSERT INTO opendcims (id, name, url, auth, username, ca, weights, has_secret, imported_at, created_at, updated_at) VALUES (1, 'north', 'https://dcim.example', 'key', 'reader', '-----BEGIN CERTIFICATE-----\n', 'kg', 1, 2, 1, 1)", nil},
			{"INSERT INTO opendcim_secrets (opendcim_id, sealed) VALUES (1, ?)", []any{every}},
			{"INSERT INTO device_peaks (device_id, watts, hour) SELECT min(id), 612.5, 494000 FROM devices", nil},
			{"INSERT INTO device_events (device_id, source, ref, at, seen_at, kind, level, part, message, fault, private, twin) SELECT min(id), 'bmc', 'i:x', 9007199254740993, 1, 'memory', 'critical', 'DIMM A3', '모듈 ''A3'' \\ ', 1, 0, 1 FROM devices", nil},
			{"INSERT INTO snmp_definitions (id, name, object_id, description, entries, created_at, updated_at) VALUES (1, '랙 PDU  ', '1.3.6.1.4.1.32473', 'trailing  ', '[{\"fact\":\"pdu.power_watts\",\"oid\":\"1.3.6.1.4.1.32473.1\"}]', 1, 1)", nil},
			{"INSERT INTO snmp_definition_devices (device_id, definition_id) SELECT min(id), 1 FROM devices", nil},
			{"INSERT INTO saml_keys (id, certificate, sealed, created_at) VALUES (1, '-----BEGIN CERTIFICATE-----\n', ?, 9007199254740993)", []any{every}},
			{"INSERT INTO saml_answers (token_hash, provider_id, user_id, request, answer, expires_at) VALUES ('h', 1, 1, 'r', '{\"이름\":\"김\"}', 9999999999999)", nil},
			{"INSERT INTO saml_used (provider_id, assertion, expires_at) VALUES (1, '_a  ', 9999999999999)", nil},
			{"INSERT INTO tickets (id, channel_id, kind, ref, remote_id, ticket_key, url, title, state, phase, created_by, created_at) VALUES (1, 1, 'jira', 'r  ', '10042', 'OPS-42', 'https://jira.example.com/browse/OPS-42', 'cn036 메모리 ''B1''', '진행 중', 'doing', 'Kim', 1)", nil},
			{"INSERT INTO ticket_issues (ticket_id, issue_id) SELECT 1, min(id) FROM issues", nil},
			{"UPDATE work_orders SET ticket_id = 1 WHERE id = 1", nil},
			{"INSERT INTO teams (id, name, mark, description, created_at, updated_at) VALUES (101, '플랫폼  ', '플', 'line\nand line', 1, 1)", nil},
			{"INSERT INTO team_members (team_id, user_id) VALUES (1, 1)", nil},
			{"INSERT INTO team_groups (team_id, provider_id, name) VALUES (1, 1, 'cn=dcim,ou=groups,dc=example,dc=com')", nil},
			{"INSERT INTO place_groups (id, provider_id, name, role) VALUES (1, 1, '서울 운영 ', 'operator')", nil},
			{"INSERT INTO place_grants (user_id, room_id, role) VALUES (1, 1, 'viewer')", nil},
			{"INSERT INTO place_grants (team_id, site_id, role) SELECT 1, min(id), 'operator' FROM sites", nil},
			{"INSERT INTO place_hours (kind, place_id, hour, watts, units, present) VALUES ('team', 1, 494000, 1.5, 7, 9007199254740993)", nil},
			{"UPDATE users SET everywhere = 1, sso_groups = '[\"a  \"]' WHERE id = 1", nil},
			{"UPDATE racks SET team_id = 1 WHERE id = 1", nil},
			{"UPDATE devices SET team_id = 1 WHERE id = 1", nil},
			{"INSERT INTO custom_fields (id, field_key, name, kind, targets, choices, position, created_at, updated_at) VALUES (1000, 'grade_up', '보안 등급  ', 'choice', '[\"device\",\"rack\"]', '[\"공개\",\"비밀 ''가''\"]', 9, 1, 9007199254740993)", nil},
			{"INSERT INTO field_values (field_id, device_id, value, words, number) SELECT 1000, min(id), '비밀 ''가''', '비밀 ''가''', 1 FROM devices", nil},
			{"INSERT INTO field_values (field_id, rack_id, value, words, number) SELECT 1000, min(id), '공개 ', '공개 ', 0.125 FROM racks", nil},
			{"INSERT INTO second_steps (user_id, sealed, on_since, last_step, created_at) VALUES (1, ?, 1, 9007199254740993, 1)", []any{every}},
			{"INSERT INTO recovery_codes (user_id, hash, used_at) VALUES (1, 'h', NULL)", nil},
			{"INSERT INTO energy_meters (id, room_id, device_id, name, from_hour, kept_hour, created_at, updated_at) VALUES (1, 1, 1, '주 계량기  ', 494000, 494001, 1, 1)", nil},
			{"INSERT INTO energy_hours (meter_id, hour, watts) VALUES (1, 494000, 97700.125)", nil},
			{"INSERT INTO energy_months (room_id, month, kwh, cost, note, created_at, updated_at) VALUES (1, '2026-11', 72851.5, 12865.54, '고지서 ''11월'' ', 1, 1)", nil},
			{"INSERT INTO reliability_devices (id, name, kind, maker, model, rack_id, rack, gone_at) VALUES (9007, '지운 장비  ', 'server', 'Example  ', 'M ''1''', 1, 'A01 ', 9007199254740993)", nil},
			{"INSERT INTO reliability_spans (device_id, kind, from_at, to_at) VALUES (9007, 'watched', 1, 9007199254740993)", nil},
			{"INSERT INTO reliability_issues (id, device_id, code, opened_at, critical_at, closed_at, gone) VALUES (90071, 9007, 'ssh', 9007199254740993, 1, NULL, 1)", nil},
			{"INSERT INTO reliability_targets (room_id, target, version, created_at, updated_at) VALUES (1, 99.995, 3, 1, 9007199254740993)", nil},
			{"INSERT INTO disposals (id, room_id, name, bought_on, done_on, user_id, note, created_at, updated_at) VALUES (1, 1, 'old  ', '2020-01-31', '2026-12-30', 1, 'line\nand line', 1, 9007199254740993)", nil},
			{"INSERT INTO disposal_disks (disposal_id, seq, name, size_bytes, media, erased, erased_on, certificate) VALUES (1, 1, 'sda', 9007199254740993, 'ssd', 'destroyed', '2026-12-29', '증명 ''7'' ')", nil},
			{"INSERT INTO rmas (id, vendor, return_due, note, user_id, created_at, updated_at) VALUES (1, 'Example  시스템', '2027-01-13', 'trailing  ', 1, 1, 9007199254740993)", nil},
			{"INSERT INTO rma_items (rma_id, seq, device_id, room_id, part, serial, evidence, issue_id) SELECT 1, 1, 1, 1, 'disk', 'SN  ', 'line\nand \\ line', min(id) FROM issues", nil},
			{"INSERT INTO rma_notes (rma_id, at, user_id, actor, text) VALUES (1, 9007199254740993, 1, 'Kim', '전화함 ')", nil},
			{"INSERT INTO rcas (id, title, started_at, noticed_at, ended_at, summary, impact, lessons, user_id, created_at, updated_at) VALUES (1, '랙 A04  ', 1, NULL, 9007199254740993, '- [x] 확인\n\n| a | b |', 'trailing  ', 'a \\* b', 1, 1, 9007199254740993)", nil},
			{"INSERT INTO rca_things (rca_id, seq, device_id, room_id, name, model, place) SELECT 1, 1, min(id), 1, 'cn001 ', 'M ''1''', '서울 A01' FROM devices", nil},
			{"INSERT INTO rca_issues (rca_id, issue_id, device_name, code, issue, opened_at) VALUES (1, 9007199254740993, 'cn001', 'ssh', '{\"value\":1e3}', 1)", nil},
			{"INSERT INTO rca_causes (rca_id, seq, role, kind, text, whys) VALUES (1, 1, 'factor', 'design', 'line\nand line', '[\"왜  \"]')", nil},
			{"INSERT INTO rca_actions (rca_id, seq, kind, text, owner, due_on, work_order_id, rma_id) VALUES (1, 1, 'prevent', '스위치 하나 더 ', 'Kim', '2027-01-25', 1, 1)", nil},
			{"INSERT INTO rca_entries (rca_id, at, kind, ref, said, text, private) VALUES (1, 9007199254740993, 'log', 'event:1', '{\"message\":\"AC  lost\"}', '', 1)", nil},
			{"INSERT INTO text_pictures (id, name, type, w_px, h_px, bytes, created_at, unused_since, thumb, data) VALUES (1, '4x3-abcdefghij0123456789', 'image/png', 4, 3, 256, 1, 9007199254740993, ?, ?)", []any{[]byte{}, every}},
			{"INSERT INTO label_templates (id, name, entity, width_mm, height_mm, words, qr, created_at, updated_at) VALUES (1, '장비 앞  ', 'device', 62, 28.5, '[{\"text\":\"{name} \"}]', '{page}', 1, 1)", nil},
			{"INSERT INTO label_printers (id, name, address, dpi, created_at, updated_at) VALUES (1, 'Zebra  서버룸', '192.0.2.7:9101', 300, 1, 9007199254740993)", nil},
			{"INSERT INTO audit (at, actor, action, entity, summary, before, after) VALUES (1, 'Kim', 'device.update', 'device', 'x', '{\"a\":null}', '{\"a\":[1,2.50]}')", nil},
		} {
			if _, err := tx.ExecContext(ctx, q.sql, q.args...); err != nil {
				return fmt.Errorf("%s: %w", q.sql, err)
			}
		}
		return nil
	}))
	return st
}

// sameRows compares every table of two databases, but for what a restore changes: nobody is signed
// in, and the audit log says that it was done.
func sameRows(t *testing.T, a, b *store.Store) {
	t.Helper()
	one, other := rowsOf(t, a), rowsOf(t, b)
	if len(one) < 40 || len(one) != len(other) {
		t.Fatalf("%d tables and %d", len(one), len(other))
	}
	var empty []string
	// Who is at work on a database, and whose turn it is to write, is that database's own.
	turn := func(r string) bool { return strings.Contains(r, `key="writes:`) }
	for table, want := range one {
		if slices.Contains([]string{"servers", "leader", "events"}, table) {
			continue
		}
		got := other[table]
		if table == "meta" {
			got, want = slices.DeleteFunc(got, turn), slices.DeleteFunc(want, turn)
		}
		if len(want) == 0 {
			empty = append(empty, table)
		}
		for _, r := range want {
			if !slices.Contains(got, r) {
				t.Errorf("%s: a row is not there: %.300s", table, r)
				break
			}
		}
		if len(got) != len(want) {
			t.Errorf("%s: %d rows and %d", table, len(want), len(got))
		}
	}
	if slices.Sort(empty); len(empty) > 0 {
		t.Errorf("nothing in them to compare: %s", strings.Join(empty, ", "))
	}
}

// rowsOf is every row of every table, as text.
func rowsOf(t *testing.T, st *store.Store) map[string][]string {
	t.Helper()
	ctx := context.Background()
	query := "SELECT m.name, c.name FROM sqlite_master m JOIN pragma_table_xinfo(m.name) c ON c.hidden = 0 WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite%' ORDER BY 1, 2"
	switch st.Kind() {
	case store.Postgres:
		query = "SELECT table_name, column_name FROM information_schema.columns WHERE table_schema = current_schema() AND is_generated = 'NEVER' ORDER BY 1, 2"
	case store.MySQL, store.MariaDB:
		query = "SELECT table_name, column_name FROM information_schema.columns WHERE table_schema = database() AND coalesce(generation_expression, '') = '' ORDER BY table_name, column_name"
	}
	rows, err := st.Read().QueryContext(ctx, dialect.Own+query)
	if err != nil {
		t.Fatal(err)
	}
	columns := map[string][]string{}
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			t.Fatal(err)
		}
		columns[table] = append(columns[table], column)
	}
	rows.Close()
	out := map[string][]string{}
	for table, cols := range columns {
		// Each database has its own order of names.
		slices.Sort(cols)
		where := ""
		switch table {
		case "sessions":
			// Ended by the restore.
			continue
		case "meta":
			where = " WHERE key NOT IN ('writer', 'schema', 'health_probe')"
		case "audit":
			where = " WHERE action <> 'backup.restore'"
		case "sites":
			// Made in between, by the test.
			where = " WHERE name <> 'Later'"
		}
		rows, err := st.Read().QueryContext(ctx, "SELECT "+strings.Join(cols, ", ")+" FROM "+table+where)
		if err != nil {
			t.Fatal(err)
		}
		out[table] = []string{}
		for rows.Next() {
			values, to := make([]any, len(cols)), make([]any, len(cols))
			for i := range values {
				to[i] = &values[i]
			}
			if err := rows.Scan(to...); err != nil {
				t.Fatal(err)
			}
			var b strings.Builder
			for i, v := range values {
				if text, ok := v.([]byte); ok {
					v = string(text)
				}
				fmt.Fprintf(&b, "%s=%#v ", cols[i], v)
			}
			out[table] = append(out[table], b.String())
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		rows.Close()
	}
	return out
}
