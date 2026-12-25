package importer

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The devices as other tools read them: an ssh_config file and an Ansible inventory. Both say
// where a device is and which hosts lead to it, and never a user, a key or a password: whoever
// uses the file signs in as themselves.

// hostAlias is a device's name as ssh and Ansible take a host's: letters, digits, dots, dashes
// and underscores. A space would part two names, and *, ? and ! make a pattern of it.
func hostAlias(name string) string {
	var b strings.Builder
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-.")
}

// host is a device one can sign in to, with the name it goes by in the file.
type host struct {
	*model.Device
	alias string
}

// hosts are the devices with a host address, each under a name of its own: ssh takes the first of
// two entries of one name, and Ansible makes one host of them.
func hosts(devs []model.Device) []host {
	var out []host
	used := map[string]bool{}
	// Where to go on counting for a name: from 2 each time, 5,000 devices of one name took
	// 12 million looks.
	next := map[string]int{}
	for i := range devs {
		d := &devs[i]
		// An address is checked when it is stored. Looked at here too, as a database may come from
		// elsewhere, and a line end in one would write a line of its own into the file.
		if d.HostIP == nil || !model.CleanIP(*d.HostIP) {
			continue
		}
		base := hostAlias(d.Name)
		if base == "" {
			base = "device-" + strconv.FormatInt(d.ID, 10)
		}
		alias := base
		key := strings.ToLower(base)
		for n := max(next[key], 2); used[strings.ToLower(alias)]; n++ {
			alias = base + "-" + strconv.Itoa(n)
			next[key] = n + 1
		}
		used[strings.ToLower(alias)] = true
		out = append(out, host{d, alias})
	}
	return out
}

// jumps is the hosts of an access path as ssh's ProxyJump names them, or "" when one of them has
// a name that has no place there. Of one that begins at a gateway the hosts are reached from there alone.
func jumps(p *model.AccessPath) string {
	if p == nil || p.GatewayID != nil {
		return ""
	}
	var out []string
	for _, h := range p.Hops {
		name := h.Host
		if !model.CleanHost(name) {
			return ""
		}
		if ip, err := netip.ParseAddr(name); err == nil {
			if ip.Is6() {
				name = "[" + name + "]"
			}
		} else if hostAlias(name) != name {
			return ""
		}
		if h.Port != 0 && h.Port != 22 {
			name += ":" + strconv.FormatInt(h.Port, 10)
		}
		out = append(out, name)
	}
	return strings.Join(out, ",")
}

// through is the access path a device is reached by, or nil when it is reached straight.
func through(d *model.Device, paths map[int64]*model.AccessPath) *model.AccessPath {
	if d.AccessPathID == nil {
		return nil
	}
	return paths[*d.AccessPathID]
}

// WriteSSHConfig writes an ssh_config with an entry for each device that has a host address, for
// an Include in ~/.ssh/config.
func WriteSSHConfig(w io.Writer, devs []model.Device, paths map[int64]*model.AccessPath, now time.Time) error {
	b := bufio.NewWriter(w)
	fmt.Fprintf(b, "# Written by dcimsum, %s. Name it in an Include line of ~/.ssh/config.\n", now.UTC().Format("2006-01-02 15:04 UTC"))
	for _, h := range hosts(devs) {
		fmt.Fprintf(b, "\nHost %s\n  HostName %s\n", h.alias, *h.HostIP)
		if h.SSHPort != 0 && h.SSHPort != 22 {
			fmt.Fprintf(b, "  Port %d\n", h.SSHPort)
		}
		if p := through(h.Device, paths); p != nil {
			if j := jumps(p); j != "" {
				fmt.Fprintf(b, "  ProxyJump %s\n", j)
			}
			if p.GatewayID != nil {
				b.WriteString("  # dcimsum reaches it through a gateway, which ssh does not go through.\n")
			}
		}
	}
	return b.Flush()
}

