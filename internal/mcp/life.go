package mcp

import (
	"context"
	"net/http"
	"strings"
)

// lifeTools read and keep the spare parts kept in each room. The days of a device itself are fields of update_devices.
func lifeTools() []*tool {
	return []*tool{
		define("list_spares", "List spare parts",
			"Lists the spare parts kept in each room: what each is, how many there are, where they are kept, and the minimum to keep. low is set on those of which there are fewer.",
			reads, viewer, listSpares),
		define("save_spare", "Keep a spare part",
			"Starts keeping a spare part in a room, or changes one kept there: what is left out stays. quantity is the count after counting the shelf; what is taken out and put back goes through move_spares.",
			repeats, operator, saveSpare),
		define("move_spares", "Take out or put back spare parts",
			"Takes spare parts out of their room, into a device or not, or puts them back. The audit log keeps each step with the device and the note.",
			0, operator, moveSpares),
		define("delete_spare", "Stop keeping a spare part",
			"Stops keeping a spare part in a room, with its count.",
			destroys, operator, deleteSpare),
	}
}

// LifeFields are the days of a device's life, as update_devices and add_devices take them.
type LifeFields struct {
	BoughtOn        *string `json:"bought_on,omitempty" doc:"The day it was bought, as 2027-03-31; empty for none on record."`
	WarrantyEnds    *string `json:"warranty_ends,omitempty" doc:"The last day of its warranty, as 2027-03-31; empty for none on record."`
	SupportContract *string `json:"support_contract,omitempty" doc:"The support contract it is under."`
	SupportNumber   *string `json:"support_number,omitempty" doc:"The contract's number."`
}

// put writes the days given into a record as the API has it, or into a bulk edit's changes: an
// empty day is none, which a record has as null and a bulk edit as an empty text.
func (f *LifeFields) put(record map[string]any, bulk bool) {
	for name, v := range map[string]*string{"support_contract": f.SupportContract, "support_number": f.SupportNumber} {
		if v != nil {
			record[name] = strings.TrimSpace(*v)
		}
	}
	for name, v := range map[string]*string{"bought_on": f.BoughtOn, "warranty_ends": f.WarrantyEnds} {
		if v == nil {
			continue
		}
		record[name] = strings.TrimSpace(*v)
		if record[name] == "" && !bulk {
			record[name] = nil
		}
	}
}

// LifeFilter narrows list_devices by the days of the devices' lives.
type LifeFilter struct {
	WarrantyWithin int    `json:"warranty_within,omitempty" minimum:"0" maximum:"3650" doc:"Only devices whose warranty ends from today to this many days on."`
	WarrantyMonth  string `json:"warranty_month,omitempty" pattern:"^[0-9]{4}-(0[1-9]|1[0-2])$" doc:"Only devices whose warranty ends in this month, as 2027-03."`
	WarrantyEnded  bool   `json:"warranty_ended,omitempty" doc:"Only devices whose warranty has ended."`
	SupportEnded   bool   `json:"support_ended,omitempty" doc:"Only devices whose model its maker no longer supports."`
}

// matches tells whether every word of a query is in a text, in any case.
func matches(text, q string) bool {
	text = strings.ToLower(text)
	for _, w := range strings.Fields(strings.ToLower(q)) {
		if !strings.Contains(text, w) {
			return false
		}
	}
	return true
}

// spare is a spare part as the API has it.
type spare struct {
	ID           int64  `json:"id"`
	Version      int64  `json:"version"`
	RoomID       int64  `json:"room_id"`
	RoomName     string `json:"room_name"`
	SiteName     string `json:"site_name"`
	Name         string `json:"name"`
	Manufacturer string `json:"manufacturer"`
	PartNumber   string `json:"part_number"`
	Quantity     int64  `json:"quantity"`
	Minimum      int64  `json:"minimum"`
	Location     string `json:"location"`
	Description  string `json:"description"`
	Low          bool   `json:"low"`
}

