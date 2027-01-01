package prose

import (
	"strings"
	"testing"
)

func TestText(t *testing.T) {
	for text, want := range map[string]string{
		"Plain words.\nA second line": "Plain words.\nA second line",
		"# Before the work\n\nAsk the **team** and _wait_ for ***their*** ~~no~~ word.":              "Before the work\n\nAsk the team and wait for their no word.",
		"- [ ] Pull `eth0`\n- [x] Label **both** ends\n1. First":                                     "- [ ] Pull eth0\n- [x] Label both ends\n1. First",
		"> [!WARNING]\n> Turn it *off* first":                                                        "Turn it off first",
		"```sh\nls **/*.go\n```":                                                                     "ls **/*.go",
		"| Port | To |\n| --- | --- |\n| `1` | sw1<br>or **sw2** |\n| a\\|b | |":                     "Port, To\n1, sw1 or sw2\na|b",
		"See [the manual](https://example.org/a_b_c) or [cn1](/devices/3) or <https://example.org>.": "See the manual (https://example.org/a_b_c) or cn1 or https://example.org.",
		"![The front](/pictures/20x10-abcdefghijklmnopqrst)":                                         "The front",
		"a\n\n---\n\nb": "a\n\n\nb",
		// What is no sign stays: names, paths, sums, and what people draw.
		"rack_a_2 and snake_case_":         "rack_a_2 and snake_case_",
		"2 * 3 * 4 and 2*3*4":              "2 * 3 * 4 and 2*3*4",
		"/opt/*/bin/*, *.log and C:\\temp": "/opt/*/bin/*, *.log and C:\\temp",
		"\\*not\\* bold, \\\\server\\x":    "*not* bold, \\\\server\\x",
		"~~~~ Rack 1 ~~~~\nwords":          "~~~~ Rack 1 ~~~~\nwords",
		`D:\data\_old\*.log, CORP\svc\_a`:  `D:\data\_old\*.log, CORP\svc\_a`,
		"+ Feed A\nSSD*4, RAM*8":           "+ Feed A\nSSD*4, RAM*8",
		"*\uc804\uc6d0*\uc740 \\\\*a*":     "\uc804\uc6d0\uc740 \\a",
		"https://example.org/*a*_b_":       "https://example.org/*a*_b_",
		"**\uc804\uc6d0** \ud655\uc778":    "\uc804\uc6d0 \ud655\uc778",
		"**not closed":                     "**not closed",
		"":                                 "",
	} {
		if got := Text(text); got != want {
			t.Errorf("%q is said as %q, and not %q", text, got, want)
		}
	}
}

func TestLine(t *testing.T) {
	for text, want := range map[string]string{"\n\n- [ ] x": "[ ] x", "## **A** title\nmore": "A title", "": "", "---\n": ""} {
		if got := Line(text); got != want {
			t.Errorf("%q begins with %q, and not %q", text, got, want)
		}
	}
}

// Whatever is written, nothing but signs is lost.
func FuzzText(f *testing.F) {
	for _, s := range []string{"**a*b**", "***", "`a", "[a](", "\\", "~~x~~", "| a |\n|---|", "> > x", "```\na", "_*_*_"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		letters := func(s string) int {
			return strings.Count(s, "a") + strings.Count(s, "b") + strings.Count(s, "c")
		}
		if got := Text(s); letters(got) > letters(s) {
			t.Errorf("%q has become more: %q", s, got)
		}
	})
}
