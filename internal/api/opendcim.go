package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/clusters"
	"github.com/kanggu12/dcimsum/internal/importer"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// opendcimReadLimit bounds one read of an openDCIM. It answers every list in one page, and the ports
// of each device in a request of their own: ten thousand devices are some twenty thousand requests,
// four at a time, which a few minutes see through. One still going after ten minutes is stuck.
const opendcimReadLimit = 10 * time.Minute

// OpenDCIMImportOptions is how to take in what a stored openDCIM has.
type OpenDCIMImportOptions struct {
	Mode          string `json:"mode,omitempty" enum:"create,update" default:"create" doc:"create adds what is new and leaves what exists alone; update also changes what exists to what openDCIM has."`
	DryRun        bool   `json:"dry_run,omitempty" doc:"Read openDCIM and work it all out, and store nothing: the answer says what would happen."`
	CreateMissing bool   `json:"create_missing,omitempty" doc:"Make the sites, rooms, racks and roles that things name but that neither openDCIM nor this installation has."`
	SkipProblems  bool   `json:"skip_problems,omitempty" doc:"Leave out the openDCIM objects that cannot be carried over, and take in the rest. Without it, any such object stops the import."`
}

// OpenDCIMImportInput is a stored openDCIM to take in. Without a body, it is taken in with the
// defaults.
type OpenDCIMImportInput struct {
	ID   int64 `path:"id" minimum:"1"`
	Body *OpenDCIMImportOptions
}

// OpenDCIMResult is what an openDCIM has and what the import did with it.
type OpenDCIMResult struct {
	Read map[string]int `json:"read" doc:"How many objects of each kind openDCIM has: data_centers, zones, rows, cabinets, templates, devices, power_panels, ports, power_ports, connections, power_connections."`
	// LeftOut and the problems of Result do not overlap: an openDCIM object that cannot be carried
	// over is in one of them, as skip_problems says.
	LeftOut []importer.Problem `json:"left_out" nullable:"false" doc:"With skip_problems, the openDCIM objects left out and why. Without it they are among result.problems, and stop the import."`
	Notes   []importer.Note    `json:"notes" nullable:"false" doc:"What was carried over with a change, such as a cabinet's units counted from the bottom, or what dcimsum keeps no record of, such as power panels."`
	Result  *importer.Result   `json:"result"`
}

// OpenDCIMTryInput is the settings of an openDCIM to try, stored or not.
type OpenDCIMTryInput struct {
	Body struct {
		model.OpenDCIMInput
		ID int64 `json:"id,omitempty" minimum:"0" doc:"The stored openDCIM these are the settings of: its key or password is used when none is sent, for the address, user and way of signing in it was given for."`
	}
}

// OpenDCIMTried is what a try found.
type OpenDCIMTried struct {
	Body struct {
		DataCenters int `json:"data_centers" doc:"How many data centers the user can see."`
	}
}

