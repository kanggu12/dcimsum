// Package redfish reads a BMC over Redfish: the machine's power state and sensors, and in a
// full read its inventory, the BMC itself and the event log.
//
// Each read opens one session and closes it whatever happens. BMCs have only a few session
// slots, and the earlier tool locked BMCs by leaving sessions open until they timed out.
package redfish

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
	"github.com/stmcginnis/gofish"
	"github.com/stmcginnis/gofish/schemas"
)

// Reader reads BMCs over Redfish. Between reads it remembers only how far it read each event log, and it is
// safe to share.
type Reader struct {
	log *slog.Logger
	// Wrap, when set, wraps the HTTP transport of every read. Tests use it to watch and
	// record the requests.
	Wrap func(http.RoundTripper) http.RoundTripper
	// marks are what is remembered of each BMC's event log, so that a short read asks for what is new.
	marks logMarks
	// tickets are what each BMC gave to go on with its TLS session, by device and address. Signing for a new one is
	// the hardest work a BMC's small processor does for a read, and it is asked for one every few minutes.
	tickets sync.Map
}

// ticketsOf are the tickets of one BMC. The certificate that came with them is held against the one trusted each
// time, as that of a new session is.
func (r *Reader) ticketsOf(t collect.BMCTarget) tls.ClientSessionCache {
	c, _ := r.tickets.LoadOrStore(fmt.Sprintf("%d %s %s", t.DeviceID, t.Address, t.TLS), tls.NewLRUClientSessionCache(2))
	return c.(tls.ClientSessionCache)
}

// New makes a reader that logs to log.
func New(log *slog.Logger) *Reader {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Reader{log: log}
}

// Read reads a BMC. A failure is an *collect.Error; one that wraps ErrNoService means no
// Redfish service is at the address.
func (r *Reader) Read(ctx context.Context, t collect.BMCTarget, scope collect.Scope) (*collect.Result, error) {
	c, err := newConn(t, r.log, r.Wrap, r.ticketsOf(t))
	if err != nil {
		return nil, err
	}
	// Whatever happens, no connection stays open after the read.
	defer c.close()
	if err := c.probe(ctx); err != nil {
		return nil, err
	}
	if err := c.login(ctx); err != nil {
		return nil, err
	}
	// Deferred right after the login, before anything else can fail.
	defer c.logout(ctx)
	api, err := c.connect(ctx)
	if err != nil {
		return nil, classify(err, "reading the service root")
	}
	rd := &reading{c: c, api: api, res: bmc.NewResult()}
	if scope == collect.Who {
		if err := rd.who(); err != nil {
			return nil, err
		}
		bmc.Finish(rd.res, scope)
		return rd.res, nil
	}
	if err := rd.state(); err != nil {
		return nil, err
	}
	if scope == collect.Full {
		if err := rd.inventory(); err != nil {
			return nil, err
		}
	} else if err := rd.recent(&r.marks); err != nil {
		return nil, err
	}
	bmc.Finish(rd.res, scope)
	rd.res.Raw = c.raw.bytes()
	return rd.res, nil
}

// connect makes the gofish client on the session (or basic auth) already set up.
func (c *conn) connect(ctx context.Context) (*gofish.APIClient, error) {
	cfg := gofish.ClientConfig{
		Endpoint:   c.base.String(),
		HTTPClient: c.hc,
		// The transport is set up for this BMC already; gofish must not change it.
		NoModifyTransport: true,
		// One TLS connection for many requests instead of one each.
		ReuseConnections: true,
		// Few at a time: BMC web servers are small and fall over under a burst.
		MaxConcurrentRequests: 4,
		// Ask for whole collections in one request where the BMC can expand them; gofish
		// falls back to one request per member where it cannot.
		AutoExpand: true,
	}
	if c.token != "" {
		cfg.Session = &gofish.Session{ID: c.session, Token: c.token}
	} else {
		cfg.Username, cfg.Password, cfg.BasicAuth = c.t.Username, c.t.Password, true
	}
	return gofish.ConnectContext(ctx, cfg)
}

// reading is the state of one read while it goes through the BMC's resources.
type reading struct {
	c   *conn
	api *gofish.APIClient
	res *collect.Result
	// systems are all the BMC has, and system the machine itself among them.
	systems []*schemas.ComputerSystem
	system  *schemas.ComputerSystem
	chassis *schemas.Chassis
	links   chassisLinks
	manager *schemas.Manager
	sensors []sensor
	// ahead is by how much the BMC's clock is ahead of the one here.
	ahead time.Duration
	// power is the older Power resource, read at most once.
	power     *oldPower
	powerRead bool
}

// chassisLinks are the chassis links the reader follows, read from the chassis JSON itself:
// gofish keeps some of them private.
type chassisLinks struct {
	Thermal            link `json:"Thermal"`
	Power              link `json:"Power"`
	ThermalSubsystem   link `json:"ThermalSubsystem"`
	PowerSubsystem     link `json:"PowerSubsystem"`
	EnvironmentMetrics link `json:"EnvironmentMetrics"`
	Sensors            link `json:"Sensors"`
}

