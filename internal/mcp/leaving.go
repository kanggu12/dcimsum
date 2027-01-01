package mcp

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/hwparts"
	"github.com/kanggu12/dcimsum/internal/model"
)

// leavingTools are of what goes out of the door: parts and devices that go back to their maker, and devices that leave for good.
func leavingTools() []*tool {
	return []*tool{
		define("list_parts", "List the parts of a device",
			"Lists the parts collection sees in a device with maker, model, part number, serial number and firmware, those that are not well first, and what each says of itself.",
			reads, viewer, listParts),
		define("list_rmas", "List RMAs",
			"Lists the parts and devices that go back to their maker, with the step each is at, the next one, and the day the old part has to be sent back by. With rma, one of them with all of its items and notes.",
			reads, viewer, listRMAs),
		define("add_rma", "Write down an RMA",
			"Writes down that parts of a device, or the whole of it, go back to their maker. Of each serial number the model, slot and firmware are filled in from what was collected. It is a draft until step_rma says it was requested.",
			0, operator, addRMA),
		define("step_rma", "Take an RMA a step further",
			"Gives a step of an RMA its day, with what is known from then on: numbers, tracking, the serial numbers of what came. note alone writes a line down with no step. The order of the steps is in the answer.",
			0, operator, stepRMA),
		define("list_disposals", "List disposals",
			"Lists the devices that are to leave for good and those that have left: which way, when, to whom, and how many of their disks are not erased yet. With disposal, one of them with its disks.",
			reads, viewer, listDisposals),
		define("add_disposals", "Write down devices to dispose of",
			"Writes down that devices are to leave for good, each with the disks collection saw in it. The devices stay on record until finish_disposals.",
			0, operator, addDisposals),
		define("erase_disks", "Record how disks were erased",
			"Writes down what was done with the disks of a disposal, all of them or those with these serial numbers. It changes the record alone and touches no disk.",
			repeats, operator, eraseDisks),
		define("finish_disposals", "Record that devices have left",
			"Records that devices have left. Their records are deleted with their cables and what was collected of them, unless keep_devices is set; the disposals stay with what each device was.",
			destroys, operator, finishDisposals),
	}
}

type listPartsInput struct {
	Device string `json:"device" minLength:"1" doc:"The device, by name, serial number, address or id."`
}

func listParts(ctx context.Context, c *call, in *listPartsInput) (any, error) {
	list, err := c.parts(ctx, "device", in.Device)
	if err != nil {
		return nil, err
	}
	return map[string]any{"device": list.device.Name, "parts": list.parts}, nil
}

// deviceParts are the parts of a device, with the device.
type deviceParts struct {
	device device
	parts  []hwparts.Part
}

func (c *call) parts(ctx context.Context, field, name string) (*deviceParts, error) {
	d, err := c.device(ctx, field, name)
	if err != nil {
		return nil, err
	}
	var out struct {
		Parts []hwparts.Part `json:"parts"`
	}
	if err := c.get(ctx, byID("/devices", d.ID, "/parts"), nil, &out); err != nil {
		return nil, err
	}
	return &deviceParts{*d, out.Parts}, nil
}

type listRMAsInput struct {
	RMA    string `json:"rma,omitempty" doc:"One of them, by the vendor's number for the return or the case, or by its id."`
	Query  string `json:"query,omitempty" maxLength:"200" doc:"Words in the vendor, the numbers, the device, the model or a serial number."`
	State  string `json:"state,omitempty" enum:"open,closed,late" doc:"late: the old part should have been sent back by now."`
	Device string `json:"device,omitempty" doc:"Only those of this device."`
	Pages
}

// rmaNamed finds a return by one of its numbers and reads all of it.
func (c *call) rmaNamed(ctx context.Context, name string) (*model.RMA, error) {
	all, err := every[model.RMA](ctx, c, "/rmas", nil, 5000)
	if err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	r, err := pick("rma", "RMA", name, all, func(r *model.RMA) int64 { return r.ID },
		func(r *model.RMA) bool {
			return same(r.RMANumber, name) || same(r.CaseNumber, name) || same(r.Name, name)
		},
		func(r *model.RMA) string { return r.Name + " (id " + num(r.ID) + ")" })
	if err != nil {
		return nil, err
	}
	var one model.RMA
	return &one, c.get(ctx, byID("/rmas", r.ID), nil, &one)
}

