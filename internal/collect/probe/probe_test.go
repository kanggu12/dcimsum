package probe

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestSplit cuts an output into its sections.
func TestSplit(t *testing.T) {
	raw := "login banner\n" +
		"@@dcimsum probe 0 n1@@\nversion=1\n" +
		"@@dcimsum hostname 0 n1@@\nhost-a\n" +
		"@@dcimsum lscpu absent n1@@\n" +
		"@@dcimsum hostname 0 n1@@\nsecond\n" +
		"@@dcimsum cmdline 0 n1@@\nro\n@@dcimsum dmidecode 0 other@@\nSerial Number: FAKE\n" +
		"@@dcimsum end 0 n1@@\n" +
		"@@dcimsum after 0 n1@@\nignored\n"
	out := Split([]byte(raw), "")
	if !out.Complete {
		t.Fatal("the end line was not seen")
	}
	if s, ok := out.Get("hostname"); !ok || string(s.Out) != "host-a" || !s.OK() {
		t.Fatalf("hostname %+v: the first of a repeated section is kept", s)
	}
	if s, ok := out.Get("lscpu"); !ok || s.Code != Absent || len(s.Out) != 0 {
		t.Fatalf("lscpu %+v", s)
	}
	// A header with another nonce is text of the section it is in: a process on the target
	// that prints one cannot make up a section.
	if _, ok := out.Get("dmidecode"); ok {
		t.Fatal("a header with a wrong nonce made a section")
	}
	if s, _ := out.Get("cmdline"); !strings.Contains(string(s.Out), "FAKE") {
		t.Fatalf("cmdline %q", s.Out)
	}
	if _, ok := out.Get("after"); ok {
		t.Fatal("a section after the end was read")
	}
	if c, ok := (Section{Code: "124"}).ExitCode(); !ok || c != 124 {
		t.Fatal("exit code")
	}
	if _, ok := (Section{Code: Cut}).ExitCode(); ok {
		t.Fatal("cut has no exit code")
	}
	// An output cut off before the end is not complete.
	if Split([]byte("@@dcimsum probe 0 n@@\nx\n"), "").Complete {
		t.Fatal("complete without the end line")
	}
	if len(Split(nil, "").Sections) != 0 {
		t.Fatal("sections from nothing")
	}
}

// TestHeader: only a whole header line with exactly a name, a code and a nonce counts.
func TestHeader(t *testing.T) {
	for _, line := range []string{"@@dcimsum a 0@@", "@@dcimsum a 0 n x@@", "x @@dcimsum a 0 n@@", "@@dcimsum a 0 n@@ x", "@@dcimsum a 0 n"} {
		if _, _, _, ok := header([]byte(line)); ok {
			t.Errorf("%q read as a header", line)
		}
	}
	if n, c, w, ok := header([]byte("@@dcimsum lsblk 1 abc@@")); !ok || n != "lsblk" || c != "1" || w != "abc" {
		t.Fatal("a good header was refused")
	}
}

// TestScriptSettings: the settings go first, the nonce is a plain word, sudo modes outside the
// three known ones are none, and a password is sent only for password mode.
func TestScriptSettings(t *testing.T) {
	s := string(Script(Options{Nonce: "a b;$(x)", Sudo: "nopasswd", Password: "secret"}))
	if !strings.HasPrefix(s, "DCIMSUM_NONCE=abx\nDCIMSUM_SUDO=nopasswd\n") {
		t.Fatalf("start %q", s[:60])
	}
	if strings.Contains(s, "secret") {
		t.Fatal("a password was sent for nopasswd")
	}
	if s := string(Script(Options{Sudo: "yes please"})); !strings.HasPrefix(s, "DCIMSUM_NONCE=0\nDCIMSUM_SUDO=none\n") {
		t.Fatalf("start %q", s[:60])
	}
	if s := string(Script(Options{Sudo: "password", Password: "a\nb"})); strings.Contains(s, "DCIMSUM_PW='") {
		t.Fatal("a password with a line break was sent")
	}
}

