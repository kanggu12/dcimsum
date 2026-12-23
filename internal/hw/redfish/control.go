package redfish

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/stmcginnis/gofish/schemas"
)

// Session is a BMC signed in to for orders. It reads the few resources orders act on itself,
// without gofish: what a BMC offers (the reset types, the boot targets) is in annotations
// beside the values, and only the JSON has all of them.
type Session struct {
	c *conn
	// system is the computer system's path.
	system string
	// last is the system as last read in full, and etag its version for a change to it.
	last systemDoc
	etag string
	// resets are the system's reset types, looked up once.
	resets   []string
	resetsOK bool
	// light is where the identify light is, found with the state.
	light light
}

// systemDoc is the part of a ComputerSystem orders act on.
type systemDoc struct {
	ID              string  `json:"@odata.id"`
	ETag            string  `json:"@odata.etag"`
	SystemType      string  `json:"SystemType"`
	PowerState      string  `json:"PowerState"`
	LastResetTime   string  `json:"LastResetTime"`
	IndicatorLED    *string `json:"IndicatorLED"`
	LocationIndicat *bool   `json:"LocationIndicatorActive"`
	Boot            struct {
		Target  string   `json:"BootSourceOverrideTarget"`
		Enabled string   `json:"BootSourceOverrideEnabled"`
		Targets []string `json:"BootSourceOverrideTarget@Redfish.AllowableValues"`
	} `json:"Boot"`
	Actions struct {
		Reset action `json:"#ComputerSystem.Reset"`
	} `json:"Actions"`
	Links struct {
		Chassis   []link `json:"Chassis"`
		ManagedBy []link `json:"ManagedBy"`
	} `json:"Links"`
}

// action is a Redfish action: where to post it and which reset types it takes, said beside it
// or in a resource of its own.
type action struct {
	Target string   `json:"target"`
	Types  []string `json:"ResetType@Redfish.AllowableValues"`
	Info   string   `json:"@Redfish.ActionInfo"`
}

// light is the resource with the identify light, and which of its two forms it has.
type light struct {
	path string
	etag string
	// active is the newer LocationIndicatorActive; led the older IndicatorLED.
	active *bool
	led    *string
}

// The reset types for each order, best first. PushPowerButton is how BMCs without
// GracefulShutdown (HPE's) ask the operating system to shut down.
var resetTypes = map[string][]string{
	collect.OrderOn:           {"On", "ForceOn"},
	collect.OrderShutdown:     {"GracefulShutdown", "PushPowerButton"},
	collect.OrderRestart:      {"GracefulRestart"},
	collect.OrderForceOff:     {"ForceOff"},
	collect.OrderForceRestart: {"ForceRestart", "PowerCycle"},
	collect.OrderBMCRestart:   {"GracefulRestart", "ForceRestart"},
}

// The boot targets for each device, best first.
var bootTargets = map[string][]string{
	collect.BootNone:    {"None"},
	collect.BootNetwork: {"Pxe", "UefiHttp"},
	collect.BootDisk:    {"Hdd"},
	collect.BootCD:      {"Cd", "UsbCd", "RemoteDrive"},
	collect.BootBIOS:    {"BiosSetup"},
}

// Open signs in to a BMC for orders and finds its computer system. A failure is an
// *collect.Error; one that wraps ErrNoService means no Redfish service is at the address.
func (r *Reader) Open(ctx context.Context, t collect.BMCTarget) (*Session, error) {
	c, err := newConn(t, r.log, r.Wrap, r.ticketsOf(t))
	if err != nil {
		return nil, err
	}
	c.raw.off = true
	if err := c.probe(ctx); err != nil {
		c.close()
		return nil, err
	}
	if err := c.login(ctx); err != nil {
		c.close()
		return nil, err
	}
	s := &Session{c: c}
	if s.system, err = s.findSystem(ctx); err != nil {
		s.Close(ctx)
		return nil, err
	}
	return s, nil
}

// Answers tells whether a Redfish service answers, without signing in.
func (r *Reader) Answers(ctx context.Context, t collect.BMCTarget) bool {
	c, err := newConn(t, r.log, r.Wrap, r.ticketsOf(t))
	if err != nil {
		return false
	}
	defer c.close()
	return c.probe(ctx) == nil
}

