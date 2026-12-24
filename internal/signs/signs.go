// Package signs reads what the lines of a log are signs of: which part of a machine an entry of its BMC's log or
// an error of its kernel is about, and how bad it is. The two write of the same memory module in words of their
// own, and every maker's BMC in others, so that nobody could tell that they mean one thing.
//
// It is a pure function of the text, tested with what makers' documents and real logs have. What it does not know
// is of kind other, with the level the device gave it: nothing is guessed.
package signs

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Kinds of what happened.
const (
	Memory      = "memory"
	Processor   = "cpu"
	PCI         = "pcie"
	GPU         = "gpu"
	Storage     = "storage"
	Power       = "power"
	Temperature = "temperature"
	Fan         = "fan"
	Voltage     = "voltage"
	Network     = "network"
	// System is of the operating system: it stopped, hung, or killed something.
	System = "system"
	// On, Off and Boot are of the machine's power and its start.
	On   = "on"
	Off  = "off"
	Boot = "boot"
	// Access is somebody signing in, a lid that was opened, a log that was cleared.
	Access = "access"
	Other  = "other"
)

// Kinds are all of them, in the order a filter lists them.
var Kinds = []string{Memory, Processor, PCI, GPU, Storage, Power, Temperature, Fan, Voltage, Network, System, On, Off, Boot, Access, Other}

// Levels.
const (
	Info     = "info"
	Warning  = "warning"
	Critical = "critical"
)

// Sign is what a line says.
type Sign struct {
	Kind  string
	Part  string
	Level string
	// Fault says that the hardware itself reported an error of its own: one that a machine does not get over by
	// being cooler or plugged in again.
	Fault bool
}

// rule is a pattern and what a line that has it says. The first that fits is taken, so the special come first.
type rule struct {
	in    *regexp.Regexp
	kind  string
	level string
	fault bool
	// own looks at the words of the entry alone: IPMI names a sensor for the worst that it can tell, as
	// "OS Critical Stop", also where it says that the system was shut down as it should be.
	own bool
}

func re(s string) *regexp.Regexp { return regexp.MustCompile(`(?i)` + s) }

