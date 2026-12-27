package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// The program that an MCP client starts: protocol messages on standard output and nothing else.
func TestMCPCommand(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	ask := func(method, params string) string {
		return `{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":` + params + "}\n"
	}
	list := ask("tools/list", "{}")

	if out, errs, code := cli(t, list, "mcp"); code != 1 || out != "" || !strings.Contains(errs, "not signed in: run dcimsum login URL") {
		t.Fatalf("not signed in: %d %q %q", code, out, errs)
	}
	url := server(t)
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", url); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}

	// talk runs the command with what a client says and gives back the one answer.
	talk := func(stdin string, args ...string) map[string]any {
		t.Helper()
		out, errs, code := cli(t, stdin, append([]string{"mcp"}, args...)...)
		var reply struct {
			Result map[string]any `json:"result"`
		}
		if err := json.Unmarshal([]byte(out), &reply); err != nil || code != 0 || errs != "" || reply.Result == nil {
			t.Fatalf("%v %d %q %.600q", err, code, errs, out)
		}
		return reply.Result
	}
	all := len(talk(list)["tools"].([]any))
	if n := len(talk(list, "--read-only")["tools"].([]any)); n == 0 || n >= all {
		t.Errorf("%d of %d tools with --read-only", n, all)
	}
	if n := len(talk(list, "--tools", "issues")["tools"].([]any)); n == 0 || n >= all/2 {
		t.Errorf("%d of %d tools with --tools issues", n, all)
	}
	if _, errs, code := cli(t, list, "mcp", "--tools", "cats"); code == 0 || !strings.Contains(errs, "cats") {
		t.Errorf("a part there is not: %d %q", code, errs)
	}
	add := ask("tools/call", `{"name":"add_racks","arguments":{"room":"Hall B","names":["Z1"]}}`)
	if r := talk(add, "--read-only"); r["isError"] != true {
		t.Errorf("--read-only added a rack: %v", r)
	}
	if r := talk(add, "--server", url+"/"); r["isError"] != nil {
		t.Errorf("%v", r)
	}

	// The saved token goes to no other server, and one that does not work is said at once.
	if out, errs, code := cli(t, list, "mcp", "--server", "https://dcimsum.example.net"); code != 1 || out != "" || !strings.Contains(errs, "not for --server https://dcimsum.example.net") {
		t.Errorf("another server: %d %q %q", code, out, errs)
	}
	t.Setenv("DCIMSUM_TOKEN", "dcs_nonsense")
	if out, errs, code := cli(t, list, "mcp"); code != 1 || out != "" || !strings.Contains(errs, "dcimsum login") {
		t.Errorf("a token that does not work: %d %q %q", code, out, errs)
	}
	// A server that is away may come back, so the program starts and each tool says so.
	t.Setenv("DCIMSUM_SERVER", "http://127.0.0.1:1")
	out, errs, code := cli(t, ask("tools/call", `{"name":"get_overview"}`), "mcp")
	if code != 0 || !strings.Contains(out, "isError") || !strings.Contains(out, "refused") || !strings.Contains(errs, "could not be reached") {
		t.Errorf("a server that is away: %d %q %q", code, out, errs)
	}
	if _, errs, code := cli(t, "", "mcp", "extra"); code != 1 || !strings.Contains(errs, "extra") {
		t.Errorf("a word too many: %d %q", code, errs)
	}
}
