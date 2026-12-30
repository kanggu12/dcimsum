package mcp

import (
	"context"
	"net/http"
	"strings"
)

// firmwareTools list the versions of the firmware there are, and say which one is wanted.
func firmwareTools() []*tool {
	return []*tool{
		define("list_firmware", "List firmware versions",
			"Lists the firmware versions there are of each model of server, BMC, switch, network card, GPU, RAID controller and disk, the oldest first, with how many devices have each, and the baseline: the version that is wanted. differ counts the devices that have another one. With devices it lists the devices instead, a row for each version of a part: with differ too that is what has to be updated.",
			reads, viewer, listFirmware),
		define("save_firmware_baseline", "Set the firmware baseline of a model",
			"Says which firmware version is wanted on all parts of a model, or changes what was said: what is left out stays as it was. With tell every device that has another version has an issue. With forget there is no baseline any more. Nothing is written to a device.",
			repeats, operator, saveFirmwareBaseline),
	}
}

// firmwareWant is a baseline, as the API has it.
type firmwareWant struct {
	ID           int64  `json:"id,omitempty"`
	Version      int64  `json:"version,omitempty"`
	Part         string `json:"part"`
	Manufacturer string `json:"manufacturer"`
	Model        string `json:"model"`
	Firmware     string `json:"firmware"`
	Rule         string `json:"rule"`
	Note         string `json:"note,omitempty"`
	URL          string `json:"url,omitempty"`
	Tell         bool   `json:"tell"`
}

// firmwareModel is the firmware of a model.
type firmwareModel struct {
	Part         string `json:"part"`
	Manufacturer string `json:"manufacturer"`
	Model        string `json:"model"`
	Devices      int64  `json:"devices"`
	Parts        int64  `json:"parts"`
	Differ       int64  `json:"differ"`
	Versions     []struct {
		Version string `json:"version"`
		Devices int64  `json:"devices"`
		Parts   int64  `json:"parts"`
		Differs bool   `json:"differs,omitempty"`
		Wanted  bool   `json:"wanted,omitempty"`
	} `json:"versions"`
	Want *firmwareWant `json:"baseline,omitempty"`
}

// firmwareDevice is a version of a device's parts.
type firmwareDevice struct {
	DeviceID     int64    `json:"device_id"`
	DeviceName   string   `json:"device_name"`
	RoomName     string   `json:"room_name,omitempty"`
	RackName     string   `json:"rack_name,omitempty"`
	PositionU    *int64   `json:"position_u,omitempty"`
	Part         string   `json:"part"`
	Manufacturer string   `json:"manufacturer"`
	Model        string   `json:"model"`
	Slots        []string `json:"slots,omitempty"`
	Version      string   `json:"version"`
	Wanted       string   `json:"baseline,omitempty"`
	Rule         string   `json:"rule,omitempty"`
	Differs      bool     `json:"differs,omitempty"`
}

type listFirmwareInput struct {
	Query   string `json:"query,omitempty" maxLength:"200" doc:"Words in the maker and the model; with devices also in the device, its rack and the version."`
	Part    string `json:"part,omitempty" enum:"bios,bmc,system,nic,gpu,raid,disk" doc:"bios and bmc of a server, system for a switch, a PDU or a UPS itself, nic, gpu, raid for a RAID controller, disk."`
	Differ  bool   `json:"differ,omitempty" doc:"Only what has another version than the baseline."`
	Devices bool   `json:"devices,omitempty" doc:"List the devices instead of the models."`
	Model   string `json:"model,omitempty" doc:"With devices: only the parts of this model, as the list of models names it."`
	Version string `json:"version,omitempty" doc:"With devices: only the parts with this version."`
	Device  string `json:"device,omitempty" doc:"With devices: only this one, by name or id."`
	Room    string `json:"room,omitempty" doc:"With devices: only those in this room, by name, SITE/ROOM or id."`
	Pages
}

