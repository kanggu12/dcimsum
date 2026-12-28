package example

import (
	"context"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
)

// madeUp is what every console of the example says first, so that nobody takes it for a machine.
const madeUp = "This machine is made up, like the rest of the example. Type help for what it answers."

// Console opens a console on a machine of the example: a shell that answers a few commands with
// the machine's own readings, its serial port, which shows it start, or the command line of its BMC.
func (w *World) Console(d *model.Device, kind, account string, _ collect.Size) (collect.Terminal, error) {
	m := w.machineAt(d, time.Now())
	if kind == collect.ConsoleSSH && m.silent() || snmpOnly(m.kind) {
		return nil, collect.Errorf(collect.Unreachable, "%s", noAnswer(d.HostIP))
	}
	if kind != collect.ConsoleSSH && m.bmcAway {
		return nil, collect.Errorf(collect.Unreachable, "%s", noAnswer(d.BMCAddress))
	}
	t := &terminal{w: w, d: d, account: account, kind: kind, keys: make(chan []byte, 64), done: make(chan struct{})}
	t.shown, t.show = io.Pipe()
	go t.run()
	return t, nil
}

// terminal is a console of a machine that does not exist.
type terminal struct {
	w       *World
	d       *model.Device
	account string
	kind    string
	shown   *io.PipeReader
	show    *io.PipeWriter
	keys    chan []byte
	done    chan struct{}
	// line is what was typed since the last Enter, asked what the line is an answer to: "" for a
	// command, login or password. escape is set inside a key that sends several characters.
	line   []byte
	asked  string
	escape bool
}

func (t *terminal) Read(b []byte) (int, error) { return t.shown.Read(b) }

func (t *terminal) Write(b []byte) (int, error) {
	select {
	case t.keys <- slices.Clone(b):
		return len(b), nil
	case <-t.done:
		return 0, io.ErrClosedPipe
	}
}

func (t *terminal) Resize(int, int) error { return nil }

// Break has nothing to act on: there is no kernel.
func (t *terminal) Break(context.Context) error { return nil }

func (t *terminal) Close() error { return t.shown.CloseWithError(io.ErrClosedPipe) }

// say prints text, with the line ends a terminal wants.
func (t *terminal) say(format string, args ...any) bool {
	s := format
	if len(args) > 0 {
		s = fmt.Sprintf(format, args...)
	}
	_, err := io.WriteString(t.show, strings.ReplaceAll(s, "\n", "\r\n"))
	return err == nil
}

// run is the machine's side, until the shell is left or the console closed.
func (t *terminal) run() {
	defer close(t.done)
	defer t.show.Close()
	m := t.w.machineAt(t.d, time.Now())
	short, _ := m.hostname()
	switch t.kind {
	case collect.ConsoleSSH:
		t.say("%s\n\n", madeUp)
		t.prompt(m)
	case collect.ConsoleBMC:
		t.say("%s\n\n", strings.Replace(madeUp, "machine", "BMC", 1))
		t.prompt(m)
	default:
		// A serial port shows what is printed from now on; what runs is asked for with Enter.
		switch {
		case m.off(), m.starting:
		case m.hangs:
			t.say(stuckLines)
		default:
			t.asked = "login"
			t.say("\n%s login: ", short)
		}
	}
	was := m
	tick := time.NewTicker(max(t.w.orders.pace/2, 5*time.Millisecond))
	defer tick.Stop()
	printed := 0
	for {
		select {
		case b := <-t.keys:
			for _, c := range b {
				if !t.key(c) {
					return
				}
			}
		case now := <-tick.C:
			m := t.w.machineAt(t.d, now)
			if t.kind != collect.ConsoleSerial {
				if t.kind == collect.ConsoleSSH && m.silent() || m.bmcAway && t.kind == collect.ConsoleBMC {
					// What it ran on is gone.
					t.say("\n")
					t.show.CloseWithError(collect.Errorf(collect.Unreachable, "the connection was lost"))
					return
				}
				continue
			}
			ok := true
			switch {
			case m.off() && !was.off():
				t.asked, t.line = "", nil
				ok = t.say("\n[  OK  ] Reached target poweroff.target - System Power Off.\n[%12.6f] reboot: Power down\n", math.Mod(float64(now.UnixMilli())/1000, 1e6))
			case m.starting && m.started != was.started:
				printed, t.asked, t.line = 0, "", nil
			}
			if m.starting && ok {
				// As far as it has come, over the time that it takes.
				share := float64(now.Sub(m.started)) / float64(toAnswer*t.w.orders.pace)
				for lines := t.start(m); printed < len(lines) && float64(printed) < share*float64(len(lines)) && ok; printed++ {
					ok = t.say("%s\n", lines[printed])
				}
			} else if was.starting && !m.off() && ok {
				t.asked = "login"
				ok = t.say("\n%s %s ttyS1\n\n%s login: ", system(m), short, short)
			}
			if !ok {
				return
			}
			was = m
		}
	}
}

