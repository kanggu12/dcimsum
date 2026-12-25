package api

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"strings"

	"github.com/coder/websocket"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/gateway"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Gateways has the connections of the gateways; the hub of the gateway package is one.
type Gateways interface {
	// Serve talks to a program that connected as a gateway, whose token has a hash, until the connection ends. from is
	// the address it came from.
	Serve(ctx context.Context, id int64, hash, from string, conn net.Conn)
	// Drop ends the connections of a gateway: it was deleted, or has another token.
	Drop(id int64)
}

// GatewayToken is a token that was just made.
type GatewayToken struct {
	Token   string         `json:"token" doc:"The token, which is shown this once."`
	Gateway *model.Gateway `json:"gateway"`
}

// updateGateway changes a gateway, and with its name that of the access path which was made with it: the devices say that
// they go through the path, and what they said was a gateway that nobody finds. A path is taken for that one as long as it
// has the name of the gateway and begins at it and goes no further. Another that has the new name already keeps it.
func (s *Server) updateGateway(ctx context.Context, tx *sql.Tx, id, version int64, in *model.GatewayInput) error {
	before, err := s.store.GetGateway(ctx, store.Seen(tx), id)
	if err != nil {
		return err
	}
	if err := s.store.UpdateGateway(ctx, tx, id, version, in); err != nil {
		return err
	}
	after, err := s.store.GetGateway(ctx, store.Seen(tx), id)
	if err != nil || after.Name == before.Name {
		return err
	}
	paths, err := s.store.ListAccessPaths(ctx, store.Seen(tx))
	if err != nil {
		return err
	}
	var own *model.AccessPath
	taken := false
	for i := range paths {
		p := &paths[i]
		// Looked at first: a name that is written with other letters, large or small, is its own one still.
		if p.Name == before.Name && p.GatewayID != nil && *p.GatewayID == id && len(p.Hops) == 0 {
			own = p
		} else if strings.EqualFold(p.Name, after.Name) {
			taken = true
		}
	}
	if own == nil || taken {
		return nil
	}
	renamed := own.AccessPathInput
	renamed.Name = after.Name
	if err := s.store.UpdateAccessPath(ctx, tx, own.ID, own.Version, &renamed); err != nil {
		return err
	}
	now, err := s.store.GetAccessPath(ctx, store.Seen(tx), own.ID)
	if err != nil {
		return err
	}
	return s.audit(ctx, tx, &edit{Action: "update", Entity: "access_path", ID: own.ID, Summary: now.Name, Before: own, After: now})
}

// registerGateways declares the gateways: programs in other networks that connect to dcimsum, and through which it
// reaches the devices there.
func (s *Server) registerGateways(api huma.API) {
	const tag = "Access"
	ls := op("listGateways", http.MethodGet, "/gateways", viewer, "List the gateways with how they are", tag)
	ls.Description += " A gateway is dcimsum gateway running in another site or a management network. It connects outwards to this server, which then opens the connections to the devices there from it. Who is no operator everywhere gets the names and whether each is connected, and somebody of some places those that something they see is reached through."
	huma.Register(api, ls, func(ctx context.Context, _ *struct{}) (*List[model.Gateway], error) {
		v, err := s.store.ListGateways(ctx, s.store.Read())
		for i := range v {
			barely(ctx, &v[i])
		}
		return listOf(s, ctx, v, err)
	})
	(&resource[model.GatewayInput, model.Gateway]{
		entity: "gateway", noun: "Gateway", path: "/gateways", tag: tag,
		get: func(ctx context.Context, q store.Querier, id int64) (*model.Gateway, error) {
			v, err := s.store.GetGateway(ctx, q, id)
			if v != nil {
				barely(ctx, v)
			}
			return v, err
		},
		create: s.store.CreateGateway, update: s.updateGateway,
		name: func(v *model.Gateway) string { return v.Name }, version: func(v *model.Gateway) int64 { return v.Version },
		read: viewer, write: admin,
	}).register(s, api)

	del := op("deleteGateway", http.MethodDelete, "/gateways/{id}", admin, "Delete a gateway", tag)
	del.Description += " Its connection ends. One that something is reached through is not deleted, nor is one with an access path that goes on to other hosts. A path that begins at it and has neither goes with it."
	del.DefaultStatus = http.StatusNoContent
	huma.Register(api, del, func(ctx context.Context, in *DeleteInput) (*Empty, error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		went := false
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			before, err := s.store.GetGateway(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			paths, err := s.store.DeleteGateway(ctx, tx, in.ID, version)
			if err != nil {
				return nil, err
			}
			for _, p := range paths {
				if err := s.audit(ctx, tx, &edit{Action: "delete", Entity: "access_path", ID: p.ID, Summary: p.Name, Before: p.AccessPathInput}); err != nil {
					return nil, err
				}
			}
			went = len(paths) > 0
			return &edit{Action: "delete", Entity: "gateway", ID: in.ID, Summary: before.Name, Before: before.GatewayInput}, nil
		})
		if err == nil && went {
			s.events.Changed("access_path", 0)
		}
		if err == nil && s.gateways != nil {
			s.gateways.Drop(in.ID)
		}
		return nil, err
	})

	nt := op("createGatewayToken", http.MethodPost, "/gateways/{id}/token", admin, "Make the token that a gateway connects with", tag)
	nt.Description += " It is in the answer and is not shown again. The one before is good for nothing from then on, and what is connected with it is cut off."
	nt.DefaultStatus = http.StatusCreated
	huma.Register(api, nt, func(ctx context.Context, in *IDInput) (*struct{ Body *GatewayToken }, error) {
		text, prefix, hash := auth.NewGatewayToken()
		out := &GatewayToken{Token: text}
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			if err := s.store.SetGatewayToken(ctx, tx, in.ID, prefix, hash); err != nil {
				return nil, err
			}
			var err error
			if out.Gateway, err = s.store.GetGateway(ctx, store.Seen(tx), in.ID); err != nil {
				return nil, err
			}
			return &edit{Action: "token", Entity: "gateway", ID: in.ID, Summary: out.Gateway.Name}, nil
		})
		if err != nil {
			return nil, err
		}
		if s.gateways != nil {
			s.gateways.Drop(in.ID)
		}
		return &struct{ Body *GatewayToken }{out}, nil
	})

	link := op("linkGateway", http.MethodGet, "/gateway/link", public, "Connect as a gateway, over a WebSocket", tag)
	link.Description = "What dcimsum gateway does, with the gateway's token as a bearer token. The WebSocket carries an SSH connection, in which the server opens the connections to the devices."
	link.Responses = map[string]*huma.Response{"101": {Description: "The WebSocket"}}
	huma.Register(api, link, func(context.Context, *struct{}) (*huma.StreamResponse, error) {
		return &huma.StreamResponse{Body: s.serveGateway}, nil
	})
}

