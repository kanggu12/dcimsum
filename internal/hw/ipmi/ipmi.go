// Package ipmi reads a BMC over IPMI 2.0 (RMCP+ on UDP): power state and sensors, and in a
// full read the FRU, the BMC's identity and network settings, and the event log.
//
// Everything is in Go (go-ipmi); no ipmitool. Each read opens one session and closes it on
// every path.
package ipmi

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bougou/go-ipmi/pkg/client"
	"github.com/bougou/go-ipmi/pkg/types"
	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
	"golang.org/x/net/proxy"
)

const (
	// defaultPort is IPMI over LAN's port.
	defaultPort = 623
	// exchangeTimeout and retries bound one request: UDP drops packets, so each request is
	// sent again a few times before the BMC counts as silent.
	exchangeTimeout = 2 * time.Second
	retries         = 2
	// closeTimeout bounds closing the session, which runs even when the read was stopped.
	closeTimeout = 5 * time.Second
	// maxSELWalk bounds the event log entries walked, against a BMC whose last record never
	// comes. Real logs hold up to a few thousand entries.
	maxSELWalk = 16384
	// maxSDRRecords bounds the SDR records counted, and the sensors read when they cannot be
	// counted. Real repositories hold a few hundred.
	maxSDRRecords = 4096
)

// suites are the RMCP+ cipher suites tried, in order: 17 (SHA-256) where the BMC has it, then
// 3 (SHA-1, the one every IPMI 2.0 BMC has), then 1 for the oldest. Nothing is remembered
// between reads: a firmware update can change what a BMC accepts. Suite 1 has no encryption and
// nothing that tells a changed message: it is only for a device that is set to IPMI. Where IPMI
// is tried because Redfish did not answer, someone on the way could have seen to both.
var suites = []types.CipherSuiteID{17, 3, 1}

// suitesFor are the suites tried for a target.
func suitesFor(t collect.BMCTarget) []types.CipherSuiteID {
	if t.Protocol == "ipmi" {
		return suites
	}
	return suites[:2]
}

// Reader reads BMCs over IPMI. Between reads it remembers only how far it read each event log, and it is safe
// to share.
type Reader struct {
	log *slog.Logger
	// marks are what is remembered of each BMC's event log, so that a short read asks for what is new.
	marks logMarks
	// Record, when set, gets what each read got from the BMC before it is turned into facts.
	// The tool that records test fixtures uses it.
	Record func(*Snapshot)
	// ask is how often the BMC of an open serial port is asked whether it is there; tests shorten it.
	ask time.Duration
}

// New makes a reader that logs to log.
func New(log *slog.Logger) *Reader {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Reader{log: log, ask: aliveEvery}
}

// ErrNoJumpHost is the failure for an IPMI read through an access path.
var ErrNoJumpHost = errors.New("IPMI runs over UDP and cannot go through an SSH jump host")

// where is the host and port a target's IPMI is at, or why it cannot be reached at all.
func where(t collect.BMCTarget) (string, int, error) {
	if t.Dial != nil && t.Gateway == nil {
		// SSH forwards TCP only; RMCP+ is UDP. A gateway passes on both.
		return "", 0, &collect.Error{Class: collect.Unsupported, Detail: "use Redfish for a BMC behind a jump host", Err: ErrNoJumpHost}
	}
	addr, err := bmc.ParseAddress(t.Address)
	if err != nil {
		return "", 0, &collect.Error{Class: collect.NotConfigured, Detail: "BMC address", Err: err}
	}
	port := defaultPort
	if addr.Scheme == "" {
		// A port written after a bare address is for whichever protocol is used; the port
		// of a URL is an HTTPS port and means nothing to IPMI.
		port = addr.PortOr(defaultPort)
	}
	if t.Username == "" {
		return "", 0, collect.Errorf(collect.NotConfigured, "no BMC credential")
	}
	return addr.Host, port, nil
}

