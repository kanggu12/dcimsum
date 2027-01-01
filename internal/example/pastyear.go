package example

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// The year before the example: what was wrong with its machines and was mended, and the evenings that racks were worked on.
// So the numbers of reliability have months to go by, with one that was bad and one rack that is worse than the others.

// fault is a kind of fault of the year: how often there is one among a hundred, how long it lasts and how soon somebody
// says that they know of it, both for the one in the middle.
type fault struct {
	often         int
	code          string
	level, detail string
	// subject takes a number up to parts.
	subject     string
	parts       int
	lasts, seen time.Duration
	on          func(d *model.Device) bool
}

func serves(d *model.Device) bool    { return d.Kind == "server" }
func ofGPUs(d *model.Device) bool    { return serves(d) && strings.HasPrefix(d.Name, "gpu") }
func isMachine(d *model.Device) bool { return serves(d) && !strings.HasPrefix(d.Name, "bastion") }
func stores(d *model.Device) bool    { return d.Kind == "storage" }

var faults = []fault{
	{often: 30, code: health.NoSSH, level: health.Critical, detail: "timeout", lasts: 38 * time.Minute, seen: 6 * time.Minute, on: isMachine},
	{often: 12, code: health.NoSSH, level: health.Warning, detail: "timeout", lasts: 4 * time.Minute, on: isMachine},
	{often: 12, code: health.Drive, subject: "Disk %d", parts: 8, level: health.Critical, detail: "smart", lasts: 26 * time.Hour, seen: 25 * time.Minute, on: serves},
	{often: 8, code: health.Drive, subject: "Disk %d", parts: 24, level: health.Critical, detail: "smart", lasts: 20 * time.Hour, seen: 18 * time.Minute, on: stores},
	{often: 9, code: health.PSU, subject: "PSU %d", parts: 2, level: health.Critical, lasts: 22 * time.Hour, seen: 21 * time.Minute, on: serves},
	{often: 12, code: health.GPUTemp, subject: "GPU %d", parts: 8, level: health.Warning, lasts: 3 * time.Hour, seen: 40 * time.Minute, on: ofGPUs},
	{often: 7, code: health.NoSSH, level: health.Critical, detail: "timeout", lasts: 75 * time.Minute, seen: 9 * time.Minute, on: ofGPUs},
	{often: 10, code: health.Service, subject: "chronyd.service", level: health.Warning, detail: "NTP client/server", lasts: 2 * time.Hour, seen: 50 * time.Minute, on: serves},
}

const (
	// pastFaults is how many there were in the year, from firstFault days ago until lastFault.
	pastFaults = 190
	firstFault = 350
	lastFault  = 13
	// One machine has more of them than all others: the one whose board is replaced in the end.
	lemon = "cn044"
	// badDay is how many days ago a switch failed, and with it all that hangs on it was away.
	badDay    = 74
	badSwitch = "leaf-a04"
	badRack   = "A04"
)

// PastYear are the faults of the year before the example among its devices.
func PastYear(devices []model.Device, now time.Time) []store.PastFault {
	seed := seedOf("the year before")
	var out []store.PastFault
	// around is a time of about as long: from a third of it to three times it.
	around := func(of time.Duration, what, i int64) time.Duration {
		x := unit(seed, what, i)
		return time.Duration(float64(of) * (0.35 + 0.9*x + 1.9*x*x*x*x)).Round(time.Second)
	}
	add := func(d *model.Device, f *fault, from time.Time, lasted time.Duration, i int64) {
		if d.Status != "active" && d.Status != "failed" {
			return
		}
		v := store.PastFault{DeviceID: d.ID, Issue: health.Issue{Code: f.code, Level: f.level, Detail: f.detail}, Opened: model.Millis(from.UnixMilli()), Closed: model.Millis(from.Add(lasted).UnixMilli())}
		if f.parts > 0 {
			v.Subject = fmt.Sprintf(f.subject, 1+int(unit(seed, 7, i)*float64(f.parts)))
		} else {
			v.Subject = f.subject
		}
		// Nobody is asked about one in eight of them before it is over.
		if after := around(f.seen, 6, i); f.seen > 0 && after < lasted && unit(seed, 5, i) > 0.12 {
			v.Acked = model.Millis(from.Add(after).UnixMilli())
		}
		out = append(out, v)
	}
	for i := range int64(pastFaults) {
		pick := int(unit(seed, 1, i) * 100)
		f := &faults[0]
		for k := range faults {
			if pick -= faults[k].often; pick < 0 {
				f = &faults[k]
				break
			}
		}
		var can []*model.Device
		for k := range devices {
			if d := &devices[k]; f.on(d) {
				if can = append(can, d); d.Name == lemon && f.level == health.Critical {
					can = append(can, d, d, d, d, d, d)
				}
			}
		}
		if len(can) == 0 {
			continue
		}
		days := lastFault + unit(seed, 2, i)*(firstFault-lastFault)
		from := now.Add(-time.Duration(days * 24 * float64(time.Hour))).Truncate(time.Second)
		add(can[int(unit(seed, 3, i)*float64(len(can)))], f, from, around(f.lasts, 4, i), i)
	}
	// The day that the switch of a rack failed: first it, and what hangs on it two rounds of reads later.
	began := now.Add(-badDay * 24 * time.Hour).Truncate(time.Second)
	for k := range devices {
		switch d := &devices[k]; {
		case d.Name == badSwitch:
			add(d, &fault{code: health.NoSNMP, level: health.Critical, detail: "timeout", seen: 7 * time.Minute}, began, 168*time.Minute, 1000)
		case serves(d) && d.RackName == badRack:
			// They come back one after the other.
			add(d, &fault{code: health.NoSSH, level: health.Critical, detail: "timeout", seen: 9 * time.Minute}, began.Add(4*time.Minute), 166*time.Minute+time.Duration(k%7)*time.Minute, 1001+int64(k))
		}
	}
	slices.SortFunc(out, func(a, b store.PastFault) int { return int(a.Opened - b.Opened) })
	return out
}

// Serviced are the evenings that a machine was worked on in the year before: each rack has one every other month, and its
// machines are restarted in it.
func (w *World) Serviced(d *model.Device, now time.Time) (out [][2]time.Time) {
	if d.RackName == "" {
		return nil
	}
	n := int(seedOf(d.RackName) % 60)
	y, m, day := now.Date()
	for ago := 20 + n; ago < firstFault; ago += 61 {
		from := time.Date(y, m, day-ago, 20, 0, 0, 0, now.Location())
		out = append(out, [2]time.Time{from, from.Add(3 * time.Hour)})
	}
	return out
}
