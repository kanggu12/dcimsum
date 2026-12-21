package mcp

import (
	"context"
	"net/url"
)

// patchTools follow cables through patch panels.
func patchTools() []*tool {
	return []*tool{
		define("follow_cable", "Follow a cable",
			"Follows the cable in a device's port, or a cable by its id, through patch panels (front port N to rear port N) to the port at its far end. start and end say why the way stops: device (a device's port), open (the other end is not on record), loose (a paired port with no cable), unpaired (a panel without paired ports) or loop (back at a cable it went through).",
			reads, viewer, followCable),
	}
}

type followInput struct {
	Device string `json:"device,omitempty" doc:"The device whose port the way starts at, by name or id; with port."`
	Port   string `json:"port,omitempty" doc:"The port, in any spelling of its name."`
	Cable  int64  `json:"cable,omitempty" doc:"Or a cable by its id, from list_cables or trace_cables: its whole way."`
}

// tracedEnd is an end of a cable of a way, as the API has it.
type tracedEnd struct {
	DeviceName string `json:"device_name"`
	Port       string `json:"port"`
	RackName   string `json:"rack_name"`
	RoomName   string `json:"room_name"`
}

// at writes an end as people say it, with where its device is.
func (e *tracedEnd) at() string {
	if e == nil {
		return "not on record"
	}
	s := e.DeviceName + " " + e.Port
	if e.RackName != "" {
		s += " (" + e.RoomName + " " + e.RackName + ")"
	}
	return s
}

func followCable(ctx context.Context, c *call, in *followInput) (any, error) {
	var path string
	var q url.Values
	switch {
	case in.Cable > 0 && in.Device == "":
		path = byID("/cables", in.Cable, "/trace")
	case in.Cable == 0 && in.Device != "" && in.Port != "":
		d, err := c.device(ctx, "device", in.Device)
		if err != nil {
			return nil, err
		}
		path, q = byID("/devices", d.ID, "/trace"), query("port", in.Port)
	default:
		return nil, wrong("device", "give a device and its port, or a cable")
	}
	var t struct {
		Hops []struct {
			Cable struct {
				ID      int64    `json:"id"`
				Kind    string   `json:"kind"`
				Status  string   `json:"status"`
				Label   string   `json:"label"`
				LengthM *float64 `json:"length_m"`
			} `json:"cable"`
			From *tracedEnd `json:"from"`
			To   *tracedEnd `json:"to"`
		} `json:"hops"`
		Start   string   `json:"start"`
		End     string   `json:"end"`
		LengthM *float64 `json:"length_m"`
	}
	if err := c.get(ctx, path, q, &t); err != nil {
		return nil, err
	}
	type hop struct {
		From    string   `json:"from"`
		To      string   `json:"to"`
		CableID int64    `json:"cable_id"`
		Label   string   `json:"label,omitempty"`
		Kind    string   `json:"kind"`
		Status  string   `json:"status"`
		LengthM *float64 `json:"length_m,omitempty"`
	}
	hops := make([]hop, len(t.Hops))
	for i, h := range t.Hops {
		hops[i] = hop{From: h.From.at(), To: h.To.at(), CableID: h.Cable.ID, Label: h.Cable.Label, Kind: h.Cable.Kind, Status: h.Cable.Status, LengthM: h.Cable.LengthM}
	}
	return struct {
		Hops    []hop    `json:"hops"`
		Start   string   `json:"start"`
		End     string   `json:"end"`
		LengthM *float64 `json:"length_m,omitempty"`
	}{hops, t.Start, t.End, t.LengthM}, nil
}
