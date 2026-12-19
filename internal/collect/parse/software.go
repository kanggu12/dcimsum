package parse

import (
	"path"
	"regexp"
	"sort"
	"strings"
)

// parseServices reads systemctl list-units --plain: "unit load active sub description".
func parseServices(r *run) {
	s, ok := r.ok("services")
	if !ok {
		r.fail([]string{"services.running"}, "services")
		return
	}
	r.set("services.running", []any(serviceRows(s.Out)))
}

// serviceRows reads the lines of systemctl list-units.
func serviceRows(out []byte) table {
	rows := table{}
	seen := map[string]int{}
	for _, line := range lines(out) {
		f := strings.Fields(line)
		// systemd before 236 marks failed units with a bullet in front even with --plain.
		if len(f) > 0 && !strings.Contains(f[0], ".") {
			f = f[1:]
		}
		if len(f) < 4 || !strings.HasSuffix(f[0], ".service") {
			continue
		}
		rows = append(rows, row{"name": uniq(seen, f[0]), "description": strings.Join(f[4:], " "), "state": f[3]})
	}
	sortRows(rows, "name")
	return rows
}

// procTop is how many processes each list keeps: the top by CPU and the top by memory.
const procTop = 15

// proc is one process of ps.
type proc struct {
	pid, rss, elapsed int64
	user, args        string
	cpu, mem          float64
}

// ownCommands are the probe's own processes, which ps sees while it lists: they are not the
// machine's, and listing them would show a change on every run.
// The probe's shell is "sh -s"; busybox's timeout leaves a watcher behind each command for up to
// a second, named after the command it watches.
var ownCommands = regexp.MustCompile(`(^|/)(ps -ww -eo pid|ps -eo pid|ps -o pid)|(^|/)head -[cn] (1048576|16)$|timeout -k 2 10 |--coreutils-prog-shebang=(head|timeout)|^sh -c ps |^timeout (-t )?10 |^sh -s$`)

// command is the program's name from its command line: the base name of the first word, or
// the name in brackets of a kernel thread.
func command(args string) string {
	if strings.HasPrefix(args, "[") {
		return strings.Trim(args, "[]")
	}
	first, _, _ := strings.Cut(args, " ")
	return strings.TrimPrefix(path.Base(first), "-")
}

// psGNU reads procps ps -o pid,user,pcpu,pmem,rss,etimes,args: six fields that hold no spaces,
// then the command line.
func psGNU(out []byte) []proc {
	var ps []proc
	for i, line := range lines(out) {
		f := strings.Fields(line)
		if i == 0 || len(f) < 7 || !isInt(f[0]) {
			continue
		}
		ps = append(ps, proc{pid: atoi(f[0]), user: f[1], cpu: atof(f[2]), mem: atof(f[3]), rss: atoi(f[4]) * 1024,
			elapsed: atoi(f[5]), args: strings.Join(f[6:], " ")})
	}
	return ps
}

// busyboxSize reads busybox's sizes: KiB, or with a suffix ("12m", "1.5g").
func busyboxSize(v string) int64 {
	mult := 1024.0
	switch {
	case strings.HasSuffix(v, "k"):
		v = strings.TrimSuffix(v, "k")
	case strings.HasSuffix(v, "m"):
		v, mult = strings.TrimSuffix(v, "m"), 1<<20
	case strings.HasSuffix(v, "g"):
		v, mult = strings.TrimSuffix(v, "g"), 1<<30
	}
	return int64(atof(v) * mult)
}

// clock reads busybox's times: "[[dd-]hh:]mm:ss" as seconds.
func clock(v string) int64 {
	days := int64(0)
	if d, rest, ok := strings.Cut(v, "-"); ok {
		days, v = atoi(d), rest
	}
	var n int64
	for _, p := range strings.Split(v, ":") {
		n = n*60 + atoi(p)
	}
	return days*86400 + n
}

