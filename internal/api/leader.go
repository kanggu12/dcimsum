package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Peers are the other servers on the same database, and what this one has to do with them. An
// installation with its data in a file has none.
type Peers interface {
	// Forward answers a request with the leader's answer to it, and says whether it did: not where
	// this server is the leader. client is where the request came from.
	Forward(w http.ResponseWriter, r *http.Request, client string) bool
	// Leading marks what is done under a context as the leader's work, which stores nothing any more
	// once another server is the leader.
	Leading(ctx context.Context) context.Context
	// Client is where a request came from that another server passed on to this one.
	Client(r *http.Request) (string, bool)
	// Passed is whether a request says that another server sent it, which this one then answers alone.
	Passed(r *http.Request) bool
	// Servers are all of them, by name.
	Servers(ctx context.Context) ([]model.Server, error)
	// Reaches is whether this server can connect to another.
	Reaches(ctx context.Context, to model.Server) bool
	// Pass answers a request with what one server answers to it, and says whether it did: not where
	// that one cannot be reached. root is what stands before the request's path there.
	Pass(w http.ResponseWriter, r *http.Request, client string, to model.Server, root string) bool
	// Ask reads what one server answers to a GET of a path of the API, for whoever sent r.
	Ask(ctx context.Context, r *http.Request, client string, to model.Server, path string, into any) error
}

// leaderOperations are those that only the leader can do: what they need is in its memory (a console
// that is open, a job at work, who looks at a room), in its data folder (the backups), or is a way
// to a device, which one server at a time uses. Any other server passes them on. The rest is in the
// database, and each server does it by itself (TestLeaderOperations).
var leaderOperations = map[string]bool{
	"testAlertChannel": true, "tryAlertChannel": true, "resendAlert": true, "listAlertChoices": true, "openWorkTicket": true,
	"createBackup": true, "getStorage": true, "measureStorage": true, "compactStorage": true,
	"testCluster": true, "readCluster": true, "testSecretStore": true, "testCredential": true, "readSecretStore": true, "trySNMPDefinition": true, "walkSNMP": true,
	"listConsoles": true, "openConsole": true, "closeConsole": true, "streamConsole": true, "getSerialLog": true,
	"listKVM": true, "openKVM": true, "closeKVM": true, "streamKVM": true,
	"collect": true, "checkDeviceConnection": true, "startScan": true, "addFound": true,
	"getDevicePower": true, "orderPower": true, "putBackNodes": true,
	"tryNetBox": true, "previewNetBox": true, "runNetBox": true,
	"listPresence": true, "putPresence": true, "deletePresence": true,
	"setupFinish": true, "cancelJob": true,
	"linkGateway": true, "deleteGateway": true, "createGatewayToken": true,
}

// lead passes on what only the leader can do.
func (s *Server) lead(ctx huma.Context, next func(huma.Context)) {
	if s.cfg.Peers != nil && ctx.Operation().OperationID != "getHealth" {
		// What another server has just stored of the settings is told to this one in a moment, and who
		// stored it may ask here before.
		s.settings.Fresh(ctx.Context())
	}
	if s.cfg.Peers != nil && leaderOperations[ctx.Operation().OperationID] {
		r, w := humago.Unwrap(ctx)
		if s.cfg.Peers.Forward(w, r, request(ctx.Context()).IP) {
			return
		}
		// A server that was stopped for a while and goes on does not know yet that another leads: a
		// job that it stored then would wait for it for ever.
		ctx = huma.WithContext(ctx, s.cfg.Peers.Leading(ctx.Context()))
	}
	next(ctx)
}

// hold passes on what is asked of one backup to the server that has it. It comes after authorize: who
// may not ask for it makes no server ask another.
func (s *Server) hold(ctx huma.Context, next func(huma.Context)) {
	if s.cfg.Peers != nil && oneCopy[ctx.Operation().OperationID] && s.passToHolder(ctx) {
		return
	}
	next(ctx)
}

