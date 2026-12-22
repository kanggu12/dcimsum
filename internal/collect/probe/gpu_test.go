package probe

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// nvidia-smi answers nothing when it is asked for a field it does not know, and what holds a clock
// down has two names. Whichever of them a driver has, or neither, the GPUs are read.
func TestGPUStateAsksAgain(t *testing.T) {
	const smi = `#!/bin/sh
case $1 in --query-gpu=*) ;; *) exit 0 ;; esac
for f in $(echo "${1#--query-gpu=}" | tr , ' '); do
	case " $KNOWN " in
	*" $f "*) ;;
	*)
		case $f in clocks*)
			echo "Field \"$f\" is not a valid field to query."
			exit 2
			;;
		esac
		;;
	esac
done
echo "asked: ${1#--query-gpu=}"
exit ${CODE:-0}
`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "nvidia-smi"), []byte(smi), 0o755); err != nil {
		t.Fatal(err)
	}
	clocks := "clocks.current.sm clocks.max.sm "
	for _, sh := range shells(t) {
		for _, c := range []struct{ name, known, code, want, not string }{
			{"an older driver", clocks + "clocks_throttle_reasons.active", "0", "clocks_throttle_reasons.active", "clocks_event"},
			{"a driver without the old name", clocks + "clocks_event_reasons.active", "0", "clocks_event_reasons.active", "clocks_throttle"},
			{"a driver without either", "", "0", "power.limit", "clocks"},
			// What fails for another reason is not asked three times, and says so.
			{"a driver that does not answer", clocks + "clocks_throttle_reasons.active", "9", "clocks_throttle_reasons.active", "clocks_event"},
		} {
			cmd := exec.Command(sh[0], append(append([]string{}, sh[1:]...), "-s")...)
			cmd.Stdin = bytes.NewReader(Script(Options{Nonce: "g1", Status: true}))
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "KNOWN="+c.known, "CODE="+c.code)
			raw, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %v\n%s", sh, err, raw)
			}
			s, ok := Split(raw, "g1").Get("nvidia-state")
			if !ok || s.Code != c.code || !strings.Contains(string(s.Out), c.want) || strings.Contains(string(s.Out), c.not) || strings.Contains(string(s.Out), "not a valid") {
				t.Errorf("%v, %s: %s %q", sh, c.name, s.Code, s.Out)
			}
		}
	}
	// Without nvidia-smi the section says that there is none, as every other does.
	cmd := exec.Command("sh", "-s")
	cmd.Stdin = bytes.NewReader(Script(Options{Nonce: "g2", Status: true}))
	raw, _ := cmd.CombinedOutput()
	if s, ok := Split(raw, "g2").Get("nvidia-state"); !ok || s.Code != Absent {
		t.Errorf("without nvidia-smi: %+v", s)
	}
}
