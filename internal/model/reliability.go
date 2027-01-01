package model

// How dependable the devices of a place were over some time. A device counts for the time that it was watched: what a quiet
// time held for and what it was turned off on purpose for is left out, and said beside it.

// ReliabilityRules are what the numbers are worked out by, out of the settings.
type ReliabilityRules struct {
	Target       float64 `json:"target" doc:"For how much of the time devices are to be there, in percent, where a place has no target of its own."`
	Measure      string  `json:"measure" enum:"answers,critical" doc:"What a device is down by. answers: it did not answer over the way that it is used, or was off while it is on record as in use; critical: it had any critical issue."`
	Hours        string  `json:"hours" enum:"always,work" doc:"Which hours count: all, or the hours of work."`
	WorkDays     string  `json:"work_days" doc:"The days of work, as mon,tue,wed,thu,fri."`
	WorkFrom     string  `json:"work_from" doc:"When work begins, as 09:00."`
	WorkTo       string  `json:"work_to" doc:"When it ends. One that is no later than the beginning is of the next day."`
	BriefMinutes int64   `json:"brief_minutes" doc:"An issue that was over sooner is counted apart."`
	Planned      bool    `json:"planned" doc:"What happened in a quiet time is left out."`
}

// Lasted is how long some things took, in seconds.
type Lasted struct {
	Count   int64 `json:"count" doc:"How many it is of."`
	MeanS   int64 `json:"mean_s"`
	MedianS int64 `json:"median_s" doc:"Half of them took no longer."`
	P90S    int64 `json:"p90_s" doc:"Nine in ten took no longer."`
}

// ReliabilityNumbers are the numbers of some devices over some time. Seconds are those of all devices added up.
type ReliabilityNumbers struct {
	Devices      int64    `json:"devices" doc:"How many devices some time of counts."`
	Availability *float64 `json:"availability" required:"false" doc:"For how much of the time that counts the devices were there, in percent; null when no time counts."`
	Target       float64  `json:"target"`
	CountedS     int64    `json:"counted_s" doc:"The time that counts: what the devices were watched for, without what was planned and what they were off for."`
	DownS        int64    `json:"down_s" doc:"Of it, what they were down for."`
	PlannedS     int64    `json:"planned_s" doc:"Left out as a quiet time held."`
	OffS         int64    `json:"off_s" doc:"Left out as the device was turned off."`
	UnwatchedS   int64    `json:"unwatched_s" doc:"Left out as nobody knows: the device was not read for a while. What was before it was read first is not among it."`
	// These are of one device on average, which says more than the sum of a thousand does.
	DownEachS    float64 `json:"down_each_s" doc:"How long a device was down in the time, on average, as if it had counted for all of it."`
	AllowedEachS float64 `json:"allowed_each_s" doc:"How long a device may be down in all of the time, by the target: of a month that is under way in the whole month."`
	Burn         float64 `json:"burn" doc:"How fast what is allowed is used up: 1 when as much was down as the target lets be, 2 for twice as much."`

	Issues    int64   `json:"issues" doc:"The issues that began in the time."`
	Open      int64   `json:"open" doc:"Of these, those that are not over."`
	Brief     int64   `json:"brief" doc:"Beside them, those that went away by themselves within the minutes of the settings."`
	InPlanned int64   `json:"in_planned" doc:"Beside them, those that began in a quiet time."`
	Unacked   int64   `json:"unacked" doc:"Of the issues, those that were over without anybody having acknowledged them."`
	Repair    *Lasted `json:"repair,omitempty" doc:"From when an issue began until it was over (MTTR), of those that are."`
	Ack       *Lasted `json:"ack,omitempty" doc:"From when an issue began until somebody acknowledged it (MTTA), of those that were."`
	BetweenS  *int64  `json:"between_s" required:"false" doc:"How long a device ran between two issues, on average (MTBF); null without an issue."`
}

// ReliabilityMonth is a month of it.
type ReliabilityMonth struct {
	Month string `json:"month"`
	ReliabilityNumbers
}

// ReliabilityPlace is a site, a room or a team.
type ReliabilityPlace struct {
	Kind     string `json:"kind" enum:"site,room,team"`
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	SiteName string `json:"site_name,omitempty" doc:"The site of a room."`
	Own      bool   `json:"own" doc:"The target is its own; else it is that of its site or of the settings."`
	ReliabilityNumbers
	Parts []*float64 `json:"parts" nullable:"false" doc:"The availability in each part of the time, null where no time counts."`
}

// ReliabilityDevice is a device with what it was down for.
type ReliabilityDevice struct {
	ID           int64    `json:"id"`
	Name         string   `json:"name"`
	Kind         string   `json:"kind"`
	Maker        string   `json:"maker"`
	Model        string   `json:"model"`
	Rack         string   `json:"rack"`
	RoomID       *int64   `json:"room_id" required:"false"`
	Room         string   `json:"room"`
	Gone         bool     `json:"gone" doc:"It is deleted."`
	Availability *float64 `json:"availability" required:"false"`
	DownS        int64    `json:"down_s"`
	Issues       int64    `json:"issues"`
	Repair       *Lasted  `json:"repair,omitempty"`
}

