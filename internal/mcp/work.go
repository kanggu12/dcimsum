package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/series"
)

// workTools plan work at the racks in steps and mark the steps done, which makes their changes in
// the records as the API does.
func workTools() []*tool {
	return []*tool{
		define("list_work_orders", "List work orders",
			"Lists work orders: those to be done first, the soonest first, with how many of their steps are done and the racks they are at.",
			reads, viewer, listWorkOrders),
		define("get_work_order", "Get a work order",
			"Gets a work order with its steps in order, and for each step what changed in the records since it was planned.",
			reads, viewer, getWorkOrder),
		define("add_work_order", "Add a work order",
			"Adds a work order, with its steps when they are given. Steps are planned against the records as they are now and change nothing until each is marked done.",
			0, operator, addWorkOrder),
		define("update_work_order", "Change a work order",
			"Changes a work order's title, state, assignee, time, ticket or notes; what is not given stays. State done or called_off ends it.",
			repeats, operator, updateWorkOrder),
		define("open_work_ticket", "Open a ticket for a work order",
			"Opens a ticket for a work order in the Jira or the ServiceNow of an alert channel, and links the two. A work order with a ticket gets no other; one there is is linked with update_work_order and its key as ticket_url.",
			outside, operator, openWorkTicket),
		define("add_work_step", "Add a step to a work order",
			"Plans one more step at the end of a work order, or with count that many install steps. A cable may go to a device that an install step of the work order puts in. A move to another rack says which cables the device has (plugged); cables plans the steps that disconnect them before it and connect them again after it.",
			0, operator, addWorkStep),
		define("write_work_step", "Change the words of a step",
			"Changes the words of a step that is not done, and nothing else of it. A box of a checklist in them is ticked with - [x] in the place of - [ ].",
			repeats, operator, writeWorkStep),
		define("do_work_step", "Mark a step done",
			"Marks a step of a work order done, which makes its change in the records: moves or takes out the device, puts in the new one, connects or disconnects the cable. When the records changed since the step was planned, nothing is done and the answer says what changed; anyway does it all the same.",
			destroys, operator, doWorkStep),
		define("undo_work_step", "Take back a step that is done",
			"Takes back a step of a work order that is done: a note is marked not done, a move puts its device back where it stood, and a connect deletes the cable it made, while the records are as the step left them (undoable in get_work_order says so). Any other step is changed back by hand.",
			destroys, operator, undoWorkStep),
	}
}

// workRow is a work order in an answer.
type workRow struct {
	ID       int64  `json:"id"`
	Version  int64  `json:"version"`
	Title    string `json:"title"`
	Kind     string `json:"kind"`
	State    string `json:"state"`
	Assignee string `json:"assignee"`
	From     string `json:"from"`
	To       string `json:"to"`
	Window   string `json:"window"`
	Ticket   string `json:"ticket_url"`
	// TicketNow is that ticket with its state, when it is in the system of an alert channel.
	TicketNow *ticketRow `json:"ticket"`
	Notes     string     `json:"notes"`
	StepCount int64      `json:"step_count"`
	StepsDone int64      `json:"steps_done"`
	Racks     []rackRef  `json:"racks"`
	Steps     []stepRow  `json:"steps,omitempty"`
	// What the API calls them, read and not sent on.
	AssigneeID  *int64  `json:"assignee_id"`
	QuietTimeID *int64  `json:"quiet_time_id"`
	StartsAt    *string `json:"starts_at"`
	EndsAt      *string `json:"ends_at"`
}

// rackRef is a rack by its name.
type rackRef struct {
	Name string `json:"name"`
}

// stepRow is a step in an answer.
type stepRow struct {
	ID           int64  `json:"id"`
	Version      int64  `json:"version"`
	Seq          int64  `json:"seq"`
	Kind         string `json:"kind"`
	Subject      string `json:"subject"`
	Text         string `json:"text"`
	DeleteRecord bool   `json:"delete_record"`
	Cables       int64  `json:"cables"`
	From         *place `json:"from"`
	To           *place `json:"to"`
	DoneAt       string `json:"done_at"`
	DoneBy       string `json:"done_by"`
	Undoable     bool   `json:"undoable"`
	Plugged      []struct {
		Kind string `json:"kind"`
		Port string `json:"port"`
		To   string `json:"to"`
	} `json:"plugged,omitempty"`
	WaitsFor []struct {
		ID   int64  `json:"-"`
		Seq  int64  `json:"seq"`
		Name string `json:"name"`
	} `json:"waits_for,omitempty"`
	Changes []struct {
		Code   string `json:"code"`
		Detail string `json:"detail"`
	} `json:"changes"`
}

