package parse

import (
	"encoding/json"
	"strings"
)

// cpuKeys are the facts lscpu and /proc/cpuinfo give.
var cpuKeys = []string{"cpu.model", "cpu.vendor", "cpu.sockets", "cpu.cores", "cpu.threads", "cpu.max_mhz", "cpu.numa_nodes", "cpu.hypervisor"}

// lscpuJSON is lscpu -J. util-linux 2.38 and later nest fields as children ("Model name" under
// "Vendor ID"); earlier ones give a flat list. Both are read by walking the tree.
type lscpuJSON struct {
	Lscpu []lscpuField `json:"lscpu"`
}

type lscpuField struct {
	Field    string       `json:"field"`
	Data     *string      `json:"data"`
	Children []lscpuField `json:"children"`
}

// flatten collects every field by its name without the colon; the first of a name wins (a
// machine with two kinds of core prints "Model name" once for each).
func flatten(fs []lscpuField, into map[string]string) {
	for _, f := range fs {
		k := strings.TrimSuffix(strings.TrimSpace(f.Field), ":")
		if _, dup := into[k]; !dup && f.Data != nil {
			into[k] = strings.TrimSpace(*f.Data)
		}
		flatten(f.Children, into)
	}
}

// parseLscpu reads lscpu -J, or lscpu's text when -J is too new for it.
func parseLscpu(r *run) {
	kv := map[string]string{}
	if s, ok := r.ok("lscpu"); ok {
		var j lscpuJSON
		if err := json.Unmarshal(s.Out, &j); err != nil {
			r.miss(Failed, true, cpuKeys...)
			return
		}
		flatten(j.Lscpu, kv)
	} else if s, ok := r.ok("lscpu-text"); ok {
		// "Model name:            Intel(R) ...", children indented below their parent.
		for _, line := range lines(s.Out) {
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			k = strings.TrimSpace(k)
			if _, dup := kv[k]; !dup {
				kv[k] = strings.TrimSpace(v)
			}
		}
	} else {
		// cpuinfo below may still fill these in; what it cannot stays missing then.
		return
	}
	r.set("cpu.model", kv["Model name"])
	r.set("cpu.vendor", kv["Vendor ID"])
	r.set("cpu.hypervisor", kv["Hypervisor vendor"])
	if isInt(kv["CPU(s)"]) {
		r.set("cpu.threads", atoi(kv["CPU(s)"]))
	}
	// ARM servers print "Socket(s): -" and count clusters instead.
	sockets := kv["Socket(s)"]
	if isInt(sockets) {
		r.set("cpu.sockets", atoi(sockets))
		if isInt(kv["Core(s) per socket"]) {
			r.set("cpu.cores", atoi(sockets)*atoi(kv["Core(s) per socket"]))
		}
	} else if isInt(kv["Cluster(s)"]) && isInt(kv["Core(s) per cluster"]) {
		r.set("cpu.cores", atoi(kv["Cluster(s)"])*atoi(kv["Core(s) per cluster"]))
	}
	if isNum(kv["CPU max MHz"]) {
		r.set("cpu.max_mhz", atof(kv["CPU max MHz"]))
	}
	if isInt(kv["NUMA node(s)"]) {
		r.set("cpu.numa_nodes", atoi(kv["NUMA node(s)"]))
	}
}

// parseCPUInfo fills in from /proc/cpuinfo what lscpu did not give (busybox systems have no
// lscpu), and notes what neither had.
func parseCPUInfo(r *run) {
	if s, ok := r.ok("cpuinfo"); ok {
		threads := int64(0)
		model, vendor := "", ""
		// cpu cores is per package: count it once for each physical id.
		cores := map[string]int64{}
		phys := ""
		for _, line := range lines(s.Out) {
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			k, v = strings.TrimSpace(k), strings.TrimSpace(v)
			switch k {
			case "processor":
				// Old ARM kernels print "Processor : ARMv7 ..." as the model, with a capital.
				threads++
			case "Processor":
				if model == "" && !isInt(v) {
					model = v
				}
			case "model name", "cpu model":
				if model == "" {
					model = v
				}
			case "vendor_id":
				if vendor == "" {
					vendor = v
				}
			case "physical id":
				phys = v
			case "cpu cores":
				cores[phys] = atoi(v)
			}
		}
		if !r.has("cpu.model") {
			r.set("cpu.model", model)
		}
		if !r.has("cpu.vendor") {
			r.set("cpu.vendor", vendor)
		}
		if !r.has("cpu.threads") && threads > 0 {
			r.set("cpu.threads", threads)
		}
		if !r.has("cpu.sockets") && len(cores) > 0 && !(len(cores) == 1 && cores[""] > 0) {
			r.set("cpu.sockets", int64(len(cores)))
		}
		if !r.has("cpu.cores") && len(cores) > 0 {
			var total int64
			for _, n := range cores {
				total += n
			}
			if total > 0 {
				r.set("cpu.cores", total)
			}
		}
	}
	// What neither gave: missing for the reason lscpu gives, or as not shown by this machine.
	reason, partial := r.why("lscpu", "lscpu-text")
	if _, ok := r.ok("lscpu", "lscpu-text"); ok {
		// lscpu ran and simply has no such line here (no hypervisor on bare metal).
		reason, partial = Unsupported, false
	}
	r.miss(reason, partial, cpuKeys...)
}

// parseMeminfo reads /proc/meminfo.
func parseMeminfo(r *run) {
	keys := []string{"memory.total_bytes", "memory.swap_bytes", "memory.used_bytes", "memory.swap_used_bytes"}
	s, ok := r.ok("meminfo")
	if !ok {
		r.fail(keys, "meminfo")
		return
	}
	kv := keyValues(s.Out, ":")
	// "MemTotal:       131595904 kB": kB in /proc is KiB.
	kib := func(v string) (int64, bool) {
		f := strings.Fields(v)
		if len(f) == 0 || !isInt(f[0]) {
			return 0, false
		}
		n := atoi(f[0])
		if len(f) > 1 && f[1] == "kB" {
			n *= 1024
		}
		return n, true
	}
	if n, ok := kib(kv["MemTotal"]); ok {
		r.set("memory.total_bytes", n)
		// In use is what a new program could not have: the kernel gives back its caches, and
		// counting them made every machine look full. Kernels before 3.14 do not say.
		if free, ok := kib(kv["MemAvailable"]); ok && free <= n {
			r.set("memory.used_bytes", n-free)
		}
	}
	if n, ok := kib(kv["SwapTotal"]); ok {
		r.set("memory.swap_bytes", n)
		if free, ok := kib(kv["SwapFree"]); ok && free <= n {
			r.set("memory.swap_used_bytes", n-free)
		}
	}
	if !r.has("memory.used_bytes") && r.has("memory.total_bytes") {
		r.miss(Unsupported, false, "memory.used_bytes")
	}
	r.miss(Failed, true, keys...)
}
