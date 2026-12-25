package site

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/bound"
	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/gateway"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// speaker connects with the token of the gateway and says what a test has it say: hello once when is closed, how it is
// whenever it is asked, and what open does with each channel.
func (f *front) speaker(when <-chan struct{}, hello any, state func() gateway.State, open func(kind string, ch ssh.Channel)) ssh.Conn {
	f.t.Helper()
	return f.speakerFrom("", when, hello, state, open)
}

// speakerFrom is speaker from another address.
func (f *front) speakerFrom(from string, when <-chan struct{}, hello any, state func() gateway.State, open func(kind string, ch ssh.Channel)) ssh.Conn {
	f.t.Helper()
	c, _, err := websocket.Dial(f.t.Context(), "http://"+f.line.ln.Addr().String()+"/api/v1/gateway/link", &websocket.DialOptions{Subprotocols: []string{gateway.Protocol},
		HTTPHeader: http.Header{"Authorization": {"Bearer token of hash"}, "Test-From": {from}}})
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { c.CloseNow() })
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(key)
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(signer)
	sc, chans, reqs, err := ssh.NewServerConn(websocket.NetConn(context.Background(), c, websocket.MessageBinary), cfg)
	if err != nil {
		f.t.Fatal(err)
	}
	go func() {
		for r := range reqs {
			b, _ := json.Marshal(state())
			r.Reply(true, b)
		}
	}()
	go func() {
		for n := range chans {
			ch, reqs, err := n.Accept()
			if err != nil {
				continue
			}
			go ssh.DiscardRequests(reqs)
			go open(n.ChannelType(), ch)
		}
	}()
	b, _ := json.Marshal(hello)
	go func() {
		if when != nil {
			<-when
		}
		sc.SendRequest(gateway.Hello, true, b)
	}()
	return sc
}

// greeting is what a gateway of this version says, by the clock as it is.
func greeting(name string, state gateway.State) gateway.Greeting {
	return gateway.Greeting{Instance: name, Version: "test", Stream: "0123456789abcdef", Now: time.Now().UnixMilli(), State: state}
}

// idle has nothing to hand over, and deaf lets nobody have anything of it.
func idle() gateway.State           { return gateway.State{} }
func deaf(_ string, ch ssh.Channel) { ch.Close() }

// impostor connects with the token and answers every channel with some bytes, whatever was asked.
func (f *front) impostor(hello, answer []byte) (closed <-chan struct{}) {
	f.t.Helper()
	// Always something to hand over, by its own word.
	sc := f.speaker(nil, json.RawMessage(hello), func() gateway.State { return gateway.State{Waiting: 5, WaitingFrom: 1} }, func(_ string, ch ssh.Channel) {
		go io.Copy(io.Discard, ch)
		ch.Write(answer)
		ch.CloseWrite()
		time.Sleep(50 * time.Millisecond)
		ch.Close()
	})
	over := make(chan struct{})
	go func() { sc.Wait(); close(over) }()
	return over
}

// frames are what a gateway hands over: its head, and readings that are packed as they are kept.
func frames(t *testing.T, sides []gateway.KeptCount, list ...collect.Kept) []byte {
	t.Helper()
	var out bytes.Buffer
	head, _ := json.Marshal(gateway.KeptHead{Format: gateway.KeptFormat, Sides: sides})
	gateway.WriteFrame(&out, head)
	for _, k := range list {
		var body bytes.Buffer
		if err := gateway.PackKept(&body, &k); err != nil {
			t.Fatal(err)
		}
		out.Write(marked(k.N, k.Side, body.Bytes()))
	}
	return out.Bytes()
}

// marked is a reading with what comes before it.
func marked(n int64, side collect.Side, body []byte) []byte {
	var out bytes.Buffer
	mark, _ := json.Marshal(gateway.KeptMark{N: n, Side: side, At: time.Now().UnixMilli()})
	gateway.WriteFrame(&out, mark)
	gateway.WriteFrame(&out, body)
	return out.Bytes()
}

