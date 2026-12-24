package health

import (
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/signs"
)

// What the two logs of a machine say of its hardware. Each log is an issue of its own: the BMC knows of a power
// supply or a fault before the system starts, the kernel of what happened while it ran, and who looks after it reads
// the one or the other.

// maxDetail is as much of an entry's words as an issue has.
const maxDetail = 200

// logs makes an issue for each part that a log has an error of.
func (c *checker) logs() {
	type about struct{ source, kind, part string }
	found := map[about]*Issue{}
	var order []about
	for _, l := range c.in.Log {
		a := about{l.Source, l.Kind, l.Part}
		// One module goes by several names, and one BMC may use two of them.
		if i := slices.IndexFunc(order, func(b about) bool {
			return b.source == a.source && b.kind == a.kind && l.Kind == signs.Memory && signs.SameModule(b.part, a.part)
		}); i >= 0 {
			a = order[i]
		}
		i := found[a]
		if i == nil {
			code := BMCLog
			if l.Source == "os" {
				code = KernelLog
			}
			n := 0.0
			i = &Issue{Code: code, Subject: a.part, Value: &n}
			if i.Subject == "" {
				i.Subject = a.kind
			}
			if l.Source == "bmc" {
				i.Detail = cut(l.Message, maxDetail)
			}
			found[a] = i
			order = append(order, a)
		}
		*i.Value++
		if l.Level == signs.Critical {
			i.Level = Critical
		} else if i.Level == "" {
			i.Level = Warning
		}
	}
	for _, a := range order {
		c.add(*found[a])
	}
}

// cut is text of at most n bytes, ending at a character.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}

// identity is whether the BMC is that of the machine. What each says of the machine is held against the other: the
// serial number, the UUID, and the MAC of the BMC, which the machine can ask it for from inside. One of them alone may
// differ for a reason of the maker's (a node and its enclosure have serials of their own), and is no fault while
// anything agrees.
func (c *checker) identity() {
	var agree, differ int
	hold := func(a, b string, same func(a, b string) bool) {
		if a = strings.ToLower(strings.TrimSpace(a)); a == "" {
			return
		}
		if b = strings.ToLower(strings.TrimSpace(b)); b == "" {
			return
		}
		if same(a, b) {
			agree++
		} else {
			differ++
		}
	}
	str := func(key string) string {
		var s string
		c.read(key, &s)
		return s
	}
	serial := str("bmc.system.serial")
	hold(str("system.serial"), serial, func(a, b string) bool { return a == b })
	hold(str("system.uuid"), str("bmc.system.uuid"), sameUUID)
	hold(str("system.bmc_mac"), str("bmc.mac"), func(a, b string) bool { return a == b })
	// A port that both know settles it: the BMC lists some of the machine's ports, and not always all.
	own := map[string]bool{}
	for _, p := range c.rows("net.interfaces") {
		own[strings.ToLower(text(p, "mac"))], own[strings.ToLower(text(p, "permanent_mac"))] = true, true
	}
	delete(own, "")
	for _, n := range c.rows("bmc.nics") {
		if own[strings.ToLower(text(n, "mac"))] {
			agree++
		}
	}
	if agree == 0 && differ >= 2 {
		c.add(Issue{Code: OtherMachine, Subject: serial, Level: Critical, Detail: str("system.serial")})
	}
}

// sameUUID holds two UUIDs against each other. Firmware writes the first three parts of one in either order of its
// bytes, so that a tool may read them turned around.
func sameUUID(a, b string) bool {
	if a == b {
		return true
	}
	p := strings.Split(a, "-")
	if len(p) != 5 || len(p[0]) != 8 || len(p[1]) != 4 || len(p[2]) != 4 {
		return false
	}
	turn := func(s string) string {
		out := ""
		for i := len(s) - 2; i >= 0; i -= 2 {
			out += s[i : i+2]
		}
		return out
	}
	p[0], p[1], p[2] = turn(p[0]), turn(p[1]), turn(p[2])
	return strings.Join(p, "-") == b
}
