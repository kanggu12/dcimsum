package masking

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// JSON, read where it stands: a document is masked without writing it anew, and one that was cut off is as well.

// leaf is a value of a document, or a key.
type leaf struct {
	// path are the keys that lead to it, in small letters; the last is its own. A list has none.
	path []string
	at   span
	// quoted is a text; else it is a number.
	quoted bool
	// isKey is a key itself, below path.
	isKey bool
}

func (l leaf) key() string {
	if len(l.path) == 0 {
		return ""
	}
	return l.path[len(l.path)-1]
}

// under is whether one of the keys that lead there is one of these.
func (l leaf) under(keys ...string) bool {
	// No document of a machine is deeper, and one that is made so must not take the square of its length.
	for _, p := range l.path[max(0, len(l.path)-32):] {
		for _, k := range keys {
			if p == k {
				return true
			}
		}
	}
	return false
}

// document gives every key and value to a rule.
func (m *masker) document(s span, rule func(leaf)) {
	type level struct {
		list bool
		deep int
	}
	var levels []level
	var path []string
	t := m.text[:s.to]
	awaits := false // a key comes
	for i := s.from; i < len(t); i++ {
		switch c := t[i]; {
		case c == '{' || c == '[':
			levels = append(levels, level{c == '[', len(path)})
			awaits = c == '{'
		case c == '}' || c == ']':
			if len(levels) > 0 {
				path = path[:min(levels[len(levels)-1].deep, len(path))]
				levels = levels[:len(levels)-1]
			}
			awaits = false
		case c == ',':
			if n := len(levels); n > 0 {
				path = path[:min(levels[n-1].deep, len(path))]
				awaits = !levels[n-1].list
			}
		case c == ':':
			awaits = false
		case c == '"':
			m.tick()
			from := i + 1
			for i++; i < len(t) && t[i] != '"'; i++ {
				if t[i] == '\\' {
					i++
				}
			}
			at := span{from, min(i, len(t))}
			if !awaits {
				rule(leaf{path: path, at: at, quoted: true})
				continue
			}
			rule(leaf{path: path, at: at, quoted: true, isKey: true})
			path = append(path, plainKey(m.at(at)))
		case digit(c) || c == '-':
			from := i
			for i < len(t) && (alnum(t[i]) || strings.IndexByte("+-.", t[i]) >= 0) {
				i++
			}
			rule(leaf{path: path, at: span{from, i}})
			i--
		}
	}
}

// plainKey is a key without the signs that makers put into it: "Serial Number", serial_number and SerialNumber.
func plainKey(k string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '_' || r == '-' || r == '.' {
			return -1
		}
		return r
	}, strings.ToLower(k))
}

var (
	idKeys     = set("uuid guid wwn wwid eui64 nguid durablename sasaddress wwpn wwnn serviceidentification partuuid ptuuid deviceid2 nqn nodeguid portguid systemguid globaluniqueid")
	hostKeys   = set("serverfullyqualified hostname fqdn systemname dnsname dnsracname dnsbmcname nodename sysname computername ntpservers ntpserver nameservers staticnameservers serveraddress serveraddresses serviceaddresses destination remoteserver syslogservers hostnames remotehost")
	domainKeys = set("domainname dnsdomainname domain searchdomains dnssearch")
	userKeys   = set("username createdby useridentifier accountname loginname")
	peopleKeys = set("contactname contact owner syscontact assignedto responsible")
	placeKeys  = set("syslocation physicallocation contactinfo locationinfo info building room floor city street rack row datacenter datacentername roomname rackname aisle aislename")
	secretKeys = set("pass pincode apikey accesskey authkey privkey licensekey keystring sharedkey presharedkey sessionkey masterkey")
	// What the names of secrets end in, whatever is in front: RootPwd, ReadCommunities, SNMPAuthenticationKey.
	secretEnds = strings.Fields("password passwords passwd pwd passphrase secret token authenticationkey encryptionkey privacykey privatekey privatekeypem secretkey community communities communitystring communitystrings communityname communitynames communityvalue")
	numberKeys = set("latitude longitude altitudemeters")
)

