package masking

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/csv"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"net"
	"net/netip"
	"regexp"
	"strings"
)

// The sections of what the probe of a Linux prints, and where in each the names stand.

var (
	header = regexp.MustCompile(`^@@dcimsum (\S+) \S+(?: \S+)?@@$`)
	// Several files or commands in one section each have such a line.
	title = regexp.MustCompile(`^==> (.*) <==$`)
	pair  = regexp.MustCompile(`([A-Z][A-Z0-9:_-]*)="([^"\n]*)"`)
)

func (m *masker) probe(s span) {
	all := m.headed(s, "@@dcimsum ", header)
	for i, at := range all {
		m.fixed = append(m.fixed, span{s.from + at[0], s.from + at[1]})
		end := s.to
		if i+1 < len(all) {
			end = s.from + all[i+1][0]
		}
		m.section(m.text[s.from+at[2]:s.from+at[3]], span{min(s.from+at[1]+1, end), end})
	}
	if len(all) == 0 {
		// The probe did not come so far, or this is not from it.
		m.strict(s, "name")
	}
}

// headed are the lines of a place that begin with a text and fit a pattern.
func (m *masker) headed(s span, begins string, re *regexp.Regexp) [][]int {
	var out [][]int
	m.lines(s, func(l span) {
		if !strings.HasPrefix(m.text[l.from:], begins) {
			return
		}
		if at := re.FindStringSubmatchIndex(m.at(l)); at != nil {
			for i := range at {
				at[i] += l.from - s.from
			}
			out = append(out, at)
		}
	})
	return out
}

// section takes a section apart at its titles, and masks each part by what it is.
func (m *masker) section(name string, s span) {
	parts := m.headed(s, "==> ", title)
	first := s.to
	if len(parts) > 0 {
		first = s.from + parts[0][0]
	}
	m.part(name, "", span{s.from, first})
	for i, at := range parts {
		end := s.to
		if i+1 < len(parts) {
			end = s.from + parts[i+1][0]
		}
		head := span{s.from + at[2], s.from + at[3]}
		if name == "cron" || name == "config" {
			m.strict(head, "name")
		}
		m.part(name, m.at(head), span{min(s.from+at[1]+1, end), end})
	}
}

// lines gives the lines of a place.
func (m *masker) lines(s span, f func(line span)) {
	for at := s.from; at < s.to; {
		end := s.to
		if i := strings.IndexByte(m.text[at:s.to], '\n'); i >= 0 {
			end = at + i
		}
		m.tick()
		f(span{at, end})
		at = end + 1
	}
}

// fields are the words of a line that have space around them.
func (m *masker) fields(line span) []span {
	var out []span
	for i := line.from; i < line.to; i++ {
		if c := m.text[i]; c == ' ' || c == '\t' {
			continue
		}
		s := span{i, i}
		for s.to < line.to && m.text[s.to] != ' ' && m.text[s.to] != '\t' {
			s.to++
		}
		out = append(out, s)
		i = s.to
	}
	return out
}