// registerOpenDCIMs declares the openDCIMs that things are taken in from.
func (s *Server) registerOpenDCIMs(api huma.API) {
	const tag = "Transfer"
	huma.Register(api, op("listOpenDCIMs", http.MethodGet, "/opendcims", admin, "List the openDCIMs that things are taken in from", tag),
		func(ctx context.Context, _ *struct{}) (*List[model.OpenDCIM], error) {
			v, err := s.store.ListOpenDCIMs(ctx, s.store.Read())
			return listOf(s, ctx, v, err)
		})
	(&resource[model.OpenDCIMInput, model.OpenDCIM]{
		entity: "opendcim", noun: "OpenDCIM", path: "/opendcims", tag: tag,
		get:     s.store.GetOpenDCIM,
		name:    func(v *model.OpenDCIM) string { return v.Name },
		version: func(v *model.OpenDCIM) int64 { return v.Version },
		read:    admin,
	}).register(s, api)

	cn := op("createOpenDCIM", http.MethodPost, "/opendcims", admin, "Store an openDCIM to take things in from, with its user's API key or password", tag)
	cn.DefaultStatus = http.StatusCreated
	cn.Description += " The key or password is sealed, and no answer has it again."
	huma.Register(api, cn, func(ctx context.Context, in *CreateInput[model.OpenDCIMInput]) (*One[model.OpenDCIM], error) {
		var out *model.OpenDCIM
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			if err := s.checkOpenDCIM(&in.Body.OpenDCIMFields); err != nil {
				return nil, err
			}
			id, err := s.store.CreateOpenDCIM(ctx, tx, &in.Body.OpenDCIMFields)
			if err != nil {
				return nil, err
			}
			if err := s.sealOpenDCIM(ctx, tx, id, &in.Body, nil); err != nil {
				return nil, err
			}
			if out, err = s.store.GetOpenDCIM(ctx, store.Seen(tx), id); err != nil {
				return nil, err
			}
			return &edit{Action: "create", Entity: "opendcim", ID: id, Summary: out.Name, After: out.OpenDCIMFields}, nil
		})
		if err != nil {
			return nil, err
		}
		return &One[model.OpenDCIM]{ETag: etag(out.Version), Body: out}, nil
	})

	un := op("updateOpenDCIM", http.MethodPut, "/opendcims/{id}", admin, "Change an openDCIM; its key or password changes only when it is sent", tag)
	un.Description += " The stored key or password goes only to the address, user and way of signing in it was given for: with another one it has to be sent again."
	huma.Register(api, un, func(ctx context.Context, in *WriteInput[model.OpenDCIMInput]) (*One[model.OpenDCIM], error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		var out *model.OpenDCIM
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			if err := s.checkOpenDCIM(&in.Body.OpenDCIMFields); err != nil {
				return nil, err
			}
			before, err := s.store.GetOpenDCIM(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			if err := s.store.UpdateOpenDCIM(ctx, tx, in.ID, version, &in.Body.OpenDCIMFields); err != nil {
				return nil, err
			}
			if err := s.sealOpenDCIM(ctx, tx, in.ID, &in.Body, before); err != nil {
				return nil, err
			}
			if out, err = s.store.GetOpenDCIM(ctx, store.Seen(tx), in.ID); err != nil {
				return nil, err
			}
			summary := out.Name
			if in.Body.Secret != nil {
				summary += " (key or password replaced)"
			}
			return &edit{Action: "update", Entity: "opendcim", ID: in.ID, Summary: summary, Before: before.OpenDCIMFields, After: out.OpenDCIMFields}, nil
		})
		if err != nil {
			return nil, err
		}
		return &One[model.OpenDCIM]{ETag: etag(out.Version), Body: out}, nil
	})

	dn := op("deleteOpenDCIM", http.MethodDelete, "/opendcims/{id}", admin, "Forget an openDCIM and its key or password; what came from it stays", tag)
	dn.DefaultStatus = http.StatusNoContent
	huma.Register(api, dn, func(ctx context.Context, in *DeleteInput) (*Empty, error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			before, err := s.store.GetOpenDCIM(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			if err := s.store.DeleteOpenDCIM(ctx, tx, in.ID, version); err != nil {
				return nil, err
			}
			return &edit{Action: "delete", Entity: "opendcim", ID: in.ID, Summary: before.Name, Before: before.OpenDCIMFields}, nil
		})
		return nil, err
	})

	tn := op("tryOpenDCIM", http.MethodPost, "/opendcims/try", admin, "Sign in to an openDCIM with the settings sent and read its list of data centers; nothing is stored", tag)
	tn.Description += " One request: it says whether the address, the way of signing in, the user and the key or password are right."
	huma.Register(api, tn, func(ctx context.Context, in *OpenDCIMTryInput) (*OpenDCIMTried, error) {
		o := &model.OpenDCIM{OpenDCIMFields: in.Body.OpenDCIMFields}
		if err := s.checkOpenDCIM(&o.OpenDCIMFields); err != nil {
			return nil, err
		}
		secret := trimmed(in.Body.Secret)
		if secret != nil && *secret == "" {
			return nil, secretMissing()
		}
		if secret == nil {
			if in.Body.ID == 0 {
				return nil, secretMissing()
			}
			stored, err := s.store.GetOpenDCIM(ctx, s.store.Read(), in.Body.ID)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			if !sameSignIn(&stored.OpenDCIMFields, &o.OpenDCIMFields) {
				return nil, secretAgain()
			}
			o.ID = stored.ID
		}
		src, err := s.opendcimSource(ctx, o, secret)
		if err != nil {
			return nil, err
		}
		n, err := importer.TryOpenDCIM(ctx, src)
		if err != nil {
			return nil, s.opendcimFailed(ctx, err, ctx)
		}
		out := &OpenDCIMTried{}
		out.Body.DataCenters = n
		return out, nil
	})

	im := op("importOpenDCIM", http.MethodPost, "/opendcims/{id}/import", admin, "Read a stored openDCIM and take in its data centers, cabinets, devices and connections", tag)
	im.Description += " With dry_run it is the preview: everything is worked out and nothing is stored." +
		" Things are matched by name. Every problem is listed at once, and with any problem nothing is stored, unless skip_problems leaves those objects out."
	huma.Register(api, im, func(ctx context.Context, in *OpenDCIMImportInput) (*struct{ Body OpenDCIMResult }, error) {
		body := OpenDCIMImportOptions{}
		if in.Body != nil {
			body = *in.Body
		}
		o, err := s.store.GetOpenDCIM(ctx, s.store.Read(), in.ID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		src, err := s.opendcimSource(ctx, o, nil)
		if err != nil {
			return nil, err
		}
		// The read has its own bound, under the request's: a person who gives up waiting ends it.
		rctx, cancel := context.WithTimeout(ctx, opendcimReadLimit)
		defer cancel()
		read, err := importer.ReadOpenDCIM(rctx, src)
		if err != nil {
			return nil, s.opendcimFailed(ctx, err, rctx)
		}
		out := OpenDCIMResult{Read: read.Counts, LeftOut: []importer.Problem{}, Notes: read.Notes}
		// Without skip_problems, what openDCIM has that cannot come over stops the import like any
		// other problem, and the rest is still worked out so that every problem shows at once.
		before := read.Problems
		if body.SkipProblems {
			out.LeftOut, before = read.Problems, nil
		}
		env := s.importEnv(ctx, "openDCIM "+o.Name)
		// When it is kept, the openDCIM notes when, in the same write.
		env.Finish = func(tx *sql.Tx) error { return s.store.OpenDCIMImported(ctx, tx, o.ID, model.Now()) }
		opts := importer.Options{Mode: body.Mode, DryRun: body.DryRun, CreateMissing: body.CreateMissing, Lenient: true}
		if out.Result, err = s.runImportWith(ctx, env, read.Document, opts, before); err != nil {
			return nil, err
		}
		out.Notes = append(out.Notes, out.Result.Unfit...)
		return &struct{ Body OpenDCIMResult }{Body: out}, nil
	})
}

