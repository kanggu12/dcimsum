package alerts

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/settings"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// bench is an engine over a database of its own whose clock the test turns.
type bench struct {
	t *testing.T
	*Engine
	st    *store.Store
	where string
	v     *vault.Vault
	mu    sync.Mutex
	clock time.Time
}

func newBench(t *testing.T) *bench {
	t.Helper()
	dir := t.TempDir()
	where := storetest.Where(t, filepath.Join(dir, "dcimsum.db"))
	st, err := store.Open(context.Background(), where)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	v, err := vault.Load(filepath.Join(dir, "secret.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	b := &bench{t: t, st: st, where: where, v: v, clock: time.Now()}
	b.restart()
	return b
}

// restart is the server stopped and started again: the database stays, the memory does not.
func (b *bench) restart() {
	sc, err := settings.NewCache(context.Background(), b.st)
	if err != nil {
		b.t.Fatal(err)
	}
	b.Engine = New(Options{Store: b.st, Vault: b.v, Settings: sc, Log: slog.New(slog.DiscardHandler), Sender: &Sender{ThisHost: true}, URL: "https://dcim.example"})
	b.now = func() time.Time { b.mu.Lock(); defer b.mu.Unlock(); return b.clock }
}

func (b *bench) write(fn func(tx *sql.Tx) error) {
	b.t.Helper()
	if err := b.st.Write(context.Background(), fn); err != nil {
		b.t.Fatal(err)
	}
}

// channel makes a webhook channel to an address.
func (b *bench) channel(name, address string) int64 {
	b.t.Helper()
	var id int64
	b.write(func(tx *sql.Tx) (err error) {
		ctx := context.Background()
		if id, err = b.st.CreateAlertChannel(ctx, tx, &model.AlertChannelFields{Name: name, Kind: "webhook", Enabled: true, TellEnded: true}, false); err != nil {
			return err
		}
		sealed, err := b.v.SealChannel(id, vault.ChannelSecret{Address: address})
		if err != nil {
			return err
		}
		return b.st.SetAlertSecret(ctx, tx, id, sealed, Hint(address), false)
	})
	return id
}

// devices makes n devices that are read over SSH.
func (b *bench) devices(n int) []int64 {
	b.t.Helper()
	ids := make([]int64, n)
	b.write(func(tx *sql.Tx) (err error) {
		for i := range ids {
			ip := fmt.Sprintf("192.0.2.%d", i+1)
			in := model.DeviceInput{Name: fmt.Sprintf("cn%03d", i+1), Kind: "server", Status: "active", HeightU: 1, Face: "front", FullDepth: true, Bays: 1, Bay: 1, PDUPhases: 1,
				SSHPort: 22, BMCProtocol: "auto", BMCTLS: "pin", CollectEnabled: true, Tags: model.Tags{}, HostIP: &ip}
			if ids[i], err = b.st.CreateDevice(context.Background(), tx, &in, false); err != nil {
				return err
			}
		}
		return nil
	})
	return ids
}

// read is a collection from a device that went well or did not.
func (b *bench) read(ok bool, ids ...int64) {
	b.t.Helper()
	b.write(func(tx *sql.Tx) error {
		for _, id := range ids {
			run, err := b.st.StartRun(context.Background(), tx, id, "ssh", "full", nil)
			if err != nil {
				return err
			}
			outcome, class, obs := "failed", "unreachable", (*store.Observation)(nil)
			if ok {
				outcome, class, obs = "ok", "", &store.Observation{Facts: map[string]any{"os.name": "Linux"}}
			}
			if err := b.st.FinishRun(context.Background(), tx, run, id, "ssh", obs, outcome, class, "", 10); err != nil {
				return err
			}
		}
		return nil
	})
}

// pass turns the clock on and does what the engine does on its own, a look at a time; over days
// it looks every few minutes, as ten thousand looks would take the test that many writes.
func (b *bench) pass(by time.Duration) {
	b.t.Helper()
	every := lookEvery
	if by > 2*time.Hour {
		every = 10 * time.Minute
	}
	for end := b.now().Add(by); ; {
		step := min(every, end.Sub(b.now()))
		b.mu.Lock()
		b.clock = b.clock.Add(step)
		b.mu.Unlock()
		if err := b.look(context.Background()); err != nil {
			b.t.Fatal(err)
		}
		if err := b.readDue(context.Background()); err != nil {
			b.t.Fatal(err)
		}
		if _, err := b.dispatch(context.Background()); err != nil {
			b.t.Fatal(err)
		}
		b.wg.Wait()
		if !b.now().Before(end) {
			return
		}
	}
}

type posted struct {
	ID      string `json:"id"`
	Event   string `json:"event"`
	Title   string `json:"title"`
	Opened  int    `json:"opened_count"`
	Ended   int    `json:"ended_count"`
	Faults  []any  `json:"opened"`
	Text    string `json:"text"`
	headers http.Header
}

func (r *receiver) posts(t *testing.T) []posted {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]posted, len(r.bodies))
	for i, b := range r.bodies {
		if err := json.Unmarshal([]byte(b), &out[i]); err != nil {
			t.Fatal(err)
		}
		out[i].headers = r.got[i]
	}
	return out
}

