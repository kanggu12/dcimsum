// Package collect finds out what devices are: it reaches them over SSH and through their BMCs,
// reads what they say, and stores it as facts beside what people recorded.
//
// This file is the boundary between the parts: the SSH side (sshx, probe, parse), the BMC side
// (hw/redfish, hw/ipmi) and the SNMP side (snmp) each return a Result, and report failures as an
// *Error whose Class says what kind of failure it was. The manager in this package decides what to collect
// when, resolves where and with what to connect, and stores the results.
package collect

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net"
	"time"

	"github.com/kanggu12/dcimsum/internal/facts"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Classes of failure. A class is what the pages show and what the manager acts on: an
// unreachable device does not count against its credential, an auth failure does.
const (
	// Unreachable: no route, refused, or nothing answered in time at the network level.
	Unreachable = "unreachable"
	// AuthFailed: the device answered and refused the credential.
	AuthFailed = "auth"
	// HostKeyChanged: the SSH host key differs from the one trusted for this address.
	HostKeyChanged = "host_key_changed"
	// TLSPinChanged: the BMC's certificate differs from the one trusted for this address.
	TLSPinChanged = "tls_pin_changed"
	// Timeout: connected, but the work did not finish in its time.
	Timeout = "timeout"
	// Protocol: the device answered something that is not what the protocol says.
	Protocol = "protocol"
	// Permission: signed in, but sudo was refused.
	Permission = "permission"
	// NotConfigured: something needed is not set (no address, no credential).
	NotConfigured = "not_configured"
	// ReachUnconfirmed: someone who is not an admin changed how the device is reached, or which
	// credential it gets, and no admin has confirmed it yet; nothing was sent to the device.
	ReachUnconfirmed = "reach_unconfirmed"
	// Unsupported: the device does not speak this way of collecting (no Redfish, no IPMI).
	Unsupported = "unsupported"
	// Internal: a fault of dcimsum's own.
	Internal = "internal"
	// Busy: every connection through the jump hosts was in use for the whole run, so the
	// device was never reached.
	Busy = "busy"
	// NoUDP: the device is behind jump hosts, and what it speaks goes over UDP, which no SSH host
	// passes on. Nothing was sent.
	NoUDP = "udp_through_jump_host"
	// Certificate: what answers at a cluster's address shows a certificate that nothing here trusts,
	// or one for another name.
	Certificate = "certificate"
	// GatewayOffline: the way to the device begins at a gateway that is not connected. Nothing is known of the device by
	// it: a run that failed so is not held against it.
	GatewayOffline = "gateway_offline"
	// GatewayRefused: the gateway does not go to the address, as it is in none of the networks that it was started with.
	GatewayRefused = "gateway_refused"
	// GatewayItself: the address is that of the machine that the gateway runs on, which it goes to in no case.
	GatewayItself = "gateway_itself"
	// SecretStore: the credential's secret is in a store that did not give it; nothing was sent to the
	// device.
	SecretStore = "secret_store"
	// SerialOff: the BMC has Serial over LAN and it is turned off there.
	SerialOff = "serial_off"
	// SerialUnknown: the serial port was to be opened over the BMC's SSH, and dcimsum does not know how
	// the BMCs of its maker do that.
	SerialUnknown = "serial_unknown"
	// HalfSwitched: an order through outlets switched some outlets of a device and not the others,
	// and those it switched could not all be put back; the detail names them.
	HalfSwitched = "half_switched"
)

// Error is a failure with its class.
type Error struct {
	Class  string
	Detail string
	Err    error
	// Missing is what a NotConfigured one lacks, as one of model.Switch*, for a page to say it in the
	// words of its language.
	Missing string
	// By is the address of who has what is InUse, when the device says it.
	By string
}

// lacks says what is missing for an error that is NotConfigured.
func (e *Error) lacks(what string) *Error {
	e.Missing = what
	return e
}

func (e *Error) Error() string {
	if e.Err != nil && e.Detail != "" {
		return e.Detail + ": " + e.Err.Error()
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return e.Detail
}

func (e *Error) Unwrap() error { return e.Err }

// ErrorClass is the class, for whoever keeps an error with a word for programs (package jobs).
func (e *Error) ErrorClass() string { return e.Class }

// Errorf makes an *Error of a class.
func Errorf(class, format string, args ...any) *Error {
	return &Error{Class: class, Detail: fmt.Sprintf(format, args...)}
}

// NotAllowed is whether a class says that a gateway does not go to an address.
func NotAllowed(class string) bool { return class == GatewayRefused || class == GatewayItself }

// ClassOf is the class of an error, Internal for one that has none.
func ClassOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Class
	}
	return Internal
}

