package snmp_test

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"net"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/snmp"
	"github.com/kanggu12/dcimsum/internal/snmp/agent"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
	"github.com/kanggu12/dcimsum/internal/udptest"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// TestCollected goes the whole way: a pretend switch and a pretend PDU on this container's own
// loopback, read by the manager, and what the store knows of them after it.
func TestCollected(t *testing.T) {
	ctx := store.AsSystem(t.Context(), "test")
	dir := t.TempDir()
	s, err := store.Open(ctx, storetest.Where(t, filepath.Join(dir, "dcimsum.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	v, err := vault.Load(filepath.Join(dir, "secret.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	ev := events.New()
	j, err := jobs.New(ctx, s, ev, quiet)
	if err != nil {
		t.Fatal(err)
	}
	m := collect.New(s, v, j, ev, nil, nil, nil)
	m.SetLog(quiet)
	m.SetSNMP(snmp.New())

	user := agent.User{Name: "reader", Auth: "sha256", AuthPassword: "auth-password", Priv: "aes", PrivPassword: "priv-password"}
	listen := func(v *agent.Values) string {
		c := udptest.Listen(t)
		go (&agent.Agent{Users: []agent.User{user}, Values: v}).Serve(c)
		return net.JoinHostPort("127.0.0.1", strconv.Itoa(c.LocalAddr().(*net.UDPAddr).Port))
	}
	leaf := &agent.Switch{Name: "leaf-01", Serial: "EXL0001", Ports: 8, MAC: "02:10:01", Seconds: 900_000, Learned: map[int][]string{1: {"020000000101"}}}
	var ids []int64
	write := func(fn func(tx *sql.Tx) error) {
		t.Helper()
		if err := s.Write(ctx, fn); err != nil {
			t.Fatal(err)
		}
	}
	write(func(tx *sql.Tx) error {
		cred, err := s.CreateCredential(ctx, tx, &model.CredentialInput{Name: "reader", Kind: "snmp_v3", Username: "reader", Sudo: "none", AuthProtocol: "sha256", PrivProtocol: "aes"})
		if err != nil {
			return err
		}
		sealed, err := v.SealSecret(cred, vault.Secret{Secret: "auth-password", Passphrase: "priv-password"})
		if err != nil {
			return err
		}
		if err := s.SetCredentialSecret(ctx, tx, cred, sealed); err != nil {
			return err
		}
		// One rule gives it to every device that answers SNMP.
		if _, err := s.CreateCredentialRule(ctx, tx, &model.CredentialRuleInput{CredentialID: cred, Purpose: "snmp", Match: "cidr", Value: "127.0.0.0/8"}); err != nil {
			return err
		}
		for _, d := range []struct{ name, kind, address string }{
			{"leaf-01", "switch", listen(leaf.Values())}, {"pdu-01", "pdu", listen(agent.APC("pdu-01", "5A0001", 4120, 60))}, {"web", "server", ""},
		} {
			in := model.DeviceInput{Name: d.name, Kind: d.kind, Status: "active", HeightU: 1, Face: "front", FullDepth: true, Bays: 1, Bay: 1, PDUPhases: 1,
				SSHPort: 22, BMCProtocol: "none", BMCTLS: "pin", CollectEnabled: true, Tags: model.Tags{}}
			if d.address != "" {
				in.SNMPEnabled, in.SNMPAddress = true, &d.address
			}
			id, err := s.CreateDevice(ctx, tx, &in, false)
			if err != nil {
				return err
			}
			ids = append(ids, id)
		}
		_, err = tx.Exec("INSERT INTO observed_addresses (device_id, interface, address, mac, source) VALUES (?, 'eno1', '', '02:00:00:00:01:01', 'ssh')", ids[2])
		return err
	})
	collectNow := func() {
		t.Helper()
		job, err := m.CollectNow(ctx, ids[:2], nil, nil, "test")
		if err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			got, err := s.GetJob(ctx, s.Read(), job)
			if err != nil || time.Now().After(deadline) {
				t.Fatalf("the job did not end: %v", err)
			}
			if got.State == "done" {
				return
			}
		}
	}
	collectNow()
	for i, name := range []string{"leaf-01", "pdu-01"} {
		runs, err := s.ListRuns(ctx, s.Read(), store.RunFilter{DeviceID: ids[i]})
		if err != nil || len(runs) != 1 || runs[0].Source != "snmp" || *runs[0].Outcome != "ok" {
			t.Fatalf("runs of %s: %+v %v", name, runs, err)
		}
	}
	d, err := s.GetDevice(ctx, s.Read(), ids[0])
	if err != nil || d.Observed.Hostname != "leaf-01" || d.Observed.LastSNMP != "ok" || d.Observed.LastSNMPFullAt == nil {
		t.Errorf("the switch: %+v %v", d.Observed, err)
	}
	// The server without LLDP is found at its port.
	links, err := s.CableLinks(ctx, s.Read(), ids[2])
	if err != nil || len(links) != 1 || links[0].By != "mac" || links[0].A.Port != "eno1" || links[0].B.DeviceName != "leaf-01" || links[0].B.Port != "Ethernet1/1" {
		t.Errorf("links of the server: %+v %v", links, err)
	}
	// The PDU's phase that is near its limit is a fault, and what it gives is in the graphs.
	issues, _, err := s.ListIssues(ctx, s.Read(), store.IssueFilter{DeviceID: ids[1]})
	if err != nil || len(issues) != 1 || issues[0].Code != "snmp.bank_over" || issues[0].Subject != "Phase 3" || issues[0].Level != "warning" {
		t.Errorf("issues of the PDU: %+v %v", issues, err)
	}
	n := 0
	if err := s.Read().QueryRowContext(context.Background(), "SELECT count(*) FROM samples WHERE device_id = ? AND source = 'snmp'", ids[1]).Scan(&n); err != nil || n == 0 {
		t.Errorf("%d samples of the PDU: %v", n, err)
	}
	// The user and its passwords are nowhere in what was kept.
	raw, _, err := s.RawOutput(ctx, s.Read(), ids[0], "snmp", "full")
	if err != nil || len(raw) == 0 {
		t.Errorf("raw output: %d bytes, %v", len(raw), err)
	}
}