// A rack that loses its power is one message, though its devices are found to be gone over a few
// rounds of collection; one device alone is told sooner.
func TestARackIsOneMessage(t *testing.T) {
	r := newReceiver(t, nil)
	b := newBench(t)
	ids := b.devices(40)
	b.channel("ops", r.URL)
	b.read(true, ids...)
	b.read(false, ids[0])
	b.pass(20 * time.Second)
	if n := r.count(); n != 0 {
		t.Fatalf("%d messages at once", n)
	}
	b.pass(20 * time.Second)
	if p := r.posts(t); len(p) != 1 || p[0].Opened != 1 || !strings.HasPrefix(p[0].Title, "Warning: cn001 ") {
		t.Fatalf("%+v", p)
	}
	// The rest of the rack, over three minutes.
	b.pass(2 * time.Minute)
	b.read(false, ids[1:20]...)
	b.pass(time.Minute)
	b.read(false, ids[20:39]...)
	b.pass(time.Minute)
	b.read(false, ids[39])
	b.pass(50 * time.Second)
	if n := r.count(); n != 1 {
		t.Fatalf("%d messages while the rack is still going", n)
	}
	b.pass(time.Minute)
	if p := r.posts(t); len(p) != 2 || p[1].Opened != 39 || p[1].Title != "39 new issues" {
		t.Fatalf("%+v", p)
	}
	// All back at once, and nothing after that.
	b.read(true, ids...)
	b.pass(10 * time.Minute)
	if p := r.posts(t); len(p) != 3 || p[2].Opened != 0 || p[2].Ended != 40 {
		t.Fatalf("%+v", p)
	}
}