// Result is what one way of collecting saw on one device.
type Result struct {
	// Facts are values by key, as the facts catalog names and types them.
	Facts map[string]any
	// Missing are the facts that could not be read, with why: needs_root, not_installed,
	// unsupported, error, or forbidden (a BMC account whose role may not read them).
	Missing map[string]string
	// Partial says that some sections could not be read at all (a timeout on one command):
	// facts the run did not report are then kept as they were instead of deleted.
	Partial bool
	// Addresses and Neighbors are the interfaces' addresses and what LLDP saw, for search, the
	// address plans and the network picture.
	Addresses []model.ObservedAddress
	Neighbors []model.ObservedNeighbor
	// IBNeighbors are what the InfiniBand ports are plugged into; nil when they were not read.
	IBNeighbors []model.ObservedNeighbor
	// MACs are the addresses a switch learned at its ports; nil when they were not read.
	MACs []model.ObservedMAC
	// Raw is the raw output, kept for parsing again later. At most 8 MiB.
	Raw []byte
	// SudoUsed says that commands ran with sudo.
	SudoUsed bool
	// Counters are the device's counters at the end of the run, for the rates of the next.
	Counters *Counters
	// Events are entries of the BMC's log, the new ones of a short read and all that is kept in a full one, and
	// BMCEvents those the machine itself read out of its BMC, from inside. Store them once (Event.ID and At).
	Events, BMCEvents []Event
	// Hostname is what a BMC says its machine's operating system is called, read with scope Who
	// only. It is no fact: firmware keeps the name of whatever was installed there last.
	Hostname string
	// BootID is the id a Linux gives each of its starts.
	BootID string

	// stored is called once it is stored (UntilStored).
	stored func()
}

// UntilStored has f called once the result is stored, for one of those of which only so many are held at a time.
func (r *Result) UntilStored(f func()) { r.stored = f }

// Stored says that the result is stored, or is not going to be; also of one that there is not.
func (r *Result) Stored() {
	if r != nil && r.stored != nil {
		r.stored()
	}
}

// What of a kind one result may have that came from a gateway. The readers here have bounds of their own, and one there
// may be anybody's.
const (
	mostMACs   = 100_000
	mostSeen   = 10_000
	mostEvents = 20_000
	mostRaw    = 8 << 20
)

// From leaves of a result that a gateway sent what a device of a source has: facts that there are, and no more of
// anything than the readers take.
func (r *Result) From(source string) {
	if r.Facts == nil {
		r.Facts = map[string]any{}
	}
	other := func(key string) bool {
		_, known := facts.Lookup(key)
		return !known || !facts.OwnedBy(source, key)
	}
	maps.DeleteFunc(r.Facts, func(k string, _ any) bool { return other(k) })
	maps.DeleteFunc(r.Missing, func(k, why string) bool { return other(k) || len(why) > 100 })
	r.Addresses = r.Addresses[:min(len(r.Addresses), mostSeen)]
	r.Neighbors = r.Neighbors[:min(len(r.Neighbors), mostSeen)]
	r.IBNeighbors = r.IBNeighbors[:min(len(r.IBNeighbors), mostSeen)]
	r.MACs = r.MACs[:min(len(r.MACs), mostMACs)]
	r.Events = r.Events[:min(len(r.Events), mostEvents)]
	r.BMCEvents = r.BMCEvents[:min(len(r.BMCEvents), mostEvents)]
	if len(r.Raw) > mostRaw {
		r.Raw = nil
	}
	if len(r.BootID) > 100 {
		r.BootID = ""
	}
}

// MarshalJSON leaves out what no JSON can hold, as the store does: one such number would cost all that was read.
func (r Result) MarshalJSON() ([]byte, error) {
	type plain Result
	r.Facts, _ = jsonable(r.Facts).(map[string]any)
	return json.Marshal(plain(r))
}

func jsonable(v any) any {
	switch t := v.(type) {
	case float64:
		if math.IsNaN(t) || math.IsInf(t, 0) {
			return nil
		}
	case []any:
		out := make([]any, len(t))
		for i := range t {
			out[i] = jsonable(t[i])
		}
		return out
	case []map[string]any:
		out := make([]any, len(t))
		for i := range t {
			out[i] = jsonable(t[i])
		}
		return out
	case map[string]any:
		if t == nil {
			return t
		}
		out := make(map[string]any, len(t))
		for k := range t {
			out[k] = jsonable(t[k])
		}
		return out
	}
	return v
}

