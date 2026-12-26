package model

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"time"
)

// AlertKinds are the ways a channel can send.
var AlertKinds = []string{"webhook", "slack", "teams", "email", "discord", "telegram", "pagerduty", "googlechat", "mattermost", "ntfy", "jira", "servicenow"}

// AlertErrors are the reasons a message did not arrive. The pages have words for each.
//
// address: there is none, or it is one this server does not send to. status: the receiver
// answered that it did not take the message. auth, recipient and no_tls are a mail server's: the
// sign-in refused, nobody it delivers to, no TLS offered. A service that knows who asks says auth as
// well, permission when that one may not do it, and recipient for a chat, a topic or a project it does
// not have. secret: the stored one could not be opened. off: the channel was turned off before the
// message was sent.
var AlertErrors = []string{"address", "unreachable", "timeout", "tls", "no_tls", "redirect", "status", "auth", "permission", "recipient", "protocol", "secret", "off"}

// AlertChannelFields is what a channel is besides its address and secret: which faults it tells
// of, in which language, and for email the server it goes through.
type AlertChannelFields struct {
	Name     string `db:"name" json:"name" minLength:"1" maxLength:"100"`
	Kind     string `db:"kind" json:"kind" enum:"webhook,slack,teams,email,discord,telegram,pagerduty,googlechat,mattermost,ntfy,jira,servicenow" doc:"How it sends. It cannot be changed later. jira and servicenow open a ticket for each issue, and pagerduty an alert."`
	Enabled  bool   `db:"enabled" json:"enabled"`
	Language string `db:"language" json:"language,omitempty" enum:"en,ko" default:"en" doc:"The language the messages are written in."`
	Level    string `db:"level" json:"level,omitempty" enum:"warning,critical" default:"warning" doc:"The least serious fault it tells of."`
	// AfterMinutes leaves out what is over again soon.
	AfterMinutes int64 `db:"after_minutes" json:"after_minutes,omitempty" minimum:"0" maximum:"10080" doc:"Tell only of a fault that has lasted this many minutes."`
	TellEnded    bool  `db:"tell_ended" json:"tell_ended" doc:"Tell when a fault is over, too."`
	// RoomIDs are in a table of their own, so that a room a channel names cannot be deleted from
	// under it: with its only room gone the channel would tell of every room.
	RoomIDs []int64 `db:"-" json:"room_ids,omitempty" maxItems:"500" nullable:"false" doc:"Only faults in these rooms; none is everywhere."`
	Codes   Tags    `db:"codes" json:"codes,omitempty" maxItems:"100" nullable:"false" doc:"Only these kinds of fault, beside those of groups; none in both is every kind."`
	Groups  Tags    `db:"code_groups" json:"groups,omitempty" maxItems:"20" nullable:"false" enum:"access,hardware,power,capacity,software,warranty,dcimsum" doc:"Only the kinds of fault of these groups, those that join a group later among them."`
	// Only and Except are by what the fault is of. All of Only has to hold, and none of Except.
	Only   AlertDevices `db:"match_only" json:"only,omitempty" doc:"Only faults of these. Of each list that has something in it one has to hold. A fault of no device has no role and no kind, and one of a room no team."`
	Except AlertExcept  `db:"match_except" json:"except,omitempty" doc:"Leave out the faults that one of these holds for."`
	Hours  AlertHours   `db:"hours" json:"hours,omitempty" doc:"When it tells; with no days, always. What it does not tell then it tells when its time comes, if it is still wrong."`

	RepeatHours int64 `db:"repeat_hours" json:"repeat_hours,omitempty" minimum:"0" maximum:"168" doc:"Tell again of a fault that is still there and that nobody has said they know of after so many hours; 0 is never. Faults of the group warranty and old secrets are told once."`
	// PassTo is a channel by its id. It is no reference in the database: a copy of one puts in the channels one
	// after the other, and this may be of a later one. DeleteAlertChannel empties it.
	PassTo           *int64 `db:"pass_to" json:"pass_to,omitempty" minimum:"1" doc:"The channel, by its id, that is told of a fault that nobody has said they know of within pass_after_minutes, whatever that channel's own conditions are."`
	PassAfterMinutes int64  `db:"pass_after_minutes" json:"pass_after_minutes,omitempty" minimum:"0" maximum:"1440"`
	PassedOnly       bool   `db:"passed_only" json:"passed_only,omitempty" doc:"Tell of nothing but what other channels pass on."`
	TellAcked        bool   `db:"tell_acked" json:"tell_acked,omitempty" doc:"Tell who said that they know of a fault it told of."`
	AliveMinutes     int64  `db:"alive_minutes" json:"alive_minutes,omitempty" minimum:"0" maximum:"1440" doc:"Send a sign that dcimsum works every so many minutes, for a receiver that raises an alarm when none comes; 1440 is every day at 09:00. 0 sends none."`

	TitleTemplate string `db:"title_template" json:"title_template,omitempty" maxLength:"200" doc:"How the title reads, with {title}, {opened}, {ended}, {critical}, {warning} and {site} put in; empty for the usual one."`
	LineTemplate  string `db:"line_template" json:"line_template,omitempty" maxLength:"500" doc:"How the line of one fault reads, with {level}, {device}, {what}, {part}, {value}, {limit}, {room}, {rack}, {since} and {url} put in; empty for the usual one."`

	MailHost     string `db:"mail_host" json:"mail_host,omitempty" maxLength:"255" doc:"The mail server, for email."`
	MailPort     int64  `db:"mail_port" json:"mail_port,omitempty" minimum:"0" maximum:"65535" doc:"The mail server's port; 0 is the usual one of mail_security."`
	MailSecurity string `db:"mail_security" json:"mail_security,omitempty" enum:"starttls,tls,none" default:"starttls" doc:"starttls turns to TLS after connecting (587), tls starts with it (465), none never does (25) and takes no password."`
	MailUser     string `db:"mail_user" json:"mail_user,omitempty" maxLength:"255" doc:"The user to sign in to the mail server as; empty signs in as nobody."`
	MailFrom     string `db:"mail_from" json:"mail_from,omitempty" maxLength:"320"`
	MailTo       Tags   `db:"mail_to" json:"mail_to,omitempty" maxItems:"50" nullable:"false"`

	Server  string `db:"server" json:"server,omitempty" maxLength:"500" doc:"The address of the server, for jira, servicenow and ntfy (https://ntfy.sh when it is empty). For pagerduty https://events.eu.pagerduty.com is the service region EU, and empty is the US. For telegram, a Bot API server of one's own."`
	Account string `db:"account" json:"account,omitempty" maxLength:"320" doc:"Who the secret signs in as: the email address of an account of Jira Cloud, a user of a Jira Data Center or a ServiceNow. Without one, the secret is a personal access token of the Jira or an API key of the ServiceNow."`
	Target  string `db:"target" json:"target,omitempty" maxLength:"200" doc:"Where a message goes on that server: the id of a Telegram chat, with /N for a topic of a forum, or its @name; the topic of an ntfy."`
	// The number of a chat says nothing to a person, and Telegram names a chat only while somebody writes in it.
	TargetName string      `db:"target_name" json:"target_name,omitempty" maxLength:"200" doc:"The name of the Telegram chat, to be shown."`
	Ticket     AlertTicket `db:"ticket" json:"ticket,omitempty" doc:"What the tickets are like that it opens, for jira and servicenow."`
}

