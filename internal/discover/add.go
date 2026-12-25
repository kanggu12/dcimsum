package discover

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Naming is how the machines that are given no name of their own are named.
type Naming struct {
	From   string `json:"from,omitempty" enum:"hostname,number" default:"hostname" doc:"hostname: the first part of the hostname it was found with, else of its name in DNS, else its address. number: the prefix and a number, in the order of the items."`
	Prefix string `json:"prefix,omitempty" maxLength:"90" doc:"What stands before the number."`
	Start  *int64 `json:"start" required:"false" minimum:"0" maximum:"1000000" doc:"The first number; null for the one after the highest there is with this prefix. A number whose name is in use is passed over."`
	Digits int64  `json:"digits,omitempty" minimum:"1" maximum:"8" default:"2" doc:"Filled up with zeros to this many digits."`
}

// AddItem is a machine to record, by the finds of its two sides.
type AddItem struct {
	SSH  int64  `json:"ssh,omitempty" minimum:"0" doc:"The id of the find of its operating system; 0 for none."`
	BMC  int64  `json:"bmc,omitempty" minimum:"0" doc:"The id of the find of its BMC; 0 for none."`
	Name string `json:"name,omitempty" maxLength:"100" doc:"What to call it; empty to name it by naming."`
}

// AddRequest records machines a scan found as devices.
type AddRequest struct {
	Items  []AddItem  `json:"items" minItems:"1" maxItems:"4096" nullable:"false"`
	Naming Naming     `json:"naming" required:"false"`
	Kind   string     `json:"kind,omitempty" enum:"server,switch,storage,pdu,patch_panel,ups,cooling,sensor,other" default:"server"`
	RoleID *int64     `json:"role_id" required:"false" minimum:"1"`
	Status string     `json:"status,omitempty" enum:"active,planned,staged,offline,decommissioning,failed" default:"active"`
	Tags   model.Tags `json:"tags,omitempty" nullable:"false" maxItems:"50"`
	// RulesOnly leaves the credentials to the rules.
	RulesOnly bool `json:"rules_only" required:"false" doc:"Give no device a credential of its own. Without it, and when an admin asks, each keeps the one that the scan signed in to it with, unless a rule gives it the same."`
	Collect   bool `json:"collect" required:"false" doc:"Collect from the new devices at once. Those whose address an admin has yet to confirm are left out."`
	DryRun    bool `json:"dry_run" required:"false" doc:"Change nothing, and say what would become of each."`
}

// Codes of what keeps a machine from being recorded.
const (
	ProblemNameTaken    = "name_taken"
	ProblemNameTwice    = "name_twice"
	ProblemAddressTaken = "address_taken"
	ProblemRecorded     = "recorded"
	ProblemPending      = "pending"
	ProblemGone         = "gone"
	ProblemFailed       = "failed"
)

// AddProblem is one thing that keeps a machine from being recorded.
type AddProblem struct {
	Code    string     `json:"code" enum:"name_taken,name_twice,address_taken,recorded,pending,gone,failed" doc:"name_twice: two of the items would have the name. recorded: a device is this machine already. pending: the scan is still to sign in to it, or to what may be its other side. gone: the last scan did not find it. failed: the detail says why."`
	Field   string     `json:"field" enum:",name,host_ip,bmc_address"`
	Message string     `json:"message"`
	Device  *store.Ref `json:"device,omitempty" doc:"The device in the way."`
}

// AddCredential is what a new device would be signed in to with.
type AddCredential struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	From string `json:"from" enum:"rule,scan" doc:"rule: a credential rule matches the device. scan: it keeps the one that the scan signed in to it with, which no rule gives it."`
}

// AddRow is an item with what becomes of it.
type AddRow struct {
	AddItem
	Problems []AddProblem `json:"problems" nullable:"false" doc:"What keeps it from being recorded; none when it can be, or was."`
	DeviceID *int64       `json:"device_id" required:"false" doc:"The device that was made."`
	// What it said it is, and what is known of that.
	Manufacturer string   `json:"manufacturer,omitempty" doc:"The maker it is recorded with, when the scan learned it."`
	Model        string   `json:"model,omitempty"`
	HeightU      *int64   `json:"height_u" doc:"The units it is recorded with, when its model's height is known; null for one, as nobody knows."`
	WeightKG     *float64 `json:"weight_kg" doc:"What it is recorded to weigh, when that is known of its model."`
	// The credentials are null for a side it does not have, and for one nothing gives any.
	SSHCredential *AddCredential `json:"ssh_credential" required:"false"`
	BMCCredential *AddCredential `json:"bmc_credential" required:"false"`

	// in is the device to make; the finds are what it was made from.
	in       model.DeviceInput
	ssh, bmc *model.ScanFind
	scan     *model.Scan
}

