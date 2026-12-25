package ipmi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/bougou/go-ipmi/pkg/client"
	"github.com/bougou/go-ipmi/pkg/command/chassis"
	"github.com/bougou/go-ipmi/pkg/types"
	"github.com/kanggu12/dcimsum/internal/collect"
)

// Session is a BMC signed in to for orders.
type Session struct {
	c    *client.Client
	log  *slog.Logger
	name string
	// efi is how the boot override was last set to start: the BMC is asked before it is
	// changed, as a machine installed one way does not start the other way.
	efi types.BIOSBootType
}

// Open signs in for an order, with the privilege the order needs: Administrator to restart the
// BMC, Operator for the rest, and only User to look.
func (r *Reader) Open(ctx context.Context, t collect.BMCTarget, o collect.Order) (*Session, error) {
	host, port, err := where(t)
	if err != nil {
		return nil, err
	}
	levels := []types.PrivilegeLevel{types.PrivilegeLevelOperator}
	switch o.Action {
	case "":
		levels = append(levels, types.PrivilegeLevelUser)
	case collect.OrderBMCRestart:
		levels = []types.PrivilegeLevel{types.PrivilegeLevelAdministrator}
	}
	c, _, err := r.connect(ctx, t, host, port, levels...)
	if err != nil {
		return nil, err
	}
	// The library sends a request again when its answer does not come in time. The answer may
	// be what was lost, and a second reset or a second press of the power button is another
	// order, so from here on every request goes out once and again says which may be repeated.
	c.WithRetry(0)
	return &Session{c: c, log: r.log, name: t.Name, efi: types.BIOSBootTypeEFI}, nil
}

// presence asks for the authentication capabilities, the request every IPMI session starts with
// and the one a BMC answers to anyone (IPMI 2.0, 22.13).
var presence = []byte{0x06, 0x00, 0xff, 0x07, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x09,
	0x20, 0x18, 0xc8, 0x81, 0x00, 0x38, 0x8e, 0x04, 0xb5}

// Answers tells whether a BMC answers IPMI, without signing in.
func (r *Reader) Answers(ctx context.Context, t collect.BMCTarget) bool {
	host, port, err := where(t)
	if err != nil {
		return false
	}
	dial := (&net.Dialer{Timeout: exchangeTimeout}).DialContext
	if t.Gateway != nil {
		dial = t.Gateway.Dial
	}
	conn, err := dial(ctx, "udp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return false
	}
	defer conn.Close()
	buf := make([]byte, 256)
	for range retries + 1 {
		if ctx.Err() != nil {
			return false
		}
		_ = conn.SetDeadline(time.Now().Add(exchangeTimeout))
		if _, err := conn.Write(presence); err != nil {
			return false
		}
		// An RMCP header with the IPMI class is an answer, whatever it says.
		if n, err := conn.Read(buf); err == nil && n >= 4 && buf[0] == 0x06 && buf[3] == 0x07 {
			return true
		}
	}
	return false
}

// Source is the protocol's name.
func (s *Session) Source() string { return "ipmi" }

// Close ends the session.
func (s *Session) Close(ctx context.Context) {
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), closeTimeout)
	defer cancel()
	if err := s.c.Close(cctx); err != nil {
		s.log.Warn("closing the IPMI session failed", "device", s.name, "err", err)
	}
}

// again runs a request, and once more when its answer does not come: only for requests that
// change nothing the second time.
func again(ctx context.Context, request func() error) error {
	var err error
	for range retries + 1 {
		if err = request(); err == nil || !silent(err) || ctx.Err() != nil {
			return err
		}
	}
	return err
}

// silent tells whether a request got no answer, as against an answer that says no.
func silent(err error) bool {
	if _, answered := types.IsResponseError(err); answered {
		return false
	}
	if collect.ClassOf(err) == collect.Timeout {
		return true
	}
	var ne net.Error
	return (errors.As(err, &ne) && ne.Timeout()) || strings.Contains(err.Error(), "timed out") || strings.Contains(err.Error(), "no matching IPMI response") || strings.Contains(err.Error(), "deadline")
}

