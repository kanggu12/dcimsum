package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/snmp"
	"github.com/kanggu12/dcimsum/internal/store"
)

// explorer is a Collector that lets a person look at what a device answers over SNMP.
type explorer interface {
	TryDefinition(ctx context.Context, device int64, entries []model.SNMPEntry) (*model.SNMPTryResult, error)
	WalkSNMP(ctx context.Context, device int64, below, after string) (*model.SNMPWalk, error)
}

// snmpFact is one of what an entry of a definition can be.
type snmpFact struct {
	Fact   string   `json:"fact"`
	Unit   string   `json:"unit,omitempty" doc:"The unit that its numbers are kept in."`
	States []string `json:"states,omitempty" nullable:"false" doc:"The words of a state, one of which each number of the device means."`
	Column bool     `json:"column" doc:"Whether it is one column of a table: of outlets, phases or breakers."`
}

// registerSNMP declares the definitions of devices that no list of a maker fits, the try of one, and the look
// around in what a device answers.
func registerSNMP(s *Server, api huma.API) {
	lf := op("listSNMPFacts", http.MethodGet, "/snmp/facts", operator, "What an object of a device can be in a definition, with the words of the states", "Access")
	huma.Register(api, lf, func(ctx context.Context, _ *struct{}) (*List[snmpFact], error) {
		out := make([]snmpFact, 0, len(model.SNMPFacts))
		for _, f := range model.SNMPFacts {
			out = append(out, snmpFact{Fact: f, Unit: snmp.UnitOf(f), States: model.SNMPStates[f], Column: snmp.InTable(f)})
		}
		return listOf(s, ctx, out, nil)
	})
	huma.Register(api, op("listSNMPDefinitions", http.MethodGet, "/snmp/definitions", operator, "List the definitions of SNMP devices that no maker's list fits", "Access"),
		func(ctx context.Context, _ *struct{}) (*List[model.SNMPDefinition], error) {
			v, err := s.store.ListSNMPDefinitions(ctx, s.store.Read())
			return listOf(s, ctx, v, err)
		})
	checked := func(in *model.SNMPDefinitionInput) error {
		if len(in.Entries) == 0 {
			return &store.FieldError{Code: "required", Field: "entries", Detail: "a definition says what at least one object of the device is"}
		}
		if at, field, why := snmp.CheckEntries(in.Entries); at >= 0 {
			return &store.FieldError{Code: "invalid", Field: fmt.Sprintf("entries[%d].%s", at, field), Detail: why}
		}
		return nil
	}
	(&resource[model.SNMPDefinitionInput, model.SNMPDefinition]{
		entity: "snmp_definition", noun: "SNMPDefinition", path: "/snmp/definitions", tag: "Access",
		get: s.store.GetSNMPDefinition,
		create: func(ctx context.Context, tx *sql.Tx, in *model.SNMPDefinitionInput) (int64, error) {
			if err := checked(in); err != nil {
				return 0, err
			}
			return s.store.CreateSNMPDefinition(ctx, tx, in)
		},
		update: func(ctx context.Context, tx *sql.Tx, id, version int64, in *model.SNMPDefinitionInput) error {
			if err := checked(in); err != nil {
				return err
			}
			return s.store.UpdateSNMPDefinition(ctx, tx, id, version, in)
		},
		remove: s.store.DeleteSNMPDefinition,
		name:   func(v *model.SNMPDefinition) string { return v.Name }, version: func(v *model.SNMPDefinition) int64 { return v.Version },
		read: operator, write: admin, del: admin,
	}).register(s, api)

	looks := goneOn{}
	// noted writes to the audit log that someone asked a device, and where. What it answered is not in it.
	noted := func(ctx context.Context, action string, device int64, where string) error {
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			d, err := s.store.GetDevice(ctx, store.Seen(tx), device)
			if err != nil {
				return nil, err
			}
			return &edit{Action: action, Entity: "device", ID: d.ID, Summary: strings.TrimSpace(d.Name + " " + where)}, nil
		})
		return err
	}

	type TryInput struct {
		Body struct {
			DeviceID int64             `json:"device_id" minimum:"1"`
			Entries  []model.SNMPEntry `json:"entries" nullable:"false" minItems:"1" maxItems:"60"`
		}
	}
	type TryOutput struct {
		CacheControl string `header:"Cache-Control"`
		Body         *model.SNMPTryResult
	}
	td := op("trySNMPDefinition", http.MethodPost, "/snmp/try", admin, "Ask a device for what the entries of a definition name, and store nothing", "Access")
	td.DefaultStatus = http.StatusOK
	td.Description += " Each entry comes back with what the device answered and what it was read as. The device is asked with the credential it is read with, a little at a time, for 20 seconds at most, and never while it is being read: one such request at a time for each device, and 409 snmp_busy for another."
	huma.Register(api, td, func(ctx context.Context, in *TryInput) (*TryOutput, error) {
		e, ok := s.collect.(explorer)
		if !ok {
			return nil, problem(http.StatusServiceUnavailable, "stopping", "Collection is not running in this server.")
		}
		out, err := e.TryDefinition(ctx, in.Body.DeviceID, in.Body.Entries)
		if err != nil {
			return nil, s.exploreProblem(ctx, err)
		}
		if err := noted(ctx, "snmp_try", in.Body.DeviceID, ""); err != nil {
			return nil, err
		}
		return &TryOutput{"no-store", out}, nil
	})

	type WalkInput struct {
		Body struct {
			DeviceID int64  `json:"device_id" minimum:"1"`
			OID      string `json:"oid" minLength:"1" maxLength:"255" pattern:"^\\.?[0-9]+(\\.[0-9]+)*$" doc:"Where in the tree to look, as 1.3.6.1.4.1 for what makers have of their own."`
			After    string `json:"after,omitempty" maxLength:"512" pattern:"^(\\.?[0-9]+(\\.[0-9]+)*)?$" doc:"The next of an answer before, to go on after it."`
		}
	}
	type WalkOutput struct {
		CacheControl string `header:"Cache-Control"`
		Body         *model.SNMPWalk
	}
	wk := op("walkSNMP", http.MethodPost, "/snmp/walk", admin, "Look at what a device answers over SNMP below a place in its tree", "Access")
	wk.DefaultStatus = http.StatusOK
	wk.Description += " It gives 200 values at most, and next to go on from, and takes 20 seconds at most. Nothing of it is stored; the audit log notes who looked where. As with POST /snmp/try, a device has one such request at a time."
	huma.Register(api, wk, func(ctx context.Context, in *WalkInput) (*WalkOutput, error) {
		e, ok := s.collect.(explorer)
		if !ok {
			return nil, problem(http.StatusServiceUnavailable, "stopping", "Collection is not running in this server.")
		}
		out, err := e.WalkSNMP(ctx, in.Body.DeviceID, in.Body.OID, in.Body.After)
		if err != nil {
			return nil, s.exploreProblem(ctx, err)
		}
		if !looks.goesOn(principal(ctx).UserID, in.Body.DeviceID, in.Body.OID, in.Body.After, out.Next) {
			if err := noted(ctx, "snmp_walk", in.Body.DeviceID, in.Body.OID); err != nil {
				return nil, err
			}
		}
		return &WalkOutput{"no-store", out}, nil
	})
}