// place is where a device stands or goes.
type place struct {
	RackName  string `json:"rack_name"`
	PositionU *int64 `json:"position_u"`
}

// shown is the row as it is answered: what the API calls them is left out.
func (w *workRow) shown() map[string]any {
	out := map[string]any{"id": w.ID, "title": w.Title, "kind": w.Kind, "state": w.State, "assignee": w.Assignee, "from": w.From, "to": w.To,
		"window": w.Window, "ticket_url": w.Ticket, "notes": w.Notes, "steps_done": w.StepsDone, "step_count": w.StepCount}
	var racks []string
	for _, r := range w.Racks {
		racks = append(racks, r.Name)
	}
	out["racks"] = racks
	if w.TicketNow != nil {
		out["ticket"] = w.TicketNow
	}
	if w.Steps != nil {
		out["steps"] = w.Steps
	}
	return out
}

type listWorkOrdersInput struct {
	State string `json:"state,omitempty" enum:"draft,planned,under_way,done,called_off"`
	Open  bool   `json:"open,omitempty" doc:"Only those still to be done: neither done nor called off."`
	Mine  bool   `json:"mine,omitempty" doc:"Only those of the user the token is of."`
	Rack  string `json:"rack,omitempty" doc:"Only those with a step at this rack, by name, ROOM/RACK or id."`
	Query string `json:"query,omitempty" maxLength:"200" doc:"Words in the title, the ticket's address or the notes."`
	Pages
}

func listWorkOrders(ctx context.Context, c *call, in *listWorkOrdersInput) (any, error) {
	var rack int64
	if in.Rack != "" {
		r, err := c.rack(ctx, "rack", in.Rack)
		if err != nil {
			return nil, err
		}
		rack = r.ID
	}
	var page paged[workRow]
	if err := c.get(ctx, "/work-orders", query("state", in.State, "open", yes(in.Open), "mine", yes(in.Mine), "rack", num(rack), "q", in.Query,
		"limit", num(in.size()), "offset", num(in.Offset)), &page); err != nil {
		return nil, err
	}
	out := make([]map[string]any, len(page.Items))
	for i := range page.Items {
		out[i] = page.Items[i].shown()
	}
	return &list{total: page.Total, rows: rows(out), offset: in.Offset, narrow: "state, open, mine, rack and query"}, nil
}

type getWorkOrderInput struct {
	WorkOrder int64 `json:"work_order" minimum:"1" doc:"The work order's id, from list_work_orders."`
}

func getWorkOrder(ctx context.Context, c *call, in *getWorkOrderInput) (any, error) {
	var w workRow
	if err := c.get(ctx, byID("/work-orders", in.WorkOrder), nil, &w); err != nil {
		return nil, err
	}
	return w.shown(), nil
}

