package parse

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// iface is what is known of one interface while the sections are read.
type iface struct {
	name, mac, permMAC, state, duplex, driver, kind, master, pci string
	mtu, speed                                                   int64
	addrs                                                        []string
	loopback                                                     bool
}

// ipJSON is one interface of ip -j -d addr or link.
type ipJSON struct {
	Ifname    string `json:"ifname"`
	Address   string `json:"address"`
	PermAddr  string `json:"permaddr"`
	MTU       int64  `json:"mtu"`
	Operstate string `json:"operstate"`
	LinkType  string `json:"link_type"`
	Master    string `json:"master"`
	ParentBus string `json:"parentbus"`
	ParentDev string `json:"parentdev"`
	LinkInfo  struct {
		Kind string `json:"info_kind"`
	} `json:"linkinfo"`
	AddrInfo []struct {
		Family    string `json:"family"`
		Local     string `json:"local"`
		PrefixLen int    `json:"prefixlen"`
	} `json:"addr_info"`
}

// Lines of ip addr's text, from iproute2 before -j and from busybox.
var (
	reIPHead = regexp.MustCompile(`^\d+: ([^:@ ]+)(?:@[^:]*)?: <([^>]*)> (.*)$`)
	reIPLink = regexp.MustCompile(`^\s+link/(\S+)(?: ([0-9a-fA-F:]+))?`)
	reIPAddr = regexp.MustCompile(`^\s+inet6? (\S+)`)
	reIPAttr = regexp.MustCompile(`\b(mtu|state|master) (\S+)`)
	// A PCI address: domain, bus, device and function.
	rePCIAddr = regexp.MustCompile(`^[0-9a-fA-F]{4,8}:[0-9a-fA-F]{2}:[0-9a-fA-F]{2}\.[0-7]$`)
	// ls -ld of a link: "lrwxrwxrwx 1 root root 0 Dec 18 10:00 /sys/class/net/eth0/device -> ../../../0000:3b:00.0".
	reSysLink = regexp.MustCompile(`\s(/sys/class/net/[^/\s]+/\S+) -> (\S+)$`)
)