// Read reads a BMC. A failure is an *collect.Error.
func (r *Reader) Read(ctx context.Context, t collect.BMCTarget, scope collect.Scope) (*collect.Result, error) {
	host, port, err := where(t)
	if err != nil {
		return nil, err
	}
	// Operator is enough for everything read here (the LAN settings need it); an account
	// limited to User still reads all but those.
	c, suite, err := r.connect(ctx, t, host, port, types.PrivilegeLevelOperator, types.PrivilegeLevelUser)
	if err != nil {
		return nil, err
	}
	// Close on every path from here, with a context of its own: a session left open holds
	// one of the few the BMC has.
	defer func() {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), closeTimeout)
		defer cancel()
		if err := c.Close(cctx); err != nil {
			r.log.Warn("closing the IPMI session failed", "device", t.Name, "err", err)
		}
	}()
	s := &session{c: c, sdr: c, log: r.log, name: t.Name, marks: &r.marks, key: fmt.Sprint(t.DeviceID, " ", net.JoinHostPort(host, strconv.Itoa(port))), snap: &Snapshot{Suite: uint8(suite), Missing: map[string]string{}}}
	if err := s.read(ctx, scope); err != nil {
		return nil, err
	}
	if r.Record != nil {
		r.Record(s.snap)
	}
	return s.snap.Result(scope), nil
}

// connect opens a session, trying the cipher suites in order. A suite the BMC refuses moves
// on to the next one; a refused password stops at once, so one read never costs more than one
// failed login. levels are the privileges asked for, the next one when the account has not the
// one before.
func (r *Reader) connect(ctx context.Context, t collect.BMCTarget, host string, port int, levels ...types.PrivilegeLevel) (*client.Client, types.CipherSuiteID, error) {
	return r.connectOver(ctx, t, host, port, from(t), levels...)
}

// gate makes the library's connections from a gateway.
type gate struct{ dial collect.Dialer }

func (g gate) Dial(network, address string) (net.Conn, error) {
	return g.dial(context.Background(), network, address)
}

func (g gate) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return g.dial(ctx, network, address)
}

// from is where the connections to a BMC are made from: its gateway, or nil for here.
func from(t collect.BMCTarget) proxy.Dialer {
	if t.Gateway == nil {
		return nil
	}
	return gate{t.Gateway.Dial}
}

// connectOver is connect over connections that dialer makes, the library's own when it is nil.
func (r *Reader) connectOver(ctx context.Context, t collect.BMCTarget, host string, port int, dialer proxy.Dialer, levels ...types.PrivilegeLevel) (*client.Client, types.CipherSuiteID, error) {
	var refused []string
	for _, suite := range suitesFor(t) {
		for i, priv := range levels {
			c, err := client.NewClient(host, port, t.Username, t.Password)
			if err != nil {
				// Only a user name too long for IPMI fails here.
				return nil, 0, &collect.Error{Class: collect.NotConfigured, Detail: "BMC credential", Err: err}
			}
			c.WithCipherSuiteID(suite).WithMaxPrivilegeLevel(priv).WithTimeout(exchangeTimeout).WithRetry(retries)
			if dialer != nil {
				c.WithUDPProxy(dialer)
			}
			err = c.Connect(ctx)
			if err == nil {
				return c, suite, nil
			}
			// A failed connect may still hold a socket.
			cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), closeTimeout)
			_ = c.Close(cctx)
			cancel()
			var way *collect.Error
			if errors.As(err, &way) && (way.Class == collect.GatewayOffline || way.Class == collect.GatewayRefused) {
				// The BMC was never reached.
				return nil, 0, way
			}
			next, e := connectError(ctx, err, host, port)
			switch next {
			case nextPrivilege:
				if priv == types.PrivilegeLevelUser {
					return nil, 0, collect.Errorf(collect.AuthFailed, "the BMC refused the account at User privilege")
				}
				if i == len(levels)-1 {
					// The password was right; it is what the account may do.
					return nil, 0, collect.Errorf(collect.Permission, "the BMC does not give this account %s privilege", priv)
				}
				continue
			case nextSuite:
				refused = append(refused, fmt.Sprint(uint8(suite)))
				r.log.Debug("the BMC refused an IPMI cipher suite", "device", t.Name, "suite", uint8(suite), "err", err)
			default:
				return nil, 0, e
			}
			// On to the next suite.
			break
		}
	}
	detail := "the BMC refused IPMI cipher suites " + strings.Join(refused, ", ")
	if t.Protocol != "ipmi" {
		detail += "; suite 1, without encryption, is tried when the device is set to IPMI"
	}
	return nil, 0, collect.Errorf(collect.Unsupported, "%s", detail)
}

