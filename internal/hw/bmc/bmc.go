// Package bmc has what the Redfish and the IPMI reader share: where a BMC is, the rows they
// report in the fact tables, the words they use, and the list of facts each scope covers.
package bmc

import (
	"errors"
	"math"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/facts"
)

// Address is where a BMC is, as read from the address a person recorded.
type Address struct {
	// Scheme is https or http when the address was written as a URL, and empty otherwise.
	Scheme string
	// Host is a name or an IP, IPv6 without brackets.
	Host string
	// Port is the port written in the address, 0 when there was none.
	Port int
}

// ParseAddress reads a recorded BMC address: "10.0.0.5", "bmc01:8443", "[fd00::5]:623" or
// "https://10.0.0.5/". A path in a URL is ignored: Redfish lives at /redfish/v1 on every BMC.
func ParseAddress(s string) (Address, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Address{}, errors.New("no BMC address")
	}
	var a Address
	hostport := s
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil {
			return Address{}, errors.New("BMC address is not a URL: " + s)
		}
		// Only these two speak Redfish; anything else is a typing mistake worth saying.
		if u.Scheme != "https" && u.Scheme != "http" {
			return Address{}, errors.New("BMC address must start with https:// or http://: " + s)
		}
		a.Scheme = u.Scheme
		hostport = u.Host
	}
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		// No port: the whole thing is the host, maybe an IPv6 address in brackets.
		host = strings.TrimSuffix(strings.TrimPrefix(hostport, "["), "]")
	} else {
		p, err := strconv.Atoi(port)
		if err != nil || p < 1 || p > 65535 {
			return Address{}, errors.New("BMC address has a bad port: " + s)
		}
		a.Port = p
	}
	// A host with a space or a slash in it is a mistake, not a name; so is one with a line end.
	if host == "" || strings.ContainsFunc(host, func(r rune) bool { return r <= ' ' || r == 0x7f || r == '/' || r == '\\' }) {
		return Address{}, errors.New("BMC address has no host: " + s)
	}
	a.Host = host
	return a, nil
}

// HostPort is host:port with the address's port, or def when it has none.
func (a Address) HostPort(def int) string {
	p := a.Port
	if p == 0 {
		p = def
	}
	return net.JoinHostPort(a.Host, strconv.Itoa(p))
}

// PortOr is the address's port, or def when it has none.
func (a Address) PortOr(def int) int {
	if a.Port == 0 {
		return def
	}
	return a.Port
}

// Words of health and status, worst last.
const (
	OK       = "ok"
	Warning  = "warning"
	Critical = "critical"
	Unknown  = "unknown"
)

// Worse is the worse of two health words; an unknown or empty one never wins.
func Worse(a, b string) string {
	rank := map[string]int{OK: 1, Warning: 2, Critical: 3}
	if rank[b] > rank[a] {
		return b
	}
	return a
}

// Kinds of sensor.
const (
	Temperature = "temperature"
	Fan         = "fan"
	Voltage     = "voltage"
	Current     = "current"
	Power       = "power"
	Other       = "other"
)

// Sensor is a row of bmc.sensors.
type Sensor struct {
	Name   string
	Kind   string
	Value  *float64
	Unit   string
	Status string
	// The thresholds; nil where the BMC gives none.
	LowerCritical, LowerWarning, UpperWarning, UpperCritical *float64
}

// Row is the sensor as a table row with every column of the catalog.
func (s Sensor) Row() map[string]any {
	return map[string]any{
		"name": s.Name, "kind": s.Kind, "value": num(s.Value), "unit": s.Unit, "status": s.Status,
		"lower_critical": num(s.LowerCritical), "lower_warning": num(s.LowerWarning),
		"upper_warning": num(s.UpperWarning), "upper_critical": num(s.UpperCritical),
	}
}

// Judge is a sensor's status from its reading and thresholds, for a BMC that gives no status
// of its own. A reading at a threshold counts as past it, as IPMI does.
func Judge(s *Sensor) string {
	if s.Value == nil {
		return Unknown
	}
	v := *s.Value
	at := func(t *float64, below bool) bool {
		if t == nil {
			return false
		}
		if below {
			return v <= *t
		}
		return v >= *t
	}
	switch {
	case at(s.LowerCritical, true) || at(s.UpperCritical, false):
		return Critical
	case at(s.LowerWarning, true) || at(s.UpperWarning, false):
		return Warning
	case s.LowerCritical != nil || s.UpperCritical != nil || s.LowerWarning != nil || s.UpperWarning != nil:
		return OK
	}
	// A reading with no lines to compare it with says nothing about health.
	return Unknown
}

// Event is a row of bmc.sel.
type Event struct {
	ID string
	// Time is zero when the BMC did not know it.
	Time     time.Time
	Severity string
	Message  string
	Sensor   string
}

// Handed are entries of a log as a run hands them on. ahead is by how much the BMC's clock, which their times are
// of, is ahead of the clock here.
func Handed(entries []Event, ahead time.Duration) []collect.Event {
	if ahead.Abs() < 5*time.Second {
		// The way there and back; every BMC would be a second or two off.
		ahead = 0
	}
	out := make([]collect.Event, 0, len(entries))
	for _, e := range entries {
		h := collect.Event{ID: e.ID, Severity: e.Severity, Sensor: e.Sensor, Message: e.Message, Ref: e.ID + " " + strconv.FormatInt(e.Time.Unix(), 10) + " " + e.Message}
		if !e.Time.IsZero() {
			h.At = e.Time.Add(-ahead)
		}
		out = append(out, h)
	}
	return out
}

