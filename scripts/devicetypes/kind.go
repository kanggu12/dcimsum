package main

import (
	"regexp"
	"strings"
)

// The library does not say what a device is. This tells it by the maker's names for its lines of products
// and then by the ports: it is what a new device begins with, and is changed in one step where it is wrong.
var (
	reUPS = regexp.MustCompile(`(?i)(^|[^a-z])ups([^a-z]|$)|symmetra|^(smt|smx|smc|sua|srt|surt|surta|srtg|srv|sum|gxt|psi|9px|9sx|9pxm|5px|5p|5sc|5s|9130|9155|bx|br|be|bn|bc|bp|or|pr|ol|innova|eco|daker|keor|sentinel|vision)[ -]?\d`)
	// rePDU are the makers' lines of PDUs, for those with few outlets or with a switch's ports beside them.
	rePDU     = regexp.MustCompile(`(?i)\bpdu\b|\bepdu\b|\bats\b|power strip|^(ap7|ap8|ap4|apdu|px\d|pdu|rcm|vp\d)`)
	reCooling = regexp.MustCompile(`(?i)\binrow\b|\bcrac\b|\bcrah\b|cooling unit|heat exchanger|\blcp\b|air condition`)
	rePanel   = regexp.MustCompile(`(?i)patch ?panel|patch-panel|keystone panel`)
	// reServer are names that are only a server's, whatever else is in them.
	reServer = regexp.MustCompile(`(?i)poweredge|proliant|primergy|thinksystem s[rtdn]|thinkserver|thinkagile|thinkedge|system x\d|bladecenter hs|fusionserver|\bucs[cbsx]?[ -]|ucs-?[cbsx]?\d|hyperflex|x-?serve|mac ?(mini|pro|studio)|\bdgx\b|quantagrid|quantaplex|vxrail|exadata|apollo|synergy \d{3} |superdome|cloudline|edgeline|integrity|\bcray\b|nx-\d{4}|^[rt]s\d{3}[a-z]?-e\d|^esc\d|^(rh)?\d{4}[hx]?[ -]v\d|\bserver\b|elitedesk|prodesk|optiplex|thinkcentre`)
	// reStorage is held against the name alone, as a part number often begins like a disk shelf's.
	reStorage = regexp.MustCompile(`(?i)powervault|equallogic|compellent|powerstore|powerscale|powerprotect|\bunity\b|isilon|\bvnx|data ?domain|\bmsa\b|nimble|3par|primera|alletra|storeonce|storeeasy|storevirtual|storwize|flashsystem|san volume|\bts\d{4}|oceanstor|dorado|infinibox|flasharray|flashblade|storage|jbod|disk (shelf|enclosure)|\btape\b|library|thinksystem d[egm]|^sc\d{4}$|\bnas\b`)
	// reGate are the lines of firewalls and the like, whose ports are not there to plug machines into.
	reGate = regexp.MustCompile(`(?i)fortigate|fortimanager|fortianalyzer|fortimail|fortiweb|forti[a-z]*(auth|sandbox|proxy|ddos|adc|voice)|firewall|\bpa-\d|\basa ?\d|firepower|secure firewall|\bsrx\d|\bnsa\b|\btz\d|\bfirebox\b|big-ip|netscaler|load ?balancer|sensor|\bappliance\b`)
	// reChassis are bays that make a device a switch whose ports are in modules.
	reChassis = regexp.MustCompile(`(?i)line ?card|supervisor|fabric|\bfpc|routing engine|route processor|\blpu\b|\bpic\b|\bmic\b|\bre\d|mpu|\bsfu`)
	reManage  = regexp.MustCompile(`(?i)idrac|\bilo\b|ipmi|\bbmc\b|\bxcc\b|\bimm\b|\bcimc\b|irmc|ibmc`)
	// reNetwork are HPE's lines of switches and routers.
	reNetwork = regexp.MustCompile(`(?i)aruba|procurve|flexnetwork|flexfabric|officeconnect|\bmsr|zl2?\b|\bstorefabric|^a?\d{4}`)
)

// networks are the makers of switches and routers: what else they make has no ports.
var networks = map[string]bool{"Cisco": true, "Juniper": true, "Arista": true, "Extreme Networks": true, "Huawei": true, "Nokia": true, "Ciena": true, "Brocade": true, "Ruckus": true, "Alcatel-Lucent": true,
	"Allied Telesis": true, "MikroTik": true, "Mellanox": true, "Nvidia": true, "D-Link": true, "Netgear": true, "NETGEAR": true, "TP-Link": true, "Zyxel": true, "LANCOM": true, "Edgecore": true,
	"UfiSpace": true, "ZTE": true, "Eltex": true, "YAMAHA": true, "Moxa": true, "Adtran": true, "Calix": true, "Datacom": true, "Ubiquiti": true, "3Com": true}