// What to do after a failed connect.
const (
	stop = iota
	nextSuite
	nextPrivilege
)

// connectError says what a failed connect means. go-ipmi joins the reasons of a failed
// connect into one message, so the reason is read from the words in it.
func connectError(ctx context.Context, err error, host string, port int) (int, *collect.Error) {
	msg := err.Error()
	// go-ipmi's message spans lines; the pages show one.
	err = errors.New(strings.Join(strings.Fields(msg), " "))
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(msg, w) {
				return true
			}
		}
		return false
	}
	where := fmt.Sprintf("%s UDP %d", host, port)
	switch {
	case ctx.Err() != nil:
		return stop, &collect.Error{Class: collect.Timeout, Detail: "IPMI read stopped", Err: ctx.Err()}
	case has("connection refused"):
		// The host said no one listens on the port.
		return stop, &collect.Error{Class: collect.Unreachable, Detail: "nothing listens on " + where, Err: err}
	case has("no such host", "server misbehaving"):
		return stop, &collect.Error{Class: collect.Unreachable, Detail: "the name does not resolve", Err: err}
	case has("Get Channel Authentication Capabilities failed"):
		// The very first request got no answer: no IPMI here, or a firewall.
		return stop, &collect.Error{Class: collect.Unreachable, Detail: "no IPMI answer from " + where, Err: err}
	case has("authentication code mismatch", "integrity check value does not match", "Unauthorized name", "Invalid integrity check value", "Invalid name length"):
		return stop, &collect.Error{Class: collect.AuthFailed, Detail: "the BMC refused the user name or password", Err: err}
	case has("Invalid role", "Unauthorized role", "SetSessionPrivilegeLevel"):
		return nextPrivilege, nil
	case has("Insufficient resources to create a session"):
		return stop, &collect.Error{Class: collect.Protocol, Detail: "the BMC has no free IPMI session", Err: err}
	case has("i/o timeout", "deadline exceeded", "timeout"):
		return stop, &collect.Error{Class: collect.Timeout, Detail: "the BMC stopped answering while signing in", Err: err}
	case has("Open Session failed", "No Cipher Suite match", "Invalid authentication algorithm", "Invalid integrity algorithm", "Invalid confidentiality algorithm"):
		// The BMC does not take this cipher suite.
		return nextSuite, nil
	}
	return stop, &collect.Error{Class: collect.Protocol, Detail: "signing in over IPMI failed", Err: err}
}

// sdrReader is what the sensor walk needs of the client; a test gives a repository of its own.
type sdrReader interface {
	GetSDRHeader(ctx context.Context, recordID uint16) (*types.SDRHeader, uint16, error)
	GetSensorsStream(ctx context.Context, filters ...client.SensorFilterOption) iter.Seq[*types.Result[types.Sensor]]
}

// session is one read over an open session.
type session struct {
	c *client.Client
	// sdr is c, or a test's repository.
	sdr  sdrReader
	log  *slog.Logger
	name string
	snap *Snapshot
	// marks are the reader's, and key is this BMC's in them.
	marks *logMarks
	key   string
}