// handing hands some bytes over and nothing more, and has the channel stay open.
func handing(b []byte) func(kind string, ch ssh.Channel) {
	return func(kind string, ch ssh.Channel) {
		go io.Copy(io.Discard, ch)
		if kind == gateway.Kept {
			ch.Write(b)
		}
	}
}

// Whoever has the token may send anything. The server has none of it in its way: what is asked for fails, and it goes on.
func TestAnythingFromAGateway(t *testing.T) {
	frame := func(v any) []byte {
		var b bytes.Buffer
		j, _ := json.Marshal(v)
		gateway.WriteFrame(&b, j)
		return b.Bytes()
	}
	kept := func(k collect.Kept, count int) []byte {
		return frames(t, []gateway.KeptCount{{Side: k.Side, Count: count}}, k)
	}
	side := collect.Side{Device: 7, Source: collect.SourceSNMP}
	hello, _ := json.Marshal(gateway.Greeting{Instance: "x", Version: "test", Networks: []string{"\x1b[31m10.0.0.0/8"}, Now: 1 << 62})
	for name, answer := range map[string][]byte{
		"nothing": nil, "zeros": make([]byte, 5000), "ones": bytes.Repeat([]byte{0xff}, 5000), "text": []byte("SSH-2.0-OpenSSH"),
		"no readings":            frame(gateway.KeptHead{Format: gateway.KeptFormat}),
		"less than none":         frame(gateway.KeptHead{Format: gateway.KeptFormat, Sides: []gateway.KeptCount{{Side: side, Count: -1 << 30}}}),
		"more than there are":    kept(collect.Kept{Side: side, Run: "snmp"}, 1<<30),
		"an empty one":           kept(collect.Kept{Side: side}, 1),
		"one of another device":  frames(t, []gateway.KeptCount{{Side: side, Count: 1}}, collect.Kept{Side: collect.Side{Device: 8, Source: "ssh"}}),
		"a mark that is none":    append(frame(gateway.KeptHead{Format: gateway.KeptFormat, Sides: []gateway.KeptCount{{Side: side, Count: 1}}}), frame("x")...),
		"one of another version": frame(gateway.KeptHead{Format: 99}),
	} {
		t.Run(name, func(t *testing.T) {
			n := &notes{got: map[collect.Side][]collect.Kept{}}
			f := newFront(t, func(f *front) { n.hub = f.hub; f.hub.SetKeeper(n) })
			f.impostor(hello, answer)
			until(t, "it is connected", f.linked)
			g := f.hub.Gateway(f.id, "Busan")
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			if g.Reader == nil {
				t.Fatal("no readings are asked for")
			}
			if res, err := g.Reader.ReadSNMP(ctx, collect.SNMPTarget{Address: "10.0.0.4"}); err == nil {
				t.Errorf("a reading of nothing: %+v", res)
			}
			if list, err := g.Lookup(ctx, "bmc.example"); err == nil && len(list) > 0 {
				t.Errorf("a name is %v", list)
			}
			for _, network := range []string{"tcp", "udp"} {
				c, err := g.Dial(ctx, network, "10.0.0.4:22")
				if err != nil {
					continue
				}
				c.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
				read := make(chan struct{})
				go func(c net.Conn) { defer close(read); io.CopyN(io.Discard, c, 100) }(c)
				select {
				case <-read:
				case <-time.After(time.Second):
				}
				c.Close()
				<-read
			}
			time.Sleep(100 * time.Millisecond)
			// The devices are not held for ever by what never comes.
			until(t, "the devices can be read", func() bool { return !f.hub.Filling(f.id, side) })
			for _, n := range f.state().Networks {
				if n != "[31m10.0.0.0/8" {
					t.Errorf("shown as it came: %q", n)
				}
			}
		})
	}
	// One that does not say who it is, or something that is none, is no gateway.
	f := newFront(t, nil)
	select {
	case <-f.impostor([]byte(`"nonsense"`), nil):
	case <-time.After(5 * time.Second):
		t.Error("a greeting that is none is taken")
	}
	if f.linked() {
		t.Error("it is connected")
	}
}

