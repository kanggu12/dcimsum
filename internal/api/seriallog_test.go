package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// What a device prints is kept while nobody has a console on it, whoever may open one reads it and joins the
// same port, and it is nobody's action in the audit log.
func TestSerialLog(t *testing.T) {
	e, dev, a := consoleServer(t)
	device := int64(a.do("POST", "/devices", map[string]any{"name": "gpu1", "kind": "server", "bmc_address": "192.0.2.50", "serial_log": true}).want(t, 201).body["id"].(float64))
	ctx, stop := context.WithCancel(t.Context())
	over := make(chan struct{})
	go func() { defer close(over); e.srv.KeepSerial(ctx) }()
	t.Cleanup(func() { stop(); <-over })
	at := "/devices/" + itoa(int(device))
	path := at + "/serial-log"
	var got map[string]any
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if got = a.do("GET", path, nil).want(t, 200).body; len(got["lines"].([]any)) > 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("nothing was kept: %v", got)
		}
	}
	if line := got["lines"].([]any)[0].(map[string]any); line["text"] != "$" || got["kept"] != true || got["record"].(map[string]any)["on"] != true || got["bytes"] != 2.0 {
		t.Errorf("kept: %v", got)
	}
	dev.mu.Lock()
	asked := dev.asked
	dev.mu.Unlock()
	if len(asked) != 1 || asked[0].Kind != "serial" || asked[0].Way != "ipmi" || asked[0].Account != nil {
		t.Errorf("the port was asked for with %+v", asked)
	}
	list := a.do("GET", "/consoles", nil).want(t, 200).body["items"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["recorded"] != true || list[0].(map[string]any)["opened_by"] != "dcimsum" {
		t.Errorf("the open consoles: %v", list)
	}
	// A person joins it.
	mine := a.do("POST", at+"/consoles", map[string]any{"kind": "serial"}).want(t, 201).body
	if mine["id"] != list[0].(map[string]any)["id"] {
		t.Errorf("a second console on the port: %v", mine)
	}
	for _, what := range e.audits(t, device) {
		if strings.Contains(what, "console_open") {
			t.Errorf("the audit log has %s", what)
		}
	}
	if err := e.st.AddSerial(ctx, device, model.Now(), []byte("\r\nKernel panic - not syncing\r\n")); err != nil {
		t.Fatal(err)
	}
	if found := a.do("GET", path+"?q=PANIC", nil).want(t, 200).body["lines"].([]any); len(found) != 1 {
		t.Errorf("found %v", found)
	}
	file := a.do("GET", path+"/file", nil).want(t, 200)
	if text := string(file.raw); !strings.HasSuffix(text, "Z Kernel panic - not syncing\n") || !strings.Contains(file.header.Get("Content-Disposition"), "gpu1-serial.txt") {
		t.Errorf("the file: %q, %v", text, file.header)
	}
	// The BMC is at another address: whoever opens the port now gets the one there, though the recorder has not
	// looked at the device since.
	a.do("PUT", at, map[string]any{"name": "gpu1", "kind": "server", "bmc_address": "192.0.2.51", "serial_log": true}, "If-Match", a.do("GET", at, nil).header.Get("ETag")).want(t, 200)
	if moved := a.do("POST", at+"/consoles", map[string]any{"kind": "serial"}).want(t, 201).body; moved["id"] == mine["id"] {
		t.Error("the console is still that of the old address")
	}
	// It is for those who may open consoles, as they would have seen it.
	op := e.user(a, "olga", "operator")
	op.do("GET", path, nil).want(t, 403, "forbidden")
	op.do("GET", path+"/file", nil).want(t, 403, "forbidden")
	a.do("GET", "/devices/999/serial-log", nil).want(t, 404, "not_found")
}