// StepFields is a step as a tool takes it: things by their names.
type StepFields struct {
	Kind      string  `json:"kind" enum:"move,install,remove,connect,disconnect,note"`
	Text      string  `json:"text,omitempty" maxLength:"10000" doc:"note: what is to be done. Any other: words that go with it."`
	Device    string  `json:"device,omitempty" doc:"move, remove, connect, disconnect: the device, by name or id. connect: also one that an install step of the same work order puts in, by its name."`
	Rack      string  `json:"rack,omitempty" doc:"move, install: the rack it goes to, by name, ROOM/RACK or id."`
	PositionU int64   `json:"position_u,omitempty" minimum:"1" maximum:"100" doc:"move, install: the lowest unit it takes there."`
	Rear      bool    `json:"rear,omitempty" doc:"move, install: mounted from the rear."`
	Delete    bool    `json:"delete_record,omitempty" doc:"remove: delete its record too. Without it the device stays on record, offline and in no rack, without its cables."`
	Cables    bool    `json:"cables,omitempty" doc:"move to another rack: also plan steps that disconnect the cables of the device before it and connect them again after it, a power cable to a free outlet of a PDU of the new rack, or with its far end left open where there is none."`
	Name      string  `json:"name,omitempty" maxLength:"100" doc:"install: the new device's name; the first one's with count."`
	Count     int64   `json:"count,omitempty" minimum:"1" maximum:"500" doc:"install: how many devices, a step each: their names count on from the first and each goes over the one before it. 1 when left out."`
	HeightU   int64   `json:"height_u,omitempty" minimum:"0" maximum:"100" doc:"install: how many units it takes; 1 when left out."`
	Is        string  `json:"device_kind,omitempty" enum:"server,switch,storage,pdu,patch_panel,ups,cooling,sensor,other" doc:"install: what it is; a server when left out."`
	Status    string  `json:"device_status,omitempty" enum:"active,planned,staged,offline,decommissioning,failed" doc:"install: the status it gets when it is put in; active when left out."`
	Model     string  `json:"model,omitempty" maxLength:"255" doc:"install: its model."`
	Serial    string  `json:"serial,omitempty" maxLength:"255" doc:"install: its serial number."`
	Port      string  `json:"port,omitempty" maxLength:"100" doc:"connect: the port of device. disconnect: the port the cable is in."`
	ToDevice  string  `json:"to_device,omitempty" doc:"connect: the device at the other end, as device; left out for a cable whose other end is not on record."`
	ToPort    string  `json:"to_port,omitempty" maxLength:"100" doc:"connect: its port."`
	CableKind string  `json:"cable_kind,omitempty" enum:"copper,fiber,dac,aoc,infiniband,power,other" doc:"connect: left out, power when an end is in an outlet of a PDU or a UPS, and copper for others."`
	Label     string  `json:"label,omitempty" maxLength:"100" doc:"connect: the cable's label."`
	LengthM   float64 `json:"length_m,omitempty" minimum:"0" doc:"connect: how long the cable is, in meters."`
}

// puts are the devices that install steps put in, by their names in lower case, with the id of the
// step once it is planned: 0 for one that is about to be.
type puts map[string]int64

// add keeps the devices an install step as the API takes it puts in.
func (p puts) add(body map[string]any, id int64) {
	if d, ok := body["device"].(map[string]any); ok {
		p[strings.ToLower(strings.TrimSpace(d["name"].(string)))] = id
	}
}

// bodies are the steps as the API takes them: one, or with count that many install steps. in is
// what the install steps of the work order put in, which the ends of a cable may be at; an end at
// one that is not planned yet has the name of it under step, for whoever plans it to fill in.
func (s *StepFields) bodies(ctx context.Context, c *call, field string, in puts) ([]map[string]any, error) {
	body, err := s.body(ctx, c, field, in)
	if err != nil {
		return nil, err
	}
	d, _ := body["device"].(map[string]any)
	if d == nil || s.Count <= 1 {
		return []map[string]any{body}, nil
	}
	if s.Serial != "" {
		return nil, wrong(field+"serial", "A serial number is of one device: leave it out with count.")
	}
	out := make([]map[string]any, s.Count)
	for i, name := range series.Names(strings.TrimSpace(s.Name), int(s.Count)) {
		one := map[string]any{}
		for k, v := range d {
			one[k] = v
		}
		one["name"] = name
		one["position_u"] = s.PositionU + int64(i)*max(1, d["height_u"].(int64))
		out[i] = map[string]any{"kind": body["kind"], "text": body["text"], "device": one}
	}
	return out, nil
}

