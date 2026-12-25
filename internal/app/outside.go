//go:build !js

package app

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/collect/sshx"
	"github.com/kanggu12/dcimsum/internal/discover"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/gateway"
	"github.com/kanggu12/dcimsum/internal/hw"
	"github.com/kanggu12/dcimsum/internal/mcp"
	"github.com/kanggu12/dcimsum/internal/snmp"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/version"
)

// What a server has for others on the network: how it reads machines, and how agents come in. In a browser there
// is no network to do either on (outside_js.go).

// bmcs reads BMCs, for the collection and for the look around a network.
type bmcs interface {
	collect.BMCReader
	discover.BMCs
}

// readers are what machines are read with over SSH, through their BMCs and over SNMP.
func readers(log *slog.Logger) (collect.SSHCollector, bmcs, collect.SNMPReader) {
	return sshx.New(), hw.NewReader(log), snmp.New()
}

// hub has the connections of the gateways.
type hub struct {
	*gateway.Hub
	done chan struct{}
}

// newHub makes what the gateways connect to, on the server that leads.
func newHub(st *store.Store, ev *events.Broker, log *slog.Logger) *hub {
	return &hub{gateway.NewHub(gateway.Options{Store: st, Log: log, Version: version.String(), Changed: func(id int64) { ev.Changed("gateway", id) }}), make(chan struct{})}
}

// start lets the gateways go on, while they are cut off, with what m would read, and has m take what they read then.
func (h *hub) start(ctx context.Context, st *store.Store, m *collect.Manager) {
	h.SetKeeper(m)
	st.HoldAlerts(h.FillingDevices)
	go func() {
		defer close(h.done)
		h.Run(ctx)
	}()
}

// stop waits until their connections have ended, which they do with the context they were started with.
func (h *hub) stop(until context.Context) {
	select {
	case <-h.done:
	case <-until.Done():
	}
}

// tools has the operations of the API as tools for an MCP client, made of requests to it.
func tools(api http.Handler, publicURL string, log *slog.Logger) http.Handler {
	return mcp.New(version.String(), log).Handler(api, publicURL)
}