// shells are the shells on this machine to run the probe with.
func shells(t *testing.T) [][]string {
	var out [][]string
	for _, sh := range [][]string{{"sh"}, {"dash"}, {"bash", "--posix"}, {"bash"}, {"busybox", "sh"}} {
		if _, err := exec.LookPath(sh[0]); err == nil {
			out = append(out, sh)
		}
	}
	if len(out) == 0 {
		t.Skip("no shell")
	}
	return out
}

// TestQuote: a quoted word comes back as it was in every shell, whatever it holds.
func TestQuote(t *testing.T) {
	for _, sh := range shells(t) {
		for _, s := range []string{"", "plain", "it's", `a"b`, "$(id) `id` $HOME \\ ; & | *", "'''", "\u00fcn\u00ef\tcode"} {
			args := append(append([]string{}, sh[1:]...), "-c", `eval "X=$1"; printf %s "$X"`, "sh", quote(s))
			got, err := exec.Command(sh[0], args...).Output()
			if err != nil || string(got) != s {
				t.Errorf("%v: %q came back as %q (%v)", sh, s, got, err)
			}
		}
	}
}

// TestRunScript runs the whole probe in each shell there is. The tests run in a throwaway
// container, and the probe only reads.
func TestRunScript(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the probe")
	}
	const pw = "pa ss'wd! $(x)"
	for _, sh := range shells(t) {
		t.Logf("running the probe with %v", sh)
		cmd := exec.Command(sh[0], append(append([]string{}, sh[1:]...), "-s")...)
		cmd.Stdin = bytes.NewReader(Script(Options{Nonce: "t1", Sudo: "password", Password: pw}))
		raw, err := cmd.CombinedOutput()
		if err != nil {
			t.Errorf("%v: %v\n%s", sh, err, raw)
			continue
		}
		if bytes.Contains(raw, []byte("pa ss")) {
			t.Errorf("%v: the password is in the output", sh)
		}
		out := Split(raw, "t1")
		if !out.Complete {
			t.Errorf("%v: the probe did not finish:\n%s", sh, raw)
			continue
		}
		// Every section of the script is there, in one of its forms.
		for _, want := range [][]string{
			{"probe"}, {"hostname"}, {"os-release"}, {"uname"}, {"lscpu", "lscpu-text"}, {"cpuinfo"}, {"files"}, {"lines"},
			{"dmi-id"}, {"dmidecode"}, {"lldp"}, {"ports", "ports-netstat"}, {"cron"}, {"lsblk", "lsblk-pairs", "partitions"},
			{"df", "df-plain"}, {"ip-addr", "ip-addr-text"}, {"net-sys"}, {"lspci", "lspci-mm"}, {"nvidia"},
			{"ibstat", "ib-sys"}, {"ofed"}, {"sminfo"}, {"services"}, {"ps-cpu", "ps-busybox"}, {"cmdline"}, {"security"},
			{"timedatectl", "timedatectl-status"}, {"chrony"}, {"fqdn"},
			{"cuda"}, {"cuda-toolkit"}, {"ib-neighbors"}, {"raid"}, {"who", "sessions"},
		} {
			found := false
			for _, n := range want {
				_, ok := out.Get(n)
				found = found || ok
			}
			if !found {
				t.Errorf("%v: no section %v", sh, want)
			}
		}
		if s, _ := out.Get("hostname"); !s.OK() || len(s.Out) == 0 {
			t.Errorf("%v: hostname %+v", sh, s)
		}
		if s, _ := out.Get("probe"); !bytes.Contains(s.Out, []byte("version="+Version+"\n")) {
			t.Errorf("%v: probe section %q", sh, s.Out)
		}
		// No shell complained about the script itself.
		for _, bad := range []string{"syntax error", "Syntax error", "bad substitution", "parameter not set"} {
			if bytes.Contains(raw, []byte(bad)) {
				t.Errorf("%v: %q in the output", sh, bad)
			}
		}
	}
}

