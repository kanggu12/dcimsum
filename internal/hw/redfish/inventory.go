package redfish

import (
	"encoding/json"
	"math"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/hw/bmc"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/stmcginnis/gofish/schemas"
)

// maxDrives bounds the drives read: one request each, and a storage server's hundreds are
// better read over SSH.
const maxDrives = 128

// inventory reads what only a full read covers: what the machine is, the BMC, power supplies,
// network ports, drives and the event log.
func (rd *reading) inventory() error {
	f := rd.res.Facts
	bmc.SetString(f, "bmc.redfish_version", rd.c.root.RedfishVersion)
	if _, ok := f["bmc.redfish_version"]; !ok {
		// The probe's root may have been guarded; gofish read it signed in.
		bmc.SetString(f, "bmc.redfish_version", rd.api.Service.RedfishVersion)
	}
	if err := rd.systemFacts(); err != nil {
		return err
	}
	if rd.chassis != nil {
		bmc.SetString(f, "bmc.chassis.serial", rd.chassis.SerialNumber)
	}
	if err := rd.managerFacts(); err != nil {
		return err
	}
	if err := rd.psus(); err != nil {
		return err
	}
	if err := rd.nics(); err != nil {
		return err
	}
	if err := rd.drives(); err != nil {
		return err
	}
	if err := rd.events(); err != nil {
		return err
	}
	// Last, as they are many requests on a BMC that cannot give a list in one: if the time runs out, what is
	// above made it.
	if err := rd.dimms(); err != nil {
		return err
	}
	return rd.gpus()
}

// systemFacts reads what the machine is from its ComputerSystem.
func (rd *reading) systemFacts() error {
	s := rd.system
	if s == nil {
		return nil
	}
	f := rd.res.Facts
	bmc.SetString(f, "bmc.system.manufacturer", s.Manufacturer)
	bmc.SetString(f, "bmc.system.model", s.Model)
	bmc.SetString(f, "bmc.system.serial", s.SerialNumber)
	// UUIDs compare in lower case; SSH reads them that way from DMI.
	bmc.SetString(f, "bmc.system.uuid", strings.ToLower(s.UUID))
	bmc.SetString(f, "bmc.system.sku", s.SKU)
	bmc.SetString(f, "bmc.system.asset_tag", s.AssetTag)
	bmc.SetString(f, "bmc.bios.version", s.BiosVersion)
	bmc.SetString(f, "bmc.cpu_model", s.ProcessorSummary.Model)
	if n := s.ProcessorSummary.Count; n != nil && *n > 0 {
		f["bmc.cpu_count"] = int64(*n)
	}
	if n := s.ProcessorSummary.CoreCount; n != nil && *n > 0 {
		f["bmc.cpu_cores"] = int64(*n)
	}
	if g := s.MemorySummary.TotalSystemMemoryGiB; g != nil && *g > 0 {
		// Redfish counts memory in GiB, the catalog in bytes.
		f["bmc.memory_total_bytes"] = int64(math.Round(*g * (1 << 30)))
	}
	_, haveModel := f["bmc.cpu_model"]
	_, haveCount := f["bmc.cpu_count"]
	if haveModel && haveCount {
		return nil
	}
	// The summary is optional; the processors themselves always say what they are.
	procs, err := safely(s.Processors)
	if err := rd.soft(err, "reading the processors", "bmc.cpu_model", "bmc.cpu_count"); err != nil {
		return err
	}
	var count, cores int64
	model := ""
	for _, p := range procs {
		if p.ProcessorType != "" && p.ProcessorType != schemas.CPUProcessorType {
			// GPUs and FPGAs are processors too in Redfish.
			continue
		}
		if string(p.Status.State) == "Absent" {
			// An empty socket.
			continue
		}
		count++
		if p.TotalCores != nil {
			cores += int64(*p.TotalCores)
		}
		if model == "" {
			model = bmc.Clean(p.Model)
		}
	}
	if !haveModel && model != "" {
		f["bmc.cpu_model"] = model
	}
	if !haveCount && count > 0 {
		f["bmc.cpu_count"] = count
	}
	if _, ok := f["bmc.cpu_cores"]; !ok && cores > 0 {
		f["bmc.cpu_cores"] = cores
	}
	return nil
}