// groupName is the name of an Ansible group: what it groups by and the value, in lower case, with
// an underscore for everything that a variable's name may not have. Ansible takes letters of any
// script.
func groupName(by, value string) string {
	b := []rune(by + "_")
	for _, r := range strings.ToLower(value) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b = append(b, r)
		} else if b[len(b)-1] != '_' {
			b = append(b, '_')
		}
	}
	return strings.TrimRight(string(b), "_")
}

// yamlText is text as a YAML value. JSON's quoted strings are YAML's too, so nothing in a name can
// be read as anything but text.
func yamlText(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// plainText is text that Ansible leaves as it is. Without the tag it fills in every {{ }} of a
// variable, on the machine that runs the playbook: a device's name could have it run a command.
func plainText(s string) string { return "!unsafe " + yamlText(s) }

// WriteAnsible writes an Ansible inventory in YAML: the devices with a host address, with where
// they stand as variables, and a group for each kind, role, status, room, rack and tag.
func WriteAnsible(w io.Writer, devs []model.Device, paths map[int64]*model.AccessPath, now time.Time) error {
	b := bufio.NewWriter(w)
	fmt.Fprintf(b, "# Written by dcimsum, %s.\n", now.UTC().Format("2006-01-02 15:04 UTC"))
	list := hosts(devs)
	if len(list) == 0 {
		// An empty "hosts:" is nothing, where Ansible wants a list of hosts.
		b.WriteString("all:\n  hosts: {}\n")
		return b.Flush()
	}
	b.WriteString("all:\n  hosts:\n")
	groups := map[string][]string{}
	for _, h := range list {
		fmt.Fprintf(b, "    %s:\n      ansible_host: %s\n", yamlText(h.alias), yamlText(*h.HostIP))
		if h.SSHPort != 0 && h.SSHPort != 22 {
			fmt.Fprintf(b, "      ansible_port: %d\n", h.SSHPort)
		}
		if j := jumps(through(h.Device, paths)); j != "" {
			fmt.Fprintf(b, "      ansible_ssh_common_args: %s\n", yamlText("-o ProxyJump="+j))
		}
		// Of one behind a gateway Ansible knows no way by itself, and a playbook may leave it out by this.
		gateway := ""
		if p := through(h.Device, paths); p != nil {
			gateway = p.GatewayName
		}
		for _, v := range [][2]string{{"dcimsum_name", h.Name}, {"dcimsum_gateway", gateway}, {"dcimsum_room", h.RoomName}, {"dcimsum_rack", h.RackName}, {"dcimsum_serial", h.RecordedSerial}} {
			// The name only when the host goes by another.
			if v[1] != "" && (v[0] != "dcimsum_name" || v[1] != h.alias) {
				fmt.Fprintf(b, "      %s: %s\n", v[0], plainText(v[1]))
			}
		}
		if h.PositionU != nil {
			fmt.Fprintf(b, "      dcimsum_unit: %d\n", *h.PositionU)
		}
		in := []string{groupName("kind", h.Kind), groupName("status", h.Status)}
		if h.RoleName != "" {
			in = append(in, groupName("role", h.RoleName))
		}
		if h.RoomName != "" {
			in = append(in, groupName("room", h.RoomName))
			// Every room has its own A01: a rack's group is named with its room.
			in = append(in, groupName("rack", h.RoomName+"_"+h.RackName))
		}
		for _, t := range h.Tags {
			in = append(in, groupName("tag", t))
		}
		for _, g := range slices.Compact(in) {
			if !slices.Contains(groups[g], h.alias) {
				groups[g] = append(groups[g], h.alias)
			}
		}
	}
	b.WriteString("  children:\n")
	names := make([]string, 0, len(groups))
	for g := range groups {
		names = append(names, g)
	}
	slices.Sort(names)
	for _, g := range names {
		fmt.Fprintf(b, "    %s:\n      hosts:\n", g)
		for _, a := range groups[g] {
			fmt.Fprintf(b, "        %s:\n", yamlText(a))
		}
	}
	return b.Flush()
}