func (m *masker) part(section, title string, s span) {
	body := strings.TrimSpace(m.at(s))
	if body == "" {
		return
	}
	if body[0] == '{' || body[0] == '[' && len(body) > 1 && strings.IndexByte("{[\n ]", body[1]) >= 0 {
		rule := m.resource
		switch section {
		case "lldp", "lldp-json":
			rule = m.neighbours
		case "lsblk", "ip-addr", "ip-link":
			rule = m.parts
		case "containers", "containers-cri":
			rule = m.written
		}
		m.document(s, rule)
		return
	}
	switch section {
	case "hostname", "fqdn":
		m.lines(s, func(l span) {
			if f := m.fields(l); len(f) == 1 {
				m.host(f[0])
			}
		})
	case "cron", "crontab-user", "config":
		m.settings(title, s)
	case "firewall-nft", "firewall-iptables", "containers", "services", "services-failed", "ports", "ports-old", "ports-netstat", "cmdline", "df", "df-plain", "df-local", "mounts-hung", "files", "files-again", "lines", "lines-again":
		m.strict(s, "name")
	case "ps-cpu", "ps-mem", "ps-busybox":
		m.lines(s, func(l span) {
			f := m.fields(l)
			if len(f) < 3 || m.at(f[0]) == "PID" {
				return
			}
			m.person(f[1])
			m.strict(span{f[2].from, l.to}, "name")
		})
	case "who":
		m.lines(s, func(l span) {
			f := m.fields(l)
			if len(f) < 2 {
				return
			}
			m.person(f[0])
			if last := f[len(f)-1]; m.text[last.from] == '(' && m.text[last.to-1] == ')' {
				m.host(span{last.from + 1, last.to - 1})
			}
		})
	case "sessions":
		m.lines(s, func(l span) {
			k, v, _ := strings.Cut(m.at(l), "=")
			at := span{l.to - len(v), l.to}
			switch k {
			case "Name":
				m.person(at)
			case "RemoteHost":
				m.host(at)
			}
		})
	case "kernel-errors", "kernel-errors-dmesg":
		m.kernel(section == "kernel-errors", s)
	case "ib-neighbors", "sminfo":
		m.fabric(s)
	case "chrony":
		m.clock(s)
	case "nvidia", "nvidia-state":
		m.sheet(s)
	case "lsblk-pairs":
		for _, at := range pair.FindAllStringSubmatchIndex(m.at(s), -1) {
			v := span{s.from + at[4], s.from + at[5]}
			m.disk(strings.ToLower(m.text[s.from+at[2]:s.from+at[3]]), v)
		}
	case "ip-addr-text":
		m.lines(s, func(l span) {
			f := m.fields(l)
			for i, w := range f {
				if i > 0 && (m.at(f[i-1]) == "alias" || m.at(f[i-1]) == "master") || i == 1 && digit(m.text[l.from]) {
					m.strict(w, "name")
				}
			}
		})
	case "net-sys", "routes", "partitions", "ib-sys", "ipmi-sys", "ibstat":
		m.lines(s, func(l span) {
			for _, w := range m.fields(l) {
				if t := m.at(w); strings.HasPrefix(t, "/sys/class/net/") || section == "routes" || section == "partitions" {
					m.strict(w, "name")
				}
			}
		})
	case "ssacli", "raid":
		m.lines(s, func(l span) {
			if k, v, ok := strings.Cut(m.lower[l.from:l.to], ":"); ok && (strings.Contains(k, "label") || strings.Contains(k, "mount point")) {
				m.strict(span{l.to - len(v), l.to}, "name")
			}
		})
	case "certs":
		m.certificates(s)
	}
}

// neighbours is what lldpd says of the switches.
func (m *masker) neighbours(l leaf) {
	if l.isKey {
		// lldpcli makes the name of the neighbour a key.
		if l.key() == "chassis" && !set("id name descr mgmt-ip mgmt-iface capability value type med")[m.lower[l.at.from:l.at.to]] {
			m.host(l.at)
		}
		return
	}
	switch {
	case l.under("sysname") || l.under("chassis") && l.under("name"):
		m.host(l.at)
	case l.under("portdescr") || l.under("port") && (l.under("descr") || l.under("id")), l.under("vlan") && l.quoted:
		m.strict(l.at, "name")
	case l.under("unknowntlvs"), l.under("inventory") && l.key() != "serial":
	default:
		m.resource(l)
	}
}

// parts is what lsblk and ip say of disks and interfaces.
func (m *masker) parts(l leaf) {
	if l.isKey || !l.quoted {
		return
	}
	m.disk(l.key(), l.at)
	switch l.key() {
	case "ifname", "master", "link", "ifalias", "label", "altnames":
		m.strict(l.at, "name")
	}
}

// disk is one thing that is said of a disk or a volume.
func (m *masker) disk(k string, s span) {
	switch k {
	case "name", "kname", "pkname", "path", "label", "partlabel", "mountpoint", "mountpoints":
		m.strict(s, "name")
	case "serial":
		m.serial(s, true)
	case "uuid", "partuuid", "ptuuid", "wwn":
		m.identifier(s)
	}
}

// written is a document whose words people chose: the containers of a machine.
func (m *masker) written(l leaf) {
	if l.quoted && !l.isKey {
		m.strict(l.at, "name")
	}
}

// settings are files that people write.
func (m *masker) settings(title string, s span) {
	m.lines(s, func(l span) {
		t := m.at(l)
		for i := 0; i < len(t); i++ {
			// What is said to the next one who reads it is of no use to a program.
			if t[i] != '#' || i > 0 && t[i-1] != ' ' && t[i-1] != '\t' {
				continue
			}
			c := span{l.from + i + 1, l.to}
			if m.ownWords(m.at(c)) || strings.ContainsAny(m.at(c), "@/") && count(m.at(c)) > 0 {
				was := m.at(c)
				m.claim(c, Comment, was, func() string { return " [comment]" })
				m.heed(c)
			}
			l.to = l.from + i
			break
		}
		f := m.fields(l)
		if len(f) == 0 {
			return
		}
		first := strings.ToLower(strings.TrimRight(m.at(f[0]), "="))
		switch {
		case title == "/etc/hosts":
			for _, w := range f[1:] {
				m.host(w)
			}
			return
		case title == "/etc/resolv.conf" && (first == "search" || first == "domain"):
			for _, w := range f[1:] {
				d := m.lower[w.from:w.to]
				m.domain(d)
				if !localDomains[d] {
					m.claim(w, Name, d, func() string { return m.fakeDomain(d) })
				}
			}
			return
		case first == "allowusers" || first == "denyusers" || first == "allowgroups" || first == "denygroups":
			for _, w := range f[1:] {
				if !strings.Contains(m.at(w), "@") {
					m.person(w)
				}
			}
			return
		case first == "server" || first == "pool" || first == "peer" || first == "nameserver" || first == "ntp" || first == "servers":
			if len(f) > 1 {
				m.maybeHost(f[1])
			}
		}
		m.strict(l, "name")
	})
}