// clockOf is by how much the BMC's clock is ahead of the one here: its log is written by it.
func clockOf(m *schemas.Manager) (time.Duration, bool) {
	at, err := time.Parse(time.RFC3339, m.DateTime)
	if err != nil {
		return 0, false
	}
	return time.Until(at).Round(time.Second), true
}

// managerFacts reads the BMC itself: firmware, model, and its own network port.
func (rd *reading) managerFacts() error {
	var mgrs []*schemas.Manager
	if rd.system != nil {
		list, err := safely(rd.system.ManagedBy)
		if err := rd.soft(err, "reading the system's manager", "bmc.firmware"); err != nil {
			return err
		}
		mgrs = list
	}
	if len(mgrs) == 0 {
		list, err := safely(rd.api.Service.Managers)
		if err := rd.soft(err, "reading the managers", "bmc.firmware"); err != nil {
			return err
		}
		mgrs = list
	}
	for _, m := range mgrs {
		// The BMC, not an enclosure manager or a management controller of another kind.
		if m.ManagerType == schemas.BMCManagerType {
			rd.manager = m
			break
		}
	}
	if rd.manager == nil && len(mgrs) > 0 {
		rd.manager = mgrs[0]
	}
	f := rd.res.Facts
	// Who made the BMC firmware: the service's own word for it, else the manager's.
	bmc.SetString(f, "bmc.vendor", rd.c.root.Vendor)
	m := rd.manager
	if m == nil {
		return nil
	}
	if _, ok := f["bmc.vendor"]; !ok {
		bmc.SetString(f, "bmc.vendor", m.Manufacturer)
	}
	bmc.SetString(f, "bmc.firmware", m.FirmwareVersion)
	if ahead, ok := clockOf(m); ok {
		rd.ahead = ahead
		f["bmc.clock_offset_seconds"] = ahead.Seconds()
	}
	bmc.SetString(f, "bmc.model", m.Model)
	if g := m.GraphicalConsole; g.ServiceEnabled {
		// The ways the BMC's own graphical console is reached, as Redfish names them (KVMIP, OEM,
		// RDP, VNC): the device page offers the BMC's console page where there is one.
		var ways []string
		for _, w := range g.ConnectTypesSupported {
			ways = append(ways, string(w))
		}
		if len(ways) == 0 {
			ways = []string{"KVMIP"}
		}
		bmc.SetString(f, "bmc.graphical_console", strings.Join(ways, ", "))
	}
	ifaces, err := safely(m.EthernetInterfaces)
	if err := rd.soft(err, "reading the BMC's network ports", "bmc.mac", "bmc.ip"); err != nil {
		return err
	}
	iface := pickIface(ifaces, rd.c.host)
	if iface == nil {
		return nil
	}
	mac := bmc.MAC(iface.MACAddress)
	if mac == "" {
		mac = bmc.MAC(iface.PermanentMACAddress)
	}
	if mac != "" {
		f["bmc.mac"] = mac
	}
	// The BMC's addresses, for search: an IP typed in finds this device.
	var addrs []model.ObservedAddress
	for _, a := range iface.IPv4Addresses {
		ip := net.ParseIP(a.Address).To4()
		if ip == nil || ip.IsUnspecified() {
			continue
		}
		if _, ok := f["bmc.ip"]; !ok {
			f["bmc.ip"] = ip.String()
		}
		addrs = append(addrs, model.ObservedAddress{Interface: "bmc", Address: withPrefix(ip.String(), maskBits(a.SubnetMask)), MAC: mac})
	}
	for _, a := range iface.IPv6Addresses {
		ip := net.ParseIP(a.Address)
		// Link-local addresses are the same pattern on every BMC and find nothing.
		if ip == nil || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
			continue
		}
		addrs = append(addrs, model.ObservedAddress{Interface: "bmc", Address: withPrefix(ip.String(), int(a.PrefixLength)), MAC: mac})
	}
	if len(addrs) == 0 && mac != "" {
		// The MAC alone still finds the device.
		addrs = append(addrs, model.ObservedAddress{Interface: "bmc", MAC: mac})
	}
	rd.res.Addresses = addrs
	return nil
}

