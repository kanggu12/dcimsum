package shell

import (
	"os/exec"
	"testing"
)

// What is printed to be pasted comes back from a real shell as the words it was made of.
func TestLineIsReadBack(t *testing.T) {
	for _, words := range [][]string{
		{"/home/ann/.local/bin/dcimsum", "--listen", ":80"},
		{"my bin/dcimsum", "it's", `a "b" $HOME`, "", "*", `back\slash`, "~", "a;b", "50%", "서버실"},
	} {
		args := []string{"-c", `for w; do printf '%s\n' "$w"; done`, "sh"}
		want, err := exec.Command("sh", append(args, words...)...).Output()
		if err != nil {
			t.Fatal(err)
		}
		got, err := exec.Command("sh", "-c", "set -- "+Line(words...)+`; for w; do printf '%s\n' "$w"; done`).Output()
		if err != nil || string(got) != string(want) {
			t.Errorf("%s is read as\n%swant\n%s(%v)", Line(words...), got, want, err)
		}
	}
	// An ordinary path stays readable.
	if got := Line("sudo", "/usr/local/bin/dcimsum", "--public-url", "https://dcim.example.com"); got != "sudo /usr/local/bin/dcimsum --public-url https://dcim.example.com" {
		t.Errorf("%s", got)
	}
}
