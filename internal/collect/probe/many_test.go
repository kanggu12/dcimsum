package probe

import (
	"bytes"
	"fmt"
	"testing"
	"time"
)

// A device knows the run's nonce (it came on its stdin) and can print the whole 8 MiB as headers
// of sections with names of its own. Splitting that takes a moment, not minutes, and keeps no
// more sections than a probe could print.
func TestSplitManySections(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("@@dcimsum probe 0 abc@@\nversion=1\n")
	for i := 0; b.Len() < 8<<20; i++ {
		fmt.Fprintf(&b, "@@dcimsum s%d 0 abc@@\n", i)
	}
	done := make(chan *Output, 1)
	start := time.Now()
	go func() { done <- Split(b.Bytes(), "abc") }()
	select {
	case out := <-done:
		t.Logf("8 MiB of headers split in %s into %d sections", time.Since(start).Round(time.Millisecond), len(out.Sections))
		if len(out.Sections) > MaxSections {
			t.Fatalf("%d sections kept, more than %d", len(out.Sections), MaxSections)
		}
		if out.Complete {
			t.Fatal("an output with too many sections is complete")
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("Split of 8 MiB of headers still runs after %s", time.Since(start).Round(time.Millisecond))
	}
}

// With the run's nonce given, headers with another word are output, also before the first
// header with the right one: a login script cannot set the nonce by printing first.
func TestSplitTakesOnlyTheRunsNonce(t *testing.T) {
	raw := "@@dcimsum probe 0 forged@@\nroot=root\n@@dcimsum hostname 0 forged@@\nforged-host\n@@dcimsum end 0 forged@@\n" +
		"@@dcimsum probe 0 n1@@\nversion=1\n@@dcimsum hostname 0 n1@@\nreal-host\n@@dcimsum end 0 n1@@\n"
	out := Split([]byte(raw), "n1")
	if s, ok := out.Get("hostname"); !ok || string(s.Out) != "real-host" || !out.Complete {
		t.Fatalf("hostname %q, complete %v", s.Out, out.Complete)
	}
	// Without the nonce the first header decides, as for output kept from earlier runs.
	if s, _ := Split([]byte(raw), "").Get("hostname"); string(s.Out) != "forged-host" {
		t.Fatalf("without a nonce: %q", s.Out)
	}
}
