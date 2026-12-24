package model

// DeviceEvent is something that happened to a device, as its BMC's log or its own system tells it.
type DeviceEvent struct {
	ID         int64  `json:"id"`
	DeviceID   int64  `json:"device_id"`
	DeviceName string `json:"device_name"`
	RackID     *int64 `json:"rack_id"`
	RackName   string `json:"rack_name"`
	PositionU  *int64 `json:"position_u"`
	Source     string `json:"source" enum:"bmc,os" doc:"Which side of the machine tells it: its BMC, or its operating system."`
	Ref        string `json:"-"`
	At         Millis `json:"at" doc:"When it happened, by this server's clock: the time a BMC wrote is corrected by how far its clock is off. When it was read, for an entry without a time."`
	SeenAt     Millis `json:"seen_at" doc:"When it was read."`
	Kind       string `json:"kind" enum:"memory,cpu,pcie,gpu,storage,power,temperature,fan,voltage,network,system,on,off,boot,access,other" doc:"What it is of, worked out from the words of it; other for what is not known."`
	Level      string `json:"level" enum:"info,warning,critical"`
	Part       string `json:"part" doc:"The part of the machine it names, such as DIMM A3, PSU 2 or the address of a PCI device; empty when it names none."`
	Message    string `json:"message" doc:"The device's own words; empty for one that was turned on or off or started again."`
	Fault      bool   `json:"fault" doc:"It opens an issue: the hardware reports an error of its own, or the system stopped."`
	Private    bool   `json:"private" doc:"The words are a kernel's, which only operators and admins get."`
}