func listRMAs(ctx context.Context, c *call, in *listRMAsInput) (any, error) {
	if in.RMA != "" {
		return c.rmaNamed(ctx, in.RMA)
	}
	q := query("q", in.Query, "state", in.State, "limit", num(in.size()), "offset", num(in.Offset))
	if in.Device != "" {
		d, err := c.device(ctx, "device", in.Device)
		if err != nil {
			return nil, err
		}
		q.Set("device", num(d.ID))
	}
	var page paged[model.RMA]
	if err := c.get(ctx, "/rmas", q, &page); err != nil {
		return nil, err
	}
	return &list{total: page.Total, rows: rows(page.Items), offset: in.Offset, narrow: "limit, state, device and query"}, nil
}

type addRMAInput struct {
	Vendor   string   `json:"vendor" minLength:"1" maxLength:"200" doc:"Who it goes to: the maker, or whoever supports it."`
	Device   string   `json:"device" minLength:"1" doc:"The device, by name, serial number, address or id."`
	Serials  []string `json:"serials,omitempty" maxItems:"200" doc:"The serial numbers of its parts that go back, from list_parts. Left out, the whole device goes back."`
	Kind     string   `json:"kind,omitempty" enum:"advance,repair,onsite,credit" default:"advance" doc:"advance: the new part comes first and the old one is sent back after; repair: it is sent in and comes back; onsite: somebody comes with the part; credit: it is sent in for its price."`
	Fault    string   `json:"fault,omitempty" maxLength:"10000" doc:"What is wrong."`
	Evidence string   `json:"evidence,omitempty" maxLength:"20000" doc:"What shows it: the lines of a log, a reading."`
	Contact  string   `json:"contact,omitempty" maxLength:"500" doc:"Who asks for it, with telephone and mail."`
	ShipTo   string   `json:"ship_to,omitempty" maxLength:"1000" doc:"The address that the new part goes to."`
	Spare    string   `json:"spare,omitempty" doc:"The spare part that was put in meanwhile, by its name or id: one for each item is taken out of its room."`
	Note     string   `json:"note,omitempty" maxLength:"10000" doc:"What the statement for the vendor says besides."`
}

func addRMA(ctx context.Context, c *call, in *addRMAInput) (any, error) {
	var spareID *int64
	if in.Spare != "" {
		p, err := c.spareNamed(ctx, "spare", in.Spare, "")
		if err != nil {
			return nil, err
		}
		spareID = &p.ID
	}
	list, err := c.parts(ctx, "device", in.Device)
	if err != nil {
		return nil, err
	}
	id := list.device.ID
	body := struct {
		model.RMAInput
		TakeSpares bool `json:"take_spares"`
	}{model.RMAInput{Vendor: in.Vendor, Kind: in.Kind, Contact: in.Contact, ShipTo: in.ShipTo, Note: in.Note}, spareID != nil}
	if len(in.Serials) == 0 {
		body.Items = []model.RMAItem{{DeviceID: &id, Part: hwparts.Device, Fault: in.Fault, Evidence: in.Evidence, SpareID: spareID}}
	}
	for _, s := range in.Serials {
		it := model.RMAItem{DeviceID: &id, Part: hwparts.Other, Serial: strings.TrimSpace(s), Fault: in.Fault, Evidence: in.Evidence, SpareID: spareID}
		if i := slices.IndexFunc(list.parts, func(p hwparts.Part) bool { return hwparts.Same(p.Serial, s) }); i >= 0 {
			p := list.parts[i]
			it.Part, it.Slot, it.Manufacturer, it.Model, it.PartNumber, it.Serial, it.Firmware = p.Kind, p.Slot, p.Manufacturer, p.Model, p.PartNumber, p.Serial, p.Firmware
		}
		body.Items = append(body.Items, it)
	}
	var out model.RMA
	return &out, c.post(ctx, "/rmas", body, &out)
}

