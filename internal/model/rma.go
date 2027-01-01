package model

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
)

// RMA: parts and devices that go back to their maker, and what comes for them.

// The steps of a return, each with its day.
const (
	RMARequested = "requested"
	RMAApproved  = "approved"
	RMASent      = "sent"
	RMAReceived  = "received"
	RMAClosed    = "closed"
)

// RMAReturn is the kind of issue of an old part that is to be sent back.
const RMAReturn = "life.rma_return"

// RMASteps are the steps of a kind of return, in the order they come.
func RMASteps(kind string) []string {
	switch kind {
	case "repair":
		return []string{RMARequested, RMAApproved, RMASent, RMAReceived, RMAClosed}
	case "credit":
		// Nothing comes for it but its price.
		return []string{RMARequested, RMAApproved, RMASent, RMAClosed}
	case "onsite":
		// Whoever comes brings the part and takes the old one.
		return []string{RMARequested, RMAApproved, RMAReceived, RMAClosed}
	}
	return []string{RMARequested, RMAApproved, RMAReceived, RMASent, RMAClosed}
}

// RMAInput is what is written down of a return.
type RMAInput struct {
	Vendor           string    `db:"vendor" json:"vendor" minLength:"1" maxLength:"200" doc:"Who it goes to: the maker, or whoever supports it."`
	Kind             string    `db:"kind" json:"kind,omitempty" enum:"advance,repair,onsite,credit" default:"advance" doc:"advance: the new part comes first and the old one is sent back after; repair: it is sent in and comes back; onsite: somebody comes with the part; credit: it is sent in for its price."`
	CaseNumber       string    `db:"case_number" json:"case_number,omitempty" maxLength:"100" doc:"The vendor's number for the fault."`
	RMANumber        string    `db:"rma_number" json:"rma_number,omitempty" maxLength:"100" doc:"The vendor's number for the return."`
	Contract         string    `db:"contract" json:"contract,omitempty" maxLength:"300" doc:"The support contract it is under. Taken from the first device that has one when it is left out of a new return."`
	Contact          string    `db:"contact" json:"contact,omitempty" maxLength:"500" doc:"Who asks for it, with telephone and mail."`
	VendorContact    string    `db:"vendor_contact" json:"vendor_contact,omitempty" maxLength:"500" doc:"Who answers for the vendor."`
	ShipTo           string    `db:"ship_to" json:"ship_to,omitempty" maxLength:"1000" doc:"The address that the new part goes to."`
	ReturnTo         string    `db:"return_to" json:"return_to,omitempty" maxLength:"1000" doc:"The address that the old part goes to."`
	RequestedOn      *string   `db:"requested_on" json:"requested_on" required:"false" format:"date" doc:"The day it was asked for, as 2027-03-31; null for one that is still being written."`
	ApprovedOn       *string   `db:"approved_on" json:"approved_on" required:"false" format:"date" doc:"The day the vendor agreed."`
	SentOn           *string   `db:"sent_on" json:"sent_on" required:"false" format:"date" doc:"The day the old part was sent."`
	ReceivedOn       *string   `db:"received_on" json:"received_on" required:"false" format:"date" doc:"The day the new or repaired part came."`
	ClosedOn         *string   `db:"closed_on" json:"closed_on" required:"false" format:"date" doc:"The day it was over. The outcome goes when this is taken away."`
	ReturnDue        *string   `db:"return_due" json:"return_due" required:"false" format:"date" doc:"The last day to send the old part back, for kind advance. From three days before it until the part is sent, its device has an issue (life.rma_return)."`
	SentCarrier      string    `db:"sent_carrier" json:"sent_carrier,omitempty" maxLength:"100" doc:"Who carries the old part."`
	SentTracking     string    `db:"sent_tracking" json:"sent_tracking,omitempty" maxLength:"100" doc:"Its tracking number."`
	ReceivedCarrier  string    `db:"received_carrier" json:"received_carrier,omitempty" maxLength:"100" doc:"Who carries the new part."`
	ReceivedTracking string    `db:"received_tracking" json:"received_tracking,omitempty" maxLength:"100" doc:"Its tracking number."`
	Outcome          string    `db:"outcome" json:"outcome,omitempty" enum:",replaced,repaired,credited,refused,withdrawn" doc:"How it ended; empty while it has not. Left out of one that is closed, what its kind ends with: replaced, repaired or credited."`
	Note             string    `db:"note" json:"note,omitempty" maxLength:"10000" doc:"What the statement for the vendor says besides."`
	Items            []RMAItem `db:"-" json:"items" minItems:"1" maxItems:"200" nullable:"false" doc:"What goes back, all of it each time."`
}