// Racks that are all overdue for their check at once are as many things gone wrong as devices
// would be, and wait as a wave does for what may come with them. A rack's fault has no device: all
// of them taken for one went out after the short wait of one device's fault.
func TestOverdueRacksAreAWave(t *testing.T) {
	r := newReceiver(t, nil)
	b := newBench(t)
	b.channel("ops", r.URL)
	ctx := context.Background()
	b.write(func(tx *sql.Tx) error {
		site, err := b.st.CreateSite(ctx, tx, &model.SiteInput{Name: "North"})
		if err != nil {
			return err
		}
		room, err := b.st.CreateRoom(ctx, tx, &model.RoomInput{SiteID: site, Name: "Hall A", WidthMM: 12000, DepthMM: 9000, TileMM: 600})
		if err != nil {
			return err
		}
		// As many racks as make a wave, none of them ever checked, each with a device in it (an empty
		// rack is never due).
		for i := range wave {
			in := model.RackInput{RoomID: room, Name: fmt.Sprintf("A%02d", i+1), XMM: int64(i) * 600, WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active", Tags: model.Tags{}}
			rack, err := b.st.CreateRack(ctx, tx, &in)
			if err != nil {
				return err
			}
			at := int64(1)
			dev := model.DeviceInput{Name: fmt.Sprintf("cn%02d", i+1), Kind: "server", Status: "active", RackID: &rack, PositionU: &at, HeightU: 1, Face: "front", Bays: 1, Bay: 1, PDUPhases: 1, SSHPort: 22, BMCProtocol: "auto", BMCTLS: "pin", Tags: model.Tags{}}
			if _, err := b.st.CreateDevice(ctx, tx, &dev, false); err != nil {
				return err
			}
		}
		_, err = b.st.RecheckOverdue(ctx, tx, 30)
		return err
	})
	// Past the wait of a few faults, and before the wave has been quiet for long enough.
	b.pass(40 * time.Second)
	if n := r.count(); n != 0 {
		t.Fatalf("%d messages while the wave may still grow", n)
	}
	b.pass(time.Minute)
	if p := r.posts(t); len(p) != 1 || p[0].Opened != wave {
		t.Fatalf("%+v", p)
	}
}

// So are rooms whose own faults come at once: a room's fault has neither a device nor a rack.
func TestRoomsAreAWave(t *testing.T) {
	e := &Engine{seen: map[int64]map[news]time.Time{}}
	now := time.Now()
	n := &store.AlertNews{}
	for i := range int64(wave) {
		n.Opened = append(n.Opened, model.Issue{ID: i + 1, RoomID: &[]int64{i + 1}[0], Level: "critical", Code: "x"})
	}
	e.ripe(1, n, time.Time{}, now)
	if e.ripe(1, n, time.Time{}, now.Add(40*time.Second)) {
		t.Fatal("the faults of several rooms went out while the wave may still grow")
	}
	for i := range n.Opened {
		n.Opened[i].RoomID = &[]int64{1}[0]
	}
	if !e.ripe(1, n, time.Time{}, now.Add(40*time.Second)) {
		t.Fatal("those of one room waited as a wave does")
	}
}

// A UPS that goes on its battery and runs low, and a leak under a cooling unit, are told as soon as
// they are read, and told over when the utility is back.
func TestPlantFaultsAreTold(t *testing.T) {
	r := newReceiver(t, nil)
	b := newBench(t)
	b.channel("ops", r.URL)
	ctx := context.Background()
	var ups, crah int64
	b.write(func(tx *sql.Tx) (err error) {
		for _, d := range []struct {
			name, kind, address string
			id                  *int64
		}{{"ups-a", "ups", "192.0.2.41", &ups}, {"crah-1", "cooling", "192.0.2.43", &crah}} {
			address := d.address
			in := model.DeviceInput{Name: d.name, Kind: d.kind, Status: "active", Face: "front", Bays: 1, Bay: 1, PDUPhases: 1, SSHPort: 22, BMCProtocol: "auto", BMCTLS: "pin",
				CollectEnabled: true, SNMPEnabled: true, SNMPAddress: &address, Tags: model.Tags{}}
			if *d.id, err = b.st.CreateDevice(ctx, tx, &in, false); err != nil {
				return err
			}
		}
		return nil
	})
	say := func(id int64, facts map[string]any) {
		t.Helper()
		b.write(func(tx *sql.Tx) error {
			run, err := b.st.StartRun(ctx, tx, id, "snmp", "status", nil)
			if err != nil {
				return err
			}
			return b.st.FinishRun(ctx, tx, run, id, "snmp", &store.Observation{Facts: facts}, "ok", "", "", 10)
		})
	}
	say(ups, map[string]any{"ups.on_battery": true, "ups.runtime_seconds": 1080.0, "ups.battery_status": "low", "ups.charge_pct": 18.0})
	say(crah, map[string]any{"cooling.leak": true, "cooling.alarms": []any{}})
	b.pass(time.Minute)
	p := r.posts(t)
	if len(p) != 1 || p[0].Opened != 3 {
		t.Fatalf("%+v", p)
	}
	for _, w := range []string{"crah-1 Leak detected", "ups-a UPS battery low, 18% charged", "ups-a UPS on battery, 18 min left"} {
		if !strings.Contains(p[0].Text, w) {
			t.Errorf("%q not in\n%s", w, p[0].Text)
		}
	}
	// The utility is back and the floor is dry.
	say(ups, map[string]any{"ups.on_battery": false, "ups.runtime_seconds": 3600.0, "ups.battery_status": "normal", "ups.charge_pct": 22.0})
	say(crah, map[string]any{"cooling.leak": false, "cooling.alarms": []any{}})
	b.pass(10 * time.Minute)
	if p := r.posts(t); len(p) != 2 || p[1].Ended != 3 {
		t.Fatalf("%+v", p)
	}
}

// A fault of the chain of power is told as any other: a server whose two cords are both in one PDU
// is said to have no second way, and when the second cord moves to another source it is resolved.
func TestPowerFaultsAreTold(t *testing.T) {
	r := newReceiver(t, nil)
	b := newBench(t)
	ids := b.devices(1)
	b.channel("ops", r.URL)
	ctx := context.Background()
	var pdus [2]int64
	var cable int64
	b.write(func(tx *sql.Tx) error {
		site, err := b.st.CreateSite(ctx, tx, &model.SiteInput{Name: "Main"})
		if err != nil {
			return err
		}
		room, err := b.st.CreateRoom(ctx, tx, &model.RoomInput{SiteID: site, Name: "Hall", WidthMM: 10000, DepthMM: 8000, TileMM: 600})
		if err != nil {
			return err
		}
		for i, side := range []string{"A", "B"} {
			src, err := b.st.CreatePowerSource(ctx, tx, &model.PowerSourceInput{Name: "UPS-" + side, Kind: "ups", Side: side})
			if err != nil {
				return err
			}
			panel, err := b.st.CreatePowerPanel(ctx, tx, &model.PowerPanelInput{RoomID: room, SourceID: &src, Name: "PP-" + side, Phases: 3})
			if err != nil {
				return err
			}
			circuit, err := b.st.CreatePowerCircuit(ctx, tx, &model.PowerCircuitInput{PanelID: panel, Name: side + "-1", Volts: 230, Amps: 16, Phases: 1})
			if err != nil {
				return err
			}
			in := model.DeviceInput{Name: "pdu-" + side, Kind: "pdu", Status: "active", Face: "front", Bays: 1, Bay: 1, PDUPhases: 1, SSHPort: 22, BMCProtocol: "auto", BMCTLS: "pin", Tags: model.Tags{}}
			if pdus[i], err = b.st.CreateDevice(ctx, tx, &in, false); err != nil {
				return err
			}
			if err := b.st.SetPDUCircuit(ctx, tx, pdus[i], &circuit); err != nil {
				return err
			}
		}
		for i, outlet := range []string{"1", "2"} {
			id, err := b.st.CreateCable(ctx, tx, &model.CableInput{Kind: "power", Status: "connected", A: model.CableEnd{DeviceID: ids[0], Port: fmt.Sprintf("psu%d", i+1)}, B: &model.CableEnd{DeviceID: pdus[0], Port: outlet}})
			if err != nil {
				return err
			}
			cable = id
		}
		_, err = b.st.RecheckPowerIn(ctx, tx)
		return err
	})
	b.pass(time.Minute)
	if p := r.posts(t); len(p) != 1 || p[0].Opened != 1 || !strings.HasPrefix(p[0].Title, "Warning: cn001 Power not redundant, pdu-A") {
		t.Fatalf("%+v", p)
	}
	// The second cord goes to the PDU of B.
	b.write(func(tx *sql.Tx) error {
		c, err := b.st.GetCable(ctx, tx, cable)
		if err != nil {
			return err
		}
		in := c.CableInput
		in.B = &model.CableEnd{DeviceID: pdus[1], Port: "1"}
		if err := b.st.UpdateCable(ctx, tx, cable, c.Version, &in); err != nil {
			return err
		}
		_, err = b.st.RecheckPowerIn(ctx, tx)
		return err
	})
	b.pass(10 * time.Minute)
	if p := r.posts(t); len(p) != 2 || p[1].Ended != 1 {
		t.Fatalf("%+v", p)
	}
}

// A fault that comes and goes before its message is sent is not told at all.
func TestOverBeforeItIsTold(t *testing.T) {
	r := newReceiver(t, nil)
	b := newBench(t)
	ids := b.devices(1)
	b.channel("ops", r.URL)
	b.read(false, ids...)
	b.pass(10 * time.Second)
	b.read(true, ids...)
	b.pass(10 * time.Minute)
	if n := r.count(); n != 0 {
		t.Fatalf("%d messages", n)
	}
}

// A receiver that is away gets the message later, with the same key at every try, and what came after it
// in one message once it has that. The server may stop and start in between.
func TestLaterWhenTheReceiverIsAway(t *testing.T) {
	var up sync.Map
	r := newReceiver(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		if _, ok := up.Load("up"); !ok {
			w.WriteHeader(http.StatusBadGateway)
		}
	})
	well := newReceiver(t, nil)
	b := newBench(t)
	ids := b.devices(2)
	away := b.channel("away", r.URL)
	b.channel("well", well.URL)
	b.read(false, ids[0])
	b.pass(40 * time.Second)
	tries := r.count()
	if tries != 1 || well.count() != 1 {
		t.Fatalf("%d tries, %d to the other", tries, well.count())
	}
	// Half an hour away: a handful of tries, further and further apart.
	b.restart()
	b.pass(15 * time.Minute)
	b.read(true, ids[0])
	b.pass(15 * time.Minute)
	if n := r.count(); n < 5 || n > 8 {
		t.Fatalf("%d tries in half an hour", n)
	}
	for _, p := range r.posts(t) {
		if p.headers.Get("Idempotency-Key") != r.posts(t)[0].ID || p.Opened != 1 {
			t.Fatalf("%+v", p)
		}
	}
	if c, _ := b.st.GetAlertChannel(context.Background(), b.st.Read(), away); c.Waiting != 1 || c.FailedAt == nil || c.LastError != "status" {
		t.Fatalf("%+v", c)
	}
	up.Store("up", true)
	before := r.count()
	b.pass(30 * time.Minute)
	p := r.posts(t)[before:]
	if len(p) != 2 || p[0].Opened != 1 || p[1].Ended != 1 || p[0].ID == p[1].ID {
		t.Fatalf("%+v", p)
	}
	if well.count() != 2 {
		t.Fatalf("%d to the other", well.count())
	}
}

