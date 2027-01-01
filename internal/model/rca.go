package model

import (
	"cmp"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"strings"
)

// RCA: what went wrong, why, and what is done so that it does not come again (root cause analysis).

// The states of a report.
const (
	RCADraft  = "draft"
	RCAReview = "review"
	RCADone   = "done"
)

// RCACauseKinds are what a cause is of.
var RCACauseKinds = []string{"hardware", "firmware", "software", "config", "network", "power", "cooling", "work", "capacity", "design", "external", "unknown"}

// The most of each that a report holds.
const (
	// MostRCAEntries is how long a timeline gets: what was gathered past it is counted, and left out.
	MostRCAEntries = 500
	// MostRCAThings is how many devices and rooms it is of.
	MostRCAThings = 500
)

// RCAInput is what is written down of a report.
type RCAInput struct {
	Title     string  `db:"title" json:"title" minLength:"1" maxLength:"200" doc:"What happened, in one line."`
	State     string  `db:"state" json:"state,omitempty" enum:"draft,review,done" default:"draft" doc:"draft while it is being written, review while others read it, done once it is settled."`
	Severity  string  `db:"severity" json:"severity,omitempty" enum:"minor,major,critical" default:"major" doc:"How bad it was for those who use what stands there."`
	StartedAt *Millis `db:"started_at" json:"started_at" required:"false" doc:"When it began. Left out of a new one, when the first of its issues did."`
	NoticedAt *Millis `db:"noticed_at" json:"noticed_at" required:"false" doc:"When somebody knew of it. Left out of a new one, when the first of its issues was acknowledged."`
	EndedAt   *Millis `db:"ended_at" json:"ended_at" required:"false" doc:"When it was over; null while it is not. Left out of a new one, when the last of its issues ended, if all of them have."`
	Summary   string  `db:"summary" json:"summary,omitempty" maxLength:"10000" doc:"What happened, for whoever reads nothing else."`
	Impact    string  `db:"impact" json:"impact,omitempty" maxLength:"10000" doc:"What that did, and to whom."`
	Lessons   string  `db:"lessons" json:"lessons,omitempty" maxLength:"10000" doc:"What is known since: what went well, what did not."`
	// What follows is written as a whole each time.
	Things  []RCAThing  `db:"-" json:"things" required:"false" maxItems:"500" nullable:"false" doc:"What it was of: devices and rooms, all of them each time. The devices of its issues are added to them."`
	Issues  []RCAIssue  `db:"-" json:"issues" required:"false" maxItems:"500" nullable:"false" doc:"The issues that belong to it, by issue_id, all of them each time."`
	Causes  []RCACause  `db:"-" json:"causes" required:"false" maxItems:"50" nullable:"false" doc:"Why it happened, all of them each time."`
	Actions []RCAAction `db:"-" json:"actions" required:"false" maxItems:"100" nullable:"false" doc:"What was done and is to be done, all of them each time."`
}

// RCAThing is something that a report is of: a device, or with no device a whole room.
type RCAThing struct {
	Of       int64  `db:"rca_id" json:"-"`
	DeviceID *int64 `db:"device_id" json:"device_id" required:"false" minimum:"1" doc:"The device; null for a whole room, and once the device is deleted."`
	RoomID   *int64 `db:"room_id" json:"room_id" required:"false" minimum:"1" doc:"The room; that of the device while it is on record."`
	Name     string `db:"name" json:"name,omitempty" maxLength:"200" doc:"The device's name; empty for a room."`
	Model    string `db:"model" json:"model,omitempty" maxLength:"511" doc:"The device's maker and model."`
	Place    string `db:"place" json:"place,omitempty" maxLength:"300" doc:"Where it stands, in words; taken from it while it is on record."`
	// What is worked out.
	TeamID *int64 `db:"-" json:"team_id,omitempty" readOnly:"true" doc:"The team that the device is of, its own or that of its rack."`
	DownS  int64  `db:"-" json:"down_s,omitempty" readOnly:"true" doc:"How long it was down by the issues of the report, in seconds, by the rules of the reliability."`
}