// AlertDevices are what faults are of, by where and what they are.
type AlertDevices struct {
	RackIDs []int64  `json:"rack_ids,omitempty" maxItems:"500" nullable:"false"`
	RoleIDs []int64  `json:"role_ids,omitempty" maxItems:"100" nullable:"false"`
	TeamIDs []int64  `json:"team_ids,omitempty" maxItems:"100" nullable:"false" doc:"The team that the device is of, by itself or by its rack, or the rack for a fault of a rack."`
	Tags    []string `json:"tags,omitempty" maxItems:"100" nullable:"false" doc:"One of these tags; for a fault of a rack, of the rack."`
	Kinds   []string `json:"kinds,omitempty" maxItems:"20" nullable:"false" enum:"server,switch,storage,pdu,ups,cooling,sensor,patch_panel,other"`
	Names   []string `json:"names,omitempty" maxItems:"100" nullable:"false" doc:"The device's name, or the rack's for a fault of a rack; * stands for any text, as in gpu*."`
	Fields  []string `json:"fields,omitempty" maxItems:"100" maxLength:"2100" nullable:"false" doc:"The value of a custom field (/fields), as team=Operations: of the device, or of its rack where the device has none, and for a fault of a rack of the rack. Of several values of one field one has to hold, and each field that is named; team= is one without a value."`
}

