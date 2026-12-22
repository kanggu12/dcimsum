package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/clusters"
	"github.com/kanggu12/dcimsum/internal/importer"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/netboxes"
	"github.com/kanggu12/dcimsum/internal/store"
)

// NetBoxRunReport is one run of a NetBox with what it did, thing by thing.
type NetBoxRunReport struct {
	model.NetBoxRun
	Report *netboxes.NetBoxReport `json:"report" doc:"null for a run that could not read the NetBox."`
}

// NetBoxPreview is what a run would do.
type NetBoxPreview struct{ Body *netboxes.NetBoxReport }

// registerNetBoxes declares the NetBoxes that are followed, and their runs.
func (s *Server) registerNetBoxes(api huma.API) {
	const tag = "Transfer"
	huma.Register(api, op("listNetBoxes", http.MethodGet, "/netboxes", admin, "List the NetBoxes that are followed with how the last run of each went", tag),
		func(ctx context.Context, _ *struct{}) (*List[model.NetBox], error) {
			v, err := s.store.ListNetBoxes(ctx, s.store.Read())
			for i := range v {
				v[i].Running = s.netboxRunning(ctx, v[i].ID)
			}
			return listOf(s, ctx, v, err)
		})
	(&resource[model.NetBoxInput, model.NetBox]{
		entity: "netbox", noun: "NetBox", path: "/netboxes", tag: tag,
		get:     s.netbox,
		name:    func(v *model.NetBox) string { return v.Name },
		version: func(v *model.NetBox) int64 { return v.Version },
		read:    admin,
	}).register(s, api)

	cn := op("createNetBox", http.MethodPost, "/netboxes", admin, "Follow a NetBox: read it again and again and take in what is new there", tag)
	cn.DefaultStatus = http.StatusCreated
	cn.Description += " With every_hours its first run begins within a few seconds."
	huma.Register(api, cn, func(ctx context.Context, in *CreateInput[model.NetBoxInput]) (*One[model.NetBox], error) {
		var out *model.NetBox
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			if err := s.checkNetBox(&in.Body.NetBoxFields); err != nil {
				return nil, err
			}
			id, err := s.store.CreateNetBox(ctx, tx, &in.Body.NetBoxFields)
			if err != nil {
				return nil, err
			}
			if err := s.sealNetBox(ctx, tx, id, &in.Body, nil); err != nil {
				return nil, err
			}
			if out, err = s.netbox(ctx, tx, id); err != nil {
				return nil, err
			}
			return &edit{Action: "create", Entity: "netbox", ID: id, Summary: out.Name, After: out.NetBoxFields}, nil
		})
		if err != nil {
			return nil, err
		}
		return &One[model.NetBox]{ETag: etag(out.Version), Body: out}, nil
	})

	un := op("updateNetBox", http.MethodPut, "/netboxes/{id}", admin, "Change how a NetBox is followed; its token changes only when it is sent", tag)
	un.Description += " The stored token goes only to the address it was given for: with another one it has to be sent again."
	huma.Register(api, un, func(ctx context.Context, in *WriteInput[model.NetBoxInput]) (*One[model.NetBox], error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		var out *model.NetBox
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			if err := s.checkNetBox(&in.Body.NetBoxFields); err != nil {
				return nil, err
			}
			before, err := s.netbox(ctx, tx, in.ID)
			if err != nil {
				return nil, err
			}
			if err := s.store.UpdateNetBox(ctx, tx, in.ID, version, &in.Body.NetBoxFields); err != nil {
				return nil, err
			}
			if err := s.sealNetBox(ctx, tx, in.ID, &in.Body, before); err != nil {
				return nil, err
			}
			if out, err = s.netbox(ctx, tx, in.ID); err != nil {
				return nil, err
			}
			summary := out.Name
			if in.Body.Token != nil {
				summary += " (token replaced)"
			}
			return &edit{Action: "update", Entity: "netbox", ID: in.ID, Summary: summary, Before: before.NetBoxFields, After: out.NetBoxFields}, nil
		})
		if err != nil {
			return nil, err
		}
		return &One[model.NetBox]{ETag: etag(out.Version), Body: out}, nil
	})

	dn := op("deleteNetBox", http.MethodDelete, "/netboxes/{id}", admin, "Stop following a NetBox; what came from it stays", tag)
	dn.DefaultStatus = http.StatusNoContent
	huma.Register(api, dn, func(ctx context.Context, in *DeleteInput) (*Empty, error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			before, err := s.netbox(ctx, tx, in.ID)
			if err != nil {
				return nil, err
			}
			if err := s.store.DeleteNetBox(ctx, tx, in.ID, version); err != nil {
				return nil, err
			}
			return &edit{Action: "delete", Entity: "netbox", ID: in.ID, Summary: before.Name, Before: before.NetBoxFields}, nil
		})
		return nil, err
	})

	type NetBoxTryInput struct {
		Body struct {
			model.NetBoxInput
			ID int64 `json:"id,omitempty" minimum:"0" doc:"The NetBox these are the settings of: what came from it counts, and its stored token is used when none is sent, for the address it was given for."`
		}
	}
	tn := op("tryNetBox", http.MethodPost, "/netboxes/preview", admin, "Read a NetBox with the settings sent and say what a run would do; nothing is stored", tag)
	huma.Register(api, tn, func(ctx context.Context, in *NetBoxTryInput) (*NetBoxPreview, error) {
		n := &model.NetBox{NetBoxFields: in.Body.NetBoxFields}
		if err := s.checkNetBox(&n.NetBoxFields); err != nil {
			return nil, err
		}
		token := trimmed(in.Body.Token)
		if in.Body.ID != 0 {
			stored, err := s.store.GetNetBox(ctx, s.store.Read(), in.Body.ID)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			n.ID, n.Moved = stored.ID, stored.Moved || stored.URL != n.URL && stored.RunAt != nil
			if token == nil && !sameNetBoxDoor(&stored.NetBoxFields, &n.NetBoxFields) {
				return nil, tokenAgain()
			}
		}
		if token == nil && n.ID == 0 || token != nil && *token == "" {
			return nil, fieldProblem("token", "required", "The token is missing.")
		}
		if token != nil {
			kept, err := s.keepRef(ctx, s.store.Read(), "token", *token)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			token = &kept
		}
		return s.previewNetBox(ctx, n, token)
	})
	pn := op("previewNetBox", http.MethodPost, "/netboxes/{id}/preview", admin, "Read a NetBox and say what its next run would do; nothing is stored", tag)
	huma.Register(api, pn, func(ctx context.Context, in *IDInput) (*NetBoxPreview, error) {
		n, err := s.netbox(ctx, s.store.Read(), in.ID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return s.previewNetBox(ctx, n, nil)
	})

	type NetBoxJob struct {
		Body struct {
			JobID int64 `json:"job_id"`
		}
	}
	rn := op("runNetBox", http.MethodPost, "/netboxes/{id}/run", admin, "Read a NetBox now and take in what is new there", tag)
	rn.DefaultStatus = http.StatusAccepted
	rn.Description += " The work is a job; what it did is in the NetBox's runs once it has ended."
	huma.Register(api, rn, func(ctx context.Context, in *IDInput) (*NetBoxJob, error) {
		if s.netboxes == nil {
			return nil, problem(http.StatusConflict, "not_running", "This server does not read NetBoxes.")
		}
		p, ri := principal(ctx), request(ctx)
		by := netboxes.By{UserID: &p.UserID, Actor: p.Actor(), RequestID: ri.ID, IP: ri.IP}
		if p.TokenID != 0 {
			by.TokenID = &p.TokenID
		}
		id, err := s.netboxes.Run(ctx, in.ID, by)
		if errors.Is(err, netboxes.ErrRunning) {
			return nil, problem(http.StatusConflict, "running", "A run of this NetBox is under way.")
		}
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		out := &NetBoxJob{}
		out.Body.JobID = id
		return out, nil
	})

	type RunsInput struct {
		ID     int64 `path:"id" minimum:"1"`
		Limit  int   `query:"limit" minimum:"1" maximum:"1000" default:"50"`
		Offset int   `query:"offset" minimum:"0"`
	}
	lr := op("listNetBoxRuns", http.MethodGet, "/netboxes/{id}/runs", admin, "List the runs of a NetBox, the newest first", tag)
	lr.Description += " The latest 200 are kept."
	huma.Register(api, lr, func(ctx context.Context, in *RunsInput) (*List[model.NetBoxRun], error) {
		if _, err := s.netbox(ctx, s.store.Read(), in.ID); err != nil {
			return nil, s.fail(ctx, err)
		}
		v, total, err := s.store.ListNetBoxRuns(ctx, s.store.Read(), in.ID, in.Limit, in.Offset)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &List[model.NetBoxRun]{Body: Page[model.NetBoxRun]{Items: v, Total: total}}, nil
	})
	gr := op("getNetBoxRun", http.MethodGet, "/netbox-runs/{id}", admin, "What one run of a NetBox did, thing by thing", tag)
	huma.Register(api, gr, func(ctx context.Context, in *IDInput) (*struct{ Body NetBoxRunReport }, error) {
		run, text, err := s.store.GetNetBoxRun(ctx, s.store.Read(), in.ID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		out := NetBoxRunReport{NetBoxRun: *run}
		if run.Outcome != model.NetBoxFailed {
			out.Report = &netboxes.NetBoxReport{}
			if err := json.Unmarshal(text, out.Report); err != nil {
				return nil, s.fail(ctx, err)
			}
		}
		return &struct{ Body NetBoxRunReport }{Body: out}, nil
	})
}

// netbox is a followed NetBox with whether it is being read now, which only the engine knows.
func (s *Server) netbox(ctx context.Context, q store.Querier, id int64) (*model.NetBox, error) {
	v, err := s.store.GetNetBox(ctx, q, id)
	if err != nil {
		return nil, err
	}
	v.Running = s.netboxRunning(ctx, id)
	return v, nil
}

// netboxRunning is whether a run of a NetBox is under way, on this server or on the one that leads.
func (s *Server) netboxRunning(ctx context.Context, id int64) bool {
	if s.netboxes != nil && s.netboxes.Running(id) {
		return true
	}
	if s.cfg.Peers == nil {
		return false
	}
	yes, err := s.store.JobAtWork(ctx, s.store.Read(), netboxes.JobKind, "netbox_id", id)
	return err == nil && yes
}

func trimmed(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimSpace(*s)
	return &v
}

func tokenAgain() error {
	return fieldProblem("token", "required", "The token has to be given again for another address, certificate or check of the certificate.")
}

// sameNetBoxDoor is whether a stored token may go with these settings: to the address and under the
// TLS it was given for, as with another certificate authority, or the check of the certificate
// turned off, a server that only takes the address's name on the network would be trusted with it.
func sameNetBoxDoor(stored, now *model.NetBoxFields) bool {
	return stored.URL == now.URL && strings.TrimSpace(stored.CA) == strings.TrimSpace(now.CA) && stored.InsecureTLS == now.InsecureTLS
}

// previewNetBox answers with what a run would do.
func (s *Server) previewNetBox(ctx context.Context, n *model.NetBox, token *string) (*NetBoxPreview, error) {
	if s.netboxes == nil {
		return nil, problem(http.StatusConflict, "not_running", "This server does not read NetBoxes.")
	}
	rep, err := s.netboxes.Preview(ctx, n, token)
	var ne *importer.NetBoxError
	if errors.As(err, &ne) {
		// A wrong address or token is the request's to fix; the message names neither the token nor
		// anything of it.
		return nil, fieldProblem(ne.Field, "invalid", errText(ne))
	}
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	return &NetBoxPreview{Body: rep}, nil
}

// checkNetBox checks an address that was typed in, before anything is sent to it.
func (s *Server) checkNetBox(in *model.NetBoxFields) error {
	address, err := importer.CheckNetBoxURL(in.URL, s.cfg.AllowThisHost)
	if err != nil {
		return fieldProblem("url", "invalid", errText(err))
	}
	in.URL = address
	if err := clusters.CheckCA(in.CA); err != nil {
		return fieldProblem("ca", "invalid", errText(err))
	}
	return nil
}

// sealNetBox stores the token sent for a NetBox, whose other fields were stored already. before is the
// NetBox as it was, nil for a new one. The token goes only to the address it was meant for: an admin
// who was never told it could otherwise have it sent to a server of their own.
func (s *Server) sealNetBox(ctx context.Context, tx *sql.Tx, id int64, in *model.NetBoxInput, before *model.NetBox) error {
	token := trimmed(in.Token)
	if token == nil {
		switch {
		case before == nil:
			return fieldProblem("token", "required", "The token is missing.")
		case !sameNetBoxDoor(&before.NetBoxFields, &in.NetBoxFields):
			return tokenAgain()
		}
		return nil
	}
	if *token == "" {
		return fieldProblem("token", "required", "The token is missing.")
	}
	kept, err := s.keepRef(ctx, tx, "token", *token)
	if err != nil {
		return err
	}
	sealed, err := s.vault.SealNetBox(id, kept)
	if err != nil {
		return err
	}
	return s.store.SetNetBoxSecret(ctx, tx, id, sealed)
}