// goneOn are the looks that can go on: where the last part of each ended. One that goes on from there is the same
// look, and is in the audit log once; one from any other place is a new one.
type goneOn struct {
	mu  sync.Mutex
	end map[string]bool
}

// goesOn tells whether a look goes on from where one of the same person ended, and keeps where this one did.
func (g *goneOn) goesOn(user, device int64, below, after, next string) bool {
	key := func(end string) string { return fmt.Sprintf("%d %d %s %s", user, device, below, end) }
	g.mu.Lock()
	defer g.mu.Unlock()
	same := after != "" && g.end[key(after)]
	delete(g.end, key(after))
	if g.end == nil || len(g.end) > 1000 {
		g.end = map[string]bool{}
	}
	if next != "" {
		g.end[key(next)] = true
	}
	return same
}

// exploreProblem is why a device could not be asked, as the API answers it.
func (s *Server) exploreProblem(ctx context.Context, err error) error {
	var why *collect.Error
	if !errors.As(err, &why) {
		return s.fail(ctx, err)
	}
	switch why.Class {
	case collect.Busy:
		return problem(http.StatusConflict, "snmp_busy", why.Detail+".")
	case collect.ReachUnconfirmed:
		return problem(http.StatusConflict, "reach_unconfirmed", "The device was not asked: "+why.Detail+".")
	case collect.NotConfigured:
		return problem(http.StatusConflict, "no_address", "The device was not asked: "+why.Detail+".")
	case collect.Internal:
		return s.fail(ctx, err)
	}
	// As with a console, not a 401 or a 403: those would be about the sign-in to dcimsum.
	p := problem(http.StatusBadGateway, "snmp_failed", "The device did not answer: "+why.Error()+".")
	p.Class = why.Class
	return p
}
