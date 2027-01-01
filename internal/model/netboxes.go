package model

// What happens to what a person changed here and NetBox has otherwise.
const (
	// NetBoxAdd adds what is new and changes nothing that is there.
	NetBoxAdd = "add"
	// NetBoxKeep changes what NetBox wrote itself and keeps what a person changed since.
	NetBoxKeep = "keep"
	// NetBoxWins changes every value that NetBox has to it. What NetBox has nothing for stays.
	NetBoxWins = "netbox"
)

// How a run of a NetBox went.
const (
	// NetBoxDone took in everything there was to take in.
	NetBoxDone = "done"
	// NetBoxPartly left out what was refused and took in the rest.
	NetBoxPartly = "partly"
	// NetBoxRefused stored nothing because something was refused.
	NetBoxRefused = "refused"
	// NetBoxFailed could not read the NetBox.
	NetBoxFailed = "failed"
)

// NetBoxFields is what a NetBox that is followed is besides its token.
type NetBoxFields struct {
	Name        string `db:"name" json:"name" minLength:"1" maxLength:"100"`
	URL         string `db:"url" json:"url" minLength:"1" maxLength:"2000" doc:"The NetBox's address, as its pages open: https://netbox.example.net."`
	CA          string `db:"ca" json:"ca,omitempty" maxLength:"200000" doc:"The certificate of the authority that signed the address's certificate, or that certificate itself, in PEM. Empty trusts the authorities this server's system trusts."`
	InsecureTLS bool   `db:"insecure_tls" json:"insecure_tls,omitempty" doc:"Read a NetBox whose TLS certificate cannot be verified, such as a self-signed one."`
	EveryHours  int64  `db:"every_hours" json:"every_hours,omitempty" minimum:"0" maximum:"168" doc:"How often it is read, in hours, a week at most; 0 only when someone asks."`
	Differences string `db:"differences" json:"differences,omitempty" enum:"add,keep,netbox" default:"keep" doc:"add takes in what is new and changes nothing that is there. keep also changes what NetBox wrote itself, and leaves and names a field that was changed here since. netbox changes every value that NetBox has to it, keeps a value entered here where NetBox has none, and brings back what was deleted here."`

	CreateMissing bool `db:"create_missing" json:"create_missing,omitempty" doc:"Make the sites, rooms, racks and roles that things name but that neither NetBox nor this installation has."`
	Partly        bool `db:"partly" json:"partly" doc:"Leave out what cannot be taken in and take in the rest. Without it a run with any such thing stores nothing."`
	// TrustAddresses is an admin's word for whoever may write to the NetBox: what they enter there is
	// where credentials go.
	TrustAddresses bool   `db:"trust_addresses" json:"trust_addresses,omitempty" doc:"Count the addresses that a run takes in as confirmed. Without it a device whose address came from this NetBox waits for an admin before collection sends it a credential, as one that an operator changed does."`
	Description    string `db:"description" json:"description,omitempty" maxLength:"10000"`
}

// NetBoxInput is a NetBox as it is sent in. The token goes in and never comes back out.
type NetBoxInput struct {
	NetBoxFields
	Token *string `db:"-" json:"token,omitempty" maxLength:"1000" writeOnly:"true" doc:"A NetBox API token of a user who can read DCIM and IPAM. Left out of a change, the stored one stays."`
}

// NetBox is a NetBox that is followed, with how its last run went.
type NetBox struct {
	Meta
	NetBoxFields
	HasSecret bool    `db:"has_secret" json:"has_secret"`
	RunAt     *Millis `db:"run_at" json:"run_at" doc:"When its last run began."`
	Outcome   string  `db:"outcome" json:"outcome" enum:",done,partly,refused,failed" doc:"How its last run went: done took in everything, partly left something out, refused stored nothing because something was refused, failed could not read the NetBox. Empty before the first."`
	Error     string  `db:"error" json:"error" doc:"Why the last run failed, as collection names it: unreachable, timeout, auth, certificate, protocol, not_configured and so on."`
	Detail    string  `db:"detail" json:"detail"`
	Software  string  `db:"software" json:"software" doc:"The version the NetBox says it is."`
	// Moved is whether the address was changed since the last run.
	Moved bool `db:"moved" json:"-"`

	Running bool       `db:"-" json:"running" doc:"Whether a run is under way."`
	NextAt  *Millis    `db:"-" json:"next_at" doc:"When it is read next by itself; null when only someone asks."`
	LastRun *NetBoxRun `db:"-" json:"last_run" doc:"Its last run; null before the first."`
}

// retryAfter is how soon a NetBox is read again after it could not be, in milliseconds.
const retryAfter = 3600 * 1000

// Next is when a NetBox is read next by itself, nil when only someone asks. One that could not be read
// is tried again within the hour, however seldom it is read else.
func (n *NetBox) Next() *Millis {
	if n.EveryHours == 0 {
		return nil
	}
	at := n.CreatedAt
	if n.RunAt != nil {
		wait := Millis(n.EveryHours) * 3600 * 1000
		if n.Outcome == NetBoxFailed {
			wait = min(wait, retryAfter)
		}
		at = *n.RunAt + wait
	}
	return &at
}

// NetBoxRun is one run, with what it did as numbers.
type NetBoxRun struct {
	ID         int64  `db:"id" json:"id"`
	NetBoxID   int64  `db:"netbox_id" json:"netbox_id"`
	JobID      *int64 `db:"job_id" json:"job_id"`
	Actor      string `db:"actor" json:"actor" doc:"Who asked for it; empty for one on the schedule."`
	StartedAt  Millis `db:"started_at" json:"started_at"`
	FinishedAt Millis `db:"finished_at" json:"finished_at"`
	Outcome    string `db:"outcome" json:"outcome" enum:"done,partly,refused,failed"`
	Error      string `db:"error" json:"error"`
	Detail     string `db:"detail" json:"detail"`
	Created    int64  `db:"created" json:"created" doc:"Things it made here."`
	Updated    int64  `db:"updated" json:"updated" doc:"Things it changed here."`
	Untouched  int64  `db:"untouched" json:"untouched" doc:"Things that were left as they are."`
	Kept       int64  `db:"kept" json:"kept" doc:"Fields that were changed here, stay, and are otherwise in NetBox."`
	Problems   int64  `db:"problems" json:"problems" doc:"Things of NetBox that were not taken in."`
	Gone       int64  `db:"gone" json:"gone" doc:"Things that came from this NetBox and are not in it any more."`
	Removed    int64  `db:"removed" json:"removed" doc:"Things that were deleted here and are in NetBox still."`
}
