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
// the version the person looked at. Seen holds each field with the value the page showed: the
// value taken is that one, and only while collection still sees it.
type DriftTake struct {
	DeviceID int64             `json:"device_id" minimum:"1"`
	Version  int64             `json:"version" minimum:"1"`
	Seen     map[string]string `json:"seen" nullable:"false" doc:"Each field taken (serial, manufacturer, model, hostname, host_ip) with the value of what collection saw that the page showed."`
}

// takeFields are the fields of a device record that can take what collection saw.
var takeFields = map[string]bool{"serial": true, "manufacturer": true, "model": true, "hostname": true, "host_ip": true}

// oneTakeEach joins the takes of one device into one, so that a device named twice is taken
// once and is not refused as changed by its own first take. Named at two versions, or with two
// values for one field, it is a request to fix.
func oneTakeEach(items []DriftTake) ([]DriftTake, error) {
	at := make(map[int64]int, len(items))
	out := make([]DriftTake, 0, len(items))
	for i, it := range items {
		where := "items[" + itoa(i) + "]"
		if len(it.Seen) == 0 || len(it.Seen) > len(takeFields) {
			return nil, fieldProblem(where+".seen", "invalid", "Name one to five fields of device "+itoa(int(it.DeviceID))+" to take.")
		}
		for f := range it.Seen {
			if !takeFields[f] {
				return nil, fieldProblem(where+".seen."+f, "invalid", "The field "+f+" cannot take what collection saw: it is serial, manufacturer, model, hostname or host_ip.")
			}
		}
		j, seen := at[it.DeviceID]
		if !seen {
			at[it.DeviceID] = len(out)
			c := it
			c.Seen = make(map[string]string, len(it.Seen))
			for f, v := range it.Seen {
				c.Seen[f] = v
			}
			out = append(out, c)
			continue
		}
		if out[j].Version != it.Version {
			return nil, fieldProblem(where+".version", "invalid", "Device "+itoa(int(it.DeviceID))+" is in the list twice, at versions "+itoa(int(out[j].Version))+" and "+itoa(int(it.Version))+".")
		}
		for f, v := range it.Seen {
			if w, had := out[j].Seen[f]; had && w != v {
				return nil, fieldProblem(where+".seen."+f, "invalid", "Device "+itoa(int(it.DeviceID))+" is in the list twice with two values for "+f+".")
			}
			out[j].Seen[f] = v
		}
	}
	return out, nil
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
	ac.Description += " Each field named gets the value given for it, which is the one its disagreement showed. All the devices change or none."
	ac.Description += " A device at another version than the one named is a version_conflict with it as it is now; a field that no longer disagrees, or whose disagreement now shows another value, is a conflict, and the page reads the drift again."
	ac.Description += " A host address taken by someone who is not an admin waits for an admin to confirm it, as one typed in the device form does."
	huma.Register(api, ac, func(ctx context.Context, in *DriftAcceptInput) (*DriftAcceptOutput, error) {
		var out DriftAcceptOutput
		out.Body.Items = []model.Device{}
		takes, err := oneTakeEach(in.Body.Items)
		if err != nil {
			return nil, err
		}
		var conflicts []LayoutConflict
		gone := false
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			var before, after []any
			for i, it := range takes {
				b, err := s.store.GetDevice(ctx, store.Seen(tx), it.DeviceID)
				if err != nil {
					return nil, err
				}
				if err := s.store.MayChange(ctx, tx, "devices", it.DeviceID); err != nil {
					return nil, err
				}
				err = s.store.AcceptDrift(ctx, tx, it.DeviceID, it.Version, it.Seen)
				var ve *store.VersionError
				var fe *store.FieldError
				switch {
				case errors.As(err, &fe):
					// Of many devices, the one refused is named, and where in the request it is.
					// AcceptDrift refuses a value only as invalid.
					return nil, fieldProblem("items["+itoa(i)+"].seen."+fe.Field, "invalid", b.Name+": "+fe.Detail)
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
				a, err := s.store.GetDevice(ctx, store.Seen(tx), it.DeviceID)
				if err != nil {
					return nil, err
				}
				// The audit log keeps what changed and the names, as a bulk edit's entry does: the
				// whole rows of 5000 devices made one entry of 10 MB.
				cb, ca := changedFields(b, a)
				before, after = append(before, cb), append(after, ca)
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
			return &edit{Action: "drift_accept", Entity: "device", ID: soleDevice(out.Body.Items), Summary: deviceNames(out.Body.Items), Before: before, After: after}, nil
		})
		if err != nil {
			return nil, err
		}
		s.events.ChangedAll("device", idsOf(out.Body.Items))
		return &out, nil
	})
}

// idsOf are the ids of some devices.
func idsOf(devices []model.Device) []int64 {
	ids := make([]int64, len(devices))
	for i, d := range devices {
		ids[i] = d.ID
	}
	return ids
}

// soleDevice is the device an entry of the audit log is about when a change of many devices
// changed one: its ID puts the entry in that device's history. Of several, it is none.
func soleDevice(items []model.Device) int64 {
	if len(items) == 1 {
		return items[0].ID
	}
	return 0
}