// Row is the event as a table row.
func (e Event) Row() map[string]any {
	t := ""
	if !e.Time.IsZero() {
		t = e.Time.UTC().Format(time.RFC3339)
	}
	return map[string]any{"id": e.ID, "time": t, "severity": e.Severity, "message": e.Message, "sensor": e.Sensor}
}

// PSU is a row of bmc.psus.
type PSU struct {
	Name                      string
	State                     string
	CapacityWatts, InputWatts *float64
	Model, Serial             string
}

// Row is the power supply as a table row.
func (p PSU) Row() map[string]any {
	return map[string]any{
		"name": p.Name, "state": p.State, "capacity_watts": num(p.CapacityWatts),
		"input_watts": num(p.InputWatts), "model": Clean(p.Model), "serial": Clean(p.Serial),
	}
}

// NIC is a row of bmc.nics.
type NIC struct {
	Name      string
	MAC       string
	SpeedMbps *int64
	Link      string
}

// Row is the port as a table row.
func (n NIC) Row() map[string]any {
	var speed any
	if n.SpeedMbps != nil {
		speed = *n.SpeedMbps
	}
	return map[string]any{"name": n.Name, "mac": MAC(n.MAC), "speed_mbps": speed, "link": n.Link}
}

// Drive is a row of bmc.drives.
type Drive struct {
	Name, Model, Serial string
	CapacityBytes       *int64
	Media, Protocol     string
	Health              string
}

// Row is the drive as a table row.
func (d Drive) Row() map[string]any {
	var c any
	if d.CapacityBytes != nil {
		c = *d.CapacityBytes
	}
	return map[string]any{
		"name": d.Name, "model": Clean(d.Model), "serial": Clean(d.Serial), "capacity_bytes": c,
		"media": d.Media, "protocol": d.Protocol, "health": d.Health,
	}
}

// num is a table cell for an optional number: nil stays null in JSON. Values are rounded to
// thousandths, since BMC arithmetic gives 2.3000000000000003 for 2.3.
func num(v *float64) any {
	if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return nil
	}
	return Round(*v)
}

// Round rounds to thousandths, which is finer than any BMC sensor reads.
// A number too large to be rounded so is left as it is: it would come out as infinite.
func Round(v float64) float64 {
	if math.Abs(v) > 1e15 {
		return v
	}
	return math.Round(v*1000) / 1000
}

// Float is a pointer to v, for the optional numbers of a row.
func Float(v float64) *float64 { return &v }

// placeholders are what BMCs and firmware put in a field nobody filled in. A serial number of
// "To Be Filled By O.E.M." is not a serial number; reporting it would make every such machine
// look like it has drifted from what was recorded.
var placeholders = map[string]bool{
	"": true, "n/a": true, "na": true, "none": true, "null": true, "unknown": true,
	"not specified": true, "not available": true, "not applicable": true,
	"to be filled by o.e.m.": true, "default string": true, "0": true,
	"00000000-0000-0000-0000-000000000000": true, "ffffffff-ffff-ffff-ffff-ffffffffffff": true,
}

// Clean is s trimmed, or empty when it is only a placeholder.
func Clean(s string) string {
	s = strings.TrimSpace(strings.TrimRight(s, "\x00"))
	if placeholders[strings.ToLower(s)] {
		return ""
	}
	return s
}

// MAC is a MAC address in lower case with colons, or empty when s is none: BMCs write them with
// dashes, in capitals, or all zero for a port they do not know.
func MAC(s string) string {
	hw, err := net.ParseMAC(strings.ReplaceAll(strings.TrimSpace(s), "-", ":"))
	if err != nil {
		return ""
	}
	zero := true
	for _, b := range hw {
		if b != 0 {
			zero = false
		}
	}
	if zero {
		return ""
	}
	return hw.String()
}

// SetString sets a string fact when the value is not a placeholder.
func SetString(f map[string]any, key, value string) {
	if v := Clean(value); v != "" {
		f[key] = v
	}
}

// statusKeys are the facts a Status read covers: the state of the machine, with its leak detectors,
// which a leak must not wait for a Full read to show on. A Full read covers
// every bmc fact.
var statusKeys = []string{"bmc.power_state", "bmc.power_watts", "bmc.inlet_temp_c", "bmc.health", "bmc.sensors", "bmc.leaks"}

// Keys are the facts a scope covers.
func Keys(scope collect.Scope) []string {
	if scope == collect.Status {
		return statusKeys
	}
	var out []string
	for _, f := range facts.All() {
		if f.Source == "bmc" {
			out = append(out, f.Key)
		}
	}
	return out
}

// Owns tells whether a read of a scope is responsible for a fact: a Status read must not make
// the inventory that only a Full read sees look gone.
func Owns(scope collect.Scope, key string) bool {
	for _, k := range Keys(scope) {
		if k == key {
			return true
		}
	}
	return false
}

// Finish notes every fact of the scope that the read did not report as missing, with why: the
// reason already noted for it, or unsupported (the BMC does not give it).
func Finish(r *collect.Result, scope collect.Scope) {
	if r.Missing == nil {
		r.Missing = map[string]string{}
	}
	for _, k := range Keys(scope) {
		if _, ok := r.Facts[k]; ok {
			delete(r.Missing, k)
			continue
		}
		if _, ok := r.Missing[k]; !ok {
			r.Missing[k] = "unsupported"
		}
	}
	// A reason noted for a fact outside the scope means nothing to the run; drop it.
	for k := range r.Missing {
		if !Owns(scope, k) {
			delete(r.Missing, k)
		}
	}
}

// NewResult is an empty result.
func NewResult() *collect.Result {
	return &collect.Result{Facts: map[string]any{}, Missing: map[string]string{}}
}

// MaxRaw is the most raw output a result keeps, as the collect package says.
const MaxRaw = 8 << 20