// parseInterfaces reads the interfaces from ip -j -d addr (or ip addr's text), adds the details
// of ip -j -d link, and fills in speed, duplex, driver and PCI address from sysfs. It also gives
// the address index: every address and MAC with its interface.
func parseInterfaces(r *run) {
	all := map[string]*iface{}
	get := func(name string) *iface {
		if all[name] == nil {
			all[name] = &iface{name: name}
		}
		return all[name]
	}
	fromIP := false
	readJSON := func(out []byte, withAddrs bool) bool {
		var list []ipJSON
		if json.Unmarshal(out, &list) != nil {
			return false
		}
		for _, j := range list {
			if j.Ifname == "" {
				continue
			}
			i := get(j.Ifname)
			i.mac = strings.ToLower(j.Address)
			i.permMAC = strings.ToLower(j.PermAddr)
			i.mtu, i.state, i.master, i.kind = j.MTU, strings.ToLower(j.Operstate), j.Master, j.LinkInfo.Kind
			i.loopback = j.LinkType == "loopback"
			if j.ParentBus == "pci" && j.ParentDev != "" {
				i.pci = strings.ToLower(j.ParentDev)
			}
			if withAddrs {
				i.addrs = nil
				for _, a := range j.AddrInfo {
					if a.Local != "" {
						i.addrs = append(i.addrs, a.Local+"/"+strconv.Itoa(a.PrefixLen))
					}
				}
			}
		}
		return true
	}
	if s, ok := r.ok("ip-addr"); ok && readJSON(s.Out, true) {
		fromIP = true
		if l, ok := r.ok("ip-link"); ok {
			readJSON(l.Out, false)
		}
	} else if s, ok := r.ok("ip-addr-text"); ok {
		fromIP = true
		var cur *iface
		for _, line := range lines(s.Out) {
			if m := reIPHead.FindStringSubmatch(line); m != nil {
				cur = get(m[1])
				cur.addrs = nil
				for _, a := range reIPAttr.FindAllStringSubmatch(m[3], -1) {
					switch a[1] {
					case "mtu":
						cur.mtu = atoi(a[2])
					case "state":
						cur.state = strings.ToLower(a[2])
					case "master":
						cur.master = a[2]
					}
				}
				continue
			}
			if cur == nil {
				continue
			}
			if m := reIPLink.FindStringSubmatch(line); m != nil {
				cur.loopback = m[1] == "loopback"
				cur.mac = strings.ToLower(m[2])
			} else if m := reIPAddr.FindStringSubmatch(line); m != nil {
				cur.addrs = append(cur.addrs, m[1])
			}
		}
	}
	// sysfs: speed and the rest, and the interfaces themselves when ip is not installed.
	netSys, haveSys := r.out.Get("net-sys")
	if haveSys {
		for _, line := range lines(netSys.Out) {
			if m := reSysLink.FindStringSubmatch(line); m != nil {
				parts := strings.Split(strings.TrimPrefix(m[1], "/sys/class/net/"), "/")
				// The links only add to interfaces the lines above (or ip) named.
				i := all[parts[0]]
				if i == nil {
					continue
				}
				switch strings.Join(parts[1:], "/") {
				case "device":
					if b := path.Base(m[2]); rePCIAddr.MatchString(b) && i.pci == "" {
						i.pci = strings.ToLower(b)
					}
				case "device/driver":
					i.driver = path.Base(m[2])
				case "master":
					if i.master == "" {
						i.master = path.Base(m[2])
					}
				}
				continue
			}
			file, v, ok := strings.Cut(line, ":")
			if !ok || !strings.HasPrefix(file, "/sys/class/net/") {
				continue
			}
			parts := strings.Split(strings.TrimPrefix(file, "/sys/class/net/"), "/")
			if len(parts) != 2 {
				continue
			}
			// When ip listed the interfaces, sysfs only adds to them.
			if fromIP && all[parts[0]] == nil {
				continue
			}
			i := get(parts[0])
			v = strings.TrimSpace(v)
			switch parts[1] {
			case "address":
				if i.mac == "" {
					i.mac = strings.ToLower(v)
				}
			case "mtu":
				if i.mtu == 0 {
					i.mtu = atoi(v)
				}
			case "operstate":
				if i.state == "" {
					i.state = v
				}
			case "speed":
				// A port without link reports -1, or the unsigned 4294967295.
				if n := atoi(v); n > 0 && n < 4294967295 {
					i.speed = n
				}
			case "duplex":
				if v != "unknown" {
					i.duplex = v
				}
			}
		}
	}
	if !fromIP && !haveSys {
		r.fail([]string{"net.interfaces"}, "ip-addr", "ip-addr-text", "net-sys")
		return
	}
	// The address index replaces what was there only when it is complete: without ip, sysfs
	// knows the MACs but not the addresses, and the old addresses are kept.
	names := make([]string, 0, len(all))
	for n := range all {
		names = append(names, n)
	}
	sort.Strings(names)
	rows := table{}
	var addrs []model.ObservedAddress
	for _, n := range names {
		i := all[n]
		// The loopback is on every machine, and the host end of a container's veth (one with a
		// master: a bridge) comes and goes with the container.
		if i.loopback || n == "lo" || (i.kind == "veth" && i.master != "") {
			continue
		}
		list := make([]any, 0, len(i.addrs))
		for _, a := range i.addrs {
			list = append(list, a)
		}
		rows = append(rows, row{
			"name": n, "mac": i.mac, "permanent_mac": i.permMAC, "mtu": i.mtu, "state": i.state,
			"speed_mbps": i.speed, "duplex": i.duplex, "driver": i.driver, "kind": i.kind, "master": i.master,
			"pci_slot": i.pci, "addresses": list,
		})
		for _, a := range i.addrs {
			addrs = append(addrs, model.ObservedAddress{Interface: n, Address: a, MAC: i.mac})
		}
		// A port without an address (a bond's member) is still found by its MAC; a bond's
		// members carry the bond's MAC, so the permanent one is the port's own.
		mac := i.mac
		if i.permMAC != "" {
			mac = i.permMAC
		}
		if len(i.addrs) == 0 && mac != "" {
			addrs = append(addrs, model.ObservedAddress{Interface: n, MAC: mac})
		}
	}
	r.set("net.interfaces", []any(rows))
	if fromIP {
		if addrs == nil {
			addrs = []model.ObservedAddress{}
		}
		r.res.Addresses = addrs
	}
}

// LLDP

// lldpNeighbor is one neighbor, read from either JSON form.
type lldpNeighbor struct {
	local, via, chassisID, name, descr, portID, portDescr, mgmt string
}

// maxNeighbors is the most neighbors a device may tell of, as over SNMP.
const maxNeighbors = 4096

// parseLLDP reads lldpcli -f json0, or -f json from lldpd before 0.9.
func parseLLDP(r *run) {
	var ns []lldpNeighbor
	var err error
	if s, ok := r.ok("lldp"); ok {
		ns, err = lldpJSON0(s.Out)
	} else if s, ok := r.ok("lldp-json"); ok {
		ns, err = lldpJSON(s.Out)
	} else {
		r.fail([]string{"lldp.neighbors"}, "lldp", "lldp-json")
		return
	}
	if err != nil {
		r.miss(Failed, true, "lldp.neighbors")
		return
	}
	// Each neighbor is looked for among the devices when it is stored, with the database's one
	// writer held: 100,000 of them, from a machine that makes them up, took 3 seconds.
	if len(ns) > maxNeighbors {
		ns = ns[:maxNeighbors]
	}
	sort.SliceStable(ns, func(i, j int) bool { return ns[i].local < ns[j].local })
	rows := table{}
	obs := []model.ObservedNeighbor{}
	seen := map[string]int{}
	for _, n := range ns {
		rows = append(rows, row{
			// Two neighbors on one port (a switch that does not stop LLDP) get #2.
			"local_port": uniq(seen, n.local), "protocol": n.via, "chassis_id": n.chassisID, "system_name": n.name,
			"system_description": n.descr, "port_id": n.portID, "port_description": n.portDescr, "mgmt_address": n.mgmt,
		})
		obs = append(obs, model.ObservedNeighbor{LocalPort: n.local, ChassisID: n.chassisID, SystemName: n.name,
			PortID: n.portID, PortDescr: n.portDescr, MgmtAddress: n.mgmt})
	}
	r.set("lldp.neighbors", []any(rows))
	r.res.Neighbors = obs
}

