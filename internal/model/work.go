package model

// WorkKinds are what a work order is mostly about, for the list to be sorted and searched by.
var WorkKinds = []string{"move", "install", "remove", "other"}

// WorkStates are where a work order is: written but not settled (draft), settled and waiting for
// its time (planned), begun (under_way), and the two ends, done and called off.
var WorkStates = []string{"draft", "planned", "under_way", "done", "called_off"}

// WorkOrderInput is what a client sends to create or replace a work order.
type WorkOrderInput struct {
	Title string `db:"title" json:"title" minLength:"1" maxLength:"200"`
	Kind  string `db:"kind" json:"kind,omitempty" enum:"move,install,remove,other" default:"other"`
	State string `db:"state" json:"state,omitempty" enum:"draft,planned,under_way,done,called_off" default:"draft" doc:"It becomes under_way by itself when a step is marked done, and done when the last one is."`
	// AssigneeID is who does it, one of the users.
	AssigneeID *int64 `db:"assignee_id" json:"assignee_id" required:"false" minimum:"1" doc:"The user who does it."`
	// QuietTimeID is the maintenance window it is done in; with one, it has no time of its own.
	QuietTimeID *int64  `db:"quiet_time_id" json:"quiet_time_id" required:"false" minimum:"1" doc:"The maintenance window it is done in. A work order is in a window or has starts_at, not both."`
	StartsAt    *Millis `db:"starts_at" json:"starts_at" required:"false" doc:"When it is to be done, when it is in no maintenance window."`
	EndsAt      *Millis `db:"ends_at" json:"ends_at" required:"false" doc:"Until when; may be left out."`
	TicketURL   string  `db:"ticket_url" json:"ticket_url,omitempty" maxLength:"2000" doc:"The address of the ticket in another system. One in a Jira or a ServiceNow that an alert channel goes to is linked: ticket then has its state."`
	Notes       string  `db:"notes" json:"notes,omitempty" maxLength:"10000"`
}

// WorkOrder is a stored work order.
type WorkOrder struct {
	Meta
	WorkOrderInput
	By string `db:"created_by" json:"created_by"`
	// UserID is who made it: one with no step yet is of no place, and is seen by them.
	UserID *int64  `db:"user_id" json:"-"`
	DoneAt *Millis `db:"done_at" json:"done_at" doc:"When it was done; null while it is not."`
	// TicketID is the ticket at TicketURL when that is in a system that a channel goes to.
	TicketID *int64  `db:"ticket_id" json:"-"`
	Ticket   *Ticket `db:"-" json:"ticket" doc:"The ticket at ticket_url with its state, when it is in a Jira or a ServiceNow that an alert channel goes to; null for any other."`
	// Assignee is the name of the user who does it.
	Assignee string `db:"-" json:"assignee"`
	// From and To are when it is done: its own time, or its window's.
	From   *Millis `db:"-" json:"from" doc:"When it is done: its own time, or the start of its window; null when it has neither."`
	To     *Millis `db:"-" json:"to" doc:"Until when; null when that is open."`
	Window string  `db:"-" json:"window" doc:"The reason of its maintenance window, when it is in one."`
	// StepCount and StepsDone count its steps, for a list.
	StepCount int64 `db:"-" json:"step_count"`
	StepsDone int64 `db:"-" json:"steps_done"`
	// Racks are the racks its steps change, for a list and for the drawing of what it will change.
	Racks []RackRef `db:"-" json:"racks" nullable:"false"`
	// StepList is its steps in their order, sent with one work order and left out of a list.
	StepList []WorkStep `db:"-" json:"steps,omitempty" doc:"Its steps in their order; sent with one work order, not in a list."`
}

// WorkPerson is a user who may do a work order: one who may change the records, as its steps do.
type WorkPerson struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name" doc:"The display name, or the username when there is none."`
}

// RackRef is a rack by its id and name, as a list shows it.
type RackRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// WorkStepKinds are the kinds of step: those that change the records when they are done, and a
// note, which is only words.
var WorkStepKinds = []string{"move", "install", "remove", "connect", "disconnect", "note"}