// rules are for either side: a BMC writes "Uncorrectable ECC" and the kernel "Uncorrected error, DRAM ECC".
var rules = []rule{
	// The kernel on a GPU: NVIDIA's driver numbers its errors, and those here end the work on the card
	// (docs.nvidia.com/deploy/xid-errors).
	{re(`NVRM: Xid \([^)]*\): (46|48|61|62|63|64|74|79|92|94|95|119|120|140|143|154)\b`), GPU, Critical, true, false},
	{re(`NVRM: Xid|NVRM: GPU .* (fallen|lost)`), GPU, Warning, false, false},
	{re(`\bamdgpu\b.*(ring .* timeout|GPU reset|uncorrectable)`), GPU, Critical, true, false},

	// The kernel's machine checks. It writes one in several lines, of which one says how bad it was: the words of
	// arch/x86/kernel/cpu/mce/core.c, drivers/edac/mce_amd.c and drivers/firmware/efi/cper.c. The status of a bank
	// is a number whose fourth digit in binary, the bit 61, says that it was not corrected. The others are of no
	// matter by themselves, and AMD's come at the highest level the kernel has for an error that was corrected.
	{re(`\[Hardware Error\].*(machine check exception|system fatal|uncorrected, |\|UE\||severity: (fatal|recoverable)|machine check: \w+ bank \d+: [2367abef][0-9a-f]{15}|machine check: [a-z]{3,} [a-z])`), Processor, Critical, true, false},
	{re(`\[Hardware Error\].*(dram|memory)`), Memory, Info, false, false},
	{re(`\[Hardware Error\]|machine check events logged|\bcorrect(able|ed) machine check`), Processor, Info, false, false},

	// Memory: what was corrected did no harm, and more of it than a limit of the maker's own is a module that will.
	{re(`(uncorrect(able|ed)|multi-?bit|fatal|unrecoverable)[^.]*\b(memory|ecc|dimm|dram)|(memory|dimm|dram|ecc)[^.]*\b(uncorrect(able|ed)|multi-?bit|unrecoverable)`), Memory, Critical, true, false},
	{re(`(correct(able|ed)|single-?bit|persistent)[^.]*\b(memory|ecc|dimm)[^.]*(rate|threshold|limit|persistent)|(memory|ecc|dimm)[^.]*(error|correct\w+)[^.]*(rate|threshold|limit)|persistent correctable memory|correctable memory error logging disabled|degradation in the DIMM`), Memory, Warning, true, false},
	{re(`correct(able|ed)[^.]*\b(memory|ecc|dimm|dram)|(memory|ecc|dimm|dram)[^.]*\bcorrect(able|ed)|EDAC \S+ \d+ CE`), Memory, Info, false, false},
	{re(`EDAC \S+ \d+ UE`), Memory, Critical, true, false},
	{re(`(memory|dimm)[^.]*(fail|disabled|configuration error|mismatch|parity)`), Memory, Critical, true, false},

	// Processors.
	{re(`thermal trip|(cpu|processor)[^.]*(throttl|prochot|over ?temp)|(core|package) temperature (is )?above threshold`), Temperature, Warning, false, false},
	{re(`\bIERR\b|CATERR|\bMCERR\b|(?-i:\bMC[EA]\b)|machine check|processor[^.]*(fail|internal error)|cpu[^.]*internal error`), Processor, Critical, true, false},

	// The way to PCI devices.
	{re(`(pci\w*|aer|bus)\b[^.]*\b(uncorrect(able|ed)|fatal)|\b(uncorrect(able|ed)|fatal)[^.]*\b(pci\w*|bus|component at)|pci (perr|serr)`), PCI, Critical, true, false},
	{re(`(pci\w*|aer|bus)\b[^.]*\bcorrect(able|ed)`), PCI, Info, false, false},

	// The operating system.
	{re(`NETDEV WATCHDOG`), Network, Warning, false, false},
	{re(`graceful(ly)? (stop|shut ?down)|soft shutdown`), Off, Info, false, true},
	{re(`kernel panic|os (critical )?stop|run-?time critical stop|critical stop during|unrecoverable system error|\bNMI\b`), System, Critical, false, true},
	// A watchdog that only says that its time was over did nothing to the machine.
	{re(`watchdog.*(status only|no action|timer interrupt)`), System, Info, false, false},
	{re(`watchdog|timer expired|soft lockup|hard lockup|blocked for more than|rcu\w* .*stall`), System, Critical, false, false},
	{re(`out of memory|oom-kill|killed process`), System, Warning, false, false},

	// Disks and what is on them.
	{re(`(I/O|medium|critical target|critical medium) error|blk_update_request|Buffer I/O|nvme\S*: .*(controller is down|timeout,|failed)|ata\d+.*(failed|exception|error)|(ext4|xfs|btrfs)\b.*(error|corrupt|shutdown)|md/raid`), Storage, Warning, true, false},
	{re(`(drive|disk|physical disk|raid|virtual disk)[^.]*(fail|fault|offline|degraded|removed|rebuild)|(fail\w*|fault)[^.]*\b(drive|disk)\b`), Storage, Warning, false, false},

	{re(`\bfans?\b[^.]*redundan`), Fan, Warning, false, false},

	// Power, before the machine's own on and off.
	{re(`(power (supply|unit|input)|psu\b|\bps\s?\d|power supplies)[^.]*(fail|fault|error)|(failure detected).*power supply`), Power, Critical, true, false},
	{re(`(ac|input|power)( power)?( is| has been|:)? ?(lost|loss)|lost (its )?input|power (input|supply)[^.]*\b(lost|loss)|unplugged|not redundant|redundancy[^.]*(lost|degraded)`), Power, Warning, false, false},
	{re(`power (off|down)|powered? off|soft-off|S5\b|shut ?down (initiated|completed)|graceful shutdown`), Off, Info, false, false},
	{re(`power(ed)? (on|up)|S0\b|turned on`), On, Info, false, false},

	{re(`power (supply|supplies|input|unit)|\bpsu`), Power, Info, false, false},
	{re(`temp(erature)?\b|thermal|overheat`), Temperature, Info, false, false},
	{re(`\bfans?\d*\b|\btach`), Fan, Info, false, false},
	{re(`volt(age)?\b|\b\d+(\.\d+)?v\b|vcore|vbat|cmos battery`), Voltage, Info, false, false},
	{re(`link is (down|not ready)|\b(mlx\d|bnx2x|ixgbe|i40e|ice|tg3)\w*\b.*(error|fail|down|reset)`), Network, Warning, false, false},
	{re(`system boot|boot (initiated|completed)|initiated by|system (started|restart|reset|event)|post (started|completed)|\bPXE\b`), Boot, Info, false, false},
	{re(`log ?(area)? ?(was )?cleared|sel (was )?(cleared|full)|log[- ]?(in|on|out)|intrusion|chassis is (open|closed)|session|user\b`), Access, Info, false, false},
}

// over is the end of something, or that it is well again: no fault, whatever it is of.
var over = re(`\(deasserted\)|\bdeassert|returned to normal|(is|are) (now )?(ok|normal|redundant|restored|closed)\b|fully redundant|redundancy (regained|restored)|has been (restored|corrected|repaired)|recovered|is operating normally|within (the )?(normal )?range`)

