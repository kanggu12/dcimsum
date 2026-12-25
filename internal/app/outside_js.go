package app

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/hw/redfish"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/outbound"
	"github.com/kanggu12/dcimsum/internal/store"
)

// nowhere reads machines from inside a browser, which reaches none. Those of the example answer before anything is
// asked of it, so this is for a device that a visitor added.
type nowhere struct{}

func noMachine(ctx context.Context) error {
	return collect.Errorf(collect.Unreachable, "%s", outbound.NoWay(ctx))
}

func (nowhere) Collect(ctx context.Context, _ collect.SSHTarget, _ collect.HostKeys) (*collect.Result, error) {
	return nil, noMachine(ctx)
}

func (nowhere) Look(ctx context.Context, _ string, _ collect.Dialer) (*redfish.Service, error) {
	return nil, noMachine(ctx)
}

// overBMC and overSNMP are nowhere with the Read that each way in has.
type (
	overBMC  struct{ nowhere }
	overSNMP struct{}
)

func (overBMC) Read(ctx context.Context, _ collect.BMCTarget, _ collect.Scope) (string, *collect.Result, error) {
	return "", nil, noMachine(ctx)
}

func (overSNMP) Read(ctx context.Context, _ collect.SNMPTarget) (*collect.Result, error) {
	return nil, noMachine(ctx)
}

func (overSNMP) Knock(ctx context.Context, _ collect.SNMPTarget) error { return noMachine(ctx) }

func (overSNMP) TryDefinition(ctx context.Context, _ collect.SNMPTarget, _ []model.SNMPEntry) (*model.SNMPTryResult, error) {
	return nil, noMachine(ctx)
}

func (overSNMP) Walk(ctx context.Context, _ collect.SNMPTarget, _, _ string) (*model.SNMPWalk, error) {
	return nil, noMachine(ctx)
}

func readers(*slog.Logger) (collect.SSHCollector, overBMC, collect.SNMPReader) {
	return nowhere{}, overBMC{}, overSNMP{}
}

// hub is for the gateways, of which none connects to a browser.
type hub struct{}

func newHub(*store.Store, *events.Broker, *slog.Logger) *hub { return nil }

func (*hub) start(context.Context, *store.Store, *collect.Manager) {}
func (*hub) stop(context.Context)                                  {}

func (*hub) Serve(context.Context, int64, string, string, net.Conn) {}
func (*hub) Drop(int64)                                             {}

func (*hub) Gateway(id int64, name string) *collect.Gateway {
	return &collect.Gateway{ID: id, Name: name, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) { return nil, noMachine(ctx) }}
}
func (*hub) Linked(int64) (bool, time.Time, time.Duration) { return false, time.Time{}, 0 }
func (*hub) Since(int64) time.Time                         { return time.Time{} }
func (*hub) Filling(int64, collect.Side) bool              { return false }
func (*hub) Did(int64, collect.Side)                       {}

// tools has no client that could reach them.
func tools(http.Handler, string, *slog.Logger) http.Handler { return http.NotFoundHandler() }
