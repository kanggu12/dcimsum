package model

// HitKinds are the kinds of thing the search finds, in the order it gives them.
var HitKinds = []string{"room", "team", "rack", "device", "cable", "power_source", "power_panel", "power_circuit", "work_order", "spare", "rack_reservation", "disposal", "rma", "rca"}

// Hit is something found by what is written on it: a label, a name, a number.
type Hit struct {
	Entity string `json:"entity" enum:"room,team,rack,device,cable,power_source,power_panel,power_circuit,work_order,spare,rack_reservation,disposal,rma,rca"`
	ID     int64  `json:"id"`
	Name   string `json:"name" doc:"What it is called: a cable's label, or # and its number for one without; a work order's title."`
	Detail string `json:"detail,omitempty" doc:"What tells it from another of the name: the two ends of a cable, a circuit's panel, a panel's source, a spare part's number, whom units are reserved for, a device's address, what the step of a work order is about that it was found by, the serial number of a device that has left."`
	Where  string `json:"where,omitempty" doc:"The rack and unit, the room or the site it is in; of a disposal its day."`
	State  string `json:"state,omitempty" doc:"Of a work order: draft, planned, under_way, done or called_off. Of a disposal: planned or done. Of an RMA: open or closed. Of a root cause analysis: draft, review or done."`
}
