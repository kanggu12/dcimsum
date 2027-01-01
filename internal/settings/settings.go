// Package settings is the list of what an admin can set for the whole installation, with each
// setting's type, default and limits, and a cache that the rest of the server reads them from.
//
// Settings live in the database, not in a file, so that they are changed on the Settings page
// and kept in backups; what must be known before the database opens (the data folder, the
// address to listen on) is in the server's flags instead.
package settings

import (
	// The time zones go into the binary: a small container or a minimal install has no zone files,
	// and there the server knew no zone but UTC.
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	_ "time/tzdata"
	"unicode/utf8"

	"github.com/kanggu12/dcimsum/internal/reliability"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Setting describes one setting.
type Setting struct {
	Key  string `json:"key"`
	Type string `json:"type" enum:"integer,string,bool"`
	// Default is the value when nobody has set one.
	Default any `json:"default"`
	// Min and Max bound an integer.
	Min int64 `json:"min,omitempty"`
	Max int64 `json:"max,omitempty"`
	// Options are the values a string takes, when it takes only some.
	Options []string `json:"options,omitempty"`
	Doc     string   `json:"doc"`
}

// Catalog is every setting. A key that is not here cannot be set.
var Catalog = []Setting{
	{Key: "install.name", Type: "string", Default: "dcimsum", Doc: "The name of this installation, shown at the top of every page."},
	{Key: "install.timezone", Type: "string", Default: "UTC", Doc: "The time zone times are shown in, as an IANA name like Asia/Seoul."},
	{Key: "collect.enabled", Type: "bool", Default: true, Doc: "Collect from devices on a schedule. Collecting by hand works either way."},
	{Key: "collect.ssh_interval_min", Type: "integer", Default: int64(360), Min: 5, Max: 10080, Doc: "Minutes between collections over SSH, for devices that do not set their own."},
	{Key: "collect.ssh_status_interval_min", Type: "integer", Default: int64(5), Min: 0, Max: 1440, Doc: "Minutes between short reads over SSH of how busy, full and hot each device is. 0 turns them off."},
	{Key: "collect.bmc_status_interval_min", Type: "integer", Default: int64(5), Min: 1, Max: 1440, Doc: "Minutes between reads of power state and sensors from BMCs."},
	{Key: "collect.bmc_full_interval_min", Type: "integer", Default: int64(1440), Min: 60, Max: 10080, Doc: "Minutes between full reads of BMCs (inventory, firmware, event log)."},
	{Key: "collect.snmp_status_interval_min", Type: "integer", Default: int64(5), Min: 0, Max: 1440, Doc: "Minutes between short reads over SNMP of ports, traffic, sensors and the load of PDUs. 0 turns them off."},
	{Key: "collect.snmp_full_interval_min", Type: "integer", Default: int64(360), Min: 5, Max: 10080, Doc: "Minutes between full reads over SNMP (parts, neighbors, VLANs, MAC addresses), for devices that do not set their own."},
	{Key: "collect.ssh_keep_min", Type: "integer", Default: int64(60), Min: 0, Max: 1440, Doc: "Minutes an SSH connection to a device is used again after its sign-in, so that a device read every few minutes is not signed in to each time. 0 signs in for every read."},
	{Key: "collect.ssh_concurrency", Type: "integer", Default: int64(32), Min: 1, Max: 256, Doc: "Devices collected over SSH at the same time."},
	{Key: "collect.bmc_concurrency", Type: "integer", Default: int64(32), Min: 1, Max: 512, Doc: "BMCs read at the same time."},
	{Key: "collect.snmp_concurrency", Type: "integer", Default: int64(32), Min: 1, Max: 512, Doc: "Devices read over SNMP at the same time."},
	{Key: "collect.timeout_sec", Type: "integer", Default: int64(90), Min: 10, Max: 3600, Doc: "Seconds one device's collection may take, all of it, before it is given up."},
	{Key: "power.role", Type: "string", Default: "admin", Options: []string{"admin", "operator"}, Doc: "Who may turn devices on and off, restart them, set what they start from and switch their light: admin, or operator and above."},
	{Key: "power.stagger_sec", Type: "integer", Default: int64(2), Min: 0, Max: 300, Doc: "Seconds between one machine and the next when several are turned on or restarted, so that they do not all draw their starting current at once. 0 starts them together."},
	{Key: "power.wait_sec", Type: "integer", Default: int64(300), Min: 30, Max: 3600, Doc: "Seconds a machine may take to shut down before it is said that the change was not seen. Nothing is forced when they are over."},
	{Key: "console.role", Type: "string", Default: "admin", Options: []string{"admin", "operator", "off"}, Doc: "Who may open consoles on devices: admin, or operator and above. off turns consoles off."},
	{Key: "console.keep_min", Type: "integer", Default: int64(10), Min: 1, Max: 1440, Doc: "Minutes a console stays open when nobody looks at it."},
	{Key: "console.idle_min", Type: "integer", Default: int64(60), Min: 0, Max: 1440, Doc: "Minutes after which a console ends when nothing is typed or printed in it. 0 keeps it."},
	{Key: "health.disk_warning_percent", Type: "integer", Default: int64(90), Min: 1, Max: 100, Doc: "How full a filesystem may be, in percent, before it is a warning."},
	{Key: "health.disk_critical_percent", Type: "integer", Default: int64(97), Min: 1, Max: 100, Doc: "How full a filesystem may be, in percent, before it is critical."},
	{Key: "health.disk_full_days", Type: "integer", Default: int64(7), Min: 0, Max: 365, Doc: "A filesystem that will be full within this many days, going on as over the last week, is a warning already. 0 turns it off."},
	{Key: "health.memory_warning_percent", Type: "integer", Default: int64(95), Min: 1, Max: 100, Doc: "How much of the memory may be in use, in percent, before it is a warning."},
	{Key: "health.inlet_warning_c", Type: "integer", Default: int64(32), Min: 10, Max: 80, Doc: "The inlet temperature, in degrees Celsius, from which it is a warning."},
	{Key: "health.inlet_critical_c", Type: "integer", Default: int64(40), Min: 10, Max: 80, Doc: "The inlet temperature, in degrees Celsius, from which it is critical."},
	{Key: "health.gpu_warning_c", Type: "integer", Default: int64(85), Min: 30, Max: 120, Doc: "The temperature of a GPU, in degrees Celsius, from which it is a warning."},
	{Key: "health.gpu_critical_c", Type: "integer", Default: int64(92), Min: 30, Max: 120, Doc: "The temperature of a GPU, in degrees Celsius, from which it is critical."},
	{Key: "health.ups_warning_percent", Type: "integer", Default: int64(80), Min: 1, Max: 200, Doc: "The load of a UPS, in percent, from which it is a warning."},
	{Key: "health.ups_critical_percent", Type: "integer", Default: int64(100), Min: 1, Max: 200, Doc: "The load of a UPS, in percent, from which it is critical."},
	{Key: "health.bank_warning_percent", Type: "integer", Default: int64(80), Min: 1, Max: 200, Doc: "The load of a phase or a breaker of a PDU, in percent of its rating, from which it is a warning."},
	{Key: "health.bank_critical_percent", Type: "integer", Default: int64(100), Min: 1, Max: 200, Doc: "The load of a phase or a breaker of a PDU, in percent of its rating, from which it is critical."},
	{Key: "health.recover_percent", Type: "integer", Default: int64(2), Min: 0, Max: 50, Doc: "How far back under its limit a reading in percent has to be before the issue is over, in percentage points; for power against a rating or a budget, in percent of that. With 0 a reading that goes up and down at its limit is a new issue each time."},
	{Key: "health.recover_c", Type: "integer", Default: int64(2), Min: 0, Max: 20, Doc: "How far back under its limit a temperature has to be before the issue is over, in degrees Celsius."},
	{Key: "health.certificate_days", Type: "integer", Default: int64(14), Min: 1, Max: 365, Doc: "Days before a certificate of a service runs out from which it is a warning."},
	{Key: "health.rack_check_days", Type: "integer", Default: int64(0), Min: 0, Max: 3650, Doc: "Days a rack may go without a check at the rack before that is a warning of the rack (check.overdue); a rack with no device in it is never due. 0 turns it off."},
	{Key: "health.warranty_days", Type: "integer", Default: int64(90), Min: 1, Max: 3650, Doc: "Days before the warranty of a device ends from which it is a warning."},
	{Key: "health.secret_days", Type: "integer", Default: int64(365), Min: 0, Max: 3650, Doc: "Days a credential's secret may go unchanged before it is shown as old. 0 never shows one so."},
	// The three are for the report of the energy (energy.go in store). A price and grams have decimals, and may be left out:
	// they are text, which is a number or nothing.
	{Key: "energy.price", Type: "string", Default: "", Doc: "What a kilowatt-hour costs, as 0.18, for the months without a cost of their own on the bill. Empty for no cost."},
	{Key: "energy.currency", Type: "string", Default: "", Doc: "The currency of the price and of the bills, by its three letters, as USD."},
	{Key: "energy.co2", Type: "string", Default: "", Doc: "Grams of carbon dioxide for a kilowatt-hour, by the supplier or the grid. Empty for none."},
	{Key: "reliability.target", Type: "string", Default: "99.9", Doc: "For how much of the time the devices are to be there, in percent, as 99.95. A site, a room or a team can have another one of its own."},
	{Key: "reliability.measure", Type: "string", Default: "answers", Options: []string{"answers", "critical"}, Doc: "What counts as a device that is not there. answers: one that does not answer, or that is off while it is on record as in use; critical: one with any critical issue."},
	{Key: "reliability.hours", Type: "string", Default: "always", Options: []string{"always", "work"}, Doc: "Which hours count: always, or only those of work."},
	{Key: "reliability.work_days", Type: "string", Default: "mon,tue,wed,thu,fri", Doc: "The days of work, as mon,tue,wed,thu,fri."},
	{Key: "reliability.work_from", Type: "string", Default: "09:00", Doc: "When work begins, as HH:MM in the installation's time zone."},
	{Key: "reliability.work_to", Type: "string", Default: "18:00", Doc: "When work ends, as HH:MM. An end that is no later than the beginning is of the next day."},
	{Key: "reliability.brief_min", Type: "integer", Default: int64(5), Min: 0, Max: 1440, Doc: "An issue that was over within this many minutes went away by itself: it is counted beside the others. 0 counts every one."},
	{Key: "reliability.planned", Type: "bool", Default: true, Doc: "Leave quiet times out: what a device did in one counts neither for it nor against it."},
	{Key: "retention.reliability_days", Type: "integer", Default: int64(1130), Min: 30, Max: 3650, Doc: "Days it is kept when each device was watched and what was wrong with it, for the numbers of reliability, also of devices that are deleted since."},
	{Key: "retention.fact_changes_days", Type: "integer", Default: int64(365), Min: 7, Max: 3650, Doc: "Days the history of changed facts is kept."},
	{Key: "retention.samples_days", Type: "integer", Default: int64(7), Min: 1, Max: 90, Doc: "Days every reading of the graphs is kept."},
	{Key: "retention.sample_hours_days", Type: "integer", Default: int64(180), Min: 7, Max: 3650, Doc: "Days the lowest, average and highest of each hour are kept for the graphs."},
	{Key: "retention.energy_days", Type: "integer", Default: int64(1130), Min: 7, Max: 3650, Doc: "Days the power of each hour is kept of rooms, of everything and of meters, for the report of the energy; never shorter than the hours of the graphs."},
	{Key: "retention.issues_days", Type: "integer", Default: int64(365), Min: 7, Max: 3650, Doc: "Days the record of faults that are over is kept."},
	{Key: "retention.alerts_days", Type: "integer", Default: int64(90), Min: 7, Max: 3650, Doc: "Days the record of the alerts that were sent is kept, and quiet times that are over."},
	{Key: "retention.short_runs_hours", Type: "integer", Default: int64(24), Min: 1, Max: 720, Doc: "Hours the record of short reads that went well is kept. There is one every few minutes from each device."},
	{Key: "retention.runs_days", Type: "integer", Default: int64(90), Min: 7, Max: 3650, Doc: "Days the record of collection runs is kept."},
	{Key: "retention.events_days", Type: "integer", Default: int64(365), Min: 7, Max: 3650, Doc: "Days what happened to the devices is kept: the entries of their BMCs' logs, the errors of their kernels, and when they were turned on, turned off and started. Never more than 3,000 of one device."},
	{Key: "retention.serial_days", Type: "integer", Default: int64(30), Min: 1, Max: 3650, Doc: "Days what serial ports printed is kept, of the devices that are set to it, and never more than 16 MiB of one."},
	{Key: "retention.audit_days", Type: "integer", Default: int64(730), Min: 30, Max: 3650, Doc: "Days the audit log is kept."},
	{Key: "backup.enabled", Type: "bool", Default: true, Doc: "Make a backup of the database every day, in the backups folder of the data folder."},
	{Key: "backup.time", Type: "string", Default: "03:00", Doc: "The time of day it is made, as HH:MM in the installation's time zone. One missed while the server was off is made when it starts."},
	{Key: "backup.readings", Type: "bool", Default: true, Doc: "Put what the graphs are drawn of, and what serial ports printed, into the daily backups. It is nearly all of a large database; without it a backup has everything else."},
	{Key: "backup.keep", Type: "integer", Default: int64(7), Min: 1, Max: 365, Doc: "How many automatic backups are kept; the oldest goes when there is one more. One made by hand stays."},
	{Key: "auth.second_step", Type: "string", Default: "optional", Options: []string{"optional", "admins", "everyone"}, Doc: "Who has to sign in with a code from their phone beside the password: nobody has to (optional), admins, or everyone. Whoever has to and has not set it up is asked to at their next page. It is for passwords typed here, dcimsum's own and a directory's; an OpenID Connect or SAML provider has a second step of its own."},
	{Key: "auth.session_days", Type: "integer", Default: int64(7), Min: 1, Max: 90, Doc: "Days a sign-in lasts without being used."},
}

// pairs are the limits with a warning and a critical side: the warning comes first.
var pairs = [][2]string{
	{"health.disk_warning_percent", "health.disk_critical_percent"},
	{"health.inlet_warning_c", "health.inlet_critical_c"},
	{"health.gpu_warning_c", "health.gpu_critical_c"},
	{"health.ups_warning_percent", "health.ups_critical_percent"},
	{"health.bank_warning_percent", "health.bank_critical_percent"},
}

// CheckTogether says which of the settings do not go with each other, by key, once changed (the
// checked values that were sent) are laid over stored: a critical limit under its warning made
// every disk past it critical, with nothing said. Only a pair that is changed is looked at.
func CheckTogether(stored, changed map[string]string) map[string]error {
	value := func(key string) int64 {
		s, _ := Lookup(key)
		for _, m := range []map[string]string{changed, stored} {
			if v, ok := m[key]; ok {
				if n, err := strconv.ParseInt(v, 10, 64); err == nil {
					return n
				}
			}
		}
		return s.Default.(int64)
	}
	out := map[string]error{}
	for _, p := range pairs {
		_, a := changed[p[0]]
		_, b := changed[p[1]]
		if w, c := value(p[0]), value(p[1]); (a || b) && w > c {
			// At the one that was changed, or at the critical one of both.
			at := p[1]
			if !b {
				at = p[0]
			}
			out[at] = fmt.Errorf("the warning limit (%d) is over the critical one (%d)", w, c)
		}
	}
	return out
}

// amount is a number of which there are none below zero, and currency the code of one, as ISO 4217 has them.
var (
	amount   = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
	currency = regexp.MustCompile(`^[A-Z]{3}$`)
)

// Lookup is the setting with a key.
func Lookup(key string) (Setting, bool) {
	for _, s := range Catalog {
		if s.Key == key {
			return s, true
		}
	}
	return Setting{}, false
}

// Check reads a value sent for a setting and says what is wrong with it. The value comes back
// as it is stored: JSON text.
func Check(key string, value json.RawMessage) (string, error) {
	s, ok := Lookup(key)
	if !ok {
		return "", fmt.Errorf("there is no setting %q", key)
	}
	switch s.Type {
	case "integer":
		var n int64
		if err := json.Unmarshal(value, &n); err != nil {
			return "", fmt.Errorf("%s is a whole number", key)
		}
		if n < s.Min || n > s.Max {
			return "", fmt.Errorf("%s is from %d to %d", key, s.Min, s.Max)
		}
		return strconv.FormatInt(n, 10), nil
	case "bool":
		var b bool
		if err := json.Unmarshal(value, &b); err != nil {
			return "", fmt.Errorf("%s is true or false", key)
		}
		return strconv.FormatBool(b), nil
	default:
		var str string
		if err := json.Unmarshal(value, &str); err != nil {
			return "", fmt.Errorf("%s is text", key)
		}
		if utf8.RuneCountInString(str) > 200 {
			return "", fmt.Errorf("%s is at most 200 characters", key)
		}
		if len(s.Options) > 0 && !slices.Contains(s.Options, str) {
			return "", fmt.Errorf("%s is one of %s", key, strings.Join(s.Options, ", "))
		}
		if key == "install.timezone" {
			// "Local" is whatever zone the machine the server runs on has, not a zone: the same
			// setting would show other times after a move to another machine, or in a backup
			// read elsewhere.
			if _, err := time.LoadLocation(str); err != nil || str == "" || str == "Local" {
				return "", fmt.Errorf("%q is not a time zone this server knows", str)
			}
		}
		if key == "backup.time" || key == "reliability.work_from" || key == "reliability.work_to" {
			if _, err := time.Parse("15:04", str); err != nil || len(str) != 5 {
				return "", fmt.Errorf("%q is not a time of day like 03:00", str)
			}
		}
		if (key == "energy.price" || key == "energy.co2") && str != "" {
			// As it is written in JSON: neither 1e3 nor 0,18 is what somebody meant to say.
			if v, err := strconv.ParseFloat(str, 64); err != nil || !amount.MatchString(str) || v > 1e9 {
				return "", fmt.Errorf("%q is not a number like 0.18", str)
			}
		}
		if key == "reliability.target" {
			if v, err := strconv.ParseFloat(str, 64); err != nil || !amount.MatchString(str) || v <= 0 || v >= 100 {
				return "", fmt.Errorf("%q is not a share under 100 like 99.9", str)
			}
		}
		if key == "reliability.work_days" {
			if _, err := reliability.Days(str); err != nil {
				return "", err
			}
		}
		if key == "energy.currency" && str != "" && !currency.MatchString(str) {
			return "", fmt.Errorf("%q is not a currency like USD", str)
		}
		if key == "install.name" && str == "" {
			return "", fmt.Errorf("%s cannot be empty", key)
		}
		b, _ := json.Marshal(str)
		return string(b), nil
	}
}

// Cache holds the settings as last read, for the parts of the server that read them often (the
// collection schedule reads them every minute). Reload after every change.
type Cache struct {
	store *store.Store
	vals  atomic.Pointer[map[string]string]
	// reading is held from the read to its end: of two at once the one that read first could be the
	// last to say what it read.
	reading sync.Mutex
	// begun counts the reads.
	begun atomic.Int64
}

// NewCache makes a cache and reads the settings into it.
func NewCache(ctx context.Context, s *store.Store) (*Cache, error) {
	c := &Cache{store: s}
	return c, c.Reload(ctx)
}

// Reload reads the settings again.
func (c *Cache) Reload(ctx context.Context) error {
	c.reading.Lock()
	defer c.reading.Unlock()
	return c.read(ctx)
}

// Fresh reads the settings again, and leaves them as they are when that takes longer than freshWait. Of
// many who ask at once most have the answer of one read, or its failure.
func (c *Cache) Fresh(ctx context.Context) {
	before := c.begun.Load()
	c.reading.Lock()
	defer c.reading.Unlock()
	if c.begun.Load() > before {
		// It began after this was asked.
		return
	}
	ctx, cancel := context.WithTimeout(ctx, freshWait)
	defer cancel()
	_ = c.read(ctx)
}

// freshWait is how long a request waits for the settings while the database does not answer.
const freshWait = time.Second

func (c *Cache) read(ctx context.Context) error {
	c.begun.Add(1)
	m, err := c.store.GetSettings(ctx, c.store.Read())
	if err != nil {
		return err
	}
	c.vals.Store(&m)
	return nil
}

// raw is the stored JSON of a setting, or "" when it is not set.
func (c *Cache) raw(key string) string {
	if m := c.vals.Load(); m != nil {
		return (*m)[key]
	}
	return ""
}

// Value is a setting's value, its default when it is not set or is stored wrong.
func (c *Cache) Value(key string) any {
	s, ok := Lookup(key)
	if !ok {
		return nil
	}
	raw := c.raw(key)
	if raw == "" {
		return s.Default
	}
	if _, err := Check(key, json.RawMessage(raw)); err != nil {
		// A value stored by an older version with other limits falls back to the default
		// rather than stopping the server.
		return s.Default
	}
	var v any
	json.Unmarshal([]byte(raw), &v)
	if f, ok := v.(float64); ok {
		return int64(f)
	}
	return v
}

// Int is an integer setting. def is used for a key that is not in the catalog, so that a part
// of the server that asks for a setting this version does not have still works.
func (c *Cache) Int(key string, def int) int {
	if v, ok := c.Value(key).(int64); ok {
		return int(v)
	}
	return def
}

// String is a text setting.
func (c *Cache) String(key string) string {
	v, _ := c.Value(key).(string)
	return v
}

// Bool is a true-or-false setting.
func (c *Cache) Bool(key string) bool {
	v, _ := c.Value(key).(bool)
	return v
}
