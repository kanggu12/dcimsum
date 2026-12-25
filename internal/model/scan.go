package model

// ScanInput is what to look for on the network, and where.
type ScanInput struct {
	Targets string `db:"targets" json:"targets" minLength:"1" maxLength:"20000" doc:"Networks (192.0.2.0/24), ranges (192.0.2.10-40), addresses and host names, apart by spaces, commas or new lines."`
	SSH     bool   `db:"ssh" json:"ssh" required:"false" doc:"Look for SSH servers. With ssh and bmc both left out, both are looked for."`
	SSHPort int64  `db:"ssh_port" json:"ssh_port,omitempty" minimum:"1" maximum:"65535" default:"22"`
	BMC     bool   `db:"bmc" json:"bmc" required:"false" doc:"Look for BMCs: Redfish on port 443 and IPMI on UDP 623. IPMI cannot go through jump hosts."`
	// AccessPathID is the way to all of the addresses, as it is for a device's.
	AccessPathID *int64 `db:"access_path_id" json:"access_path_id" required:"false" minimum:"1" doc:"Hosts to go through; null to look straight from the server."`
	// A credential is used only when a person picked it here. It is tried once on each address.
	SSHCredentialID *int64 `db:"ssh_credential_id" json:"ssh_credential_id" required:"false" minimum:"1" doc:"Sign in to each SSH server found with this, once, to learn which machine it is. Null: nothing is signed in to."`
	BMCCredentialID *int64 `db:"bmc_credential_id" json:"bmc_credential_id" required:"false" minimum:"1" doc:"The same for each BMC found."`
}

// Scan is the last look around the network. There is one: the next takes its place.
type Scan struct {
	ID int64 `db:"id" json:"id"`
	// JobID is the job that does the work; the scan goes with it when old jobs are deleted.
	JobID int64 `db:"job_id" json:"job_id"`
	ScanInput
	// Via is the chain of jump hosts the addresses were reached through, as host keys and
	// certificates are kept under.
	Via       string `db:"via" json:"-"`
	Addresses int64  `db:"addresses" json:"addresses" doc:"How many addresses it looks at."`
	// Unresolved are the names that have no address.
	Unresolved Tags `db:"unresolved" json:"unresolved" nullable:"false" doc:"The names in targets that have no address."`
	// State and the times are the job's.
	State      string  `db:"-" json:"state" enum:"queued,running,done,failed,canceled,interrupted"`
	Actor      string  `db:"-" json:"actor"`
	CreatedAt  Millis  `db:"-" json:"created_at"`
	FinishedAt *Millis `db:"-" json:"finished_at"`
	Done       int64   `db:"-" json:"done" doc:"How many addresses were looked at so far."`
	Error      string  `db:"-" json:"error,omitempty" doc:"Why it failed."`
	ErrorClass string  `db:"-" json:"error_class,omitempty" doc:"The same for programs, where it is of a kind that a failed reading has too: gateway_offline when the gateway that it began at was not connected, gateway_refused when that goes to none of the addresses."`
	// The names of what it was given.
	AccessPathName    string `db:"-" json:"access_path_name"`
	SSHCredentialName string `db:"-" json:"ssh_credential_name"`
	BMCCredentialName string `db:"-" json:"bmc_credential_name"`
}

// Sides of a machine a scan can find: the operating system, and the BMC.
const (
	SideSSH = "ssh"
	SideBMC = "bmc"
)

// How signing in to what was found came out.
const (
	// SignInNone: no credential was picked for it.
	SignInNone = ""
	// SignInWaiting: it will be tried, or was never reached because the scan was stopped.
	SignInWaiting = "waiting"
	SignInOK      = "ok"
	// SignInRefused: the machine refused the credential.
	SignInRefused = "refused"
	// SignInHeld: it was not tried, because others had refused the credential and none had taken it.
	SignInHeld = "held"
	// SignInKnown: it was not tried, for the address is a recorded device's, which has its own.
	SignInKnown = "known"
	// SignInChanged: it was not tried, for another host key or certificate is trusted there.
	SignInChanged = "key_changed"
	// SignInFailed: it broke off for another reason.
	SignInFailed = "failed"
)

// ScanFind is an address something answered at, and what is known of the machine behind it.
type ScanFind struct {
	ID      int64  `db:"id" json:"id"`
	ScanID  int64  `db:"scan_id" json:"-"`
	Side    string `db:"side" json:"side" enum:"ssh,bmc" doc:"ssh for an operating system, bmc for a BMC. An address with both is a BMC that has an SSH server of its own."`
	Address string `db:"address" json:"address"`
	Port    int64  `db:"port" json:"port"`
	// Name is what the address is called in DNS, or what it was asked for by.
	Name string `db:"name" json:"name"`
	// Banner is what its SSH server calls itself.
	Banner string `db:"banner" json:"banner"`
	// Redfish is the version a BMC says it speaks, "yes" for one that does not say; empty for none.
	Redfish string `db:"redfish" json:"redfish" doc:"The Redfish version of a BMC, yes for one that does not say it before signing in, empty without Redfish."`
	IPMI    bool   `db:"ipmi" json:"ipmi" doc:"Whether a BMC answers IPMI."`
	// KeyType, Fingerprint and PublicKey are the SSH host key, or the fingerprint and the
	// subject of the BMC's certificate.
	KeyType      string `db:"key_type" json:"key_type" doc:"The type of the SSH host key; empty for a BMC."`
	Fingerprint  string `db:"fingerprint" json:"fingerprint" doc:"The fingerprint of the SSH host key or of the BMC's certificate."`
	PublicKey    []byte `db:"public_key" json:"-"`
	Subject      string `db:"subject" json:"subject" doc:"Who the BMC's certificate names."`
	SignIn       string `db:"sign_in" json:"sign_in" enum:",waiting,ok,refused,held,known,key_changed,failed" doc:"How signing in came out; empty when no credential was picked. held: not tried, as the first machines refused it. known: not tried, the address is a recorded device's."`
	SignInDetail string `db:"sign_in_detail" json:"sign_in_detail"`
	// What it says it is; most of it only after signing in.
	Manufacturer string `db:"manufacturer" json:"manufacturer"`
	Model        string `db:"model" json:"model"`
	Serial       string `db:"serial" json:"serial"`
	UUID         string `db:"uuid" json:"uuid"`
	Hostname     string `db:"hostname" json:"hostname"`
	OS           string `db:"os" json:"os"`
	MACs         Tags   `db:"macs" json:"macs" nullable:"false"`
}