// A gateway that said at first that it has readings, and has none when it is asked for them, keeps nobody from reading the
// devices behind it: they were too old by then, or had arrived over the connection before.
func TestNothingToHandOverAfterAll(t *testing.T) {
	n := &notes{got: map[collect.Side][]collect.Kept{}}
	f := newFront(t, func(f *front) { n.hub = f.hub; f.hub.SetKeeper(n) })
	f.speaker(nil, greeting("x", gateway.State{Waiting: 1}), idle, deaf)
	until(t, "it is connected", f.linked)
	until(t, "the devices can be read", func() bool { return !f.hub.Filling(f.id, collect.Side{Device: 7, Source: collect.SourceSNMP}) })
}

// The alerts of a device are held for as long as a gateway hands over readings of it. That is so of the devices behind the
// gateway alone, whatever it says, and has an end when nothing comes.
func TestWhoseAlertsAreHeld(t *testing.T) {
	n := &notes{got: map[collect.Side][]collect.Kept{}}
	var behind int64
	f := newFront(t, func(f *front) {
		n.hub = f.hub
		f.hub.SetKeeper(n)
		behind, _ = f.behind()
		f.hub.Patience(time.Second)
	})
	const others = 50_000
	sides := []gateway.KeptCount{{Side: collect.Side{Device: behind, Source: collect.SourceSSH}, Count: 1}}
	for i := range others {
		sides = append(sides, gateway.KeptCount{Side: collect.Side{Device: behind + 100 + int64(i), Source: collect.SourceSSH}, Count: 1})
	}
	f.speaker(nil, greeting("x", gateway.State{Waiting: 1}), func() gateway.State { return gateway.State{Waiting: 1} }, handing(frames(t, sides)))
	until(t, "it is connected", f.linked)
	until(t, "the readings of the device behind it are waited for", func() bool { return len(f.hub.FillingDevices()) > 0 })
	began := time.Now()
	held := f.hub.FillingDevices()
	if took := time.Since(began); len(held) != 1 || held[0] != behind || took > 100*time.Millisecond {
		t.Errorf("%d devices are held, looked at in %s", len(held), took)
	}
	if f.hub.Filling(f.id, sides[5].Side) {
		t.Error("a device that is not behind it is not read for its word")
	}
	until(t, "nothing is held for readings that do not come", func() bool { return len(f.hub.FillingDevices()) == 0 })
}

// behind makes a server and a PDU that are reached from the gateway.
func (f *front) behind() (server, pdu int64) {
	f.t.Helper()
	ctx := store.AsSystem(context.Background(), "test")
	host, at := "10.20.0.4", "10.20.0.5"
	in := model.DeviceInput{Name: "far-1", Kind: "server", Status: "active", HeightU: 1, Face: "front", FullDepth: true, Bays: 1, Bay: 1, PDUPhases: 1, Tags: model.Tags{}, HostIP: &host, SSHPort: 22,
		CollectEnabled: true, BMCProtocol: "none", BMCTLS: "pin"}
	if err := f.st.Write(ctx, func(tx *sql.Tx) (err error) {
		path, err := f.st.CreateAccessPath(ctx, tx, &model.AccessPathInput{Name: "by Busan", GatewayID: &f.id, Hops: []model.Hop{}})
		if err != nil {
			return err
		}
		in.AccessPathID = &path
		if server, err = f.st.CreateDevice(ctx, tx, &in, false); err != nil {
			return err
		}
		in.Name, in.Kind, in.HostIP, in.SNMPEnabled, in.SNMPAddress = "far-pdu", "pdu", nil, true, &at
		pdu, err = f.st.CreateDevice(ctx, tx, &in, false)
		return err
	}); err != nil {
		f.t.Fatal(err)
	}
	return server, pdu
}