// soft takes a failure to read one part: a stopped read or a silent BMC ends the read, any
// other failure (a command the BMC does not have) marks the part as not read.
func (s *session) soft(ctx context.Context, err error, what string, keys ...string) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return &collect.Error{Class: collect.Timeout, Detail: what + ": no answer in time", Err: ctx.Err()}
	}
	var ne net.Error
	if (errors.As(err, &ne) && ne.Timeout()) || strings.Contains(err.Error(), "timeout") {
		return &collect.Error{Class: collect.Timeout, Detail: what + ": the BMC stopped answering", Err: err}
	}
	s.snap.Partial = true
	for _, k := range keys {
		s.snap.Missing[k] = "error"
	}
	s.log.Info("part of a BMC could not be read", "device", s.name, "part", what, "err", err)
	return nil
}

// unsupported takes a command the BMC answers with "not supported": the facts it gives are
// not there on this BMC, which is not a failed read.
func (s *session) unsupported(ctx context.Context, err error, what string, keys ...string) error {
	var re *types.ResponseError
	if errors.As(err, &re) {
		for _, k := range keys {
			s.snap.Missing[k] = "unsupported"
		}
		s.log.Debug("the BMC does not have a command", "device", s.name, "part", what, "err", err)
		return nil
	}
	return s.soft(ctx, err, what, keys...)
}

// read asks the BMC for everything the scope covers.
func (s *session) read(ctx context.Context, scope collect.Scope) error {
	if scope == collect.Who {
		return s.who(ctx)
	}
	st, err := s.c.GetChassisStatus(ctx)
	if err := s.soft(ctx, err, "reading the chassis status", "bmc.power_state"); err != nil {
		return err
	}
	if st != nil {
		s.snap.Chassis = &Chassis{PowerOn: st.PowerIsOn, Fault: st.PowerFault || st.PowerControlFault || st.PowerOverload || st.InterLock}
	}
	if err := s.sensors(ctx); err != nil {
		return err
	}
	// The power draw from DCMI where the BMC has it; many do not.
	pr, err := s.c.GetDCMIPowerReading(ctx)
	if err == nil && pr.PowerMeasurementActive {
		w := float64(pr.CurrentPower)
		s.snap.DCMIWatts = &w
	} else if err != nil && ctx.Err() != nil {
		return &collect.Error{Class: collect.Timeout, Detail: "reading the power draw: no answer in time", Err: ctx.Err()}
	}
	if scope != collect.Full {
		return s.recent(ctx)
	}
	return s.inventory(ctx)
}

// logMark is what is remembered of a BMC's event log from one read to the next: how it was, and the last
// record of it that was read.
type logMark struct {
	entries       uint16
	added, erased time.Time
	last          uint16
}

// recent reads the entries that were added to the event log since the last read. Asking how the log is takes one
// question; only one that changed is read, from the last record on that is known.
func (s *session) recent(ctx context.Context) error {
	quietly := func(err error) error {
		if ctx.Err() != nil {
			return &collect.Error{Class: collect.Timeout, Detail: "reading the event log: no answer in time", Err: ctx.Err()}
		}
		// The state of the machine is what a short read is for: a log that cannot be read is said by the full one.
		return nil
	}
	info, err := s.c.GetSELInfo(ctx)
	if err != nil {
		return quietly(err)
	}
	was, known := s.marks.get(s.key)
	now := logMark{entries: info.Entries, added: info.RecentAdditionTime, erased: info.RecentEraseTime, last: was.last}
	if known && now == was {
		return nil
	}
	if !known || now.erased != was.erased || now.entries < was.entries {
		// Cleared since: the numbers of the records begin again.
		now.last = 0
	}
	if t, err := s.c.GetSELTime(ctx); err == nil {
		s.snap.Clock, s.snap.Read = &t.Time, time.Now()
	}
	list, err := s.walk(ctx, now.last)
	if err != nil && now.last != 0 {
		// A log that is full drops its oldest record for each new one, and the last one known may be gone.
		list, err = s.walk(ctx, 0)
	}
	if err != nil {
		return quietly(err)
	}
	if len(list) > 0 {
		now.last = list[len(list)-1].RecordID
	}
	s.snap.Recent = list
	s.marks.set(s.key, now)
	return nil
}