// psBusybox reads busybox ps -o pid,user,rss,time,etime,args. busybox cannot sort or give a
// share of CPU; the share is worked out as procps does it, CPU time over time running.
func psBusybox(out []byte, memTotal int64) []proc {
	var ps []proc
	for i, line := range lines(out) {
		f := strings.Fields(line)
		if i == 0 || len(f) < 6 || !isInt(f[0]) {
			continue
		}
		p := proc{pid: atoi(f[0]), user: f[1], rss: busyboxSize(f[2]), elapsed: clock(f[4]), args: strings.Join(f[5:], " ")}
		if p.elapsed > 0 {
			p.cpu = float64(int64(float64(clock(f[3]))/float64(p.elapsed)*1000)) / 10
		}
		if memTotal > 0 {
			p.mem = float64(int64(float64(p.rss)/float64(memTotal)*1000)) / 10
		}
		ps = append(ps, p)
	}
	return ps
}

// parseProcesses keeps the top processes by CPU and by memory, in one table.
func parseProcesses(r *run) {
	var cpu, mem []proc
	if s, ok := r.ok("ps-cpu"); ok {
		cpu = psGNU(s.Out)
		if m, ok := r.ok("ps-mem"); ok {
			mem = psGNU(m.Out)
		}
	} else if s, ok := r.ok("ps-busybox"); ok {
		total, _ := r.res.Facts["memory.total_bytes"].(int64)
		all := psBusybox(s.Out, total)
		cpu = append([]proc(nil), all...)
		sort.SliceStable(cpu, func(i, j int) bool { return cpu[i].cpu > cpu[j].cpu })
		mem = append([]proc(nil), all...)
		sort.SliceStable(mem, func(i, j int) bool { return mem[i].rss > mem[j].rss })
	} else {
		r.fail([]string{"processes.top"}, "ps-cpu", "ps-busybox")
		return
	}
	pick := map[int64]proc{}
	for _, list := range [][]proc{cpu, mem} {
		n := 0
		for _, p := range list {
			if n == procTop {
				break
			}
			if ownCommands.MatchString(p.args) {
				continue
			}
			pick[p.pid] = p
			n++
		}
	}
	ps := make([]proc, 0, len(pick))
	for _, p := range pick {
		ps = append(ps, p)
	}
	// Busiest first; equal ones by memory, then by pid, so that the order is the same twice.
	sort.Slice(ps, func(i, j int) bool {
		if ps[i].cpu != ps[j].cpu {
			return ps[i].cpu > ps[j].cpu
		}
		if ps[i].rss != ps[j].rss {
			return ps[i].rss > ps[j].rss
		}
		return ps[i].pid < ps[j].pid
	})
	rows := table{}
	for _, p := range ps {
		args := p.args
		// A Java command line can be tens of kilobytes; the start says what it is.
		if len(args) > 512 {
			args = args[:512]
		}
		rows = append(rows, row{"pid": p.pid, "user": p.user, "cpu_percent": p.cpu, "mem_percent": p.mem,
			"rss_bytes": p.rss, "elapsed_seconds": p.elapsed, "command": command(p.args), "args": args})
	}
	r.set("processes.top", []any(rows))
}

// Listening sockets

// reSSUsers is the first process of ss's users:(("sshd",pid=812,fd=3),...).
var reSSUsers = regexp.MustCompile(`users:\(\("([^"]*)",pid=(\d+)`)

// splitHostPort splits "0.0.0.0:22", "[::]:22", "*:22" or "127.0.0.53%lo:53" at the last colon.
func splitHostPort(v string) (string, int64, bool) {
	i := strings.LastIndexByte(v, ':')
	if i < 0 || !isInt(v[i+1:]) {
		return "", 0, false
	}
	return strings.Trim(v[:i], "[]"), atoi(v[i+1:]), true
}