// RCAIssue is an issue that belongs to a report. Of what is written only issue_id counts; the rest is what it said and when.
type RCAIssue struct {
	Of         int64     `db:"rca_id" json:"-"`
	IssueID    int64     `db:"issue_id" json:"issue_id" minimum:"1"`
	DeviceID   *int64    `db:"device_id" json:"device_id" required:"false" readOnly:"true"`
	DeviceName string    `db:"device_name" json:"device_name,omitempty" readOnly:"true"`
	Code       string    `db:"code" json:"-"`
	Issue      *RMAIssue `db:"issue" json:"issue,omitempty" required:"false" readOnly:"true" doc:"What it says, or said when it was last there."`
	OpenedAt   Millis    `db:"opened_at" json:"opened_at" required:"false" readOnly:"true"`
	AckedAt    *Millis   `db:"acked_at" json:"acked_at" required:"false" readOnly:"true"`
	ClosedAt   *Millis   `db:"closed_at" json:"closed_at" required:"false" readOnly:"true"`
}

// RCACause is one of the things without which it would not have happened, or not like this.
type RCACause struct {
	Of   int64  `db:"rca_id" json:"-"`
	Role string `db:"role" json:"role,omitempty" enum:"root,trigger,factor" default:"root" doc:"trigger: what set it off; root: without which it would not have been; factor: what made it likelier, longer or worse."`
	Kind string `db:"kind" json:"kind,omitempty" enum:"hardware,firmware,software,config,network,power,cooling,work,capacity,design,external,unknown" default:"unknown" doc:"What it is of. work: something that somebody did; design: how it was built, as with one feed where there should be two."`
	Text string `db:"text" json:"text" minLength:"1" maxLength:"10000"`
	Whys Lines  `db:"whys" json:"whys" required:"false" maxItems:"10" nullable:"false" doc:"The answers to one \"why\" after the other, the last of them the deepest."`
}

// RCAAction is something that was done about it, or is to be done.
type RCAAction struct {
	Of          int64   `db:"rca_id" json:"-"`
	Kind        string  `db:"kind" json:"kind,omitempty" enum:"fix,prevent,detect" default:"prevent" doc:"fix: what ended it; prevent: so that it does not come again; detect: so that it is noticed sooner."`
	Text        string  `db:"text" json:"text" minLength:"1" maxLength:"10000"`
	Owner       string  `db:"owner" json:"owner,omitempty" maxLength:"200" doc:"Who sees to it."`
	DueOn       *string `db:"due_on" json:"due_on" required:"false" format:"date" doc:"The day it is to be done by, as 2027-03-31."`
	DoneOn      *string `db:"done_on" json:"done_on" required:"false" format:"date" doc:"The day it was done; null while it is not. That of its work order once that is done."`
	WorkOrderID *int64  `db:"work_order_id" json:"work_order_id" required:"false" minimum:"1" doc:"The work order that it was made into: once that is done, this is."`
	RMAID       *int64  `db:"rma_id" json:"rma_id" required:"false" minimum:"1" doc:"The return that it is about."`
	// What is worked out.
	Work *RCALink `db:"-" json:"work,omitempty" readOnly:"true" doc:"The work order, for who sees it."`
	RMA  *RCALink `db:"-" json:"rma,omitempty" readOnly:"true" doc:"The return, for who sees it."`
	Late bool     `db:"-" json:"late,omitempty" readOnly:"true" doc:"It should have been done by now."`
}

// RCALink is something that a report names: a work order, a return, another report.
type RCALink struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	State string `json:"state" doc:"The state of a work order or a report, or the last step of a return."`
}

// Report is which report a part of one is of.
func (t RCAThing) Report() int64  { return t.Of }
func (i RCAIssue) Report() int64  { return i.Of }
func (c RCACause) Report() int64  { return c.Of }
func (a RCAAction) Report() int64 { return a.Of }

// Lines are lines of text, kept as a JSON array in one column.
type Lines []string

