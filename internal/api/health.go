package api

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/metrics"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// maxGraphSpan is the longest time a graph may cover: as long as the hours can be kept.
const maxGraphSpan = 3650 * 24 * time.Hour

// GraphTime is the time a graph covers: the last so many hours, or from one time to another.
type GraphTime struct {
	Hours float64 `query:"hours" minimum:"0" maximum:"87600" doc:"The last so many hours; 24 when neither this nor from is given."`
	From  int64   `query:"from" minimum:"0" doc:"The start, in milliseconds since 1970, instead of hours."`
	To    int64   `query:"to" minimum:"0" doc:"The end, in milliseconds since 1970; now when left out."`
	Fit   bool    `query:"fit" doc:"Start where the readings kept start, when that is later: half a year asked for of what has been read for two weeks is then two weeks, and not a graph that is empty but for its end. Never shorter than a day."`
}

// fitted is from moved up to the first reading there is, with fit.
func (g GraphTime) fitted(from, to model.Millis, first func(model.Millis) (model.Millis, error)) (model.Millis, error) {
	const day = model.Millis(24 * time.Hour / time.Millisecond)
	if !g.Fit || to-from <= day {
		return from, nil
	}
	at, err := first(from)
	return max(from, min(at, to-day)), err
}

// span is the start and the end.
func (g GraphTime) span() (model.Millis, model.Millis, error) {
	to := model.Now()
	if g.To > 0 {
		to = model.Millis(g.To)
	}
	from := model.Millis(g.From)
	if g.From == 0 {
		h := g.Hours
		if h == 0 {
			h = 24
		}
		from = to - model.Millis(h*float64(time.Hour/time.Millisecond))
	}
	if from >= to {
		return 0, 0, fieldProblem("from", "invalid", "The start has to be before the end.")
	}
	if time.Duration(to-from)*time.Millisecond > maxGraphSpan {
		return 0, 0, fieldProblem("from", "invalid", "A graph covers ten years at most.")
	}
	return from, to, nil
}