// AlertExcept are what a channel leaves out.
type AlertExcept struct {
	AlertDevices
	RoomIDs []int64  `json:"room_ids,omitempty" maxItems:"500" nullable:"false"`
	Groups  []string `json:"groups,omitempty" maxItems:"20" nullable:"false" enum:"access,hardware,power,capacity,software,warranty,dcimsum"`
	Codes   []string `json:"codes,omitempty" maxItems:"100" nullable:"false"`
}

// AlertHours is when a channel tells: on some days of the week, from one time of the day to another, in the time
// zone of the installation. To before From goes past midnight, and is of the day that it begins on.
type AlertHours struct {
	Days    []int64 `json:"days,omitempty" maxItems:"7" minimum:"1" maximum:"7" nullable:"false" doc:"The days of the week, 1 for Monday to 7 for Sunday; none is always."`
	From    string  `json:"from,omitempty" pattern:"^([01][0-9]|2[0-3]):[0-5][0-9]$" doc:"As 09:00."`
	To      string  `json:"to,omitempty" pattern:"^([01][0-9]|2[0-3]):[0-5][0-9]$" doc:"As 18:00; the same as from is the whole day."`
	Outside string  `json:"outside,omitempty" enum:"none,critical" doc:"What it tells at other times: nothing, or what is critical."`
}

// toJSON and fromJSON keep a value in a column as JSON.
func toJSON(v any) (driver.Value, error) {
	b, err := json.Marshal(v)
	return string(b), err
}

func fromJSON(src, into any) error {
	switch v := src.(type) {
	case string:
		return json.Unmarshal([]byte(v), into)
	case []byte:
		return json.Unmarshal(v, into)
	}
	return errors.New("a condition is not text")
}

// Value and Scan store them as JSON.
func (a AlertDevices) Value() (driver.Value, error) { return toJSON(a) }
func (a *AlertDevices) Scan(src any) error          { return fromJSON(src, a) }
func (a AlertExcept) Value() (driver.Value, error)  { return toJSON(a) }
func (a *AlertExcept) Scan(src any) error           { return fromJSON(src, a) }
func (a AlertHours) Value() (driver.Value, error)   { return toJSON(a) }
func (a *AlertHours) Scan(src any) error            { return fromJSON(src, a) }

// On is whether at falls into the hours, in the zone of at; with no days it always does.
func (a AlertHours) On(at time.Time) bool {
	if len(a.Days) == 0 {
		return true
	}
	from, err1 := time.Parse("15:04", a.From)
	to, err2 := time.Parse("15:04", a.To)
	if err1 != nil || err2 != nil {
		return true
	}
	of := func(t time.Time) int { return t.Hour()*60 + t.Minute() }
	begin, end, now := of(from), of(to), of(at)
	day := func(t time.Time) bool {
		d := int64(t.Weekday())
		if d == 0 {
			d = 7
		}
		for _, v := range a.Days {
			if v == d {
				return true
			}
		}
		return false
	}
	if begin < end {
		return day(at) && now >= begin && now < end
	}
	// Past midnight, or the whole day when both are the same.
	return day(at) && now >= begin || day(at.AddDate(0, 0, -1)) && now < end
}

// First is the first time from one time to another at which it tells of something, critical or not, and false when
// there is none.
func (a AlertHours) First(from, to time.Time, critical bool) (time.Time, bool) {
	if a.On(from) || critical && a.Outside == "critical" {
		return from, true
	}
	begin, err := time.Parse("15:04", a.From)
	if err != nil {
		return from, true
	}
	for n := range 9 {
		// A time that the clocks skip on that day is given as another one near it, at which the hours may not have begun yet, or
		// have for a while: the first minute round it at which they have.
		near := time.Date(from.Year(), from.Month(), from.Day()+n, begin.Hour(), begin.Minute(), 0, 0, from.Location())
		for m := -2 * 60; m <= 2*60; m++ {
			if at := near.Add(time.Duration(m) * time.Minute); at.After(from) && at.Before(to) && a.On(at) {
				return at, true
			}
		}
	}
	return time.Time{}, false
}

