package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/settings"
	"github.com/kanggu12/dcimsum/internal/store"
)

// placeLimits are the limits that a room or a device can have of its own, by the names of their settings without
// "health.": those of its readings. How long before a day something is said, and how far back a reading has to come, are
// the installation's.
var placeLimits = []string{"disk_warning_percent", "disk_critical_percent", "memory_warning_percent", "inlet_warning_c", "inlet_critical_c", "gpu_warning_c", "gpu_critical_c", "ups_warning_percent", "ups_critical_percent",
	"bank_warning_percent", "bank_critical_percent"}

// registerLimits declares the limits of rooms and devices that are not those of the settings.
func registerLimits(s *Server, api huma.API) {
	type LimitsInput struct {
		Device int64 `query:"device" minimum:"0" doc:"Only those that hold for this device: its room's and its own."`
	}
	ll := op("listLimits", http.MethodGet, "/limits", viewer, "The rooms and devices with limits of their own in place of those of the settings", "Health")
	ll.Description += " The first of the list has the scope all: the limits of the settings health.*, which hold for all others."
	huma.Register(api, ll, func(ctx context.Context, in *LimitsInput) (*List[model.PlaceLimits], error) {
		v, err := s.store.ListPlaceLimits(ctx, s.store.Read(), in.Device)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		usual := model.PlaceLimits{Scope: "all", Limits: map[string]float64{}, Version: 1}
		for _, k := range placeLimits {
			usual.Limits[k] = float64(s.settings.Int("health."+k, 0))
		}
		return listOf(s, ctx, append([]model.PlaceLimits{usual}, v...), nil)
	})
	type SetLimitsInput struct {
		Scope   string `path:"scope" enum:"rooms,devices"`
		ID      int64  `path:"id" minimum:"1"`
		IfMatch string `header:"If-Match" doc:"The version of the limits the change is made from, 1 for a place that had none of its own. Left out, they are changed whatever they are."`
		Body    struct {
			Limits map[string]float64 `json:"limits" doc:"All of its limits, by the settings' names without \"health.\": disk_warning_percent, disk_critical_percent, memory_warning_percent, inlet_warning_c, inlet_critical_c, gpu_warning_c, gpu_critical_c, ups_warning_percent, ups_critical_percent, bank_warning_percent and bank_critical_percent. 0 is no limit; what is left out is as the room or the settings have it, and an empty object takes them all away."`
		}
	}
	sl := op("setLimits", http.MethodPut, "/limits/{scope}/{id}", operator, "Give a room or a device limits of its own, or take them away", "Health")
	sl.DefaultStatus = http.StatusNoContent
	sl.Description += " Its faults are found again at once."
	huma.Register(api, sl, func(ctx context.Context, in *SetLimitsInput) (*Empty, error) {
		scope := strings.TrimSuffix(in.Scope, "s")
		version := int64(0)
		if in.IfMatch != "" {
			var err error
			if version, err = ifMatch(in.IfMatch); err != nil {
				return nil, err
			}
		}
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			if err := s.checkLimits(ctx, tx, scope, in.ID, in.Body.Limits); err != nil {
				return nil, err
			}
			name, err := nameOf(ctx, s.store, tx, scope, in.ID)
			if err != nil {
				return nil, err
			}
			was, err := s.store.SetPlaceLimits(ctx, tx, scope, in.ID, version, in.Body.Limits, principal(ctx).Actor())
			if err != nil {
				return nil, err
			}
			return &edit{Action: "limits", Entity: scope, ID: in.ID, Summary: name, Before: was, After: in.Body.Limits}, nil
		})
		if err != nil {
			return nil, err
		}
		changed, err := s.store.RecheckPlace(store.Program(ctx), scope, in.ID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		if len(changed) > 0 {
			s.events.ChangedAll("device", changed)
			s.events.Changed("issue", 0)
		}
		return nil, nil
	})
}

// nameOf is the name of a room or a device, for the audit log.
func nameOf(ctx context.Context, st *store.Store, tx *sql.Tx, scope string, id int64) (string, error) {
	if scope == "room" {
		r, err := st.GetRoom(ctx, tx, id)
		if err != nil {
			return "", err
		}
		return r.Name, nil
	}
	d, err := st.GetStoredDevice(ctx, tx, id)
	if err != nil {
		return "", err
	}
	return d.Name, nil
}

// checkLimits holds limits against what their settings take, and a warning against its critical one as both would be.
func (s *Server) checkLimits(ctx context.Context, tx *sql.Tx, scope string, id int64, limits map[string]float64) error {
	stored, err := s.store.GetSettings(ctx, store.Seen(tx))
	if err != nil {
		return err
	}
	if scope == "device" {
		// Over its room's.
		list, err := s.store.ListPlaceLimits(ctx, store.Seen(tx), id)
		if err != nil {
			return err
		}
		for _, l := range list {
			if l.Scope == "room" {
				for k, v := range l.Limits {
					stored["health."+k] = strconv.FormatFloat(v, 'f', -1, 64)
				}
			}
		}
	}
	changed := map[string]string{}
	for _, k := range slices.Sorted(maps.Keys(limits)) {
		if !slices.Contains(placeLimits, k) {
			return fieldProblem("limits."+k, "invalid", "There is no such limit of a room or a device.")
		}
		if limits[k] == 0 {
			continue
		}
		b, err := json.Marshal(limits[k])
		if err != nil {
			return err
		}
		v, err := settings.Check("health."+k, b)
		if err != nil {
			return fieldProblem("limits."+k, "invalid", upperFirst(err.Error())+".")
		}
		changed["health."+k] = v
	}
	wrong := settings.CheckTogether(stored, changed)
	for _, k := range slices.Sorted(maps.Keys(wrong)) {
		short := strings.TrimPrefix(k, "health.")
		// Against one that is turned off there is nothing to be over.
		other := strings.NewReplacer("warning", "critical", "critical", "warning").Replace(short)
		if v, ok := limits[other]; ok && v == 0 {
			continue
		}
		return fieldProblem("limits."+short, "invalid", upperFirst(wrong[k].Error())+".")
	}
	return nil
}