type stepRMAInput struct {
	RMA        string   `json:"rma" minLength:"1" doc:"The vendor's number for the return or the case, or its id."`
	Step       string   `json:"step,omitempty" enum:"requested,approved,sent,received,closed"`
	On         string   `json:"on,omitempty" doc:"The day of it, as 2027-03-31; today when left out."`
	CaseNumber string   `json:"case_number,omitempty" maxLength:"100"`
	RMANumber  string   `json:"rma_number,omitempty" maxLength:"100"`
	ReturnDue  string   `json:"return_due,omitempty" doc:"The last day to send the old part back, as 2027-03-31."`
	Carrier    string   `json:"carrier,omitempty" maxLength:"100" doc:"Who carries what is sent or received with this step."`
	Tracking   string   `json:"tracking,omitempty" maxLength:"100"`
	NewSerials []string `json:"new_serials,omitempty" maxItems:"200" doc:"The serial numbers of what came, in the order of the items."`
	PutSpares  bool     `json:"put_spares,omitempty" doc:"With received: put back one of each spare part that was put in meanwhile."`
	Outcome    string   `json:"outcome,omitempty" enum:"replaced,repaired,credited,refused,withdrawn" doc:"With closed: how it ended."`
	Note       string   `json:"note,omitempty" maxLength:"10000" doc:"Something to write down with it."`
}

func stepRMA(ctx context.Context, c *call, in *stepRMAInput) (any, error) {
	r, err := c.rmaNamed(ctx, in.RMA)
	if err != nil {
		return nil, err
	}
	var out model.RMA
	if in.Step == "" {
		if strings.TrimSpace(in.Note) == "" {
			return nil, wrong("step", "Say which step is done, or give a note to write down.")
		}
		return &out, c.post(ctx, byID("/rmas", r.ID, "/notes"), map[string]any{"text": in.Note}, &out)
	}
	step := model.RMAStep{Step: in.Step, On: in.On, CaseNumber: in.CaseNumber, RMANumber: in.RMANumber, ReturnDue: in.ReturnDue, Carrier: in.Carrier, Tracking: in.Tracking,
		NewSerials: in.NewSerials, PutSpares: in.PutSpares, Outcome: in.Outcome, Note: in.Note}
	return &out, c.send(ctx, http.MethodPost, byID("/rmas", r.ID, "/steps"), nil, r.Version, step, &out)
}

type listDisposalsInput struct {
	Disposal string `json:"disposal,omitempty" doc:"One of them, by its device's name or its id."`
	Query    string `json:"query,omitempty" maxLength:"200" doc:"Words in the name, the model, the receiver, or the serial number of the device or of one of its disks."`
	State    string `json:"state,omitempty" enum:"open,done" doc:"open: still to leave; done: they have left."`
	From     string `json:"from,omitempty" doc:"Only those that left on this day or after it, as 2027-01-01."`
	To       string `json:"to,omitempty" doc:"Only those that left on this day or before it."`
	Pages
}

// disposalNamed finds a disposal by the name of its device, one that is still to leave first, and reads all of it.
func (c *call) disposalNamed(ctx context.Context, field, name string) (*model.Disposal, error) {
	all, err := every[model.Disposal](ctx, c, "/disposals", nil, 5000)
	if err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	open := slices.ContainsFunc(all, func(d model.Disposal) bool { return d.DoneOn == nil && same(d.Name, name) })
	d, err := pick(field, "disposal", name, all, func(d *model.Disposal) int64 { return d.ID },
		func(d *model.Disposal) bool { return same(d.Name, name) && (d.DoneOn == nil || !open) },
		func(d *model.Disposal) string { return d.Name + " (id " + num(d.ID) + ")" })
	if err != nil {
		return nil, err
	}
	var one model.Disposal
	return &one, c.get(ctx, byID("/disposals", d.ID), nil, &one)
}

func listDisposals(ctx context.Context, c *call, in *listDisposalsInput) (any, error) {
	if in.Disposal != "" {
		return c.disposalNamed(ctx, "disposal", in.Disposal)
	}
	var page paged[model.Disposal]
	if err := c.get(ctx, "/disposals", query("q", in.Query, "state", in.State, "from", in.From, "to", in.To, "limit", num(in.size()), "offset", num(in.Offset)), &page); err != nil {
		return nil, err
	}
	return &list{total: page.Total, rows: rows(page.Items), offset: in.Offset, narrow: "limit, state, from, to and query"}, nil
}

type addDisposalsInput struct {
	Devices   []string `json:"devices" minItems:"1" maxItems:"1000" doc:"The devices that are to leave, by name, serial number, address or id."`
	Way       string   `json:"way,omitempty" enum:"recycled,sold,donated,returned,destroyed,other" default:"recycled"`
	PlannedOn string   `json:"planned_on,omitempty" doc:"The day they are to leave, as 2027-03-31."`
	Receiver  string   `json:"receiver,omitempty" maxLength:"200" doc:"Who gets them."`
	Note      string   `json:"note,omitempty" maxLength:"10000"`
}