// used is how much more memory is in use at the most while something is done.
func used(do func()) uint64 {
	var m runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m)
	was, top := m.HeapInuse, uint64(0)
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			top = max(top, m.HeapInuse)
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	}()
	do()
	close(stop)
	<-done
	return top - min(top, was)
}

// packed is a JSON text of many small values, which is next to nothing once it is packed.
func packed(before, value, after string, size int) []byte {
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	io.WriteString(w, before)
	part := bytes.Repeat([]byte(value), 1<<16)
	for n := 0; n < size; n += len(part) {
		w.Write(part)
	}
	io.WriteString(w, after)
	w.Close()
	return z.Bytes()
}

// What a gateway sends takes no more of the memory of the server than the largest device would, however small it is on the
// line and however many of them come at once.
func TestWhatAnAnswerMayTake(t *testing.T) {
	const most = 400 << 20
	// What is unpacked here keeps a small machine busy for seconds, which is no silence of the gateway's.
	patient := func(f *front) { f.hub.Quicken(time.Hour, time.Hour, 50*time.Millisecond) }
	for name, bomb := range map[string][]byte{
		"lists":   packed(`{"result":{"Facts":{"net.interfaces":[{}`, ",{}", `]}}}`, 60<<20),
		"members": packed(`{"result":{"Facts":{"net.interfaces":[{"a":1`, `,"a":1`, `}]}}}`, 20<<20),
		"text":    packed(`{"result":{"Facts":{"os.name":"`, "xxxxxxxx", `"}}}`, 60<<20),
	} {
		t.Run(name, func(t *testing.T) {
			f := newFront(t, patient)
			f.speaker(nil, greeting("x", gateway.State{}), idle, func(kind string, ch ssh.Channel) {
				go io.Copy(io.Discard, ch)
				if kind == gateway.Read {
					ch.Write(bomb)
					ch.CloseWrite()
				}
			})
			until(t, "it is connected", f.linked)
			g := f.hub.Gateway(f.id, "Busan")
			var all sync.WaitGroup
			took := used(func() {
				for i := range 12 {
					all.Go(func() {
						ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
						defer cancel()
						res, err := g.Reader.ReadSNMP(ctx, collect.SNMPTarget{DeviceID: int64(i + 1), Address: "10.0.0.4"})
						if name != "text" && collect.ClassOf(err) != collect.Protocol {
							t.Errorf("%+v, %v (%s)", res, err, collect.ClassOf(err))
						}
						if res != nil {
							res.Stored()
						}
					})
				}
				all.Wait()
			})
			if took > most {
				t.Errorf("12 answers of %d bytes took %d MiB of memory", len(bomb), took>>20)
			}
		})
	}
	t.Run("kept", func(t *testing.T) {
		// The first device there is, which is behind it.
		side := collect.Side{Device: 1, Source: collect.SourceSSH}
		out := bytes.NewBuffer(frames(t, []gateway.KeptCount{{Side: side, Count: 20}}))
		for range 20 {
			out.Write(marked(1, side, packed(`{"N":1,"Device":1,"Source":"ssh","Run":"ssh","Result":{"Facts":{"net.interfaces":[{}`, ",{}", `]}}}`, 30<<20)))
		}
		n := &notes{got: map[collect.Side][]collect.Kept{}}
		f := newFront(t, func(f *front) { patient(f); n.hub = f.hub; f.hub.SetKeeper(n) })
		if server, _ := f.behind(); server != 1 {
			t.Fatal(server)
		}
		took := used(func() {
			f.speaker(nil, greeting("x", gateway.State{Waiting: 20}), func() gateway.State { return gateway.State{Waiting: 20} }, handing(out.Bytes()))
			until(t, "it is connected", f.linked)
			time.Sleep(4 * time.Second)
		})
		if took > most {
			t.Errorf("20 kept readings of %d bytes in all took %d MiB of memory", out.Len(), took>>20)
		}
	})
	t.Run("packets", func(t *testing.T) {
		f := newFront(t, patient)
		f.speaker(nil, greeting("x", gateway.State{}), idle, func(kind string, ch ssh.Channel) {
			go io.Copy(io.Discard, ch)
			p := make([]byte, 3+65535)
			binary.BigEndian.PutUint16(p[1:], 65535)
			for {
				if _, err := ch.Write(p); err != nil {
					return
				}
			}
		})
		until(t, "it is connected", f.linked)
		g := f.hub.Gateway(f.id, "Busan")
		took := used(func() {
			for range 32 {
				c, err := g.Dial(t.Context(), "udp", "10.0.0.4:161")
				if err != nil {
					t.Fatal(err)
				}
				defer c.Close()
			}
			time.Sleep(3 * time.Second)
		})
		if took > most {
			t.Errorf("packets that nobody reads on 32 connections took %d MiB of memory", took>>20)
		}
	})
}