// Value stores them; none is an empty array.
func (l Lines) Value() (driver.Value, error) { return Tags(l).Value() }

// Scan reads them back.
func (l *Lines) Scan(src any) error { return (*Tags)(l).Scan(src) }

// RCASaid is what was recorded of something in a timeline, by what it is. A page says it in the language of its reader.
type RCASaid struct {
	IssueID int64     `json:"issue_id,omitempty"`
	Issue   *RMAIssue `json:"issue,omitempty" doc:"Of an issue: what it said."`
	// An entry of a log.
	Source  string `json:"source,omitempty" enum:",bmc,os" doc:"Of a line of a log: whose it is."`
	Kind    string `json:"kind,omitempty" doc:"Of a line of a log what it is of, as in listEvents; of an order what was ordered."`
	Part    string `json:"part,omitempty"`
	Message string `json:"message,omitempty" doc:"The machine's own words; empty for the words of a kernel where the reader is a viewer."`
	Times   int64  `json:"times,omitempty" doc:"How many times it was there, where that is more than once."`
	Last    Millis `json:"last,omitempty" doc:"When it was there the last time."`
	// A value that changed.
	Key string  `json:"key,omitempty" doc:"Of a value that changed: which."`
	Old RawJSON `json:"old,omitempty"`
	New RawJSON `json:"new,omitempty" doc:"What it is from then on; left out with old where they are too long."`
	// Something done: an order, work, a maintenance window.
	ID    int64  `json:"id,omitempty" doc:"Of a work order or a maintenance window its id."`
	Name  string `json:"name,omitempty" doc:"Of a work order its title, and of a maintenance window its reason; empty for who sees neither."`
	State string `json:"state,omitempty" doc:"How an order went, or how far the work order is."`
	Until Millis `json:"until,omitempty" doc:"When a maintenance window ends."`
}

// Value and Scan keep it as JSON in one column.
func (r RCASaid) Value() (driver.Value, error) {
	b, err := json.Marshal(r)
	// PostgreSQL reads no text with a zero byte in it, however it is written.
	return strings.ReplaceAll(string(b), `\u0000`, ""), err
}

// Scan reads it back.
func (r *RCASaid) Scan(src any) error {
	switch v := src.(type) {
	case string:
		return json.Unmarshal([]byte(v), r)
	case []byte:
		return json.Unmarshal(v, r)
	}
	return errors.New("an entry of a timeline: not text")
}

// RCAEntry is one line of a timeline.
type RCAEntry struct {
	ID         int64    `db:"id" json:"id"`
	At         Millis   `db:"at" json:"at"`
	Kind       string   `db:"kind" json:"kind" enum:"issue_opened,issue_acked,issue_closed,log,change,power,work,window,note" doc:"What it is: an issue that began, was acknowledged or ended; a line of a log; a value that changed; a power order; work that was done; a maintenance window; or what somebody wrote."`
	Ref        *string  `db:"ref" json:"-"`
	DeviceID   *int64   `db:"device_id" json:"device_id"`
	DeviceName string   `db:"device_name" json:"device_name"`
	Level      string   `db:"level" json:"level" enum:",info,warning,critical"`
	Said       *RCASaid `db:"said" json:"said,omitempty" doc:"What was recorded; left out of what somebody wrote."`
	Text       string   `db:"text" json:"text" doc:"What somebody wrote."`
	Actor      string   `db:"actor" json:"actor" doc:"Who did it or wrote it."`
	Private    bool     `db:"private" json:"-"`
	Pinned     bool     `db:"pinned" json:"pinned" doc:"It matters: the paper has it also where it leaves others out."`
	Hidden     bool     `db:"hidden" json:"hidden" doc:"It has nothing to do with it, and the paper leaves it out."`
}