// What a receiver refuses for good is not sent again, and a message is given up after a day. Such a channel is tried
// once an hour with what is wrong then, and gets that in one message when it works again: what is still there, and
// no word of the end of what it never heard of.
func TestGivingUp(t *testing.T) {
	var works sync.Map
	refuses := newReceiver(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		if _, ok := works.Load("yes"); !ok {
			w.WriteHeader(http.StatusNotFound)
		}
	})
	away := newReceiver(t, func(_ int, w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) })
	b := newBench(t)
	ids := b.devices(3)
	b.channel("refuses", refuses.URL)
	b.channel("away", away.URL)
	b.read(false, ids[0], ids[1])
	b.pass(time.Hour)
	if refuses.count() != 1 {
		t.Fatalf("asked %d times", refuses.count())
	}
	b.pass(24 * time.Hour)
	if n := refuses.count(); n < 18 || n > 25 {
		t.Fatalf("asked %d times in a day", n)
	}
	if n := away.count(); n > 25 {
		t.Fatalf("%d tries", n)
	}
	if sent, failed := b.Counts(); sent != 0 || failed < 18 {
		t.Errorf("%d sent, %d given up", sent, failed)
	}
	b.read(true, ids[1])
	b.read(false, ids[2])
	works.Store("yes", true)
	before := refuses.count()
	b.pass(3 * time.Hour)
	p := refuses.posts(t)[before:]
	if len(p) != 1 || p[0].Opened != 2 || p[0].Ended != 0 {
		t.Fatalf("%+v", p)
	}
	b.read(true, ids...)
	b.pass(10 * time.Minute)
	if p := refuses.posts(t)[before:]; len(p) != 2 || p[1].Ended != 2 {
		t.Fatalf("%+v", p)
	}
}