// WorkStepInput is a step as a client plans it. Which fields it needs is set by its kind:
//
//   - move: device_id, rack_id, position_u (not for a device of no height) and face;
//   - install: device, the new device as the device form has it, rack and unit included;
//   - remove: device_id, and delete_record to delete its record too;
//   - connect: cable, the new cable, whose ends may be at a device that a step of the same work
//     order puts in;
//   - disconnect: cable_id;
//   - note: text.
type WorkStepInput struct {
	Kind         string       `db:"kind" json:"kind" enum:"move,install,remove,connect,disconnect,note"`
	Text         string       `db:"text" json:"text,omitempty" maxLength:"10000" doc:"What is to be done, in words: all of a note, and what goes with any other step."`
	DeviceID     *int64       `db:"device_id" json:"device_id" required:"false" minimum:"1" doc:"move and remove: the device. Once an install is done, the device it put in."`
	RackID       *int64       `db:"rack_id" json:"rack_id" required:"false" minimum:"1" doc:"move: the rack it goes to. install: taken from device."`
	PositionU    *int64       `db:"position_u" json:"position_u" required:"false" minimum:"1" maximum:"100" doc:"move: the lowest unit it takes there."`
	Face         string       `db:"face" json:"face,omitempty" enum:"front,rear" default:"front" doc:"move: the face it is mounted from."`
	CableID      *int64       `db:"cable_id" json:"cable_id" required:"false" minimum:"1" doc:"disconnect: the cable. Once a connect is done, the cable it made."`
	DeleteRecord bool         `db:"delete_record" json:"delete_record,omitempty" doc:"remove: delete the device's record too. Without it the device stays on record, offline and in no rack."`
	Device       *DeviceInput `db:"-" json:"device,omitempty" doc:"install: the new device."`
	Cable        *StepCable   `db:"-" json:"cable,omitempty" doc:"connect: the new cable."`
}

// StepCable is the new cable of a connect step: a cable as it is recorded, whose ends may also be
// at a device that is not on record yet, as a step of the same work order puts it in.
type StepCable struct {
	CableInput
	A StepEnd  `json:"a"`
	B *StepEnd `json:"b,omitempty" doc:"The other end; left out when it is not on record."`
}

// StepEnd is one end of the new cable: a port of a device on record, or of the one an install step
// puts in.
type StepEnd struct {
	DeviceID   int64  `json:"device_id,omitempty" minimum:"1" doc:"The device the end is at; left out for step_id."`
	StepID     int64  `json:"step_id,omitempty" minimum:"1" doc:"In place of device_id: the id of an install step of the same work order. The end is at the device it puts in, which device_id names once that step is done; until then this one waits for it (waits_for)."`
	Port       string `json:"port" minLength:"1" maxLength:"100"`
	DeviceName string `json:"device_name,omitempty" readOnly:"true"`
}

// Ends are the ends of the cable that are on record, A first.
func (c *StepCable) Ends() []*StepEnd {
	if c.B == nil {
		return []*StepEnd{&c.A}
	}
	return []*StepEnd{&c.A, c.B}
}

// EndNames is both ends in words, as a cable's own.
func (c *StepCable) EndNames(sep string) string {
	b := "?"
	if c.B != nil {
		b = c.B.DeviceName + sep + c.B.Port
	}
	return c.A.DeviceName + sep + c.A.Port + " - " + b
}

// Plain is the cable as it is recorded, once both its ends are at devices on record.
func (c *StepCable) Plain() *CableInput {
	out := c.CableInput
	out.A = CableEnd{DeviceID: c.A.DeviceID, Port: c.A.Port}
	out.B = nil
	if c.B != nil {
		out.B = &CableEnd{DeviceID: c.B.DeviceID, Port: c.B.Port}
	}
	return &out
}

// StepOf is a cable on record as a connect step has it.
func StepOf(c *CableInput) *StepCable {
	out := &StepCable{CableInput: *c, A: StepEnd{DeviceID: c.A.DeviceID, Port: c.A.Port}}
	if c.B != nil {
		out.B = &StepEnd{DeviceID: c.B.DeviceID, Port: c.B.Port}
	}
	return out
}

