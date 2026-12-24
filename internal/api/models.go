package api

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/catalog"
	"github.com/kanggu12/dcimsum/internal/importer"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Device models: the list of those in use with what is known of each, one of them whole, the library in
// the binary, and what is known of a model put into the devices that lack it. A model entered here is read
// and changed by the plain operations in life.go.

// ModelFilters narrow the list of models.
type ModelFilters struct {
	Seen bool   `query:"seen" doc:"Also the models that devices with none on record say they are of themselves."`
	Q    string `query:"q" maxLength:"200" doc:"Words in the maker, the model or the part number."`
	Kind string `query:"kind" enum:"server,switch,storage,pdu,patch_panel,ups,cooling,sensor,other" doc:"Only models of this kind."`
	Gaps bool   `query:"gaps" doc:"Only the models whose devices lack a weight, a number of power inlets that is known, or a model on record, or have another weight or height than the model."`
}

// models reads the list as it is narrowed.
func (s *Server) models(ctx context.Context, in *ModelFilters) ([]model.DeviceModel, error) {
	v, err := s.store.DeviceModels(ctx, s.store.Read(), in.Seen)
	if err != nil {
		return nil, err
	}
	words := strings.Fields(strings.ToLower(in.Q))
	return slices.DeleteFunc(v, func(m model.DeviceModel) bool {
		text := strings.ToLower(m.Manufacturer + " " + m.Model + " " + m.PartNumber)
		return in.Kind != "" && m.Kind != in.Kind || slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) }) ||
			in.Gaps && m.Unweighed+m.OtherWeight+m.OtherHeight+m.NoInlets+m.Unrecorded == 0
	}), nil
}

func (s *Server) registerModels(api huma.API) {
	lm := op("listDeviceModels", http.MethodGet, "/device-models", viewer, "List the models devices are recorded with and those entered here, the most used first, with what is known of each", "Devices")
	lm.Description += " What is known of a model is what was entered here for it, before what its devices here are recorded with, before what the library in the binary has of it; the height and the depth are the library's before the devices'. The list holds 1000 at most."
	huma.Register(api, lm, func(ctx context.Context, in *ModelFilters) (*List[model.DeviceModel], error) {
		v, err := s.models(ctx, in)
		return listOf(s, ctx, v, err)
	})

	type SheetInput struct {
		ModelFilters
		Format string `query:"format" enum:"csv,xlsx" default:"csv"`
	}
	huma.Register(api, fileOp(op("exportDeviceModels", http.MethodGet, "/device-models/export", viewer, "Write the models a filter finds as a spreadsheet", "Devices", "Transfer"), typeCSV, typeXLSX),
		func(ctx context.Context, in *SheetInput) (*FileOutput, error) {
			v, err := s.models(ctx, &in.ModelFilters)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			var b bytes.Buffer
			if err := importer.WriteModels(&b, in.Format, v); err != nil {
				return nil, s.fail(ctx, err)
			}
			kind := typeCSV
			if in.Format == "xlsx" {
				kind = typeXLSX
			}
			return &FileOutput{ContentType: kind, ContentDisposition: `attachment; filename="models-` + time.Now().UTC().Format("2006-01-02") + "." + in.Format + `"`, Body: b.Bytes()}, nil
		})

	type FactsInput struct {
		Manufacturer string `query:"manufacturer" maxLength:"255" doc:"The maker, as a person or the machine itself calls it."`
		Model        string `query:"model" required:"true" minLength:"1" maxLength:"255"`
	}
	mf := op("getModelFacts", http.MethodGet, "/device-models/facts", viewer, "What is known of one model, for a new device of it: height, weight, watts, power inlets and ports", "Devices")
	mf.Description += " The maker and the name are taken as machines and people write them (Dell Inc., DELL and Dell are one). It answers for every name: what nobody knows is null, and models it may be are in likely."
	huma.Register(api, mf, func(ctx context.Context, in *FactsInput) (*One[model.ModelFacts], error) {
		v, err := s.store.ModelFacts(ctx, s.store.Read(), in.Manufacturer, in.Model)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &One[model.ModelFacts]{Body: v}, nil
	})

	type LibraryInput struct {
		Q            string `query:"q" maxLength:"200" doc:"Words in the maker, the name or the part number, each whole or a part of one."`
		Manufacturer string `query:"manufacturer" maxLength:"255" doc:"Only this maker's models."`
		Limit        int    `query:"limit" minimum:"1" maximum:"200" default:"20"`
	}
	sl := op("searchModelLibrary", http.MethodGet, "/device-models/library", viewer, "Find models in the library in the binary, those whose name begins with what is asked first", "Devices")
	sl.Description += " The library is made of the NetBox community's device type library: the models that stand in a rack."
	huma.Register(api, sl, func(ctx context.Context, in *LibraryInput) (*List[model.LibraryModel], error) {
		return page(store.SearchLibrary(in.Manufacturer, in.Q, in.Limit)), nil
	})
	huma.Register(api, op("listModelMakers", http.MethodGet, "/device-models/makers", viewer, "The names of the makers in the library, as it writes them", "Devices"),
		func(ctx context.Context, _ *struct{}) (*List[string], error) { return page(catalog.Makers()), nil })

	fm := op("fillModelDevices", http.MethodPost, "/device-models/fill", operator, "Put what is known of a model into the devices of it that lack it", "Devices")
	fm.Description += " What is put in was entered here for the model, or is the library's. With dry_run nothing changes, and the answer is what would. A height changes only where the device fits: the others are in left, with what is in the way."
	errDry := errors.New("dry run")
	huma.Register(api, fm, func(ctx context.Context, in *struct{ Body model.ModelFill }) (*One[model.ModelFilled], error) {
		var out *model.ModelFilled
		err := s.store.Write(ctx, func(tx *sql.Tx) error {
			filled, devs, err := s.store.FillModel(ctx, tx, &in.Body)
			if err != nil {
				return err
			}
			if out = filled; in.Body.DryRun || len(devs) == 0 {
				return errDry
			}
			// Which devices changed, and how, is told by the entry, as that of a bulk edit does: it is one.
			var before, after []any
			var changed []model.Device
			for _, d := range devs {
				b, a := changedFields(d[0], d[1])
				before, after, changed = append(before, b), append(after, a), append(changed, d[1])
			}
			return s.audit(ctx, tx, &edit{Action: "bulk", Entity: "device", ID: soleDevice(changed), Summary: deviceNames(changed), Before: before, After: after})
		})
		var moved *store.ModelConflict
		if errors.As(err, &moved) {
			p := problem(http.StatusConflict, "version_conflict", "Someone else changed some of these devices in the meantime. Nothing was saved.")
			var list []LayoutConflict
			for i := range moved.Devices {
				list = append(list, LayoutConflict{Entity: "device", ID: moved.Devices[i].ID, Current: &moved.Devices[i]})
			}
			p.Current = list
			return nil, p
		}
		if err != nil && !errors.Is(err, errDry) {
			return nil, s.fail(ctx, err)
		}
		if err == nil {
			ids := make([]int64, len(out.Items))
			for i, it := range out.Items {
				ids[i] = it.ID
			}
			s.events.ChangedAll("device", ids)
			s.audited()
		}
		return &One[model.ModelFilled]{Body: out}, nil
	})
}