// body is the step as the API takes it.
func (s *StepFields) body(ctx context.Context, c *call, field string, in puts) (map[string]any, error) {
	face := "front"
	if s.Rear {
		face = "rear"
	}
	out := map[string]any{"kind": s.Kind, "text": s.Text}
	need := func(v, name string) error {
		if strings.TrimSpace(v) == "" {
			return wrong(field+name, "A "+s.Kind+" step needs "+name+".")
		}
		return nil
	}
	deviceID := func() (int64, error) {
		if err := need(s.Device, "device"); err != nil {
			return 0, err
		}
		d, err := c.device(ctx, field+"device", s.Device)
		if err != nil {
			return 0, err
		}
		return d.ID, nil
	}
	rackID := func() (int64, error) {
		if err := need(s.Rack, "rack"); err != nil {
			return 0, err
		}
		r, err := c.rack(ctx, field+"rack", s.Rack)
		if err != nil {
			return 0, err
		}
		return r.ID, nil
	}
	switch s.Kind {
	case "note":
		if err := need(s.Text, "text"); err != nil {
			return nil, err
		}
	case "move", "remove":
		id, err := deviceID()
		if err != nil {
			return nil, err
		}
		out["device_id"] = id
		if s.Kind == "remove" {
			out["delete_record"] = s.Delete
			break
		}
		if out["rack_id"], err = rackID(); err != nil {
			return nil, err
		}
		out["position_u"], out["face"] = s.PositionU, face
	case "install":
		if err := need(s.Name, "name"); err != nil {
			return nil, err
		}
		rack, err := rackID()
		if err != nil {
			return nil, err
		}
		height := s.HeightU
		if height == 0 {
			height = 1
		}
		out["device"] = map[string]any{"name": s.Name, "kind": orElse(s.Is, "server"), "status": orElse(s.Status, "active"), "rack_id": rack, "position_u": s.PositionU,
			"height_u": height, "face": face, "recorded_model": s.Model, "recorded_serial": s.Serial}
	case "connect":
		if err := need(s.Device, "device"); err != nil {
			return nil, err
		}
		if err := need(s.Port, "port"); err != nil {
			return nil, err
		}
		// end is a port of a device on record, or of one that an install step puts in.
		end := func(name, device, port string) (map[string]any, error) {
			if id, ok := in[strings.ToLower(strings.TrimSpace(device))]; ok {
				if id == 0 {
					return map[string]any{"step": strings.ToLower(strings.TrimSpace(device)), "port": port}, nil
				}
				return map[string]any{"step_id": id, "port": port}, nil
			}
			d, err := c.device(ctx, field+name, device)
			if err != nil {
				return nil, err
			}
			return map[string]any{"device_id": d.ID, "port": port}, nil
		}
		cable := map[string]any{"label": s.Label}
		if s.CableKind != "" {
			cable["kind"] = s.CableKind
		}
		if s.LengthM > 0 {
			cable["length_m"] = s.LengthM
		}
		var err error
		if cable["a"], err = end("device", s.Device, s.Port); err != nil {
			return nil, err
		}
		if s.ToDevice != "" {
			if cable["b"], err = end("to_device", s.ToDevice, s.ToPort); err != nil {
				return nil, err
			}
		}
		out["cable"] = cable
	case "disconnect":
		id, err := deviceID()
		if err != nil {
			return nil, err
		}
		if err := need(s.Port, "port"); err != nil {
			return nil, err
		}
		var page paged[struct {
			ID int64   `json:"id"`
			A  cableAt `json:"a"`
			B  cableAt `json:"b"`
		}]
		if err := c.get(ctx, "/cables", query("device_id", num(id), "limit", "10000"), &page); err != nil {
			return nil, err
		}
		for _, x := range page.Items {
			for _, e := range []cableAt{x.A, x.B} {
				if e.DeviceID == id && same(e.Port, s.Port) {
					out["cable_id"] = x.ID
				}
			}
		}
		if out["cable_id"] == nil {
			return nil, wrong(field+"port", "There is no cable on record in port "+s.Port+" of "+s.Device+".")
		}
	}
	return out, nil
}

// cableAt is an end of a cable.
type cableAt struct {
	DeviceID int64  `json:"device_id"`
	Port     string `json:"port"`
}

// orElse is s, or what stands for it when it is empty.
func orElse(s, otherwise string) string {
	if s == "" {
		return otherwise
	}
	return s
}

// WorkFields are what a work order has that a tool sets.
type WorkFields struct {
	Kind     string `json:"kind,omitempty" enum:"move,install,remove,other"`
	State    string `json:"state,omitempty" enum:"draft,planned,under_way,done,called_off"`
	Assignee string `json:"assignee,omitempty" doc:"The operator or admin who does it, by username or name; none to give it to nobody."`
	At       string `json:"at,omitempty" doc:"When it is done: a time as 2026-12-24T18:00:00+09:00, or how far ahead as 2h or 3d; none for no time."`
	Until    string `json:"until,omitempty" doc:"Until when, the same way, counted from at."`
	Window   int64  `json:"window,omitempty" minimum:"0" doc:"The id of the maintenance window it is done in, from list_maintenance. A time given by at takes its place."`
	Ticket   string `json:"ticket_url,omitempty" maxLength:"2000" doc:"The address of its ticket in another system, or the key of one in the Jira or the ServiceNow of an alert channel, as OPS-231: its state is then shown."`
	Notes    string `json:"notes,omitempty" maxLength:"10000"`
}

