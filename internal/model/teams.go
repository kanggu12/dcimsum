package model

// PlaceInput is a site or a room that somebody is given, and what they may do there.
type PlaceInput struct {
	SiteID *int64 `db:"site_id" json:"site_id,omitempty" minimum:"1" doc:"A site with all of its rooms, those that are added later among them. Either this or room_id."`
	RoomID *int64 `db:"room_id" json:"room_id,omitempty" minimum:"1" doc:"One room."`
	Role   string `db:"role" json:"role" enum:"viewer,operator" doc:"What they may do there."`
}

// Place is a place that somebody is given, by name.
type Place struct {
	PlaceInput
	SiteName string `db:"-" json:"site_name" doc:"The site, also of a room."`
	RoomName string `db:"-" json:"room_name" doc:"Empty for a whole site."`
}

// Owner is whose a rack or a device is.
type Owner struct {
	TeamID *int64 `db:"team_id" json:"team_id" required:"false" minimum:"1" doc:"The team it is of; null for none. A device without one is of the team that its rack is of."`
}

// TeamRef names a team.
type TeamRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Mark string `json:"mark" doc:"A few letters for it where its name has no room; its name when it has none."`
	// Inherited is of a device: the team is that of its rack.
	Inherited bool `json:"inherited,omitempty" doc:"Of a device: it is the team of its rack, and the device has none of its own."`
	// ByGroup is of a user: they are in the team because of a group of their identity provider.
	ByGroup bool `json:"by_group,omitempty" doc:"Of a user: they are of it by a group of their identity provider."`
}

// RackOfOthers is what a person sees of a rack that is not all theirs to see.
type RackOfOthers struct {
	Team *TeamRef `db:"-" json:"team" required:"false" doc:"The team it is of; null for none."`
	// NameOnly is a rack of somebody else that some device of theirs stands in.
	NameOnly bool `db:"-" json:"name_only,omitempty" doc:"The rack is of others, and is shown for the devices in it that you see: nothing but its name, its place and its units is said of it."`
	// Taken are the units of the devices in it that they do not see.
	Taken []TakenUnits `db:"-" json:"taken,omitempty" doc:"The units that are taken by devices of others, which you do not see, those side by side in one. They count in used_u."`
}

// TakenUnits are units of a rack that are taken by something that the person does not see.
type TakenUnits struct {
	PositionU int64  `json:"position_u"`
	HeightU   int64  `json:"height_u"`
	Face      string `json:"face" enum:"front,rear"`
	FullDepth bool   `json:"full_depth"`
	Bays      int64  `json:"bays"`
	Bay       int64  `json:"bay"`
}

// ProviderGroup is a group of an identity provider.
type ProviderGroup struct {
	ProviderID int64  `json:"provider_id" minimum:"1"`
	Name       string `json:"name" minLength:"1" maxLength:"500" doc:"The group as the provider names it, as in the groups of the roles."`
}

// PlaceGroup is a group of an identity provider whose people see some places and not everything.
type PlaceGroup struct {
	Name   string       `json:"name" minLength:"1" maxLength:"500" doc:"The group as the provider names it."`
	Role   string       `json:"role" enum:"viewer,operator" doc:"What its people may do with the racks and devices of their teams."`
	Places []PlaceInput `json:"places,omitempty" nullable:"false" maxItems:"200" doc:"The sites and rooms they see. With none they see what is of their teams alone."`
}

// TeamFields are the stored fields of a team.
type TeamFields struct {
	Name        string `db:"name" json:"name" minLength:"1" maxLength:"100"`
	Mark        string `db:"mark" json:"mark,omitempty" maxLength:"6" doc:"A few letters that stand for it where its name has no room, as in the lists and on the racks."`
	Description string `db:"description" json:"description,omitempty" maxLength:"10000"`
}

// TeamInput is a team as it is sent in.
type TeamInput struct {
	TeamFields
	Members []int64         `db:"-" json:"members,omitempty" nullable:"false" maxItems:"1000" doc:"The ids of its users."`
	Groups  []ProviderGroup `db:"-" json:"groups,omitempty" nullable:"false" maxItems:"50" doc:"Groups of identity providers whose people are of it as well."`
	Places  []PlaceInput    `db:"-" json:"places,omitempty" nullable:"false" maxItems:"200" doc:"Sites and rooms that its people see beside what is the team's own."`
}

// TeamMember is somebody in a team.
type TeamMember struct {
	UserID      int64  `json:"user_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role" enum:"viewer,operator,admin"`
	Everywhere  bool   `json:"everywhere" doc:"Whether their role holds everywhere and not only for what is the team's."`
	ByGroup     bool   `json:"by_group" doc:"They are of it by a group of their identity provider."`
}

// Team is a stored team, with what it has.
type Team struct {
	Meta
	TeamFields
	Members []TeamMember    `db:"-" json:"members" nullable:"false"`
	Groups  []ProviderGroup `db:"-" json:"groups" nullable:"false"`
	Places  []Place         `db:"-" json:"places" nullable:"false"`
	TeamUse `db:"-"`
}

// TeamUse is what the racks and devices of a team come to now.
type TeamUse struct {
	Racks   int64 `json:"racks" doc:"Racks that are the team's."`
	RacksIn int64 `json:"racks_in" doc:"Racks that some device of the team stands in, its own among them."`
	Devices int64 `json:"devices"`
	// UnitsUsed are of its devices, UnitsOwn of its racks.
	UnitsUsed int64    `json:"units_used" doc:"The units that its devices take, in whatever racks."`
	UnitsOwn  int64    `json:"units_own" doc:"The units of the racks that are the team's, taken or not."`
	PowerW    *float64 `json:"power_w" required:"false" doc:"What its devices draw now; null when none says."`
	PowerRead int64    `json:"power_read" doc:"How many of its devices say what they draw."`
	Critical  int64    `json:"critical" doc:"Its devices with a critical issue open."`
	Warning   int64    `json:"warning" doc:"Its devices with a warning open and nothing critical."`
}

// TeamUsage is what the devices of a team came to over some time: what is shared out among those who use a room.
type TeamUsage struct {
	TeamRef
	KWh            float64  `json:"kwh" doc:"What its devices drew over the time, in kilowatt-hours, by the hours in which they said it."`
	AverageW       *float64 `json:"average_w" required:"false" doc:"The average power over those hours; null when nothing was said."`
	PeakW          *float64 `json:"peak_w" required:"false" doc:"The highest power at once."`
	Hours          int64    `json:"hours" doc:"In how many of the hours some device said what it draws."`
	UnitsAverage   *float64 `json:"units_average" required:"false" doc:"The rack units that its devices took on average; null for a time in which they were not counted yet."`
	DevicesAverage *float64 `json:"devices_average" required:"false" doc:"How many devices it had on average."`
}
