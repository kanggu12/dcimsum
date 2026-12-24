package api

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// registerLinks declares what LLDP says of the cabling: a device's ports with the cable on record
// beside what is seen there from either side, the links no cable stands for, and the recording of
// many of them at once.
func (s *Server) registerLinks(api huma.API) {
	type PortsInput struct {
		ID   int64  `path:"id" minimum:"1"`
		Port string `query:"port" maxLength:"100" doc:"Only this port, in any spelling of its name (Eth1/1 is Ethernet1/1)."`
		Free bool   `query:"free" doc:"Also the ports with nothing at them, as far as the device is known to have them: a switch's own list, a machine's network ports and power supplies, and the outlets of a PDU."`
	}
	huma.Register(api, op("listDevicePorts", http.MethodGet, "/devices/{id}/ports", viewer, "The ports of a device with the cable on record and what LLDP sees at each", "Network"),
		func(ctx context.Context, in *PortsInput) (*List[store.DevicePort], error) {
			q := s.store.Read()
			d, err := s.store.GetDevice(ctx, q, in.ID)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			ports, err := s.store.DevicePorts(ctx, q, d, in.Port, in.Free)
			return listOf(s, ctx, ports, err)
		})

	type LinksInput struct {
		DeviceID int64  `query:"device_id" minimum:"0" doc:"Only the links of this device."`
		Q        string `query:"q" maxLength:"200" doc:"Only links with this in a device's or a port's name."`
		Limit    int    `query:"limit" minimum:"0" maximum:"10000" default:"1000"`
		Offset   int    `query:"offset" minimum:"0"`
	}
	lo := op("listCableLinks", http.MethodGet, "/cables/links", viewer, "The links LLDP sees that no cable on record stands for", "Network")
	lo.Description += " Each link is there once, also when both its ends see it. A link with cable_id is that cable, whose other end is not on record. A port LLDP sees two neighbors at is left out, and so is one that has a cable to somewhere else: that is drift."
	huma.Register(api, lo, func(ctx context.Context, in *LinksInput) (*List[store.CableLink], error) {
		links, err := s.store.CableLinks(ctx, s.store.Read(), in.DeviceID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		if words := strings.Fields(strings.ToLower(in.Q)); len(words) > 0 {
			kept := []store.CableLink{}
			for _, l := range links {
				text := strings.ToLower(l.A.DeviceName + " " + l.A.Port + " " + l.B.DeviceName + " " + l.B.Port)
				if all(words, func(w string) bool { return strings.Contains(text, w) }) {
					kept = append(kept, l)
				}
			}
			links = kept
		}
		from := min(in.Offset, len(links))
		to := len(links)
		if in.Limit > 0 {
			to = min(from+in.Limit, len(links))
		}
		return &List[store.CableLink]{Body: Page[store.CableLink]{Items: nonNil(links[from:to]), Total: int64(len(links))}}, nil
	})

	type MapInput struct {
		DeviceID int64  `query:"device_id" minimum:"0" doc:"The cables of this device."`
		RoomID   int64  `query:"room_id" minimum:"0" doc:"The cables with an end in this room."`
		Kind     string `query:"kind" enum:"copper,fiber,dac,aoc,infiniband,power,other," doc:"Only cables of this kind."`
	}
	mo := op("getCableMap", http.MethodGet, "/cables/map", viewer, "The cables of a room or of a device with the devices at their ends, for drawing", "Network")
	mo.Description += " Give device_id or room_id. All of it comes at once."
	huma.Register(api, mo, func(ctx context.Context, in *MapInput) (*struct{ Body *store.CableMap }, error) {
		q := s.store.Read()
		var err error
		switch {
		case (in.DeviceID == 0) == (in.RoomID == 0):
			return nil, fieldProblem("room_id", "invalid", "Give device_id or room_id, one of the two.")
		case in.DeviceID != 0:
			_, err = s.store.GetDevice(ctx, q, in.DeviceID)
		default:
			_, err = s.store.GetRoom(ctx, q, in.RoomID)
		}
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		m, err := s.store.CableMap(ctx, q, store.CableMapFilter{DeviceID: in.DeviceID, RoomID: in.RoomID, Kind: in.Kind})
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &struct{ Body *store.CableMap }{Body: m}, nil
	})

	type PortPair struct {
		A    model.CableEnd `json:"a"`
		B    model.CableEnd `json:"b"`
		Kind string         `json:"kind,omitempty" enum:"copper,fiber,dac,aoc,infiniband,power,other" doc:"The kind of this cable, where it is another than that of the rest."`
	}
	type ConnectInput struct {
		Body struct {
			Kind   string     `json:"kind,omitempty" enum:"copper,fiber,dac,aoc,infiniband,power,other" default:"copper" doc:"The kind of the new cables."`
			Status string     `json:"status,omitempty" enum:"planned,connected,decommissioning" default:"connected"`
			Links  []PortPair `json:"links" minItems:"1" maxItems:"1000" nullable:"false"`
		}
	}
	type ConnectOutput struct {
		Body struct {
			Created   int           `json:"created"`
			Completed int           `json:"completed" doc:"Cables that were there with one end and got their other end."`
			Items     []model.Cable `json:"items" nullable:"false"`
		}
	}
	co := op("connectPorts", http.MethodPost, "/cables/connect", operator, "Record a cable between each of many pairs of ports", "Network")
	co.Description += " All are recorded or none. A cable plugged into one of the two ports with its other end not on record gets that end; a port with another whole cable is taken."
	huma.Register(api, co, func(ctx context.Context, in *ConnectInput) (*ConnectOutput, error) {
		out := &ConnectOutput{}
		out.Body.Items = []model.Cable{}
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			var before, after []any
			var names []string
			for i, l := range in.Body.Links {
				id, was, err := s.store.ConnectPorts(ctx, tx, &model.CableInput{Kind: cmp.Or(l.Kind, in.Body.Kind), Status: in.Body.Status, A: l.A, B: &l.B})
				if err != nil {
					// Of many links, the one refused is named by its place in the request.
					var fe *store.FieldError
					if errors.As(err, &fe) {
						at := *fe
						at.Field = "links[" + itoa(i) + "]." + fe.Field
						return nil, &at
					}
					return nil, err
				}
				c, err := s.store.GetCable(ctx, store.Seen(tx), id)
				if err != nil {
					return nil, err
				}
				// The two lists are of one length, with nothing before a cable that is new.
				if was == nil {
					out.Body.Created++
					before = append(before, nil)
				} else {
					out.Body.Completed++
					before = append(before, named{was.EndNames(":"), *was})
				}
				after = append(after, named{c.EndNames(":"), *c})
				names = append(names, c.EndNames(":"))
				out.Body.Items = append(out.Body.Items, *c)
			}
			e := &edit{Action: "connect", Entity: "cable", Summary: fewNames(names, "cables"), Before: before, After: after}
			// One link is an entry about that cable, with a link to it.
			if len(out.Body.Items) == 1 {
				e.ID, e.Summary = out.Body.Items[0].ID, names[0]
			}
			return e, nil
		})
		if err != nil {
			return nil, err
		}
		ids := make([]int64, len(out.Body.Items))
		for i, c := range out.Body.Items {
			ids[i] = c.ID
		}
		s.events.ChangedAll("cable", ids)
		return out, nil
	})
}

// named is a cable with its ends as its name, for an entry of the audit log about many.
type named struct {
	Name string `json:"name"`
	model.Cable
}

// all tells whether f holds for every item.
func all[T any](items []T, f func(T) bool) bool {
	for _, it := range items {
		if !f(it) {
			return false
		}
	}
	return true
}

// fewNames names the first five of many things, for an entry of the audit log about all of them.
func fewNames(names []string, noun string) string {
	const shown = 5
	out := itoa(len(names)) + " " + noun + ": " + strings.Join(names[:min(shown, len(names))], ", ")
	if len(names) > shown {
		out += " and " + itoa(len(names)-shown) + " more"
	}
	return out
}