func secretMissing() error {
	return fieldProblem("secret", "required", "The API key or password is missing.")
}

func secretAgain() error {
	return fieldProblem("secret", "required", "The API key or password has to be given again for another address, user, way of signing in, certificate or check of the certificate.")
}

// sameSignIn is whether a stored key or password may go with these settings: to the address, as the
// user and in the way it was given for, and under the TLS it was given for. With another certificate
// authority, or the check of the certificate turned off, a server that only takes the address's
// name on the network would be trusted with it.
func sameSignIn(stored, now *model.OpenDCIMFields) bool {
	return stored.URL == now.URL && stored.User == now.User && stored.Auth == now.Auth &&
		strings.TrimSpace(stored.CA) == strings.TrimSpace(now.CA) && stored.InsecureTLS == now.InsecureTLS
}

// checkOpenDCIM checks an address that was typed in, before anything is sent to it.
func (s *Server) checkOpenDCIM(in *model.OpenDCIMFields) error {
	address, err := importer.CheckOpenDCIMURL(in.URL, s.cfg.AllowThisHost)
	if err != nil {
		return fieldProblem("url", "invalid", opendcimText(err))
	}
	in.URL = address
	if err := clusters.CheckCA(in.CA); err != nil {
		return fieldProblem("ca", "invalid", errText(err))
	}
	return nil
}