// Source is the protocol's name.
func (s *Session) Source() string { return "redfish" }

// Close signs out.
func (s *Session) Close(ctx context.Context) {
	s.c.logout(ctx)
	s.c.close()
}

// get reads a resource into v and returns its version for a later change.
func (s *Session) get(ctx context.Context, path, what string, v any) (string, error) {
	status, hdr, body, err := s.c.do(ctx, http.MethodGet, path, nil, true)
	if err != nil {
		return "", classify(err, what)
	}
	if status != http.StatusOK {
		if status == http.StatusForbidden && s.c.proven.Load() {
			// Signed in: it is the account's role, not its password.
			return "", collect.Errorf(collect.Permission, "%s: the BMC does not let this account read it (403)", what)
		}
		return "", statusError(status, what)
	}
	if err := json.Unmarshal(body, v); err != nil {
		var typ *json.UnmarshalTypeError
		if !errors.As(err, &typ) {
			return "", classify(err, what)
		}
		// One property of another type than the schema says: the rest was read.
	}
	return hdr.Get("ETag"), nil
}

// members are the paths of a collection's members.
func (s *Session) members(ctx context.Context, path, what string) ([]string, error) {
	var col struct {
		Members []link `json:"Members"`
	}
	if _, err := s.get(ctx, path, what, &col); err != nil {
		return nil, err
	}
	var out []string
	for _, m := range col.Members {
		if strings.HasPrefix(m.ID, "/") {
			out = append(out, m.ID)
		}
	}
	return out, nil
}

// findSystem is the computer system the orders are for: the physical one when there are several,
// the same one the readings are of.
func (s *Session) findSystem(ctx context.Context) (string, error) {
	const what = "reading the systems"
	list, err := s.members(ctx, "/redfish/v1/Systems", what)
	if err != nil {
		return "", err
	}
	if len(list) == 0 {
		return "", collect.Errorf(collect.Unsupported, "the BMC lists no computer system")
	}
	if len(list) == 1 {
		return list[0], nil
	}
	for _, p := range list {
		var d systemDoc
		if _, err := s.get(ctx, p, what, &d); err != nil {
			return "", err
		}
		if d.SystemType == string(schemas.PhysicalSystemType) {
			return p, nil
		}
	}
	return list[0], nil
}

// State reads the machine's state. Without full it is the power alone.
func (s *Session) State(ctx context.Context, full bool) (*collect.BMCState, error) {
	var d systemDoc
	etag, err := s.get(ctx, s.system, "reading the system", &d)
	if err != nil {
		return nil, err
	}
	if etag == "" {
		etag = d.ETag
	}
	s.last, s.etag = d, etag
	st := &collect.BMCState{Power: powerState(d.PowerState), LastReset: d.LastResetTime}
	if !full {
		return st, nil
	}
	if err := s.readResets(ctx); err != nil {
		return nil, err
	}
	for _, o := range []string{collect.OrderOn, collect.OrderShutdown, collect.OrderRestart, collect.OrderForceOff, collect.OrderForceRestart} {
		if d.Actions.Reset.Target != "" && pick(s.resets, resetTypes[o]) != "" {
			st.Actions = append(st.Actions, o)
		}
	}
	if d.Boot.Enabled != "" || d.Boot.Target != "" || len(d.Boot.Targets) > 0 {
		st.Actions = append(st.Actions, collect.OrderBoot)
		st.BootDevice, st.BootAlways = bootState(d.Boot.Target, d.Boot.Enabled)
		for _, dev := range collect.BootDevices {
			// Taking an override away is always there, whether the list says so or not.
			if dev == collect.BootNone || pick(d.Boot.Targets, bootTargets[dev]) != "" {
				st.BootDevices = append(st.BootDevices, dev)
			}
		}
	}
	if err := s.findLight(ctx); err != nil {
		return nil, err
	}
	if s.light.path != "" {
		st.Actions = append(st.Actions, collect.OrderIdentifyOn, collect.OrderIdentifyOff)
		st.Identify = s.light.state()
	}
	// The BMC's own restart is looked up when it is asked for: on a BMC that has none the order
	// says so, and every other read would pay for the answer.
	st.Actions = append(st.Actions, collect.OrderBMCRestart)
	return st, nil
}

