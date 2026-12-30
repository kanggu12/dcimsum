package masking

import "strings"

// The values that dcimsum read. Their keys say what each is, better than the answer does: which of a hundred objects
// of a PDU holds what a person called an outlet is known only here, and what is learned here is found there.

// named are the facts and the columns that people name things in, and what each is then.
var named = map[string]string{
	"os.hostname": "host", "os.fqdn": "host", "lldp.neighbors.system_name": "host", "ib.neighbors.system_name": "host", "time.reference": "host", "sessions.signed_in.from": "host",
	"snmp.location": "place", "switch.vlans.name": "name", "switch.ports.description": "words", "switch.ports.alias": "words", "switch.ports.name": "words", "lldp.neighbors.port_description": "words", "lldp.neighbors.port_id": "words", "ib.neighbors.description": "node",
	"pdu.outlets.name": "name", "pdu.loads.name": "name", "env.sensors.name": "name", "env.sensors.probe": "name", "cooling.units.name": "name", "snmp.sensors.name": "words", "ups.outlets.name": "name",
	"sessions.signed_in.user": "user", "processes.top.user": "user", "processes.top.args": "words", "processes.top.command": "words", "cron.entries.user": "user", "cron.entries.command": "words", "cron.entries.entry": "words", "cron.entries.source": "words",
	"services.running.name": "words", "services.running.description": "words", "services.failed.name": "words", "services.failed.description": "words", "containers.running.name": "words", "containers.running.image": "words", "ports.listening.process": "words",
	"config.files.content": "words", "config.files.path": "words", "kernel.errors.entry": "", "kernel.cmdline": "words",
	"storage.volumes.name": "words", "storage.volumes.parents": "words", "storage.volumes.label": "words", "storage.volumes.mount": "words", "storage.filesystems.mount": "words", "storage.filesystems.source": "words", "storage.hung_mounts": "words", "storage.raid_arrays.label": "words",
	"net.interfaces.name": "words", "net.interfaces.master": "words", "net.traffic.name": "words", "net.routes.interface": "words", "net.routes.route": "words", "storage.io.name": "words",
	"tls.certificates.subject": "cert", "tls.certificates.issuer": "cert", "tls.certificates.names": "cert",
}

func (m *masker) fact(key string, s span) {
	m.document(s, func(l leaf) {
		if l.isKey {
			return
		}
		at := key
		if len(l.path) > 0 {
			// The keys of a document are read without their signs, and those of facts have them.
			for full := range named {
				if strings.HasPrefix(full, key+".") && plainKey(full[len(key)+1:]) == l.key() {
					at = full
				}
			}
		}
		if at == key && len(l.path) == 0 {
			last := key[strings.LastIndexByte(key, '.')+1:]
			if as, ok := named[key]; ok {
				m.fits(l.at, as)
			} else {
				m.resource(leaf{path: []string{plainKey(last)}, at: l.at, quoted: l.quoted})
			}
			return
		}
		if as, ok := named[at]; ok {
			m.fits(l.at, as)
			return
		}
		m.resource(l)
	})
}

// fits claims a value of a fact by what it is.
func (m *masker) fits(s span, as string) {
	switch as {
	case "":
	case "words":
		m.strict(s, "name")
	case "host":
		m.host(s)
	case "node":
		m.node(s)
	case "user":
		m.person(s)
	case "name":
		// The names of the factory (Outlet 3, Phase B, Cold aisle) stay.
		m.called(s, "name")
	case "place":
		m.whole(s, "place")
	case "cert":
		at := s.from
		for _, n := range strings.Split(m.at(s), ", ") {
			if n != "" && m.renames(n) {
				m.claim(span{at, at + len(n)}, Name, strings.ToLower(n), func() string { return m.renamed(n) })
			}
			at += len(n) + 2
		}
	}
}

// renames is whether renamed gives a name another.
func (m *masker) renames(n string) bool {
	low := strings.ToLower(strings.TrimPrefix(n, "*."))
	return !everywhere[low] && !localDomains[low] && !publicDomain(low) && m.ownWords(n)
}
