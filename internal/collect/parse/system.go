package parse

import (
	"regexp"
	"strings"
)

// parseMeta reads how the probe ran: whether root was reachable.
func parseMeta(r *run) {
	switch v := r.meta["root"]; v {
	case "root", "sudo", "refused", "none":
		r.set("ssh.sudo", v)
	default:
		// No probe section: the output is not the probe's at all.
		r.miss(Failed, true, "ssh.sudo")
	}
	r.res.SudoUsed = r.meta["root"] == "sudo"
}

// parseHostname reads /proc/sys/kernel/hostname.
func parseHostname(r *run) {
	if s, ok := r.ok("hostname"); ok && trimmed(s.Out) != "" {
		r.set("os.hostname", trimmed(s.Out))
		return
	}
	r.fail([]string{"os.hostname"}, "hostname")
}

// parseFQDN reads hostname -f. A resolver that does not know the name is not a fault of the run.
func parseFQDN(r *run) {
	if s, ok := r.ok("fqdn"); ok {
		v := trimmed(s.Out)
		// One word, no message: "hostname: Name or service not known" is not a name.
		if v != "" && !strings.ContainsAny(v, " \t\n:") {
			r.set("os.fqdn", v)
			return
		}
	}
	reason, _ := r.why("fqdn")
	r.miss(reason, false, "os.fqdn")
}

// parseOSRelease reads /etc/os-release.
func parseOSRelease(r *run) {
	keys := []string{"os.name", "os.id", "os.version"}
	s, ok := r.ok("os-release")
	if !ok {
		r.fail(keys, "os-release")
		return
	}
	kv := map[string]string{}
	for _, line := range lines(s.Out) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			kv[strings.TrimSpace(k)] = unquote(v)
		}
	}
	name := kv["PRETTY_NAME"]
	if name == "" {
		name = strings.TrimSpace(kv["NAME"] + " " + kv["VERSION"])
	}
	r.set("os.name", name)
	r.set("os.id", kv["ID"])
	r.set("os.version", kv["VERSION_ID"])
	// A rolling release (Arch, openSUSE Tumbleweed) has no version: that is not an error.
	r.miss(Unsupported, false, keys...)
}

// parseUname reads the lines of uname -s, -r, -m and -v.
func parseUname(r *run) {
	keys := []string{"kernel.release", "kernel.arch", "kernel.version"}
	s, ok := r.ok("uname")
	l := lines(s.Out)
	if !ok || len(l) < 4 {
		r.fail(keys, "uname")
		return
	}
	r.set("kernel.release", strings.TrimSpace(l[1]))
	r.set("kernel.arch", strings.TrimSpace(l[2]))
	r.set("kernel.version", strings.TrimSpace(l[3]))
}

// bootID is the id a Linux gives each of its starts.
var bootID = regexp.MustCompile(`^[0-9a-f-]{16,64}$`)

// parseUptime reads /proc/uptime and /proc/loadavg.
func parseUptime(r *run) {
	if s, ok := r.ok("boot-id"); ok {
		if id := strings.TrimSpace(string(s.Out)); bootID.MatchString(id) {
			r.res.BootID = id
		}
	}
	keys := []string{"uptime.seconds", "load.avg_1m", "load.avg_5m", "load.avg_15m"}
	s, ok := r.ok("uptime")
	l := lines(s.Out)
	if !ok || len(l) < 2 {
		r.fail(keys, "uptime")
		return
	}
	if f := strings.Fields(l[0]); len(f) >= 1 && isNum(f[0]) {
		r.set("uptime.seconds", int64(atof(f[0])))
	}
	if f := strings.Fields(l[1]); len(f) >= 3 && isNum(f[0]) && isNum(f[1]) && isNum(f[2]) {
		r.set("load.avg_1m", atof(f[0]))
		r.set("load.avg_5m", atof(f[1]))
		r.set("load.avg_15m", atof(f[2]))
	}
	r.miss(Failed, true, keys...)
}

// parseCmdline reads /proc/cmdline.
func parseCmdline(r *run) {
	if s, ok := r.ok("cmdline"); ok {
		r.set("kernel.cmdline", trimmed(s.Out))
		return
	}
	r.fail([]string{"kernel.cmdline"}, "cmdline")
}