// stuckLines are the last words of a machine that hangs.
const stuckLines = `[4018211.402113] watchdog: BUG: soft lockup - CPU#31 stuck for 26s! [kworker/31:2:88214]
[4018211.402871] RIP: 0010:native_queued_spin_lock_slowpath+0x2e/0x2c0
[4018239.401990] watchdog: BUG: soft lockup - CPU#31 stuck for 52s! [kworker/31:2:88214]
[4018267.402006] rcu: INFO: rcu_preempt detected stalls on CPUs/tasks:
[4018267.402954] rcu: 	31-...!: (0 ticks this GP) idle=7f1c/1/0x4000000000000000
`

// start is what a machine prints while it starts.
func (t *terminal) start(m machine) []string {
	short, _ := m.hostname()
	cpu, sockets := m.cpu()
	lines := []string{
		"\x1b[2J\x1b[H" + "System BIOS, made up for the example", "",
		fmt.Sprintf("CPU     %d x %s", sockets, cpu),
		fmt.Sprintf("Memory  %d GiB", m.memory/gib),
		"Initializing PCIe devices ...",
	}
	if m.gpus > 0 {
		lines = append(lines, fmt.Sprintf("Accelerators  %d", len(m.seenGPUs())))
	}
	lines = append(lines, "Booting from disk ...", "", "GRUB loading.", "Loading Linux "+kernel(m)+" ...", "Loading initial ramdisk ...")
	at := 0.0
	for _, s := range []string{
		"Linux version " + kernel(m) + " (example)", "Command line: BOOT_IMAGE=/vmlinuz-" + kernel(m) + " console=ttyS1,115200n8",
		fmt.Sprintf("smpboot: Allowing %d CPUs, 0 hotplug CPUs", m.cores), fmt.Sprintf("Memory: %dK available", m.memory/1024-m.memory/65536),
		"pci 0000:00:00.0: enabling Extended Tags", "nvme nvme0: 32/0/0 default/read/poll queues", "mlx5_core 0000:3b:00.0: firmware version: 28.43.1014",
		"EXT4-fs (nvme0n1p2): mounted filesystem with ordered data mode", "systemd[1]: Set hostname to <" + short + ">.",
	} {
		lines = append(lines, fmt.Sprintf("[%12.6f] %s", at, s))
		at = at*1.6 + 0.412507
	}
	for _, s := range []string{"local-fs.target - Local File Systems", "network-online.target - Network is Online", "ssh.service - OpenBSD Secure Shell server", "chrony.service - NTP client/server", "multi-user.target - Multi-User System"} {
		verb := "Started"
		if strings.Contains(s, ".target") {
			verb = "Reached target"
		}
		lines = append(lines, "[\x1b[32m  OK  \x1b[0m] "+verb+" "+s+".")
	}
	return lines
}

