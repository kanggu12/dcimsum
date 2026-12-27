package mcp

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// modern writes a request of the newest revision, which says what it is by itself.
func modern(id any, method string, params obj) string {
	all := obj{"_meta": obj{metaVersion: modernVersion, metaCapabilities: obj{}}}
	for k, v := range params {
		all[k] = v
	}
	return request(id, method, all)
}

// heads are the headers that go with a modern request.
func heads(method, name string) []string {
	return []string{"MCP-Protocol-Version", modernVersion, "Mcp-Method", method, "Mcp-Name", name}
}

// What is refused before a message is read.
func TestHTTPGate(t *testing.T) {
	l := newLab(t)
	ping := request(1, "ping", obj{})
	if a := l.post(viewer, ping); a.status != 200 || a.Result == nil || a.header.Get("Content-Type") != "application/json" || a.header.Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %v %s", a.status, a.header, a.raw)
	}

	for name, c := range map[string]struct {
		role    string
		headers []string
		want    string
	}{
		"no token":               {"", nil, `Bearer realm="dcimsum"`},
		"a wrong token":          {"", []string{"Authorization", "Bearer dcs_nonsense"}, `Bearer realm="dcimsum", error="invalid_token"`},
		"a password":             {"", []string{"Authorization", "Basic YWRtaW46YWRtaW4="}, `Bearer realm="dcimsum"`},
		"a session and no token": {"", []string{"Cookie", l.cookie()}, `Bearer realm="dcimsum"`},
	} {
		if a := l.post(c.role, ping, c.headers...); a.status != 401 || a.header.Get("WWW-Authenticate") != c.want {
			t.Errorf("%s: %d %v %s", name, a.status, a.header, a.raw)
		}
	}
	// A cookie beside a token changes nothing: the token says who it is.
	if a := l.post(viewer, request(1, "tools/call", obj{"name": "list_users"}), "Cookie", l.cookie()); !strings.Contains(a.raw, "isError") {
		t.Errorf("the admin's cookie was used: %s", a.raw)
	}

	host := strings.TrimPrefix(l.url, "http://")
	_, port, _ := strings.Cut(host, ":")
	for _, c := range []struct {
		origin, host string
		status       int
	}{
		{"https://dcimsum.example.net", "", 200},
		{"https://dcimsum.example.net:443", "", 200},
		{"http://dcimsum.example.net", "", 403},
		{"https://elsewhere.example.net", "", 403},
		{"null", "", 403},
		{l.url, "", 200},
		{"http://localhost:" + port, "localhost:" + port, 200},
		{"http://127.0.0.1:1", "", 403},
		// A name led to this address: origin and host agree, and it is still a page of another site.
		{"http://rebound.example.net:" + port, "rebound.example.net:" + port, 403},
	} {
		req, _ := http.NewRequest("POST", l.url+"/mcp", strings.NewReader(ping))
		req.Header.Set("Origin", c.origin)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+l.tokens[viewer])
		req.Host = c.host
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != c.status {
			t.Errorf("origin %s at host %q: %d, want %d", c.origin, c.host, resp.StatusCode, c.status)
		}
	}

	for _, method := range []string{"GET", "DELETE", "PUT"} {
		if a := l.send(method, viewer, ""); a.status != 405 || a.header.Get("Allow") != "POST" {
			t.Errorf("%s: %d %v", method, a.status, a.header)
		}
	}
	if a := l.post(viewer, ping, "Content-Type", "text/plain"); a.status != 415 {
		t.Errorf("a text: %d %s", a.status, a.raw)
	}
	if a := l.post(viewer, ping, "Content-Type", "application/json; charset=utf-8"); a.status != 200 {
		t.Errorf("JSON with its letters named: %d %s", a.status, a.raw)
	}
	if a := l.post(viewer, `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"x":"`+strings.Repeat("a", maxMessage)+`"}}`); a.status != 413 {
		t.Errorf("over 4 MB: %d", a.status)
	}
	if a := l.post(viewer, `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"x":"`+strings.Repeat("a", maxMessage-200)+`"}}`); a.status != 200 {
		t.Errorf("just under 4 MB: %d %s", a.status, a.raw)
	}
	// A token that was revoked is refused from then on.
	l.api("DELETE", "/tokens/"+l.tokenID("the.viewer"), nil)
	if a := l.post(viewer, ping); a.status != 401 {
		t.Errorf("a revoked token: %d %s", a.status, a.raw)
	}
}