// parseSecurity reads the "file:value" lines of the security modules' files.
func parseSecurity(r *run) {
	keys := []string{"security.selinux", "security.apparmor", "security.lsm"}
	s, ok := r.ok("security")
	if !ok {
		r.fail(keys, "security")
		return
	}
	files := map[string]string{}
	for _, line := range lines(s.Out) {
		f, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if f == "/etc/selinux/config" {
			// Only the mode line of the config; the rest is comments.
			if k, val, ok := strings.Cut(strings.TrimSpace(v), "="); ok && strings.TrimSpace(k) == "SELINUX" {
				files["config"] = strings.TrimSpace(val)
			}
			continue
		}
		files[f] = strings.TrimSpace(v)
	}
	// SELinux is enforcing or permissive when selinuxfs is mounted; otherwise it is off,
	// whatever the config file says the next boot will do.
	switch files["/sys/fs/selinux/enforce"] {
	case "1":
		r.set("security.selinux", "enforcing")
	case "0":
		r.set("security.selinux", "permissive")
	default:
		r.set("security.selinux", "disabled")
	}
	switch files["/sys/module/apparmor/parameters/enabled"] {
	case "Y":
		r.set("security.apparmor", "enabled")
	default:
		r.set("security.apparmor", "disabled")
	}
	if v, ok := files["/sys/kernel/security/lsm"]; ok && v != "" {
		var lsm []any
		for _, m := range strings.Split(v, ",") {
			if m = strings.TrimSpace(m); m != "" {
				lsm = append(lsm, m)
			}
		}
		r.set("security.lsm", lsm)
	} else {
		// securityfs is not mounted or not readable (a container): the list is unknown.
		r.miss(Unsupported, false, "security.lsm")
	}
}

// Lines of chronyc tracking.
var (
	reChronyRef    = regexp.MustCompile(`^Reference ID\s*:\s*([0-9A-Fa-f]+)\s*(?:\(([^)]*)\))?`)
	reChronyOffset = regexp.MustCompile(`^System time\s*:\s*([0-9.]+) seconds (slow|fast) of NTP time`)
)

// parseTime reads timedatectl and chronyc tracking.
func parseTime(r *run) {
	if s, ok := r.ok("timedatectl"); ok {
		kv := keyValues(s.Out, "=")
		r.set("time.timezone", kv["Timezone"])
		if v, ok := kv["NTPSynchronized"]; ok {
			r.set("time.synchronized", v == "yes")
		}
		if v, ok := kv["NTP"]; ok {
			r.set("time.ntp_enabled", v == "yes")
		}
	} else if s, ok := r.ok("timedatectl-status"); ok {
		// systemd before 239 only prints the status for people; the names changed in 236.
		kv := keyValues(s.Out, ":")
		if tz := kv["Time zone"]; tz != "" {
			r.set("time.timezone", strings.Fields(tz)[0])
		}
		for _, k := range []string{"System clock synchronized", "NTP synchronized"} {
			if v, ok := kv[k]; ok {
				r.set("time.synchronized", v == "yes")
				break
			}
		}
		for _, k := range []string{"NTP service", "Network time on", "systemd-timesyncd.service active"} {
			if v, ok := kv[k]; ok {
				r.set("time.ntp_enabled", v == "active" || v == "yes")
				break
			}
		}
	}
	if s, ok := r.ok("chrony"); ok {
		kv := keyValues(s.Out, " : ")
		for _, line := range lines(s.Out) {
			if m := reChronyRef.FindStringSubmatch(line); m != nil {
				// The server's name when chrony knows it, else its ID.
				ref := m[2]
				if ref == "" {
					ref = m[1]
				}
				r.set("time.reference", ref)
			}
		}
		if v := strings.TrimSpace(kv["Stratum"]); isInt(v) {
			r.set("time.stratum", atoi(v))
		}
		// Without timedatectl, chrony says itself whether it is synchronized.
		if !r.has("time.synchronized") {
			if leap := strings.TrimSpace(kv["Leap status"]); leap != "" {
				r.set("time.synchronized", leap != "Not synchronised")
			}
		}
	}
	r.fail([]string{"time.timezone", "time.synchronized", "time.ntp_enabled"}, "timedatectl", "timedatectl-status")
	r.fail([]string{"time.reference", "time.stratum"}, "chrony")
	parseOffset(r)
}

// parseOffset reads how far off the clock is, and nothing else of chronyc tracking: the short read has it as
// well, and whether the clock is synchronized is told by timedatectl where there is one, which it leaves out.
func parseOffset(r *run) {
	if s, ok := r.ok("chrony"); ok {
		for _, line := range lines(s.Out) {
			if m := reChronyOffset.FindStringSubmatch(line); m != nil {
				off := atof(m[1])
				// "slow" means the system clock is behind: a negative offset.
				if m[2] == "slow" {
					off = -off
				}
				r.set("time.offset_seconds", off)
			}
		}
	}
	r.fail([]string{"time.offset_seconds"}, "chrony")
}