// body is the part as the API takes it.
func (p *spare) body() map[string]any {
	return map[string]any{"room_id": p.RoomID, "name": p.Name, "manufacturer": p.Manufacturer, "part_number": p.PartNumber,
		"quantity": p.Quantity, "minimum": p.Minimum, "location": p.Location, "description": p.Description}
}

type listSparesInput struct {
	Query string `json:"query,omitempty" maxLength:"200" doc:"Words in the name, the maker, the part number, the place or the description."`
	Room  string `json:"room,omitempty" doc:"Room, by name, SITE/ROOM or id."`
	Low   bool   `json:"low,omitempty" doc:"Only the parts of which there are fewer than the minimum to keep."`
	// What went where is asked of the parts, as a tool of its own would be one more to choose from.
	Moves  bool   `json:"moves,omitempty" doc:"Give, in the place of the parts, when parts were taken out and put back: who, how many, into or out of which device and why, the last first. With query, of the one part it names."`
	Device string `json:"device,omitempty" doc:"With moves: only those into or out of this device, by its name or id."`
	Pages
}

// spareMoves are when parts were taken out and put back, of one part, of one device or all.
func spareMoves(ctx context.Context, c *call, in *listSparesInput) (any, error) {
	q := query("limit", num(min(in.size(), 500)))
	if strings.TrimSpace(in.Query) != "" {
		p, err := c.spareNamed(ctx, "query", in.Query, in.Room)
		if err != nil {
			return nil, err
		}
		q.Set("spare", num(p.ID))
	} else if in.Room != "" {
		r, err := c.room(ctx, "room", in.Room)
		if err != nil {
			return nil, err
		}
		q.Set("room", num(r.ID))
	}
	if in.Device != "" {
		d, err := c.device(ctx, "device", in.Device)
		if err != nil {
			return nil, err
		}
		q.Set("device", num(d.ID))
	}
	var page paged[map[string]any]
	if err := c.get(ctx, "/spares/moves", q, &page); err != nil {
		return nil, err
	}
	return &list{total: -1, rows: rows(page.Items)}, nil
}

func listSpares(ctx context.Context, c *call, in *listSparesInput) (any, error) {
	if in.Moves {
		return spareMoves(ctx, c, in)
	}
	if in.Device != "" {
		return nil, wrong("device", "A device narrows the moves of parts: say moves too.")
	}
	q := query("q", in.Query, "low", yes(in.Low), "limit", num(in.size()), "offset", num(in.Offset))
	if in.Room != "" {
		r, err := c.room(ctx, "room", in.Room)
		if err != nil {
			return nil, err
		}
		q.Set("room", num(r.ID))
	}
	var page paged[spare]
	if err := c.get(ctx, "/spares", q, &page); err != nil {
		return nil, err
	}
	return &list{total: page.Total, rows: rows(page.Items), offset: in.Offset, narrow: "limit, room, low and query"}, nil
}

// spareNamed finds a spare part by its name or id, in a room or in any.
func (c *call) spareNamed(ctx context.Context, field, name, roomName string) (*spare, error) {
	q := query("limit", "5000")
	if roomName != "" {
		r, err := c.room(ctx, "room", roomName)
		if err != nil {
			return nil, err
		}
		q.Set("room", num(r.ID))
	}
	var page paged[spare]
	if err := c.get(ctx, "/spares", q, &page); err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	return pick(field, "spare part", name, page.Items, func(p *spare) int64 { return p.ID },
		func(p *spare) bool { return same(p.Name, name) },
		func(p *spare) string { return p.RoomName + "/" + p.Name })
}

type saveSpareInput struct {
	Name         string  `json:"name" minLength:"1" doc:"The part, by its name or id. A name no part of the room has starts a new one."`
	Room         string  `json:"room,omitempty" doc:"Its room, by name, SITE/ROOM or id: needed for a new part, and where two rooms keep one of the name."`
	Rename       *string `json:"rename,omitempty" minLength:"1" doc:"A new name for it."`
	Manufacturer *string `json:"manufacturer,omitempty"`
	PartNumber   *string `json:"part_number,omitempty" doc:"Its model or part number."`
	Quantity     *int64  `json:"quantity,omitempty" minimum:"0" doc:"How many there are, after counting them."`
	Minimum      *int64  `json:"minimum,omitempty" minimum:"0" doc:"The minimum to keep; 0 for no minimum."`
	Location     *string `json:"location,omitempty" doc:"Where in the room they are kept."`
	Description  *string `json:"description,omitempty"`
}

