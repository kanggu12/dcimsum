package model

// Patch panels with paired ports, the way a cable takes through them, and labels for cables,
// racks and devices.

// PanelPairs is how many paired ports a patch panel has. Front port 3 is wired to rear port 3
// inside the panel, so a cable plugged into one goes on from the cable plugged into the other.
type PanelPairs struct {
	PanelPorts *int64 `db:"panel_ports" json:"panel_ports" required:"false" minimum:"1" maximum:"512" doc:"For a patch panel: how many pairs of ports it has, each a front port wired to the rear port of the same number. Its ports are then F1 to Fn at the front and R1 to Rn at the rear, and a cable is followed through it. Null for a panel whose ports are not paired, and for every other kind."`
}

// TraceEnds are the reasons a way over cables ends.
const (
	// TraceDevice is a port of a device that is not a patch panel with paired ports.
	TraceDevice = "device"
	// TraceOpen is a cable whose far end is not on record.
	TraceOpen = "open"
	// TraceLoose is a paired port of a patch panel that has no cable in it.
	TraceLoose = "loose"
	// TraceUnpaired is a patch panel whose ports are not paired, or a port of it that is not one
	// of the pairs.
	TraceUnpaired = "unpaired"
	// TraceLoop is a cable the way has gone through already.
	TraceLoop = "loop"
)

// Trace is the way from one end to the other over cables and through patch panels: the cables in
// order, each from its near end to its far end. Between one cable and the next, the far end of
// the one and the near end of the next are the two ports of a pair on one panel.
type Trace struct {
	Hops []TraceHop `json:"hops" nullable:"false" doc:"The cables in order. The first one's from is where the way starts, and the last one's to is where it ends."`
	// Start and End say why the way stops at each end.
	Start string `json:"start" enum:"device,open,loose,unpaired,loop" doc:"Why the way stops at its start: device (a device's port), open (the cable's other end is not on record), loose (the paired port of a patch panel has no cable), unpaired (a patch panel whose ports are not paired) or loop (a cable the way went through already)."`
	End   string `json:"end" enum:"device,open,loose,unpaired,loop" doc:"Why the way stops at its end, in the same words."`
	// LengthM is the length of the whole way, given only when every cable of it has a length.
	LengthM *float64 `json:"length_m,omitempty" doc:"The cables' lengths added up; left out when one of them has none on record."`
}

// TraceHop is one cable of a way.
type TraceHop struct {
	Cable TracedCable `json:"cable"`
	// From is nil only on the first cable of a way open at both ends, and To on the last cable of
	// a way that ends open.
	From *CableEnd `json:"from,omitempty" doc:"The near end; left out when it is not on record, which is only at the start of a way open at both ends."`
	To   *CableEnd `json:"to,omitempty" doc:"The far end; left out when it is not on record."`
}

// TracedCable is what a way says of each of its cables.
type TracedCable struct {
	ID      int64    `json:"id"`
	Kind    string   `json:"kind"`
	Status  string   `json:"status"`
	Label   string   `json:"label"`
	Color   string   `json:"color"`
	LengthM *float64 `json:"length_m"`
	// Elsewhere is as in Cable.
	Elsewhere bool `json:"elsewhere,omitempty" doc:"Its other end is at a device that you do not see."`
}

// Label is one label to print: a cable's end, a rack or a device, drawn to size.
type Label struct {
	Entity string `json:"entity" enum:"cable,rack,device"`
	ID     int64  `json:"id"`
	// Side is the end of a cable the label goes on, a or b; empty for a rack or a device.
	Side string `json:"side,omitempty" enum:"a,b" doc:"The end of the cable the label goes on; left out for a rack or a device."`
	// Name is what the label says first: the cable's label or number, the rack's or the device's
	// name.
	Name string `json:"name"`
	// SVG is the label drawn in millimeters, its width and height those asked for.
	SVG string `json:"svg" doc:"The label as an SVG image, sized in millimeters."`
}