// TestRunWhoScript runs the short script that only asks which machine it is, in each shell there
// is. It has the sections that tell one from another and none of the rest.
func TestRunWhoScript(t *testing.T) {
	const pw = "pa ss'wd! $(x)"
	for _, sh := range shells(t) {
		cmd := exec.Command(sh[0], append(append([]string{}, sh[1:]...), "-s")...)
		cmd.Stdin = bytes.NewReader(WhoScript(Options{Nonce: "t1", Sudo: "password", Password: pw}))
		raw, err := cmd.CombinedOutput()
		if err != nil {
			t.Errorf("%v: %v\n%s", sh, err, raw)
			continue
		}
		if bytes.Contains(raw, []byte("pa ss")) {
			t.Errorf("%v: the password is in the output", sh)
		}
		out := Split(raw, "t1")
		if s, _ := out.Get("hostname"); !out.Complete || !s.OK() || len(s.Out) == 0 {
			t.Errorf("%v: complete %t, hostname %+v", sh, out.Complete, s)
		}
		for _, n := range []string{"os-release", "dmi-id", "ip-addr", "net-sys"} {
			if _, ok := out.Get(n); !ok {
				t.Errorf("%v: no section %s", sh, n)
			}
		}
		if len(out.Sections) > 8 {
			t.Errorf("%v: %d sections", sh, len(out.Sections))
		}
	}
}

// TestRunTools runs the probe with made-up tools in PATH, to see which of them it asks and what for:
// a controller is told of by one tool only, the progress of a rebuild is asked for where there is
// one, and the session the probe runs in is nobody signed in.
func TestRunTools(t *testing.T) {
	if testing.Short() || os.Getuid() != 0 {
		t.Skip("runs the probe as root")
	}
	const answer = `{"Controllers":[{"Command Status":{"Controller":0},"Response Data":{"PD LIST":[{"EID:Slt" : " :1","State":"%s"}]}}]}`
	tool := func(t *testing.T, dir, name, script string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		storcli, perccli string
		want, not        []string
	}{
		"StorCLI has the controller": {fmt.Sprintf(answer, "Onln"), fmt.Sprintf(answer, "Onln"),
			[]string{"storcli", "storcli-arrays", "storcli-disks", "storcli-disks-direct"}, []string{"perccli", "storcli-rebuild"}},
		"StorCLI has none": {`{"Controllers":[{"Command Status":{"Status":"Failure","Description":"No Controller found"}}]}`, fmt.Sprintf(answer, "Rbld"),
			[]string{"storcli", "perccli", "perccli-arrays", "perccli-disks", "perccli-rebuild"}, []string{"storcli-arrays"}},
	} {
		for _, sh := range shells(t) {
			dir := t.TempDir()
			// Each says what it was asked after its answer.
			tool(t, dir, "storcli64", "echo '"+c.storcli+"'; echo \"$*\"")
			tool(t, dir, "perccli64", "echo '"+c.perccli+"'; echo \"$*\"")
			tool(t, dir, "ssacli", `echo "$*"`)
			own := "cat /proc/self/sessionid"
			tool(t, dir, "loginctl", `case $1 in list-sessions) `+own+` ; echo; echo "   7 1000 kim"; echo "c2 1001 lee seat0" ;; *) echo "TZ=$TZ $*" ;; esac`)
			cmd := exec.Command(sh[0], append(append([]string{}, sh[1:]...), "-s")...)
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
			cmd.Stdin = bytes.NewReader(Script(Options{Nonce: "t2", Sudo: "none"}))
			raw, err := cmd.CombinedOutput()
			if err != nil {
				t.Errorf("%s %v: %v", name, sh, err)
				continue
			}
			out := Split(raw, "t2")
			for _, n := range c.want {
				if s, ok := out.Get(n); !ok || !s.OK() {
					t.Errorf("%s %v: section %s is %+v", name, sh, n, s)
				}
			}
			for _, n := range c.not {
				if _, ok := out.Get(n); ok {
					t.Errorf("%s %v: section %s was printed", name, sh, n)
				}
			}
			if s, _ := out.Get("ssacli"); string(s.Out) != "ctrl all show config detail" {
				t.Errorf("%s %v: ssacli was asked %q", name, sh, s.Out)
			}
			if s, _ := out.Get("sessions"); !strings.HasPrefix(string(s.Out), "TZ=UTC show-session 7 c2 --no-pager -p Id") {
				t.Errorf("%s %v: sessions %q", name, sh, s.Out)
			}
			if _, ok := out.Get("who"); ok {
				t.Errorf("%s %v: who was asked though logind answered", name, sh)
			}
		}
	}
}

