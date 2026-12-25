package site

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/gateway"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// replace gives the gateway another token, as the API does it.
func (f *front) replace(hash string) {
	f.t.Helper()
	if err := f.st.Write(f.t.Context(), func(tx *sql.Tx) error { return f.st.SetGatewayToken(f.t.Context(), tx, f.id, "other", hash) }); err != nil {
		f.t.Fatal(err)
	}
	f.mu.Lock()
	f.hash = hash
	f.mu.Unlock()
	f.hub.Drop(f.id)
}

// plans is a PDU that a gateway is told to go on with.
func plans(t *testing.T, f *front, n *notes) (asked func() int) {
	t.Helper()
	a, target := pdu(t, 7, nil)
	n.items = []collect.KeepItem{{Side: collect.Side{Device: 7, Source: collect.SourceSNMP}, EverySec: 1, SNMP: &target}}
	n.hub = f.hub
	f.hub.SetKeeper(n)
	return a.Asked
}

// A gateway whose token was replaced, or that was deleted, has no secret of a device any more and asks none, as soon as
// the server does not take it.
func TestTokenGoneSecretsGone(t *testing.T) {
	n := &notes{got: map[collect.Side][]collect.Kept{}}
	var asked func() int
	f := newFront(t, func(f *front) { asked = plans(t, f, n) })
	s := f.site(func(s *site) { s.keep.look = 20 * time.Millisecond })
	f.run(s)
	has := func() int { s.keep.mu.Lock(); defer s.keep.mu.Unlock(); return len(s.keep.items) }
	until(t, "it knows what to go on with", func() bool { return has() == 1 })
	f.replace("another")
	until(t, "it has let go of the secrets", func() bool { return has() == 0 })
	was := asked()
	time.Sleep(1500 * time.Millisecond)
	if now := asked(); now != was {
		t.Errorf("it asks on: %d questions and then %d", was, now)
	}
}

// Cut off for longer than what it reads is kept, it goes on no further.
func TestCutForADay(t *testing.T) {
	_, target := pdu(t, 7, nil)
	k := newKeeper(NewPolicy(nil), logAt(t, ""), storeLog(t))
	k.give(&collect.KeepPlan{Items: []collect.KeepItem{{Side: collect.Side{Device: 7, Source: collect.SourceSNMP}, EverySec: 60, SNMP: &target}}})
	k.linked(false)
	if n := len(k.due(time.Now().Add(23 * time.Hour))); n != 1 {
		t.Errorf("%d are due after 23 hours", n)
	}
	if n := len(k.due(time.Now().Add(store.KeptFor + time.Minute))); n != 0 || len(k.items) != 0 {
		t.Errorf("%d are due after a day, and it has %d", n, len(k.items))
	}
}

// Something on the way that answers with 401 by itself is not the server saying that the token is gone.
func TestAnotherRefusal(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, "<h1>Sign in to the hotel's network</h1>")
	}))
	defer ts.Close()
	s, err := newSite(Options{Servers: []string{ts.URL}, Insecure: true, Token: func() (string, error) { return "x", nil }, Log: storeLog(t)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.link(t.Context(), ts.URL); err == nil || err == errRefused || !strings.Contains(err.Error(), "401") {
		t.Errorf("%v", err)
	}
}

// Whoever waits with the greeting while the token is replaced is not let in with the one before.
func TestTokenReplacedWhileItGreets(t *testing.T) {
	n := &notes{got: map[collect.Side][]collect.Kept{}}
	f := newFront(t, func(f *front) { plans(t, f, n) })
	when, given := make(chan struct{}), make(chan string, 4)
	sc := f.speaker(when, greeting("late", gateway.State{}), idle, func(kind string, ch ssh.Channel) {
		b, _ := io.ReadAll(ch)
		if kind == gateway.Plan {
			given <- string(b)
		}
		ch.Close()
	})
	over := make(chan struct{})
	go func() { sc.Wait(); close(over) }()
	time.Sleep(200 * time.Millisecond)
	f.replace("another")
	// It need not even wait for the greeting.
	select {
	case <-over:
	case <-time.After(5 * time.Second):
		t.Error("the connection with the token before goes on")
	}
	close(when)
	select {
	case p := <-given:
		t.Errorf("it was given %.200s", p)
	case <-time.After(time.Second):
	}
	if f.linked() {
		t.Error("it is connected")
	}
}

// Readings are asked for at a gateway of this version alone, also when the one that they were to be made at ends just then
// and one of another version has its token.
func TestReadingAtTheSameVersionAlone(t *testing.T) {
	f := newFront(t, nil)
	one := f.speaker(nil, greeting("one", gateway.State{}), idle, deaf)
	until(t, "the first is there", f.linked)
	old := greeting("two", gateway.State{})
	old.Version = "of last year"
	asked := make(chan string, 10)
	f.speaker(nil, old, idle, func(kind string, ch ssh.Channel) {
		b, _ := io.ReadAll(ch)
		asked <- kind + " " + string(b)
		ch.Close()
	})
	until(t, "both are", func() bool { return f.state().Links == 2 })
	g := f.hub.Gateway(f.id, "Busan")
	one.Close()
	until(t, "the first is gone", func() bool { return f.state().Links == 1 })
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, err := g.Reader.ReadSNMP(ctx, collect.SNMPTarget{DeviceID: 1, Address: "10.0.0.4", Community: "the-community"})
	select {
	case s := <-asked:
		t.Errorf("asked of one of another version: %.150s", s)
	case <-time.After(300 * time.Millisecond):
	}
	if collect.ClassOf(err) != collect.GatewayOffline {
		t.Errorf("%v (%s)", err, collect.ClassOf(err))
	}
}

func storeLog(t *testing.T) *slog.Logger { return storetest.Log(t) }
