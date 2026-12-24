package snmp

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/snmp/agent"
)

// slowCard is how long the pretend devices take over one answer here, as a management card with a weak
// processor does.
const slowCard = 20 * time.Millisecond

// reader reads a device again and again, as the schedule does, and tells what each reading asked and took.
type reader struct {
	t      *testing.T
	rd     *Reader
	a      *agent.Agent
	target collect.SNMPTarget
	now    time.Time
}

func readerOf(t *testing.T, kind string, a *agent.Agent) *reader {
	t.Helper()
	a.Community = "c"
	r := &reader{t: t, a: a, target: serve(t, a), now: clock}
	r.target.Kind, r.target.DeviceID = kind, 7
	r.rd = &Reader{now: func() time.Time { return r.now }}
	return r
}

func (r *reader) read(scope collect.Scope) (res *collect.Result, questions int, took time.Duration, err error) {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(r.t.Context(), time.Minute)
	defer cancel()
	r.target.Scope = scope
	before, start := r.a.Asked(), time.Now()
	res, err = r.rd.Read(ctx, r.target)
	return res, r.a.Asked() - before, time.Since(start), err
}

// A short reading is a few questions, whatever the maker, and says the same as the full one before it. The
// numbers are those of the table in docs/collection.md: run it with -v to see them.
func TestAShortReadingIsLight(t *testing.T) {
	for _, d := range makerDevices {
		t.Run(d.name, func(t *testing.T) {
			t.Parallel()
			r := readerOf(t, d.kind, &agent.Agent{Values: d.values(), Lag: slowCard})
			full, asked, took, err := r.read(collect.Full)
			if err != nil {
				t.Fatal(err)
			}
			short, few, quick, err := r.read(collect.Status)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%s: a full reading %d questions in %s, a short one %d in %s", d.name, asked, took.Round(10*time.Millisecond), few, quick.Round(10*time.Millisecond))
			if few > d.short || few*3 > asked {
				t.Errorf("a short reading asked %d questions, and %d are what it may; a full one %d", few, d.short, asked)
			}
			if asked > 70 {
				t.Errorf("a full reading asked %d questions", asked)
			}
			for k, v := range short.Facts {
				if a, b := asJSON(v), asJSON(full.Facts[k]); a != b && k != "uptime.seconds" {
					t.Errorf("%s: %s in a short reading, %s in a full one", k, a, b)
				}
			}
			for k := range full.Facts {
				if _, ok := short.Facts[k]; !ok && !strings.HasPrefix(k, "system.") && !strings.HasPrefix(k, "net.") && k != "snmp.firmware" {
					t.Errorf("%s is not in a short reading", k)
				}
			}
		})
	}
}

func asJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// What moves is read again by a short reading; what a person renamed comes with the next full one.
func TestAShortReadingSeesWhatMoved(t *testing.T) {
	v := agent.Geist("pdu", "1")
	r := readerOf(t, "pdu", &agent.Agent{Values: v})
	if _, _, _, err := r.read(collect.Full); err != nil {
		t.Fatal(err)
	}
	const g = "1.3.6.1.4.1.21239.5.2."
	v.Int(g+"3.6.1.12.3", 999).Int(g+"3.5.1.4.3", 2).Text(g+"3.5.1.3.3", "renamed").Text(g+"11.1.6.1", "Leak")
	res, _, _, err := r.read(collect.Status)
	if err != nil {
		t.Fatal(err)
	}
	has(t, at(t, res, "pdu.outlets", "3"), map[string]any{"power_watts": 999.0, "state": "off", "name": "cn03"})
	has(t, at(t, res, "env.sensors", "Under the floor"), map[string]any{"state": "wet", "status": "critical"})
	if res, _, _, err = r.read(collect.Full); err != nil {
		t.Fatal(err)
	}
	has(t, at(t, res, "pdu.outlets", "3"), map[string]any{"name": "renamed"})
}

// An alarm that was not there at the full reading is seen by the next short one: lists of alarms are read
// every time.
func TestAShortReadingSeesANewAlarm(t *testing.T) {
	v := agent.LiebertCooling("crac", "1", false)
	r := readerOf(t, "cooling", &agent.Agent{Values: v})
	if res, _, _, err := r.read(collect.Full); err != nil || len(res.Facts["cooling.alarms"].([]any)) != 1 {
		t.Fatalf("%v %v", err, res)
	}
	v.OID("1.3.6.1.4.1.476.1.42.3.2.3.1.2.9", "1.3.6.1.4.1.476.1.42.3.2.1.14")
	res, _, _, err := r.read(collect.Status)
	if err != nil {
		t.Fatal(err)
	}
	has(t, res.Facts, map[string]any{"cooling.leak": true})
	at(t, res, "cooling.alarms", "Water under floor")
}

// What is known of a device is forgotten when the device started again, as with other software, when the last
// full reading is more than a day old, and when it is asked at another address.
func TestAShortReadingAfterARestartFindsOutAnew(t *testing.T) {
	v := agent.Enlogic("pdu", "1")
	r := readerOf(t, "pdu", &agent.Agent{Values: v})
	if _, _, _, err := r.read(collect.Full); err != nil {
		t.Fatal(err)
	}
	_, few, _, _ := r.read(collect.Status)
	// The new software names the outlets by other rows.
	v.Ticks("1.3.6.1.2.1.1.3.0", 6000)
	res, many, _, err := r.read(collect.Status)
	if err != nil || many <= few*2 {
		t.Errorf("%d questions after a restart, %d before; %v", many, few, err)
	}
	if res.Facts["pdu.outlets"] == nil {
		t.Error("no outlets")
	}
	if _, again, _, _ := r.read(collect.Status); again > few {
		t.Errorf("%d questions once it is known again, and %d before", again, few)
	}
	r.now = clock.Add(26 * time.Hour)
	if _, many, _, _ := r.read(collect.Status); many <= few*2 {
		t.Errorf("%d questions with a full reading of yesterday", many)
	}
}

