package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// DriftTake is a device whose record takes what collection saw, for some of its fields, from
// the version the person looked at.
type DriftTake struct {
	DeviceID int64    `json:"device_id" minimum:"1"`
	Version  int64    `json:"version" minimum:"1"`
	Fields   []string `json:"fields" minItems:"1" maxItems:"5" uniqueItems:"true" nullable:"false" enum:"serial,manufacturer,model,hostname,host_ip"`
}

// registerDrift declares the taking of what collection saw into the record. Drift is where the
// two disagree; when what was seen is right (a board was swapped, a host renamed), this copies
// it over instead of someone typing it again in the device form.
func (s *Server) registerDrift(api huma.API) {
	type DriftAcceptInput struct {
		Body struct {
			Items []DriftTake `json:"items" minItems:"1" maxItems:"5000" nullable:"false"`
		}
	}
	type DriftAcceptOutput struct {
		Body struct {
			Items []model.Device `json:"items" nullable:"false"`
		}
	}
	ac := op("acceptDrift", http.MethodPost, "/drift/accept", operator, "Take what collection saw into the record", "Devices")
	ac.Description += " Each field named gets the value its disagreement shows. All the devices change or none."
	ac.Description += " A device at another version than the one named is a version_conflict with it as it is now; a field that no longer disagrees is a conflict, and the page reads the drift again."
	ac.Description += " A host address taken by someone who is not an admin waits for an admin to confirm it, as one typed in the device form does."
	huma.Register(api, ac, func(ctx context.Context, in *DriftAcceptInput) (*DriftAcceptOutput, error) {
		var out DriftAcceptOutput
		out.Body.Items = []model.Device{}
		var conflicts []LayoutConflict
		gone := false
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			var before, after []any
			for _, it := range in.Body.Items {
				b, err := s.store.GetDevice(ctx, tx, it.DeviceID)
				if err != nil {
					return nil, err
				}
				err = s.store.AcceptDrift(ctx, tx, it.DeviceID, it.Version, uniq(it.Fields))
				var ve *store.VersionError
				switch {
				case errors.As(err, &ve):
					// Every conflict is gathered, so that the page can show them all at once.
					conflicts = append(conflicts, LayoutConflict{Entity: "device", ID: it.DeviceID, Current: ve.Current})
					continue
				case errors.Is(err, store.ErrDriftGone):
					gone = true
					continue
				case err != nil:
					return nil, err
				}
				a, err := s.store.GetDevice(ctx, tx, it.DeviceID)
				if err != nil {
					return nil, err
				}
				before, after = append(before, b), append(after, a)
				out.Body.Items = append(out.Body.Items, *a)
			}
			if len(conflicts) > 0 {
				p := problem(http.StatusConflict, "version_conflict", "Someone else changed some of these devices in the meantime. Nothing was taken.")
				p.Current = conflicts
				return nil, p
			}
			if gone {
				return nil, problem(http.StatusConflict, "conflict", "Some of these values no longer differ from what collection saw. Nothing was taken.")
			}
			return &edit{Action: "drift_accept", Entity: "device", Summary: deviceNames(out.Body.Items), Before: before, After: after}, nil
		})
		if err != nil {
			return nil, err
		}
		for _, d := range out.Body.Items {
			s.events.Changed("device", d.ID)
		}
		return &out, nil
	})
}