// pickIface is the BMC's own network port: the one with the address the BMC was reached on,
// else the first enabled one that is not the host interface (the USB network between the
// BMC and the machine, which has the same address on every machine).
func pickIface(list []*schemas.EthernetInterface, host string) *schemas.EthernetInterface {
	if ip := net.ParseIP(host); ip != nil {
		for _, e := range list {
			for _, a := range e.IPv4Addresses {
				if net.ParseIP(a.Address).Equal(ip) {
					return e
				}
			}
			for _, a := range e.IPv6Addresses {
				if net.ParseIP(a.Address).Equal(ip) {
					return e
				}
			}
		}
	}
	var best *schemas.EthernetInterface
	for _, e := range list {
		var l struct {
			Links struct {
				HostInterface *link `json:"HostInterface"`
			} `json:"Links"`
		}
		_ = json.Unmarshal(e.RawData, &l)
		if l.Links.HostInterface != nil || strings.EqualFold(e.ID, "ToHost") {
			continue
		}
		if best == nil {
			best = e
		}
		if e.LinkStatus == schemas.LinkUpLinkStatus && len(e.IPv4Addresses) > 0 {
			// Up and addressed: this is the port in use.
			return e
		}
	}
	if best == nil && len(list) > 0 {
		best = list[0]
	}
	return best
}

// maskBits is the prefix length of a dotted IPv4 mask, -1 when it is not one.
func maskBits(mask string) int {
	ip := net.ParseIP(mask).To4()
	if ip == nil {
		return -1
	}
	ones, bits := net.IPMask(ip).Size()
	if bits == 0 {
		// Not a contiguous mask.
		return -1
	}
	return ones
}

// withPrefix is an address with its prefix length, as the SSH side writes addresses.
func withPrefix(ip string, bits int) string {
	if bits <= 0 {
		return ip
	}
	return ip + "/" + strconv.Itoa(bits)
}

// psus reads the power supplies: from PowerSubsystem in the newer model, else from Power.
func (rd *reading) psus() error {
	var rows []map[string]any
	if rd.chassis != nil && rd.links.PowerSubsystem.ID != "" {
		ps, err := safely(rd.chassis.PowerSubsystem)
		if err := rd.soft(err, "reading PowerSubsystem", "bmc.psus"); err != nil {
			return err
		}
		var units []*schemas.PowerSupplyUnit
		if ps != nil {
			units, err = safely(ps.PowerSupplies)
			if err := rd.soft(err, "reading the power supplies", "bmc.psus"); err != nil {
				return err
			}
		}
		for _, u := range units {
			p := bmc.PSU{Name: nameOf(u.Name, u.ID, "PSU"), State: psuState(string(u.Status.State), string(u.Status.Health)), Model: u.Model, Serial: u.SerialNumber}
			p.CapacityWatts = copyOf(u.PowerCapacityWatts)
			if p.State != "absent" {
				// The draw is in the supply's metrics, one more request each.
				m, err := safely(u.Metrics)
				if err := rd.soft(err, "reading a power supply's metrics"); err != nil {
					return err
				}
				if m != nil {
					p.InputWatts = copyOf(m.InputPowerWatts.Reading)
				}
			}
			rows = append(rows, p.Row())
		}
	}
	if len(rows) == 0 {
		p, err := rd.oldPower()
		if err != nil {
			return err
		}
		if p != nil {
			for _, u := range p.PowerSupplies {
				row := bmc.PSU{Name: nameOf(u.Name, u.MemberID, "PSU"), State: psuState(u.Status.State, u.Status.Health), Model: u.Model, Serial: u.SerialNumber}
				row.CapacityWatts, row.InputWatts = copyOf(u.PowerCapacityWatts), copyOf(u.PowerInputWatts)
				rows = append(rows, row.Row())
			}
		}
	}
	if len(rows) > 0 {
		rd.res.Facts["bmc.psus"] = rows
	}
	return nil
}