// Makers of one kind of device, where the names of their models say nothing.
var makerKind = map[string]string{
	"NetApp": "storage", "Synology": "storage", "QNAP": "storage", "Infortrend": "storage", "QSAN": "storage", "VAST Data": "storage", "DataDirect Networks": "storage", "ExaGrid": "storage",
	"Cohesity": "storage", "Overland-Tandberg": "storage", "Quantum": "storage", "Seagate Systems": "storage", "TrueNAS": "storage", "UGREEN": "storage", "Terramaster": "storage", "HITACHI": "storage",
	"Server Technology": "pdu", "Shelly": "pdu", "WTI": "pdu", "Triton": "pdu",
	"CyberPower": "ups", "Riello": "ups", "ONLINE USV-Systeme": "ups", "Ippon": "ups", "Socomec": "ups", "Powercom": "ups", "Exegate": "ups", "Kehua": "ups", "Powerman": "ups",
	"Xfusion": "server", "Inspur": "server", "QCT": "server", "Apple": "server", "Neousys": "server", "Thomas-Krenn": "server", "Stratus": "server", "Exxact": "server",
	"Palo Alto Networks": "other", "Check Point": "other", "SonicWall": "other", "WatchGuard": "other", "Sophos": "other", "Stormshield": "other", "Netgate": "other", "Deciso": "other",
	"Barracuda": "other", "Forcepoint": "other", "F5": "other", "Infoblox": "other", "Opengear": "other", "Lantronix": "other", "Securepoint": "other", "Avocent": "other", "A10": "other", "Citrix": "other",
}

func (d *device) kind() string {
	name := d.Model + " " + d.Part
	sockets, fast := 0, 0
	for _, p := range d.Interfaces {
		if notSocket.MatchString(p.Type) || p.Mgmt {
			continue
		}
		sockets++
		if !strings.HasPrefix(p.Type, "100") || strings.HasPrefix(p.Type, "100g") {
			fast++
		}
	}
	has := func(re *regexp.Regexp, list []port) bool {
		for _, p := range list {
			if re.MatchString(p.Name) || re.MatchString(p.Type) {
				return true
			}
		}
		return false
	}
	switch {
	case reCooling.MatchString(name):
		return "cooling"
	case rePanel.MatchString(name) && len(d.Outlets) == 0, len(d.Front) > 0 && len(d.Rear) > 0 && sockets == 0 && len(d.Outlets) == 0 && len(d.Power) == 0:
		return "patch_panel"
	// What gives power to others: with a battery it is a UPS.
	case len(d.Outlets) > 0 && sockets < 8 || rePDU.MatchString(name) && sockets < 8:
		if makerKind[d.Maker] == "ups" && !rePDU.MatchString(name) || reUPS.MatchString(name) && !rePDU.MatchString(d.Model) {
			return "ups"
		}
		// A server or a console with an outlet for its screen is none.
		if len(d.Outlets) >= 4 || rePDU.MatchString(name) || makerKind[d.Maker] == "pdu" {
			return "pdu"
		}
	case reUPS.MatchString(d.Model) && sockets < 4 && !networks[d.Maker] && d.Maker != "Fortinet" && len(d.Bays) < 8:
		return "ups"
	}
	switch k := makerKind[d.Maker]; {
	case d.Maker == "Supermicro":
		// Its switches begin with SSE and MBM; everything else is a server, or the board of one.
		if strings.Contains(name, "SSE-") || strings.HasPrefix(d.Model, "MBM-") {
			return "switch"
		}
		return "server"
	case reServer.MatchString(name) && k != "other" && k != "storage":
		return "server"
	case k != "" && !(k == "server" && sockets >= 12):
		return k
	case reGate.MatchString(name) && !strings.Contains(strings.ToLower(name), "fortiswitch"):
		return "other"
	case reStorage.MatchString(d.Model) && sockets < 24:
		return "storage"
	case sockets >= 5, fast >= 4, has(reChassis, d.Bays), networks[d.Maker] && (sockets > 0 || len(d.Bays) > 0), d.Maker == "HPE" && reNetwork.MatchString(d.Model) && len(d.Bays) > 0:
		return "switch"
	case has(reManage, d.Interfaces):
		return "server"
	}
	return "other"
}