// first0 is the "value" of the first object of a json0 list: in lldpcli's json0 form every value
// is a list of objects, and text is in "value".
func first0(v any) string {
	l, _ := v.([]any)
	for _, e := range l {
		if m, ok := e.(map[string]any); ok {
			if s, ok := m["value"].(string); ok {
				return s
			}
		}
	}
	return ""
}

// list0 is a json0 list of objects.
func list0(v any) []map[string]any {
	l, _ := v.([]any)
	var out []map[string]any
	for _, e := range l {
		if m, ok := e.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// mgmtAddress picks a management address: the first IPv4 one, as switches print one of each.
func mgmtAddress(all []string) string {
	for _, a := range all {
		if strings.Contains(a, ".") {
			return a
		}
	}
	if len(all) > 0 {
		return all[0]
	}
	return ""
}

// lldpJSON0 reads lldpcli -f json0 show neighbors details.
func lldpJSON0(out []byte) ([]lldpNeighbor, error) {
	var doc map[string]any
	if err := json.Unmarshal(out, &doc); err != nil {
		return nil, err
	}
	var ns []lldpNeighbor
	for _, l := range list0(doc["lldp"]) {
		for _, it := range list0(l["interface"]) {
			n := lldpNeighbor{}
			n.local, _ = it["name"].(string)
			n.via, _ = it["via"].(string)
			for _, c := range list0(it["chassis"]) {
				for _, id := range list0(c["id"]) {
					n.chassisID, _ = id["value"].(string)
				}
				n.name = first0(c["name"])
				n.descr = first0(c["descr"])
				var mg []string
				for _, m := range list0(c["mgmt-ip"]) {
					if s, ok := m["value"].(string); ok {
						mg = append(mg, s)
					}
				}
				n.mgmt = mgmtAddress(mg)
			}
			for _, p := range list0(it["port"]) {
				for _, id := range list0(p["id"]) {
					n.portID, _ = id["value"].(string)
				}
				n.portDescr = first0(p["descr"])
			}
			if n.local != "" {
				ns = append(ns, n)
			}
		}
	}
	return ns, nil
}

// lldpJSON reads lldpcli -f json, whose shape changes with the count: one interface is an
// object keyed by name, several are a list of such objects; a chassis is keyed by its name, or
// is the object itself when it has none; one management address is text, several a list.
func lldpJSON(out []byte) ([]lldpNeighbor, error) {
	var doc struct {
		LLDP map[string]any `json:"lldp"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		return nil, err
	}
	var entries []map[string]any
	switch v := doc.LLDP["interface"].(type) {
	case map[string]any:
		entries = append(entries, v)
	case []any:
		for _, e := range v {
			if m, ok := e.(map[string]any); ok {
				entries = append(entries, m)
			}
		}
	case nil:
	default:
		return nil, fmt.Errorf("lldp: interface is a %T", v)
	}
	var ns []lldpNeighbor
	for _, e := range entries {
		for local, raw := range e {
			it, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			n := lldpNeighbor{local: local}
			n.via, _ = it["via"].(string)
			if ch, ok := it["chassis"].(map[string]any); ok {
				c := ch
				// Keyed by the system's name unless the object has an id of its own.
				if _, direct := ch["id"]; !direct {
					for name, v := range ch {
						if m, ok := v.(map[string]any); ok {
							n.name, c = name, m
						}
					}
				}
				if id, ok := c["id"].(map[string]any); ok {
					n.chassisID, _ = id["value"].(string)
				}
				n.descr, _ = c["descr"].(string)
				switch m := c["mgmt-ip"].(type) {
				case string:
					n.mgmt = m
				case []any:
					var all []string
					for _, a := range m {
						if s, ok := a.(string); ok {
							all = append(all, s)
						}
					}
					n.mgmt = mgmtAddress(all)
				}
			}
			if p, ok := it["port"].(map[string]any); ok {
				if id, ok := p["id"].(map[string]any); ok {
					n.portID, _ = id["value"].(string)
				}
				n.portDescr, _ = p["descr"].(string)
			}
			ns = append(ns, n)
		}
	}
	return ns, nil
}