// One kept reading that cannot be read is left out, and those after it arrive.
func TestOneBadReadingOfMany(t *testing.T) {
	n := &notes{got: map[collect.Side][]collect.Kept{}}
	f := newFront(t, func(f *front) { n.hub = f.hub; f.hub.SetKeeper(n) })
	server, far := f.behind()
	_, target := pdu(t, far, nil)
	s := f.site(nil)
	// A reader that stumbles over what a device answers, for which one that is not there stands.
	real := s.keep.ssh
	s.keep.ssh = nil
	bad, good := collect.Side{Device: server, Source: collect.SourceSSH}, collect.Side{Device: far, Source: collect.SourceSNMP}
	s.keep.keep(t.Context(), &item{KeepItem: collect.KeepItem{Side: bad, SSH: &collect.SSHTarget{DeviceID: server}}})
	s.keep.ssh = real
	for range 3 {
		s.keep.keep(t.Context(), &item{KeepItem: collect.KeepItem{Side: good, SNMP: &target}})
	}
	// And one that is not readable at all, as after a fault of the disk.
	list, _ := s.kept.list()
	e := list[2]
	e.file.f, e.file.mem = nil, append(bytes.Clone(e.file.mem), 0)
	for i := range 40 {
		e.file.mem[e.off+int64(e.size)-1-int64(i)] ^= 0xff
	}
	f.run(s)
	until(t, "all are gone from the gateway", func() bool { return s.kept.state().Waiting == 0 })
	if got := n.of(good); len(got) != 2 {
		t.Errorf("%d of the two good ones arrived", len(got))
	}
	if got := n.of(bad); len(got) != 1 || got[0].Run != collect.SourceSSH || got[0].Class != collect.Internal {
		t.Errorf("the one that stumbled: %+v", got)
	}
}

// One device whose readings cannot be stored, for whatever reason, holds up those of no other.
func TestOneDeviceThatCannotBeStored(t *testing.T) {
	n := &notes{got: map[collect.Side][]collect.Kept{}}
	f := newFront(t, func(f *front) { n.hub = f.hub; f.hub.SetKeeper(n) })
	server, far := f.behind()
	n.never = server
	s := f.site(nil)
	for _, side := range []collect.Side{{Device: server, Source: collect.SourceSSH}, {Device: far, Source: collect.SourceSNMP}} {
		for range 30 {
			if err := s.kept.add(collect.Kept{Side: side, Run: side.Source, From: time.Now().UnixMilli(), Class: collect.Timeout}); err != nil {
				t.Fatal(err)
			}
		}
	}
	f.run(s)
	until(t, "those of the other are stored", func() bool { return len(n.of(collect.Side{Device: far, Source: collect.SourceSNMP})) == 30 })
	// The gateway hears of the last ones a moment after they are stored.
	until(t, "the gateway has let go of those and of no other", func() bool { return s.kept.state().Waiting <= 30 })
	time.Sleep(100 * time.Millisecond)
	if w := s.kept.state().Waiting; w != 30 {
		t.Errorf("%d are waiting, of 30 that could not be stored", w)
	}
}