// AlertChannelInput is a channel as it is sent in. The address and the secret go in and never
// come back out of the API: whoever has the address of a Slack webhook can write to the channel.
type AlertChannelInput struct {
	AlertChannelFields
	Address *string `db:"-" json:"address,omitempty" maxLength:"4096" writeOnly:"true" doc:"The webhook's address, for webhook, slack, teams, discord, googlechat and mattermost. Left out of a change, the stored one stays."`
	Secret  *string `db:"-" json:"secret,omitempty" maxLength:"4096" writeOnly:"true" doc:"The secret a webhook's messages are signed with, the password for the mail server, the token of a Telegram bot, a Jira or an ntfy, the integration key of a PagerDuty, or the password or API key of a ServiceNow. Left out of a change, the stored one stays; empty takes it away."`
	// Existing is asked of those that have something of their own for each issue: three hundred old issues are one
	// message to a chat, and three hundred tickets.
	Existing bool `db:"-" json:"existing,omitempty" writeOnly:"true" doc:"For pagerduty, jira and servicenow: tell also of the issues that are there when the channel is added, that a change of its conditions takes in, or that are left when a jira or a servicenow goes to another server from now on. Without it, it begins with what comes after. The other kinds always tell of them, in one message."`
}

// AlertTryInput is a channel that is tried or looked at before it is saved.
type AlertTryInput struct {
	AlertChannelInput
	ID int64 `db:"-" json:"id,omitempty" minimum:"0" doc:"The stored channel whose address and secret are used where none are given; 0 for a new one. A password is used for its own server and user alone."`
}

// AlertChannel is a stored channel, without its address and secret.
type AlertChannel struct {
	Meta
	AlertChannelFields
	// AddressHint is the server of the address and its last few characters: enough to tell two
	// channels apart, not enough to use.
	AddressHint string `db:"address_hint" json:"address_hint"`
	HasSecret   bool   `db:"has_secret" json:"has_secret"`
	// How the last message went, so that a channel that has stopped working shows it.
	LastSentAt *Millis `db:"-" json:"last_sent_at"`
	LastError  string  `db:"-" json:"last_error" doc:"Why the last message did not arrive; empty when it did."`
	LastDetail string  `db:"-" json:"last_detail"`
	FailedAt   *Millis `db:"failed_at" json:"failing_since" doc:"Since when its messages do not arrive; null when they do."`
	Waiting    int64   `db:"-" json:"waiting" doc:"Messages that are still to be sent."`
	// How the last reading of its tickets' states went.
	ReadAt     *Millis `db:"read_at" json:"read_at" doc:"When the states of its tickets were last read, for jira and servicenow."`
	ReadError  string  `db:"read_error" json:"read_error" doc:"Why the last reading of them failed, as last_error; empty when it did not."`
	ReadDetail string  `db:"read_detail" json:"read_detail"`
	// Refused are single tickets that take nothing more, which says nothing of the channel.
	Refused []RefusedTicket `db:"-" json:"refused" nullable:"false" doc:"Tickets of a jira or a servicenow that took nothing the last time, as an archived one, while others do: each is tried again by itself from hour to hour."`
}

// AlertSend is one message to one channel, in the log of what was sent.
type AlertSend struct {
	ID          int64  `db:"id" json:"id"`
	ChannelID   int64  `db:"channel_id" json:"channel_id"`
	ChannelName string `db:"-" json:"channel_name"`
	ChannelKind string `db:"-" json:"channel_kind"`
	Kind        string `db:"kind" json:"kind" enum:"issues,test,alive" doc:"alive is a sign that dcimsum works."`
	// Key is the same for every try at one message, so that a receiver can tell a message it
	// already has from a new one.
	Key   string `db:"key" json:"key"`
	Title string `db:"title" json:"title"`
	// How many faults it told of, which began and which were over.
	Opened int64 `db:"opened" json:"opened"`
	Ended  int64 `db:"ended" json:"ended"`

	State    string  `db:"state" json:"state" enum:"waiting,sent,failed"`
	Attempts int64   `db:"attempts" json:"attempts"`
	NextAt   *Millis `db:"next_at" json:"next_at"`
	TriedAt  *Millis `db:"tried_at" json:"tried_at"`
	DoneAt   *Millis `db:"done_at" json:"done_at"`
	Status   *int64  `db:"status" json:"status" doc:"What the receiver answered: an HTTP status or an SMTP code."`
	Error    string  `db:"error" json:"error" doc:"Why the last try failed; empty when it did not. One of address, unreachable, timeout, tls, no_tls, redirect, status, auth, permission, recipient, protocol, secret and off."`
	Detail   string  `db:"detail" json:"detail"`
	ResendOf *int64  `db:"resend_of" json:"resend_of"`
	By       string  `db:"created_by" json:"created_by" doc:"Who asked for it; empty when the server did."`
	// TicketID is the ticket it opens or adds to, and Step how much of it has been taken: a message that takes
	// several requests goes on from there.
	TicketID *int64  `db:"ticket_id" json:"-"`
	Ticket   *Ticket `db:"-" json:"ticket" doc:"The ticket it opened or added to; null for a channel that opens none."`
	Step     int64   `db:"step" json:"-"`

	CreatedAt Millis `db:"created_at" json:"created_at"`
}