// apply puts the fields that were given on a work order as the API takes it.
func (f *WorkFields) apply(ctx context.Context, c *call, given map[string]bool, body map[string]any) error {
	for _, k := range []string{"kind", "state", "notes"} {
		if given[k] {
			body[k] = map[string]string{"kind": f.Kind, "state": f.State, "notes": f.Notes}[k]
		}
	}
	if given["ticket_url"] {
		body["ticket_url"] = f.Ticket
	}
	if given["assignee"] {
		body["assignee_id"] = nil
		if f.Assignee != "" && f.Assignee != "none" {
			var page paged[struct {
				ID       int64  `json:"id"`
				Username string `json:"username"`
				Name     string `json:"name"`
			}]
			if err := c.get(ctx, "/work-orders/people", nil, &page); err != nil {
				return err
			}
			for _, p := range page.Items {
				if same(p.Username, f.Assignee) || same(p.Name, f.Assignee) {
					body["assignee_id"] = p.ID
				}
			}
			if body["assignee_id"] == nil {
				return wrong("assignee", "There is no operator or admin "+f.Assignee+" to give it to.")
			}
		}
	}
	if given["window"] {
		body["quiet_time_id"], body["starts_at"], body["ends_at"] = nil, nil, nil
		if f.Window > 0 {
			body["quiet_time_id"] = f.Window
		}
	}
	if given["at"] || given["until"] {
		body["quiet_time_id"] = nil
		start := time.Now()
		if given["at"] {
			body["starts_at"], body["ends_at"] = nil, nil
			if f.At != "" && f.At != "none" {
				t, err := moment("at", f.At, start, true)
				if err != nil {
					return err
				}
				start, body["starts_at"] = t, t.UTC().Format(time.RFC3339)
			}
		} else if s, ok := body["starts_at"].(*string); ok && s != nil {
			// The start it has: the end counts from there.
			start, _ = time.Parse(time.RFC3339, *s)
		}
		if given["until"] {
			body["ends_at"] = nil
			if f.Until != "" && f.Until != "none" {
				t, err := moment("until", f.Until, start, true)
				if err != nil {
					return err
				}
				body["ends_at"] = t.UTC().Format(time.RFC3339)
			}
		}
	}
	return nil
}

// givenOf are the arguments a call was given, by their names.
func givenOf(v any) map[string]bool {
	b, _ := json.Marshal(v)
	var m map[string]json.RawMessage
	_ = json.Unmarshal(b, &m)
	out := map[string]bool{}
	for k := range m {
		out[k] = true
	}
	return out
}

type addWorkOrderInput struct {
	Title string `json:"title" minLength:"1" maxLength:"200"`
	WorkFields
	Steps []StepFields `json:"steps,omitempty" maxItems:"200" doc:"Its steps, in order."`
}

func addWorkOrder(ctx context.Context, c *call, in *addWorkOrderInput) (any, error) {
	body := map[string]any{"title": in.Title}
	if err := in.WorkFields.apply(ctx, c, givenOf(in.WorkFields), body); err != nil {
		return nil, err
	}
	// Each step is checked before anything is added: a name that is not there stops it all. What the
	// steps before one put in is there for its cable.
	made := puts{}
	steps := make([][]map[string]any, len(in.Steps))
	for i := range in.Steps {
		var err error
		if steps[i], err = in.Steps[i].bodies(ctx, c, "steps["+num(int64(i))+"].", made); err != nil {
			return nil, err
		}
		for _, b := range steps[i] {
			made.add(b, 0)
		}
	}
	var w workRow
	if err := c.post(ctx, "/work-orders", body, &w); err != nil {
		return nil, err
	}
	var done []string
	for i, s := range steps {
		if _, err := in.Steps[i].plan(ctx, c, w.ID, s, made); err != nil {
			return nil, partly(err, "step "+num(int64(i+1)), "work order "+num(w.ID)+" was added with its steps before this one", done)
		}
		done = append(done, num(int64(i+1)))
	}
	return getWorkOrder(ctx, c, &getWorkOrderInput{WorkOrder: w.ID})
}

