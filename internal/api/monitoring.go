package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// registerMonitoring declares how all machines are at once, by their operating systems and by their BMCs, and what
// the logs of either tell.
func (s *Server) registerMonitoring(api huma.API) {
	type RoomInput struct {
		Room int64 `query:"room" minimum:"0" doc:"Only the machines of a room."`
	}
	type SystemsOutput struct {
		Body struct {
			Items []store.SystemRow `json:"items" nullable:"false"`
		}
	}
	huma.Register(api, op("listSystems", http.MethodGet, "/monitoring/systems", viewer, "How busy each machine is and what it waits for, as its operating system says", "Health"),
		func(ctx context.Context, in *RoomInput) (*SystemsOutput, error) {
			items, err := s.store.Systems(ctx, s.store.Read(), in.Room)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			out := &SystemsOutput{}
			out.Body.Items = items
			return out, nil
		})
	type BMCsOutput struct {
		Body struct {
			Items []store.BMCRow `json:"items" nullable:"false"`
		}
	}
	huma.Register(api, op("listBMCs", http.MethodGet, "/monitoring/bmcs", viewer, "How the hardware of each machine is, as its BMC says: power, power supplies, fans, the sensor nearest to its limit, and firmware", "Health"),
		func(ctx context.Context, in *RoomInput) (*BMCsOutput, error) {
			items, err := s.store.BMCs(ctx, s.store.Read(), in.Room)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			out := &BMCsOutput{}
			out.Body.Items = items
			return out, nil
		})

	huma.Register(api, op("getReads", http.MethodGet, "/monitoring/reads", viewer, "How many devices were read in the last minute, step by step, and which came last", "Health"),
		func(ctx context.Context, _ *struct{}) (*One[store.Reads], error) {
			r, err := s.store.LastReads(ctx, s.store.Read(), model.Now())
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &One[store.Reads]{Body: r}, nil
		})

	type ActivityInput struct {
		Rack int64 `query:"rack" minimum:"1" required:"true" doc:"The rack."`
	}
	type ActivityOutput struct {
		Body struct {
			Items []store.Activity `json:"items" nullable:"false"`
		}
	}
	huma.Register(api, op("listActivity", http.MethodGet, "/monitoring/activity", viewer, "What goes through the ports of each device in a rack, and which ports of its switches have a link", "Health"),
		func(ctx context.Context, in *ActivityInput) (*ActivityOutput, error) {
			items, err := s.store.RackActivity(ctx, s.store.Read(), in.Rack)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			out := &ActivityOutput{}
			out.Body.Items = items
			return out, nil
		})

	type EventsQuery struct {
		Q      string `query:"q" maxLength:"200" doc:"Text found in the device's name, the part or the words of the entry."`
		Source string `query:"source" enum:",bmc,os" doc:"The log of the BMC, or what the operating system tells: errors of its kernel and that it started."`
		Kind   string `query:"kind" enum:",memory,cpu,pcie,gpu,storage,power,temperature,fan,voltage,network,system,on,off,boot,access,other"`
		Bad    bool   `query:"bad" doc:"Only what is more than information."`
		Device int64  `query:"device" minimum:"0"`
		Room   int64  `query:"room" minimum:"0"`
		Rack   int64  `query:"rack" minimum:"0"`
	}
	filter := func(ctx context.Context, in EventsQuery) store.EventFilter {
		var only []int64
		if in.Device != 0 {
			only = []int64{in.Device}
		}
		return store.EventFilter{Q: in.Q, Source: in.Source, Kind: in.Kind, Bad: in.Bad, DeviceID: in.Device, RoomID: in.Room, RackID: in.Rack, Private: s.seesPrivate(ctx, only...)}
	}
	type EventsInput struct {
		EventsQuery
		From   int64 `query:"from" minimum:"0" doc:"Only what happened since this time, in milliseconds since 1970. Without it, everything of a device that is named, and the last 30 days of all others."`
		To     int64 `query:"to" minimum:"0" doc:"Only what happened up to this time."`
		Before int64 `query:"before" minimum:"0" doc:"Only what comes after this one in the list, by its id: the next page."`
		Limit  int   `query:"limit" minimum:"1" maximum:"1000" default:"100"`
	}
	type EventsOutput struct {
		Body struct {
			Items []model.DeviceEvent `json:"items" nullable:"false"`
		}
	}
	huma.Register(api, op("listEvents", http.MethodGet, "/device-events", viewer, "What the logs of devices tell, the newest first: of their BMCs, and of their operating systems", "Health"),
		func(ctx context.Context, in *EventsInput) (*EventsOutput, error) {
			f := filter(ctx, in.EventsQuery)
			f.Before, f.Limit = in.Before, in.Limit
			if in.From > 0 {
				f.From = new(model.Millis(in.From))
			}
			if in.To > 0 {
				f.To = new(model.Millis(in.To))
			}
			if f.From == nil && f.DeviceID == 0 {
				// A word that nothing has is looked for in every entry there is, which are millions in a year.
				to := model.Now()
				if f.To != nil {
					to = *f.To
				}
				f.From = new(to - 30*24*60*60*1000)
			}
			items, err := s.store.ListEvents(ctx, s.store.Read(), f)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			out := &EventsOutput{}
			out.Body.Items = items
			return out, nil
		})
	type EventsGraphInput struct {
		EventsQuery
		GraphTime
	}
	huma.Register(api, op("getEventsGraph", http.MethodGet, "/device-events/graph", viewer, "How many entries the logs of devices have over time, by how bad they are", "Health"),
		func(ctx context.Context, in *EventsGraphInput) (*One[store.EventsGraph], error) {
			from, to, err := in.span()
			if err != nil {
				return nil, err
			}
			g, err := s.store.GetEventsGraph(ctx, s.store.Read(), filter(ctx, in.EventsQuery), from, to)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &One[store.EventsGraph]{Body: g}, nil
		})
}
