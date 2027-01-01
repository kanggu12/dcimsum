package example

import (
	"context"
	"database/sql"
	"time"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// ages are how long ago each kind of fault began when the example is first loaded. All of them
// are found by the one read that loading does, and a list in which everything went wrong at the
// same second looks like no list of faults there is. What people hurry to mend is young, and what
// waits for a part or for an evening off is old.
var ages = map[string]time.Duration{
	health.NoSSH:          50 * time.Minute,
	health.NoBMC:          7 * time.Hour,
	health.PoweredOff:     19 * time.Hour,
	health.Drive:          3 * 24 * time.Hour,
	health.Array:          5 * time.Hour,
	health.RAIDController: 13 * 24 * time.Hour,
	health.PSU:            31 * time.Hour,
	health.GPULost:        9 * time.Hour,
	health.GPUECC:         2 * 24 * time.Hour,
	health.Sensor:         14 * time.Hour,
	health.Inlet:          4 * 24 * time.Hour,
	health.GPUTemp:        100 * time.Minute,
	health.Filesystem:     6 * 24 * time.Hour,
	health.Link:           2 * 24 * time.Hour,
	health.GPULink:        11 * 24 * time.Hour,
	health.Service:        27 * time.Hour,
	health.Certificate:    8 * 24 * time.Hour,
	health.Clock:          5 * 24 * time.Hour,
	health.ClusterNode:    50 * time.Minute,
}

// since is when a fault of a machine began: up to a third sooner or later than its kind says, each
// machine by its own measure.
func since(name, code string, now time.Time) model.Millis {
	age, ok := ages[code]
	if !ok {
		age = 12 * time.Hour
	}
	age = time.Duration(float64(age) * (0.67 + 0.66*unit(seedOf(name+code), ofClock, 4)))
	return model.Millis(now.Add(-age).UnixMilli())
}

// ended are faults that the machines of the example had and have no more: how long ago each
// began, and how long it lasted.
var ended = []struct {
	machine, code, subject, level, unit, detail string
	value                                       float64
	ago, lasted                                 time.Duration
}{
	{machine: "cn003", code: health.NoSSH, level: health.Warning, detail: "timeout", ago: 30 * time.Hour, lasted: 25 * time.Minute},
	{machine: "cn028", code: health.Filesystem, subject: "/var", level: health.Warning, unit: "percent", value: 91, ago: 9 * 24 * time.Hour, lasted: 40 * time.Hour},
	{machine: "cn031", code: health.Service, subject: "chronyd.service", level: health.Warning, detail: "NTP client/server", ago: 6 * 24 * time.Hour, lasted: 3 * time.Hour},
	{machine: "cn036", code: health.Drive, subject: "Disk 2", level: health.Critical, detail: "smart", ago: 12 * 24 * time.Hour, lasted: 52 * time.Hour},
	{machine: "gpu02", code: health.GPUTemp, subject: "GPU 4", level: health.Warning, unit: "celsius", value: 86, ago: 3 * 24 * time.Hour, lasted: 5 * time.Hour},
	{machine: "gpu04", code: health.PSU, subject: "PSU 2", level: health.Critical, ago: 8 * 24 * time.Hour, lasted: 29 * time.Hour},
	{machine: "st01", code: health.NoBMC, level: health.Warning, detail: "unreachable", ago: 4 * 24 * time.Hour, lasted: 8 * time.Hour},
	{machine: outageUPS, code: health.PowerOnBattery, level: health.Warning, unit: "seconds", value: 2400, ago: outageAgo, lasted: outageLasted},
	{machine: "leaf-a01", code: health.Link, subject: "Ethernet7", level: health.Warning, ago: 5 * 24 * time.Hour, lasted: 90 * time.Minute},
}

// date gives the faults that were just found the time each would have begun, and adds those that
// are over.
func date(ctx context.Context, st *store.Store, tx *sql.Tx, devices []model.Device, now time.Time) error {
	ids := map[string]int64{}
	for _, d := range devices {
		ids[d.Name] = d.ID
	}
	if err := st.DateIssues(ctx, tx, func(device, code string) model.Millis { return since(device, code, now) }); err != nil {
		return err
	}
	for _, e := range ended {
		id, ok := ids[e.machine]
		if !ok {
			continue
		}
		i := health.Issue{Code: e.code, Subject: e.subject, Level: e.level, Unit: e.unit, Detail: e.detail}
		if e.value != 0 {
			i.Value = &e.value
		}
		from := now.Add(-e.ago)
		if err := st.PastIssue(ctx, tx, id, i, model.Millis(from.UnixMilli()), model.Millis(from.Add(e.lasted).UnixMilli())); err != nil {
			return err
		}
	}
	if err := st.PastFaults(ctx, tx, PastYear(devices, now)); err != nil {
		return err
	}
	return missed(ctx, st, tx, ids, now)
}

// missed adds the reads that failed in those of the faults that are one: a device that did not answer
// was asked every few minutes all the same.
func missed(ctx context.Context, st *store.Store, tx *sql.Tx, ids map[string]int64, now time.Time) error {
	add := func(machine, code, class string, from, to time.Time) error {
		source := map[string]string{health.NoSSH: "ssh", health.NoBMC: "redfish"}[code]
		if source == "" || ids[machine] == 0 {
			return nil
		}
		for at := from; at.Before(to); at = at.Add(5 * time.Minute) {
			if err := st.PastRead(ctx, tx, ids[machine], source, class, model.Millis(at.UnixMilli())); err != nil {
				return err
			}
		}
		if to.Equal(now) {
			return nil
		}
		// It answers again: with a failed read as its last one, the next start of the server found the fault anew.
		return st.PastRead(ctx, tx, ids[machine], source, "", model.Millis(now.UnixMilli()))
	}
	for _, e := range ended {
		if err := add(e.machine, e.code, e.detail, now.Add(-e.ago), now.Add(-e.ago+e.lasted)); err != nil {
			return err
		}
	}
	return add(hung, health.NoSSH, "timeout", since(hung, health.NoSSH, now).Time(), now)
}