// plan plans the steps of one entry, one or several, and keeps the ids of those that put devices in
// for the cables after them.
func (s *StepFields) plan(ctx context.Context, c *call, order int64, bodies []map[string]any, made puts) ([]stepRow, error) {
	path := byID("/work-orders", order, "/steps")
	var out []stepRow
	if len(bodies) == 1 {
		if cable, ok := bodies[0]["cable"].(map[string]any); ok {
			for _, side := range []string{"a", "b"} {
				if e, ok := cable[side].(map[string]any); ok && e["step"] != nil {
					e["step_id"] = made[e["step"].(string)]
					delete(e, "step")
				}
			}
		}
		if s.Kind == "move" && s.Cables {
			path += "?cables=true"
		}
		var one stepRow
		if err := c.post(ctx, path, bodies[0], &one); err != nil {
			return nil, err
		}
		out = append(out, one)
	} else {
		var page paged[stepRow]
		if err := c.post(ctx, path+"/batch", map[string]any{"steps": bodies}, &page); err != nil {
			return nil, err
		}
		out = page.Items
	}
	for i := range out {
		made.add(bodies[i], out[i].ID)
	}
	return out, nil
}

type updateWorkOrderInput struct {
	WorkOrder int64  `json:"work_order" minimum:"1" doc:"The work order's id, from list_work_orders."`
	Title     string `json:"title,omitempty" maxLength:"200"`
	WorkFields
}

func updateWorkOrder(ctx context.Context, c *call, in *updateWorkOrderInput) (any, error) {
	var w workRow
	path := byID("/work-orders", in.WorkOrder)
	if err := c.get(ctx, path, nil, &w); err != nil {
		return nil, err
	}
	body := map[string]any{"title": w.Title, "kind": w.Kind, "state": w.State, "assignee_id": w.AssigneeID, "quiet_time_id": w.QuietTimeID,
		"starts_at": w.StartsAt, "ends_at": w.EndsAt, "ticket_url": w.Ticket, "notes": w.Notes}
	if in.Title != "" {
		body["title"] = in.Title
	}
	if err := in.WorkFields.apply(ctx, c, givenOf(in.WorkFields), body); err != nil {
		return nil, err
	}
	if err := c.send(ctx, "PUT", path, nil, w.Version, body, nil); err != nil {
		return nil, err
	}
	return getWorkOrder(ctx, c, &getWorkOrderInput{WorkOrder: in.WorkOrder})
}

type openWorkTicketInput struct {
	WorkOrder int64  `json:"work_order" minimum:"1" doc:"The work order's id, from list_work_orders."`
	Channel   string `json:"channel,omitempty" doc:"The alert channel, by name or id, from list_alerts; left out, the only one that opens tickets."`
}

func openWorkTicket(ctx context.Context, c *call, in *openWorkTicketInput) (any, error) {
	var channels paged[channelRow]
	if err := c.get(ctx, "/alert-channels", nil, &channels); err != nil {
		return nil, err
	}
	var open []channelRow
	for _, ch := range channels.Items {
		if ch.Enabled && (ch.Kind == "jira" || ch.Kind == "servicenow") {
			open = append(open, ch)
		}
	}
	if len(open) == 0 {
		return nil, wrong("channel", "No alert channel opens tickets.")
	}
	ch := &open[0]
	if in.Channel != "" || len(open) > 1 {
		if in.Channel == "" {
			return nil, wrong("channel", "Say in which: "+few(open, func(r channelRow) string { return r.Name })+".")
		}
		var err error
		if ch, err = channelOf(in.Channel, open); err != nil {
			return nil, err
		}
	}
	if err := c.post(ctx, byID("/work-orders", in.WorkOrder, "/ticket"), map[string]any{"channel_id": ch.ID}, nil); err != nil {
		return nil, err
	}
	return getWorkOrder(ctx, c, &getWorkOrderInput{WorkOrder: in.WorkOrder})
}

type addWorkStepInput struct {
	WorkOrder int64 `json:"work_order" minimum:"1" doc:"The work order's id, from list_work_orders."`
	StepFields
}

