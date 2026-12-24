//go:build !js

package app

import (
	"log/slog"
	"net/http"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/collect/sshx"
	"github.com/kanggu12/dcimsum/internal/discover"
	"github.com/kanggu12/dcimsum/internal/hw"
	"github.com/kanggu12/dcimsum/internal/mcp"
	"github.com/kanggu12/dcimsum/internal/snmp"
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

// tools has the operations of the API as tools for an MCP client, made of requests to it.
func tools(api http.Handler, publicURL string, log *slog.Logger) http.Handler {
	return mcp.New(version.String(), log).Handler(api, publicURL)
}
