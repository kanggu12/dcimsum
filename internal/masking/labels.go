package masking

import (
	"net/netip"
	"regexp"
	"strings"
	"unicode/utf8"
)

// What the text itself names: "Serial Number:", "contact=", "for user".

// labelled are the labels without the signs between their words, and what comes behind each.
var labelled = func() map[string]string {
	all := map[string]string{}
	for as, l := range map[string]string{
		"serial": "serial serialnumber serialnum serialno serialnr sn",
		// Somebody stuck it on: any word can be on it.
		"tag":  "servicetag expressservicecode assettag assetnumber assetno assetid",
		"host": "hostname sysname systemname nodename computername servername dnsname fqdn",
		// A host may stand there, or a word of the program.
		"peer":   "host server peer rhost remotehost relay relayhost master primary upstream target destination dst src source client",
		"place":  "syslocation physicallocation location room rack building site datacenter datacentre campus addressline street city",
		"person": "syscontact contact contactname owner author maintainer responsible createdby installedby",
		"user":   "username loginname accountname logname ruser",
		// "User : MD5" is a table of what users may do.
		"user=": "user account binddn",
		"dn=":   "cn ou dc uid o",
		"secret": "pwd passcode community credential credentials psk pincode licensekey apikey accesskey authkey privkey privatekey secretkey sharedkey encryptionkey sessionkey masterkey clientkey wepkey wpakey " +
			"authpass privpass communitystring communityvalue passwordhash secrethash",
	} {
		for _, w := range strings.Fields(l) {
			all[w] = as
		}
	}
	return all
}()

// label is what the words before a sign say of what comes behind it.
func (m *masker) label(at int) string {
	i := at
	for i > 0 && (m.lower[i-1] == ' ' || m.lower[i-1] == '\t') {
		i--
	}
	if i > 0 && (m.lower[i-1] == '"' || m.lower[i-1] == '\'') {
		i--
		if i > 0 && m.lower[i-1] == '\\' {
			i--
		}
	}
	joined, as := "", ""
	for n := 0; n < 4 && i > 0; n++ {
		end := i
		for i > 0 && (letter(m.lower[i-1]) || digit(m.lower[i-1])) {
			i--
		}
		w := m.lower[i:end]
		if w == "" {
			break
		}
		if i > 0 && m.lower[i-1] == '\\' && len(w) > 1 && strings.IndexByte("nrtbf", w[0]) >= 0 {
			w = w[1:]
		}
		joined = w + joined
		if found := labelled[joined]; found != "" {
			as = found
		}
		if n == 0 && as == "" {
			for _, end := range []string{"password", "passwd", "passphrase", "secret", "token"} {
				if strings.HasSuffix(w, end) {
					as = "secret"
				}
			}
		}
		if i == 0 || strings.IndexByte(" _-/.", m.lower[i-1]) < 0 {
			break
		}
		i--
	}
	return as
}

// phrases are what is said of hosts, of people and of secrets without a sign, by the word that each begins with.
var phrases = func() map[string][]phrase {
	all := map[string][]phrase{}
	const (
		host = `["'(]?([a-z0-9][a-z0-9._-]*)`
		user = `["'(\[]?([a-z0-9._\\@$-]+)`
		word = `["']?([^\s"'\\]+)`
	)
	add := func(as, begins, rest string) {
		for _, w := range strings.Fields(begins) {
			all[w] = append(all[w], phrase{as, regexp.MustCompile(`^` + w + rest)})
		}
	}
	add("peer", "server host hostname from neighbor neighbour", `[ \t]+`+host)
	add("peer", "connected connecting", ` to `+host)
	add("peer", "lost", ` contact with `+host)
	add("user", "user username account", `(?: name)?[ \t]+`+user)
	add("user", "logged login", `(?: (?:in|out|on|off))?(?: (?:using|as|by|for))? `+user)
	add("user", "publickey password session", ` for (?:invalid user |user )?`+user)
	add("user", "authenticated", ` as `+user)
	add("user", "su", ` to `+user)
	add("secret", "password passwd passphrase token secret community pass pw key apikey", `[ \t]+(?:\d[ \t]+)?`+word)
	add("secret", "identified", ` by `+word)
	add("bearer", "bearer basic digest", `[ \t]+([a-z0-9+/._=-]{8,})`)
	// Whose table of cron it is.
	add("owner", "crontabs", `/`+user)
	add("owner", "spool", `/cron/(?:tabs/)?`+user)
	add("serial", "s", `/n[ \t]*[:=#]?[ \t]*([a-z0-9][a-z0-9/_-]*)`)
	return all
}()