// resource is the rule for the documents of a BMC, and of the tools that print JSON.
func (m *masker) resource(l leaf) {
	k := l.key()
	if l.isKey || k == "" {
		return
	}
	if !l.quoted {
		switch {
		case serialKey(k):
			m.serial(l.at, true)
		case secretKey(k):
			m.secret(l.at)
		case numberKeys[k]:
			m.claim(l.at, Name, m.at(l.at), func() string { return "0" })
		}
		return
	}
	switch {
	case serialKey(k):
		m.serial(l.at, true)
	case idKeys[k]:
		m.identifier(l.at)
	case l.under("partlocation"):
		// Where in the machine a part is.
	case k == "rackunits" || k == "rackoffsetunits":
		// OpenU or EIA_310.
	case l.under("postaladdress", "physicaladdress", "placement", "contacts"):
		m.whole(l.at, "place")
	case hostKeys[k]:
		m.host(l.at)
	case domainKeys[k]:
		if low := m.lower[l.at.from:l.at.to]; strings.Contains(low, ".") {
			m.domain(low)
			m.claim(l.at, Name, low, func() string { return m.fakeDomain(low) })
		} else {
			m.called(l.at, "name")
		}
	case userKeys[k]:
		m.person(l.at)
	case peopleKeys[k]:
		m.called(l.at, "person")
	case placeKeys[k] && l.under("location", "placement", "chassis", "body"), placeKeys[k] && k != "info":
		m.called(l.at, "place")
	case secretKey(k):
		m.secret(l.at)
	case k == "phonenumber" || k == "faxnumber":
		m.claim(l.at, Contact, m.at(l.at), func() string { return "000 0000" })
	case k == "sku" && serviceTag(m.at(l.at)):
		// Dell gives its service tag as the SKU.
		m.serial(l.at, true)
	case k == "volumename" || k == "displayname" || k == "vdname" || k == "ifalias" || k == "alias":
		m.strict(l.at, "name")
	case k == "inquirydata":
		m.serial(l.at, true)
	}
}

// secretKey is whether a key is that of a password, of a community or of another secret.
func secretKey(k string) bool {
	if secretKeys[k] {
		return true
	}
	for _, end := range secretEnds {
		if strings.HasSuffix(k, end) {
			return true
		}
	}
	return false
}

// answers is the rule for the log of a BMC's answers. The name of a whole machine is often one that people gave it, and
// there it is not known by its key alone: every fan has a Name as well.
func (m *masker) answers() func(leaf) {
	top := false
	return func(l leaf) {
		if n := len(l.path); !l.isKey && l.quoted && n >= 2 {
			switch k := l.key(); {
			case k == "uri" && n == 2:
				// /redfish/v1/Systems/1, and what was asked for with all of its members.
				path, _, _ := strings.Cut(strings.Trim(m.lower[l.at.from:l.at.to], "/"), "?")
				p := strings.Split(path, "/")
				top = len(p) >= 3 && len(p) <= 4 && (p[2] == "systems" || p[2] == "chassis" || p[2] == "managers")
			case top && (k == "name" || k == "description" || k == "id") && l.path[1] == "body" && (n == 3 || n == 4 && l.path[2] == "members"):
				if was := m.at(l.at); k == "id" && code.MatchString(was) && count(was) > 1 {
					// Many number a system by its serial number, and then both are replaced by the same.
					m.serial(l.at, true)
				} else if k != "description" && single.MatchString(was) && !m.keep[strings.ToLower(was)] && !ownPart(was) {
					m.whole(l.at, "host")
				} else {
					m.called(l.at, "name")
				}
				return
			}
		}
		if !l.isKey && l.quoted && l.key() == "description" {
			// Of a port it is what somebody wrote about it.
			m.unknown(l.at)
		}
		m.resource(l)
	}
}

// code is a run of capital letters and digits, as a serial number is one.
var code = regexp.MustCompile(`^[A-Z0-9]{6,}$`)

// single is one word with a long number behind it, as WebFrontEnd483. The parts of a machine have shorter ones.
var single = regexp.MustCompile(`^[A-Za-z][A-Za-z_-]*[A-Za-z][_-]?\d{3,}$`)

