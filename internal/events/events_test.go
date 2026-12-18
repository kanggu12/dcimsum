package events

import (
	"testing"
	"time"
)

func TestSlowListenerResyncs(t *testing.T) {
	b := New()
	fast, stopFast := b.Subscribe()
	defer stopFast()
	slow, stopSlow := b.Subscribe()
	defer stopSlow()
	// The fast listener reads as events come; the slow one reads nothing.
	for i := range queue + 10 {
		b.Changed("device", int64(i))
		<-fast
	}
	// The slow one is not stuck and has not stopped anyone: it holds a resync and the events
	// after it.
	first := <-slow
	if first.Type != "resync" {
		t.Fatalf("first event for a slow listener: %+v", first)
	}
}

// A few changed things are told one by one, many of them once.
func TestChangedAll(t *testing.T) {
	b := New()
	ch, stop := b.Subscribe()
	defer stop()
	b.ChangedAll("rack", []int64{4, 5})
	b.ChangedAll("device", make([]int64, many+1))
	b.ChangedAll("cable", nil)
	want := []Event{{Type: "changed", Entity: "rack", ID: 4}, {Type: "changed", Entity: "rack", ID: 5}, {Type: "changed", Entity: "device"}}
	for _, w := range want {
		if got := <-ch; got != w {
			t.Errorf("got %+v, want %+v", got, w)
		}
	}
	if len(ch) != 0 {
		t.Errorf("%d events more than wanted", len(ch))
	}
}

func TestCloseEndsListeners(t *testing.T) {
	b := New()
	ch, stop := b.Subscribe()
	b.Close()
	if _, ok := <-ch; ok {
		t.Fatal("a listener got an event after close")
	}
	// Stopping after the close does not close the channel twice.
	stop()
	late, stopLate := b.Subscribe()
	defer stopLate()
	if _, ok := <-late; ok {
		t.Fatal("a listener after close is open")
	}
}

// Listeners that read while they are behind hold up nobody. Emptying the queue of one waited for
// an event that the listener had just taken itself, with the broker locked: from then on nothing
// was told to anyone, and no change was answered, until the server was started again.
func TestListenerReadingWhileBehind(t *testing.T) {
	b := New()
	// Stopped only when all went well: with the broker locked, stopping waits for ever too.
	var stops []func()
	for range 4 {
		ch, stop := b.Subscribe()
		stops = append(stops, stop)
		go func() {
			for range ch {
				// A little slower than the events come, so that the queue keeps filling.
				for end := time.Now().Add(2 * time.Microsecond); time.Now().Before(end); {
				}
			}
		}()
	}
	done := make(chan struct{})
	go func() {
		for i := range 300_000 {
			b.Changed("rack", int64(i))
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("publishing waits for a listener")
	}
	for _, stop := range stops {
		stop()
	}
}