// A channel put right by hand is tried at once, and so is one whose test arrives.
func TestAFixedChannelIsToldAtOnce(t *testing.T) {
	refuses := newReceiver(t, func(_ int, w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })
	good := newReceiver(t, nil)
	b := newBench(t)
	ids := b.devices(1)
	id := b.channel("ops", refuses.URL)
	b.read(false, ids...)
	b.pass(5 * time.Minute)
	b.write(func(tx *sql.Tx) error {
		sealed, err := b.v.SealChannel(id, vault.ChannelSecret{Address: good.URL})
		if err != nil {
			return err
		}
		return b.st.SetAlertSecret(context.Background(), tx, id, sealed, "", false)
	})
	b.pass(5 * time.Minute)
	if good.count() != 0 {
		t.Fatal("tried before its hour, with nothing to say that it works")
	}
	if _, err := b.Test(context.Background(), id, "someone"); err != nil {
		t.Fatal(err)
	}
	b.pass(time.Minute)
	if p := good.posts(t); len(p) != 2 || p[1].Event != "issues" || p[1].Opened != 1 {
		t.Fatalf("%+v", p)
	}
}

// A sign that dcimsum works comes at its times, also when there is nothing to tell, and only the last one is in the
// log. One that is not taken is not sent again.
func TestAliveSigns(t *testing.T) {
	r := newReceiver(t, nil)
	b := newBench(t)
	id := b.channel("switch", r.URL)
	b.write(func(tx *sql.Tx) error { _, err := tx.Exec("UPDATE alert_channels SET alive_minutes = 15"); return err })
	b.pass(time.Hour + 20*time.Second)
	p := r.posts(t)
	if len(p) < 5 || len(p) > 6 || p[0].Event != "alive" || p[0].Title != "dcimsum is working" {
		t.Fatalf("%+v", p)
	}
	l, err := b.st.ListAlertSends(context.Background(), b.st.Read(), store.AlertFilter{ChannelID: id})
	if err != nil || len(l) != 1 || l[0].Kind != "alive" || l[0].State != "sent" {
		t.Fatalf("%+v %v", l, err)
	}
	seoul, _ := time.LoadLocation("Asia/Seoul")
	for _, c := range []struct {
		minutes   int64
		now, want string
	}{{15, "10:44:59", "10:30:00"}, {15, "10:45:00", "10:45:00"}, {60, "00:59:00", "00:00:00"}, {1440, "09:00:00", "09:00:00"}, {1440, "23:00:00", "09:00:00"}} {
		now, _ := time.ParseInLocation("2006-01-02 15:04:05", "2027-03-04 "+c.now, seoul)
		if got := aliveSince(c.minutes, now).Format("15:04:05"); got != c.want {
			t.Errorf("every %d minutes at %s: %s, want %s", c.minutes, c.now, got, c.want)
		}
	}
}