// A device that loses answers in a short reading is known as before for the next one: finding all of it out anew
// would ask it for the most when it has the least to spare. What a short reading has no use for is asked once.
func TestALostAnswerDoesNotBeginAnew(t *testing.T) {
	var silent atomic.Bool
	r := readerOf(t, "pdu", &agent.Agent{Values: agent.Geist("pdu", "1"), Fault: func(_ int, name string, _ int) agent.Fault {
		// It says how long it has been up and then nothing.
		if silent.Load() && !strings.HasPrefix(name, "1.3.6.1.2.1.1.") {
			return agent.Silent
		}
		return agent.Fine
	}})
	if _, _, _, err := r.read(collect.Full); err != nil {
		t.Fatal(err)
	}
	r.read(collect.Status)
	_, few, _, err := r.read(collect.Status)
	if err != nil {
		t.Fatal(err)
	}
	silent.Store(true)
	res, tried, took, err := r.read(collect.Status)
	if class(err) != collect.Timeout || res == nil || res.Facts["pdu.outlets"] != nil {
		t.Fatalf("%v %+v", err, res)
	}
	if tried > 4 {
		t.Errorf("%d packets to a device that lost the first, in %s", tried, took)
	}
	silent.Store(false)
	res, again, _, err := r.read(collect.Status)
	if err != nil || res.Facts["pdu.outlets"] == nil || again > few {
		t.Errorf("%d questions once it answers again, and %d before: %v", again, few, err)
	}
}

// Between two questions a device has as long a rest as its answer took, so it spends half of its time on
// dcimsum at most.
func TestADeviceHasARestBetweenQuestions(t *testing.T) {
	r := readerOf(t, "pdu", &agent.Agent{Values: agent.CyberPower("pdu", "1"), Lag: 30 * time.Millisecond})
	_, asked, took, err := r.read(collect.Full)
	if err != nil {
		t.Fatal(err)
	}
	if least := time.Duration(2*asked-1) * 30 * time.Millisecond; took < least {
		t.Errorf("%d questions in %s, want %s at least", asked, took, least)
	}
	// A switch is asked as fast as it answers.
	s := readerOf(t, "switch", &agent.Agent{Values: (&agent.Switch{Name: "sw", Serial: "1", Ports: 4, MAC: "02:10:01"}).Values(), Lag: 5 * time.Millisecond})
	if _, asked, took, err := s.read(collect.Status); err != nil || took > time.Duration(asked)*12*time.Millisecond {
		t.Errorf("a switch: %d questions in %s, %v", asked, took, err)
	}
}

// A device that loses answers gets no burst: the first question without one is asked once more after a
// while, the next only once, and after that the reading ends with what there is.
func TestASlowDeviceGetsNoBurst(t *testing.T) {
	var mu sync.Mutex
	var at []time.Time
	r := readerOf(t, "pdu", &agent.Agent{Values: agent.Geist("pdu", "1"), Fault: func(n int, name string, rows int) agent.Fault {
		if !strings.Contains(name, "21239.5.2.3") {
			return agent.Fine
		}
		mu.Lock()
		defer mu.Unlock()
		at = append(at, time.Now())
		return agent.Silent
	}})
	res, _, took, err := r.read(collect.Full)
	if class(err) != collect.Timeout || res == nil || !res.Partial {
		t.Fatalf("%v %+v", err, res)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(at) > 3 {
		t.Errorf("%d packets to a device that answers none of them", len(at))
	}
	for i := 1; i < len(at); i++ {
		if d := at[i].Sub(at[i-1]); d < time.Second {
			t.Errorf("packet %d came %s after the one before", i+1, d)
		}
	}
	t.Logf("%d packets in %s", len(at), took.Round(time.Millisecond))
}

// A device that cuts long answers short is asked for the rest, and says the same as one that does not.
func TestAShortReadingOfADeviceWithShortAnswers(t *testing.T) {
	whole := readerOf(t, "pdu", &agent.Agent{Values: agent.Sentry4("pdu", "1")})
	full, _, _, err := whole.read(collect.Full)
	if err != nil {
		t.Fatal(err)
	}
	r := readerOf(t, "pdu", &agent.Agent{Values: agent.Sentry4("pdu", "1"), Size: 360})
	if _, _, _, err := r.read(collect.Full); err != nil {
		t.Fatal(err)
	}
	short, asked, _, err := r.read(collect.Status)
	if err != nil {
		t.Fatal(err)
	}
	if a, b := asJSON(short.Facts["pdu.outlets"]), asJSON(full.Facts["pdu.outlets"]); a != b {
		t.Errorf("outlets %s, want %s", a, b)
	}
	if _, usual, _, _ := whole.read(collect.Status); asked <= usual {
		t.Errorf("%d questions, and %d of one whose answers are whole", asked, usual)
	}
}

// Two readings of one device at a time do not share what is known of it.
func TestTwoReadingsAtOnce(t *testing.T) {
	r := readerOf(t, "pdu", &agent.Agent{Values: agent.Panduit("pdu", "1")})
	if _, _, _, err := r.read(collect.Full); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			target := r.target
			target.Scope = collect.Status
			res, err := r.rd.Read(t.Context(), target)
			if err != nil || res.Facts["pdu.power_watts"] != 1350.0 {
				t.Errorf("%v %v", res, err)
			}
		}()
	}
	wg.Wait()
}