// The time of a reading is that of the server, also when the clock of the gateway was put right in between.
func TestClockPutRight(t *testing.T) {
	for name, c := range map[string]struct{ then, now time.Duration }{
		"right": {0, 0}, "ahead all along": {5 * time.Hour, 5 * time.Hour}, "ahead, and put right": {5 * time.Hour, 0}, "behind, and put right": {-5 * time.Hour, 0},
	} {
		t.Run(name, func(t *testing.T) {
			n := &notes{got: map[collect.Side][]collect.Kept{}}
			f := newFront(t, func(f *front) { n.hub = f.hub; f.hub.SetKeeper(n) })
			s := f.site(nil)
			clock := c.then
			wall := func() time.Time { return time.Now().Add(clock).Round(0) }
			s.wall, s.kept.now = wall, wall
			_, far := f.behind()
			side := collect.Side{Device: far, Source: collect.SourceSNMP}
			made := time.Now()
			if err := s.kept.add(collect.Kept{Side: side, Run: "snmp", From: wall().UnixMilli(), TookMS: 1, Result: &collect.Result{Facts: map[string]any{"pdu.power_watts": 5}}}); err != nil {
				t.Fatal(err)
			}
			time.Sleep(300 * time.Millisecond)
			clock = c.now
			f.run(s)
			until(t, "it is handed over", func() bool { return len(n.of(side)) == 1 })
			if off := time.UnixMilli(n.of(side)[0].From).Sub(made).Abs(); off > 200*time.Millisecond {
				t.Errorf("stored as made %s from when it was", off)
			}
		})
	}
}

// The words that a gateway says of itself have no letters in them that nobody sees, or that a terminal takes for orders.
func TestWordsOfAGateway(t *testing.T) {
	f := newFront(t, nil)
	hello := greeting("x", gateway.State{})
	hello.Version, hello.Host, hello.Networks = "1.2\u009b31m", "a\u009b2J\u200bb\u200e\u061c\u2028c\U000e0041 \uc11c\ubc84", []string{"10.0.0.0/8\u0085"}
	f.speaker(nil, hello, idle, deaf)
	until(t, "it is written down", func() bool { return f.state().Linked })
	if s := f.state(); s.Program != "1.231m" || s.Host != "a2Jbc \uc11c\ubc84" || s.Networks[0] != "10.0.0.0/8" {
		t.Errorf("%+q %+q %+q", s.Program, s.Host, s.Networks)
	}
}

// Whoever has the token of a gateway besides it cannot keep it out by taking all the places there are, is on the page with
// where they are, and is told of when that is a place it never had.
func TestSomebodyElseHasTheToken(t *testing.T) {
	for name, from := range map[string]func(i int) string{
		"from one address":           func(int) string { return "198.51.100.7" },
		"from one network over IPv6": func(i int) string { return "2001:db8::" + strconv.Itoa(i) },
		"from many addresses":        func(i int) string { return "198.51.100." + strconv.Itoa(i) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFront(t, nil)
			first := f.speaker(nil, greeting("the gateway", gateway.State{}), idle, deaf)
			until(t, "it is there", func() bool { return f.state().Linked && len(f.state().Addresses) == 1 })
			first.Close()
			until(t, "it is not", func() bool { return !f.state().Linked })
			if at := f.state().NewFromAt; at != nil {
				t.Errorf("the first address there is is told as a new one: %v", at)
			}
			for i := range 12 {
				f.speakerFrom(from(i+1), nil, greeting("thief "+strconv.Itoa(i), gateway.State{}), idle, deaf)
				time.Sleep(20 * time.Millisecond)
			}
			until(t, "all places are taken", func() bool { return f.state().Links == 8 })
			s := f.state()
			if s.NewFromAt == nil || len(s.Programs) != 8 || s.Programs[0].Address != from(1) || s.Programs[0].Host != "" || len(s.Addresses) < 2 {
				t.Errorf("%+v", s)
			}
			sc := f.speaker(nil, greeting("the gateway", gateway.State{}), idle, deaf)
			over := make(chan struct{})
			go func() { sc.Wait(); close(over) }()
			until(t, "the gateway is among them", func() bool {
				return slices.ContainsFunc(f.state().Programs, func(p model.GatewayProgram) bool { return p.Address == "203.0.113.9" })
			})
			select {
			case <-over:
				t.Error("the gateway is kept out")
			case <-time.After(200 * time.Millisecond):
			}
			if n := f.state().Links; n != 8 {
				t.Errorf("%d programs", n)
			}
		})
	}
}