// Line is what a line of a timeline says, in the words of the API: a page says it in the language of its reader.
func (e *RCAEntry) Line() string {
	s := e.Said
	if s == nil {
		return e.Text
	}
	word := func(list ...string) string {
		var out []string
		for _, v := range list {
			if v != "" {
				out = append(out, v)
			}
		}
		return strings.Join(out, " ")
	}
	switch e.Kind {
	case "issue_opened", "issue_acked", "issue_closed":
		if s.Issue == nil {
			return s.Name
		}
		return word(s.Issue.Code, s.Issue.Subject, s.Issue.Detail, s.Name)
	case "log":
		return word(s.Part, cmp.Or(s.Message, s.Kind))
	case "change":
		if len(s.New) == 0 && len(s.Old) == 0 {
			return s.Key
		}
		return word(s.Key+":", string(s.Old), "->", string(s.New))
	case "power":
		return word(s.Kind, s.State)
	}
	return word(s.Name, s.State)
}

// RCANumbers are what a report comes to.
type RCANumbers struct {
	Devices  int64  `json:"devices"`
	Rooms    int64  `json:"rooms"`
	LastedS  int64  `json:"lasted_s" doc:"From when it began until it was over, or until now, in seconds."`
	NoticedS *int64 `json:"noticed_s" doc:"From when it began until somebody knew; null while nobody does."`
	DownS    int64  `json:"down_s" doc:"How long its devices were down by its issues, all of them added up, by the rules of the reliability."`
	Open     int64  `json:"open" doc:"Its actions that are not done."`
	Late     int64  `json:"late" doc:"Those of them that should be."`
}

// RCAAlike is another report that has something in common with one.
type RCAAlike struct {
	RCALink
	StartedAt Millis `json:"started_at"`
	// Why says what, each once.
	Why []string `json:"why" nullable:"false" enum:"device,model,issue" doc:"device: a device of both; model: devices of one model with one kind of issue; issue: one kind of issue."`
}

// RCA is a stored report.
type RCA struct {
	Meta
	RCAInput
	UserID     *int64     `db:"user_id" json:"-"`
	DoneAt     *Millis    `db:"done_at" json:"done_at"`
	GatheredAt *Millis    `db:"gathered_at" json:"gathered_at" doc:"When the timeline was filled in last."`
	LeftOut    int64      `db:"left_out" json:"left_out" doc:"How many lines of the timeline there was no room for."`
	By         string     `db:"-" json:"by" doc:"Who wrote it down; empty once that person is deleted."`
	Numbers    RCANumbers `db:"-" json:"numbers"`
	// What getRca alone has.
	Entries []RCAEntry `db:"-" json:"entries,omitempty" doc:"The timeline, the first first; in getRca alone."`
	Alike   []RCAAlike `db:"-" json:"alike,omitempty" doc:"Other reports that have something in common with it, those with most first; in getRca alone."`
	Returns []RCALink  `db:"-" json:"returns,omitempty" doc:"The returns of its devices since it began; in getRca alone."`
}

// HidePrivate takes the words of kernels out of the timeline, for who is no operator of its devices.
func (r *RCA) HidePrivate() {
	for i := range r.Entries {
		if e := &r.Entries[i]; e.Private && e.Said != nil {
			e.Said.Message = ""
		}
	}
}

// RCANear is an issue that began at about the same time as others.
type RCANear struct {
	Issue
	Why []string `json:"why" nullable:"false" enum:"device,rack,circuit,code,room" doc:"What it has in common with them: the device, the rack, the circuit that feeds it, the kind of issue, or the room."`
}

// RCASuggestion is what a report of some issues begins with.
type RCASuggestion struct {
	StartedAt *Millis    `json:"started_at"`
	NoticedAt *Millis    `json:"noticed_at"`
	EndedAt   *Millis    `json:"ended_at"`
	Severity  string     `json:"severity" enum:"minor,major,critical"`
	Things    []RCAThing `json:"things" nullable:"false"`
	Issues    []Issue    `json:"issues" nullable:"false"`
	Near      []RCANear  `json:"near" nullable:"false" doc:"Other issues that began within 15 minutes of these, those with most in common first."`
	Alike     []RCAAlike `json:"alike" nullable:"false" doc:"The reports there are that have something in common with it."`
	Has       *RCALink   `json:"has" doc:"The report that one of the issues belongs to already; null when there is none."`
}