// UnmarshalJSON reads whole numbers as those and not as fractions: a counter of bytes has more digits than a fraction
// keeps.
func (r *Result) UnmarshalJSON(b []byte) error {
	type plain Result
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := d.Decode((*plain)(r)); err != nil {
		return err
	}
	for k, v := range r.Facts {
		r.Facts[k] = numbered(v)
	}
	return nil
}

func numbered(v any) any {
	switch t := v.(type) {
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return n
		}
		f, _ := t.Float64()
		return f
	case []any:
		for i := range t {
			t[i] = numbered(t[i])
		}
	case map[string]any:
		for k := range t {
			t[k] = numbered(t[k])
		}
	}
	return v
}

// SELRef names an entry of an IPMI event log, however it was read: by its number and its time by the BMC's own clock,
// as numbers begin again once a log is cleared. at is zero for an entry from before that clock was set.
func SELRef(id uint16, at time.Time) string {
	if at.IsZero() {
		return fmt.Sprintf("SEL %d", id)
	}
	return fmt.Sprintf("SEL %d %d", id, at.Unix())
}

// Event is an entry of a BMC's log of what happened to the hardware.
type Event struct {
	// ID is the log's own number of it, which begins again when the log is cleared.
	ID string
	// At is when, by the clock of this server: the BMC's own time, less by how far its clock is ahead. It is zero
	// when it did not know the time.
	At time.Time
	// Ref tells it from every other entry of the same log, also of one that was cleared and has the number again.
	Ref string
	// Severity is info, warning or critical as the BMC puts it, or empty.
	Severity string
	// Sensor is what it is of, as the BMC names it, and Message what happened.
	Sensor  string
	Message string
}

// Auth is how to sign in: a username with a password, a private key, or both.
type Auth struct {
	Username   string
	Password   string
	PrivateKey []byte
	Passphrase []byte
}

// Hop is a host to go through on the way to a device.
type Hop struct {
	Address string
	Port    int
	Auth    Auth
}

// SSHTarget is everything needed to collect from one device over SSH.
type SSHTarget struct {
	DeviceID int64
	Name     string
	Address  string
	Port     int
	// Gateway is where the way begins, nil for here, and Hops are the hosts to go through from there, in order.
	Gateway *Gateway `json:"-"`
	Hops    []Hop
	Auth    Auth
	// Sudo is how sudo works for the account: none, nopasswd, or password (the account's own
	// password, sent to sudo -S).
	Sudo string
	// Scope is how much to read: everything, or only how the machine is doing.
	Scope Scope
	// Once, Careful and OwnBMC are what the probe does or leaves out (probe.Options): Once where the counters
	// of an earlier run are known, Careful after a run that did not come to its end, OwnBMC where the BMC is
	// not read over the network, NoWatts where nobody needs what the machine says that it draws.
	Once, Careful, OwnBMC, NoWatts bool
	// Keep is how long after its sign-in the connection may be used by the next runs. 0 closes it after this one.
	Keep time.Duration
	// Patience is how long it may take to answer at all, 0 for as long as any.
	Patience time.Duration
}

// Path is the way to the device.
func (t *SSHTarget) Path() Path { return Path{Gateway: t.Gateway, Hops: t.Hops} }

// KeepIdle is how long a connection that is kept waits for the next run. A device that is read less often signs in
// each time.
const KeepIdle = 15 * time.Minute

// HostKeys checks SSH host keys: the first key seen for an address and port is trusted and
// kept, and a different one later is refused with an *Error of class HostKeyChanged (the new key
// is kept aside for an admin to accept).
type HostKeys interface {
	Check(ctx context.Context, address string, port int, keyType string, key []byte) error
}

// HostKeyTrust is what a HostKeys may also do: say whether a key is the one that is trusted now, and change nothing. A
// connection that is open already is asked about so: checked like a new one, its key would be kept again after an admin
// had deleted it, or be put aside as a changed one beside the new key that was accepted.
type HostKeyTrust interface {
	Trusted(ctx context.Context, address string, port int, keyType string, key []byte) (bool, error)
}