// system and kernel are what a machine runs, as its inventory says.
func system(m machine) string {
	if m.kind == "switch" {
		return "Example NOS 4.2"
	}
	return "Ubuntu 24.04.3 LTS"
}

func kernel(m machine) string {
	if m.kind == "switch" {
		return "6.6.30-nos"
	}
	return "6.8.0-79-generic"
}

// prompt asks for the next command.
func (t *terminal) prompt(m machine) bool {
	if t.kind == collect.ConsoleBMC {
		return t.say("bmc> ")
	}
	short, _ := m.hostname()
	return t.say("\x1b[1;36m%s@%s\x1b[0m:~$ ", t.account, short)
}

// key takes one character that was typed. It says whether the console goes on.
func (t *terminal) key(c byte) bool {
	m := t.w.machineAt(t.d, time.Now())
	if t.kind == collect.ConsoleSerial && (m.off() || m.hangs || m.starting) {
		// Nobody listens.
		return true
	}
	switch {
	case t.escape:
		// The rest of an arrow or a function key, to its last letter.
		t.escape = c == '[' || c == 'O' || c >= '0' && c <= '9' || c == ';'
	case c == 0x1b:
		t.escape = true
	case c == '\r' || c == '\n':
		line := strings.TrimSpace(string(t.line))
		t.line = nil
		if !t.say("\n") {
			return false
		}
		return t.enter(m, line)
	case c == 0x7f || c == 0x08:
		if len(t.line) > 0 {
			t.line = t.line[:len(t.line)-1]
			if t.asked != "password" {
				return t.say("\b \b")
			}
		}
	case c == 0x03:
		t.line = nil
		t.say("^C\n")
		return t.again(m)
	case c == 0x04 && len(t.line) == 0:
		return t.leave(m)
	case c == 0x0c:
		t.say("\x1b[2J\x1b[H")
		return t.again(m)
	case c >= 0x20 && c < 0x7f && len(t.line) < 256:
		t.line = append(t.line, c)
		if t.asked != "password" {
			return t.say("%c", c)
		}
	}
	return true
}

// again asks for what was being asked for.
func (t *terminal) again(m machine) bool {
	if t.asked == "" {
		return t.prompt(m)
	}
	short, _ := m.hostname()
	t.asked = "login"
	return t.say("%s login: ", short)
}

// leave ends the shell: the console with it, or on a serial port back to the sign-in.
func (t *terminal) leave(m machine) bool {
	t.say("logout\n")
	if t.kind != collect.ConsoleSerial {
		return false
	}
	short, _ := m.hostname()
	t.asked = "login"
	return t.say("\n%s login: ", short)
}