// walk reads the event log from a record on, or all of it from 0, at most maxSELWalk records.
func (s *session) walk(ctx context.Context, from uint16) ([]*types.SEL, error) {
	var list []*types.SEL
	seen := map[uint16]bool{}
	for item := range s.c.GetSELEntriesStream(ctx, from) {
		if item.Err != nil {
			if re, ok := types.IsResponseError(item.Err); ok && re.CompletionCode() == types.CodeRequestedDataNotPresent && len(list) == 0 && from == 0 {
				// An empty log answers "not present" to the first read.
				return nil, nil
			}
			return list, item.Err
		}
		if seen[item.Ok.RecordID] {
			// A next record id that points back; the walk would never end.
			break
		}
		seen[item.Ok.RecordID] = true
		list = append(list, item.Ok)
		if len(list) >= maxSELWalk {
			break
		}
	}
	return list, nil
}

// logMarks are the marks of all BMCs a reader has read, by device and address.
type logMarks struct {
	mu sync.Mutex
	at map[string]logMark
}

func (m *logMarks) get(bmc string) (logMark, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.at[bmc]
	return l, ok
}

func (m *logMarks) set(bmc string, l logMark) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.at == nil {
		m.at = map[string]logMark{}
	}
	m.at[bmc] = l
}

// sensors reads the sensors one by one from the SDR repository. One sensor that cannot be read
// stays without a reading; a record that cannot be parsed ends the walk there. The library
// follows each record's next id with nothing against ids that point back, so the sensor
// records are counted first, each id once, and the walk ends after that many.
func (s *session) sensors(ctx context.Context) error {
	limit, err := s.sensorRecords(ctx)
	if err != nil {
		return err
	}
	// No sensors: the walk would only go through the other records, maybe round and round.
	if limit == 0 {
		return nil
	}
	for item := range s.sdr.GetSensorsStream(ctx) {
		if item.Err != nil {
			if err := s.soft(ctx, item.Err, "reading the sensors"); err != nil {
				return err
			}
			break
		}
		s.snap.Sensors = append(s.snap.Sensors, item.Ok)
		// The last sensor of the repository: what follows is records seen already, or others.
		if len(s.snap.Sensors) >= limit {
			break
		}
	}
	return nil
}

// sensorRecords counts the sensor records of the SDR repository by their headers, a few bytes
// each, and stops at an id it has had. A BMC that does not read headers alone gets the upper
// bound, and its walk is ended by that or by the read's time.
func (s *session) sensorRecords(ctx context.Context) (int, error) {
	seen := map[uint16]bool{}
	n := 0
	for id := uint16(0); id != 0xffff; {
		if seen[id] {
			s.log.Info("the SDR repository points back to a record it had", "device", s.name, "record", id)
			return n, nil
		}
		if len(seen) >= maxSDRRecords {
			return n, nil
		}
		seen[id] = true
		h, next, err := s.sdr.GetSDRHeader(ctx, id)
		if err != nil {
			if ctx.Err() != nil {
				return 0, &collect.Error{Class: collect.Timeout, Detail: "reading the sensor records: no answer in time", Err: ctx.Err()}
			}
			s.log.Debug("the SDR headers could not be read alone", "device", s.name, "err", err)
			return maxSDRRecords, nil
		}
		if h.RecordType == types.SDRRecordTypeFullSensor || h.RecordType == types.SDRRecordTypeCompactSensor {
			n++
		}
		id = next
	}
	return n, nil
}