func addWorkStep(ctx context.Context, c *call, in *addWorkStepInput) (any, error) {
	made := puts{}
	if in.Kind == "connect" {
		// The devices its install steps are still to put in, which the cable may go to.
		var w workRow
		if err := c.get(ctx, byID("/work-orders", in.WorkOrder), nil, &w); err != nil {
			return nil, err
		}
		for _, s := range w.Steps {
			if s.Kind == "install" && s.DoneAt == "" {
				made[strings.ToLower(s.Subject)] = s.ID
			}
		}
	}
	bodies, err := in.StepFields.bodies(ctx, c, "", made)
	if err != nil {
		return nil, err
	}
	added, err := in.StepFields.plan(ctx, c, in.WorkOrder, bodies, made)
	if err != nil {
		return nil, err
	}
	if len(added) == 1 {
		return map[string]any{"added": added[0]}, nil
	}
	return map[string]any{"added": added}, nil
}

type doWorkStepInput struct {
	WorkOrder int64 `json:"work_order" minimum:"1" doc:"The work order's id, from list_work_orders."`
	Step      int64 `json:"step" minimum:"1" doc:"The step's number in the work order, from 1."`
	Anyway    bool  `json:"anyway,omitempty" doc:"Do it although the records changed since the step was planned, and put a device there although another one takes some of those units."`
}

func doWorkStep(ctx context.Context, c *call, in *doWorkStepInput) (any, error) {
	w, s, err := stepOf(ctx, c, in.WorkOrder, in.Step)
	if err != nil {
		return nil, err
	}
	var body any
	if in.Anyway {
		body = map[string]any{"anyway": true}
	}
	var out stepRow
	if err := c.send(ctx, "POST", byID("/work-orders", w.ID, "/steps/", num(s.ID), "/done"), nil, s.Version, body, &out); err != nil {
		return nil, err
	}
	return map[string]any{"done": out}, nil
}

// stepOf is a step of a work order by its number.
func stepOf(ctx context.Context, c *call, order, n int64) (*workRow, *stepRow, error) {
	var w workRow
	if err := c.get(ctx, byID("/work-orders", order), nil, &w); err != nil {
		return nil, nil, err
	}
	if n > int64(len(w.Steps)) {
		return nil, nil, wrong("step", "The work order has "+num(int64(len(w.Steps)))+" steps.")
	}
	return &w, &w.Steps[n-1], nil
}

type writeWorkStepInput struct {
	WorkOrder int64  `json:"work_order" minimum:"1" doc:"The work order's id, from list_work_orders."`
	Step      int64  `json:"step" minimum:"1" doc:"The step's number in the work order, from 1."`
	Text      string `json:"text" maxLength:"10000" doc:"All of its words, in Markdown, in the place of those it has."`
}

func writeWorkStep(ctx context.Context, c *call, in *writeWorkStepInput) (any, error) {
	w, s, err := stepOf(ctx, c, in.WorkOrder, in.Step)
	if err != nil {
		return nil, err
	}
	var out stepRow
	if err := c.send(ctx, "PUT", byID("/work-orders", w.ID, "/steps/", num(s.ID), "/text"), nil, s.Version, map[string]any{"text": in.Text}, &out); err != nil {
		return nil, err
	}
	return map[string]any{"step": out}, nil
}

type undoWorkStepInput struct {
	WorkOrder int64 `json:"work_order" minimum:"1" doc:"The work order's id, from list_work_orders."`
	Step      int64 `json:"step" minimum:"1" doc:"The step's number in the work order, from 1."`
}

func undoWorkStep(ctx context.Context, c *call, in *undoWorkStepInput) (any, error) {
	w, s, err := stepOf(ctx, c, in.WorkOrder, in.Step)
	if err != nil {
		return nil, err
	}
	// Said plainly, where the server would only say it is not done.
	if s.DoneAt == "" {
		return nil, wrong("step", "Step "+num(in.Step)+" is not done.")
	}
	var out stepRow
	if err := c.send(ctx, "POST", byID("/work-orders", w.ID, "/steps/", num(s.ID), "/undo"), nil, s.Version, nil, &out); err != nil {
		return nil, err
	}
	return map[string]any{"taken_back": out}, nil
}