// heed lets the names in a comment be found elsewhere: the comment itself goes as a whole.
func (m *masker) heed(s span) {
	words(m.at(s), func(w span) {
		if v := m.text[s.from+w.from : s.from+w.to]; lookFor(v, Name) == anywhere && !m.usual(v) && count(v) > 0 {
			m.learn(v, Name, "name")
		}
	})
}

var (
	// A process, by the name that somebody gave it.
	process = regexp.MustCompile(`\b(?:comm:?|process|task|killed process \d+|of process \d+)[ \t]+\(?([a-z0-9][a-z0-9._:-]*)`)
	volume  = regexp.MustCompile(`\b(?:ext4-fs|xfs|btrfs|ext4-fs error|dm)[ \t]*(?:error|warning|info|metadata)?[ \t]*\(([^)\n]+)\)`)
)

// kernel is the kernel's log: the machine it is of, and the programs and servers that it names.
func (m *masker) kernel(named bool, s span) {
	if named {
		m.lines(s, func(l span) {
			if f := m.fields(l); len(f) > 2 && digit(m.text[f[0].from]) {
				m.host(f[1])
			}
		})
	}
	low := m.lower[s.from:s.to]
	for _, re := range []*regexp.Regexp{process, volume} {
		for _, at := range re.FindAllStringSubmatchIndex(low, -1) {
			m.strict(span{s.from + at[2], s.from + at[3]}, "name")
		}
	}
}

// fabric is what the switches of an InfiniBand fabric are called: "MF0;ib-sw1:MQM8700/U1", or "gpu07 mlx5_0".
func (m *masker) fabric(s span) {
	m.lines(s, func(l span) {
		i := strings.Index(m.lower[l.from:l.to], "node description:")
		if j := strings.Index(m.lower[l.from:l.to], "guid:"); j >= 0 {
			// "PortGuid:........................0x0c42a10300b2c3d4"
			at := span{l.from + j + len("guid:"), l.to}
			for at.from < at.to && (m.text[at.from] == '.' || m.text[at.from] == ' ') {
				at.from++
			}
			m.identifier(at)
		}
		if i < 0 {
			return
		}
		at := span{l.from + i + len("node description:"), l.to}
		for at.from < at.to && (m.text[at.from] == '.' || m.text[at.from] == ' ') {
			at.from++
		}
		m.node(at)
	})
}

// node is how a card or a switch of InfiniBand describes itself: MF0;switch-1:MQM8700/U1, or "gpu01 mlx5_0".
func (m *masker) node(at span) {
	t := m.at(at)
	if a, b := strings.IndexByte(t, ';'), strings.LastIndexByte(t, ':'); a >= 0 && b > a {
		m.host(span{at.from + a + 1, at.from + b})
		return
	}
	if first, rest, ok := strings.Cut(t, " "); ok && (strings.HasPrefix(rest, "mlx") || strings.HasPrefix(rest, "HCA") || strings.HasPrefix(rest, "hfi") || strings.HasPrefix(rest, "ib")) {
		m.host(span{at.from, at.from + len(first)})
		return
	}
	m.strict(at, "name")
}

var reference = regexp.MustCompile(`(?m)^Reference ID\s*:\s*([0-9A-F]{8})(?: \(([^)\n]*)\))?`)

// clock is where the machine has its time from: the server's address in hexadecimal, and its name.
func (m *masker) clock(s span) {
	for _, at := range reference.FindAllStringSubmatchIndex(m.at(s), -1) {
		b, _ := hex.DecodeString(m.text[s.from+at[2] : s.from+at[3]])
		// A receiver in the machine is named by letters: 47505300 is GPS.
		clock := b[0] >= 'A' && b[0] <= 'Z' && b[1] >= 'A' && b[1] <= 'Z' && (b[3] == 0 || b[3] >= '0' && b[3] <= 'Z')
		if a := netip.AddrFrom4([4]byte(b)); !clock && !plainAddress(a) {
			m.claim(span{s.from + at[2], s.from + at[3]}, Address, a.String(), func() string {
				b := m.fakeAddress(a).As4()
				return strings.ToUpper(hex.EncodeToString(b[:]))
			})
			if _, ok := m.addresses[a.String()]; !ok {
				m.addresses[a.String()] = address{Addr: a}
			}
		}
		if at[4] >= 0 && !clock {
			m.host(span{s.from + at[4], s.from + at[5]})
		}
	}
}