// Device is the device the row makes.
func (r *AddRow) Device() *model.DeviceInput { return &r.in }

// bad adds a problem.
func (r *AddRow) bad(code, field, message string, d *store.Ref) {
	r.Problems = append(r.Problems, AddProblem{Code: code, Field: field, Message: message, Device: d})
}

// Fail notes that the device was refused when it was made, with what the person is told. A name
// or an address that was taken in the meantime has its own code, as it would have had before.
func (r *AddRow) Fail(message string, err error) {
	code, field := ProblemFailed, ""
	var by *store.Ref
	var fe *store.FieldError
	if errors.As(err, &fe) {
		if len(fe.Blockers) > 0 {
			by = &fe.Blockers[0]
		}
		switch fe.Field {
		case "name":
			field = fe.Field
			if fe.Code == "taken" {
				code = ProblemNameTaken
			}
		case "host_ip", "bmc_address":
			field = fe.Field
			if fe.Code == "taken" {
				code = ProblemAddressTaken
			}
		}
	}
	r.bad(code, field, message, by)
}

// Prepare works out the devices of a request and what is in the way of each. own says whether
// the caller may give a device a credential of its own.
func Prepare(ctx context.Context, s *store.Store, q store.Querier, req *AddRequest, own bool) ([]AddRow, error) {
	rep, err := Read(ctx, s, q)
	if err != nil {
		return nil, err
	}
	finds := map[int64]*model.ScanFind{}
	machines := map[int64]*Machine{}
	for i := range rep.Machines {
		m := &rep.Machines[i]
		for _, f := range []*model.ScanFind{m.SSH, m.BMC} {
			if f != nil {
				finds[f.ID], machines[f.ID] = f, m
			}
		}
	}
	known, err := s.ListKnown(ctx, q)
	if err != nil {
		return nil, err
	}
	rules, err := s.ListCredentialRules(ctx, q)
	if err != nil {
		return nil, err
	}
	names := map[string]*store.Known{}
	for i := range known {
		names[strings.ToLower(known[i].Name)] = &known[i]
	}
	// What is known of the models of the machines that said theirs.
	book, err := s.ModelBook(ctx, q)
	if err != nil {
		return nil, err
	}
	next := numbers(req.Naming, names)
	rows := make([]AddRow, len(req.Items))
	for i, it := range req.Items {
		r := &rows[i]
		r.AddItem, r.Problems, r.scan = it, []AddProblem{}, rep.Scan
		r.ssh, r.bmc = finds[it.SSH], finds[it.BMC]
		if (r.ssh == nil && r.bmc == nil) || (it.SSH != 0 && (r.ssh == nil || r.ssh.Side != model.SideSSH)) || (it.BMC != 0 && (r.bmc == nil || r.bmc.Side != model.SideBMC)) {
			r.ssh, r.bmc = nil, nil
			r.bad(ProblemGone, "", "the last scan has no such find; look again", nil)
			continue
		}
		for _, id := range []int64{it.SSH, it.BMC} {
			switch m := machines[id]; {
			case m == nil || len(r.Problems) > 0:
			case m.Device != nil:
				r.bad(ProblemRecorded, "", "this machine is "+m.Device.Name+" already", m.Device)
			case m.Pending:
				r.bad(ProblemPending, "", "the scan is not done with this machine; add it when it is over, or stop it", nil)
			}
		}
		r.fill(req, machines, next, book)
		r.addresses(known)
		r.credentials(rules, rep.Scan, own && !req.RulesOnly)
	}
	// Names last: they are compared with each other.
	count := map[string]int{}
	for i := range rows {
		count[strings.ToLower(rows[i].Name)]++
	}
	for i := range rows {
		r := &rows[i]
		if r.ssh == nil && r.bmc == nil {
			continue
		}
		key := strings.ToLower(r.Name)
		if k := names[key]; k != nil {
			d := refOf(k)
			// Said once: a machine that is recorded is the device of that name as a rule.
			if !slices.ContainsFunc(r.Problems, func(p AddProblem) bool { return p.Code == ProblemRecorded }) {
				r.bad(ProblemNameTaken, "name", "another device is called "+r.Name, &d)
			}
		} else if count[key] > 1 {
			r.bad(ProblemNameTwice, "name", strconv.Itoa(count[key])+" of these would be called "+r.Name, nil)
		}
	}
	return rows, nil
}

