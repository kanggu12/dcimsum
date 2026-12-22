package model

// AlertKinds are the ways a channel can send.
var AlertKinds = []string{"webhook", "slack", "teams", "email"}

// AlertErrors are the reasons a message did not arrive. The pages have words for each.
//
// address: there is none, or it is one this server does not send to. status: the receiver
// answered that it did not take the message. auth, recipient and no_tls are a mail server's: the
// sign-in refused, nobody it delivers to, no TLS offered. secret: the stored one could not be
// opened. off: the channel was turned off before the message was sent.
var AlertErrors = []string{"address", "unreachable", "timeout", "tls", "no_tls", "redirect", "status", "auth", "recipient", "protocol", "secret", "off"}

// AlertChannelFields is what a channel is besides its address and secret: which faults it tells
// of, in which language, and for email the server it goes through.
type AlertChannelFields struct {
	Name     string `db:"name" json:"name" minLength:"1" maxLength:"100"`
	Kind     string `db:"kind" json:"kind" enum:"webhook,slack,teams,email" doc:"How it sends. It cannot be changed later."`
	Enabled  bool   `db:"enabled" json:"enabled"`
	Language string `db:"language" json:"language,omitempty" enum:"en,ko" default:"en" doc:"The language the messages are written in."`
	Level    string `db:"level" json:"level,omitempty" enum:"warning,critical" default:"warning" doc:"The least serious fault it tells of."`
	// AfterMinutes leaves out what is over again soon.
	AfterMinutes int64 `db:"after_minutes" json:"after_minutes,omitempty" minimum:"0" maximum:"10080" doc:"Tell only of a fault that has lasted this many minutes."`
	TellEnded    bool  `db:"tell_ended" json:"tell_ended" doc:"Tell when a fault is over, too."`
	// RoomIDs are in a table of their own, so that a room a channel names cannot be deleted from
	// under it: with its only room gone the channel would tell of every room.
	RoomIDs []int64 `db:"-" json:"room_ids,omitempty" maxItems:"500" nullable:"false" doc:"Only faults in these rooms; none is everywhere."`
	Codes   Tags    `db:"codes" json:"codes,omitempty" maxItems:"100" nullable:"false" doc:"Only these kinds of fault; none is every kind."`

	MailHost     string `db:"mail_host" json:"mail_host,omitempty" maxLength:"255" doc:"The mail server, for email."`
	MailPort     int64  `db:"mail_port" json:"mail_port,omitempty" minimum:"0" maximum:"65535" doc:"The mail server's port; 0 is the usual one of mail_security."`
	MailSecurity string `db:"mail_security" json:"mail_security,omitempty" enum:"starttls,tls,none" default:"starttls" doc:"starttls turns to TLS after connecting (587), tls starts with it (465), none never does (25) and takes no password."`
	MailUser     string `db:"mail_user" json:"mail_user,omitempty" maxLength:"255" doc:"The user to sign in to the mail server as; empty signs in as nobody."`
	MailFrom     string `db:"mail_from" json:"mail_from,omitempty" maxLength:"320"`
	MailTo       Tags   `db:"mail_to" json:"mail_to,omitempty" maxItems:"50" nullable:"false"`
}

// AlertChannelInput is a channel as it is sent in. The address and the secret go in and never
// come back out of the API: whoever has the address of a Slack webhook can write to the channel.
type AlertChannelInput struct {
	AlertChannelFields
	Address *string `db:"-" json:"address,omitempty" maxLength:"4096" writeOnly:"true" doc:"The webhook's address, for webhook, slack and teams. Left out of a change, the stored one stays."`
	Secret  *string `db:"-" json:"secret,omitempty" maxLength:"4096" writeOnly:"true" doc:"The secret a webhook's messages are signed with, or the password for the mail server. Left out of a change, the stored one stays; empty takes it away."`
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
	Waiting    int64   `db:"-" json:"waiting" doc:"Messages that are still to be sent."`
}

// AlertSend is one message to one channel, in the log of what was sent.
type AlertSend struct {
	ID          int64  `db:"id" json:"id"`
	ChannelID   int64  `db:"channel_id" json:"channel_id"`
	ChannelName string `db:"-" json:"channel_name"`
	ChannelKind string `db:"-" json:"channel_kind"`
	Kind        string `db:"kind" json:"kind" enum:"issues,test"`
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
	Error    string  `db:"error" json:"error" doc:"Why the last try failed; empty when it did not. One of address, unreachable, timeout, tls, no_tls, redirect, status, auth, recipient, protocol, secret and off."`
	Detail   string  `db:"detail" json:"detail"`
	ResendOf *int64  `db:"resend_of" json:"resend_of"`
	By       string  `db:"created_by" json:"created_by" doc:"Who asked for it; empty when the server did."`

	CreatedAt Millis `db:"created_at" json:"created_at"`
}

// QuietTimeInput is a time in which nothing is told of a device, a rack, a room or, with none of
// them named, of anything.
type QuietTimeInput struct {
	RoomID   *int64 `db:"room_id" json:"room_id,omitempty" minimum:"1"`
	RackID   *int64 `db:"rack_id" json:"rack_id,omitempty" minimum:"1"`
	DeviceID *int64 `db:"device_id" json:"device_id,omitempty" minimum:"1" doc:"At most one of room_id, rack_id and device_id; none is everything."`
	StartsAt Millis `db:"starts_at" json:"starts_at,omitempty" doc:"Now when left out."`
	EndsAt   Millis `db:"ends_at" json:"ends_at"`
	Reason   string `db:"reason" json:"reason,omitempty" maxLength:"500"`
}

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
	By    string `db:"created_by" json:"created_by"`
	Scope string `db:"-" json:"scope" enum:"all,room,rack,device"`
	// Name is the device's, rack's or room's; empty for everything. Place is where a rack or a
	// device is.
	Name  string `db:"-" json:"name"`
	Place string `db:"-" json:"place"`
	State string `db:"-" json:"state" enum:"coming,now,over"`
	// WorkOrders are those that are to be done in it. When it is ended before it starts, or deleted,
	// they keep its time as their own.
	WorkOrders []WorkRef `db:"-" json:"work_orders" nullable:"false" doc:"The work orders still to be done in it. When it is ended before it starts, or deleted, they keep its time as their own."`
}

// WorkRef is a work order by its id and title.
type WorkRef struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}