// State reads the machine's state. Without full it is the power alone.
func (s *Session) State(ctx context.Context, full bool) (*collect.BMCState, error) {
	var ch *chassis.GetChassisStatusResponse
	err := again(ctx, func() (err error) { ch, err = s.c.GetChassisStatus(ctx); return err })
	if err != nil {
		return nil, failure(ctx, err, "reading the chassis status")
	}
	st := &collect.BMCState{Power: collect.PowerOff}
	if ch.PowerIsOn {
		st.Power = collect.PowerOn
	}
	if !full {
		return st, nil
	}
	// IPMI has no restart that asks the operating system first.
	st.Actions = []string{collect.OrderOn, collect.OrderShutdown, collect.OrderForceOff, collect.OrderForceRestart,
		collect.OrderIdentifyOn, collect.OrderIdentifyOff, collect.OrderBMCRestart}
	if ch.ChassisIdentifySupported {
		st.Identify = "on"
		if ch.ChassisIdentifyState == chassis.ChassisIdentifyStateOff {
			st.Identify = "off"
		}
	}
	flags := &types.BootOptionParam_BootFlags{}
	err = again(ctx, func() error { return s.c.GetSystemBootOptionsParamFor(ctx, flags) })
	switch {
	case err == nil:
		st.BootDevice, st.BootAlways = bootState(flags)
		if flags.BootFlagsValid {
			s.efi = flags.BIOSBootType
		}
	case silent(err) || ctx.Err() != nil:
		return nil, failure(ctx, err, "reading what the machine starts from")
	default:
		// A BMC that does not read the flags back may still take them.
		s.log.Debug("the BMC does not say what the machine starts from", "device", s.name, "err", err)
	}
	st.Actions = append(st.Actions, collect.OrderBoot)
	st.BootDevices = collect.BootDevices
	return st, nil
}

// bootState is a boot override in our words.
func bootState(f *types.BootOptionParam_BootFlags) (string, bool) {
	if !f.BootFlagsValid {
		return collect.BootNone, false
	}
	switch f.BootDeviceSelector {
	case types.BootDeviceSelectorNoOverride:
		return collect.BootNone, false
	case types.BootDeviceSelectorForcePXE:
		return collect.BootNetwork, f.Persist
	case types.BootDeviceSelectorForceHardDrive:
		return collect.BootDisk, f.Persist
	case types.BootDeviceSelectorForceCDROM, types.BootDeviceSelectorForceRemoteCDROM:
		return collect.BootCD, f.Persist
	case types.BootDeviceSelectorForceBIOSSetup:
		return collect.BootBIOS, f.Persist
	}
	return collect.BootOther, f.Persist
}

// selectors are the boot devices as IPMI names them.
var selectors = map[string]types.BootDeviceSelector{
	collect.BootNone:    types.BootDeviceSelectorNoOverride,
	collect.BootNetwork: types.BootDeviceSelectorForcePXE,
	collect.BootDisk:    types.BootDeviceSelectorForceHardDrive,
	collect.BootCD:      types.BootDeviceSelectorForceCDROM,
	collect.BootBIOS:    types.BootDeviceSelectorForceBIOSSetup,
}

// Send gives an order. One whose answer did not come may have been carried out all the same.
func (s *Session) Send(ctx context.Context, o collect.Order) error {
	err := s.send(ctx, o)
	var e *collect.Error
	if errors.As(err, &e) && e.Class == collect.Timeout {
		return &collect.Error{Class: e.Class, Detail: e.Detail, Err: fmt.Errorf("%w: %w", collect.ErrUnanswered, e.Err)}
	}
	return err
}

