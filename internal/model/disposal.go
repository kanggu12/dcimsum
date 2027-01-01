package model

// Devices that leave: which way, when, to whom, and what was done with their disks.

// DisposalFate is what the disposals of devices that leave together have in common.
type DisposalFate struct {
	Way       string  `db:"way" json:"way,omitempty" enum:"recycled,sold,donated,returned,destroyed,other" default:"recycled" doc:"How it leaves. returned is back to a lessor or its maker."`
	PlannedOn *string `db:"planned_on" json:"planned_on" required:"false" format:"date" doc:"The day it is to leave, as 2027-03-31; null when nobody has said."`
	Receiver  string  `db:"receiver" json:"receiver,omitempty" maxLength:"200" doc:"Who gets it: the recycler, the buyer, the lessor."`
	Document  string  `db:"document" json:"document,omitempty" maxLength:"200" doc:"The number of the paper that whoever got it gave for it."`
	Note      string  `db:"note" json:"note,omitempty" maxLength:"10000"`
}

// DisposalInput is what is written down of a device that leaves. What it was is taken from the device where the text is
// empty, and is written by hand for one that is not on record here.
type DisposalInput struct {
	DeviceID     *int64  `db:"device_id" json:"device_id" required:"false" minimum:"1" doc:"The device; null for one that is not on record here, or no longer. The fields that say what it was are taken from it where they are left empty."`
	RoomID       *int64  `db:"room_id" json:"room_id" required:"false" minimum:"1" doc:"The room it stood in; that of the device while it is on record."`
	Name         string  `db:"name" json:"name,omitempty" maxLength:"100" doc:"The name people called it by; needed without device_id."`
	Kind         string  `db:"kind" json:"kind,omitempty" enum:"server,switch,storage,pdu,patch_panel,ups,cooling,sensor,other," doc:"What it was; server when nothing is said and there is no device."`
	Manufacturer string  `db:"manufacturer" json:"manufacturer,omitempty" maxLength:"255"`
	Model        string  `db:"model" json:"model,omitempty" maxLength:"255"`
	Serial       string  `db:"serial" json:"serial,omitempty" maxLength:"255"`
	AssetTag     string  `db:"asset_tag" json:"asset_tag,omitempty" maxLength:"100"`
	BoughtOn     *string `db:"bought_on" json:"bought_on" required:"false" format:"date" doc:"The day it was bought, as 2027-03-31; null when nobody has said."`
	Place        string  `db:"place" json:"place,omitempty" maxLength:"300" doc:"Where it stood, in words; taken from the device while it is on record."`
	DisposalFate
	DoneOn *string `db:"done_on" json:"done_on" required:"false" format:"date" doc:"The day it left, as 2027-03-31; null while it is only planned. finishDisposals sets it and takes the device off the record."`
	DoneBy string  `db:"done_by" json:"done_by,omitempty" maxLength:"200" doc:"Who handed it over."`
	// Disks are written with the rest, all of them each time.
	Disks *[]DisposalDisk `db:"-" json:"disks,omitempty" maxItems:"1000" doc:"Its disks, all of them each time. Left out, those collected from the device are taken for a new record, and those of one that is there stay. One with erased none keeps no day, person or certificate."`
}

// DisposalDisk is a disk of a device that leaves, and what was done with what is on it.
type DisposalDisk struct {
	Name        string  `db:"name" json:"name,omitempty" maxLength:"100" doc:"Where in the device it is, as sda or Bay 3."`
	Model       string  `db:"model" json:"model,omitempty" maxLength:"255"`
	Serial      string  `db:"serial" json:"serial,omitempty" maxLength:"255"`
	SizeBytes   int64   `db:"size_bytes" json:"size_bytes,omitempty" minimum:"0"`
	Media       string  `db:"media" json:"media,omitempty" enum:"hdd,ssd,"`
	Erased      string  `db:"erased" json:"erased,omitempty" enum:"none,wiped,crypto,degaussed,destroyed,removed" default:"none" doc:"What was done with what is on it: written over (wiped), its key thrown away (crypto), degaussed, destroyed, or the disk taken out and kept (removed); none when nothing was done yet."`
	ErasedOn    *string `db:"erased_on" json:"erased_on" required:"false" format:"date" doc:"The day that was done, as 2027-03-31. Today when it is left out of a disk that something was done with, or the day the device left."`
	ErasedBy    string  `db:"erased_by" json:"erased_by,omitempty" maxLength:"200" doc:"Who did it."`
	Certificate string  `db:"certificate" json:"certificate,omitempty" maxLength:"200" doc:"The number of the paper that says so."`
}

// Disposal is a stored record of a device that leaves.
type Disposal struct {
	Meta
	DisposalInput
	UserID *int64 `db:"user_id" json:"-"`
	// By is the name of who wrote it down.
	By       string `db:"-" json:"by" doc:"Who wrote it down; empty once that person is deleted."`
	RoomName string `db:"-" json:"room_name"`
	// DiskCount and Unerased say of the disks what a list needs.
	DiskCount int64 `db:"-" json:"disk_count"`
	Unerased  int64 `db:"-" json:"unerased" doc:"How many of its disks have nothing done with what is on them."`
	Late      bool  `db:"-" json:"late" doc:"It is still here after the day it was to leave."`
	// TeamID is worked out, for who may change the record.
	TeamID *int64 `db:"-" json:"team_id,omitempty" doc:"The team that the device is of, its own or that of its rack."`
	// Unlisted are worked out from what collection saw last, for one disposal alone.
	Unlisted []DisposalDisk `db:"-" json:"unlisted_disks,omitempty" doc:"Disks that collection sees in the device and that are not in disks: put in since, or not known when this was written down. In getDisposal alone, and only while it is planned."`
}