func listFirmware(ctx context.Context, c *call, in *listFirmwareInput) (any, error) {
	q := query("q", in.Query, "part", in.Part, "differ", yes(in.Differ), "limit", num(in.size()), "offset", num(in.Offset))
	if !in.Devices {
		// An answer about all models to a question about one device would be taken for that of the device.
		for _, f := range [][2]string{{"model", in.Model}, {"version", in.Version}, {"device", in.Device}, {"room", in.Room}} {
			if f[1] != "" {
				return nil, wrong(f[0], "This narrows the list of devices: say devices too.")
			}
		}
		// The API calls the baseline want.
		var page paged[struct {
			firmwareModel
			Want *firmwareWant `json:"want"`
		}]
		if err := c.get(ctx, "/firmware", q, &page); err != nil {
			return nil, err
		}
		out := make([]firmwareModel, len(page.Items))
		for i, m := range page.Items {
			out[i] = m.firmwareModel
			out[i].Want = m.Want
		}
		return &list{total: page.Total, rows: rows(out), offset: in.Offset, narrow: "limit, part, differ and query"}, nil
	}
	for k, v := range query("model", in.Model, "version", in.Version) {
		q[k] = v
	}
	if in.Device != "" {
		d, err := c.device(ctx, "device", in.Device)
		if err != nil {
			return nil, err
		}
		q.Set("device", num(d.ID))
	}
	if in.Room != "" {
		r, err := c.room(ctx, "room", in.Room)
		if err != nil {
			return nil, err
		}
		q.Set("room", num(r.ID))
	}
	var page paged[struct {
		firmwareDevice
		Wanted string `json:"wanted"`
	}]
	if err := c.get(ctx, "/firmware/devices", q, &page); err != nil {
		return nil, err
	}
	out := make([]firmwareDevice, len(page.Items))
	for i, d := range page.Items {
		out[i] = d.firmwareDevice
		out[i].Wanted = d.Wanted
	}
	return &list{total: page.Total, rows: rows(out), offset: in.Offset, narrow: "limit, part, model, version, room, differ and query"}, nil
}

type saveFirmwareInput struct {
	Part         string  `json:"part" enum:"bios,bmc,system,nic,gpu,raid,disk" doc:"What has the firmware, as list_firmware says."`
	Model        string  `json:"model" minLength:"1" doc:"The model, as list_firmware names it."`
	Manufacturer string  `json:"manufacturer,omitempty" doc:"Its maker, where two makers have a model of the name."`
	Firmware     *string `json:"firmware,omitempty" minLength:"1" doc:"The wanted version, as list_firmware writes it. Needed for a model that has no baseline yet."`
	Rule         *string `json:"rule,omitempty" enum:"exact,least" doc:"least: this version or a newer one, which a new baseline is unless said otherwise. exact: this version alone."`
	Note         *string `json:"note,omitempty"`
	URL          *string `json:"url,omitempty" doc:"Where the maker has it; empty for none."`
	Tell         *bool   `json:"tell,omitempty" doc:"Whether every device with another version has an issue."`
	Forget       bool    `json:"forget,omitempty" doc:"Take the baseline away."`
}

func saveFirmwareBaseline(ctx context.Context, c *call, in *saveFirmwareInput) (any, error) {
	name := strings.TrimSpace(in.Model)
	var page paged[struct {
		firmwareModel
		Want *firmwareWant `json:"want"`
	}]
	if err := c.get(ctx, "/firmware", query("part", in.Part, "limit", "5000"), &page); err != nil {
		return nil, err
	}
	var found []int
	for i, m := range page.Items {
		if m.Model != "" && same(m.Model, name) && (in.Manufacturer == "" || same(m.Manufacturer, strings.TrimSpace(in.Manufacturer))) {
			found = append(found, i)
		}
	}
	switch {
	case len(found) == 0:
		return nil, wrong("model", "No "+in.Part+" of the model "+name+" is here. list_firmware lists the models there are.")
	case len(found) > 1:
		return nil, wrong("manufacturer", "Two makers have a model "+name+": say which.")
	}
	m := page.Items[found[0]]
	if in.Forget {
		if m.Want == nil {
			return nil, wrong("forget", m.Model+" has no baseline.")
		}
		if err := c.send(ctx, http.MethodDelete, byID("/firmware/wants", m.Want.ID), nil, m.Want.Version, nil, nil); err != nil {
			return nil, err
		}
		return map[string]any{"forgotten": m.Want}, nil
	}
	w := firmwareWant{Part: m.Part, Manufacturer: m.Manufacturer, Model: m.Model, Rule: "least"}
	if m.Want != nil {
		w = *m.Want
	} else if in.Firmware == nil {
		return nil, wrong("firmware", m.Model+" has no baseline yet: a new one needs its version.")
	}
	for _, f := range []struct{ to, v *string }{{&w.Firmware, in.Firmware}, {&w.Rule, in.Rule}, {&w.Note, in.Note}, {&w.URL, in.URL}} {
		if f.v != nil {
			*f.to = *f.v
		}
	}
	if in.Tell != nil {
		w.Tell = *in.Tell
	}
	id, version := w.ID, w.Version
	// The API counts these itself.
	w.ID, w.Version = 0, 0
	var out firmwareWant
	var err error
	if m.Want == nil {
		err = c.post(ctx, "/firmware/wants", w, &out)
	} else {
		err = c.send(ctx, http.MethodPut, byID("/firmware/wants", id), nil, version, w, &out)
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}