// RMAItem is a part, or a whole device, that goes back. What the device is is taken from it where the text is empty.
type RMAItem struct {
	DeviceID     *int64    `db:"device_id" json:"device_id" required:"false" minimum:"1" doc:"The device that the part is of, or that goes back itself; null for a part of none, and once the device is deleted."`
	RoomID       *int64    `db:"room_id" json:"room_id" required:"false" minimum:"1" doc:"The room it is in; that of the device while it is on record."`
	DeviceName   string    `db:"device_name" json:"device_name,omitempty" maxLength:"100"`
	DeviceModel  string    `db:"device_model" json:"device_model,omitempty" maxLength:"511" doc:"The device's maker and model."`
	DeviceSerial string    `db:"device_serial" json:"device_serial,omitempty" maxLength:"255"`
	AssetTag     string    `db:"asset_tag" json:"asset_tag,omitempty" maxLength:"100"`
	Place        string    `db:"place" json:"place,omitempty" maxLength:"300" doc:"Where the device stands, in words; taken from it while it is on record."`
	WarrantyEnds *string   `db:"warranty_ends" json:"warranty_ends" required:"false" format:"date" doc:"The last day of the device's warranty, as 2027-03-31; taken from it until the return is closed, and null when nobody has said."`
	Part         string    `db:"part" json:"part,omitempty" enum:"device,power_supply,disk,memory,gpu,nic,cpu,raid,fan,board,module,other" default:"other" doc:"What it is; device for the whole of it."`
	Slot         string    `db:"slot" json:"slot,omitempty" maxLength:"100" doc:"Where in the device it is, as getDeviceParts has it."`
	Manufacturer string    `db:"manufacturer" json:"manufacturer,omitempty" maxLength:"255" doc:"Who made the part."`
	Model        string    `db:"model" json:"model,omitempty" maxLength:"255"`
	PartNumber   string    `db:"part_number" json:"part_number,omitempty" maxLength:"255"`
	Serial       string    `db:"serial" json:"serial,omitempty" maxLength:"255"`
	Firmware     string    `db:"firmware" json:"firmware,omitempty" maxLength:"255"`
	Fault        string    `db:"fault" json:"fault,omitempty" maxLength:"10000" doc:"What is wrong with it."`
	Evidence     string    `db:"evidence" json:"evidence,omitempty" maxLength:"20000" doc:"What shows it: the lines of a log, a reading."`
	IssueID      *int64    `db:"issue_id" json:"issue_id" required:"false" minimum:"1" doc:"The issue it was written down from."`
	Issue        *RMAIssue `db:"issue" json:"issue,omitempty" doc:"What the issue said when this was written down from it. Where fault is still its text as a page says it, the statement says it in the language that it is printed in."`
	NewSerial    string    `db:"new_serial" json:"new_serial,omitempty" maxLength:"255" doc:"The serial number of what came for it."`
	SpareID      *int64    `db:"spare_id" json:"spare_id" required:"false" minimum:"1" doc:"The spare part that took its place meanwhile. createRma with take_spares takes it out of its room, and the step received with put_spares puts one back."`
	SpareMoved   string    `db:"spare_moved" json:"spare_moved,omitempty" enum:",taken,put" doc:"What was done with one of that spare part: taken out of its room for this return, or put back since. It is not written."`
	// TeamID is worked out, for who may change the return.
	TeamID *int64 `db:"-" json:"team_id,omitempty" doc:"The team that the device is of, its own or that of its rack. It is not written."`
	// Found is worked out from what collection saw last, for one return alone.
	Found string `db:"-" json:"found,omitempty" enum:",old,new,both,none" doc:"Which of the two serial numbers collection sees in the device now; empty where it sees none of the kind. It is not written."`
}

// RMAIssue is what an issue said when something was written down from it: the issue itself goes in time.
type RMAIssue struct {
	Code    string   `json:"code" maxLength:"100"`
	Subject string   `json:"subject,omitempty" maxLength:"500"`
	Level   string   `json:"level,omitempty" enum:",warning,critical"`
	Reading *float64 `json:"value,omitempty"`
	Limit   *float64 `json:"limit,omitempty"`
	Unit    string   `json:"unit,omitempty" maxLength:"50"`
	Detail  string   `json:"detail,omitempty" maxLength:"2000"`
}

// Value and Scan keep it as JSON in one column.
func (i RMAIssue) Value() (driver.Value, error) {
	b, err := json.Marshal(i)
	// PostgreSQL reads no text with a zero byte in it, however it is written.
	return strings.ReplaceAll(string(b), `\u0000`, ""), err
}

// Scan reads it back.
func (i *RMAIssue) Scan(src any) error {
	switch v := src.(type) {
	case string:
		return json.Unmarshal([]byte(v), i)
	case []byte:
		return json.Unmarshal(v, i)
	}
	return errors.New("the issue of a return: not text")
}