// registerHealth declares what is wrong with devices and how they have been doing over time.
func (s *Server) registerHealth(api huma.API) {
	type IssuesInput struct {
		Q      string `query:"q" maxLength:"200" doc:"Text found in the device's name or in what has the fault."`
		State  string `query:"state" enum:"open,closed,all" default:"open" doc:"open is what is wrong now, closed what was."`
		Level  string `query:"level" enum:",warning,critical"`
		Code   string `query:"code" maxLength:"40" doc:"What kind of fault: ssh, bmc, power_off, snmp, bmc_health, sensor, psu, drive, array, raid_controller, filesystem, memory, inlet, gpu_temp, gpu_lost, gpu_ecc, gpu_link, service, link, ib_port, clock, certificate, cluster_node, cluster_alert, or check.overdue for a rack not checked at the rack in time."`
		Acked  string `query:"acked" enum:",yes,no" doc:"yes keeps those someone said they know of, no the others."`
		Device int64  `query:"device" minimum:"0"`
		Room   int64  `query:"room" minimum:"0"`
		Rack   int64  `query:"rack" minimum:"0"`
		From   int64  `query:"from" minimum:"0" doc:"Only faults that began or ended since this time, in milliseconds since 1970."`
		To     int64  `query:"to" minimum:"0" doc:"Only faults that began or ended up to this time."`
		Limit  int    `query:"limit" minimum:"1" maximum:"1000" default:"200"`
		Offset int    `query:"offset" minimum:"0"`
	}
	huma.Register(api, op("listIssues", http.MethodGet, "/issues", viewer, "What is wrong with devices, worst first, and what was, the last to end first", "Health"),
		func(ctx context.Context, in *IssuesInput) (*List[model.Issue], error) {
			if in.Code != "" && !known(health.Codes, in.Code) && in.Code != model.CheckOverdue {
				return nil, fieldProblem("code", "invalid", "There is no kind of fault called "+in.Code+".")
			}
			f := store.IssueFilter{Q: in.Q, State: in.State, Level: in.Level, Code: in.Code, DeviceID: in.Device, RoomID: in.Room, RackID: in.Rack, Limit: in.Limit, Offset: in.Offset}
			if in.Acked != "" {
				yes := in.Acked == "yes"
				f.Acked = &yes
			}
			if in.From > 0 {
				f.From = new(model.Millis(in.From))
			}
			if in.To > 0 {
				f.To = new(model.Millis(in.To))
			}
			items, total, err := s.store.ListIssues(ctx, s.store.Read(), f)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &List[model.Issue]{Body: Page[model.Issue]{Items: items, Total: total}}, nil
		})

	type IssuesGraphInput struct {
		Q      string `query:"q" maxLength:"200"`
		State  string `query:"state" enum:"open,closed,all" default:"all" doc:"Of those that are open now, of those that are over, or of all."`
		Acked  string `query:"acked" enum:",yes,no"`
		Level  string `query:"level" enum:",warning,critical"`
		Code   string `query:"code" maxLength:"40" doc:"Only faults of this kind, as in /issues."`
		Device int64  `query:"device" minimum:"0"`
		Room   int64  `query:"room" minimum:"0"`
		Rack   int64  `query:"rack" minimum:"0"`
		GraphTime
	}
	huma.Register(api, op("getIssuesGraph", http.MethodGet, "/issues/graph", viewer, "How many faults began and ended over time", "Health"),
		func(ctx context.Context, in *IssuesGraphInput) (*One[store.IssuesGraph], error) {
			from, to, err := in.span()
			if err != nil {
				return nil, err
			}
			f := store.IssueFilter{Q: in.Q, State: in.State, Level: in.Level, Code: in.Code, DeviceID: in.Device, RoomID: in.Room, RackID: in.Rack}
			if in.Acked != "" {
				yes := in.Acked == "yes"
				f.Acked = &yes
			}
			g, err := s.store.GetIssuesGraph(ctx, s.store.Read(), f, from, to)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &One[store.IssuesGraph]{Body: g}, nil
		})

	type AckInput struct {
		ID   int64 `path:"id" minimum:"1"`
		Body struct {
			Acked bool   `json:"acked" doc:"true says that someone knows of it, false takes that back."`
			Note  string `json:"note,omitempty" maxLength:"500" doc:"What is being done about it, for whoever looks next."`
		}
	}
	huma.Register(api, op("ackIssue", http.MethodPost, "/issues/{id}/ack", operator, "Say that a fault is known, so that the device no longer counts as unwell for it", "Health"),
		func(ctx context.Context, in *AckInput) (*One[model.Issue], error) {
			who := ""
			if p := principal(ctx); p != nil {
				who = p.Actor()
			}
			var out *model.Issue
			_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
				before, err := s.store.GetIssue(ctx, tx, in.ID)
				if err != nil {
					return nil, err
				}
				if err := s.store.AckIssue(ctx, tx, in.ID, in.Body.Acked, who, in.Body.Note); err != nil {
					return nil, err
				}
				if out, err = s.store.GetIssue(ctx, tx, in.ID); err != nil {
					return nil, err
				}
				action := "acknowledge"
				if !in.Body.Acked {
					action = "unacknowledge"
				}
				// A fault of a rack is in the rack's history.
				if out.DeviceID == 0 && out.RackID != nil {
					return &edit{Action: action, Entity: "rack", ID: *out.RackID, Summary: out.RackName + ": " + out.Code, Before: before, After: out}, nil
				}
				return &edit{Action: action, Entity: "device", ID: out.DeviceID, Summary: out.DeviceName + ": " + out.Code + " " + out.Subject, Before: before, After: out}, nil
			})
			if err != nil {
				return nil, err
			}
			return &One[model.Issue]{Body: out}, nil
		})

	type MetricsOutput struct {
		Body struct {
			Items []metrics.Metric `json:"items" nullable:"false"`
		}
	}
	huma.Register(api, op("listMetrics", http.MethodGet, "/metrics", viewer, "The readings kept over time: their units, and the graph each belongs on", "Health"),
		func(ctx context.Context, _ *struct{}) (*MetricsOutput, error) {
			out := &MetricsOutput{}
			out.Body.Items = metrics.All
			return out, nil
		})

	type DeviceGraphInput struct {
		ID     int64    `path:"id" minimum:"1"`
		Metric []string `query:"metric" maxItems:"30" doc:"Only these metrics, by their keys in /metrics; all of them when left out."`
		GraphTime
	}
	huma.Register(api, op("getDeviceGraph", http.MethodGet, "/devices/{id}/graph", viewer, "A device's readings over time", "Health"),
		func(ctx context.Context, in *DeviceGraphInput) (*One[store.Graph], error) {
			from, to, err := in.span()
			if err != nil {
				return nil, err
			}
			for _, k := range in.Metric {
				if _, ok := metrics.Lookup(k); !ok {
					return nil, fieldProblem("metric", "invalid", "There is no metric "+k+"; the metrics are "+store.MetricKeys()+".")
				}
			}
			from, every, err := s.deviceSteps(ctx, in.ID, in.GraphTime, from, to)
			if err != nil {
				return nil, err
			}
			g, err := s.store.DeviceGraph(ctx, s.store.Read(), in.ID, from, to, every, in.Metric)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &One[store.Graph]{Body: g}, nil
		})

	type TimelineInput struct {
		ID int64 `path:"id" minimum:"1"`
		GraphTime
	}
	huma.Register(api, op("getDeviceTimeline", http.MethodGet, "/devices/{id}/timeline", viewer, "How a device answered over time, when it was off, and what was wrong with it, in the steps of its graph", "Health"),
		func(ctx context.Context, in *TimelineInput) (*One[store.Timeline], error) {
			from, to, err := in.span()
			if err != nil {
				return nil, err
			}
			from, every, err := s.deviceSteps(ctx, in.ID, in.GraphTime, from, to)
			if err != nil {
				return nil, err
			}
			g, err := s.store.DeviceTimeline(ctx, s.store.Read(), in.ID, from, to, every)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &One[store.Timeline]{Body: g}, nil
		})

	type ForecastOutput struct {
		Body struct {
			Items []store.Forecast `json:"items" nullable:"false"`
		}
	}
	huma.Register(api, op("getDeviceForecast", http.MethodGet, "/devices/{id}/forecast", viewer, "When the file systems of a device are full, filling up as they did over the last seven days", "Health"),
		func(ctx context.Context, in *struct {
			ID int64 `path:"id" minimum:"1"`
		}) (*ForecastOutput, error) {
			if _, err := s.store.GetDevice(ctx, s.store.Read(), in.ID); err != nil {
				return nil, s.fail(ctx, err)
			}
			items, err := s.store.DeviceForecast(ctx, s.store.Read(), in.ID, model.Now())
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			out := &ForecastOutput{}
			out.Body.Items = items
			return out, nil
		})

	type PlaceGraphInput struct {
		Room int64 `query:"room" minimum:"0" doc:"Only the devices of a room."`
		Rack int64 `query:"rack" minimum:"0" doc:"Only the devices of a rack."`
		GraphTime
	}
	huma.Register(api, op("getPlaceGraph", http.MethodGet, "/graph", viewer, "The power and the hottest inlet of a room, a rack or everything over time", "Health"),
		func(ctx context.Context, in *PlaceGraphInput) (*One[store.PlaceGraph], error) {
			from, to, err := in.span()
			if err != nil {
				return nil, err
			}
			// The readings are minutes apart, so an answer a minute old is the same one.
			key := fmt.Sprint(in.Room, in.Rack, in.Fit, int64(to-from)/60_000, int64(to)/60_000)
			g, err := s.places.get(ctx, key, time.Minute, func(ctx context.Context) (*store.PlaceGraph, error) {
				from, err := in.fitted(from, to, func(at model.Millis) (model.Millis, error) {
					return s.store.FirstPlaceReading(ctx, s.store.Read(), in.Room, in.Rack, at)
				})
				if err != nil {
					return nil, err
				}
				return s.store.GetPlaceGraph(ctx, s.store.Read(), in.Room, in.Rack, from, to, s.bmcEvery())
			})
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &One[store.PlaceGraph]{Body: g}, nil
		})

	type RackGraphInput struct {
		Measure string `query:"measure" enum:"inlet,power" default:"inlet" doc:"inlet is the hottest inlet among a rack's devices, power what they draw together."`
		Room    int64  `query:"room" minimum:"0" doc:"Only the racks of a room."`
		GraphTime
	}
	huma.Register(api, op("getRackGraph", http.MethodGet, "/graph/racks", viewer, "The hottest inlet or the power of each rack over time", "Health"),
		func(ctx context.Context, in *RackGraphInput) (*One[store.RackGraph], error) {
			from, to, err := in.span()
			if err != nil {
				return nil, err
			}
			key := fmt.Sprint(in.Measure, in.Room, in.Fit, int64(to-from)/60_000, int64(to)/60_000)
			g, err := s.rackGraphs.get(ctx, key, time.Minute, func(ctx context.Context) (*store.RackGraph, error) {
				from, err := in.fitted(from, to, func(at model.Millis) (model.Millis, error) {
					return s.store.FirstPlaceReading(ctx, s.store.Read(), in.Room, 0, at)
				})
				if err != nil {
					return nil, err
				}
				return s.store.GetRackGraph(ctx, s.store.Read(), in.Measure, in.Room, from, to)
			})
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &One[store.RackGraph]{Body: g}, nil
		})

	type RackDevicesInput struct {
		ID      int64  `path:"id" minimum:"1"`
		Measure string `query:"measure" enum:"inlet,power" default:"inlet" doc:"inlet is the air each device takes in, power what it draws."`
		GraphTime
	}
	huma.Register(api, op("getRackDevicesGraph", http.MethodGet, "/racks/{id}/graph", viewer, "The inlet or the power of each device of a rack over time, in the steps of the rack's own graph", "Health"),
		func(ctx context.Context, in *RackDevicesInput) (*One[store.RackDevicesGraph], error) {
			from, to, err := in.span()
			if err != nil {
				return nil, err
			}
			if _, err := s.store.GetRack(ctx, s.store.Read(), in.ID); err != nil {
				return nil, s.fail(ctx, err)
			}
			if from, err = in.fitted(from, to, func(at model.Millis) (model.Millis, error) {
				return s.store.FirstPlaceReading(ctx, s.store.Read(), 0, in.ID, at)
			}); err != nil {
				return nil, s.fail(ctx, err)
			}
			g, err := s.store.GetRackDevicesGraph(ctx, s.store.Read(), in.Measure, in.ID, from, to, s.bmcEvery())
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &One[store.RackDevicesGraph]{Body: g}, nil
		})

	type WallInput struct {
		Room int64 `query:"room" minimum:"0" doc:"Only the devices of a room."`
	}
	type WallOutput struct {
		Body struct {
			Items []store.WallDevice `json:"items" nullable:"false"`
		}
	}
	huma.Register(api, op("getWall", http.MethodGet, "/wall", viewer, "Every mounted device with its place, its health and how hard it works, as small as that can be said: for a drawing of all racks at once", "Health"),
		func(ctx context.Context, in *WallInput) (*WallOutput, error) {
			// Two seconds: everyone with the front page open asks again at the same change.
			items, err := s.walls.get(ctx, fmt.Sprint(in.Room), 2*time.Second, func(ctx context.Context) ([]store.WallDevice, error) {
				return s.store.GetWall(ctx, s.store.Read(), in.Room)
			})
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			out := &WallOutput{}
			out.Body.Items = items
			return out, nil
		})
}