// Another server takes over while this one waits for the receiver's answer: the message is sent once, and what is
// found by the one and told by the other is told once.
func TestTakenOverWhileSending(t *testing.T) {
	if !storetest.Server() {
		t.Skip("several servers work on a database of a server")
	}
	ctx := context.Background()
	arrived, release := make(chan struct{}), make(chan struct{})
	r := newReceiver(t, func(n int, _ http.ResponseWriter, _ *http.Request) {
		if n == 1 {
			close(arrived)
			<-release
		}
	})
	b := newBench(t)
	ids := b.devices(2)
	b.channel("ops", r.URL)
	first, err := b.st.Join(ctx, model.Server{Name: "one", Address: "http://192.0.2.1:8740", Collects: true})
	if err != nil {
		t.Fatal(err)
	}
	defer first.Leave()
	st, err := store.Open(ctx, b.where)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	second, err := st.Join(ctx, model.Server{Name: "two", Address: "http://192.0.2.2:8740", Collects: true})
	if err != nil {
		t.Fatal(err)
	}
	defer second.Leave()
	term, _ := first.Term()
	if term == 0 {
		t.Fatal("the first does not lead")
	}
	old := store.Leading(ctx, term)
	b.read(false, ids[0])
	turn := func(by time.Duration) { b.mu.Lock(); b.clock = b.clock.Add(by); b.mu.Unlock() }
	// Past the time the fault was found at, which the test's own clock is behind of.
	turn(time.Minute)
	if err := b.look(old); err != nil {
		t.Fatal(err)
	}
	turn(settle)
	if err := b.look(old); err != nil {
		t.Fatal(err)
	}
	if _, err := b.dispatch(old); err != nil {
		t.Fatal(err)
	}
	select {
	case <-arrived:
	case <-time.After(20 * time.Second):
		t.Fatal("nothing was sent")
	}
	// The other one leads from here on, and looks at once.
	b.write(func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE leader SET term = term + 1, server = ?", second.ID())
		return err
	})
	next := &bench{t: t, st: st, v: b.v, clock: b.now()}
	next.restart()
	b.read(false, ids[1])
	next.pass(20 * time.Second)
	close(release)
	b.wg.Wait()
	if err := b.look(old); err == nil {
		t.Error("the one that leads no more went on telling")
	}
	next.pass(10 * time.Minute)
	p := r.posts(t)
	if len(p) != 2 || p[0].Opened != 1 || p[1].Opened != 1 || p[0].ID == p[1].ID {
		t.Fatalf("%+v", p)
	}
}

