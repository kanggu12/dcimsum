// Package parse reads what the probe printed and turns it into facts. Each section has its own
// parser, a pure function of the section's output, and every pattern is anchored to the start
// of a line: the earlier tool matched "Size:" anywhere and read DDR5's "Volatile Size:" line as
// the size of a module, and a page showed every DIMM as "None".
//
// A fact that could not be read is reported as missing with why (needs_root, not_installed,
// unsupported, error), never as an empty value: a page then says "needs root" instead of showing
// a blank that looks like a machine without memory.
package parse

import (
	"bytes"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/collect/probe"
)

// Reasons a fact is missing, as the store and the pages know them.
const (
	NeedsRoot    = "needs_root"
	NotInstalled = "not_installed"
	Unsupported  = "unsupported"
	Failed       = "error"
)

// Parse reads the probe's whole output, cut by the nonce of its first header: for output kept
// from an earlier run, where the nonce is not known.
func Parse(raw []byte) *collect.Result {
	return ParseSections(probe.Split(raw, ""), raw)
}

// ParseSections reads output already cut into sections; raw is kept as the result's raw output.
func ParseSections(out *probe.Output, raw []byte) *collect.Result {
	splitFiles(out)
	r := newRun(out)
	// The files the probe prints may hold a password, and operators can open the raw output.
	r.res.Raw = reSecret.ReplaceAll(raw, []byte("${1}[hidden]"))
	for _, p := range parsers {
		p(r)
	}
	// Output that stopped before the probe's last line left sections unread: the facts they
	// would have given are kept as they were, not deleted.
	if !r.out.Complete {
		r.res.Partial = true
	}
	return r.res
}

// parsers run in this order; a later one may fill in what an earlier one could not (cpuinfo
// after lscpu, dmidecode after the sysfs names).
var parsers = []func(*run){
	parseMeta,
	parseStuck,
	parseHostname,
	parseOSRelease,
	parseUname,
	parseLscpu,
	parseCPUInfo,
	parseMeminfo,
	parseDMI,
	parseLLDP,
	parsePorts,
	parseCertificates,
	parseCron,
	parseDisks,
	parseFilesystems,
	parseInterfaces,
	parsePCI,
	parseLinks,
	parseOwnBMC,
	parseRAID,
	parseGPU,
	parseCUDA,
	parseIB,
	parseIBNeighbors,
	parseServices,
	parseFailedServices,
	parseSessions,
	parseProcesses,
	parseContainers,
	parseUptime,
	parseRates,
	parseCounts,
	parseHwmon,
	parsePowerMeter,
	parseGPUState,
	parseArrays,
	parseSMART,
	parseKernelErrors,
	parseRoutes,
	parseConfig,
	parseCmdline,
	parseSecurity,
	parseTime,
	parseFQDN,
}

// run is one output being parsed.
type run struct {
	out *probe.Output
	res *collect.Result
	// meta is the probe section: who ran it and how.
	meta map[string]string
}

func newRun(out *probe.Output) *run {
	r := &run{out: out, res: &collect.Result{Facts: map[string]any{}, Missing: map[string]string{}}, meta: map[string]string{}}
	if s, ok := out.Get("probe"); ok {
		for _, line := range lines(s.Out) {
			if k, v, ok := strings.Cut(line, "="); ok {
				r.meta[k] = v
			}
		}
	}
	return r
}

// ok is the first of the named sections whose command exited 0.
func (r *run) ok(names ...string) (probe.Section, bool) {
	for _, n := range names {
		if s, found := r.out.Get(n); found && s.OK() {
			return s, true
		}
	}
	return probe.Section{}, false
}

// set reports a fact. Empty text is not a value: it is left out, so that a later source can fill
// it in and an empty field never overwrites a value seen before.
func (r *run) set(key string, v any) {
	if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
		return
	}
	r.res.Facts[key] = v
	delete(r.res.Missing, key)
}

// has tells whether a fact was reported.
func (r *run) has(key string) bool {
	_, ok := r.res.Facts[key]
	return ok
}

// miss notes keys as missing with a reason, unless they were reported.
func (r *run) miss(reason string, partial bool, keys ...string) {
	for _, k := range keys {
		if !r.has(k) {
			r.res.Missing[k] = reason
			// Only a fact that is really missing makes the run partial.
			if partial {
				r.res.Partial = true
			}
		}
	}
}

// fail notes keys as missing because none of the named sections worked, with the reason the
// first of them that ran gives.
func (r *run) fail(keys []string, names ...string) {
	reason, partial := r.why(names...)
	r.miss(reason, partial, keys...)
}