// RMANote is what somebody wrote down about a return.
type RMANote struct {
	ID    int64  `db:"id" json:"id"`
	At    Millis `db:"at" json:"at"`
	Actor string `db:"actor" json:"actor"`
	Text  string `db:"text" json:"text"`
}

// RMA is a stored return.
type RMA struct {
	Meta
	RMAInput
	UserID *int64 `db:"user_id" json:"-"`
	By     string `db:"-" json:"by" doc:"Who wrote it down; empty once that person is deleted."`
	Name   string `db:"-" json:"name" doc:"The vendor and the number people know it by: that of the return, or that of the fault, or its id here."`
	// What the days say, so that nobody has to know the order of each kind.
	Stage string    `db:"-" json:"stage" enum:"draft,requested,approved,sent,received,closed" doc:"The last step that has a day; draft before the first."`
	Next  string    `db:"-" json:"next" enum:",requested,approved,sent,received,closed" doc:"The step that comes next; empty once it is closed."`
	Steps []string  `db:"-" json:"steps" nullable:"false" doc:"The steps of its kind, in their order."`
	Late  bool      `db:"-" json:"late" doc:"The old part should have been sent back by now."`
	Notes []RMANote `db:"-" json:"notes,omitempty" doc:"What people wrote down about it, the oldest first; in getRma alone."`
}

// RMAStep is one step of a return that is done, with what is known from then on. What is left out stays as it is.
type RMAStep struct {
	Step       string   `json:"step" enum:"requested,approved,sent,received,closed"`
	On         string   `json:"on,omitempty" format:"date" doc:"The day of it, as 2027-03-31; today when it is left out."`
	CaseNumber string   `json:"case_number,omitempty" maxLength:"100"`
	RMANumber  string   `json:"rma_number,omitempty" maxLength:"100"`
	ReturnDue  string   `json:"return_due,omitempty" format:"date" doc:"The last day to send the old part back."`
	Carrier    string   `json:"carrier,omitempty" maxLength:"100" doc:"Who carries what is sent or received with this step."`
	Tracking   string   `json:"tracking,omitempty" maxLength:"100" doc:"Its tracking number."`
	NewSerials []string `json:"new_serials,omitempty" maxItems:"200" doc:"The serial numbers of what came, in the order of the items; an empty one leaves that item as it is."`
	PutSpares  bool     `json:"put_spares,omitempty" doc:"With received: put one back of each spare part that took the place of an item. It is done once: what was put back already is left."`
	Outcome    string   `json:"outcome,omitempty" enum:",replaced,repaired,credited,refused,withdrawn" doc:"With closed: how it ended. Left out, what its kind ends with: replaced, repaired or credited."`
	Note       string   `json:"note,omitempty" maxLength:"10000" doc:"Something to write down with it."`
}

// day is the day of a step.
func (r *RMAInput) day(step string) **string {
	return map[string]**string{RMARequested: &r.RequestedOn, RMAApproved: &r.ApprovedOn, RMASent: &r.SentOn, RMAReceived: &r.ReceivedOn, RMAClosed: &r.ClosedOn}[step]
}

// SetDay gives a step its day.
func (r *RMAInput) SetDay(step, day string) { *r.day(step) = &day }

// Fill works out what the days say. today is the installation's day.
func (r *RMA) Fill(today string) {
	r.Steps, r.Stage, r.Next = RMASteps(r.Kind), "draft", ""
	last := -1
	for i, s := range r.Steps {
		if *r.day(s) != nil {
			r.Stage, last = s, i
		}
	}
	// A step that was passed over is not asked for once a later one has its day.
	if last+1 < len(r.Steps) {
		r.Next = r.Steps[last+1]
	}
	r.Late = r.Owes() && *r.ReturnDue < today
	number := r.RMANumber
	if number == "" {
		number = r.CaseNumber
	}
	if number == "" && r.ID != 0 {
		number = "#" + strconv.FormatInt(r.ID, 10)
	}
	r.Name = r.Vendor + " " + number
}

// Owes is whether an old part is still to be sent back by a day.
func (r *RMAInput) Owes() bool {
	return r.Kind == "advance" && r.ReturnDue != nil && r.SentOn == nil && r.ClosedOn == nil
}

// Ends is how a return of its kind ends when nobody says.
func (r *RMAInput) Ends() string {
	switch r.Kind {
	case "repair":
		return "repaired"
	case "credit":
		return "credited"
	}
	return "replaced"
}

// Has is whether a kind of return has a step.
func (r *RMAInput) Has(step string) bool { return slices.Contains(RMASteps(r.Kind), step) }