func addDisposals(ctx context.Context, c *call, in *addDisposalsInput) (any, error) {
	devs, err := c.devices(ctx, "devices", in.Devices)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(devs))
	for i, d := range devs {
		ids[i] = d.ID
	}
	body := map[string]any{"device_ids": ids, "receiver": in.Receiver, "note": in.Note}
	if in.Way != "" {
		body["way"] = in.Way
	}
	if in.PlannedOn != "" {
		body["planned_on"] = in.PlannedOn
	}
	var out paged[model.Disposal]
	if err := c.post(ctx, "/disposals/batch", body, &out); err != nil {
		return nil, err
	}
	return &list{total: int64(len(out.Items)), rows: rows(out.Items)}, nil
}

type eraseDisksInput struct {
	Disposal    string   `json:"disposal" minLength:"1" doc:"The disposal, by its device's name or its id."`
	Erased      string   `json:"erased" enum:"none,wiped,crypto,degaussed,destroyed,removed" doc:"crypto: the key it was encrypted with was thrown away; removed: it was taken out and kept."`
	Serials     []string `json:"serials,omitempty" doc:"Only the disks with these serial numbers."`
	On          string   `json:"on,omitempty" doc:"The day it was done, as 2027-03-31; today when left out."`
	By          string   `json:"by,omitempty" maxLength:"200" doc:"Who did it."`
	Certificate string   `json:"certificate,omitempty" maxLength:"200" doc:"The number of the paper that says so."`
}

func eraseDisks(ctx context.Context, c *call, in *eraseDisksInput) (any, error) {
	d, err := c.disposalNamed(ctx, "disposal", in.Disposal)
	if err != nil {
		return nil, err
	}
	if d.Disks == nil || len(*d.Disks) == 0 {
		return nil, wrong("disposal", "No disks are on record of "+d.Name+".")
	}
	disks := *d.Disks
	for _, s := range in.Serials {
		if !slices.ContainsFunc(disks, func(k model.DisposalDisk) bool { return same(k.Serial, s) }) {
			return nil, wrong("serials", d.Name+" has no disk "+s+".")
		}
	}
	for i := range disks {
		k := &disks[i]
		if len(in.Serials) > 0 && !slices.ContainsFunc(in.Serials, func(s string) bool { return same(k.Serial, s) }) {
			continue
		}
		// Something else was done with it than what is written: without a day, the server says today.
		if k.Erased != in.Erased {
			k.ErasedOn = nil
		}
		if in.On != "" {
			k.ErasedOn = &in.On
		}
		k.Erased = in.Erased
		if in.By != "" {
			k.ErasedBy = in.By
		}
		if in.Certificate != "" {
			k.Certificate = in.Certificate
		}
	}
	var out model.Disposal
	return &out, c.send(ctx, http.MethodPut, byID("/disposals", d.ID), nil, d.Version, d.DisposalInput, &out)
}

type finishDisposalsInput struct {
	Disposals   []string `json:"disposals" minItems:"1" maxItems:"1000" doc:"The disposals, by their devices' names or their ids."`
	DoneOn      string   `json:"done_on,omitempty" doc:"The day they left, as 2027-03-31; today when left out."`
	Receiver    string   `json:"receiver,omitempty" maxLength:"200" doc:"Who got them."`
	DoneBy      string   `json:"done_by,omitempty" maxLength:"200" doc:"Who handed them over."`
	Document    string   `json:"document,omitempty" maxLength:"200" doc:"The number of the paper they gave for them."`
	KeepDevices bool     `json:"keep_devices,omitempty" doc:"Leave the devices on record."`
}

func finishDisposals(ctx context.Context, c *call, in *finishDisposalsInput) (any, error) {
	var items []map[string]any
	for _, name := range in.Disposals {
		d, err := c.disposalNamed(ctx, "disposals", name)
		if err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"id": d.ID, "version": d.Version})
	}
	body := map[string]any{"items": items, "receiver": in.Receiver, "done_by": in.DoneBy, "document": in.Document, "keep_devices": in.KeepDevices, "with_cables": true}
	if in.DoneOn != "" {
		body["done_on"] = in.DoneOn
	}
	var out paged[model.Disposal]
	if err := c.post(ctx, "/disposals/finish", body, &out); err != nil {
		return nil, err
	}
	return &list{total: int64(len(out.Items)), rows: rows(out.Items)}, nil
}