type phrase struct {
	as string
	re *regexp.Regexp
}

// labels finds what follows a name for it.
func (m *masker) labels() {
	t := m.lower
	for i := 0; i < len(t); i++ {
		if t[i] != ':' && t[i] != '=' || i == 0 || t[i-1] == ':' {
			continue
		}
		as := m.label(i)
		if t[i] == '=' && (as == "user=" || as == "dn=") {
			as = as[:len(as)-1]
		}
		at := i + 1
		for at < len(t) && (t[at] == ' ' || t[at] == '\t') {
			at++
		}
		switch as {
		case "serial":
			m.serial(m.value(at, true), false)
		case "tag":
			m.serial(m.value(at, true), true)
		case "host":
			m.host(m.value(at, false))
		case "peer":
			m.maybeHost(m.value(at, false))
		case "place", "person":
			m.called(m.value(at, true), as)
		case "user":
			m.maybePerson(m.value(at, false))
		case "dn":
			m.strict(m.value(at, false), "name")
		case "secret":
			s := m.value(at, false)
			if strings.HasSuffix(t[:i], "\npasswd") && plainWords[t[s.from:s.to]] {
				// The line of nsswitch.conf.
				continue
			}
			m.secret(s)
		}
	}
	words(t, func(w span) {
		for _, p := range phrases[t[w.from:w.to]] {
			at := p.re.FindStringSubmatchIndex(t[w.from:min(w.to+240, len(t))])
			if at == nil {
				continue
			}
			s := span{w.from + at[2], w.from + at[3]}
			switch v := strings.Trim(m.at(s), ":=.,;()"); p.as {
			case "peer":
				m.maybeHost(s)
			case "user":
				m.maybePerson(s)
			case "owner":
				// The folders of cron stand where its files do.
				if v != "crontabs" && v != "tabs" && v != "lastrun" && v != "atjobs" {
					m.person(s)
				}
			case "serial":
				m.serial(s, false)
			case "bearer":
				if !common(v) {
					m.secret(s)
				}
			case "secret":
				if v != "" && !common(v) && count(v)+len(v) > 3 && (w.from > 0 && t[w.from-1] == '-' || t[w.from:w.to] != "key") {
					m.secret(s)
				}
			}
		}
	})
	// The export of a file server (nas:/vol), and a share (//nas/share).
	for i := 1; i+2 < len(t); i++ {
		if t[i] == ':' && t[i+1] == '/' && t[i+2] != '/' {
			from := i
			for from > 0 && (alnum(t[from-1]) || strings.IndexByte("._-", t[from-1]) >= 0) {
				from--
			}
			if from < i && (from == 0 || strings.IndexByte(" \t\n\"'=,", t[from-1]) >= 0) && alnum(t[i+2]) && !letterless(t[from:i]) && !everywhere[t[from:i]] {
				m.host(span{from, i})
			}
		}
		if (t[i-1] == '/' && t[i] == '/' || t[i-1] == '\\' && t[i] == '\\') && alnum(t[i+1]) && (i < 2 || strings.IndexByte(" \t\n\"'=,", t[i-2]) >= 0) {
			to := i + 1
			for to < len(t) && (alnum(t[to]) || strings.IndexByte("._-", t[to]) >= 0) {
				to++
			}
			if to < len(t) && t[to] == t[i] {
				m.maybeHost(span{i + 1, to})
			}
		}
	}
}

// value is what stands behind a label: all that is in quotation marks, or a word. With several it is as many words as
// follow with one space between, if they are not labels again.
func (m *masker) value(at int, several bool) span {
	s := span{at, at}
	t := m.text
	quote := byte(0)
	if at < len(t) && t[at] == '\\' && at+1 < len(t) && t[at+1] == '"' {
		// A string in a string.
		s, quote = span{at + 2, at + 2}, '\\'
	} else if at < len(t) && (t[at] == '"' || t[at] == '\'') {
		s, quote = span{at + 1, at + 1}, t[at]
	}
	if quote != 0 {
		for s.to < len(t) && t[s.to] != quote && t[s.to] != '\n' {
			s.to++
		}
		return s
	}
	word := func(from int) int {
		for from < len(t) && strings.IndexByte(" \t\r\n,;\"'<>|(){}[]\\", t[from]) < 0 {
			from++
		}
		return from
	}
	s.to = word(at)
	if !several || s.to == s.from {
		return s
	}
	end := s.to
	for n := 0; n < 5 && end+1 < len(t) && t[end] == ' ' && t[end+1] != ' '; n++ {
		next := word(end + 1)
		if next == end+1 || strings.ContainsAny(t[end:next], ":=") {
			// "SN: 5A12 MN: AP89": the last word before the next label is that label.
			return s
		}
		end = next
	}
	s.to = end
	return s
}