// QuietTimeInput is a time in which nothing is told of a device, a rack, a room, several of them or, with none of
// them named, of anything.
type QuietTimeInput struct {
	RoomID   *int64 `db:"room_id" json:"room_id,omitempty" minimum:"1"`
	RackID   *int64 `db:"rack_id" json:"rack_id,omitempty" minimum:"1"`
	DeviceID *int64 `db:"device_id" json:"device_id,omitempty" minimum:"1" doc:"At most one of room_id, rack_id and device_id. With none of them and nothing in the lists, it is for everything."`
	// The lists are in a table of their own, and Many says that there are any: with everything they name deleted, it
	// covers nothing, and not everything.
	RoomIDs   []int64  `db:"-" json:"room_ids,omitempty" maxItems:"200" nullable:"false" doc:"Several rooms, racks and devices, in place of the one."`
	RackIDs   []int64  `db:"-" json:"rack_ids,omitempty" maxItems:"500" nullable:"false"`
	DeviceIDs []int64  `db:"-" json:"device_ids,omitempty" maxItems:"1000" nullable:"false"`
	StartsAt  Millis   `db:"starts_at" json:"starts_at,omitempty" doc:"Now when left out."`
	EndsAt    Millis   `db:"ends_at" json:"ends_at"`
	Weekdays  Weekdays `db:"weekdays" json:"weekdays,omitempty" maxItems:"7" minimum:"1" maximum:"7" nullable:"false" doc:"It comes again every week on these days, 1 for Monday to 7 for Sunday, at the time of day it starts now: the times are then those of the one that is on or comes next. None is once."`
	Reason    string   `db:"reason" json:"reason,omitempty" maxLength:"500"`
}

// Weekdays are days of the week, 1 for Monday to 7 for Sunday.
type Weekdays []int64

// Value and Scan keep them as JSON.
func (d Weekdays) Value() (driver.Value, error) {
	if d == nil {
		return "[]", nil
	}
	return toJSON([]int64(d))
}
func (d *Weekdays) Scan(src any) error { return fromJSON(src, (*[]int64)(d)) }

// Calendar is the address at which a user's calendar program reads the maintenance windows, without the
// address itself.
type Calendar struct {
	CreatedAt *Millis `json:"created_at" doc:"When it was made; null when there is none."`
	UsedAt    *Millis `json:"used_at" doc:"When it was last read, to the minute; null when it never was."`
}

// QuietTime is a stored quiet time.
type QuietTime struct {
	Meta
	QuietTimeInput
	Weekly
	By    string `db:"created_by" json:"created_by"`
	Many  bool   `db:"many" json:"-"`
	Scope string `db:"-" json:"scope" enum:"all,room,rack,device,many" doc:"many is for the rooms, racks and devices in the lists."`
	// Name is the device's, rack's or room's, or those of the lists; empty for everything. Place is where a rack or
	// a device is.
	Name  string `db:"-" json:"name"`
	Place string `db:"-" json:"place"`
	// Targets are what one for several is for, by name.
	Targets []QuietTarget `db:"-" json:"targets,omitempty" nullable:"false"`
	State   string        `db:"-" json:"state" enum:"coming,now,over"`
	// WorkOrders are those that are to be done in it. When it is ended before it starts, or deleted,
	// they keep its time as their own.
	WorkOrders []WorkRef `db:"-" json:"work_orders" nullable:"false" doc:"The work orders still to be done in it. When it is ended before it starts, or deleted, they keep its time as their own."`
}

// Weekly is what one that comes every week has beside the times of the one that is on or comes next: when it
// begins by the clock, in seconds of the day, and how long it is, in milliseconds. The times alone do not say
// either: one was ended early, or began an hour later on the day the clocks were set forward.
type Weekly struct {
	Clock int64 `db:"clock" json:"-"`
	Lasts int64 `db:"lasts" json:"-"`
}

// QuietTarget is one of several things a quiet time is for.
type QuietTarget struct {
	Scope string `json:"scope" enum:"room,rack,device"`
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Place string `json:"place"`
}

// WorkRef is a work order by its id and title.
type WorkRef struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}
