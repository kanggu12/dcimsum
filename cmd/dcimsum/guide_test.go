package main

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// shellWords splits a command as a shell does: at spaces, but not inside double quotes.
var shellWords = regexp.MustCompile(`"([^"]*)"|(\S+)`)

// The commands of docs/guide.md, as they are written there and in their order, on a new installation:
// whoever follows it types them, and a flag that was renamed or never there stops them at the first.
func TestGuideCommands(t *testing.T) {
	signedIn(t)
	want(t, []string{"remove-example"})
	c, err := loadClient()
	if err != nil {
		t.Fatal(err)
	}
	// What the guide does on the pages: a room, drawn in the setup.
	var made struct{ ID int64 }
	if _, err := c.do(http.MethodPost, "/sites", map[string]any{"name": "Main"}, &made); err != nil {
		t.Fatal(err)
	}
	if _, err := c.do(http.MethodPost, "/rooms", map[string]any{"site_id": made.ID, "name": "Hall A", "width_mm": 12000, "depth_mm": 9000}, &made); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "guide.md"))
	if err != nil {
		t.Fatal(err)
	}
	blocks := func(kind string) []string {
		var out []string
		for _, m := range regexp.MustCompile("(?s)```"+kind+"\n(.*?)```").FindAllStringSubmatch(string(b), -1) {
			out = append(out, m[1])
		}
		return out
	}
	list := blocks("csv")
	if len(list) != 1 {
		t.Fatalf("%d lists in the guide", len(list))
	}
	t.Chdir(t.TempDir())
	if err := os.WriteFile("servers.csv", []byte(list[0]), 0o600); err != nil {
		t.Fatal(err)
	}
	ran, order := 0, ""
	for _, line := range strings.Split(strings.Join(blocks("sh"), ""), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		// What stands in a rack by the time the guide speaks of it.
		if strings.Contains(line, "cn017") {
			if _, _, code := cli(t, "", "device", "cn017"); code != 0 {
				want(t, []string{"add", "cn017", "--rack", "A01", "--u", "20"})
				want(t, []string{"spares", "add", "Power supply 1600 W", "--room", "Hall A", "--quantity", "3"})
			}
		}
		var args []string
		for _, m := range shellWords.FindAllStringSubmatch(line, -1) {
			args = append(args, m[1]+m[2])
		}
		if args[0] != "dcimsum" {
			t.Errorf("no command of dcimsum: %s", line)
			continue
		}
		// Accounts are made on a page, and here is nobody but the admin.
		if i := slices.Index(args, "mina"); i > 0 {
			args[i] = "admin"
		}
		// The first work order of a new installation is 1; here the example's were before it.
		if strings.HasPrefix(line, "dcimsum work step 1 ") {
			args[3] = order
		}
		ran++
		out, errs, code := cli(t, "", args[1:]...)
		if m := regexp.MustCompile(`^Added work order (\d+)`).FindStringSubmatch(out); m != nil {
			order = m[1]
		}
		switch {
		case code == 0:
		// The made-up server has no BMC to turn it off by, and no cable is in its port: the command is
		// right, and these are its answers.
		case strings.HasPrefix(line, "dcimsum power off ") && !strings.Contains(errs, "flag"):
		case strings.HasPrefix(line, "dcimsum trace ") && strings.Contains(errs, "No cable is plugged into this port"):
		default:
			t.Errorf("%s\n%.600s", line, errs)
		}
	}
	if ran < 15 {
		t.Errorf("only %d commands of the guide were run", ran)
	}
}
