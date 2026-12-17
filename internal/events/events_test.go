package events

import (
	"testing"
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
