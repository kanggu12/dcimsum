package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/mcp"
	"github.com/kanggu12/dcimsum/internal/version"
)

// mcpCmd offers the server's operations as tools to an MCP client, over standard input and output.
// The client starts it and ends it by closing the input.
func mcpCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum mcp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	readOnly := fs.Bool("read-only", false, "only the tools that read, whatever the token may do")
	tools := fs.String("tools", "", "only the tools about some things, with commas between: "+strings.Join(mcp.PartNames(), ", "))
	server := fs.String("server", "", "the server's address, instead of the one signed in to")
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	parts, err := mcp.PartsOf(*tools)
	if err != nil {
		return err
	}
	c, err := clientFor(*server)
	if err != nil {
		return err
	}
	// Standard output is the client's alone, so whatever there is to say goes to standard error,
	// which a client keeps in its log.
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	api := &mcp.Remote{Base: c.base, Token: c.token, Agent: "dcimsum-mcp/" + version.String(), Client: c.http}
	// A token that does not work is said now: a client shows a program that ends with a message,
	// where every tool would otherwise fail one by one. A server that is away may come back, and a
	// client waits only some seconds for this program to start.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	me, err := api.Do(ctx, &mcp.Request{Method: http.MethodGet, Path: "/auth/me"})
	cancel()
	switch {
	case err != nil:
		log.Warn("the server could not be reached", "error", err)
	case me.Status == http.StatusUnauthorized:
		return errors.New("the server does not take the token: run dcimsum login URL, or set DCIMSUM_TOKEN")
	case me.Status != http.StatusOK:
		log.Warn("the server did not say whose the token is", "status", me.Status)
	}
	return mcp.New(version.String(), log).Serve(context.Background(), api, *readOnly, parts, stdin, stdout)
}