// sheet is a table whose first line names its columns.
func (m *masker) sheet(s span) {
	var head []string
	m.lines(s, func(l span) {
		cells := strings.Split(m.at(l), ",")
		if head == nil {
			if r, err := csv.NewReader(strings.NewReader(m.lower[l.from:l.to])).Read(); err == nil {
				for _, h := range r {
					head = append(head, strings.TrimSpace(h))
				}
			}
			return
		}
		at := l.from
		for i, c := range cells {
			if i < len(head) && head[i] == "serial" {
				m.serial(span{at, at + len(c)}, true)
			}
			at += len(c) + 1
		}
	})
}

// certificates learns the names in the certificates of a machine, which the text itself does not show.
func (m *masker) certificates(s span) {
	for rest := []byte(m.at(s)); ; {
		var b *pem.Block
		if b, rest = pem.Decode(rest); b == nil {
			return
		}
		c, err := x509.ParseCertificate(b.Bytes)
		if err != nil {
			continue
		}
		for _, n := range append([]string{c.Subject.CommonName}, c.DNSNames...) {
			if n = strings.TrimPrefix(n, "*."); strings.Contains(n, ".") && !publicDomain(strings.ToLower(n)) && !localDomains[strings.ToLower(n)] {
				m.learn(n, Name, "host")
			}
		}
	}
}

// standIn is a certificate in the place of another: of the same days, for names that are not theirs. That one runs
// out in a week is what somebody asks about, and it is only read from a certificate that can be read.
func (m *masker) standIn(was, line string) string {
	b, _ := pem.Decode([]byte("-----BEGIN CERTIFICATE-----" + strings.ReplaceAll(was, `\n`, "\n") + "-----END CERTIFICATE-----\n"))
	if b == nil {
		return ""
	}
	c, err := x509.ParseCertificate(b.Bytes)
	if err != nil {
		return ""
	}
	named := func(n pkix.Name) pkix.Name {
		var to pkix.Name
		if n.CommonName != "" {
			to.CommonName = m.renamed(n.CommonName)
		}
		for _, o := range n.Organization {
			to.Organization = append(to.Organization, m.renamed(o))
		}
		return to
	}
	key := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
	to := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: named(c.Subject), NotBefore: c.NotBefore, NotAfter: c.NotAfter, IsCA: c.IsCA, BasicConstraintsValid: c.BasicConstraintsValid, KeyUsage: c.KeyUsage, ExtKeyUsage: c.ExtKeyUsage}
	for _, n := range c.DNSNames {
		to.DNSNames = append(to.DNSNames, m.renamed(n))
	}
	for _, a := range c.IPAddresses {
		if ip, ok := netip.AddrFromSlice(a); ok {
			to.IPAddresses = append(to.IPAddresses, net.IP(m.fakeAddress(ip.Unmap()).AsSlice()))
		}
	}
	by := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: named(c.Issuer)}
	// A signature with this kind of key has nothing random in it.
	der, err := x509.CreateCertificate(rand.Reader, to, by, key.Public(), key)
	if err != nil {
		return ""
	}
	put := strings.TrimSuffix(strings.TrimPrefix(string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), "-----BEGIN CERTIFICATE-----"), "-----END CERTIFICATE-----\n")
	return strings.ReplaceAll(put, "\n", line)
}

// renamed is a name that stands alone: of a host, or of whom a certificate is.
func (m *masker) renamed(n string) string {
	if a, err := netip.ParseAddr(n); err == nil {
		return m.fakeAddress(a).String()
	}
	star := ""
	if rest, ok := strings.CutPrefix(n, "*."); ok {
		star, n = "*.", rest
	}
	low := strings.ToLower(n)
	host, domain, dots := strings.Cut(low, ".")
	switch {
	case everywhere[low] || localDomains[low] || publicDomain(low) || !m.ownWords(n):
		return star + n
	case !dots || !hostName(low):
		if w := m.words[low]; w != nil {
			return m.fakes.name(w.as, n)
		}
		return m.fakes.name("name", n)
	case star != "":
		return star + m.fakeDomain(low)
	}
	if !m.ownWords(host) && localDomains[domain] {
		return n
	}
	return m.fakes.name("host", host) + "." + m.fakeDomain(domain)
}