// hijacked is a server that a gateway connects to and that asks for what a test has it ask.
func hijacked(t *testing.T, s *site) *ssh.Client {
	t.Helper()
	got := make(chan *ssh.Client, 1)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{gateway.Protocol}})
		if err != nil {
			return
		}
		defer c.CloseNow()
		sc, chans, reqs, err := ssh.NewClientConn(websocket.NetConn(r.Context(), c, websocket.MessageBinary), "gateway", &ssh.ClientConfig{User: "x", HostKeyCallback: ssh.InsecureIgnoreHostKey()})
		if err != nil {
			return
		}
		hello := <-reqs
		hello.Reply(true, []byte(`{"gateway":"Busan","version":"test"}`))
		rest := make(chan *ssh.Request)
		go func() {
			for r := range reqs {
				r.Reply(true, nil)
			}
			close(rest)
		}()
		got <- ssh.NewClient(sc, chans, rest)
		sc.Wait()
	}))
	t.Cleanup(ts.Close)
	s.o.Servers, s.o.Token = []string{ts.URL}, func() (string, error) { return "x", nil }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); s.connect(ctx) }()
	t.Cleanup(func() { cancel(); <-done; s.keep.close(); s.kept.close() })
	select {
	case c := <-got:
		return c
	case <-time.After(15 * time.Second):
		t.Fatal("the gateway does not connect")
		return nil
	}
}

// A server in someone else's hands has a gateway hold no more than the largest place needs: one plan at a time and of a
// size, and so many connections.
func TestWhatTheServerMayAsk(t *testing.T) {
	s, err := newSite(Options{Servers: []string{"http://x"}, Insecure: true, Version: "test", Log: storetest.Log(t)})
	if err != nil {
		t.Fatal(err)
	}
	s.policy.lets = func(ip netip.Addr) bool { return ip.IsLoopback() }
	for kind := range s.rooms {
		s.rooms[kind] = make(chan struct{}, 4)
	}
	c := hijacked(t, s)
	// A plan without an end, and three of them at once.
	took := used(func() {
		var all sync.WaitGroup
		for range 3 {
			all.Go(func() {
				ch, reqs, err := c.OpenChannel(gateway.Plan, nil)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				defer ch.Close()
				io.WriteString(ch, `{"Items":[{}`)
				part := bytes.Repeat([]byte(`,{}`), 1<<18)
				for range 300 {
					if _, err := ch.Write(part); err != nil {
						return
					}
				}
				io.WriteString(ch, `]}`)
				ch.CloseWrite()
				if b, _ := io.ReadAll(ch); string(b) == gateway.Taken {
					t.Error("a plan of 80 million devices is taken")
				}
			})
		}
		all.Wait()
	})
	// The text of one, as it grows, what is made of it, and what the test itself has on its side of the line.
	t.Logf("%d MiB of memory", took>>20)
	if took > 5*gateway.MaxPlan {
		t.Errorf("plans without an end took %d MiB of memory", took>>20)
	}
	// Connections: those over the number are refused or wait, and are made once there is room.
	to := echo(t)
	host, port, _ := net.SplitHostPort(to)
	n, _ := strconv.Atoi(port)
	for kind, waits := range map[string]bool{gateway.TCP: false, gateway.UDP: true} {
		var open []ssh.Channel
		for range 4 {
			ch, reqs, err := c.OpenChannel(kind, gateway.OpenTo(host, uint16(n)))
			if err != nil {
				t.Fatal(kind, err)
			}
			go ssh.DiscardRequests(reqs)
			open = append(open, ch)
		}
		more := make(chan error, 1)
		go func() {
			ch, reqs, err := c.OpenChannel(kind, gateway.OpenTo(host, uint16(n)))
			if err == nil {
				go ssh.DiscardRequests(reqs)
				ch.Close()
			}
			more <- err
		}()
		select {
		case err := <-more:
			if waits || err == nil {
				t.Errorf("%s: one more than it takes: %v", kind, err)
			}
			continue
		case <-time.After(500 * time.Millisecond):
			if !waits {
				t.Errorf("%s: one more than it takes waits", kind)
			}
		}
		open[0].Close()
		if err := <-more; err != nil {
			t.Errorf("%s: with room again: %v", kind, err)
		}
		for _, ch := range open[1:] {
			ch.Close()
		}
	}
}

