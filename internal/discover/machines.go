package discover

import (
	"cmp"
	"context"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// States of a machine a scan found.
const (
	// StateNew: no recorded device is it.
	StateNew = "new"
	// StateRecorded: a device is it, and has the addresses it was found at.
	StateRecorded = "recorded"
	// StateMoved: a device is it, and has other addresses than those it was found at, or lacks one.
	StateMoved = "moved"
)

// How a machine was told to be a recorded device.
const (
	ByAddress = "address"
	ByUUID    = "uuid"
	BySerial  = "serial"
	ByMAC     = "mac"
	// ByKey: its host key or certificate is the one trusted at the device's address.
	ByKey = "key"
)

// Change is an address of a device's record that the scan found to be another.
type Change struct {
	Field string `json:"field" enum:"host_ip,bmc_address"`
	From  string `json:"from" doc:"What is recorded; empty for nothing."`
	To    string `json:"to" doc:"Where the machine answered."`
	// InUse is the device To is recorded for now.
	InUse *store.Ref `json:"in_use,omitempty" doc:"Another device that has this address on record. Both change together, or that one first."`
}

// Machine is one machine as a scan found it: its operating system, its BMC or both.
type Machine struct {
	SSH *model.ScanFind `json:"ssh" required:"false" doc:"Its operating system; null when only its BMC was found."`
	BMC *model.ScanFind `json:"bmc" required:"false" doc:"Its BMC; null when only its operating system was found."`
	// Also are other addresses its operating system answered at.
	Also []string `json:"also" nullable:"false" doc:"Other addresses its operating system answered at."`
	// The words for it, put together from both sides.
	Name         string `json:"name" doc:"What it would be called by its own hostname, its name in DNS or, with neither, its address."`
	Hostname     string `json:"hostname"`
	Manufacturer string `json:"manufacturer"`
	Model        string `json:"model"`
	Serial       string `json:"serial"`

	State   string     `json:"state" enum:"new,recorded,moved" doc:"new: no device is it. recorded: a device is it. moved: a device is it, and its record has other addresses."`
	Device  *store.Ref `json:"device" required:"false" doc:"The device it is."`
	By      string     `json:"by" enum:",address,uuid,serial,mac,key" doc:"How that was told."`
	Changes []Change   `json:"changes" nullable:"false" doc:"What the device's record would have to change."`
	// Trusted is set when the machine says it is the device and shows another key: who it is was
	// then told by words anyone can say.
	Trusted string `json:"trusted,omitempty" doc:"The fingerprint of the host key or certificate that is trusted at the device's recorded address, when this machine showed another one: a new installation, or another machine that says it is this one. POST /scan/addresses then needs other_keys."`
	// Pending is set while the scan may still say who it is: one that is taken for a machine of its own now can turn out
	// to be the BMC of another.
	Pending bool `json:"pending" doc:"The scan is still to sign in to it, or to what may be the other side of it. A new machine is recorded once that is over, or the scan was stopped."`
	// Twins are devices with its serial number that are found elsewhere, so it is none of them.
	Twins []store.Ref `json:"twins" nullable:"false" doc:"Recorded devices with the same serial number, which were found at their own addresses."`
}

// Report is a scan with what it found.
type Report struct {
	Scan     *model.Scan `json:"scan" required:"false" doc:"The last scan; null when there was none, or it is older than the records of runs are kept."`
	Machines []Machine   `json:"machines" nullable:"false"`
	// Waiting is how many are still to be signed in to.
	Waiting int `json:"waiting" doc:"How many machines are still to be signed in to."`
}

// Read reads the last scan and works out which machines it found.
func Read(ctx context.Context, s *store.Store, q store.Querier) (*Report, error) {
	out := &Report{Machines: []Machine{}}
	var err error
	if out.Scan, err = s.LastScan(ctx, q); err != nil || out.Scan == nil {
		return out, err
	}
	finds, err := s.ListFinds(ctx, q, out.Scan.ID)
	if err != nil {
		return nil, err
	}
	known, err := s.ListKnown(ctx, q)
	if err != nil {
		return nil, err
	}
	keys, err := s.TrustedKeys(ctx, q, false)
	if err != nil {
		return nil, err
	}
	certs, err := s.TrustedKeys(ctx, q, true)
	if err != nil {
		return nil, err
	}
	for i := range finds {
		if finds[i].SignIn == model.SignInWaiting && (out.Scan.State == "running" || out.Scan.State == "queued") {
			out.Waiting++
		}
	}
	out.Machines = sortOut(out.Scan, finds, known, keys, certs)
	pend(out.Scan, finds, out.Machines)
	return out, nil
}

// pend marks the machines that a scan with a credential is not done with. It signs in once it looked everywhere, and
// before that no operating system is known to be that of a BMC: the two are told by their serial number.
func pend(scan *model.Scan, finds []model.ScanFind, machines []Machine) {
	if scan.State != "running" && scan.State != "queued" {
		return
	}
	signs := map[string]bool{model.SideSSH: scan.SSH && scan.SSHCredentialID != nil, model.SideBMC: scan.BMC && scan.BMCCredentialID != nil}
	if !signs[model.SideSSH] && !signs[model.SideBMC] {
		return
	}
	looking := scan.Done < scan.Addresses
	// left is whether anything of a side is still to be signed in to.
	left := map[string]bool{}
	untold := func(f *model.ScanFind) bool {
		return f != nil && signs[f.Side] && (f.SignIn == model.SignInNone || f.SignIn == model.SignInWaiting)
	}
	for i := range finds {
		if f := &finds[i]; untold(f) {
			left[f.Side] = true
		}
	}
	for i := range machines {
		m := &machines[i]
		m.Pending = looking || untold(m.SSH) || untold(m.BMC) || m.SSH == nil && left[model.SideSSH] || m.BMC == nil && left[model.SideBMC]
	}
}

// side is one side of a machine: the finds of its operating system, or the one of its BMC.
type side struct {
	finds []*model.ScanFind
	// byAddress is the device recorded at its address, byIdentity the one it says it is.
	byAddress, byIdentity *store.Known
	how                   string
	twins                 []store.Ref
	// trusted is the key expected of byIdentity, when none of the finds showed it.
	trusted string
}

func (s *side) first() *model.ScanFind { return s.finds[0] }

// device is the recorded device the side is.
func (s *side) device() *store.Known {
	if s.byIdentity != nil {
		return s.byIdentity
	}
	return s.byAddress
}

// sortOut makes machines of finds: which answers are one machine, and which device each is.
func sortOut(scan *model.Scan, finds []model.ScanFind, known []store.Known, keys, certs []store.TrustedKey) []Machine {
	b := book{scan: scan, hosts: map[string]*store.Known{}, bmcs: map[string]*store.Known{}, uuids: index{}, serials: index{}, macs: index{}, seen: index{}}
	b.read(known)
	slices.SortFunc(finds, func(x, y model.ScanFind) int { return cmpAddress(x.Address, y.Address) })

	// The addresses of one operating system come together first.
	var oses, bmcs []*side
	for i := range finds {
		f := &finds[i]
		if f.Side == model.SideBMC {
			bmcs = append(bmcs, &side{finds: []*model.ScanFind{f}})
			continue
		}
		at := slices.IndexFunc(oses, func(s *side) bool { return sameSystem(s.first(), f) })
		if at < 0 {
			oses = append(oses, &side{finds: []*model.ScanFind{f}})
			continue
		}
		oses[at].finds = append(oses[at].finds, f)
	}
	b.recognize(oses, b.hosts, keys)
	b.recognize(bmcs, b.bmcs, certs)

	// Then each operating system with its BMC. Two that are recorded as two devices stay two.
	var out []Machine
	for _, p := range pairs(oses, bmcs) {
		o, m := p[0], p[1]
		if o != nil && m != nil && o.device() != nil && m.device() != nil && o.device() != m.device() {
			out = append(out, b.machine(o, nil), b.machine(nil, m))
			continue
		}
		out = append(out, b.machine(o, m))
	}
	slices.SortStableFunc(out, func(x, y Machine) int { return cmpAddress(x.address(), y.address()) })
	return out
}

// address is where a machine stands in the list.
func (m *Machine) address() string {
	if m.SSH != nil {
		return m.SSH.Address
	}
	return m.BMC.Address
}

// cmpAddress orders addresses as numbers: .9 before .10.
func cmpAddress(x, y string) int {
	a, aerr := netip.ParseAddr(x)
	b, berr := netip.ParseAddr(y)
	if aerr != nil || berr != nil {
		return cmp.Compare(x, y)
	}
	return a.Compare(b)
}

// index is devices by a word about them. A word of two devices tells neither from the other.
type index map[string][]*store.Known

func (x index) add(word string, k *store.Known) {
	if word != "" && !slices.Contains(x[word], k) {
		x[word] = append(x[word], k)
	}
}

// one is the only device with a word.
func (x index) one(word string) *store.Known {
	if l := x[word]; word != "" && len(l) == 1 {
		return l[0]
	}
	return nil
}

// book is what is recorded, by everything a find can be told by.
type book struct {
	scan                       *model.Scan
	hosts                      map[string]*store.Known
	bmcs                       map[string]*store.Known
	uuids, serials, macs, seen index
}

// read fills the book.
func (b *book) read(known []store.Known) {
	for i := range known {
		k := &known[i]
		if k.HostIP != nil && samePath(k.AccessPathID, b.scan.AccessPathID) {
			b.hosts[plain(*k.HostIP)] = k
		}
		if k.BMCAddress != nil && samePath(k.BMCAccessPathID, b.scan.AccessPathID) {
			b.bmcs[bmcHost(*k.BMCAddress)] = k
		}
		for _, u := range k.UUIDs {
			b.uuids.add(strings.ToLower(u), k)
		}
		for _, s := range append(slices.Clone(k.Serials), k.RecordedSerial) {
			b.serials.add(serialWord(s), k)
		}
		for _, m := range k.MACs {
			if burnedIn(m) {
				b.macs.add(strings.ToLower(m), k)
			}
		}
		for _, a := range k.Addresses {
			b.seen.add(plain(a), k)
		}
	}
}

// serialWord is a serial number as two are compared: some firmware writes it in small letters.
func serialWord(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

// burnedIn tells a network card's own MAC address from one that software made up, which other
// machines may have as well: Docker's bridges, the USB network between a machine and its BMC.
func burnedIn(mac string) bool {
	hw, err := net.ParseMAC(mac)
	return err == nil && len(hw) == 6 && hw[0]&0x03 == 0
}

// sameUUID compares two UUIDs. Some BMCs write the first three parts with their bytes turned
// around, as SMBIOS stores them.
func sameUUID(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	return a != "" && (a == b || turned(a) == b)
}

// turned is a UUID with the bytes of its first three parts the other way round.
func turned(u string) string {
	parts := strings.Split(u, "-")
	if len(parts) != 5 {
		return u
	}
	for i := range 3 {
		var t strings.Builder
		for j := len(parts[i]) - 2; j >= 0; j -= 2 {
			t.WriteString(parts[i][j : j+2])
		}
		parts[i] = t.String()
	}
	return strings.Join(parts, "-")
}

// sameSystem tells whether two SSH servers are one operating system with two addresses. A host
// key does not: machines made from one image often share it.
func sameSystem(a, b *model.ScanFind) bool {
	if a.Hostname == "" || a.Hostname != b.Hostname {
		return false
	}
	if a.UUID != "" && b.UUID != "" {
		return sameUUID(a.UUID, b.UUID)
	}
	for _, m := range a.MACs {
		if burnedIn(m) && slices.Contains([]string(b.MACs), m) {
			return true
		}
	}
	return false
}

// recognize finds the device of every side. records are the devices by the address this side is
// recorded at, and trusted the host keys or certificates.
func (b *book) recognize(sides []*side, records map[string]*store.Known, trusted []store.TrustedKey) {
	// Who showed each key in this scan, and whose address it is trusted at.
	shown := map[string]int{}
	for _, s := range sides {
		seen := map[string]bool{}
		for _, f := range s.finds {
			if f.Fingerprint != "" && !seen[f.Fingerprint] {
				seen[f.Fingerprint] = true
				shown[f.Fingerprint]++
			}
		}
	}
	owners := index{}
	expected := map[*store.Known][]string{}
	for _, k := range trusted {
		if k.Via == b.scan.Via {
			if d := records[plain(k.Address)]; d != nil {
				owners.add(k.Fingerprint, d)
				expected[d] = append(expected[d], k.Fingerprint)
			}
		}
	}
	// A device whose own address answered as itself is where it is recorded to be.
	home := map[*store.Known]bool{}
	for _, s := range sides {
		for _, f := range s.finds {
			// A BMC may be recorded by its name.
			for _, at := range []string{f.Address, strings.ToLower(f.Name)} {
				if d := records[at]; d != nil && at != "" && s.byAddress == nil {
					s.byAddress = d
				}
			}
		}
		s.byIdentity, s.how = b.identify(s, owners, shown)
		if s.byAddress != nil && (s.byIdentity == nil || s.byIdentity == s.byAddress) {
			home[s.byAddress] = true
		}
	}
	for _, s := range sides {
		if s.byIdentity != nil && s.byIdentity != s.byAddress && home[s.byIdentity] {
			// The device it seems to be was found where it is recorded. Firmware that is full of
			// the same serial number, or a key copied with an image: it is another machine.
			s.twins = append(s.twins, refOf(s.byIdentity))
			s.byIdentity, s.how = nil, ""
		}
		if s.byAddress != nil && (s.byIdentity == nil || s.byIdentity == s.byAddress) {
			s.how = ByAddress
		} else if keys := expected[s.byIdentity]; len(keys) > 0 &&
			!slices.ContainsFunc(s.finds, func(f *model.ScanFind) bool { return slices.Contains(keys, f.Fingerprint) }) {
			s.trusted = keys[0]
		}
	}
}

// identify is the recorded device a side says it is, by the surest of what is known of it.
func (b *book) identify(s *side, owners index, shown map[string]int) (*store.Known, string) {
	for _, f := range s.finds {
		for _, u := range []string{strings.ToLower(f.UUID), turned(strings.ToLower(f.UUID))} {
			if d := b.uuids.one(u); d != nil {
				return d, ByUUID
			}
		}
	}
	for _, f := range s.finds {
		if d := b.serials.one(serialWord(f.Serial)); d != nil {
			return d, BySerial
		}
	}
	for _, f := range s.finds {
		for _, m := range f.MACs {
			if burnedIn(m) {
				if d := b.macs.one(m); d != nil {
					return d, ByMAC
				}
			}
		}
	}
	for _, f := range s.finds {
		if shown[f.Fingerprint] == 1 {
			if d := owners.one(f.Fingerprint); d != nil {
				return d, ByKey
			}
		}
	}
	return nil, ""
}

// pairs puts each operating system with its BMC: by the UUID, else by the serial number, and
// only where one of each has it.
func pairs(oses, bmcs []*side) [][2]*side {
	of := map[*side]*side{}
	taken := map[*side]bool{}
	for _, same := range []func(a, b *model.ScanFind) bool{
		func(a, b *model.ScanFind) bool { return sameUUID(a.UUID, b.UUID) },
		func(a, b *model.ScanFind) bool { return a.Serial != "" && serialWord(a.Serial) == serialWord(b.Serial) },
	} {
		match := func(s *side, list []*side) []*side {
			var out []*side
			for _, o := range list {
				if same(s.first(), o.first()) {
					out = append(out, o)
				}
			}
			return out
		}
		for _, o := range oses {
			if of[o] != nil {
				continue
			}
			if m := match(o, bmcs); len(m) == 1 && !taken[m[0]] && len(match(m[0], oses)) == 1 {
				of[o], taken[m[0]] = m[0], true
			}
		}
	}
	// Two sides that are one recorded device are one machine, whatever they say themselves.
	for _, o := range oses {
		if of[o] != nil || o.device() == nil {
			continue
		}
		for _, m := range bmcs {
			if !taken[m] && m.device() == o.device() {
				of[o], taken[m] = m, true
				break
			}
		}
	}
	var out [][2]*side
	for _, o := range oses {
		out = append(out, [2]*side{o, of[o]})
	}
	for _, m := range bmcs {
		if !taken[m] {
			out = append(out, [2]*side{nil, m})
		}
	}
	return out
}

// refOf names a device.
func refOf(k *store.Known) store.Ref { return store.Ref{Entity: "device", ID: k.ID, Name: k.Name} }

// machine puts a machine together from its sides, either of which may be missing.
func (b *book) machine(o, m *side) Machine {
	out := Machine{Also: []string{}, Changes: []Change{}, Twins: []store.Ref{}, State: StateNew}
	var dev *store.Known
	for _, s := range []*side{o, m} {
		if s == nil {
			continue
		}
		if d := s.device(); d != nil && dev == nil {
			dev, out.By = d, s.how
		}
		out.Twins = append(out.Twins, s.twins...)
	}
	if o != nil {
		// The address on record stands for it when it has several; else the first.
		main := o.first()
		for _, f := range o.finds {
			if dev != nil && dev.HostIP != nil && plain(*dev.HostIP) == f.Address {
				main = f
			}
		}
		out.SSH = main
		for _, f := range o.finds {
			if f != main {
				out.Also = append(out.Also, f.Address)
			}
		}
	}
	if m != nil {
		out.BMC = m.first()
	}
	out.describe()
	if dev == nil {
		return out
	}
	ref := refOf(dev)
	out.Device, out.State = &ref, StateRecorded
	if c := b.hostChange(dev, o); c != nil {
		out.Changes = append(out.Changes, *c)
	}
	if c := b.bmcChange(dev, m); c != nil {
		out.Changes = append(out.Changes, *c)
	}
	if len(out.Changes) > 0 {
		out.State = StateMoved
		// Only of a side whose address would change: the other stays as it is.
		for _, c := range out.Changes {
			if s := map[string]*side{"host_ip": o, "bmc_address": m}[c.Field]; s.trusted != "" {
				out.Trusted = s.trusted
			}
		}
	}
	return out
}

// hostChange is what the record of a device's address would have to become, nil for nothing.
func (b *book) hostChange(d *store.Known, o *side) *Change {
	if o == nil {
		return nil
	}
	c := &Change{Field: "host_ip", To: o.first().Address}
	if d.HostIP != nil {
		c.From = plain(*d.HostIP)
		if !samePath(d.AccessPathID, b.scan.AccessPathID) {
			// It is reached another way, where it has another address. That one is not wrong.
			return nil
		}
	}
	for _, f := range o.finds {
		// Found where it is recorded, or at another address collection saw it have.
		if f.Address == c.From || (c.From != "" && slices.Contains(b.seen[f.Address], d)) {
			return nil
		}
	}
	c.InUse = b.holder(b.hosts[c.To], d)
	return c
}

// bmcChange is hostChange for the BMC's address.
func (b *book) bmcChange(d *store.Known, m *side) *Change {
	if m == nil {
		return nil
	}
	f := m.first()
	c := &Change{Field: "bmc_address", To: bmcRecord(f)}
	if d.BMCAddress != nil {
		c.From = *d.BMCAddress
		host := bmcHost(c.From)
		if !samePath(d.BMCAccessPathID, b.scan.AccessPathID) || host == f.Address {
			return nil
		}
		if _, err := netip.ParseAddr(host); err != nil {
			// Recorded by a name, which follows the BMC to its new address by itself.
			return nil
		}
	}
	c.InUse = b.holder(b.bmcs[f.Address], d)
	return c
}

// holder is the device that has an address on record, when it is another than d.
func (b *book) holder(k, d *store.Known) *store.Ref {
	if k == nil || k == d {
		return nil
	}
	r := refOf(k)
	return &r
}

// describe puts the words of both sides together. The operating system comes first but for what
// it cannot know without root; a BMC says the most of a machine that is off.
func (m *Machine) describe() {
	first := func(pick func(*model.ScanFind) string) string {
		for _, f := range []*model.ScanFind{m.SSH, m.BMC} {
			if f != nil && pick(f) != "" {
				return pick(f)
			}
		}
		return ""
	}
	m.Hostname = first(func(f *model.ScanFind) string { return f.Hostname })
	m.Manufacturer = first(func(f *model.ScanFind) string { return f.Manufacturer })
	m.Model = first(func(f *model.ScanFind) string { return f.Model })
	m.Serial = first(func(f *model.ScanFind) string { return f.Serial })
	m.Name = shortName(m.Hostname)
	if m.Name == "" && m.SSH != nil {
		// A BMC's name in DNS is the BMC's, so it names a machine only when nothing else does.
		m.Name = shortName(m.SSH.Name)
	}
	if m.Name == "" && m.BMC != nil {
		m.Name = shortName(m.BMC.Name)
	}
	if m.Name == "" {
		m.Name = m.address()
	}
}

// shortName is the first part of a hostname. "localhost" is no name.
func shortName(s string) string {
	if _, err := netip.ParseAddr(s); err == nil {
		return ""
	}
	s, _, _ = strings.Cut(strings.TrimSpace(s), ".")
	if strings.EqualFold(s, "localhost") {
		return ""
	}
	return s
}

// bmcRecord is a BMC's address as it goes on record: with the port only where it is not the usual.
func bmcRecord(f *model.ScanFind) string {
	usual := int64(443)
	if f.Redfish == "" {
		usual = 623
	}
	if f.Port == usual || f.Port == 0 {
		return f.Address
	}
	return net.JoinHostPort(f.Address, strconv.FormatInt(f.Port, 10))
}
