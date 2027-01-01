package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"testing"
	"time"
)

type drawnSheet struct {
	Items []struct {
		Entity, Side, Name, SVG string
		ID                      int64
		Lines, Codes            []string
		LeftOut                 []string `json:"left_out"`
		WidthMM                 float64  `json:"width_mm"`
		HeightMM                float64  `json:"height_mm"`
	}
}

func readSheet(t *testing.T, raw []byte) drawnSheet {
	t.Helper()
	var s drawnSheet
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// readSVG is the drawing of each template that has a key.
func readSVG(body map[string]any) map[string]string {
	out := map[string]string{}
	for _, x := range body["items"].([]any) {
		m := x.(map[string]any)
		out[m["key"].(string)], _ = m["svg"].(string)
	}
	return out
}

// What stands on a label is said by a template: one that somebody made, one of dcimsum's own, or the standard.
func TestLabelTemplates(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	o, v := e.user(a, "o", "operator"), e.user(a, "v", "viewer")
	site := a.do("POST", "/sites", map[string]any{"name": "Main"}).want(t, 201).body["id"]
	room := a.do("POST", "/rooms", map[string]any{"site_id": site, "name": "Hall A", "width_mm": 10000, "depth_mm": 8000}).want(t, 201).body["id"]
	rack := a.do("POST", "/racks", map[string]any{"room_id": room, "name": "A01", "row_label": "A", "x_mm": 0, "y_mm": 0}).want(t, 201).body["id"]
	a.do("POST", "/fields", map[string]any{"key": "owner", "name": "Owner", "kind": "text", "targets": []string{"device"}}).want(t, 201)
	cn := a.do("POST", "/devices", map[string]any{"kind": "server", "name": "cn01", "rack_id": rack, "position_u": 12, "height_u": 2, "face": "front", "recorded_serial": "SN-1", "asset_tag": "A-0417", "host_ip": "10.1.1.7", "fields": map[string]any{"owner": "Kim^1"}}).want(t, 201).body["id"]
	bare := a.do("POST", "/devices", map[string]any{"kind": "server", "name": "cn02"}).want(t, 201).body["id"]

	// Those of dcimsum's own come after those that are stored: each has a key and no id.
	own := v.do("GET", "/label-templates?entity=device", nil).want(t, 200)
	first := own.body["items"].([]any)[0].(map[string]any)
	if first["key"] != "device-name" || first["id"] != 0.0 || len(own.body["items"].([]any)) != 5 {
		t.Fatalf("the templates there are at first: %.300s", own.raw)
	}

	if svg := readSVG(v.do("GET", "/label-templates?drawn=true&lang=ko", nil).want(t, 200).body); len(svg) != 9 || !strings.Contains(svg["cable-name"], "상대 A01 U42") || !strings.Contains(svg["device-full"], "<path") {
		t.Errorf("drawn: %d", len(svg))
	}
	if got := string(v.do("GET", "/label-fields", nil).want(t, 200).raw); !strings.Contains(got, `{"entity":"device","field":"field.owner","name":"Owner"}`) || !strings.Contains(got, `{"entity":"rack","field":"row","sample":"row A"}`) {
		t.Errorf("what they can name: %s", got)
	}

	// An operator makes one. Its name is its own in any case, and a field that there is none of is refused by its line.
	design := map[string]any{"name": "Ours", "entity": "device", "width_mm": 62, "height_mm": 29, "barcode": "{asset_tag}", "standard": true,
		"lines": []any{map[string]any{"text": "{name}", "size": "large", "bold": true}, map[string]any{"text": "Owner {field.owner}"}, map[string]any{"text": "{row}, {unit} of {site}"}, map[string]any{"text": "BMC {bmc_ip}"}}}
	v.do("POST", "/label-templates", design).want(t, 403)
	made := o.do("POST", "/label-templates", design).want(t, 201)
	id := made.body["id"]
	if made.body["qr_side"] != "left" || made.body["repeat"] != 1.0 || made.body["standard"] != true {
		t.Errorf("what was left out: %s", made.raw)
	}
	design["name"] = "ours"
	o.do("POST", "/label-templates", design).want(t, 409, "taken")
	design["name"], design["lines"] = "Other", []any{map[string]any{"text": "{name}"}, map[string]any{"text": "{nmae}"}}
	if got := o.do("POST", "/label-templates", design).want(t, 422, "invalid"); !strings.Contains(string(got.raw), `"field":"lines[1].text"`) {
		t.Errorf("a field that is none: %s", got.raw)
	}
	design["lines"], design["barcode"] = []any{}, ""
	o.do("POST", "/label-templates", design).want(t, 422, "invalid")
	design["lines"], design["logo"] = []any{map[string]any{"text": "{name}"}}, "/pictures/10x10-abcdefghijklmnopqrst"
	o.do("POST", "/label-templates", design).want(t, 422, "not_found")

	// It is the standard: a device's label is drawn with it where none was chosen. A line whose field is empty is left out.
	sheet := readSheet(t, v.do("GET", fmt.Sprintf("/labels?device=%v,%v&rack=%v", cn, bare, rack), nil).want(t, 200).raw)
	if len(sheet.Items) != 3 {
		t.Fatalf("%d labels", len(sheet.Items))
	}
	// The racks come before the devices.
	one, two := sheet.Items[1], sheet.Items[2]
	if strings.Join(one.Lines, "|") != "cn01|Owner Kim^1|row A, U12 of Main" || strings.Join(one.Codes, "|") != "A-0417" || one.WidthMM != 62 {
		t.Errorf("the first device's label: %q %q %v", one.Lines, one.Codes, one.WidthMM)
	}
	if two.Lines[0] != "cn02" || len(two.Codes) != 0 || strings.Contains(strings.Join(two.Lines, "|"), "Owner") {
		t.Errorf("one of which little is known: %q %q", two.Lines, two.Codes)
	}
	if sheet.Items[0].WidthMM != 50 || strings.Join(sheet.Items[0].Lines, "|") != "A01|Hall A, row A|42 U" {
		t.Errorf("the rack's, with dcimsum's own: %q", sheet.Items[0].Lines)
	}

	// Another is chosen by its id or its key, and is drawn at the size of the labels in the printer.
	q := url.Values{"device": {fmt.Sprint(cn)}, "template": {"device-network"}, "width_mm": {"40"}}
	one = readSheet(t, v.do("GET", "/labels?"+q.Encode(), nil).want(t, 200).raw).Items[0]
	if one.WidthMM != 40 || one.HeightMM != 25 || strings.Join(one.Lines, "|") != "cn01|IP 10.1.1.7|Hall A, A01 U12" {
		t.Errorf("with one of dcimsum's own: %q %vx%v", one.Lines, one.WidthMM, one.HeightMM)
	}
	q.Set("template", "device-name,device-small")
	v.do("GET", "/labels?"+q.Encode(), nil).want(t, 422, "duplicate")
	q.Set("template", "999")
	v.do("GET", "/labels?"+q.Encode(), nil).want(t, 422, "not_found")
	// One with a code of the page needs to know where that is.
	q.Set("template", "device-name")
	v.do("GET", "/labels?"+q.Encode(), nil).want(t, 422, "required")
	q.Set("base", "https://dcim.example.com/")
	one = readSheet(t, v.do("GET", "/labels?"+q.Encode(), nil).want(t, 200).raw).Items[0]
	if strings.Join(one.Codes, "|") != fmt.Sprintf("https://dcim.example.com/devices/%v", cn) {
		t.Errorf("the code: %q", one.Codes)
	}

	// Another standard takes the place of the one before it.
	next := o.do("POST", "/label-templates", map[string]any{"name": "Next", "entity": "device", "standard": true, "lines": []any{map[string]any{"text": "{name}"}}}).want(t, 201).body["id"]
	if got := o.do("GET", fmt.Sprintf("/label-templates/%v", id), nil).want(t, 200); got.body["standard"] == true {
		t.Errorf("two standards: %s", got.raw)
	}
	o.do("DELETE", fmt.Sprintf("/label-templates/%v", next), nil, "If-Match", `"1"`).want(t, 204)

	// A design is looked at before it is kept: for a thing that is made up, or for one there is.
	try := map[string]any{"design": map[string]any{"entity": "cable", "repeat": 2, "lines": []any{map[string]any{"text": "{name}"}, map[string]any{"text": "{there}"}}}, "lang": "ko"}
	one = readSheet(t, v.do("POST", "/labels/try", try).want(t, 200).raw).Items[0]
	if one.ID != 0 || strings.Join(one.Lines, "|") != "C-0417|상대 A01 U42 leaf-a01 Ethernet12" || strings.Count(one.SVG, ">C-0417</text>") != 2 {
		t.Errorf("one that is made up: %q", one.Lines)
	}
	try["design"] = map[string]any{"entity": "device", "lines": []any{map[string]any{"text": "{name} {kind}"}}}
	try["ids"] = []any{cn, 9999}
	got := v.do("POST", "/labels/try", try).want(t, 200)
	if one = readSheet(t, got.raw).Items[0]; one.Lines[0] != "cn01 서버" || !strings.Contains(string(got.raw), `"missing":[{"entity":"device","id":9999}]`) {
		t.Errorf("a real one: %s", got.raw)
	}
	try["design"] = map[string]any{"entity": "rack", "lines": []any{map[string]any{"text": "{serial}"}}}
	if got := v.do("POST", "/labels/try", try).want(t, 422, "invalid"); !strings.Contains(string(got.raw), `"field":"design.lines[0].text"`) {
		t.Errorf("a field that a rack has not: %s", got.raw)
	}

	// The page to print, and what a label printer takes.
	page := v.do("GET", fmt.Sprintf("/labels/export?device=%v&template=device-network&copies=3&sheet=true", cn), nil).want(t, 200)
	if n := strings.Count(string(page.raw), "<svg"); n != 3 || !strings.Contains(string(page.raw), "size: A4") {
		t.Errorf("%d labels on the page: %.300s", n, page.raw)
	}
	zpl := string(v.do("GET", fmt.Sprintf("/labels/export?device=%v&format=zpl&dpi=300&template=%v&copies=2", cn, id), nil).want(t, 200).raw)
	// 62 mm at 300 dots to an inch are 732 dots. A sign of ZPL's own in a name is none of its orders.
	if !strings.HasPrefix(zpl, "^XA") || !strings.Contains(zpl, "^PW732") || !strings.Contains(zpl, "Kim_5E1") || !strings.Contains(zpl, "^PQ2") || strings.Count(zpl, "^GFA") != 1 {
		t.Errorf("for a printer: %s", zpl)
	}
	v.do("GET", fmt.Sprintf("/labels/export?device=%v&format=zpl&font=x^XZ", cn), nil).want(t, 422, "invalid")
	v.do("GET", "/labels/export", nil).want(t, 422, "required")
}

// A label printer gets what it is to print over the network.
func TestLabelPrinters(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	o := e.user(a, "o", "operator")
	cn := a.do("POST", "/devices", map[string]any{"kind": "server", "name": "cn01"}).want(t, 201).body["id"]

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	got := make(chan string, 4)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			b, _ := io.ReadAll(c)
			_ = c.Close()
			got <- string(b)
		}
	}()
	printed := func() string {
		t.Helper()
		select {
		case s := <-got:
			return s
		case <-time.After(10 * time.Second):
			t.Fatal("nothing came to the printer")
			return ""
		}
	}

	o.do("POST", "/label-printers", map[string]any{"name": "Hall A", "address": "printer"}).want(t, 403)
	for _, bad := range []string{"two words", "host:0", "host:99999", "http://host", "^XA"} {
		a.do("POST", "/label-printers", map[string]any{"name": "Hall A", "address": bad}).want(t, 422, "invalid")
	}
	// This host itself is closed, as for everything whose address somebody types, until the server is told otherwise.
	for _, closed := range []string{"localhost", l.Addr().String(), "169.254.169.254"} {
		a.do("POST", "/label-printers", map[string]any{"name": "Hall A", "address": closed}).want(t, 422, "closed_address")
	}
	e.srv.cfg.AllowThisHost = true
	p := a.do("POST", "/label-printers", map[string]any{"name": "Hall A", "address": l.Addr().String()}).want(t, 201)
	id := p.body["id"]
	if p.body["dpi"] != 203.0 {
		t.Errorf("a printer: %s", p.raw)
	}
	a.do("POST", "/label-printers", map[string]any{"name": "HALL A", "address": "other"}).want(t, 409, "taken")

	// A name can lead to a closed address later: it is looked at again when it is printed.
	body := map[string]any{"device": []any{cn}, "template": []any{"device-network"}, "copies": 2}
	e.srv.cfg.AllowThisHost = false
	o.do("POST", fmt.Sprintf("/label-printers/%v/print", id), body).want(t, 502, "printer_unreachable")
	e.srv.cfg.AllowThisHost = true
	if r := o.do("POST", fmt.Sprintf("/label-printers/%v/print", id), body).want(t, 200); r.body["labels"] != 2.0 {
		t.Errorf("printed: %s", r.raw)
	}
	if s := printed(); !strings.HasPrefix(s, "^XA") || !strings.Contains(s, "cn01") || !strings.Contains(s, "^PQ2") || !strings.HasSuffix(s, "^XZ\n") {
		t.Errorf("what came: %s", s)
	}

	// Labels that were drawn elsewhere go as dots.
	dots := map[string]any{"width": 12, "height": 8, "data": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0xff, 0xf0}, 8))}
	o.do("POST", fmt.Sprintf("/label-printers/%v/print", id), map[string]any{"dots": []any{dots}}).want(t, 200)
	if s := printed(); !strings.Contains(s, "^PW12\n^LL8\n") || !strings.Contains(s, "^GFA,16,16,2,IF,:::::::^FS") {
		t.Errorf("dots: %s", s)
	}
	// A printer that breaks off with labels unread has not printed them.
	short, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = short.Close() }()
	go func() {
		for {
			c, err := short.Accept()
			if err != nil {
				return
			}
			_, _ = io.ReadFull(c, make([]byte, 10))
			_ = c.Close()
		}
	}()
	other := a.do("POST", "/label-printers", map[string]any{"name": "Hall B", "address": short.Addr().String()}).want(t, 201).body["id"]
	o.do("POST", fmt.Sprintf("/label-printers/%v/print", other), body).want(t, 502, "printer_stopped")
	dots["height"] = 9
	o.do("POST", fmt.Sprintf("/label-printers/%v/print", id), map[string]any{"dots": []any{dots}}).want(t, 422, "invalid")
	o.do("POST", fmt.Sprintf("/label-printers/%v/print", id), map[string]any{}).want(t, 422, "required")
	if r := a.do("GET", "/audit?entity=label_printer", nil).want(t, 200); strings.Count(string(r.raw), `"action":"label_printer.print"`) != 3 || strings.Count(string(r.raw), "cut short") != 1 {
		t.Errorf("who printed: %s", r.raw)
	}
}