// What bounds a plan has room for the largest place there is: 5,000 servers behind one gateway, each read over SSH and its
// BMC over Redfish, both through a jump host and with keys of 4,096 bits.
func TestPlanOfTheLargestPlace(t *testing.T) {
	// So long is such a key as ssh-keygen writes it.
	key := make([]byte, 3400)
	rand.Read(key)
	auth := collect.Auth{Username: "dcimsum", Password: "a password of some length", PrivateKey: key}
	hops := []collect.Hop{{Address: "10.200.0.1", Port: 22, Auth: auth}}
	p := &collect.KeepPlan{Gateway: 3, TimeoutSec: 60}
	for i := range int64(5000) {
		at := netip.AddrFrom4([4]byte{10, 0, byte(i >> 8), byte(i)}).String()
		p.Items = append(p.Items,
			collect.KeepItem{Side: collect.Side{Device: i, Source: collect.SourceSSH}, EverySec: 3600,
				SSH: &collect.SSHTarget{DeviceID: i, Name: "gpu-node-0001", Address: at, Port: 22, Auth: auth, Sudo: "nopasswd", Hops: hops}},
			collect.KeepItem{Side: collect.Side{Device: i, Source: collect.SourceBMC}, EverySec: 900, Hops: hops,
				BMC: &collect.BMCTarget{DeviceID: i, Name: "gpu-node-0001", Address: at, TLS: "pin", Username: "dcimsum", Password: "a password"}})
		for _, kind := range []string{"ssh-ed25519", "ecdsa-sha2-nistp256", "ssh-rsa"} {
			p.Keys = append(p.Keys, collect.KnownKey{Via: "gateway#3>10.200.0.1:22", Address: at, Port: 22, KeyType: kind, Key: key[:279]})
		}
		p.Pins = append(p.Pins, collect.KnownPin{Via: "gateway#3>10.200.0.1:22", Address: at})
	}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	n := bound.Values(b, gateway.MaxPlanValues+1)
	t.Logf("%d MB and %d values", len(b)/1_000_000, n)
	if len(b) > gateway.MaxPlan*9/10 || n > gateway.MaxPlanValues/2 {
		t.Errorf("a plan of %d bytes and %d values", len(b), n)
	}
	var got collect.KeepPlan
	if err := asked(bytes.NewReader(b), gateway.MaxPlan, gateway.MaxPlanValues, &got); err != nil || len(got.Items) != len(p.Items) {
		t.Errorf("%d items, %v", len(got.Items), err)
	}
}