// cookie signs in as the admin in the way a browser does, and gives the cookie.
func (l *lab) cookie() string {
	l.t.Helper()
	resp, err := http.Post(l.url+"/api/v1/auth/login", "application/json", strings.NewReader(`{"username":"admin","password":"correct horse battery"}`))
	if err != nil {
		l.t.Fatal(err)
	}
	resp.Body.Close()
	if len(resp.Cookies()) == 0 {
		l.t.Fatalf("no cookie: %d", resp.StatusCode)
	}
	return resp.Cookies()[0].Name + "=" + resp.Cookies()[0].Value
}

// tokenID is the id of the token of a user.
func (l *lab) tokenID(user string) string {
	l.t.Helper()
	for _, it := range l.api("GET", "/tokens?all=true", nil)["items"].([]any) {
		if m := it.(map[string]any); m["username"] == user {
			return strconv.Itoa(int(m["id"].(float64)))
		}
	}
	l.t.Fatalf("no token of %s", user)
	return ""
}

// The revisions that open with initialize.
func TestOlderRevisions(t *testing.T) {
	l := newLab(t)
	for asked, got := range map[string]string{"2025-11-25": "2025-11-25", "2025-06-18": "2025-06-18", "2025-03-26": "2025-03-26", "2024-11-05": "2024-11-05", "1999-01-01": legacyVersion, modernVersion: legacyVersion} {
		a := l.post(viewer, request("a", "initialize", obj{"protocolVersion": asked, "capabilities": obj{}, "clientInfo": obj{"name": "test", "version": "1"}}))
		if a.status != 200 || a.Error != nil || a.ID != "a" || a.Result["protocolVersion"] != got || a.Result["instructions"] != instructions ||
			a.Result["serverInfo"].(obj)["name"] != "dcimsum" || a.Result["capabilities"].(obj)["tools"] == nil {
			t.Errorf("%s: %d %s", asked, a.status, a.raw)
		}
		if a.header.Get("Mcp-Session-Id") != "" {
			t.Error("a session was opened")
		}
	}
	if a := l.post(viewer, `{"jsonrpc":"2.0","method":"notifications/initialized"}`, "MCP-Protocol-Version", legacyVersion); a.status != 202 || a.raw != "" {
		t.Errorf("a notification: %d %q", a.status, a.raw)
	}
	if a := l.post(viewer, `{"jsonrpc":"2.0","id":7,"result":{}}`); a.status != 202 || a.raw != "" {
		t.Errorf("an answer to nothing: %d %q", a.status, a.raw)
	}
	if a := l.post(viewer, request(1, "tools/list", obj{}), "MCP-Protocol-Version", legacyVersion); a.status != 200 || len(a.Result["tools"].([]any)) == 0 || a.Result["resultType"] != nil {
		t.Errorf("the list: %d %.300s", a.status, a.raw)
	}

	// Errors of the protocol come with the status 200 of a request that was answered, but for
	// what is no message at all.
	for _, c := range []struct {
		name, body   string
		status, code int
	}{
		{"a method that is not there", request(1, "resources/list", obj{}), 200, codeMethod},
		{"a tool that is not there", request(1, "tools/call", obj{"name": "open_door"}), 200, codeParams},
		{"parameters that are no object", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":[1]}`, 400, codeParams},
		{"no JSON", `{"jsonrpc":`, 400, codeParse},
		{"nothing", ``, 400, codeParse},
		{"no version", `{"id":1,"method":"ping"}`, 400, codeRequest},
		{"an id that is an object", `{"jsonrpc":"2.0","id":{},"method":"ping"}`, 400, codeRequest},
		{"an empty batch", `[]`, 400, codeRequest},
	} {
		if a := l.post(viewer, c.body); a.status != c.status || a.Error == nil || a.Error.Code != c.code {
			t.Errorf("%s: %d %s", c.name, a.status, a.raw)
		}
	}

	// Several in one message, which came and went with the older revisions.
	batch := "[" + strings.Join([]string{request(1, "ping", obj{}), `{"jsonrpc":"2.0","method":"notifications/initialized"}`, request(2, "tools/call", obj{"name": "get_overview"}), `{"id":3}`}, ",") + "]"
	a := l.post(viewer, batch)
	var replies []answered
	if err := json.Unmarshal([]byte(a.raw), &replies); err != nil || a.status != 200 || len(replies) != 3 || replies[0].ID != 1.0 || replies[1].ID != 2.0 || replies[2].Error == nil {
		t.Errorf("a batch: %v %d %.600s", err, a.status, a.raw)
	}
	if a := l.post(viewer, `[{"jsonrpc":"2.0","method":"notifications/initialized"}]`); a.status != 202 {
		t.Errorf("a batch with nothing to answer: %d", a.status)
	}
	if a := l.post(viewer, batch, "MCP-Protocol-Version", "2025-06-18"); a.status != 400 {
		t.Errorf("a batch in a revision without them: %d", a.status)
	}
}

// The revision whose requests stand by themselves.
func TestModernRevision(t *testing.T) {
	l := newLab(t)
	a := l.post(viewer, modern(1, "server/discover", nil), heads("server/discover", "")...)
	if a.status != 200 || a.Error != nil || a.Result["resultType"] != "complete" || a.Result["instructions"] != instructions || a.Result["cacheScope"] != "private" || a.Result["ttlMs"] == nil {
		t.Fatalf("%d %s", a.status, a.raw)
	}
	if v := a.Result["supportedVersions"].([]any); v[0] != modernVersion || len(v) != 5 {
		t.Errorf("the revisions: %v", v)
	}
	if a.Result["_meta"].(obj)[metaServer].(obj)["version"] != "test" {
		t.Errorf("the server does not name itself: %s", a.raw)
	}
	a = l.post(viewer, modern(2, "tools/list", nil), heads("tools/list", "")...)
	if a.status != 200 || len(a.Result["tools"].([]any)) == 0 || a.Result["ttlMs"] == nil {
		t.Errorf("%d %.300s", a.status, a.raw)
	}
	a = l.post(viewer, modern(3, "tools/call", obj{"name": "get_overview", "arguments": obj{}}), heads("tools/call", "get_overview")...)
	if text, bad := textOf(t, a.Result); a.status != 200 || bad || a.Result["resultType"] != "complete" || !strings.Contains(text, "Hall A") {
		t.Errorf("%d %.300s", a.status, a.raw)
	}
	// A name in the header can be written in base64.
	if a := l.post(viewer, modern(3, "tools/call", obj{"name": "get_overview"}), heads("tools/call", "=?base64?Z2V0X292ZXJ2aWV3?=")...); a.status != 200 {
		t.Errorf("%d %.300s", a.status, a.raw)
	}

	whole := modern(1, "tools/call", obj{"name": "get_overview"})
	for _, c := range []struct {
		name, body string
		headers    []string
		status     int
		code       int
	}{
		{"no method in the headers", whole, []string{"MCP-Protocol-Version", modernVersion, "Mcp-Name", "get_overview"}, 400, codeHeaders},
		{"no name in the headers", whole, []string{"MCP-Protocol-Version", modernVersion, "Mcp-Method", "tools/call"}, 400, codeHeaders},
		{"another name in the headers", whole, heads("tools/call", "delete_devices"), 400, codeHeaders},
		{"another method in the headers", whole, heads("tools/list", "get_overview"), 400, codeHeaders},
		{"no revision in the headers", whole, []string{"Mcp-Method", "tools/call", "Mcp-Name", "get_overview"}, 400, codeHeaders},
		{"an older revision in the headers", whole, []string{"MCP-Protocol-Version", legacyVersion, "Mcp-Method", "tools/call", "Mcp-Name", "get_overview"}, 400, codeHeaders},
		{"a revision nobody knows", strings.Replace(whole, modernVersion, "2031-01-01", 1), []string{"MCP-Protocol-Version", "2031-01-01"}, 400, codeNotVersion},
		{"a revision nobody knows, in the headers alone", request(1, "tools/list", obj{}), []string{"MCP-Protocol-Version", "2031-01-01"}, 400, codeNotVersion},
		{"no _meta", request(1, "tools/list", obj{}), heads("tools/list", ""), 400, codeParams},
		{"no capabilities", request(1, "tools/list", obj{"_meta": obj{metaVersion: modernVersion}}), heads("tools/list", ""), 400, codeParams},
		{"a method that is not there", modern(1, "resources/list", nil), heads("resources/list", ""), 404, codeMethod},
		{"a method that was dropped", modern(1, "ping", nil), heads("ping", ""), 404, codeMethod},
		{"a tool that is not there", modern(1, "tools/call", obj{"name": "open_door"}), heads("tools/call", "open_door"), 400, codeParams},
	} {
		a := l.post(viewer, c.body, c.headers...)
		if a.status != c.status || a.Error == nil || a.Error.Code != c.code || a.ID != 1.0 {
			t.Errorf("%s: %d %s", c.name, a.status, a.raw)
		}
		if c.code == codeNotVersion && a.Error != nil && (a.Error.Data["requested"] != "2031-01-01" || len(a.Error.Data["supported"].([]any)) != 5) {
			t.Errorf("%s: %s", c.name, a.raw)
		}
	}
	if a := l.post(viewer, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1,"_meta":{"`+metaVersion+`":"`+modernVersion+`"}}}`, heads("notifications/cancelled", "")...); a.status != 202 {
		t.Errorf("a notification: %d %s", a.status, a.raw)
	}
}

// names are the tools a role is offered.
func (l *lab) names(role string) []string {
	l.t.Helper()
	var out []string
	for _, v := range l.post(role, request(1, "tools/list", obj{})).Result["tools"].([]any) {
		out = append(out, v.(obj)["name"].(string))
	}
	return out
}

// Over HTTP the address says which of the tools a client wants to see.
func TestPartsOverHTTP(t *testing.T) {
	l := newLab(t)
	all := l.names(operator)
	l.query = "?tools=devices,issues"
	some := l.names(operator)
	if len(some) == 0 || len(some) >= len(all)/2 || !slices.Contains(some, "api_call") || slices.Contains(some, "set_power") {
		t.Errorf("%d of %d tools: %v", len(some), len(all), some)
	}
	// One that is not among them works as ever.
	l.works(viewer, "list_racks", obj{}, `"A01"`)
	l.query = "?tools=cats"
	if a := l.post(viewer, request(1, "tools/list", obj{})); a.status != 400 || !strings.Contains(string(a.raw), "clusters") {
		t.Errorf("a part there is not: %d %s", a.status, a.raw)
	}
}

// Over HTTP a token that only reads is offered the tools that read, and can do nothing else.
func TestViewerOverHTTP(t *testing.T) {
	l := newLab(t)
	mine, all := l.names(viewer), l.names(operator)
	if len(all) != len(l.mcp.tools) || len(mine) >= len(all) || !slices.Contains(mine, "api_call") {
		t.Fatalf("%d of %d tools: %v", len(mine), len(all), mine)
	}
	for _, name := range all {
		if slices.Contains(mine, name) != l.mcp.byName[name].reads {
			t.Errorf("%s is wrongly in or out of the viewer's list", name)
		}
		if !slices.Contains(mine, name) {
			l.fails(viewer, name, obj{}, "only reads")
		}
	}
	l.works(viewer, "api_call", obj{"operation": "listRooms"}, "Hall A")
	l.fails(viewer, "api_call", obj{"operation": "deleteRoom", "path": obj{"id": 1}}, "only reads", "deleteRoom is a DELETE")
	// Reading what takes a higher role is refused by the API, in its words.
	l.fails(viewer, "list_audit", nil, `"status":403`, `"code":"forbidden"`)
	l.fails(operator, "list_users", nil, `"status":403`)
	l.fails(operator, "api_call", obj{"operation": "listUsers"}, `"status":403`)
}

// The audit log has the address the request came from, also behind a proxy, and whose token it was.
func TestAuditHasTheCaller(t *testing.T) {
	l := newLab(t)
	a := l.post(operator, request(1, "tools/call", obj{"name": "add_racks", "arguments": obj{"room": "Hall B", "names": []string{"Z1"}}}), "X-Forwarded-For", "203.0.113.9")
	if _, bad := textOf(t, a.Result); bad {
		t.Fatal(a.raw)
	}
	l.works(admin, "list_audit", obj{"entity": "rack", "limit": 1}, `"ip":"203.0.113.9"`, `"actor":"the.operator`, `"Z1`)
}

// Many calls at the same time, in and out of batches, each with its own answer.
func TestManyAtOnce(t *testing.T) {
	l := newLab(t)
	var wait sync.WaitGroup
	for i := range 40 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			name := []string{"cn001", "cn002", "cn003", "cn004"}[i%4]
			body := request(i, "tools/call", obj{"name": "get_device", "arguments": obj{"device": name}})
			if i%5 == 0 {
				body = request(i, "tools/call", obj{"name": "api_search", "arguments": obj{"query": name}})
			}
			a := l.post(viewer, body)
			if a.status != 200 || a.ID != float64(i) || i%5 != 0 && !strings.Contains(a.raw, name) {
				t.Errorf("%d: %d %.300s", i, a.status, a.raw)
			}
		}()
	}
	var batch []string
	for i := range 50 {
		batch = append(batch, request(i, "tools/call", obj{"name": "search", "arguments": obj{"query": "cn00" + strconv.Itoa(i%9+1)}}))
	}
	a := l.post(viewer, "["+strings.Join(batch, ",")+"]")
	wait.Wait()
	var replies []answered
	if err := json.Unmarshal([]byte(a.raw), &replies); err != nil || len(replies) != 50 {
		t.Fatalf("%v %d replies", err, len(replies))
	}
	for i, r := range replies {
		if text, bad := textOf(t, r.Result); bad || r.ID != float64(i) || !strings.Contains(text, "cn00"+strconv.Itoa(i%9+1)) {
			t.Errorf("%d: %v %.200s", i, r.ID, text)
		}
	}
}