// sealOpenDCIM stores the key or password sent for an openDCIM, whose other fields were stored
// already. before is the openDCIM as it was, nil for a new one. The secret goes only where it was
// meant for: an admin who was never told it could otherwise have it sent to a server of their own.
func (s *Server) sealOpenDCIM(ctx context.Context, tx *sql.Tx, id int64, in *model.OpenDCIMInput, before *model.OpenDCIM) error {
	secret := trimmed(in.Secret)
	if secret == nil {
		switch {
		case before == nil:
			return secretMissing()
		case !sameSignIn(&before.OpenDCIMFields, &in.OpenDCIMFields):
			return secretAgain()
		}
		return nil
	}
	if *secret == "" {
		return secretMissing()
	}
	kept, err := s.keepRef(ctx, tx, "secret", *secret)
	if err != nil {
		return err
	}
	sealed, err := s.vault.SealOpenDCIM(id, kept)
	if err != nil {
		return err
	}
	return s.store.SetOpenDCIMSecret(ctx, tx, id, sealed)
}

// opendcimSource is what the reader needs of an openDCIM: with secret nil, the stored one.
func (s *Server) opendcimSource(ctx context.Context, o *model.OpenDCIM, secret *string) (importer.OpenDCIMSource, error) {
	src := importer.OpenDCIMSource{URL: o.URL, Auth: o.Auth, User: o.User, CA: o.CA, InsecureTLS: o.InsecureTLS, Weights: o.Weights, ThisHost: s.cfg.AllowThisHost, Attributes: o.Attributes}
	fields, err := s.store.ListCustomFields(ctx, s.store.Read(), false)
	if err != nil {
		return src, s.fail(ctx, err)
	}
	src.Fields = fields
	real := func(kept string) (importer.OpenDCIMSource, error) {
		var err error
		if src.Secret, err = s.real(ctx, kept); err != nil {
			return src, fieldProblem("secret", "secret_store", "It could not be read from its secret store: "+err.Error()+".")
		}
		return src, nil
	}
	if secret != nil {
		kept, err := s.keepRef(ctx, s.store.Read(), "secret", *secret)
		if err != nil {
			return src, s.fail(ctx, err)
		}
		return real(kept)
	}
	sealed, err := s.store.OpenDCIMSecret(ctx, s.store.Read(), o.ID)
	if err != nil {
		return src, s.fail(ctx, err)
	}
	if len(sealed) == 0 {
		// Forgotten with the key that sealed it, or never given.
		return src, fieldProblem("secret", "required", "This openDCIM has no API key or password stored; give it again.")
	}
	kept, err := s.vault.OpenOpenDCIM(o.ID, sealed)
	if err != nil {
		return src, s.fail(ctx, err)
	}
	return real(kept)
}

// opendcimText is errText for the reader's messages, most of which begin with the name openDCIM:
// its first letter stays small, as the name is written so.
func opendcimText(err error) string {
	if msg := err.Error(); strings.HasPrefix(msg, "openDCIM") {
		return msg + "."
	}
	return errText(err)
}

// opendcimFailed answers a read that did not go through. A wrong address, sign-in or secret is the
// request's to fix; the message names nothing of the secret. bound is the context the read had.
func (s *Server) opendcimFailed(ctx context.Context, err error, bound context.Context) error {
	var oe *importer.OpenDCIMError
	switch {
	case errors.As(err, &oe):
		return fieldProblem(oe.Field, "invalid", opendcimText(oe))
	case errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil && bound.Err() != nil:
		return fieldProblem("url", "invalid", "Reading the openDCIM took longer than 10 minutes, so nothing was stored; check that it answers its API quickly.")
	}
	return s.fail(ctx, err)
}
