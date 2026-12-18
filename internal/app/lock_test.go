package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/config"
)

// One holder has the data folder at a time: a second server is refused and told why, a command
// that takes it alone is kept out while a server runs, and each gets it once it is let go.
func TestDataFolderLock(t *testing.T) {
	wait := holdWait
	holdWait = 300 * time.Millisecond
	defer func() { holdWait = wait }()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	dir := t.TempDir()
	one, err := holdDataFolder(context.Background(), dir, log)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := holdDataFolder(context.Background(), dir, log); err == nil || !strings.Contains(err.Error(), "another dcimsum is using the data folder") {
		t.Fatalf("a second server beside the first: %v", err)
	}
	if _, err := LockDataFolder(dir); !errors.Is(err, ErrServerRunning) {
		t.Fatalf("taken alone beside a server: %v", err)
	}
	// A server that takes another's place waits for it to let go.
	holdWait = 10 * time.Second
	go func() {
		time.Sleep(300 * time.Millisecond)
		one()
	}()
	two, err := holdDataFolder(context.Background(), dir, log)
	if err != nil {
		t.Fatalf("after the first let go: %v", err)
	}
	two()
	alone, err := LockDataFolder(dir)
	if err != nil {
		t.Fatalf("taken alone with no server: %v", err)
	}
	holdWait = 300 * time.Millisecond
	if _, err := holdDataFolder(context.Background(), dir, log); err == nil {
		t.Fatal("a server started beside a command that has the folder alone")
	}
	alone()
}

// A server that cannot have its port ends without writing: the jobs of the data folder stay as
// they were.
func TestPortBeforeWriting(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	dir := filepath.Join(t.TempDir(), "data")
	var said strings.Builder
	log := slog.New(slog.NewTextHandler(&said, nil))
	err = Run(context.Background(), &config.Config{Data: dir, Listen: ln.Addr().String()}, log, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "listening on") {
		t.Fatalf("the port is taken: %v", err)
	}
	// The setup code is the first thing a new folder gets after the database and the key.
	if m, _ := filepath.Glob(filepath.Join(dir, "setup-code")); len(m) != 0 {
		t.Fatal("the folder was written to before the port was this server's")
	}
}

// A server told to stop while it waits for the data folder stops then, not when the wait is over.
func TestStopWhileWaiting(t *testing.T) {
	dir := t.TempDir()
	log := slog.New(slog.DiscardHandler)
	release, err := holdDataFolder(context.Background(), dir, log)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := Run(ctx, &config.Config{Data: dir, Listen: "127.0.0.1:0", NoCollect: true}, log, io.Discard); err != nil {
		t.Fatalf("being told to stop is no failure: %v", err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("it took %v to stop", took)
	}
}