// line patterns that name a part.
var (
	partDIMM = regexp.MustCompile(`(?i)\b(?:(P\d+)[-_ ]?)?DIMMs?[-_ #]*([A-Z]{0,2}\d{1,2}|[A-Z]\d?)\b`)
	partHPE  = regexp.MustCompile(`(?i)Processor (\d+),? (?:Memory Module|DIMM) (\d+)`)
	partEDAC = regexp.MustCompile(`(?i)\b(CPU_SrcID#\d+_\S*DIMM#\d+|mc#\d+\S*dimm#\d+)`)
	partCPU  = regexp.MustCompile(`(?i)\b(?:CPU|Processor)[ _#:]*(\d+)\b`)
	partPSU  = regexp.MustCompile(`(?i)\b(?:power supply|PSU|PS)(?: unit| bay)?[ _#]*(\d+)\b`)
	partFan  = regexp.MustCompile(`(?i)\b(?:system |sys_)?fan[ _#]*(\d+[A-Z]?)\b`)
	partSlot = regexp.MustCompile(`(?i)\bslot[ _#]*(\d+)\b`)
	partBDF  = regexp.MustCompile(`(?i)\bbus (\d+) device (\d+) function (\d+)\b`)
	partPCI  = regexp.MustCompile(`(?i)\b((?:[0-9a-f]{4,8}:)?[0-9a-f]{2}:[0-9a-f]{2}(?:\.[0-7])?)\b`)
	partDisk = regexp.MustCompile(`(?i)\b(?:physical disk|drive|disk)s?[ _#]*(\d+(?::\d+)*)\b`)
	partDev  = regexp.MustCompile(`\b(sd[a-z]{1,2}|nvme\d+(?:n\d+)?|dm-\d+|md\d+)\b`)
	partPort = regexp.MustCompile(`\b(e(?:n|th)\w+|ib\d+|mlx\d_\d+)\b`)
)

// Read tells what an entry says. sensor is what the BMC says it is of and severity how bad it says it is; both are
// empty for a line of a kernel's log.
func Read(sensor, message, severity string) Sign {
	text := strings.TrimSpace(sensor + " " + message)
	s := Sign{Kind: Other, Level: levelOf(severity)}
	for _, r := range rules {
		in := text
		if r.own {
			in = message
		}
		if !r.in.MatchString(in) {
			continue
		}
		s.Kind, s.Fault = r.kind, r.fault
		if rank(r.level) > rank(s.Level) || r.level == Info && r.kind == Memory {
			// The device's own word stands where it is the worse; of an error that was corrected some BMCs say
			// that it is critical, and a machine has them for years.
			s.Level = r.level
		}
		break
	}
	if over.MatchString(text) {
		s.Level, s.Fault = Info, false
	}
	s.Part = partOf(s.Kind, text)
	return s
}

// partOf is the part of the machine that a line names, in one form for all of them.
func partOf(kind, text string) string {
	pick := func(re *regexp.Regexp, prefix string) string {
		if m := re.FindStringSubmatch(text); m != nil {
			return prefix + strings.ToUpper(m[1])
		}
		return ""
	}
	switch kind {
	case Memory:
		if m := partHPE.FindStringSubmatch(text); m != nil {
			return "CPU " + m[1] + " DIMM " + m[2]
		}
		if m := partEDAC.FindString(text); m != "" {
			return m
		}
		if m := partDIMM.FindStringSubmatch(text); m != nil {
			if m[1] != "" {
				return strings.ToUpper(m[1]) + " DIMM " + strings.ToUpper(m[2])
			}
			return "DIMM " + strings.ToUpper(m[2])
		}
	case Processor, Temperature:
		return pick(partCPU, "CPU ")
	case GPU, PCI:
		if m := partBDF.FindStringSubmatch(text); m != nil {
			// Written in decimals, where everybody else writes them in hex.
			b, _ := strconv.Atoi(m[1])
			d, _ := strconv.Atoi(m[2])
			return fmt.Sprintf("0000:%02x:%02x.%s", b, d, m[3])
		}
		if m := partPCI.FindString(text); m != "" {
			return Address(m)
		}
		return pick(partSlot, "slot ")
	case Power:
		return pick(partPSU, "PSU ")
	case Fan:
		return pick(partFan, "Fan ")
	case Storage:
		if m := partDev.FindString(text); m != "" {
			return m
		}
		return pick(partDisk, "disk ")
	case Network:
		return partPort.FindString(text)
	}
	return ""
}

// Address is the address of a PCI device in the form the tables have, 0000:3b:00.0, of one that lacks its domain or
// its function.
func Address(s string) string {
	s = strings.ToLower(s)
	if strings.Count(s, ":") == 1 {
		s = "0000:" + s
	}
	if d, rest, ok := strings.Cut(s, ":"); ok && len(d) == 8 {
		s = d[4:] + ":" + rest
	}
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}

// module strips a memory module's name down to what tells it from the others of a machine: a BMC writes DIMM_A3,
// the firmware A3 and somebody's label on the board P1-DIMMA1.
var module = regexp.MustCompile(`[^A-Z0-9]+|DIMM|PROCESSOR|PROC|CPU|NODE|SOCKET|SLOT`)

// SameModule tells whether two names are of one memory module.
func SameModule(a, b string) bool {
	a, b = module.ReplaceAllString(strings.ToUpper(a), ""), module.ReplaceAllString(strings.ToUpper(b), "")
	return a != "" && a == b
}

func levelOf(s string) string {
	switch strings.ToLower(s) {
	case "critical", "fatal", "non-recoverable", "nonrecoverable":
		return Critical
	case "warning", "degraded", "non-critical", "minor", "major":
		return Warning
	}
	return Info
}

func rank(level string) int {
	switch level {
	case Critical:
		return 2
	case Warning:
		return 1
	}
	return 0
}

// Worse is the worse of two levels.
func Worse(a, b string) string {
	if rank(b) > rank(a) {
		return b
	}
	return a
}
