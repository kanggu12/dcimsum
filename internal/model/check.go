package model

// CheckOverdue is the fault of a rack that was not checked at the rack within the days the setting
// health.rack_check_days allows; it is the rack's own, of no device.
const CheckOverdue = "check.overdue"

// CheckVerdicts are what a check can say of a device: there as recorded, not there, there but not
// as recorded (another serial on its label, another model, a note), and there but not on record.
var CheckVerdicts = []string{"as_recorded", "missing", "different", "added"}

// RackCheck is a check of a rack done at the rack: someone went through it from its top unit to
// its bottom and said of each device on record whether it is there as recorded.
type RackCheck struct {
	Meta
	RackID    int64  `db:"rack_id" json:"rack_id"`
	RackName  string `db:"-" json:"rack_name"`
	StartedBy string `db:"started_by" json:"started_by" doc:"Who began it, by the name the audit log has."`
	// EndedAt is when it was ended, null while it is open.
	EndedAt *Millis `db:"ended_at" json:"ended_at" doc:"When it was ended; null while it is being done."`
	EndedBy string  `db:"ended_by" json:"ended_by"`
	// Unmarked is how many devices of the rack were left not marked when it was ended early.
	Unmarked int64 `db:"unmarked" json:"unmarked" doc:"How many devices of the rack it left not marked when it was ended (rest leave). A check with any is partial: it does not count as the rack checked."`
	// Counts of what it found, for a list.
	AsRecorded int64 `db:"-" json:"as_recorded" doc:"Devices that are there as recorded."`
	Missing    int64 `db:"-" json:"missing" doc:"Devices on record that are not there."`
	Different  int64 `db:"-" json:"different" doc:"Devices that are there but not as recorded."`
	Added      int64 `db:"-" json:"added" doc:"Devices there that are not on record."`
	// Open counts the findings not yet settled.
	Open int64 `db:"-" json:"open" doc:"Findings (missing, different, added) that were not settled yet."`
	// Findings are what it found that is not as recorded; sent in a list too, as they are few.
	Findings []RackCheckItem `db:"-" json:"findings" nullable:"false" doc:"What it found that is not as recorded: missing, different and added, settled or not."`
	// Items are every mark, and ToCheck the devices of the rack not marked yet, top to bottom;
	// both sent with one check only.
	Items   []RackCheckItem `db:"-" json:"items,omitempty" doc:"Every mark, top to bottom; with one check, not in a list."`
	ToCheck []CheckDevice   `db:"-" json:"to_check,omitempty" doc:"The devices of the rack not marked, top to bottom; with one check, not in a list. Of a check that is being done those still to mark; of one ended with some not marked (unmarked) those that are in the rack now, as only how many they were is kept."`
}

// RackCheckItem is one mark of a check: a device on record and what was found of it, or a device
// found that is not on record.
type RackCheckItem struct {
	Meta
	CheckID  int64  `db:"rack_check_id" json:"rack_check_id"`
	DeviceID *int64 `db:"device_id" json:"device_id" doc:"The device on record; null for one that was added and not put in the records, or that was deleted since."`
	Verdict  string `db:"verdict" json:"verdict" enum:"as_recorded,missing,different,added"`
	// Name, PositionU and HeightU are the device's when it was marked, or where an added one is.
	Name      string `db:"name" json:"name"`
	PositionU *int64 `db:"position_u" json:"position_u"`
	HeightU   int64  `db:"height_u" json:"height_u"`
	// Bays and Bay are the device's on record now, for telling apart those that share their units.
	Bays     int64  `db:"-" json:"bays" doc:"Into how many bays its units are split across, as the record has it now; 1 for a device as wide as the rack and one that is on no record."`
	Bay      int64  `db:"-" json:"bay" doc:"Which of those bays it is in, 1 the leftmost seen from the front."`
	Model    string `db:"model" json:"model" doc:"added: the model as read on it."`
	Serial   string `db:"serial" json:"serial" doc:"different and added: the serial as read from its label."`
	Note     string `db:"note" json:"note"`
	PhotoID  *int64 `db:"photo_id" json:"photo_id" doc:"A photo of what was found, one of the photos of the device or the rack."`
	MarkedBy string `db:"marked_by" json:"marked_by"`
	// SettledAt is when the finding was put right in the records, or left as it is.
	SettledAt  *Millis `db:"settled_at" json:"settled_at"`
	SettledBy  string  `db:"settled_by" json:"settled_by"`
	SettledHow string  `db:"settled_how" json:"settled_how" enum:",serial,added,left" doc:"How it was settled: serial taken into the record, device added to the records, or left as it is; empty while it is not."`
	// RecordedSerial is the serial the record has now, beside the one read, for a finding of a
	// device that is different.
	RecordedSerial string `db:"-" json:"recorded_serial,omitempty"`
	// StillRecorded says, of a device missing, that the records still put it where the check did not
	// find it: false once it was moved or deleted, when the finding is set right and only to settle.
	StillRecorded bool `db:"-" json:"still_recorded,omitempty" doc:"missing: the records still put the device in that rack and unit; false once it was moved or deleted."`
}