// RCAActionStep is a change of one action of a report. What is left out stays as it is.
type RCAActionStep struct {
	Done        *bool   `json:"done,omitempty" doc:"Whether it is done: true gives it the day done_on, or today."`
	DoneOn      *string `json:"done_on,omitempty" maxLength:"10" doc:"As 2027-03-31; empty for none."`
	Owner       *string `json:"owner,omitempty" maxLength:"200"`
	DueOn       *string `json:"due_on,omitempty" maxLength:"10" doc:"As 2027-03-31; empty for none."`
	WorkOrderID *int64  `json:"work_order_id,omitempty" minimum:"0" doc:"The work order that it was made into; 0 for none."`
	RMAID       *int64  `json:"rma_id,omitempty" minimum:"0" doc:"The return that it is about; 0 for none."`
	// NewWork makes the work order and the link to it in one write: one without the other would be an order that nobody knows
	// what for.
	NewWork *RCAWork `json:"new_work,omitempty" doc:"Makes the action into a new work order. It is done then once that is."`
}

// RCAWork is the work order that an action is made into.
type RCAWork struct {
	Title string `json:"title,omitempty" maxLength:"200" doc:"The first line of the action when left out."`
	Notes string `json:"notes,omitempty" maxLength:"10000" doc:"The title of the report and all of the action when left out."`
}

// RCATask is an action with the report that it is of.
type RCATask struct {
	RCAAction
	RCA      RCALink `json:"rca"`
	Nr       int     `json:"nr" doc:"Which of the report's actions it is, from 1."`
	Severity string  `json:"severity" enum:"minor,major,critical"`
	Done     bool    `json:"done"`
	Version  int64   `json:"version" doc:"That of the report, for If-Match."`
}

// RCAAnalysis is what the reports of some time come to.
type RCAAnalysis struct {
	From     Millis           `json:"from"`
	To       Millis           `json:"to"`
	Reports  int64            `json:"reports"`
	States   map[string]int64 `json:"states" doc:"Every state is present."`
	Months   []RCAMonth       `json:"months" nullable:"false" doc:"Each month of the time, the first first."`
	Causes   []RCACauseCount  `json:"causes" nullable:"false" doc:"By what the causes are of, those of most reports first. A report with two kinds counts for both."`
	LastedS  *int64           `json:"lasted_s" doc:"How long half of them lasted at most, in seconds; null without one that is over."`
	NoticedS *int64           `json:"noticed_s" doc:"How long it took at most for half of them until somebody knew."`
	DownS    int64            `json:"down_s"`
	Open     int64            `json:"open" doc:"Actions that are not done."`
	Late     int64            `json:"late" doc:"Those of them that should be."`
	Done     int64            `json:"done"`
	InTime   int64            `json:"in_time" doc:"Those done by their day, of due."`
	Due      int64            `json:"due" doc:"Those with a day that are done or should be."`
	Repeats  []RCARepeat      `json:"repeats" nullable:"false" doc:"What was there more than once, the most often first."`
}

// RCAMonth counts the reports of what began in a month.
type RCAMonth struct {
	Month    string `json:"month" doc:"As 2027-03."`
	Minor    int64  `json:"minor"`
	Major    int64  `json:"major"`
	Critical int64  `json:"critical"`
}

// RCACauseCount is a kind of cause with the reports that have one of it.
type RCACauseCount struct {
	Kind    string `json:"kind"`
	Reports int64  `json:"reports"`
	Root    int64  `json:"root" doc:"Those in which it is the root."`
	DownS   int64  `json:"down_s" doc:"How long the devices of those were down."`
}

// RCARepeat is something that is in more reports than one.
type RCARepeat struct {
	What     string    `json:"what" enum:"device,model,issue"`
	Name     string    `json:"name" doc:"The device or the model; empty for a kind of issue."`
	DeviceID *int64    `json:"device_id"`
	Code     string    `json:"code" doc:"The kind of issue; empty for a device."`
	Reports  []RCALink `json:"reports" nullable:"false"`
}
