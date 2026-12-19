package api

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestKeptWorksOutOnceForAll(t *testing.T) {
	var k kept[int]
	var calls atomic.Int32
	release := make(chan struct{})
	slow := func(context.Context) (int, error) {
		calls.Add(1)
		<-release
		return 7, nil
	}
	// The first to ask goes away before the answer is there; the others still get it.
	gone, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() {
		_, err := k.get(gone, "all", time.Minute, slow)
		first <- err
	}()
	for calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Fatalf("the one who left got %v", err)
	}
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if v, err := k.get(context.Background(), "all", time.Minute, slow); v != 7 || err != nil {
				t.Errorf("got %d, %v", v, err)
			}
		})
	}
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()
	if n := calls.Load(); n != 1 {
		t.Fatalf("worked out %d times", n)
	}
	// Another question is another answer, and an old one is worked out again.
	if _, err := k.get(context.Background(), "room 3", time.Minute, slow); err != nil || calls.Load() != 2 {
		t.Fatalf("another key: %v after %d", err, calls.Load())
	}
	time.Sleep(5 * time.Millisecond)
	if _, err := k.get(context.Background(), "all", time.Millisecond, slow); err != nil || calls.Load() != 3 {
		t.Fatalf("an old answer: %v after %d", err, calls.Load())
	}
}

func TestKeptDoesNotKeepAFailure(t *testing.T) {
	var k kept[int]
	if _, err := k.get(context.Background(), "x", time.Minute, func(context.Context) (int, error) { return 0, errors.New("no") }); err == nil {
		t.Fatal("no error")
	}
	if v, err := k.get(context.Background(), "x", time.Minute, func(context.Context) (int, error) { return 1, nil }); v != 1 || err != nil {
		t.Fatalf("after a failure: %d, %v", v, err)
	}
}