// inventory asks for what only a full read covers.
func (s *session) inventory(ctx context.Context) error {
	dev, err := s.c.GetDeviceID(ctx)
	if err := s.soft(ctx, err, "reading the device id", "bmc.firmware", "bmc.ipmi_version"); err != nil {
		return err
	}
	if dev != nil {
		s.snap.Device = &Device{
			Firmware:       fmt.Sprintf("%d.%02d", dev.MajorFirmwareRevision, dev.MinorFirmwareRevision),
			IPMIVersion:    fmt.Sprintf("%d.%d", dev.MajorIPMIVersion, dev.MinorIPMIVersion),
			ManufacturerID: dev.ManufacturerID,
			ProductID:      dev.ProductID,
		}
	}
	if err := s.who(ctx); err != nil {
		return err
	}
	return s.sel(ctx)
}

// who asks which machine the BMC is in: the GUID, the FRU and its network port.
func (s *session) who(ctx context.Context) error {
	guid, err := s.c.GetSystemGUID(ctx)
	if err := s.unsupported(ctx, err, "reading the system GUID", "bmc.system.uuid"); err != nil {
		return err
	}
	if guid != nil {
		g := guid.GUID
		s.snap.GUID = &g
	}
	fru, err := safely(func() (*types.FRU, error) { return s.c.GetFRU(ctx, 0, "") })
	if err := s.soft(ctx, err, "reading the FRU", "bmc.system.manufacturer", "bmc.system.model", "bmc.system.serial"); err != nil {
		return err
	}
	s.snap.FRU = fru
	return s.lan(ctx)
}

// safely calls one of go-ipmi's readers and turns a panic in it into that reader's error: an
// inventory area without its end mark, which firmware may leave out and the machine itself can
// write, ends in one.
func safely[T any](read func() (T, error)) (got T, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("the BMC's answer is not in a form that can be read (%v)", r)
		}
	}()
	return read()
}

// lan reads the BMC's own address and MAC from the first LAN channel.
func (s *session) lan(ctx context.Context) error {
	ch := uint8(0)
	for n := uint8(1); n <= 8; n++ {
		info, err := s.c.GetChannelInfo(ctx, n)
		if err != nil {
			if ctx.Err() != nil {
				return &collect.Error{Class: collect.Timeout, Detail: "reading the channels: no answer in time", Err: ctx.Err()}
			}
			// Channels that do not exist answer with an error; keep looking.
			continue
		}
		if info.ChannelMedium == types.ChannelMediumLAN {
			ch = n
			break
		}
	}
	if ch == 0 {
		s.snap.Missing["bmc.ip"], s.snap.Missing["bmc.mac"] = "unsupported", "unsupported"
		return nil
	}
	ip, mac, mask := &types.LanConfigParam_IP{}, &types.LanConfigParam_MAC{}, &types.LanConfigParam_SubnetMask{}
	for _, p := range []types.LanConfigParameter{ip, mac, mask} {
		if err := s.c.GetLanConfigParamFor(ctx, ch, p); err != nil {
			// Reading LAN settings needs Operator; an account at User gets here.
			return s.unsupported(ctx, err, "reading the LAN settings", "bmc.ip", "bmc.mac")
		}
	}
	s.snap.LAN = &LAN{IP: ip.IP.String(), Mask: mask.SubnetMask.String(), MAC: mac.MAC.String()}
	return nil
}

// sel reads the whole event log. It can only be read from the oldest end; the result keeps the newest entries.
func (s *session) sel(ctx context.Context) error {
	if t, err := s.c.GetSELTime(ctx); err == nil {
		s.snap.Clock, s.snap.Read = &t.Time, time.Now()
	}
	list, err := s.walk(ctx, 0)
	if err := s.soft(ctx, err, "reading the event log"); err != nil {
		return err
	}
	s.snap.SEL = list
	if err != nil && len(list) == 0 {
		// Nothing read at all: the log is not known, not empty.
		s.snap.Missing["bmc.sel"] = "error"
		return nil
	}
	s.snap.SELRead = true
	return nil
}
