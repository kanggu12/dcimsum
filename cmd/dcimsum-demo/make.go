//go:build !js

package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/kanggu12/dcimsum/internal/app"
)

// The database that the demo begins with, into the file that is named: what the first run does is done once here, and
// not in every visitor's browser, where it takes from some seconds to a minute.
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "dcimsum-demo:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) != 2 {
		return fmt.Errorf("give the file to write")
	}
	dir, err := os.MkdirTemp("", "dcimsum-demo")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	database, err := app.MakeDemo(context.Background(), dir, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})))
	if err != nil {
		return err
	}
	return os.WriteFile(os.Args[1], database, 0o644)
}