// parsePorts reads ss -H -tulnp, ss -tulnp with its header, or netstat -tulnp.
func parsePorts(r *run) {
	name := ""
	for _, n := range []string{"ports", "ports-old", "ports-netstat"} {
		if _, ok := r.ok(n); ok {
			name = n
			break
		}
	}
	if name == "" {
		r.fail([]string{"ports.listening"}, "ports", "ports-old", "ports-netstat")
		return
	}
	s, _ := r.ok(name)
	rows := table{}
	seen := map[string]bool{}
	for _, line := range lines(s.Out) {
		f := strings.Fields(line)
		var proto, local, process string
		var pid int64
		if name == "ports-netstat" {
			// "tcp 0 0 0.0.0.0:22 0.0.0.0:* LISTEN 1/sshd"; UDP has no state.
			if len(f) < 6 || !strings.HasPrefix(f[0], "tcp") && !strings.HasPrefix(f[0], "udp") {
				continue
			}
			proto, local = strings.TrimSuffix(f[0], "6"), f[3]
			// "181/sshd: /usr/sbin": the program's name may hold spaces, so the field is found
			// by its pid, and the name is its first word.
			for _, v := range f[5:] {
				if p, n, ok := strings.Cut(v, "/"); ok && isInt(p) {
					pid, process = atoi(p), strings.TrimSuffix(n, ":")
					break
				}
			}
		} else {
			// "tcp LISTEN 0 4096 0.0.0.0:22 0.0.0.0:* users:((...))"; the header starts with Netid.
			if len(f) < 5 || (f[0] != "tcp" && f[0] != "udp") {
				continue
			}
			proto, local = f[0], f[4]
			if m := reSSUsers.FindStringSubmatch(line); m != nil {
				process, pid = m[1], atoi(m[2])
			}
		}
		addr, port, ok := splitHostPort(local)
		if !ok {
			continue
		}
		// The endpoint is written one way whichever tool listed it: netstat writes ":::22"
		// where ss writes "[::]:22". Several workers on one port (SO_REUSEPORT) are one.
		endpoint := proto + " " + addr + ":" + itoa(port)
		if strings.Contains(addr, ":") {
			endpoint = proto + " [" + addr + "]:" + itoa(port)
		}
		if seen[endpoint] {
			continue
		}
		seen[endpoint] = true
		rows = append(rows, row{"endpoint": endpoint, "protocol": proto, "address": addr, "port": port, "process": process, "pid": pid})
	}
	sortRows(rows, "endpoint")
	// Without root ss still lists every port; only the process of another user's port is
	// left blank, which the empty column shows.
	r.set("ports.listening", []any(rows))
}

// Crontabs

var (
	// "==> /etc/cron.d/0hourly <==", printed by the probe in front of each file.
	reCronFile = regexp.MustCompile(`^==> (.+) <==$`)
	// A variable: "SHELL=/bin/bash", "MAILTO = root".
	reCronEnv = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\s*=`)
)

// cronLine splits an entry into its schedule, its user (system files only) and its command.
func cronLine(line string, withUser bool) (schedule, user, command string, ok bool) {
	f := strings.Fields(line)
	n := 5
	if strings.HasPrefix(line, "@") {
		// @reboot, @daily and friends are one word.
		n = 1
	}
	if withUser {
		n++
	}
	if len(f) <= n {
		return "", "", "", false
	}
	schedule = strings.Join(f[:n-boolInt(withUser)], " ")
	if withUser {
		user = f[n-1]
	}
	return schedule, user, strings.Join(f[n:], " "), true
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// parseCron reads the crontab files the probe printed, and the account's own crontab.
func parseCron(r *run) {
	s, ok := r.ok("cron")
	if !ok {
		r.fail([]string{"cron.entries"}, "cron")
		return
	}
	rows := table{}
	seen := map[string]bool{}
	add := func(source, line string, withUser bool, owner string) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || reCronEnv.MatchString(line) {
			return
		}
		sched, user, cmd, ok := cronLine(line, withUser)
		if !ok {
			return
		}
		if !withUser {
			user = owner
		}
		// Fields are written with one space, so that retabbing a file is not a change.
		entry := source + ": " + strings.Join(strings.Fields(line), " ")
		if seen[entry] {
			return
		}
		seen[entry] = true
		rows = append(rows, row{"entry": entry, "source": source, "user": user, "schedule": sched, "command": cmd})
	}
	file := ""
	for _, line := range lines(s.Out) {
		if m := reCronFile.FindStringSubmatch(line); m != nil {
			file = m[1]
			continue
		}
		if file == "" {
			continue
		}
		// /etc/crontab and /etc/cron.d name the user on each line; a user's own file in the
		// spool is named after the user and does not.
		system := file == "/etc/crontab" || strings.HasPrefix(file, "/etc/cron.d/")
		add(file, line, system, path.Base(file))
	}
	if u, ok := r.ok("crontab-user"); ok {
		for _, line := range lines(u.Out) {
			add("crontab -l", line, false, r.meta["user"])
		}
	}
	// Without root this is /etc/crontab, /etc/cron.d and the account's own crontab: the other
	// users' files in the spool are not readable, and are simply not in the list.
	sortRows(rows, "entry")
	r.set("cron.entries", []any(rows))
}