// serial claims a serial number, or another number by which one machine is known. It is sure where the place can hold
// nothing else; "Serial: enabled" is about a line.
func (m *masker) serial(s span, sure bool) {
	was := strings.TrimSpace(m.at(s))
	if was == "" || nothing(was) || m.keep[strings.ToLower(was)] || m.inFixed(s) {
		return
	}
	s.from += strings.Index(m.at(s), was)
	s.to = s.from + len(was)
	if letterless(was) && count(was) == 0 || strings.ContainsAny(was, "{}[]") {
		return
	}
	plain := count(was) == 0 && !sure
	for _, p := range strings.FieldsFunc(was, func(r rune) bool { return r == ' ' || r == '-' || r == '_' || r == '/' || r == '.' }) {
		plain = plain && common(p)
	}
	if plain {
		return
	}
	bare := strings.ToLower(strings.NewReplacer("-", "", ":", "").Replace(was))
	if hexed := strings.Trim(bare, "0123456789abcdef") == ""; hexed && (len(bare) == 32 || len(bare) == 12 && strings.ContainsAny(was, ":-")) {
		// It is told by its shape, and is the same wherever that stands.
		kind := ID
		if len(bare) == 12 {
			kind = MAC
		}
		m.digits(s, kind, bare)
		return
	}
	m.learn(was, Serial, "")
	m.claim(s, Serial, strings.ToLower(was), func() string { return m.serialFake(was) })
}

// secret claims a password or a key.
func (m *masker) secret(s span) {
	was := m.at(s)
	if was == "" || nothing(was) || strings.Trim(was, "*x.") == "" || m.inFixed(s) {
		return
	}
	m.claim(s, Secret, was, func() string { return hidden })
}

// called claims all of a value that somebody wrote, if there is a word in it that is not everywhere, or a name with a
// number.
func (m *masker) called(s span, as string) {
	was := strings.TrimSpace(m.at(s))
	if was == "" || nothing(was) || everywhere[strings.ToLower(was)] || m.keep[strings.ToLower(was)] || m.inFixed(s) || !m.ownWords(was) && !numberedName(was) {
		return
	}
	s.from += strings.Index(m.at(s), was)
	s.to = s.from + len(was)
	m.learn(was, Name, as)
	m.claim(s, Name, strings.ToLower(was), func() string { return m.fakes.name(as, was) })
}

// ownWords is whether there is a word in a text that is not one that any machine may print.
func (m *masker) ownWords(t string) bool {
	own := false
	words(t, func(s span) { own = own || !m.usual(t[s.from:s.to]) })
	return own || strings.ContainsFunc(t, func(r rune) bool { return r >= utf8.RuneSelf })
}

// usual is whether a word says nothing of whose it is.
func (m *masker) usual(w string) bool {
	if len(w) < 3 || common(w) || everywhere[strings.ToLower(w)] || m.keep[strings.ToLower(w)] || partName.MatchString(w) || count(w) == len(w) {
		return true
	}
	// NetworkManager, ServerAliveInterval.
	from := 0
	for i := 1; i <= len(w); i++ {
		if i < len(w) && !(w[i] >= 'A' && w[i] <= 'Z' && (w[i-1] >= 'a' || i+1 < len(w) && w[i+1] >= 'a')) {
			continue
		}
		if p := w[from:i]; len(p) > 2 && !common(p) {
			return false
		}
		from = i
	}
	return w != strings.ToLower(w) && w != strings.ToUpper(w)
}