// A server that dies between sending a message and noting it sends it once more, with the same
// key, and only after its wait.
func TestDiedWhileSending(t *testing.T) {
	r := newReceiver(t, nil)
	b := newBench(t)
	ids := b.devices(1)
	b.channel("ops", r.URL)
	b.read(false, ids...)
	b.pass(30 * time.Second)
	b.mu.Lock()
	b.clock = b.clock.Add(lookEvery)
	b.mu.Unlock()
	if err := b.look(context.Background()); err != nil {
		t.Fatal(err)
	}
	// As far as deliver gets before the answer: noted as tried, sent, and the process is gone.
	l, err := b.st.WaitingAlerts(context.Background(), b.st.Read(), model.Millis(b.now().UnixMilli())+60_000)
	if err != nil || len(l) != 1 {
		t.Fatalf("%v %v", l, err)
	}
	b.write(func(tx *sql.Tx) error {
		now := model.Millis(b.now().UnixMilli())
		return b.st.TryAlert(context.Background(), tx, l[0].ID, now, now+model.Millis(gapAfter(1).Milliseconds()))
	})
	b.restart()
	b.pass(20 * time.Second)
	if n := r.count(); n != 0 {
		t.Fatalf("sent %d times at once", n)
	}
	b.pass(20 * time.Second)
	if p := r.posts(t); len(p) != 1 || p[0].ID != l[0].Key {
		t.Fatalf("%+v", p)
	}
}

// The loops themselves: started, woken by a message put in the queue, and stopped while one is
// on its way, which stays in the queue.
func TestStartAndStop(t *testing.T) {
	release := make(chan struct{})
	r := newReceiver(t, func(n int, _ http.ResponseWriter, _ *http.Request) {
		if n == 2 {
			<-release
		}
	})
	defer close(release)
	b := newBench(t)
	b.now = time.Now
	id := b.channel("ops", r.URL)
	b.Start(context.Background())
	put := func(key string) int64 {
		var n int64
		b.write(func(tx *sql.Tx) (err error) {
			content, _ := json.Marshal(b.message(context.Background(), "issues", model.Now()))
			n, err = b.st.QueueAlert(context.Background(), tx, &store.AlertMessage{Content: content, AlertSend: model.AlertSend{ChannelID: id, Kind: "issues", Key: key, Title: key}}, &store.AlertNews{})
			return
		})
		b.Wake()
		return n
	}
	wait := func(n int) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); r.count() < n; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%d of %d arrived", r.count(), n)
			}
		}
	}
	put("one")
	wait(1)
	two := put("two")
	wait(2)
	start := time.Now()
	b.Stop()
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("stopping took %v", took)
	}
	if m, err := b.st.GetAlertSend(context.Background(), b.st.Read(), two); err != nil || m.State != "waiting" || m.Attempts != 1 {
		t.Fatalf("%+v %v", m, err)
	}
}