// enter does what a line asks for.
func (t *terminal) enter(m machine, line string) bool {
	now := time.Now()
	switch t.asked {
	case "login":
		if line == "" {
			return t.again(m)
		}
		t.account, t.asked = line, "password"
		return t.say("Password: ")
	case "password":
		// Any password will do: there is nothing behind it.
		t.asked = ""
		t.say("%s\n\n", madeUp)
		return t.prompt(m)
	}
	words := strings.Fields(line)
	if t.kind != collect.ConsoleBMC && len(words) > 1 && words[0] == "sudo" {
		// Whoever is here may do everything.
		words = words[1:]
	}
	if len(words) == 0 {
		return t.prompt(m)
	}
	if t.kind == collect.ConsoleBMC {
		return t.bmcCommand(m, words, now)
	}
	short, full := m.hostname()
	f := t.w.sshState(m, now)
	num := func(key string) float64 {
		switch v := f[key].(type) {
		case int64:
			return float64(v)
		case float64:
			return v
		}
		return 0
	}
	switch words[0] {
	case "help":
		t.say("hostname  whoami  date  uptime  uname  free  df  lscpu  echo  clear  reboot  poweroff  exit\n")
		if m.gpus > 0 {
			t.say("nvidia-smi\n")
		}
	case "hostname":
		if slices.Contains(words, "-f") {
			short = full
		}
		t.say("%s\n", short)
	case "whoami":
		t.say("%s\n", t.account)
	case "date":
		t.say("%s\n", now.UTC().Format("Mon Jan  2 15:04:05 UTC 2006"))
	case "uptime":
		up := time.Duration(num("uptime.seconds")) * time.Second
		t.say(" %s up %d days, %2d:%02d,  1 user,  load average: %.2f, %.2f, %.2f\n", now.UTC().Format("15:04:05"),
			int(up.Hours())/24, int(up.Hours())%24, int(up.Minutes())%60, num("load.avg_1m"), num("load.avg_5m"), num("load.avg_15m"))
	case "uname":
		t.say("Linux %s %s x86_64 GNU/Linux\n", short, kernel(m))
	case "free":
		total, used := num("memory.total_bytes")/gib, num("memory.used_bytes")/gib
		t.say("               total        used        free\nMem:        %6.0fGi    %6.0fGi    %6.0fGi\nSwap:       %6.0fGi    %6.0fGi    %6.0fGi\n", total, used, total-used, 8.0, 0.0, 8.0)
	case "df":
		t.say("%-28s %6s %6s %6s %5s %s\n", "Filesystem", "Size", "Used", "Avail", "Use%", "Mounted on")
		for _, x := range m.mounts(now) {
			size := float64(x.size) / gib
			t.say("%-28s %5.0fG %5.0fG %5.0fG %4.0f%% %s\n", x.source, size, size*x.used, size*(1-x.used), math.Ceil(100*x.used), x.path)
		}
	case "lscpu":
		cpu, sockets := m.cpu()
		t.say("Architecture:  x86_64\nCPU(s):        %d\nModel name:    %s\nSocket(s):     %d\n", m.cores, cpu, sockets)
	case "nvidia-smi":
		if m.gpus == 0 {
			t.say("nvidia-smi: command not found\n")
			break
		}
		t.say("GPU   Temp   Power   Busy\n")
		for _, i := range m.seenGPUs() {
			t.say("%3d   %3.0fC   %4.0fW   %3.0f%%\n", i, m.gpuTemp(i, now), m.gpuWatts(i, now), 100*m.gpuBusy(i, now))
		}
	case "echo":
		t.say("%s\n", strings.Join(words[1:], " "))
	case "clear":
		t.say("\x1b[2J\x1b[H")
	case "reboot", "poweroff":
		// As if its BMC had been told: a serial port shows the rest.
		order, what := collect.OrderRestart, "reboot"
		if words[0] == "poweroff" {
			order, what = collect.OrderShutdown, "power off"
		}
		if err := t.w.Control(t.d).Send(context.Background(), collect.Order{Action: order}); err != nil {
			t.say("%s: %s\n", words[0], err)
			break
		}
		t.say("The system will %s now!\n", what)
	case "exit", "logout":
		return t.leave(m)
	default:
		t.say("%s: command not found\n", words[0])
	}
	return t.prompt(m)
}

// bmcCommand does what is asked of a BMC.
func (t *terminal) bmcCommand(m machine, words []string, now time.Time) bool {
	switch words[0] {
	case "help":
		t.say("power  sensors  version  exit\n")
	case "power":
		on := "on"
		if m.off() {
			on = "off"
		}
		t.say("Power is %s, drawing %.0f W\n", on, m.watts(now))
	case "sensors":
		t.say("Inlet temperature   %5.1f C\n", m.inlet(now))
		if !m.off() {
			_, sockets := m.cpu()
			for i := range sockets {
				t.say("CPU %d temperature   %5.1f C\n", i+1, m.cpuTemp(i, now))
			}
		}
	case "version":
		t.say("Example BMC 7.10\n")
	case "exit", "quit", "logout":
		return t.leave(m)
	default:
		t.say("%s: unknown command\n", words[0])
	}
	return t.prompt(m)
}