// CheckMark is what a client sends to mark a device of a rack in a check.
type CheckMark struct {
	Verdict string `json:"verdict" enum:"as_recorded,missing,different"`
	Serial  string `json:"serial,omitempty" maxLength:"200" doc:"different: the serial as read from the label."`
	Note    string `json:"note,omitempty" maxLength:"10000" doc:"different: what is not as recorded."`
	PhotoID *int64 `json:"photo_id,omitempty" minimum:"1" doc:"different: a photo of it, added through /photos to the device first."`
}

// CheckFound is what a client sends for a device found in the rack that is not on record.
type CheckFound struct {
	PositionU *int64 `json:"position_u" required:"false" minimum:"1" maximum:"100" doc:"The lowest unit it takes; null for one in no unit."`
	HeightU   int64  `json:"height_u,omitempty" minimum:"1" maximum:"100" default:"1"`
	Model     string `json:"model,omitempty" maxLength:"200"`
	Serial    string `json:"serial,omitempty" maxLength:"200"`
	Note      string `json:"note,omitempty" maxLength:"10000"`
	PhotoID   *int64 `json:"photo_id,omitempty" minimum:"1" doc:"A photo of it, added through /photos to the rack first."`
}

// CheckDevice is a device of a rack as a check goes through them.
type CheckDevice struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	PositionU *int64 `json:"position_u"`
	HeightU   int64  `json:"height_u"`
	Bays      int64  `json:"bays" doc:"Into how many bays its units are split across; 1 for a device as wide as the rack."`
	Bay       int64  `json:"bay" doc:"Which of those bays it is in, 1 the leftmost seen from the front."`
	Face      string `json:"face"`
	Kind      string `json:"kind"`
	Model     string `json:"model" doc:"The model on record."`
	Serial    string `json:"serial" doc:"The serial on record."`
	AssetTag  string `json:"asset_tag"`
}

// RackChecked is when a rack was last checked, for the lists of racks.
type RackChecked struct {
	RackID   int64  `json:"rack_id"`
	RackName string `json:"rack_name"`
	// CheckID and EndedAt are those of its last check that was ended with every device marked; null
	// when it was never checked so.
	CheckID *int64  `json:"check_id" doc:"Its last check that was ended with every device of the rack marked; null when none was."`
	EndedAt *Millis `json:"ended_at" doc:"When that check was ended: the rack's last check, which health.rack_check_days counts from."`
	EndedBy string  `json:"ended_by"`
	// Partial is a check ended later with devices of the rack not marked: shown as one, and not
	// counted as the rack checked.
	Partial *CheckPartial `json:"partial" doc:"Its last check that was ended with devices not marked, when that is later than check_id; null when there is none."`
	// Found counts what that check found that is not as recorded, and Open what of that is not settled.
	Found int64 `json:"found"`
	Open  int64 `json:"open"`
	// Checking is the check that is open on it now, if any.
	Checking *int64 `json:"checking" doc:"The id of a check of it that is being done now; null when none is."`
	// Overdue says it was not checked within the days the setting health.rack_check_days allows.
	// A rack with no device is never due.
	Overdue bool `json:"overdue" doc:"Not checked within health.rack_check_days; always false while that is 0, and for a rack with no device in it."`
}

// CheckPartial is a check of a rack that was ended with devices of the rack not marked.
type CheckPartial struct {
	CheckID  int64  `json:"check_id"`
	EndedAt  Millis `json:"ended_at"`
	EndedBy  string `json:"ended_by"`
	Unmarked int64  `json:"unmarked" doc:"How many devices of the rack it left not marked."`
}