// A test message goes past the queue, to a channel that is off too, and says how it went.
func TestTestMessage(t *testing.T) {
	r := newReceiver(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		if n == 2 {
			http.Error(w, "invalid_token", http.StatusForbidden)
		}
	})
	b := newBench(t)
	id := b.channel("ops", r.URL)
	for i, want := range []string{"sent", "failed"} {
		n, err := b.Test(context.Background(), id, "someone")
		if err != nil {
			t.Fatal(err)
		}
		m, err := b.st.GetAlertSend(context.Background(), b.st.Read(), n)
		if err != nil || m.State != want || m.Kind != "test" || m.By != "someone" || m.DoneAt == nil || *m.Status != []int64{200, 403}[i] {
			t.Fatalf("%+v %v", m, err)
		}
	}
	if p := r.posts(t); p[0].Event != "test" || p[0].Title != "Test alert" {
		t.Fatalf("%+v", p)
	}
	// A secret sealed with another key cannot be opened, and the log says that.
	b.write(func(tx *sql.Tx) error {
		return b.st.SetAlertSecret(context.Background(), tx, id, []byte("not sealed"), "", false)
	})
	n, err := b.Test(context.Background(), id, "")
	if m, _ := b.st.GetAlertSend(context.Background(), b.st.Read(), n); err != nil || m.Error != "secret" {
		t.Fatalf("%+v %v", m, err)
	}
}

// BenchmarkLook is one look at a site of 20,000 devices that all stopped answering, with three
// channels that were told: what the engine does every ten seconds of a long outage. How long the
// messages of the outage itself took to make is logged.
func BenchmarkLook(b *testing.B) {
	st, err := store.Open(context.Background(), storetest.Where(b, b.TempDir()+"/dcimsum.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer st.Close()
	sc, err := settings.NewCache(context.Background(), st)
	if err != nil {
		b.Fatal(err)
	}
	if err := st.Write(context.Background(), func(tx *sql.Tx) error {
		for _, q := range []string{
			"INSERT INTO devices (name, kind, created_at, updated_at) SELECT 'node-' || n, 'server', 1, 1" + storetest.Numbers(20000),
			`INSERT INTO issues (device_id, code, level, opened_at) SELECT id, 'ssh', 'warning', 1 FROM devices`,
			`INSERT INTO alert_channels (name, kind, created_at, updated_at) VALUES ('a', 'slack', 1, 1), ('b', 'teams', 1, 1), ('c', 'webhook', 1, 1)`,
			`INSERT INTO quiet_times (device_id, starts_at, ends_at, created_at, updated_at) SELECT id, 1, 4102444800000, 1, 1 FROM devices WHERE id <= 20`,
		} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	e := New(Options{Store: st, Settings: sc, Log: slog.New(slog.DiscardHandler), Sender: &Sender{}})
	now := time.Now()
	e.now = func() time.Time { return now }
	look := func() time.Duration {
		start := time.Now()
		if err := e.look(context.Background()); err != nil {
			b.Fatal(err)
		}
		return time.Since(start)
	}
	first := look()
	now = now.Add(waveGap)
	b.Logf("first look %v, making three messages of 19,980 faults %v", first, look())
	if l, err := st.ListAlertSends(context.Background(), st.Read(), store.AlertFilter{}); err != nil || len(l) != 3 || l[0].Opened != 19980 {
		b.Fatalf("%+v %v", l, err)
	}
	for b.Loop() {
		look()
	}
}