// numbers gives the names of a numbering, one after the other, passing over those in use.
func numbers(n Naming, names map[string]*store.Known) func() string {
	prefix := strings.TrimSpace(n.Prefix)
	at := int64(1)
	if n.Start != nil {
		at = *n.Start
	} else {
		for name := range names {
			rest, ok := strings.CutPrefix(name, strings.ToLower(prefix))
			// Only plain numbers of a size someone counted to: a date in a name is none.
			if v, err := strconv.ParseInt(rest, 10, 64); ok && err == nil && rest[0] != '+' && rest[0] != '-' && len(rest) <= 6 && v >= at {
				at = v + 1
			}
		}
	}
	digits := int(n.Digits)
	if digits == 0 {
		digits = 2
	}
	return func() string {
		for {
			name := fmt.Sprintf("%s%0*d", prefix, digits, at)
			at++
			if names[strings.ToLower(name)] == nil {
				return name
			}
		}
	}
}

// fill makes the device of a row.
func (r *AddRow) fill(req *AddRequest, machines map[int64]*Machine, next func() string, book *store.ModelBook) {
	// Both sides together, also when the request joined two that the scan could not.
	m := Machine{SSH: r.ssh, BMC: r.bmc}
	m.describe()
	for _, f := range []*model.ScanFind{r.ssh, r.bmc} {
		if f != nil && m.Name == m.address() && machines[f.ID] != nil {
			m.Name = machines[f.ID].Name
		}
	}
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" {
		if req.Naming.From == "number" {
			r.Name = next()
		} else {
			r.Name = m.Name
		}
	}
	// A name that came over the network is cut to what a name may be.
	for utf8.RuneCountInString(r.Name) > 100 {
		_, n := utf8.DecodeLastRuneInString(r.Name)
		r.Name = r.Name[:len(r.Name)-n]
	}
	r.in = model.DeviceInput{
		Name: r.Name, Kind: cmpOr(req.Kind, "server"), RoleID: req.RoleID, Status: cmpOr(req.Status, "active"), Tags: req.Tags,
		HeightU: 1, Face: "front", FullDepth: true, Bays: 1, Bay: 1, PDUPhases: 1,
		SSHPort: 22, BMCProtocol: "auto", BMCTLS: "pin", StandSide: "auto", CollectEnabled: true,
		// What it was when it was recorded: a machine put in its place later shows as another.
		RecordedSerial: m.Serial,
	}
	if m.Hostname != "" && !strings.EqualFold(shortName(m.Hostname), r.Name) {
		// Without it the name is taken for the hostname, and would differ from what is seen.
		r.in.RecordedHostname = m.Hostname
	}
	// The model it said it is, by the names it goes by here, with what is known of it: its height, its weight.
	if m.Model != "" {
		f := book.Facts(m.Manufacturer, m.Model)
		r.in.RecordedManufacturer, r.in.RecordedModel = book.Names(m.Manufacturer, m.Model)
		store.FillFrom(&r.in, f, func(field string) bool { return field == "kind" })
		r.Manufacturer, r.Model, r.HeightU, r.WeightKG = r.in.RecordedManufacturer, r.in.RecordedModel, f.HeightU, f.WeightKG
	}
	if r.ssh != nil {
		r.in.HostIP, r.in.SSHPort, r.in.AccessPathID = &r.ssh.Address, r.ssh.Port, r.scan.AccessPathID
	}
	if r.bmc != nil {
		at := bmcRecord(r.bmc)
		r.in.BMCAddress, r.in.BMCAccessPathID = &at, r.scan.AccessPathID
	}
}

func cmpOr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// addresses says which addresses of a row are another device's on record.
func (r *AddRow) addresses(known []store.Known) {
	if len(r.Problems) > 0 {
		return
	}
	for i := range known {
		k := &known[i]
		d := refOf(k)
		if r.ssh != nil && k.HostIP != nil && plain(*k.HostIP) == r.ssh.Address && samePath(k.AccessPathID, r.scan.AccessPathID) {
			r.bad(ProblemAddressTaken, "host_ip", r.ssh.Address+" is the address of "+k.Name, &d)
		}
		if r.bmc != nil && k.BMCAddress != nil && bmcHost(*k.BMCAddress) == r.bmc.Address && samePath(k.BMCAccessPathID, r.scan.AccessPathID) {
			r.bad(ProblemAddressTaken, "bmc_address", r.bmc.Address+" is the BMC address of "+k.Name, &d)
		}
	}
}

// credentials works out what the device would be signed in to with: the credential the scan got in with, when the device
// may have one of its own, else what a rule gives it. A rule for every device gave the machines of another site the
// password of this one, which they had never taken.
func (r *AddRow) credentials(rules []model.CredentialRule, scan *model.Scan, own bool) {
	d := &model.Device{DeviceInput: r.in}
	give := func(purpose string, f *model.ScanFind, used *int64, name string) *AddCredential {
		if f == nil {
			return nil
		}
		// In the order of their priority.
		var given *AddCredential
		for _, rule := range rules {
			if rule.Purpose == purpose && store.RuleMatches(rule.CredentialRuleInput, d) {
				given = &AddCredential{ID: rule.CredentialID, Name: rule.CredentialName, From: "rule"}
				break
			}
		}
		if own && f.SignIn == model.SignInOK && used != nil && (given == nil || given.ID != *used) {
			return &AddCredential{ID: *used, Name: name, From: "scan"}
		}
		return given
	}
	r.SSHCredential = give("ssh", r.ssh, scan.SSHCredentialID, scan.SSHCredentialName)
	r.BMCCredential = give("bmc", r.bmc, scan.BMCCredentialID, scan.BMCCredentialName)
}