func (s *Session) send(ctx context.Context, o collect.Order) error {
	control := func(what string, c chassis.ChassisControl) error {
		_, err := s.c.ChassisControl(ctx, c)
		return failure(ctx, err, what)
	}
	switch o.Action {
	case collect.OrderOn:
		// On a machine that is on this does nothing, so it may be repeated; so may off.
		return again(ctx, func() error { return control("turning the machine on", chassis.ChassisControlPowerUp) })
	case collect.OrderForceOff:
		return again(ctx, func() error { return control("turning the machine off", chassis.ChassisControlPowerDown) })
	case collect.OrderShutdown:
		return control("asking for a shutdown", chassis.ChassisControlSoftShutdown)
	case collect.OrderForceRestart:
		err := control("resetting the machine", chassis.ChassisControlHardReset)
		if collect.ClassOf(err) == collect.Unsupported && err != nil {
			// Some BMCs have only the power cycle.
			return control("cycling the power", chassis.ChassisControlPowerCycle)
		}
		return err
	case collect.OrderBoot:
		return s.setBoot(ctx, o)
	case collect.OrderIdentifyOn:
		return again(ctx, func() error {
			_, err := s.c.ChassisIdentify(ctx, 0, true)
			if r, answered := types.IsResponseError(err); answered && r.CompletionCode() != types.CodeInsufficientPrivilege {
				// Lighting it until it is turned off is optional; the longest a BMC without it
				// can do is 255 seconds.
				_, err = s.c.ChassisIdentify(ctx, 255, false)
			}
			return failure(ctx, err, "turning the light on")
		})
	case collect.OrderIdentifyOff:
		return again(ctx, func() error {
			_, err := s.c.ChassisIdentify(ctx, 0, false)
			return failure(ctx, err, "turning the light off")
		})
	case collect.OrderBMCRestart:
		return failure(ctx, s.c.ColdReset(ctx), "restarting the BMC")
	case collect.OrderRestart:
		return collect.Errorf(collect.Unsupported, "IPMI has no restart that asks the operating system")
	}
	return collect.Errorf(collect.Internal, "unknown order %q", o.Action)
}

// setBoot sets or takes away the boot override.
func (s *Session) setBoot(ctx context.Context, o collect.Order) error {
	// A BMC forgets the flags a minute after they are set unless the machine is restarted by
	// then (IPMI 2.0, table 28-14, parameter 3). Someone sets them now and restarts when they
	// are ready, so it is asked to keep them; one that cannot is not an error.
	keep := &types.BootOptionParam_BMCBootFlagValidBitClear{DontClearOnCommandReceivedTimeout: true}
	if err := again(ctx, func() error { return s.c.SetSystemBootOptionsParamFor(ctx, keep) }); err != nil {
		if silent(err) {
			return failure(ctx, err, "setting what to start from")
		}
		s.log.Debug("the BMC may forget the boot device after a minute", "device", s.name, "err", err)
	}
	flags := &types.BootOptionParam_BootFlags{BootFlagsValid: o.Device != collect.BootNone, Persist: o.Always && o.Device != collect.BootNone,
		BIOSBootType: s.efi, BootDeviceSelector: selectors[o.Device]}
	return failure(ctx, again(ctx, func() error { return s.c.SetSystemBootOptionsParamFor(ctx, flags) }), "setting what to start from")
}

// failure is what a failed request means; nil for none.
func failure(ctx context.Context, err error, what string) error {
	if err == nil {
		return nil
	}
	var known *collect.Error
	if errors.As(err, &known) {
		return err
	}
	if r, answered := types.IsResponseError(err); answered {
		class := collect.Refused
		switch r.CompletionCode() {
		case types.CodeInsufficientPrivilege:
			class = collect.Permission
		case types.CodeInvalidCommand, types.CodeInvalidCommandForLUN, types.CodeIllegalCommand, types.CodeRequestDataFieldInvalid,
			types.CodeParameterOutOfRange, types.CodeRequestDataLengthInvalid, types.CodeSubFnDisabled, types.CodeParameterNotSupported:
			// What the specification gives for a command or an option the BMC does not have.
			class = collect.Unsupported
		}
		return &collect.Error{Class: class, Detail: what, Err: r}
	}
	// The library's message spans lines; the pages show one.
	cause := errors.New(strings.Join(strings.Fields(err.Error()), " "))
	if ctx.Err() != nil {
		cause = ctx.Err()
	}
	return &collect.Error{Class: collect.Timeout, Detail: what + ": the BMC did not answer", Err: cause}
}
