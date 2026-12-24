package collect

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// asking is a fakeSNMP that people can ask too, and that notes when it was.
type asking struct {
	fakeSNMP
	inside chan struct{}
	goOn   chan struct{}
	asked  []SNMPTarget
	at     []time.Time
}

func (a *asking) TryDefinition(_ context.Context, t SNMPTarget, _ []model.SNMPEntry) (*model.SNMPTryResult, error) {
	a.mu.Lock()
	a.asked, a.at = append(a.asked, t), append(a.at, time.Now())
	a.mu.Unlock()
	if a.inside != nil {
		a.inside <- struct{}{}
		<-a.goOn
	}
	return &model.SNMPTryResult{Questions: 1}, nil
}

func (a *asking) Walk(_ context.Context, t SNMPTarget, below, _ string) (*model.SNMPWalk, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.asked, a.at = append(a.asked, t), append(a.at, time.Now())
	return &model.SNMPWalk{Next: below}, nil
}

// A person asks a device with the credential that it is read with, one at a time and never beside a reading of the
// schedule, and the device has a rest between two of them.
func TestAPersonAsksADevice(t *testing.T) {
	e, a := newEnv(t), &asking{}
	e.m.SetSNMP(a)
	pdu := e.device("pdu-a", func(d *model.DeviceInput) { onSNMP(d); d.Kind = "pdu" })
	e.give(pdu, "snmp", e.cred("pdus", "snmp_v2c", "", "none", vault.Secret{Secret: "the-community"}))
	if out, err := e.m.WalkSNMP(e.ctx, pdu, "1.3.6.1", ""); err != nil || out.Next != "1.3.6.1" || a.asked[0].Community != "the-community" || a.asked[0].Address != "192.0.2.10" {
		t.Fatalf("%+v %v, asked %+v", out, err, a.asked)
	}
	ended := time.Now()
	if out, err := e.m.TryDefinition(e.ctx, pdu, nil); err != nil || out.Questions != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	if rest := a.at[1].Sub(ended); rest < exploreRest-50*time.Millisecond {
		t.Errorf("asked again after %s", rest)
	}

	// While one asks, another is told so, and a run of the schedule waits for its next turn.
	a.inside, a.goOn = make(chan struct{}), make(chan struct{})
	done := make(chan error)
	go func() { _, err := e.m.TryDefinition(e.ctx, pdu, nil); done <- err }()
	<-a.inside
	if _, err := e.m.WalkSNMP(e.ctx, pdu, "1.3.6.1", ""); ClassOf(err) != Busy {
		t.Errorf("a second one beside the first: %v", err)
	}
	if out := e.m.collectOne(e.ctx, pdu, "snmp", Status, nil, false, false); out == OutcomeOK || len(a.calls()) != 0 {
		t.Errorf("read by the schedule while it was asked: %s, %d", out, len(a.calls()))
	}
	close(a.goOn)
	if err := <-done; err != nil {
		t.Error(err)
	}
}

// Nothing is sent to a device whose address nobody confirmed, that has no credential, or that is not there.
func TestAPersonAsksOnlyWhatIsReached(t *testing.T) {
	e, a := newEnv(t), &asking{}
	e.m.SetSNMP(a)
	v2 := e.cred("pdus", "snmp_v2c", "", "none", vault.Secret{Secret: "the-community"})
	bare := e.device("bare", onSNMP)
	unsure := e.device("unsure", func(d *model.DeviceInput) { onSNMP(d); d.HostIP = ptr("192.0.2.11") })
	e.give(unsure, "snmp", v2)
	e.sql("UPDATE devices SET reach_unconfirmed = 1 WHERE id = ?", unsure)
	for id, want := range map[int64]string{bare: NotConfigured, unsure: ReachUnconfirmed} {
		if _, err := e.m.WalkSNMP(e.ctx, id, "1.3.6.1", ""); ClassOf(err) != want {
			t.Errorf("device %d: %v, want %s", id, err, want)
		}
	}
	if _, err := e.m.WalkSNMP(e.ctx, 9999, "1.3.6.1", ""); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a device that is not there: %v", err)
	}
	if len(a.asked) != 0 {
		t.Errorf("asked %+v", a.asked)
	}
	// A reader that cannot be asked by people says so.
	e.m.SetSNMP(&fakeSNMP{})
	if _, err := e.m.WalkSNMP(e.ctx, bare, "1.3.6.1", ""); ClassOf(err) != Unsupported {
		t.Errorf("%v", err)
	}
}

// A device read by a definition is given those that fit it, and the one it was picked for.
func TestAReadingHasTheDefinitions(t *testing.T) {
	e, f := snmpEnv(t)
	pdu := e.device("pdu-a", func(d *model.DeviceInput) { onSNMP(d); d.Kind = "pdu" })
	e.give(pdu, "snmp", e.cred("pdus", "snmp_v2c", "", "none", vault.Secret{Secret: "the-community"}))
	var id int64
	entries := []model.SNMPEntry{{Fact: "pdu.power_watts", OID: "1.3.6.1.4.1.32473.1.0"}}
	e.write(func(tx *sql.Tx) (err error) {
		id, err = e.s.CreateSNMPDefinition(e.ctx, tx, &model.SNMPDefinitionInput{Name: "Example PDU", Entries: entries, DeviceIDs: []int64{pdu}})
		return err
	})
	e.collect([]int64{pdu})
	if c := f.calls(); len(c) != 1 || c[0].Picked != id || len(c[0].Definitions) != 1 || c[0].Definitions[0].Entries[0].OID != entries[0].OID {
		t.Errorf("%+v", c)
	}
}