// readResets finds the system's reset types, once: they are the firmware's, not the moment's.
func (s *Session) readResets(ctx context.Context) error {
	if s.resetsOK {
		return nil
	}
	types, err := s.resetsOf(ctx, s.last.Actions.Reset)
	if err != nil {
		return err
	}
	s.resets, s.resetsOK = types, true
	return nil
}

// resetsOf are the reset types an action takes: beside it, or in the resource it names. Empty
// when the BMC does not say.
func (s *Session) resetsOf(ctx context.Context, a action) ([]string, error) {
	if len(a.Types) > 0 || !strings.HasPrefix(a.Info, "/") {
		return a.Types, nil
	}
	var info struct {
		Parameters []struct {
			Name   string   `json:"Name"`
			Values []string `json:"AllowableValues"`
		} `json:"Parameters"`
	}
	if _, err := s.get(ctx, a.Info, "reading what the BMC can do", &info); err != nil {
		if e := classify(err, ""); fatal(e) {
			return nil, err
		}
		// The list is a convenience: without it the order is sent and the BMC decides.
		return nil, nil
	}
	for _, p := range info.Parameters {
		if p.Name == "ResetType" {
			return p.Values, nil
		}
	}
	return nil, nil
}

// pick is the first of the wanted values that a BMC offers; the first one when it does not say
// what it offers, and empty when it offers none of them.
func pick(offered, want []string) string {
	if len(offered) == 0 {
		return want[0]
	}
	for _, w := range want {
		if slices.Contains(offered, w) {
			return w
		}
	}
	return ""
}

// powerState is a Redfish power state in our words. Unlike the reading's, it keeps apart the
// states on the way: an order has not worked until the machine has got there.
func powerState(s string) string {
	switch strings.ToLower(s) {
	case "":
		return ""
	case "off":
		return collect.PowerOff
	case "poweringoff":
		return collect.PowerTurningOff
	case "poweringon":
		return collect.PowerTurningOn
	}
	return collect.PowerOn
}

// bootState is a boot override in our words.
func bootState(target, enabled string) (string, bool) {
	if strings.EqualFold(enabled, "Disabled") || target == "" || strings.EqualFold(target, "None") {
		return collect.BootNone, false
	}
	always := strings.EqualFold(enabled, "Continuous")
	for dev, targets := range bootTargets {
		if slices.Contains(targets, target) {
			return dev, always
		}
	}
	return collect.BootOther, always
}

// findLight finds the identify light: on the system, or else on its chassis.
func (s *Session) findLight(ctx context.Context) error {
	d := &s.last
	s.light = light{path: s.system, etag: s.etag, active: d.LocationIndicat, led: d.IndicatorLED}
	if s.light.active != nil || s.light.led != nil {
		return nil
	}
	s.light = light{}
	if len(d.Links.Chassis) == 0 || !strings.HasPrefix(d.Links.Chassis[0].ID, "/") {
		return nil
	}
	var ch struct {
		ETag   string  `json:"@odata.etag"`
		LED    *string `json:"IndicatorLED"`
		Active *bool   `json:"LocationIndicatorActive"`
	}
	path := d.Links.Chassis[0].ID
	etag, err := s.get(ctx, path, "reading the chassis", &ch)
	if err != nil {
		if e := classify(err, ""); fatal(e) {
			return err
		}
		// A chassis that cannot be read has no light to switch.
		return nil
	}
	if etag == "" {
		etag = ch.ETag
	}
	if ch.Active != nil || ch.LED != nil {
		s.light = light{path: path, etag: etag, active: ch.Active, led: ch.LED}
	}
	return nil
}

// state is the light as on or off, empty when the BMC says neither.
func (l light) state() string {
	switch {
	case l.active != nil && *l.active:
		return "on"
	case l.active != nil:
		return "off"
	case l.led != nil && strings.EqualFold(*l.led, "Off"):
		return "off"
	case l.led != nil && (strings.EqualFold(*l.led, "Blinking") || strings.EqualFold(*l.led, "Lit")):
		return "on"
	}
	return ""
}