// soft takes a failure to read one part. A failure that will stop every other part too
// (refused credential, changed pin, a BMC that stopped answering) ends the read; any other
// marks the result partial and the facts of that part as not read.
func (rd *reading) soft(err error, what string, keys ...string) error {
	if err == nil {
		return nil
	}
	e := classify(err, what)
	reason := "error"
	switch {
	case errors.Is(e, errForbidden) && !rd.c.proven.Load():
		// No login proved the credential (a BMC without sessions gets the password with each
		// request) and nothing signed with it was answered yet: some BMCs answer a wrong
		// password with 403, and it counts as refused.
		return collect.Errorf(collect.AuthFailed, "%s: the BMC refused the credential (403)", what)
	case errors.Is(e, errForbidden):
		// Signed in, and a 403 for this part: the account's role may not read it. The other
		// parts are read, and the credential is not counted as refused (three refusals pause
		// the device, and this one would come back at every read).
		reason = "forbidden"
	case fatal(e):
		return e
	}
	rd.res.Partial = true
	for _, k := range keys {
		rd.res.Missing[k] = reason
	}
	rd.c.log.Info("part of a BMC could not be read", "device", rd.c.t.Name, "part", what, "err", e)
	return nil
}

// safely calls one of gofish's readers and turns a panic in it into that reader's error: a list
// answered with "null" makes it follow a pointer to nothing, and the whole BMC's reading went
// with it, the parts that had been read well too.
func safely[T any](read func() (T, error)) (got T, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("the BMC's answer is not in a form that can be read (%v)", r)
		}
	}()
	return read()
}

// getJSON reads a resource into v, for the resources gofish does not model fully.
func (rd *reading) getJSON(uri string, v any) error {
	resp, err := rd.api.Get(uri)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// state reads what a status read covers: power state, health, sensors, power draw, inlet
// temperature and leak detectors.
func (rd *reading) state() error {
	systems, err := safely(rd.api.Service.Systems)
	if err := rd.soft(err, "reading the systems", "bmc.power_state", "bmc.health"); err != nil {
		return err
	}
	rd.systems, rd.system = systems, pickSystem(systems)
	if rd.system != nil {
		// The chassis the system is in holds its sensors.
		list, err := safely(rd.system.Chassis)
		if err := rd.soft(err, "reading the system's chassis", "bmc.sensors"); err != nil {
			return err
		}
		if len(list) > 0 {
			rd.chassis = list[0]
		}
	}
	if rd.chassis == nil {
		// No link from the system: pick from all chassis.
		list, err := safely(rd.api.Service.Chassis)
		if err := rd.soft(err, "reading the chassis", "bmc.sensors"); err != nil {
			return err
		}
		rd.chassis = pickChassis(list)
	}
	if rd.chassis != nil {
		// A chassis whose JSON cannot be read for links simply has none to follow.
		_ = json.Unmarshal(rd.chassis.RawData, &rd.links)
	}

	// Power state: the system's, else the chassis'.
	ps := ""
	if rd.system != nil {
		ps = string(rd.system.PowerState)
	}
	if ps == "" && rd.chassis != nil {
		ps = string(rd.chassis.PowerState)
	}
	if ps != "" {
		rd.res.Facts["bmc.power_state"] = powerWord(ps)
	}

	// Health: the worse of the system's and the chassis' rolled-up health.
	h := ""
	if rd.system != nil {
		h = bmc.Worse(h, healthWord(rd.system.Status))
	}
	if rd.chassis != nil {
		h = bmc.Worse(h, healthWord(rd.chassis.Status))
	}
	if h != "" {
		rd.res.Facts["bmc.health"] = h
	}

	if err := rd.readSensors(); err != nil {
		return err
	}
	if err := rd.readWatts(); err != nil {
		return err
	}
	if err := rd.readInlet(); err != nil {
		return err
	}
	return rd.readLeaks()
}

// pickSystem is the computer system the BMC manages: the physical one when it lists several.
func pickSystem(list []*schemas.ComputerSystem) *schemas.ComputerSystem {
	for _, s := range list {
		if s.SystemType == schemas.PhysicalSystemType {
			return s
		}
	}
	if len(list) > 0 {
		return list[0]
	}
	return nil
}

// pickChassis is the chassis with sensors, when nothing links the system to one.
func pickChassis(list []*schemas.Chassis) *schemas.Chassis {
	for _, ch := range list {
		var l chassisLinks
		if json.Unmarshal(ch.RawData, &l) == nil && (l.Sensors.ID != "" || l.Thermal.ID != "") {
			return ch
		}
	}
	if len(list) > 0 {
		return list[0]
	}
	return nil
}

// powerWord is the power state as the pages use it: off, or on for every other state
// (powering on or off, paused): the machine is not simply off then.
func powerWord(s string) string {
	if strings.EqualFold(s, "Off") {
		return "off"
	}
	return "on"
}

// healthWord is a Redfish status as ok, warning or critical, preferring the rolled-up health
// (which includes the parts) and empty when the BMC gives none.
func healthWord(st schemas.Status) string {
	h := st.HealthRollup
	if h == "" {
		h = st.Health
	}
	return healthOf(string(h))
}

// healthOf maps a Redfish Health value.
func healthOf(h string) string {
	switch strings.ToLower(h) {
	case "ok":
		return bmc.OK
	case "warning":
		return bmc.Warning
	case "critical":
		return bmc.Critical
	}
	return ""
}