// whole claims a value whatever its words are: a place is told by them.
func (m *masker) whole(s span, as string) {
	was := m.at(s)
	if nothing(was) || m.inFixed(s) {
		return
	}
	m.learn(was, Name, as)
	m.claim(s, Name, strings.ToLower(was), func() string { return m.fakes.name(as, was) })
}

func serialKey(k string) bool {
	if strings.Contains(k, "servicetag") || strings.Contains(k, "assettag") || strings.Contains(k, "servicecode") || k == "sn" || k == "nodeid" || k == "ppin" || k == "protectedidentificationnumber" || k == "tagnumber" {
		return true
	}
	i := strings.Index(k, "serial")
	if i < 0 {
		return false
	}
	switch rest := k[i+len("serial"):]; rest {
	case "", "number", "no", "num", "numbers", "nr":
		return true
	}
	return false
}

// serviceTag is seven letters and digits, some of each.
func serviceTag(v string) bool {
	if len(v) != 7 || v != strings.ToUpper(v) {
		return false
	}
	n := count(v)
	return n > 0 && n < 7 && strings.IndexFunc(v, func(r rune) bool { return r >= utf8.RuneSelf || !alnum(byte(r)) }) < 0
}

// identifier claims a number that one part alone has. Most are known by their shape; this is for the others.
func (m *masker) identifier(s span) {
	was := m.at(s)
	low := strings.ToLower(was)
	if nothing(was) || nothing(strings.TrimPrefix(low, "0x")) || m.inFixed(s) {
		return
	}
	if len(was) > 36 && m.uuidAt(s.to-36) {
		// GPU-, and then a UUID, which is known by its shape.
		return
	}
	bare := strings.NewReplacer("-", "", ":", "", "0x", "", " ", "").Replace(low)
	if strings.Trim(bare, "0123456789abcdef") == "" && (len(bare) == 12 || len(bare) == 16 || len(bare) == 32) {
		if strings.HasPrefix(low, "0x") {
			s.from += 2
		}
		m.digits(s, ID, bare)
		return
	}
	if count(was) == 0 && common(was) {
		return
	}
	// nqn.2014-08.org.nvmexpress:uuid:..., t10.ATA_____MODEL___SERIAL: what is a word in it stays.
	if len(was) > 40 || strings.ContainsAny(was, " :") {
		m.strict(s, "name")
		return
	}
	m.claim(s, ID, low, func() string { return m.fakes.serial(was) })
}

// unescape writes the letters that a JSON string has as numbers as they are, and the slash.
func unescape(t string) string {
	if !strings.Contains(t, `\u`) && !strings.Contains(t, `\/`) {
		return t
	}
	var b strings.Builder
	for i := 0; i < len(t); i++ {
		if t[i] != '\\' || i+1 >= len(t) {
			b.WriteByte(t[i])
			continue
		}
		switch t[i+1] {
		case '/':
			b.WriteByte('/')
			i++
			continue
		case 'u':
			r, long := escaped(t[i:])
			// What JSON must write as a number stays one.
			if long > 0 && r >= ' ' && r != '"' && r != '\\' && r != utf8.RuneError {
				b.WriteRune(r)
				i += long - 1
				continue
			}
		}
		// The byte behind belongs to this one, also if it is another backslash.
		b.WriteString(t[i : i+2])
		i++
	}
	return b.String()
}

// escaped is the letter of \u0041, or of two of them, and how long it is written.
func escaped(t string) (rune, int) {
	one := func(t string) (rune, bool) {
		if len(t) < 6 || t[0] != '\\' || t[1] != 'u' {
			return 0, false
		}
		v, err := strconv.ParseUint(t[2:6], 16, 16)
		return rune(v), err == nil
	}
	r, ok := one(t)
	if !ok {
		return 0, 0
	}
	if !utf16.IsSurrogate(r) {
		return r, 6
	}
	if low, ok := one(t[6:]); ok {
		return utf16.DecodeRune(r, low), 12
	}
	return 0, 0
}