// Add makes the device of a row: the device, the keys it showed when it was found, and the
// credentials that are its own.
func (r *AddRow) Add(ctx context.Context, s *store.Store, tx *sql.Tx) (int64, error) {
	id, err := s.CreateDevice(ctx, tx, &r.in, false)
	if err != nil {
		return 0, err
	}
	for _, f := range []*model.ScanFind{r.ssh, r.bmc} {
		if err := trust(ctx, s, tx, r.scan, f, false); err != nil {
			return 0, err
		}
	}
	for purpose, c := range map[string]*AddCredential{"ssh": r.SSHCredential, "bmc": r.BMCCredential} {
		if c != nil && c.From == "scan" {
			if err := s.SetDeviceCredential(ctx, tx, id, purpose, c.ID); err != nil {
				return 0, err
			}
		}
	}
	return id, nil
}

// trust keeps the key a find showed as the one to expect at its address, so that collection
// talks to the machine the person saw on the page. A key that is trusted there already stays,
// but for a machine that moved in with a key of its own.
func trust(ctx context.Context, s *store.Store, tx *sql.Tx, scan *model.Scan, f *model.ScanFind, moved bool) error {
	if f == nil || f.Fingerprint == "" {
		return nil
	}
	if moved {
		if err := s.ForgetKeysAt(ctx, tx, scan.Via, f.Address, f.Port, f.Side == model.SideBMC); err != nil {
			return err
		}
	}
	if f.Side == model.SideBMC {
		return s.TrustTLSPin(ctx, tx, scan.Via, f.Address, f.Port, f.Fingerprint, f.Subject)
	}
	keys, err := s.HostKeysFor(ctx, tx, scan.Via, f.Address, f.Port)
	if err != nil || len(keys) > 0 {
		return err
	}
	return s.TrustHostKey(ctx, tx, scan.Via, f.Address, f.Port, f.KeyType, f.Fingerprint, f.PublicKey)
}

// Moves are the devices of a report whose record has other addresses, by id. Machines found
// twice as one device cannot both be it, and such a device is left out.
func (r *Report) Moves() map[int64]*Machine {
	out, seen := map[int64]*Machine{}, map[int64]int{}
	for i := range r.Machines {
		m := &r.Machines[i]
		if m.Device == nil {
			continue
		}
		seen[m.Device.ID]++
		if m.State == StateMoved {
			out[m.Device.ID] = m
		}
	}
	for id, n := range seen {
		if n > 1 {
			delete(out, id)
		}
	}
	return out
}

// Free takes the addresses a machine is about to change off its device's record. It is for the
// write that then moves the machines.
func (r *Report) Free(ctx context.Context, s *store.Store, tx *sql.Tx, m *Machine) error {
	var host, bmc bool
	for _, c := range m.Changes {
		host, bmc = host || c.Field == "host_ip", bmc || c.Field == "bmc_address"
	}
	return s.FreeAddresses(ctx, tx, m.Device.ID, host, bmc)
}

// Move writes a machine's new addresses into its device. confirmed is for an admin's change,
// which also takes the keys along: the machine was told by them, or by what it said after it
// was signed in to.
func (r *Report) Move(ctx context.Context, s *store.Store, tx *sql.Tx, m *Machine, confirmed bool) (*model.Device, error) {
	d, err := s.GetDevice(ctx, tx, m.Device.ID)
	if err != nil {
		return nil, err
	}
	in := d.DeviceInput
	for _, c := range m.Changes {
		f := m.SSH
		if c.Field == "host_ip" {
			to := c.To
			in.HostIP, in.SSHPort, in.AccessPathID = &to, f.Port, r.Scan.AccessPathID
		} else {
			f = m.BMC
			to := c.To
			in.BMCAddress, in.BMCAccessPathID = &to, r.Scan.AccessPathID
			if in.BMCProtocol == "none" {
				in.BMCProtocol = "auto"
			}
		}
		if err := trust(ctx, s, tx, r.Scan, f, confirmed); err != nil {
			return nil, err
		}
	}
	if err := s.UpdateDevice(ctx, tx, d.ID, d.Version, &in, false); err != nil {
		return nil, err
	}
	return s.GetDevice(ctx, tx, d.ID)
}