// ReliabilityModel is all devices of a model.
type ReliabilityModel struct {
	Maker        string   `json:"maker"`
	Model        string   `json:"model"`
	Devices      int64    `json:"devices"`
	Availability *float64 `json:"availability" required:"false"`
	DownS        int64    `json:"down_s"`
	Issues       int64    `json:"issues"`
	BetweenS     *int64   `json:"between_s" required:"false"`
}

// ReliabilityKind is all issues of a kind.
type ReliabilityKind struct {
	Code    string  `json:"code"`
	Issues  int64   `json:"issues"`
	Devices int64   `json:"devices" doc:"How many devices had one."`
	Repair  *Lasted `json:"repair,omitempty"`
}

// ReliabilityOutage is one time that a device was down.
type ReliabilityOutage struct {
	DeviceID int64   `json:"device_id"`
	Device   string  `json:"device"`
	Rack     string  `json:"rack"`
	RoomID   *int64  `json:"room_id" required:"false"`
	Room     string  `json:"room"`
	Gone     bool    `json:"gone" doc:"The device is deleted."`
	IssueID  int64   `json:"issue_id" doc:"The issue that it began with."`
	Code     string  `json:"code"`
	From     Millis  `json:"from"`
	To       *Millis `json:"to" required:"false" doc:"Null when it is not over."`
	Seconds  int64   `json:"seconds" doc:"How much of it counts in the time that was asked for."`
}

// Reliability is how dependable the devices were over some time.
type Reliability struct {
	From  Millis           `json:"from"`
	To    Millis           `json:"to" doc:"The end of it, which is to come for the month that is under way."`
	Until Millis           `json:"until" doc:"Until when it is known: now, or the end."`
	Month string           `json:"month,omitempty" doc:"The month that it is of, as 2027-01; left out for the last days."`
	Zone  string           `json:"zone" doc:"The time zone that days and months begin in."`
	Rules ReliabilityRules `json:"rules"`
	Level string           `json:"level" enum:"critical,all" doc:"Which issues are counted: those that were critical at any time, or all of them."`
	// Since is the first moment that anything is known of.
	Since   *Millis             `json:"since" required:"false" doc:"Since when anything is known of any device; null for nothing yet."`
	Filling bool                `json:"filling" doc:"What was collected before this was kept is still being worked through."`
	All     ReliabilityNumbers  `json:"all"`
	Before  *ReliabilityNumbers `json:"before,omitempty" doc:"The same of the time before, as long as this one."`
	Months  []ReliabilityMonth  `json:"months" nullable:"false" doc:"The twelve months up to the one asked for, or up to now."`
	PartOf  string              `json:"part_of" enum:"day,month" doc:"Whether the parts are days or months."`
	Starts  []Millis            `json:"starts" nullable:"false" doc:"When each part begins."`
	Parts   []*float64          `json:"parts" nullable:"false" doc:"The availability in each part of the time."`
	Unread  int64               `json:"unread" doc:"Devices that are in use and were never read, and so are in none of this."`
	Places  []ReliabilityPlace  `json:"places" nullable:"false"`
	Devices []ReliabilityDevice `json:"devices" nullable:"false" doc:"Those that were down for longest or had most issues, at most 50."`
	Models  []ReliabilityModel  `json:"models" nullable:"false" doc:"The models with an issue or time down, the most first."`
	Kinds   []ReliabilityKind   `json:"kinds" nullable:"false"`
	Outages []ReliabilityOutage `json:"outages" nullable:"false" doc:"The longest times that a device was down, at most 50."`
}

// ReliabilityTargetInput is the target of a site, a room or a team. One of the three is set.
type ReliabilityTargetInput struct {
	SiteID *int64  `db:"site_id" json:"site_id,omitempty" minimum:"1"`
	RoomID *int64  `db:"room_id" json:"room_id,omitempty" minimum:"1"`
	TeamID *int64  `db:"team_id" json:"team_id,omitempty" minimum:"1"`
	Target float64 `db:"target" json:"target" minimum:"0" exclusiveMaximum:"100" doc:"In percent, as 99.95. 0 in a request takes it away: the place goes by that of its site or of the settings again."`
}

// ReliabilityTarget is a stored one.
type ReliabilityTarget struct {
	ID int64 `db:"id" json:"id"`
	ReliabilityTargetInput
	Name      string `json:"name" doc:"What the site, the room or the team is called."`
	Version   int64  `db:"version" json:"version"`
	UpdatedAt Millis `db:"updated_at" json:"updated_at"`
}
