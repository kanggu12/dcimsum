package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/importer"
)

// netboxReadLimit bounds one read of a NetBox. Ten thousand devices with their cables are a few
// dozen pages that NetBox serves in a minute or two; a read still going after ten minutes is
// stuck, and the person waiting should hear so.
const netboxReadLimit = 10 * time.Minute

// NetBoxInput is a NetBox to read and how to take in what it has.
type NetBoxInput struct {
	Body struct {
		URL string `json:"url" minLength:"1" maxLength:"2000" doc:"The NetBox's address, as its pages open: https://netbox.example.net."`
		// The token is used for this one read: it is not stored, and never written to the log or
		// the audit log.
		Token         string `json:"token" minLength:"1" maxLength:"1000" writeOnly:"true" doc:"A NetBox API token of a user who can read DCIM and IPAM. A v2 token (nbt_...) is sent as Bearer, an older one as Token. It is used for this read only and not stored."`
		CA            string `json:"ca,omitempty" maxLength:"200000" doc:"The certificate of the authority that signed the address's certificate, or that certificate itself, in PEM. Empty trusts the authorities this server's system trusts."`
		InsecureTLS   bool   `json:"insecure_tls,omitempty" doc:"Read a NetBox whose TLS certificate cannot be verified, such as a self-signed one."`
		Mode          string `json:"mode,omitempty" enum:"create,update" default:"create" doc:"create adds what is new and leaves what exists alone; update also changes what exists to what NetBox has."`
		DryRun        bool   `json:"dry_run,omitempty" doc:"Read NetBox and work it all out, and store nothing: the answer says what would happen."`
		CreateMissing bool   `json:"create_missing,omitempty" doc:"Make the sites, rooms, racks and roles that things name but that neither NetBox nor this installation has."`
		SkipProblems  bool   `json:"skip_problems,omitempty" doc:"Leave out the NetBox objects that cannot be carried over, and take in the rest. Without it, any such object stops the import."`
	}
}

// NetBoxResult is what a NetBox has and what the import did with it.
type NetBoxResult struct {
	Version string         `json:"netbox_version" doc:"The version NetBox reported."`
	Read    map[string]int `json:"read" doc:"How many objects of each kind NetBox has: sites, locations, racks, device_roles, device_types, devices, cables, prefixes, ip_addresses."`
	// LeftOut and the problems of Result do not overlap: a NetBox object that cannot be carried
	// over is in one of them, as skip_problems says.
	LeftOut []importer.Problem `json:"left_out" nullable:"false" doc:"With skip_problems, the NetBox objects left out and why. Without it they are among result.problems, and stop the import."`
	Notes   []importer.Note    `json:"notes" nullable:"false" doc:"What was carried over with a change, such as a half unit counted as a whole one."`
	Result  *importer.Result   `json:"result"`
}

func (s *Server) registerNetBox(api huma.API) {
	o := op("importNetBox", http.MethodPost, "/import/netbox", admin,
		"Read a NetBox once and take in its sites, racks, devices, cables and address plan", "Transfer")
	o.Description += " One read: a NetBox that is to be read again and again is followed, which is createNetBox. Collection then shows where NetBox's record and the devices disagree." +
		" Things are matched by name. Every problem is listed at once, and with any problem nothing is stored."
	huma.Register(api, o, func(ctx context.Context, in *NetBoxInput) (*struct{ Body NetBoxResult }, error) {
		// The read has its own bound, under the request's: a person who gives up waiting ends it.
		rctx, cancel := context.WithTimeout(ctx, netboxReadLimit)
		defer cancel()
		read, err := importer.ReadNetBox(rctx, importer.NetBoxSource{URL: in.Body.URL, Token: in.Body.Token, CA: in.Body.CA, InsecureTLS: in.Body.InsecureTLS, ThisHost: s.cfg.AllowThisHost})
		if err != nil {
			var ne *importer.NetBoxError
			switch {
			case errors.As(err, &ne):
				// A wrong address or token is the request's to fix; the message names neither the
				// token nor anything of it.
				return nil, fieldProblem(ne.Field, "invalid", errText(ne))
			case errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil:
				return nil, fieldProblem("url", "invalid", "Reading the NetBox took longer than 10 minutes, so nothing was stored; check that it answers its API quickly.")
			}
			return nil, s.fail(ctx, err)
		}
		out := NetBoxResult{Version: read.Version, Read: read.Counts, LeftOut: []importer.Problem{}, Notes: read.Notes}
		// Without skip_problems, what NetBox has that cannot come over stops the import like any
		// other problem, and the rest is still worked out so that every problem shows at once.
		before := read.Problems
		if in.Body.SkipProblems {
			out.LeftOut, before = read.Problems, nil
		}
		opts := importer.Options{Mode: in.Body.Mode, DryRun: in.Body.DryRun, CreateMissing: in.Body.CreateMissing, Lenient: true}
		if out.Result, err = s.runImport(ctx, read.Document, opts, before); err != nil {
			return nil, err
		}
		out.Notes = append(out.Notes, out.Result.Unfit...)
		return &struct{ Body NetBoxResult }{Body: out}, nil
	})
}
