package collect

import (
	"context"
	"errors"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Orders a BMC can be given. The words are the ones the API, the command line and the store use.
const (
	// OrderOn turns the machine on.
	OrderOn = "on"
	// OrderShutdown asks the operating system to shut down, as a press of the power button does.
	OrderShutdown = "shutdown"
	// OrderRestart asks the operating system to restart.
	OrderRestart = "restart"
	// OrderForceOff cuts the power, whatever the machine is doing.
	OrderForceOff = "force_off"
	// OrderForceRestart resets the machine, whatever it is doing.
	OrderForceRestart = "force_restart"
	// OrderBoot sets what the machine starts from next.
	OrderBoot = "boot"
	// OrderIdentifyOn and OrderIdentifyOff are the light that tells a machine from its neighbours.
	OrderIdentifyOn  = "identify_on"
	OrderIdentifyOff = "identify_off"
	// OrderBMCRestart restarts the BMC itself; the machine goes on running.
	OrderBMCRestart = "bmc_restart"
)

// Orders are all of them.
var Orders = []string{OrderOn, OrderShutdown, OrderRestart, OrderForceOff, OrderForceRestart, OrderBoot, OrderIdentifyOn, OrderIdentifyOff, OrderBMCRestart}

// What a machine can be told to start from.
const (
	BootNone    = "none"
	BootNetwork = "network"
	BootDisk    = "disk"
	// BootCD is an optical drive or the BMC's virtual media, which the machine sees as one.
	BootCD   = "cd"
	BootBIOS = "bios"
	// BootOther is an override this version has no word for; it is only ever read.
	BootOther = "other"
)

// BootDevices are those an order can name.
var BootDevices = []string{BootNone, BootNetwork, BootDisk, BootCD, BootBIOS}

// Power states as a BMC tells them. A BMC that says nothing of it leaves the state empty.
const (
	PowerOn         = "on"
	PowerOff        = "off"
	PowerTurningOn  = "turning_on"
	PowerTurningOff = "turning_off"
)

// Classes of failure that only orders have.
const (
	// Refused: the BMC understood the order and said no.
	Refused = "refused"
	// IsOff: a restart of a machine that is off.
	IsOff = "is_off"
	// NotSeen: the BMC took the order, and what it asks for did not show in time.
	NotSeen = "not_seen"
	// Stopped: someone stopped the job after the order had gone out.
	Stopped = "stopped"
	// Paused: the credential is paused on the device after repeated refused sign-ins.
	Paused = "paused"
)

// Order is one thing to have a BMC do.
type Order struct {
	Action string
	// Device and Always are what OrderBoot sets: what to start from, and whether for the next
	// start only or for every one from then on.
	Device string
	Always bool
	// Options are what the job does besides the order itself, as taking nodes out of work first;
	// a BMC never sees them.
	Options model.PowerOptions
}

// BMCState is what a BMC says of the things orders change.
type BMCState struct {
	// Power is empty when the BMC does not say.
	Power string
	// LastReset changes with every reset, on the BMCs that keep it: the one thing that shows a
	// restart during which the power never went off.
	LastReset string
	// BootDevice is what the next start is set to, empty when the BMC does not say. BootDevices
	// are those it takes.
	BootDevice  string
	BootAlways  bool
	BootDevices []string
	// Identify is the light: on, off, or empty when the BMC does not say.
	Identify string
	// Actions are the orders this BMC takes.
	Actions []string
}

// BMCSession is a BMC signed in to for orders. One session does one thing at a time.
type BMCSession interface {
	// Source is the protocol: redfish or ipmi.
	Source() string
	// State reads the state afresh; without full only the power, which is what is asked for
	// again and again while a change is waited for.
	State(ctx context.Context, full bool) (*BMCState, error)
	// Send gives an order. An error that wraps ErrUnanswered means that the order went out and
	// no answer came back; after any other error it was not carried out.
	Send(ctx context.Context, o Order) error
	// Close signs out. It runs also when ctx is done.
	Close(ctx context.Context)
}

// BMCController opens sessions for orders; the BMC side that reads can do it too.
type BMCController interface {
	// Open signs in with the rights the order needs; an order without an action only reads.
	Open(ctx context.Context, t BMCTarget, o Order) (BMCSession, error)
	// Answers tells whether a BMC answers at all, without signing in: while a BMC restarts, a
	// sign-in could be refused by a half-started one and count against the account.
	Answers(ctx context.Context, t BMCTarget, source string) bool
}

// StandinController is a Standin that takes orders too.
type StandinController interface {
	Control(d *model.Device) BMCSession
}

// ErrUnanswered marks an order that went out and got no answer: the BMC may have taken it.
var ErrUnanswered = errors.New("the order was sent and the BMC did not answer it")
