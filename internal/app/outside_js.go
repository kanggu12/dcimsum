package app

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/redfish"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/outbound"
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

// tools has no client that could reach them.
func tools(http.Handler, string, *slog.Logger) http.Handler { return http.NotFoundHandler() }