func saveSpare(ctx context.Context, c *call, in *saveSpareInput) (any, error) {
	var p *spare
	var err error
	isNew := false
	if in.Room == "" {
		// Without a room only a part that is kept already can be meant.
		if p, err = c.spareNamed(ctx, "name", in.Name, ""); err != nil {
			return nil, err
		}
	} else {
		r, err := c.room(ctx, "room", in.Room)
		if err != nil {
			return nil, err
		}
		var page paged[spare]
		if err := c.get(ctx, "/spares", query("room", num(r.ID), "limit", "5000"), &page); err != nil {
			return nil, err
		}
		name := strings.TrimSpace(in.Name)
		for i := range page.Items {
			if same(page.Items[i].Name, name) || num(page.Items[i].ID) == name {
				p = &page.Items[i]
			}
		}
		// A part the room does not keep yet is a new one, which needs its count.
		if p == nil {
			if in.Quantity == nil {
				return nil, wrong("quantity", "The room keeps no part "+name+": a new one needs its count.")
			}
			p, isNew = &spare{RoomID: r.ID, Name: name}, true
		}
	}
	for _, f := range []struct {
		to *string
		v  *string
	}{{&p.Name, in.Rename}, {&p.Manufacturer, in.Manufacturer}, {&p.PartNumber, in.PartNumber}, {&p.Location, in.Location}, {&p.Description, in.Description}} {
		if f.v != nil {
			*f.to = *f.v
		}
	}
	if in.Quantity != nil {
		p.Quantity = *in.Quantity
	}
	if in.Minimum != nil {
		p.Minimum = *in.Minimum
	}
	var out spare
	if isNew {
		err = c.post(ctx, "/spares", p.body(), &out)
	} else {
		err = c.send(ctx, http.MethodPut, byID("/spares", p.ID), nil, p.Version, p.body(), &out)
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

type moveSparesInput struct {
	Name   string `json:"name" minLength:"1" doc:"The part, by its name or id."`
	Room   string `json:"room,omitempty" doc:"Its room, where two rooms keep one of the name."`
	Way    string `json:"way" enum:"take,put" doc:"take out of the room, or put back into it."`
	Count  int64  `json:"count,omitempty" minimum:"1" maximum:"10000" default:"1" doc:"How many; 1 when left out."`
	Device string `json:"device,omitempty" doc:"The device they went into or came out of, by name or id."`
	Note   string `json:"note,omitempty" maxLength:"500" doc:"Why, in a few words, for the audit log."`
}

func moveSpares(ctx context.Context, c *call, in *moveSparesInput) (any, error) {
	p, err := c.spareNamed(ctx, "name", in.Name, in.Room)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"count": max(in.Count, 1), "note": in.Note}
	if in.Device != "" {
		d, err := c.device(ctx, "device", in.Device)
		if err != nil {
			return nil, err
		}
		body["device_id"] = d.ID
	}
	var out spare
	if err := c.post(ctx, byID("/spares", p.ID, "/"+in.Way), body, &out); err != nil {
		return nil, err
	}
	return out, nil
}

type deleteSpareInput struct {
	Name string `json:"name" minLength:"1" doc:"The part, by its name or id."`
	Room string `json:"room,omitempty" doc:"Its room, where two rooms keep one of the name."`
}

func deleteSpare(ctx context.Context, c *call, in *deleteSpareInput) (any, error) {
	p, err := c.spareNamed(ctx, "name", in.Name, in.Room)
	if err != nil {
		return nil, err
	}
	if err := c.send(ctx, http.MethodDelete, byID("/spares", p.ID), nil, p.Version, nil, nil); err != nil {
		return nil, err
	}
	return map[string]any{"deleted": p.Name, "room": p.RoomName}, nil
}