// barely leaves of a gateway its name and whether it is connected, for who is no operator everywhere: where it stands and
// what it reaches is for those who may set it up or use it.
func barely(ctx context.Context, g *model.Gateway) {
	p := principal(ctx)
	if p == nil || p.Everywhere(operator) && !p.Access.Narrow() {
		return
	}
	*g = model.Gateway{Meta: g.Meta, GatewayInput: model.GatewayInput{Name: g.Name}, HasToken: g.HasToken, Linked: g.Linked, LinkedAt: g.LinkedAt, SeenAt: g.SeenAt, LostAt: g.LostAt, Networks: model.Tags{}, Programs: model.GatewayPrograms{}, Addresses: model.GatewayAddresses{}, Devices: g.Devices}
}

// serveGateway lets a gateway in by its token and has the hub talk to it.
func (s *Server) serveGateway(hctx huma.Context) {
	r, w := humago.Unwrap(hctx)
	ctx := hctx.Context()
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		hctx.SetHeader("Upgrade", "websocket")
		writeProblem(s.api, hctx, problem(http.StatusUpgradeRequired, "", "This is a WebSocket, for dcimsum gateway."))
		return
	}
	if s.gateways == nil {
		writeProblem(s.api, hctx, problem(http.StatusServiceUnavailable, "not_running", "This server collects from no device, and so takes no gateway."))
		return
	}
	id, hash, err := s.gatewayOf(ctx, r.Header.Get("Authorization"))
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, auth.ErrBadToken) {
		s.refusals.add("(gateway)", request(ctx).IP, "bad_token")
		writeProblem(s.api, hctx, problem(http.StatusUnauthorized, "unauthorized", "This is not the token of a gateway, or it was replaced."))
		return
	}
	if err != nil {
		if p := new(Problem); errors.As(s.fail(ctx, err), &p) {
			writeProblem(s.api, hctx, p)
		}
		return
	}
	// The token is the proof of who it is: a page of another site has none to send.
	c, err := accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true, CompressionMode: websocket.CompressionDisabled, Subprotocols: []string{gateway.Protocol}})
	if err != nil {
		s.log.Debug("the connection of a gateway did not begin", "error", err)
		return
	}
	defer c.CloseNow()
	if c.Subprotocol() != gateway.Protocol {
		c.Close(websocket.StatusPolicyViolation, "this server speaks "+gateway.Protocol)
		return
	}
	s.gateways.Serve(ctx, id, hash, request(ctx).IP, websocket.NetConn(ctx, c, websocket.MessageBinary))
}

// gatewayOf is the gateway that a request's token is of, with the hash of that.
func (s *Server) gatewayOf(ctx context.Context, header string) (int64, string, error) {
	text, _ := strings.CutPrefix(header, "Bearer ")
	prefix, secret, err := auth.SplitGatewayToken(strings.TrimSpace(text))
	if err != nil {
		return 0, "", err
	}
	id, hash, err := s.store.GatewayByToken(ctx, s.store.Read(), prefix)
	if err != nil {
		return 0, "", err
	}
	if hash == "" || !auth.SameHash(hash, auth.HashToken(secret)) {
		return 0, "", store.ErrNotFound
	}
	return id, hash, nil
}