// why works out why sections gave nothing: the first that was printed decides. A section that
// timed out or failed in a way not understood makes the run partial, so that what it would have
// given is kept as it was instead of deleted.
func (r *run) why(names ...string) (reason string, partial bool) {
	for _, n := range names {
		s, found := r.out.Get(n)
		if !found {
			continue
		}
		return r.sectionWhy(s)
	}
	if !r.out.Complete {
		// The output was cut before these sections.
		return Failed, true
	}
	// The probe chose not to run them (a fallback that was not needed): nothing to read.
	return Unsupported, false
}

// timeoutCodes are the exit codes of a command that timeout stopped: GNU timeout says 124, or
// 137 when it had to kill; busybox timeout passes on the signal's 143.
var timeoutCodes = map[int]bool{124: true, 137: true, 143: true}

// sectionWhy is the reason one section gave nothing.
func (r *run) sectionWhy(s probe.Section) (string, bool) {
	switch s.Code {
	case "0":
		// The command worked and did not say this: the machine has no such thing to show.
		return Unsupported, false
	case probe.Absent:
		return NotInstalled, false
	case probe.NoRoot:
		return NeedsRoot, false
	case probe.Cut, probe.Stuck:
		return Failed, true
	}
	if code, ok := s.ExitCode(); ok && timeoutCodes[code] && r.meta["timeout"] != "" {
		return Failed, true
	}
	return classify(s.Out)
}

// Messages that say why a command could not work. They are matched as whole phrases of the
// tools' own messages, in English as the probe sets LC_ALL=C.
var (
	reNeedsRoot = regexp.MustCompile(`(?mi)(permission denied|operation not permitted|must be root|must be run as root|a password is required|are you root)`)
	// systemd tools in a container without systemd, chronyc without chronyd, lldpcli without
	// lldpd, dmidecode without firmware tables, lspci without /proc/bus/pci.
	reUnsupported = regexp.MustCompile(`(?mi)(has not been booted with systemd|failed to connect to bus|cannot talk to daemon|unable to connect to lldpd|unable to connect to socket \S*lldpd\.socket|cannot find lldpd|is lldpd running|no smbios nor dmi entry point|can't read memory from /dev/mem|/dev/mem: no such file|cannot open /proc/bus/pci|no ib devices found)`)
)

// classify reads a failed command's message.
func classify(out []byte) (string, bool) {
	switch {
	case reUnsupported.Match(out):
		return Unsupported, false
	case reNeedsRoot.Match(out):
		return NeedsRoot, false
	}
	return Failed, true
}

// small helpers shared by the parsers

// lines splits output into lines without their line breaks.
func lines(b []byte) []string {
	s := strings.ReplaceAll(string(b), "\r\n", "\n")
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimRight(s, "\n"), "\n")
}

// atoi reads a whole number, 0 when it is not one.
func atoi(s string) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// atof reads a number, 0 when it is not one. "nan" and "inf" are not: Go reads them as numbers,
// and no JSON can hold them.
func atof(s string) float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return f
}

// itoa writes a whole number.
func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// isInt tells whether text is a whole number.
func isInt(s string) bool {
	_, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return err == nil
}

// isNum tells whether text is a number.
func isNum(s string) bool {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
}

// table is the rows of a table fact, as the store keeps them: a list of objects.
type table []any

// row is one row of a table.
type row = map[string]any

// uniq makes a value unique among those seen, with " #2", " #3" behind repeats: a table's
// identity column must tell its rows apart.
func uniq(seen map[string]int, v string) string {
	seen[v]++
	if n := seen[v]; n > 1 {
		return v + " #" + strconv.Itoa(n)
	}
	return v
}

// keyValues reads "key: value" lines, the first of each key; keys are trimmed.
func keyValues(out []byte, sep string) map[string]string {
	m := map[string]string{}
	for _, line := range lines(out) {
		k, v, ok := strings.Cut(line, sep)
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if _, dup := m[k]; !dup {
			m[k] = strings.TrimSpace(v)
		}
	}
	return m
}

// unquote takes the quotes off a value in an os-release style file.
func unquote(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		inner := v[1 : len(v)-1]
		if v[0] == '"' {
			// Inside double quotes a backslash keeps the next character as it is.
			var b strings.Builder
			for i := 0; i < len(inner); i++ {
				if inner[i] == '\\' && i+1 < len(inner) {
					i++
				}
				b.WriteByte(inner[i])
			}
			return b.String()
		}
		return inner
	}
	return v
}

// trimmed is output with surrounding space gone.
func trimmed(b []byte) string { return string(bytes.TrimSpace(b)) }
