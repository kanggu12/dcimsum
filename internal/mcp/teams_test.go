package mcp

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
)

// Somebody of one team asks every tool that reads: none of them says a name of what is not the team's. The tools are over
// the API with the person's own token, so there is nothing of their own to keep here, but for what they work out themselves.
func TestToolsForOneTeam(t *testing.T) {
	l := newLab(t)
	const password = "correct horse battery"
	// A user is added on a page of somebody signed in, and not with a token.
	session := func(name string) func(path string, in, out any) {
		jar, _ := cookiejar.New(nil)
		client, csrf := &http.Client{Jar: jar}, ""
		ask := func(path string, in, out any) {
			t.Helper()
			b, _ := json.Marshal(in)
			req, _ := http.NewRequest("POST", l.url+"/api/v1"+path, bytes.NewReader(b))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-CSRF-Token", csrf)
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if b, _ = io.ReadAll(resp.Body); resp.StatusCode > 299 || json.Unmarshal(b, out) != nil {
				t.Fatalf("%s: %d %s", path, resp.StatusCode, b)
			}
		}
		var me struct{ CSRF string }
		ask("/auth/login", obj{"username": name, "password": password}, &me)
		csrf = me.CSRF
		return ask
	}
	var user struct{ ID int64 }
	session("admin")("/users", obj{"username": "aria", "password": password, "role": "operator", "everywhere": false}, &user)
	l.works(admin, "save_team", obj{"team": "AI research", "members": []string{"aria"}}, `"aria"`)
	var made struct{ Text string }
	session("aria")("/tokens", obj{"name": "test", "scope": "operator"}, &made)
	l.tokens["aria"] = made.Text

	// What is there and not theirs. A07 has a switch of the team Network in it.
	foreign := []string{"cn001", "leaf-a07", "leaf-a01", "spine1", "st01", `"A01"`, `"B01"`, `"N01"`, "Platform", "UPS-A Hall", "the.viewer", "198.51.100.200", "Hall B"}
	check := func(name string, args any, text string) {
		for _, word := range foreign {
			if strings.Contains(text, word) {
				i := strings.Index(text, word)
				t.Errorf("%s %v says %s: ...%s", name, args, word, text[max(0, i-150):min(len(text), i+60)])
			}
		}
	}
	with := map[string]any{
		"get_device": obj{"device": "gpu01"}, "compare_devices": obj{"devices": []string{"gpu01", "gpu02"}}, "get_metrics": obj{"device": "gpu01"}, "get_timeline": obj{"device": "gpu01"},
		"get_forecast": obj{"device": "gpu01"}, "get_rack": obj{"rack": "A07"}, "search": obj{"query": "a0"}, "find_free_space": obj{"height_u": 1}, "get_model": obj{"model": "EX-8800"},
		"get_ports": obj{"device": "gpu01"}, "get_macs": obj{"device": "gpu01"}, "trace_cable": obj{"device": "gpu01", "port": "ib0"}, "list_events": obj{}, "api_search": obj{"query": "racks"},
	}
	tried := 0
	for _, tool := range l.mcp.tools {
		if !tool.reads || strings.HasPrefix(tool.Name, "api_") {
			continue
		}
		args := with[tool.Name]
		if args == nil {
			args = obj{}
		}
		text, bad := l.tool("aria", tool.Name, args)
		check(tool.Name, args, text)
		if !bad {
			tried++
		}
	}
	if tried < 30 {
		t.Errorf("only %d tools answered", tried)
	}
	l.works("aria", "list_devices", nil, `"gpu01"`, `"cn-new1"`, `"total":10`)
	l.works("aria", "list_racks", nil, `"A07"`, `"A08"`, `"B03"`, `"total":3`)
	// The unit of the switch is taken, and by what is not said.
	rack := l.works("aria", "get_rack", obj{"rack": "A07"}, `"units_of_other_teams":["42"]`)
	if free := in(t, rack, "free_units").([]any); strings.Contains(free[len(free)-1].(string), "42") {
		t.Errorf("a unit that is taken is free: %v", free)
	}
	for _, op := range []string{"listDevices", "listRacks", "listSites", "listCables", "listIssues", "getOverview", "listUsers", "listAudit"} {
		text, _ := l.tool("aria", "api_call", obj{"operation": op})
		check("api_call", op, text)
	}
	l.fails("aria", "get_device", obj{"device": "cn001"}, "cn001")
	l.fails("aria", "update_devices", obj{"devices": []string{"leaf-a07"}, "status": "offline"}, "leaf-a07")
	l.fails("aria", "api_call", obj{"operation": "listCredentials"}, `"status":403`)
	l.works("aria", "update_devices", obj{"devices": []string{"gpu01"}, "description": "mine"}, `"gpu01"`)
}