// psuState is a power supply's state: absent for an empty bay, else its health.
func psuState(state, health string) string {
	if state == "Absent" {
		return "absent"
	}
	if h := healthOf(health); h != "" {
		return h
	}
	return bmc.Unknown
}

// nics reads the machine's network ports.
func (rd *reading) nics() error {
	if rd.system == nil {
		return nil
	}
	list, err := safely(rd.system.EthernetInterfaces)
	if err := rd.soft(err, "reading the network ports", "bmc.nics"); err != nil {
		return err
	}
	seen := map[string]bool{}
	var rows []map[string]any
	for _, e := range list {
		mac := bmc.MAC(e.MACAddress)
		if mac == "" {
			mac = bmc.MAC(e.PermanentMACAddress)
		}
		// A VLAN interface repeats its port's MAC; rows are told apart by MAC.
		if mac == "" || seen[mac] {
			continue
		}
		seen[mac] = true
		n := bmc.NIC{Name: nameOf(e.ID, "", e.Name), MAC: mac, Link: linkWord(string(e.LinkStatus))}
		if e.SpeedMbps != nil && *e.SpeedMbps > 0 {
			s := int64(*e.SpeedMbps)
			n.SpeedMbps = &s
		}
		rows = append(rows, n.Row())
	}
	if len(rows) > 0 {
		rd.res.Facts["bmc.nics"] = rows
	}
	return nil
}

// linkWord is a link status as up or down, empty when the BMC does not say.
func linkWord(s string) string {
	switch s {
	case "LinkUp":
		return "up"
	case "LinkDown", "NoLink":
		return "down"
	}
	return ""
}

// drives reads the drives: from Storage, else from the older SimpleStorage.
func (rd *reading) drives() error {
	if rd.system == nil {
		return nil
	}
	var rows []map[string]any
	storages, err := safely(rd.system.Storage)
	if err := rd.soft(err, "reading the storage", "bmc.drives"); err != nil {
		return err
	}
	for _, st := range storages {
		if len(rows) >= maxDrives {
			break
		}
		drives, err := safely(st.Drives)
		if err := rd.soft(err, "reading the drives", "bmc.drives"); err != nil {
			return err
		}
		for _, d := range drives {
			if len(rows) >= maxDrives {
				break
			}
			if string(d.Status.State) == "Absent" {
				continue
			}
			row := bmc.Drive{Name: nameOf(d.Name, d.ID, "Drive"), Model: d.Model, Serial: d.SerialNumber,
				Media: strings.ToLower(string(d.MediaType)), Protocol: string(d.Protocol), Health: healthWord(d.Status)}
			if d.CapacityBytes != nil && *d.CapacityBytes > 0 {
				c := int64(*d.CapacityBytes)
				row.CapacityBytes = &c
			}
			rows = append(rows, row.Row())
		}
	}
	if len(rows) == 0 {
		simple, err := safely(rd.system.SimpleStorage)
		if err := rd.soft(err, "reading the simple storage", "bmc.drives"); err != nil {
			return err
		}
		for _, st := range simple {
			for _, d := range st.Devices {
				if len(rows) >= maxDrives {
					break
				}
				if string(d.Status.State) == "Absent" {
					continue
				}
				row := bmc.Drive{Name: d.Name, Model: d.Model, Health: healthWord(d.Status)}
				if d.CapacityBytes != nil && *d.CapacityBytes > 0 {
					c := int64(*d.CapacityBytes)
					row.CapacityBytes = &c
				}
				rows = append(rows, row.Row())
			}
		}
	}
	if len(rows) > 0 {
		rd.res.Facts["bmc.drives"] = rows
	}
	return nil
}
