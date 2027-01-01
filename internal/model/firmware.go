package model

// The firmware on the parts of the devices, and the versions that are wanted.

// FirmwareWantInput is the version that is wanted on every part of a model. Which model it is, is told by its maker and
// its name as the list of versions has them, in any case.
type FirmwareWantInput struct {
	Part         string `db:"part" json:"part" enum:"bios,bmc,system,nic,gpu,raid,disk" doc:"What has the firmware: bios and bmc of a server, system for a switch, a PDU or a UPS itself, nic, gpu, raid for a RAID controller, disk."`
	Manufacturer string `db:"manufacturer" json:"manufacturer,omitempty" maxLength:"191" doc:"The maker of the model; empty where the list of versions has none."`
	Model        string `db:"model" json:"model" minLength:"1" maxLength:"191" doc:"The model: of the device for bios, bmc and system, and of the part for the others."`
	// Firmware and not version, which counts the changes of the row.
	Firmware string `db:"firmware" json:"firmware" minLength:"1" maxLength:"191" doc:"The wanted version, as the parts tell theirs."`
	Rule     string `db:"rule" json:"rule,omitempty" enum:"exact,least" default:"least" doc:"exact: this version alone. least: this version or a newer one. A version that cannot be compared with it differs in both."`
	Note     string `db:"note" json:"note,omitempty" maxLength:"10000"`
	URL      string `db:"url" json:"url,omitempty" maxLength:"2000" doc:"Where the maker has it, from https:// or http://."`
	Tell     bool   `db:"tell" json:"tell,omitempty" doc:"Every device with another version has an issue (life.firmware)."`
}

// FirmwareWant is a stored one.
type FirmwareWant struct {
	Meta
	FirmwareWantInput
}

// FirmwareModel is the firmware of all parts of one model.
type FirmwareModel struct {
	Part         string `json:"part" enum:"bios,bmc,system,nic,gpu,raid,disk"`
	Manufacturer string `json:"manufacturer" doc:"The maker, as most of the parts have it; empty when they do not say."`
	Model        string `json:"model" doc:"The model, as most of the parts have it: of the device for bios, bmc and system, and of the part for the others. Empty for devices that have none on record and do not say it."`
	Devices      int64  `json:"devices" doc:"How many devices have such a part."`
	Parts        int64  `json:"parts" doc:"How many such parts there are."`
	// Differ is counted by device, as that is what somebody goes to.
	Differ   int64             `json:"differ" doc:"How many devices have another version than the wanted one; 0 when none is wanted."`
	Versions []FirmwareVersion `json:"versions" nullable:"false" doc:"The versions there are, the oldest first, and the wanted one with 0 devices where nothing has it."`
	Want     *FirmwareWant     `json:"want,omitempty" doc:"The wanted version; left out when there is none."`
}

// FirmwareVersion is one version of the firmware of a model.
type FirmwareVersion struct {
	Version string `json:"version"`
	Devices int64  `json:"devices" doc:"How many devices have a part with it."`
	Parts   int64  `json:"parts" doc:"How many parts have it."`
	Differs bool   `json:"differs" doc:"Another one is wanted."`
	Wanted  bool   `json:"wanted" doc:"It is the one that is wanted."`
}

// FirmwareDevice is the firmware of a device's parts of one model that have one version.
type FirmwareDevice struct {
	DeviceID     int64    `json:"device_id"`
	DeviceName   string   `json:"device_name"`
	RoomID       *int64   `json:"room_id"`
	RoomName     string   `json:"room_name"`
	RackID       *int64   `json:"rack_id"`
	RackName     string   `json:"rack_name"`
	PositionU    *int64   `json:"position_u"`
	Part         string   `json:"part" enum:"bios,bmc,system,nic,gpu,raid,disk"`
	Manufacturer string   `json:"manufacturer"`
	Model        string   `json:"model"`
	Slots        []string `json:"slots" nullable:"false" doc:"What the parts are called in the device, as sda or mlx5_0. Empty for a BIOS, a BMC and a device itself."`
	Version      string   `json:"version"`
	// Wanted is empty without a want, which nothing differs from.
	Wanted  string `json:"wanted" doc:"The wanted version; empty when there is none."`
	Rule    string `json:"rule" doc:"exact or least; empty when no version is wanted."`
	Differs bool   `json:"differs" doc:"Another version is wanted."`
}