// WorkStep is a stored step.
type WorkStep struct {
	Meta
	WorkStepInput
	WorkOrderID int64 `db:"work_order_id" json:"work_order_id"`
	Seq         int64 `db:"seq" json:"seq" doc:"Its place in the order of the steps, counted from 1."`
	// Plan and Was are kept as JSON: the device or cable of the step, and the records as it was
	// planned against them. Plan is sent as device or cable, Was as changes.
	Plan   string  `db:"plan" json:"-"`
	Was    string  `db:"was" json:"-"`
	DoneAt *Millis `db:"done_at" json:"done_at" doc:"When it was marked done; null while it is not."`
	DoneBy string  `db:"done_by" json:"done_by"`
	// What it is about, as the records have it now.
	Subject string     `db:"-" json:"subject" doc:"The device or cable it is about, by name; the name it had when it was planned when it is gone."`
	From    *StepPlace `db:"-" json:"from" doc:"move and remove: where the device is now; null for one in no rack or gone."`
	To      *StepPlace `db:"-" json:"to" doc:"move and install: where it goes."`
	Cables  int64      `db:"-" json:"cables" doc:"remove, and a move to another rack: how many cables the device has. A take-out disconnects them with it; a move leaves them on record as they are, and plugged says what they are."`
	// Plugged are the cables of a device that a move still to be done takes to another rack.
	Plugged []StepPlug `db:"-" json:"plugged" nullable:"false" doc:"A move to another rack that is not done: the cables the device has now, each with where it goes and the step that disconnects it, when one is planned."`
	// WaitsFor are the install steps that put in the devices at the ends of a connect step's cable.
	WaitsFor []StepRef `db:"-" json:"waits_for" nullable:"false" doc:"connect: the install steps not done yet that put in the devices its cable goes to. They are done first."`
	// Changes are what is different in the records since the step was planned.
	Changes []StepChange `db:"-" json:"changes" nullable:"false" doc:"What changed in the records since the step was planned, which marking it done says first. Empty once it is done."`
	// Undoable is whether a done step can be taken back now, which undo does.
	Undoable bool `db:"-" json:"undoable" doc:"Whether undo takes this done step back now: a note, or a move or a connect while the records are as it left them. Any other done step is changed back by hand. The steps of a work order called off stay as they are, whatever this says."`
}

// StepRef names another step of the same work order: its id, its number and what it is about.
type StepRef struct {
	ID   int64  `json:"id"`
	Seq  int64  `json:"seq"`
	Name string `json:"name"`
}

// StepPlug is a cable of a device that is to move: its port, and the device and port it goes to.
type StepPlug struct {
	CableID int64  `json:"cable_id"`
	Kind    string `json:"kind"`
	Port    string `json:"port"`
	To      string `json:"to" doc:"The device and port at the other end; empty when that is not on record."`
	StepID  *int64 `json:"step_id" doc:"The step of this work order, not done yet, that disconnects it; null when there is none."`
}

// StepPlace is where a device stands, or will, with what a drawing of the rack needs of it.
type StepPlace struct {
	RackID    int64  `json:"rack_id"`
	RackName  string `json:"rack_name"`
	PositionU *int64 `json:"position_u"`
	HeightU   int64  `json:"height_u"`
	Face      string `json:"face"`
	FullDepth bool   `json:"full_depth"`
	Bays      int64  `json:"bays"`
	Bay       int64  `json:"bay"`
}

// StepChange is one thing that is different in the records from when a step was planned.
type StepChange struct {
	Code   string   `json:"code" enum:"device_gone,device_moved,rack_gone,units_taken,units_reserved,port_taken,cable_gone,cable_changed,name_taken,step_gone" doc:"What changed: the device is gone or stands elsewhere, the rack is gone, the units or a port were taken, somebody reserved the units, the cable is gone or joins other ports, the name was taken, the step that was to put in the device was deleted."`
	Detail string   `json:"detail" doc:"The change in a sentence."`
	Was    string   `json:"was,omitempty" doc:"What it was, such as R03 U12."`
	Now    string   `json:"now,omitempty" doc:"What it is now."`
	Names  []string `json:"names,omitempty" doc:"What is in the way: the devices in those units, or the cable at that port."`
}
