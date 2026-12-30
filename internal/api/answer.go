package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/answer"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// registerAnswer declares the file of what a device answered, for showing it to others.
func (s *Server) registerAnswer(api huma.API) {
	type AnswerInput struct {
		ID     int64    `path:"id" minimum:"1"`
		Format string   `query:"format" enum:"text,json" default:"text" doc:"text is the file. json is the file with what was replaced in it and where."`
		Hide   []string `query:"hide,explode" maxItems:"200" maxLength:"200" doc:"More words to replace, wherever they stand and in any case. Repeat it for each."`
	}
	o := fileOp(op("getDeviceAnswer", http.MethodGet, "/devices/{id}/answer", operator, "What a device answered, as a file that can be shown to anybody", "Devices"), typeText)
	o.Description += " One text with how each way of reading the device ended, what came back, and what dcimsum read of that, for a report about a device that is read wrong. Names, addresses, serial numbers and secrets are replaced, the same one by the same all through, and the makers, the models and the readings stay. dcimsum sends it nowhere and keeps no list of what was replaced by what."
	o.Responses["200"].Content[typeJSON] = &huma.MediaType{Schema: api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[answer.File](), true, "")}
	huma.Register(api, o, func(ctx context.Context, in *AnswerInput) (*FileOutput, error) {
		q := s.store.Read()
		a, err := s.answer(ctx, q, in.ID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		known, err := s.store.OurWords(ctx, q)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		f, err := answer.Write(ctx, *a, known, in.Hide)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		out := &FileOutput{ContentType: typeText, ContentDisposition: `attachment; filename="` + f.Name + `"`, Body: []byte(f.Text)}
		if in.Format == "json" {
			b, err := json.Marshal(f)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			out = &FileOutput{ContentType: typeJSON, Body: b}
		}
		return out, nil
	})
}

// answer reads what is in the file, as it is on record.
func (s *Server) answer(ctx context.Context, q store.Querier, id int64) (*answer.Answer, error) {
	d, err := s.store.GetDevice(ctx, q, id)
	if err != nil {
		return nil, err
	}
	a := &answer.Answer{Version: s.cfg.Version, Now: model.Millis(time.Now().UnixMilli()), Device: d}
	if a.Facts, err = s.store.ListFacts(ctx, q, id); err != nil {
		return nil, err
	}
	if a.Missing, err = s.store.ListMissing(ctx, q, id); err != nil {
		return nil, err
	}
	runs, err := s.store.LastRuns(ctx, q, id)
	if err != nil {
		return nil, err
	}
	for _, source := range []string{"ssh", "redfish", "ipmi", "snmp"} {
		for _, scope := range []string{"full", "status"} {
			r := answer.Read{Source: source, Scope: scope}
			for i := range runs {
				if runs[i].Source == source && runs[i].Scope == scope {
					r.Run = &runs[i]
				}
			}
			if r.Raw, r.At, err = s.store.RawOutput(ctx, q, id, source, scope); err != nil && !errors.Is(err, store.ErrNotFound) {
				return nil, err
			}
			if r.Run != nil || r.Raw != nil {
				a.Reads = append(a.Reads, r)
			}
		}
	}
	return a, nil
}