// deviceSteps is where a graph of a device begins, with fit at its first reading, and the time between
// two of its reads in milliseconds, which a step is no shorter than.
func (s *Server) deviceSteps(ctx context.Context, id int64, t GraphTime, from, to model.Millis) (model.Millis, int64, error) {
	d, err := s.store.GetDevice(ctx, s.store.Read(), id)
	if err != nil {
		return 0, 0, s.fail(ctx, err)
	}
	minutes := max(s.settings.Int("collect.ssh_status_interval_min", 5), s.settings.Int("collect.bmc_status_interval_min", 5))
	if d.SNMPEnabled {
		minutes = max(minutes, s.settings.Int("collect.snmp_status_interval_min", 5))
	}
	from, err = t.fitted(from, to, func(at model.Millis) (model.Millis, error) {
		return s.store.FirstReading(ctx, s.store.Read(), id, at)
	})
	if err != nil {
		return 0, 0, s.fail(ctx, err)
	}
	return from, int64(minutes) * 60_000, nil
}

// bmcEvery is the time between two reads of a BMC, in milliseconds: the power and the air come by it.
func (s *Server) bmcEvery() int64 {
	return int64(s.settings.Int("collect.bmc_status_interval_min", 5)) * 60_000
}

// known tells whether a word is in a list.
func known(list []string, w string) bool {
	for _, x := range list {
		if x == w {
			return true
		}
	}
	return false
}
