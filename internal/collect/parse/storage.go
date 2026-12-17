package parse

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
)

// lsblkJSON is lsblk -J. util-linux before 2.33 prints every value as a string ("1" for a
// rotational disk, sizes in quotes); later ones print numbers and booleans. jsonText reads both.
type lsblkJSON struct {
	Blockdevices []map[string]any `json:"blockdevices"`
}

// jsonText is a JSON value as text: strings as they are, numbers in full, true as "1", null as "".
func jsonText(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool:
		if t {
			return "1"
		}
		return "0"
	case json.Number:
		return t.String()
	case float64:
		b, _ := json.Marshal(t)
		return string(b)
	}
	return ""
}

// diskRow makes a row of storage.disks from lsblk's fields by their lower-case names.
func diskRow(f map[string]string) row {
	return row{
		"name":       f["name"],
		"model":      strings.TrimSpace(f["model"]),
		"serial":     strings.TrimSpace(f["serial"]),
		"vendor":     strings.TrimSpace(f["vendor"]),
		"revision":   strings.TrimSpace(f["rev"]),
		"size_bytes": atoi(f["size"]),
		"rotational": f["rota"] == "1",
		"transport":  f["tran"],
		"wwn":        f["wwn"],
		"hctl":       f["hctl"],
	}
}

// Lines of lsblk -P: NAME="sda" KNAME="sda" ... with \x escapes inside the quotes.
var rePair = regexp.MustCompile(`([A-Z:-]+)="((?:[^"\\]|\\.)*)"`)

// unescapeLsblk undoes lsblk's \xNN escapes.
func unescapeLsblk(s string) string {
	if !strings.Contains(s, `\x`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) && s[i+1] == 'x' {
			if n, ok := hexByte(s[i+2 : i+4]); ok {
				b.WriteByte(n)
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// hexByte reads two hex digits.
func hexByte(s string) (byte, bool) {
	var n byte
	for _, c := range []byte(s) {
		n <<= 4
		switch {
		case c >= '0' && c <= '9':
			n |= c - '0'
		case c >= 'a' && c <= 'f':
			n |= c - 'a' + 10
		case c >= 'A' && c <= 'F':
			n |= c - 'A' + 10
		default:
			return 0, false
		}
	}
	return n, true
}

// rePartitionDisk is the name of a whole disk in /proc/partitions; partitions, RAM disks, loop
// devices, device-mapper and optical drives are not disks to list.
var rePartitionDisk = regexp.MustCompile(`^(?:(?:sd|vd|xvd|hd)[a-z]+|nvme\d+n\d+|mmcblk\d+)$`)

// parseDisks reads lsblk -J, or lsblk -P, or /proc/partitions.
func parseDisks(r *run) {
	var rows table
	switch {
	case has(r, "lsblk"):
		s, _ := r.ok("lsblk")
		var j lsblkJSON
		dec := json.NewDecoder(strings.NewReader(string(s.Out)))
		dec.UseNumber()
		if err := dec.Decode(&j); err != nil {
			r.miss(Failed, true, "storage.disks")
			return
		}
		rows = table{}
		for _, d := range j.Blockdevices {
			f := map[string]string{}
			for k, v := range d {
				f[k] = jsonText(v)
			}
			// Only whole disks; their partitions are children and are not listed.
			if f["type"] == "disk" {
				rows = append(rows, diskRow(f))
			}
		}
	case has(r, "lsblk-pairs"):
		s, _ := r.ok("lsblk-pairs")
		rows = table{}
		for _, line := range lines(s.Out) {
			f := map[string]string{}
			for _, m := range rePair.FindAllStringSubmatch(line, -1) {
				f[strings.ToLower(m[1])] = unescapeLsblk(m[2])
			}
			if f["type"] == "disk" {
				rows = append(rows, diskRow(f))
			}
		}
	case has(r, "partitions"):
		s, _ := r.ok("partitions")
		rows = table{}
		for _, line := range lines(s.Out) {
			f := strings.Fields(line)
			// "   8        0  740272 sda": 1 KiB blocks.
			if len(f) == 4 && isInt(f[2]) && rePartitionDisk.MatchString(f[3]) {
				rows = append(rows, diskRow(map[string]string{"name": f[3], "size": itoa(atoi(f[2]) * 1024)}))
			}
		}
	default:
		r.fail([]string{"storage.disks"}, "lsblk", "lsblk-pairs", "partitions")
		return
	}
	sortRows(rows, "name")
	r.set("storage.disks", []any(rows))
}

// has tells whether a section exited 0.
func has(r *run, name string) bool {
	_, ok := r.ok(name)
	return ok
}

// pseudoFS are filesystems that hold no data of their own: they are not worth a row, and on a
// container host their mounts come and go by the minute.
var pseudoFS = map[string]bool{
	"tmpfs": true, "devtmpfs": true, "overlay": true, "squashfs": true, "proc": true, "sysfs": true,
	"cgroup": true, "cgroup2": true, "devpts": true, "mqueue": true, "efivarfs": true, "debugfs": true,
	"tracefs": true, "securityfs": true, "pstore": true, "bpf": true, "hugetlbfs": true, "autofs": true,
	"fusectl": true, "configfs": true, "binfmt_misc": true, "nsfs": true, "ramfs": true, "rpc_pipefs": true,
	"shm": true, "none": true, "udev": true, "nfsd": true, "selinuxfs": true,
}

// parseFilesystems reads df -P -T -k, or df -P -k from a busybox without -T.
func parseFilesystems(r *run) {
	name := ""
	for _, n := range []string{"df", "df-plain"} {
		// df exits 1 when one filesystem could not be read (a stale NFS handle); the others
		// are listed all the same.
		if s, found := r.out.Get(n); found && (s.OK() || s.Code == "1") && strings.HasPrefix(trimmed(s.Out), "Filesystem") {
			name = n
			break
		}
	}
	if name == "" {
		r.fail([]string{"storage.filesystems"}, "df", "df-plain")
		return
	}
	s, _ := r.out.Get(name)
	typed := name == "df"
	byMount := map[string]row{}
	for i, line := range lines(s.Out) {
		f := strings.Fields(line)
		if i == 0 || len(f) < 6 {
			continue
		}
		src, fstype := f[0], ""
		rest := f[1:]
		if typed {
			if len(f) < 7 {
				continue
			}
			fstype, rest = f[1], f[2:]
		}
		// size, used, available, capacity, then the mount point, which may hold spaces.
		if !isInt(rest[0]) || !isInt(rest[1]) || !isInt(rest[2]) {
			continue
		}
		mount := strings.Join(rest[4:], " ")
		if pseudoFS[fstype] || pseudoFS[src] {
			continue
		}
		// A mount point seen twice is mounted over: the last one is what is there.
		byMount[mount] = row{
			"mount":           mount,
			"source":          src,
			"fstype":          fstype,
			"size_bytes":      atoi(rest[0]) * 1024,
			"used_bytes":      atoi(rest[1]) * 1024,
			"available_bytes": atoi(rest[2]) * 1024,
		}
	}
	rows := table{}
	for _, v := range byMount {
		rows = append(rows, v)
	}
	sortRows(rows, "mount")
	r.set("storage.filesystems", []any(rows))
}

// sortRows orders a table by a text column, so that the same machine gives the same value twice
// and the history does not see a change where there is none.
func sortRows(rows table, col string) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, _ := rows[i].(row)[col].(string)
		b, _ := rows[j].(row)[col].(string)
		return a < b
	})
}