// TestDeadFileServer: df that hangs is stopped once and not started a second time, and the machine's own file systems
// are read without it.
func TestDeadFileServer(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for a command to be stopped")
	}
	bin := t.TempDir()
	calls := filepath.Join(bin, "calls")
	fake := "#!/bin/sh\necho \"$*\" >>" + calls + "\ncase $1 in -l) ;; *) exec sleep 60 ;; esac\n" +
		"echo 'Filesystem Type 1024-blocks Used Available Capacity Mounted on'\necho '/dev/sda1 ext4 1000 100 900 10% /'\n"
	if err := os.WriteFile(filepath.Join(bin, "df"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-s")
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
	cmd.Stdin = bytes.NewReader(Script(Options{Nonce: "t1", Status: true, Once: true}))
	raw, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	out := Split(raw, "t1")
	if s, _ := out.Get("df"); s.Code != "124" && s.Code != "143" {
		t.Errorf("df ended with %q", s.Code)
	}
	if s, ok := out.Get("df-local"); !ok || !s.OK() || !strings.Contains(string(s.Out), "/dev/sda1") {
		t.Errorf("df-local %+v", s)
	}
	if s, ok := out.Get("mounts-hung"); !ok || !s.OK() {
		t.Errorf("mounts-hung %+v", s)
	}
	if b, _ := os.ReadFile(calls); string(b) != "-P -T -k\n-l -P -T -k\n" {
		t.Errorf("df was run with %q", b)
	}
	if !out.Complete {
		t.Error("the probe did not come to its end")
	}
}

// TestOnlyTheSensorsThatAreUsed: an NVMe disk gets a command for each read of its temperature, so its file is not
// opened, and the meter of a machine is not where nobody needs it.
func TestOnlyTheSensorsThatAreUsed(t *testing.T) {
	dir := t.TempDir()
	for i, chip := range []string{"nvme", "coretemp", "mlx5", "power_meter", "k10temp"} {
		at := filepath.Join(dir, fmt.Sprintf("hwmon%d", i))
		if err := os.MkdirAll(filepath.Join(at, "device"), 0o755); err != nil {
			t.Fatal(err)
		}
		for name, v := range map[string]string{"name": chip, "temp1_input": "41000", "temp2_input": "52000", "device/power1_average": "310000000"} {
			if err := os.WriteFile(filepath.Join(at, name), []byte(v+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	files := func(o Options) string {
		t.Helper()
		o.Nonce, o.Status, o.Once = "n1", true, true
		script := strings.ReplaceAll(string(Script(o)), "/sys/class/hwmon", dir)
		out, err := exec.Command("sh", "-c", script).CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		s, _ := Split(out, "n1").Get("files")
		var got []string
		for _, line := range strings.Split(string(s.Out), "\n") {
			if rest, ok := strings.CutPrefix(line, dir+"/"); ok {
				got = append(got, rest)
			}
		}
		return strings.Join(got, " ")
	}
	const cpus = "hwmon1/name:coretemp hwmon1/temp1_input:41000 hwmon1/temp2_input:52000 "
	const amd = "hwmon4/name:k10temp hwmon4/temp1_input:41000 hwmon4/temp2_input:52000"
	if got := files(Options{}); got != cpus+"hwmon3/name:power_meter hwmon3/device/power1_average:310000000 "+amd {
		t.Errorf("read: %s", got)
	}
	if got := files(Options{NoWatts: true}); got != cpus+amd {
		t.Errorf("read without the watts: %s", got)
	}
}