// partName are the names that a machine gives to its own interfaces and disks.
var partName = regexp.MustCompile(`^(?:(?:en|wl|ww|ib)(?:[Ppsfdunovcibw]+\d+)+|(?:veth|cali|tap|lxc|vnet|tunl|br|cilium|lxdbr|vlan|bond|team|eth|ib|sr|sit|gre|erspan|ip6?tnl|ip6gre)[0-9a-f]*|nvme\d+(?:c\d+)?n\d+(?:p\d+)?|(?:mlx|hfi|bnxt|irdma|rocep?|ibp)[0-9a-z]*|mmcblk\d+(?:p\d+)?|(?:sd|hd|vd|xvd|dasd)[a-z]{1,3}\d*|md\d+(?:p\d+)?|0x[0-9a-f]+|v?\d+(?:rc|p|b|a|el|fc|deb|u|r|gb|mb|kb|gib|mib|kib|tb|tib|ms|us|ns|s|m|h|d|x)\d*|el\d+|fc\d+|deb\d+u?\d*|cp\d+|py\d*)$`)

// numberedName is whether a text has a word with a number that is no part of the machine: srv12, and not Outlet 3 nor
// Port-Channel1.
func numberedName(t string) bool {
	for _, at := range numbering.FindAllStringSubmatch(strings.ToLower(t), -1) {
		if stem := at[1]; len(stem) > 1 && (stem == "gpu" || !ownPart(stem+at[2]) && !factoryNames[stem]) {
			return true
		}
	}
	return false
}

var numbering = regexp.MustCompile(`([a-z]+)[-_]?(\d+)`)

// factoryNames are what the maker of a PDU, of a switch or of a sensor numbers.
var factoryNames = set("channel crac crah ups pdu ats cooler chiller lcp cmc rpp ethernet management loopback tunnel port outlet inlet phase line breaker circuit sensor temperature humidity temp hum door input output section segment unit module stack member rack row cabinet branch bank group zone probe fan psu relay contact version rev type class drive disk array controller enclosure adapter node")

// ownPart is whether a word is the name of an interface, a disk or a processor of the machine itself.
func ownPart(w string) bool {
	low := strings.ToLower(w)
	return partName.MatchString(low) || numberedParts[strings.TrimRight(low, "0123456789")] && low != strings.TrimRight(low, "0123456789")
}

// words gives the words of a text: runs of letters and digits, without the letter of an escape.
func words(t string, f func(span)) {
	for i := 0; i < len(t); i++ {
		if !alnum(t[i]) {
			continue
		}
		s := span{i, i}
		if i > 0 && t[i-1] == '\\' && strings.IndexByte("nrtbf", t[i]) >= 0 {
			s.from++
		}
		for i < len(t) && alnum(t[i]) {
			i++
		}
		if s.to = i; s.to > s.from {
			f(s)
		}
	}
}

// strict claims every word of what people wrote themselves that is not one that any machine has.
func (m *masker) strict(s span, as string) {
	t := m.at(s)
	words(t, func(w span) {
		was := t[w.from:w.to]
		if m.usual(was) {
			return
		}
		if w.from > 1 && t[w.from-1] == '-' && (t[w.from-2] == '-' || t[w.from-2] == ' ') {
			// The name of an option.
			return
		}
		m.claim(span{s.from + w.from, s.from + w.to}, Name, strings.ToLower(was), func() string { return m.fakes.name(as, was) })
	})
}

// maybeHost claims what may be the name of a host: not a word that any machine has.
func (m *masker) maybeHost(s span) {
	was := m.at(s)
	if m.inFixed(s) || everywhere[strings.ToLower(was)] || strings.ContainsAny(was, "/=@%$") {
		return
	}
	low := strings.ToLower(strings.TrimRight(was, ".,;:"))
	if _, err := netip.ParseAddr(strings.Trim(low, "[]")); err != nil {
		stem := strings.TrimRight(low, "0123456789")
		// nas3 is a host, cpu3 is not.
		switch dots := strings.Contains(low, "."); {
		case dots && !m.isHost(low), letterless(low), len(low) < 3:
			return
		case !dots && !m.ownWords(low) && (len(stem) < 3 || !numberedName(low)):
			return
		}
	}
	m.host(s)
}

func (m *masker) maybePerson(s span) {
	was := m.at(s)
	if m.inFixed(s) || strings.ContainsAny(was, "/=%$:") {
		return
	}
	if i := strings.LastIndexByte(was, '\\'); i >= 0 {
		// ACME\jdoe
		m.strict(span{s.from, s.from + i}, "name")
		s.from += i + 1
		was = m.at(s)
	}
	was = strings.Trim(was, "._-")
	if at := strings.Index(m.at(s), was); at > 0 {
		s.from += at
	}
	s.to = s.from + len(was)
	if !m.ownWords(was) || strings.Contains(was, "@") {
		return
	}
	m.person(s)
}