// Send gives an order. The system was read before, as every order starts from its state.
func (s *Session) Send(ctx context.Context, o collect.Order) error {
	switch o.Action {
	case collect.OrderOn, collect.OrderShutdown, collect.OrderRestart, collect.OrderForceOff, collect.OrderForceRestart:
		if err := s.readResets(ctx); err != nil {
			return err
		}
		return s.reset(ctx, s.last.Actions.Reset, s.resets, o.Action, "the reset")
	case collect.OrderBoot:
		return s.setBoot(ctx, o)
	case collect.OrderIdentifyOn, collect.OrderIdentifyOff:
		return s.setLight(ctx, o.Action == collect.OrderIdentifyOn)
	case collect.OrderBMCRestart:
		return s.restartBMC(ctx)
	}
	return collect.Errorf(collect.Internal, "unknown order %q", o.Action)
}

// reset posts a reset action.
func (s *Session) reset(ctx context.Context, a action, offered []string, order, what string) error {
	typ := pick(offered, resetTypes[order])
	if typ == "PushPowerButton" && powerState(s.last.PowerState) != collect.PowerOn {
		// The button turns a machine that is off on: it is pressed only on one known to be on.
		typ = ""
	}
	if !strings.HasPrefix(a.Target, "/") || typ == "" {
		return collect.Errorf(collect.Unsupported, "the BMC does not offer %s", strings.Join(resetTypes[order], " or "))
	}
	return s.change(ctx, http.MethodPost, a.Target, map[string]any{"ResetType": typ}, "", what+" "+typ)
}

// setBoot sets or takes away the boot override. The boot mode (UEFI or legacy) is left as the
// BMC has it.
func (s *Session) setBoot(ctx context.Context, o collect.Order) error {
	const what = "setting what to start from"
	if o.Device == collect.BootNone {
		boot := map[string]any{"BootSourceOverrideEnabled": "Disabled", "BootSourceOverrideTarget": "None"}
		err := s.change(ctx, http.MethodPatch, s.system, map[string]any{"Boot": boot}, s.etag, what)
		if c := collect.ClassOf(err); err != nil && (c == collect.Refused || c == collect.Unsupported) {
			// Some firmware takes no target beside "Disabled".
			delete(boot, "BootSourceOverrideTarget")
			return s.change(ctx, http.MethodPatch, s.system, map[string]any{"Boot": boot}, s.etag, what)
		}
		return err
	}
	target := pick(s.last.Boot.Targets, bootTargets[o.Device])
	if target == "" {
		return collect.Errorf(collect.Unsupported, "the BMC does not offer to start from %s", strings.Join(bootTargets[o.Device], " or "))
	}
	enabled := "Once"
	if o.Always {
		enabled = "Continuous"
	}
	boot := map[string]any{"BootSourceOverrideEnabled": enabled, "BootSourceOverrideTarget": target}
	return s.change(ctx, http.MethodPatch, s.system, map[string]any{"Boot": boot}, s.etag, what)
}

// setLight switches the identify light.
func (s *Session) setLight(ctx context.Context, on bool) error {
	const what = "switching the light"
	l := s.light
	switch {
	case l.active != nil:
		return s.change(ctx, http.MethodPatch, l.path, map[string]any{"LocationIndicatorActive": on}, l.etag, what)
	case l.led != nil && !on:
		return s.change(ctx, http.MethodPatch, l.path, map[string]any{"IndicatorLED": "Off"}, l.etag, what)
	case l.led != nil:
		err := s.change(ctx, http.MethodPatch, l.path, map[string]any{"IndicatorLED": "Blinking"}, l.etag, what)
		if c := collect.ClassOf(err); err != nil && (c == collect.Refused || c == collect.Unsupported) {
			// A light that only lights.
			return s.change(ctx, http.MethodPatch, l.path, map[string]any{"IndicatorLED": "Lit"}, l.etag, what)
		}
		return err
	}
	return collect.Errorf(collect.Unsupported, "the BMC has no light to switch")
}