// oneCopy are the operations on one backup, which is in the data folder of one of the servers.
var oneCopy = map[string]bool{"getBackup": true, "deleteBackup": true}

// passToHolder passes a request about a backup on to the server that has it, and says whether it is
// answered: not when it is this one's to answer.
func (s *Server) passToHolder(ctx huma.Context) bool {
	r, w := humago.Unwrap(ctx)
	ri := request(ctx.Context())
	if ri.Passed {
		return false
	}
	all, err := s.cfg.Peers.Servers(ctx.Context())
	if err != nil {
		if p := new(Problem); errors.As(s.fail(ctx.Context(), err), &p) {
			rawProblem(w, p)
			return true
		}
		return false
	}
	name, server := ctx.Param("name"), ctx.Query("server")
	if server == "" {
		// Asked for by its name alone, it is the one here, or else that of the first who has it.
		if s.backups.Has(name) {
			return false
		}
		there, _ := s.everyBackup(ctx.Context(), r, all)
		for _, f := range there.Items {
			if f.Name == name {
				server = f.Server
				break
			}
		}
	}
	for _, v := range all {
		if calledIn(all, v) != server {
			continue
		}
		if v.Self {
			return false
		}
		if !v.Alive || !s.cfg.Peers.Pass(w, r, ri.IP, v, peersAPI) {
			p := problem(http.StatusServiceUnavailable, "server_away", "The backup is on the server "+v.Name+", which does not answer at "+v.Address+".")
			p.Server = &ProblemServer{Name: v.Name, Address: v.Address}
			rawProblem(w, p)
		}
		return true
	}
	// Of the same name there may be one here, which is not the one that was asked for.
	rawProblem(w, problem(http.StatusNotFound, "not_found", "No server "+server+" with this backup is at work."))
	return true
}

// rawProblem answers a request before the API library has it.
func rawProblem(w http.ResponseWriter, p *Problem) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}

// peersAPI is where the API is at a server.
const peersAPI = "/api/v1"

// NotPassedOn answers a request that could not be passed on to the leader. away is that one when it is
// at work and only this server cannot reach it, which trying again does not change.
func NotPassedOn(w http.ResponseWriter, detail string, away *model.Server) {
	p := problem(http.StatusServiceUnavailable, "leader_away", detail)
	if away != nil {
		p = problem(http.StatusServiceUnavailable, "leader_unreachable", detail)
		p.Server = &ProblemServer{Name: away.Name, Address: away.Address}
	} else {
		w.Header().Set("Retry-After", "5")
	}
	rawProblem(w, p)
}

// Heard is told of what happened on another server, before the pages are.
func (s *Server) Heard(e events.Event) {
	if e.Type == "resync" || e.Entity == "settings" {
		// An open console may be over with the settings as they are now.
		s.consoles.Recheck()
	}
}

func (s *Server) registerServers(api huma.API) {
	ls := op("listServers", http.MethodGet, "/servers", viewer, "The servers of this installation, and which of them leads", "System")
	ls.Description += " Several servers work on one database of a PostgreSQL, a MySQL or a MariaDB: each answers its pages and stores what they send, and the one that leads also collects from the devices, sends the alerts and makes the backups. One that is gone without a word stays in the list for an hour, with alive false. The list is empty for a server that has its data in a file."
	huma.Register(api, ls, func(ctx context.Context, _ *struct{}) (*List[model.Server], error) {
		if s.cfg.Peers == nil {
			return listOf(s, ctx, []model.Server{}, nil)
		}
		v, err := s.cfg.Peers.Servers(ctx)
		var asked sync.WaitGroup
		for i := range v {
			if !v[i].Self && v[i].Alive {
				asked.Go(func() { v[i].Unreachable = !s.cfg.Peers.Reaches(ctx, v[i]) })
			}
		}
		asked.Wait()
		return listOf(s, ctx, v, err)
	})
}
