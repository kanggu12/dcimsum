package parse

import (
	"path"
	"regexp"
	"strings"

	"github.com/kanggu12/dcimsum/internal/collect/probe"
)

// The probe reads the small files of /proc and /sys with one command for all of them, and what it prints is
// cut here into what each parser reads. Output kept from before that has a section for each instead, and is
// read as it is.

// fileSections are the sections made of files, with the pattern of the files each is of.
var fileSections = []struct {
	name  string
	files *regexp.Regexp
	// line is how a line of a file goes into the section: as it is, or with what tells the file.
	line func(file, value string) string
}{
	{"uptime", regexp.MustCompile(`^/proc/(uptime|loadavg)$`), plainLine},
	{"boot-id", regexp.MustCompile(`^/proc/sys/kernel/random/boot_id$`), plainLine},
	{"meminfo", regexp.MustCompile(`^/proc/meminfo$`), plainLine},
	{"mdstat", regexp.MustCompile(`^/proc/mdstat$`), plainLine},
	{"hwmon", regexp.MustCompile(`^/sys/class/hwmon/hwmon\d+/(name|temp\d+_input)$`), wholeLine},
	{"power-meter", regexp.MustCompile(`^/sys/class/hwmon/hwmon\d+/(name|(device/)?power1_average)$`), wholeLine},
	{"edac", regexp.MustCompile(`^/sys/devices/system/edac/mc/`), below("/sys/devices/system/edac/mc/")},
	{"throttle", regexp.MustCompile(`^/sys/devices/system/cpu/cpu\d+/(thermal_throttle/package_throttle_count|topology/physical_package_id)$`), below("/sys/devices/system/cpu/")},
	{"aer", regexp.MustCompile(`^/sys/bus/pci/devices/[^/]+/aer_dev_\w+$`), below("/sys/bus/pci/devices/")},
}

func plainLine(_, value string) string    { return value }
func wholeLine(file, value string) string { return file + ":" + value }
func below(dir string) func(file, value string) string {
	return func(file, value string) string { return strings.TrimPrefix(file, dir) + ":" + value }
}

// rateParts are the files whose counters make the rates, by the part of the section they go into.
var rateParts = map[string]string{
	"/proc/uptime": "@uptime", "/proc/stat": "@cpu", "/proc/net/dev": "@net", "/proc/diskstats": "@disk", "/proc/vmstat": "@oom",
	"/proc/pressure/cpu": "@stall", "/proc/pressure/memory": "@stall", "/proc/pressure/io": "@stall",
}

// splitFiles adds the sections made of files to an output that has them in one.
func splitFiles(out *probe.Output) {
	all, ok := out.Get("files")
	if !ok {
		return
	}
	some, _ := out.Get("lines")
	add := func(name, code, text string) {
		if _, there := out.Get(name); !there {
			out.Sections = append(out.Sections, probe.Section{Name: name, Code: code, Out: []byte(text)})
		}
	}
	// grep says 2 when one of the files was not there, which is as it is on most machines.
	if c, ok := all.ExitCode(); !ok || c > 2 {
		for _, s := range fileSections {
			add(s.name, all.Code, "")
		}
		add("rates", all.Code, "")
		return
	}
	text := make([]strings.Builder, len(fileSections))
	parts := map[string]*strings.Builder{}
	each := func(b []byte, into map[string]*strings.Builder, f func(file, value string)) {
		for _, line := range lines(b) {
			// The names of these files have no colon but in those of PCI devices, where the file is the last part.
			m := reFile.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			if p := rateParts[m[1]]; p != "" {
				if into[p] == nil {
					into[p] = &strings.Builder{}
				}
				v := m[2]
				if p == "@stall" {
					v = m[1] + ":" + v
				}
				into[p].WriteString(v + "\n")
			}
			if f != nil {
				f(m[1], m[2])
			}
		}
	}
	sort := func(file, value string) {
		for i, s := range fileSections {
			if s.files.MatchString(file) {
				text[i].WriteString(s.line(file, value) + "\n")
			}
		}
	}
	each(all.Out, parts, sort)
	each(some.Out, parts, sort)
	for i, s := range fileSections {
		if s.name == "mdstat" && text[i].Len() == 0 {
			// The kernel has no software RAID at all: said as cat says it.
			add("mdstat", "1", "cat: /proc/mdstat: No such file or directory")
			continue
		}
		add(s.name, "0", strings.TrimSuffix(text[i].String(), "\n"))
	}
	write := func(parts map[string]*strings.Builder) string {
		var b strings.Builder
		for _, p := range []string{"@uptime", "@cpu", "@net", "@disk", "@stall", "@oom"} {
			b.WriteString(p + "\n")
			if parts[p] != nil {
				b.WriteString(parts[p].String())
			}
		}
		return b.String()
	}
	rates := write(parts)
	if again, ok := out.Get("files-again"); ok {
		linesAgain, _ := out.Get("lines-again")
		second := map[string]*strings.Builder{}
		each(again.Out, second, nil)
		each(linesAgain.Out, second, nil)
		rates += "@again\n" + write(second)
	}
	add("rates", "0", strings.TrimSuffix(rates, "\n"))
}

// hwmonLines are the sensors in the files of hwmon as "chip value", of the chips asked for: each folder has the
// name of its chip in one file and each reading in another.
func hwmonLines(out []byte, chips ...string) []string {
	name := map[string]string{}
	type reading struct{ dir, value string }
	var all []reading
	for _, line := range lines(out) {
		m := reFile.FindStringSubmatch(line)
		if m == nil {
			// As the probe printed it before: the chip and its reading.
			if f := strings.Fields(line); len(f) == 2 {
				all = append(all, reading{f[0], f[1]})
				name[f[0]] = f[0]
			}
			continue
		}
		dir := strings.TrimSuffix(path.Dir(m[1]), "/device")
		if path.Base(m[1]) == "name" {
			name[dir] = m[2]
			continue
		}
		all = append(all, reading{dir, m[2]})
	}
	var got []string
	for _, r := range all {
		for _, c := range chips {
			if name[r.dir] == c {
				got = append(got, c+" "+r.value)
			}
		}
	}
	return got
}

// stuckTools are the commands behind the sections that a probe leaves out while one of an earlier run is still
// stuck in the kernel.
var stuckTools = map[string]string{"nvidia-state": "nvidia-smi", "nvidia": "nvidia-smi", "cuda-smi": "nvidia-smi", "df": "df", "smart": "smartctl", "lsblk": "lsblk"}

// parseStuck reads which commands of an earlier run the kernel has not let go of.
func parseStuck(r *run) {
	got := []any{}
	seen := map[string]bool{}
	for _, s := range r.out.Sections {
		if tool := stuckTools[s.Name]; s.Code == probe.Stuck && tool != "" && !seen[tool] {
			seen[tool] = true
			got = append(got, tool)
		}
	}
	// Said also when there is none, by a probe that looks; one that read nothing has nothing to say.
	if _, ok := r.out.Get("files"); ok || len(got) > 0 {
		r.set("system.stuck", got)
		return
	}
	r.miss(Unsupported, false, "system.stuck")
}