// restartBMC restarts the BMC itself: the manager of the system, or the only one there is.
func (s *Session) restartBMC(ctx context.Context) error {
	const what = "reading the BMC"
	path := ""
	if m := s.last.Links.ManagedBy; len(m) > 0 && strings.HasPrefix(m[0].ID, "/") {
		path = m[0].ID
	} else {
		list, err := s.members(ctx, "/redfish/v1/Managers", what)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return collect.Errorf(collect.Unsupported, "the BMC does not describe itself, so it cannot be restarted")
		}
		path = list[0]
	}
	var d struct {
		Actions struct {
			Reset action `json:"#Manager.Reset"`
		} `json:"Actions"`
	}
	if _, err := s.get(ctx, path, what, &d); err != nil {
		return err
	}
	offered, err := s.resetsOf(ctx, d.Actions.Reset)
	if err != nil {
		return err
	}
	return s.reset(ctx, d.Actions.Reset, offered, collect.OrderBMCRestart, "the BMC's reset")
}

// change sends a change and reads the answer. etag is the version it was made from: some BMCs
// refuse a change without one, and some refuse any they are given, so a refusal for the
// version alone is tried once more without it.
func (s *Session) change(ctx context.Context, method, path string, body any, etag, what string) error {
	data, err := json.Marshal(body)
	if err != nil {
		return collect.Errorf(collect.Internal, "%s: %v", what, err)
	}
	status, reply, err := s.c.send(ctx, method, path, data, etag)
	if err == nil && status == http.StatusPreconditionFailed && etag != "" {
		status, reply, err = s.c.send(ctx, method, path, data, "")
	}
	if err != nil {
		e := classify(err, what)
		if notSent(err) {
			return e
		}
		// It went out, and the connection broke or went silent before the answer.
		return &collect.Error{Class: e.Class, Detail: e.Detail, Err: fmt.Errorf("%w: %w", collect.ErrUnanswered, err)}
	}
	if status/100 == 2 {
		return nil
	}
	return refusal(status, reply, what)
}

// extended is the part of a Redfish error that says why.
type extended struct {
	Error struct {
		Message string `json:"message"`
		Info    []struct {
			ID      string `json:"MessageId"`
			Message string `json:"Message"`
		} `json:"@Message.ExtendedInfo"`
	} `json:"error"`
}

// notOffered are the Redfish messages for something this BMC does not have, by the last part
// of their id.
var notOffered = map[string]bool{"ActionNotSupported": true, "PropertyNotWritable": true, "PropertyUnknown": true, "PropertyValueNotInList": true,
	"ActionParameterNotSupported": true, "ActionParameterUnknown": true, "ActionParameterValueNotInList": true, "ActionParameterValueError": true}

// refusal is the failure a BMC's answer to a change means.
func refusal(status int, body []byte, what string) error {
	var x extended
	// Not every BMC sends JSON with an error; without it the status has to do.
	_ = json.Unmarshal(body, &x)
	why, id := x.Error.Message, ""
	if len(x.Error.Info) > 0 {
		id = x.Error.Info[0].ID
		if m := x.Error.Info[0].Message; m != "" {
			why = m
		}
	}
	id = id[strings.LastIndex(id, ".")+1:]
	// The BMC's own words, on one line and no longer than a line.
	why = strings.Join(strings.Fields(why), " ")
	if r := []rune(why); len(r) > 300 {
		why = string(r[:300])
	}
	if why != "" {
		why = ": " + why
	}
	switch {
	case status == http.StatusUnauthorized:
		return collect.Errorf(collect.AuthFailed, "%s: the BMC refused the credential (401)%s", what, why)
	case status == http.StatusForbidden || id == "InsufficientPrivilege":
		return collect.Errorf(collect.Permission, "%s: the BMC does not let this account do it (%d)%s", what, status, why)
	case notOffered[id], status == http.StatusNotFound, status == http.StatusMethodNotAllowed, status == http.StatusNotImplemented:
		return collect.Errorf(collect.Unsupported, "%s: the BMC does not offer it (%d)%s", what, status, why)
	}
	return collect.Errorf(collect.Refused, "%s: the BMC refused it (%d)%s", what, status, why)
}