// TLSPins checks BMC certificates the same way, for devices whose bmc_tls is "pin".
type TLSPins interface {
	Check(ctx context.Context, address string, port int, cert *x509.Certificate) error
}

// Dialer opens connections, straight or through an access path; the BMC side uses it to
// reach a BMC that only a jump host can reach. One through jump hosts opens TCP alone.
type Dialer func(ctx context.Context, network, address string) (net.Conn, error)

// BMCTarget is everything needed to read a device's BMC.
type BMCTarget struct {
	DeviceID int64
	Name     string
	// Address is the BMC's address as recorded: an IP or a name, maybe with :port, maybe as a
	// URL.
	Address  string
	Protocol string // auto, redfish or ipmi
	TLS      string // pin, verify or insecure
	Username string
	Password string
	// Dial reaches the BMC; nil is a plain dial.
	Dial Dialer  `json:"-"`
	Pins TLSPins `json:"-"`
	// Gateway is set when the way begins at one and goes through no host after it: IPMI then goes from there, as it
	// cannot through an SSH hop, and is read there where the gateway makes readings.
	Gateway *Gateway `json:"-"`
}

// SNMPTarget is everything needed to read a device over SNMP.
type SNMPTarget struct {
	DeviceID int64
	Name     string
	// Kind is the recorded kind of device: a PDU whose maker's own list is not known is read by
	// the standard one, and which of its power readings is the whole is told from the kind.
	Kind    string
	Address string
	Port    int
	// Gateway is where the way begins, and where the reading is made when it makes some; nil for here.
	Gateway *Gateway `json:"-"`
	// Community is version 2c's password, sent as it is. User is a user of version 3; one of the
	// two is set.
	Community string
	User      *SNMPUser
	Scope     Scope
	// Definitions are those that people wrote for devices that no maker's list fits, and Picked the id of
	// the one that this device was picked for by hand, 0 for none.
	Definitions []model.SNMPDefinition
	Picked      int64
	// Answers are given in place of a device's, for one of the example, whose address leads nowhere.
	Answers []SNMPAnswer
}

// SNMPAnswer is a value of a device of the example: a string or an int.
type SNMPAnswer struct {
	OID   string
	Value any
}

// SNMPUser is a user of SNMP version 3. A message is signed when AuthProtocol is set, and
// encrypted too when PrivProtocol is. The protocols are named as model.CredentialInput does.
type SNMPUser struct {
	Name         string
	AuthProtocol string
	AuthPassword string
	PrivProtocol string
	PrivPassword string
}

// Scope says how much to read. Status is how a machine is doing, cheap and often: power state
// and sensors from a BMC, load, memory, disks and GPUs over SSH. Full adds what it is.
type Scope int

const (
	Full Scope = iota
	Status
	// Who reads only which machine it is: for a look around the network, where nothing is stored
	// as facts of a device.
	Who
)

// String is the scope as runs keep it.
func (s Scope) String() string {
	switch s {
	case Status:
		return "status"
	case Who:
		return "who"
	}
	return "full"
}

// SSHCollector collects from a device over SSH.
type SSHCollector interface {
	Collect(ctx context.Context, t SSHTarget, keys HostKeys) (*Result, error)
}

// ScriptRunner is an SSHCollector that also runs a script on a device and gives what it printed, for
// what a device is asked that is not about itself. Not every collector can, such as those of tests.
type ScriptRunner interface {
	Run(ctx context.Context, t SSHTarget, keys HostKeys, script string, most int) ([]byte, error)
}

// BMCReader reads a device's BMC. The source it used (redfish or ipmi) comes back with the
// result, so that the run is recorded under it.
type BMCReader interface {
	Read(ctx context.Context, t BMCTarget, scope Scope) (source string, r *Result, err error)
}

// SNMPReader reads a device over SNMP.
type SNMPReader interface {
	Read(ctx context.Context, t SNMPTarget) (*Result, error)
	// Knock asks one small question and nothing more. An error of the class AuthFailed is from a
	// device that is there and did not take the user. With neither a community nor a user it asks
	// what version 3 answers anybody.
	Knock(ctx context.Context, t SNMPTarget) error
}

// Standin answers in the place of devices that do not exist: the machines of the example
// installation, whose addresses lead nowhere. A device it covers is never reached for, and no
// credential is opened for it.
type Standin interface {
	Covers(ctx context.Context, d *model.Device) bool
	Read(d *model.Device, source string, scope Scope, at time.Time) (*Result, error)
}
