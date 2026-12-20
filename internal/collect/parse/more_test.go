package parse

import (
	"slices"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// TestVolumes: what is on the disks comes with the name of what it is on, the same from both forms
// of lsblk, and a mirror once with both of its halves.
func TestVolumes(t *testing.T) {
	for _, c := range []struct{ section, file string }{{"lsblk", "sections/lsblk-tree-2.41.json"}, {"lsblk-pairs", "sections/lsblk-pairs-tree-2.37.txt"}} {
		res := Parse(build("root", true, fileSec(t, c.section, c.file)))
		checkContract(t, c.section, res)
		if n := len(rows(t, res, "storage.disks")); n != 4 {
			t.Errorf("%s: %d disks, want 4", c.section, n)
		}
		v := rows(t, res, "storage.volumes")
		var names []string
		for _, r := range v {
			names = append(names, r["name"].(string))
		}
		if got := strings.Join(names, " "); got != "backup md0 nvme0n1 sda1 sda2 sdb1 sdb2 sdc vg0-root vg0-swap" {
			t.Errorf("%s: %s", c.section, got)
		}
		for name, on := range map[string][]any{"sda2": {"sda"}, "md0": {"sda2", "sdb2"}, "vg0-root": {"md0"}, "backup": {"sdc"}, "nvme0n1": {}} {
			if r := find(v, "name", name); r == nil || !slices.Equal(r["parents"].([]any), on) {
				t.Errorf("%s: %s is %v, want on %v", c.section, name, r, on)
			}
		}
		for name, want := range map[string]map[string]any{
			"vg0-root": {"type": "lvm", "fstype": "xfs", "label": "root", "mount": "/", "size_bytes": int64(107374182400)},
			"vg0-swap": {"fstype": "swap", "mount": "[SWAP]"},
			"md0":      {"type": "raid1", "fstype": "LVM2_member", "mount": ""},
			"backup":   {"type": "crypt", "label": "old backups", "mount": "/srv/backup"},
			"nvme0n1":  {"type": "disk", "mount": "/scratch/a b"},
		} {
			r := find(v, "name", name)
			for k, w := range want {
				if r[k] != w {
					t.Errorf("%s: %s %s = %#v, want %#v", c.section, name, k, r[k], w)
				}
			}
		}
	}
	// A list with no end to it is cut, and so is a tree.
	var deep strings.Builder
	deep.WriteString(`{"blockdevices":[{"name":"sda","type":"disk","size":1`)
	for range 3000 {
		deep.WriteString(`,"children":[{"name":"x","type":"lvm"`)
	}
	deep.WriteString(strings.Repeat("}]", 3000) + "}]}")
	if res := Parse(build("root", true, sec{"lsblk", "0", deep.String()})); len(rows(t, res, "storage.volumes")) != 1 {
		t.Error("a deep tree was not read")
	}
	var wide strings.Builder
	wide.WriteString(`{"blockdevices":[{"name":"sda","type":"disk","size":1,"children":[{"name":"p0","type":"part"}`)
	for i := range 3000 {
		wide.WriteString(`,{"name":"lv` + itoa(int64(i)) + `","type":"lvm"}`)
	}
	wide.WriteString("]}]}")
	if res := Parse(build("root", true, sec{"lsblk", "0", wide.String()})); len(rows(t, res, "storage.volumes")) != maxVolumes {
		t.Errorf("%d volumes kept", len(rows(t, res, "storage.volumes")))
	}
}

// TestSessions: who is signed in, as logind and as who have it.
func TestSessions(t *testing.T) {
	res := Parse(build("root", true, fileSec(t, "sessions", "sections/sessions-systemd249.txt")))
	checkContract(t, "sessions", res)
	// The sign-in screen and the session that ended are nobody at the machine.
	s := rows(t, res, "sessions.signed_in")
	if len(s) != 2 {
		t.Fatalf("sessions %v", s)
	}
	if r := find(s, "session", "3"); r["user"] != "kim" || r["terminal"] != "pts/1" || r["from"] != "198.51.100.7" || r["since"] != "2026-12-16T15:12:07Z" || r["service"] != "sshd" {
		t.Errorf("3 is %v", r)
	}
	// Signed in to run something, without a terminal.
	if r := find(s, "session", "7"); r["user"] != "deploy" || r["terminal"] != "" || r["from"] != "2001:db8::15" {
		t.Errorf("7 is %v", r)
	}

	// who leaves out the year: the run was on 21 December 2026, so 31 December was last year's.
	run := func(ss ...sec) []byte {
		return []byte(strings.Replace(string(build("root", true, ss...)), "timeout=timeout -k 2 10\n", "timeout=timeout -k 2 10\ntime=1797814800\n", 1))
	}
	res = Parse(run(sec{"sessions", "1", "Failed to connect to bus: No such file or directory"}, fileSec(t, "who", "sections/who-coreutils9.1.txt")))
	checkContract(t, "who", res)
	s = rows(t, res, "sessions.signed_in")
	for term, want := range map[string][3]string{
		"pts/0": {"kim", "198.51.100.7", "2026-12-20T17:11:00Z"}, "tty1": {"root", "", "2026-12-01T08:05:00Z"}, "pts/1": {"operator", "bastion.example.net", "2025-12-31T23:59:00Z"},
	} {
		if r := find(s, "terminal", term); r == nil || r["user"] != want[0] || r["from"] != want[1] || r["since"] != want[2] {
			t.Errorf("%s is %v, want %v", term, r, want)
		}
	}
	// busybox has a heading, and how long nobody typed.
	res = Parse(run(sec{"sessions", "absent", ""}, sec{"who", "0", "USER\t\tTTY\t\tIDLE\tTIME\t\t HOST\nkim\t\tpts/0\t\t00:03\tDec 20 17:11\t 198.51.100.7\nlee\t\ttty1\t\t.\tDec 20 09:00\t \n"}))
	if s = rows(t, res, "sessions.signed_in"); len(s) != 2 || s[0]["user"] != "kim" || s[0]["from"] != "198.51.100.7" || s[1]["terminal"] != "tty1" {
		t.Errorf("busybox %v", s)
	}
	// Over mosh, in tmux and in screen there is more in the brackets than an address.
	res = Parse(run(sec{"sessions", "absent", ""}, sec{"who", "0", "kim      pts/1        Dec 20 17:11 (198.51.100.7 via mosh [1234])\nlee      pts/2        Dec 20 17:12 (tmux(3210).%0)\npark     pts/3        Dec 20 17:13 (2001:db8::7)\nchoi     :0           Dec 20 17:14 (:0)\n"}))
	s = rows(t, res, "sessions.signed_in")
	for term, want := range map[string][2]string{"pts/1": {"kim", "198.51.100.7"}, "pts/2": {"lee", "tmux(3210).%0"}, "pts/3": {"park", "2001:db8::7"}, ":0": {"choi", ":0"}} {
		if r := find(s, "terminal", term); r == nil || r["user"] != want[0] || r["from"] != want[1] {
			t.Errorf("%s is %v, want %v", term, r, want)
		}
	}
	// Nobody is an answer, and neither tool is none.
	if s = rows(t, Parse(build("root", true, sec{"sessions", "0", ""})), "sessions.signed_in"); len(s) != 0 {
		t.Errorf("nobody is %v", s)
	}
	expectMissing(t, "neither", Parse(build("root", true, sec{"who", "absent", ""})), map[string]string{"sessions.signed_in": NotInstalled})
}

// TestCUDA: the version of the driver in each of the forms nvidia-smi has had for it, and the toolkits
// installed.
func TestCUDA(t *testing.T) {
	gpu := fileSec(t, "nvidia", "sections/nvidia-smi-1gpu.txt")
	for name, c := range map[string]struct {
		ss   []sec
		want string
	}{
		// 590.48.01, 610.62 and the headings before 550, as the tests of nvidia_gpu_exporter
		// (github.com/utkuozdemir/nvidia_gpu_exporter, MIT) have them.
		"590": {[]sec{{"cuda", "0", "NVIDIA-SMI version  : 590.48.01\nNVML version        : 590.48\nDRIVER version      : 590.48.01\nCUDA Version        : 13.1\n"}}, "13.1"},
		"610": {[]sec{{"cuda", "0", "NVIDIA-SMI version  : 610.62\nNVML version        : 610.62\nKMD version         : 610.62\nCUDA version        : Deprecated, see \"CUDA UMD version\" instead\nCUDA UMD version    : 13.3\n"}}, "13.3"},
		"535": {[]sec{{"cuda", "2", "Invalid combination of input arguments. Please run 'nvidia-smi -h' for help.\n"},
			{"cuda-smi", "0", "| NVIDIA-SMI 535.129.03             Driver Version: 535.129.03   CUDA Version: 12.2     |\n"}}, "12.2"},
		"none": {[]sec{{"cuda", "0", "CUDA Version        : N/A\n"}}, ""},
	} {
		res := Parse(build("root", true, append(c.ss, gpu)...))
		checkContract(t, name, res)
		if got, _ := res.Facts["gpu.cuda_version"].(string); got != c.want {
			t.Errorf("%s: %q, want %q (missing %q)", name, got, c.want, res.Missing["gpu.cuda_version"])
		}
	}
	toolkit := sec{"cuda-toolkit", "0", `==> /usr/local/cuda/version.json <==
{
   "cuda" : {
      "name" : "CUDA SDK",
      "version" : "12.2.2"
   },
   "nvcc" : {
      "name" : "CUDA NVCC",
      "version" : "12.2.140"
   }
}

==> /usr/local/cuda-12.2/version.json <==
{"cuda" : {"name" : "CUDA SDK", "version" : "12.2.2"}}

==> /usr/local/cuda-9.2/version.txt <==
CUDA Version 9.2.148

==> nvcc <==
nvcc: NVIDIA (R) Cuda compiler driver
Cuda compilation tools, release 12.2, V12.2.140
`}
	res := Parse(build("root", true, gpu, toolkit))
	checkContract(t, "toolkits", res)
	if got := res.Facts["gpu.cuda_toolkits"].([]any); !slices.Equal(got, []any{"9.2.148", "12.2.2"}) {
		t.Errorf("toolkits %v", got)
	}
	// A distribution's package has the compiler and no folder.
	res = Parse(build("root", true, gpu, sec{"cuda-toolkit", "0", "==> nvcc <==\nCuda compilation tools, release 11.5, V11.5.119\n"}))
	if got := res.Facts["gpu.cuda_toolkits"].([]any); !slices.Equal(got, []any{"11.5"}) {
		t.Errorf("nvcc alone: %v", got)
	}
	// Without a GPU there is nothing to say of it.
	res = Parse(build("root", true, sec{"lspci", "0", "Slot:\t0000:02:00.0\nClass:\tVGA compatible controller [0300]\nVendor:\tMatrox [102b]\nDevice:\tG200 [0536]\n"}, sec{"nvidia", "absent", ""}, sec{"cuda", "absent", ""}, sec{"cuda-toolkit", "0", ""}))
	expectMissing(t, "no GPU", res, map[string]string{"gpu.cuda_version": Unsupported, "gpu.cuda_toolkits": Unsupported})
}

// TestIBNeighbors reads what the real smpquery says of a simulated fabric (test/ibsim.sh): a switch
// with a name, one nobody named, a module of a director, and another machine.
func TestIBNeighbors(t *testing.T) {
	ibstat := ""
	for _, n := range []string{"0", "1", "2", "3"} {
		ibstat += "CA 'mlx5_" + n + "'\n\tCA type: MT4123\n\tNode GUID: 0x00000000001" + n + "0000\n\tPort 1:\n\t\tState: Active\n\t\tPhysical state: LinkUp\n\t\tRate: 200\n\t\tPort GUID: 0x00000000001" + n + "0001\n\t\tLink layer: InfiniBand\n"
	}
	// The second adapter has an interface on it, whose address ends in the port's GUID.
	ip := sec{"ip-addr", "0", `[{"ifindex":5,"ifname":"ib0","flags":["UP"],"mtu":2044,"operstate":"UP","link_type":"infiniband","address":"00:00:10:49:fe:80:00:00:00:00:00:00:00:00:00:00:00:11:00:01","addr_info":[]}]`}
	res := Parse(build("root", true, sec{"ibstat", "0", ibstat}, ip, fileSec(t, "ib-neighbors", "sections/ib-neighbors.txt")))
	checkContract(t, "ib", res)
	got := map[string]model.ObservedNeighbor{}
	for _, n := range res.IBNeighbors {
		got[n.LocalPort] = n
	}
	for _, want := range []model.ObservedNeighbor{
		{LocalPort: "mlx5_0/1", SystemName: "ib-sw1", PortID: "1", ChassisID: "0x0000000000200000"},
		{LocalPort: "ib0", LocalAlias: "mlx5_1/1", SystemName: "0x0000000000210000", PortID: "5", ChassisID: "0x0000000000210000"},
		{LocalPort: "mlx5_2/1", SystemName: "ib-core", PortID: "L04/7", ChassisID: "0x0000000000220000"},
		{LocalPort: "mlx5_3/1", SystemName: "gpu02", PortID: "mlx5_0/1", ChassisID: "0x0000000000140000"},
	} {
		want.Medium = model.InfiniBand
		if got[want.LocalPort] != want {
			t.Errorf("%s sees %+v, want %+v", want.LocalPort, got[want.LocalPort], want)
		}
	}
	n := rows(t, res, "ib.neighbors")
	if r := find(n, "local_port", "mlx5_3/1"); r["node_type"] != "adapter" || r["description"] != "gpu02 mlx5_0" {
		t.Errorf("the machine is %v", r)
	}
	if r := find(n, "local_port", "mlx5_0/1"); r["node_type"] != "switch" || r["node_guid"] != "0x0000000000200000" {
		t.Errorf("the switch is %v", r)
	}

	// A port whose other end did not answer is left out, and the others stand.
	res = Parse(build("root", true, sec{"ibstat", "0", ibstat}, sec{"ib-neighbors", "0", "==> mlx5_0/1 <==\nibwarn: [12] mad_rpc: _do_madrpc failed; dport (DR path slid 65535; dlid 65535; 0,1)\nsmpquery: iberror: failed: operation nodeinfo: node info query failed\n==> mlx5_1/1 <==\nNodeType:........................Switch\nSystemGuid:......................0x0000000000210000\nGuid:............................0x0000000000210000\nLocalPort:.......................5\nNode Description:...SwitchX -  Mellanox Technologies\n"}))
	if len(res.IBNeighbors) != 1 || res.IBNeighbors[0].LocalPort != "mlx5_1/1" {
		t.Errorf("one that did not answer: %+v", res.IBNeighbors)
	}
	// What was seen is kept when it could not be asked this time, and goes with the adapters.
	res = Parse(build("root", true, sec{"ibstat", "0", ibstat}, sec{"ib-neighbors", "noroot", ""}))
	if res.IBNeighbors != nil {
		t.Errorf("without root: %+v", res.IBNeighbors)
	}
	expectMissing(t, "without root", res, map[string]string{"ib.neighbors": NeedsRoot})
	res = Parse(build("root", true, sec{"ibstat", "absent", ""}, sec{"ib-sys", "2", ""}, sec{"ib-neighbors", "absent", ""}))
	if res.IBNeighbors == nil || len(res.IBNeighbors) != 0 {
		t.Errorf("no adapter: %+v", res.IBNeighbors)
	}
}
