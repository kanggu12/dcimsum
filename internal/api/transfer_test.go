package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/examples"
)

// Someone who began with an empty room goes back and takes the example after all, and only while there
// is nothing yet that it would come among.
func TestExampleAfterAnEmptyStart(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.Example = examples.Example
	a := e.setup()
	a.do("POST", "/setup/finish", map[string]any{"start": "empty"}).want(t, 410, "setup_done")
	a.do("POST", "/setup/finish", map[string]any{"start": "example"}).want(t, 200)
	if n := len(a.do("GET", "/sites", nil).want(t, 200).body["items"].([]any)); n == 0 {
		t.Fatal("the example did not go in")
	}
	a.do("POST", "/setup/finish", map[string]any{"start": "example"}).want(t, 410, "setup_done")
}

// The first run can start with the example, and its export goes whole into another
// installation, secrets set there by an admin and never echoed back.
func TestExampleExportImport(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.Example = examples.Example
	c := e.client()
	r := c.do("POST", "/setup/admin", map[string]any{"code": testCode, "username": "admin", "password": "correct horse battery"}).want(t, 200)
	c.csrf = r.body["csrf"].(string)
	c.do("PUT", "/setup/install", map[string]any{"name": "Lab", "timezone": "UTC"}).want(t, 200)
	if r := c.do("GET", "/setup", nil).want(t, 200); r.body["example_available"] != true {
		t.Fatalf("%s", r.raw)
	}
	c.do("POST", "/setup/finish", map[string]any{"start": "example"}).want(t, 200)
	ov := c.do("GET", "/overview", nil).want(t, 200)
	if ov.body["devices"].(float64) < 100 {
		t.Fatalf("the example did not go in: %s", ov.raw)
	}

	exp := c.do("GET", "/export", nil).want(t, 200)
	if !strings.Contains(exp.header.Get("Content-Disposition"), "dcimsum-") {
		t.Fatalf("%v", exp.header)
	}
	// An operator may export; a viewer may not.
	viewer := e.user(c, "vic", "viewer")
	viewer.do("GET", "/export", nil).want(t, 403)

	// One room of it, under the room's name.
	one := c.do("GET", "/export?room_id=1", nil).want(t, 200)
	if rooms := one.body["rooms"].([]any); len(rooms) != 1 || one.body["credentials"] != nil || one.body["prefixes"] != nil {
		t.Fatalf("one room: %d rooms, %.300s", len(rooms), one.raw)
	}
	if name := one.header.Get("Content-Disposition"); !strings.Contains(name, "dcimsum-hall") {
		t.Errorf("the file of one room is named %s", name)
	}
	c.do("GET", "/export?room_id=999", nil).want(t, 404)

	// Into another installation, with a secret for one credential.
	f := newEnv(t)
	a := f.setup()
	var doc map[string]any
	if err := json.Unmarshal(exp.raw, &doc); err != nil {
		t.Fatal(err)
	}
	creds := doc["credentials"].([]any)
	for _, cr := range creds {
		if m := cr.(map[string]any); m["name"] == "BMC accounts" {
			m["secret"] = "bmc-password-9"
		}
	}
	// An operator cannot import a whole file (it sets credentials); an admin can.
	op := f.user(a, "olga", "operator")
	op.do("POST", "/import", doc).want(t, 403)
	r = a.do("POST", "/import?dry_run=true", doc).want(t, 200)
	if r.body["applied"] != false || len(r.body["problems"].([]any)) != 0 {
		t.Fatalf("%s", r.raw)
	}
	if n := f.do(a, "/overview")["devices"].(float64); n != 0 {
		t.Fatalf("a dry run stored %v devices", n)
	}
	r = a.do("POST", "/import", doc).want(t, 200)
	if r.body["applied"] != true {
		t.Fatalf("%s", r.raw)
	}
	again := a.do("GET", "/export", nil).want(t, 200)
	if a, b := withoutTime(t, again.raw), withoutTime(t, exp.raw); a != b {
		t.Fatal("the export of the copy differs from the original's")
	}
	if strings.Contains(string(again.raw), "bmc-password-9") || strings.Contains(string(a.do("GET", "/audit?limit=500", nil).raw), "bmc-password-9") {
		t.Fatal("a secret came back out")
	}
	// The secret is stored, sealed for that credential.
	var id int64
	if err := f.st.Read().QueryRow("SELECT id FROM credentials WHERE name = 'BMC accounts'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	sealed, err := f.st.CredentialSecret(context.Background(), f.st.Read(), id)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := f.srv.vault.OpenSecret(id, sealed); err != nil || got.Secret != "bmc-password-9" {
		t.Fatalf("%+v %v", got, err)
	}

	// Not a dcimsum file.
	a.do("POST", "/import", map[string]any{"format": "other", "version": 1}).want(t, 422)
}

// do reads a GET as an object.
func (e *env) do(c *client, path string) map[string]any {
	return c.do("GET", path, nil).want(e.t, 200).body
}

func withoutTime(t *testing.T, raw []byte) string {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	delete(m, "exported_at")
	b, _ := json.Marshal(m)
	return string(b)
}

// A spreadsheet is read and shown first; with a mapping its rows go in, or with a bad row none.
func TestImportTable(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	op := e.user(a, "olga", "operator")
	csv := "Device,Rack,U,Serial,Status\ncn01,R1,1,S1,active\ncn02,R1,3,S2,운영\n"
	body := map[string]any{"filename": "list.csv", "file": []byte(csv)}
	r := op.do("POST", "/import/table", body).want(t, 200)
	preview := r.body["preview"].(map[string]any)
	if fmt.Sprint(preview["columns"]) != "[Device Rack U Serial Status]" || preview["row_count"].(float64) != 2 || r.body["result"] != nil {
		t.Fatalf("%s", r.raw)
	}
	guess := preview["guess"].(map[string]any)
	if guess["name"].(float64) != 0 || guess["position_u"].(float64) != 2 {
		t.Fatalf("%s", r.raw)
	}
	body["mapping"] = guess
	// R1 is nowhere: refused, every row.
	r = op.do("POST", "/import/table", body).want(t, 200)
	if res := r.body["result"].(map[string]any); res["applied"] != false || len(res["problems"].([]any)) != 2 {
		t.Fatalf("%s", r.raw)
	}
	// Said by its row as a cell that cannot be read is, though only the installation knows the racks.
	for i, p := range r.body["result"].(map[string]any)["problems"].([]any) {
		if p := p.(map[string]any); p["row"] != float64(i+2) || p["key"] != fmt.Sprintf("cn%02d", i+1) {
			t.Errorf("problem %d: %v", i, p)
		}
	}
	// Making the racks needs a room for them: an empty installation has none to take.
	body["create_missing"] = true
	r = op.do("POST", "/import/table", body).want(t, 200)
	if res := r.body["result"].(map[string]any); res["applied"] != false || res["problems"].([]any)[0].(map[string]any)["field"] != "room" {
		t.Fatalf("%s", r.raw)
	}
	body["site"], body["room"] = "Lab", "Hall Z"
	r = op.do("POST", "/import/table", body).want(t, 200)
	if res := r.body["result"].(map[string]any); res["applied"] != true {
		t.Fatalf("%s", r.raw)
	}
	if n := e.do(op, "/overview")["devices"].(float64); n != 2 {
		t.Fatalf("%v devices", n)
	}
	// A column that is not there, a field that is not one.
	body["mapping"] = map[string]any{"name": 9}
	op.do("POST", "/import/table", body).want(t, 422)
	body["mapping"] = map[string]any{"name": 0, "colour": 1}
	op.do("POST", "/import/table", body).want(t, 422)
	// A file that is no table.
	op.do("POST", "/import/table", map[string]any{"filename": "x.csv", "file": []byte{0, 1, 2}}).want(t, 422)
	// A viewer cannot import.
	viewer := e.user(a, "vic", "viewer")
	viewer.do("POST", "/import/table", map[string]any{"filename": "list.csv", "file": []byte(csv)}).want(t, 403)
	// A file over the limit is refused as too large, a code of its own: the page then says the
	// file is too large, not that it is out of date. Base64 makes the body a third larger than
	// the file.
	op.do("POST", "/import/table", map[string]any{"filename": "big.csv", "file": bytes.Repeat([]byte("x"), maxTableBytes*3/4+1024)}).want(t, 413, "too_large")
}

// One row that cannot be read stopped a whole sheet, and the file had to be put right and taken in again
// from the start. With skip_problems the rows that are right go in and the others are said: those with a
// cell that cannot be read, and those the installation refuses. What was made for a row that is then
// refused is not made after all.
func TestImportTableWithoutTheWrongRows(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	a.do("POST", "/sites", map[string]any{"name": "Main"}).want(t, 201)
	a.do("POST", "/rooms", map[string]any{"site_id": 1, "name": "Hall", "width_mm": 3000, "depth_mm": 1900}).want(t, 201)
	a.do("POST", "/devices", map[string]any{"name": "old", "kind": "server", "host_ip": "192.0.2.9"}).want(t, 201)
	csv := "장비명,랙,유닛,관리IP,iLO IP,PDU-A,담당자\n" +
		"web1,R1,1,192.0.2.1,198.51.100.1,3,kim\n" +
		"web2,R1,14-15,192.0.2.2,198.51.100.2,4,kim\n" +
		"web3,R1,맨 위,192.0.2.3,,,\n" + // a unit that is none
		"web4,R1,15,192.0.2.4,,,\n" + // where web2 is
		"web5,R9,60,192.0.2.5,,,\n" + // over the top of a rack made for it
		"web6,R2,3,192.0.2.9,,,\n" // an address another device has, in a rack made for it
	body := map[string]any{"filename": "list.csv", "file": []byte(csv), "create_missing": true, "dry_run": true}
	r := a.do("POST", "/import/table", map[string]any{"filename": "list.csv", "file": []byte(csv)}).want(t, 200)
	guess := r.body["preview"].(map[string]any)["guess"].(map[string]any)
	if guess["host_ip"] != 3.0 || guess["bmc_address"] != 4.0 || fmt.Sprint(r.body["unused"]) != "[5 6]" {
		t.Fatalf("%v unused %v", guess, r.body["unused"])
	}
	body["mapping"] = guess
	r = a.do("POST", "/import/table", body).want(t, 200)
	if n := len(r.body["result"].(map[string]any)["problems"].([]any)); n != 4 || len(r.body["left_out"].([]any)) != 0 {
		t.Fatalf("%s", r.raw)
	}
	body["skip_problems"], body["dry_run"] = true, false
	r = a.do("POST", "/import/table", body).want(t, 200)
	res := r.body["result"].(map[string]any)
	var left []string
	for _, p := range r.body["left_out"].([]any) {
		m := p.(map[string]any)
		left = append(left, fmt.Sprintf("%v %v %v", m["key"], m["field"], m["code"]))
	}
	if res["applied"] != true || len(res["problems"].([]any)) != 0 || strings.Join(left, "; ") != "row 4 position_u not_units; web4 position_u overlap; web5 position_u out_of_rack; web6 host_ip taken" {
		t.Fatalf("%s", r.raw)
	}
	names := map[string]map[string]any{}
	for _, d := range e.do(a, "/devices")["items"].([]any) {
		m := d.(map[string]any)
		names[m["name"].(string)] = m
	}
	if len(names) != 3 || names["web2"]["position_u"] != 14.0 || names["web2"]["height_u"] != 2.0 || names["web1"]["host_ip"] != "192.0.2.1" || names["web1"]["bmc_address"] != "198.51.100.1" {
		t.Fatalf("%v", names)
	}
	// R1 alone was made: nobody asked for R9 and R2 without a device in them. And the room grew for it,
	// which is said with its size before and after.
	if racks := e.do(a, "/racks")["items"].([]any); len(racks) != 1 || racks[0].(map[string]any)["name"] != "R1" {
		t.Fatalf("%v", racks)
	}
	if grown := fmt.Sprint(res["grown"]); grown != "[map[depth_mm:3600 room:Hall was_depth_mm:1900 was_width_mm:3000 width_mm:3000]]" {
		t.Fatalf("grown %s", grown)
	}
}

// The example comes out again whole, and an admin sees first what that would delete.
func TestRemoveExample(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.Example = examples.Example
	c := e.client()
	r := c.do("POST", "/setup/admin", map[string]any{"code": testCode, "username": "admin", "password": "correct horse battery"}).want(t, 200)
	c.csrf = r.body["csrf"].(string)
	c.do("PUT", "/setup/install", map[string]any{"name": "Lab", "timezone": "UTC"}).want(t, 200)
	c.do("POST", "/setup/finish", map[string]any{"start": "example"}).want(t, 200)

	op := e.user(c, "olga", "operator")
	op.do("GET", "/example", nil).want(t, 403)
	op.do("POST", "/example/remove", nil).want(t, 403)

	r = c.do("GET", "/example", nil).want(t, 200)
	counts := r.body["counts"].(map[string]any)
	if r.body["applied"] != false || counts["device"].(map[string]any)["deleted"].(float64) < 100 {
		t.Fatalf("%s", r.raw)
	}
	if n := e.do(c, "/overview")["devices"].(float64); n < 100 {
		t.Fatalf("looking deleted %v devices", n)
	}
	// Every thing it recorded has its version kept, also what the server adds to the file (its
	// work orders): one at 0 is read as never changed, and goes with the example whatever someone
	// did to it.
	items, err := e.srv.store.ExampleItems(context.Background(), e.srv.store.Read())
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Version == 0 {
			t.Errorf("the example's %s %d was recorded without its version", it.Entity, it.ID)
		}
	}
	// Its work orders: one for tomorrow, given to whoever loaded the example, and one done last
	// week that changed nothing the records do not say already.
	w := c.do("GET", "/work-orders", nil).want(t, 200)
	if s := string(w.raw); w.body["total"].(float64) != 2 || !strings.Contains(s, `"title":"Install gpu09 at A08","kind":"install","state":"planned"`) ||
		!strings.Contains(s, `"assignee":"admin"`) || !strings.Contains(s, `"state":"done"`) {
		t.Fatalf("the example's work orders: %s", s)
	}
	done := c.do("GET", "/work-orders/2", nil).want(t, 200)
	if s := string(done.raw); !strings.Contains(s, `"steps_done":3`) || !strings.Contains(s, `"subject":"gpu08 eth0 - leaf-a08 Ethernet4"`) ||
		strings.Contains(s, `"changes":[{`) || !strings.Contains(s, `"from":null`) {
		t.Fatalf("the done work order: %s", s)
	}
	if strings.Contains(string(c.do("GET", "/devices?q=gpu09", nil).want(t, 200).raw), "gpu09") {
		t.Fatal("the planned work order put its device in before it was done")
	}
	// A work order of someone's own that is about one of the example's devices keeps the example
	// in: its step would lose the device.
	mine := c.do("POST", "/work-orders", map[string]any{"title": "Swap a disk"}).want(t, 201)
	cn := c.do("GET", "/devices?q=cn001", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)["id"]
	c.do("POST", fmt.Sprintf("/work-orders/%v/steps", mine.body["id"]), map[string]any{"kind": "remove", "device_id": cn}).want(t, 201)
	if r := c.do("GET", "/example", nil).want(t, 200); !strings.Contains(string(r.raw), `its step 1 is about the example's device`) {
		t.Fatalf("%s", r.raw)
	}
	c.do("DELETE", fmt.Sprintf("/work-orders/%v", mine.body["id"]), nil, "If-Match", `"1"`).want(t, 204)
	// So does a check someone begins at one of its racks, which the rack would take along. The
	// example's own checks, of that rack too, do not.
	rack := c.do("GET", "/devices?q=cn001", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)["rack_id"]
	check := c.do("POST", "/rack-checks", map[string]any{"rack_id": rack}).want(t, 201)
	if r := c.do("GET", "/example", nil).want(t, 200); !strings.Contains(string(r.raw), `"entity":"rack_check"`) || strings.Count(string(r.raw), `"code":"in_use"`) != 1 {
		t.Fatalf("%s", r.raw)
	}
	c.do("DELETE", fmt.Sprintf("/rack-checks/%v", check.body["id"]), nil, "If-Match", `"1"`).want(t, 204)
	// The front page says that the example is there, without working out what it is.
	if ov := e.do(c, "/overview"); ov["example"] != true {
		t.Fatalf("%v", ov)
	}
	r = c.do("POST", "/example/remove", nil).want(t, 200)
	if r.body["applied"] != true {
		t.Fatalf("%s", r.raw)
	}
	if ov := e.do(c, "/overview"); ov["devices"].(float64) != 0 || ov["racks"].(float64) != 0 || ov["example"] != false {
		t.Fatalf("%v", ov)
	}
	if w := c.do("GET", "/work-orders", nil).want(t, 200); w.body["total"].(float64) != 0 {
		t.Fatalf("the example's work orders stayed: %s", w.raw)
	}
	// The audit log says it was the removal.
	if a := c.do("GET", "/audit?limit=5", nil).want(t, 200); !strings.Contains(string(a.raw), "example removed: ") {
		t.Fatalf("%s", a.raw)
	}
	// Nothing left: nothing to delete.
	if r := c.do("GET", "/example", nil).want(t, 200); len(r.body["counts"].(map[string]any)) != 0 {
		t.Fatalf("%s", r.raw)
	}
}

// An installation that started empty has no example to delete, even when its own things carry
// the example's names: removal goes by what the example recorded of itself, never by name.
func TestRemoveExampleLeavesNamesakes(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.Example = examples.Example
	c := e.client()
	r := c.do("POST", "/setup/admin", map[string]any{"code": testCode, "username": "admin", "password": "correct horse battery"}).want(t, 200)
	c.csrf = r.body["csrf"].(string)
	c.do("PUT", "/setup/install", map[string]any{"name": "Lab", "timezone": "UTC"}).want(t, 200)
	c.do("POST", "/setup/finish", map[string]any{"start": "empty"}).want(t, 200)
	// The example's own site and device names, made by hand.
	c.do("POST", "/sites", map[string]any{"name": "Example campus"}).want(t, 201)
	c.do("POST", "/devices", map[string]any{"name": "leaf-a01", "kind": "switch"}).want(t, 201)

	if r := c.do("GET", "/example", nil).want(t, 200); len(r.body["counts"].(map[string]any)) != 0 {
		t.Fatalf("an empty start offers an example to delete: %s", r.raw)
	}
	c.do("POST", "/example/remove", nil).want(t, 200)
	if ov := e.do(c, "/overview"); ov["devices"].(float64) != 1 {
		t.Fatalf("deleting the example took someone's own device: %v", ov)
	}
}

// sheetFile is a workbook of one sheet: a row of names, then a row with one cell of the text
// cell, written in pieces so that a large cell takes no large buffer to make.
func sheetFile(t *testing.T, cell io.Reader) []byte {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	part := func(name, body string) io.Writer {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, body)
		return w
	}
	part("[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/></Types>`)
	part("_rels/.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`)
	part("xl/workbook.xml", `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets></workbook>`)
	part("xl/_rels/workbook.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`)
	w := part("xl/worksheets/sheet1.xml", `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>Name</t></is></c><c r="B1" t="inlineStr"><is><t>Notes</t></is></c></row><row r="2"><c r="A2" t="inlineStr"><is><t>cn01</t></is></c><c r="B2" t="inlineStr"><is><t>`)
	if _, err := io.Copy(w, cell); err != nil {
		t.Fatal(err)
	}
	io.WriteString(w, `</t></is></c></row></sheetData></worksheet>`)
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// A workbook that unpacks to more than a sheet may hold is refused in a short answer, and a
// preview shows the start of long cells, not all of them.
func TestImportTableLimits(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	op := e.user(a, "olga", "operator")
	// A cell of 256 MiB, in a file of 256 KB.
	bomb := sheetFile(t, io.LimitReader(repeatByte('A'), 256<<20))
	r := op.do("POST", "/import/table", map[string]any{"filename": "x.xlsx", "file": bomb}).want(t, 422)
	if len(r.raw) > 4<<10 || !strings.Contains(string(r.raw), "unpacks") {
		t.Fatalf("%d bytes: %.300s", len(r.raw), r.raw)
	}
	// A cell of 30,000 characters is read whole and shown cut.
	long := strings.Repeat("가", 30000)
	r = op.do("POST", "/import/table", map[string]any{"filename": "x.xlsx", "file": sheetFile(t, strings.NewReader(long))}).want(t, 200)
	rows := r.body["preview"].(map[string]any)["rows"].([]any)
	shown := rows[0].([]any)[1].(string)
	if shown != strings.Repeat("가", 200)+"..." || len(r.raw) > 8<<10 {
		t.Fatalf("%d bytes, cell of %d characters", len(r.raw), len([]rune(shown)))
	}
}

// repeatByte reads as the same byte without end.
type repeatByte byte

func (b repeatByte) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = byte(b)
	}
	return len(p), nil
}

// The example is dcimsum's own data: its devices are confirmed whoever loads it, without leaning
// on the sign-in of the admin who chose it at the first run. Loaded with no writer at all, so
// that only loadExample can say who writes, not one of its devices waits for an admin.
func TestExampleDevicesNeedNoConfirmation(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.Example = examples.Example
	if err := e.srv.loadExample(context.Background()); err != nil {
		t.Fatal(err)
	}
	var total, waiting int
	if err := e.st.Read().QueryRow("SELECT count(*), coalesce(sum(reach_unconfirmed), 0) FROM devices").Scan(&total, &waiting); err != nil {
		t.Fatal(err)
	}
	if total < 100 || waiting != 0 {
		t.Fatalf("%d devices, %d of them wait for an admin", total, waiting)
	}
}

// Imports wait for each other before their body is read, and what is refused says when to come
// back. An address with more in it than an address is refused at the door.
func TestOneImportAtATime(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	body := map[string]any{"filename": "list.csv", "file": []byte("name\nweb1\n")}
	e.srv.importing <- struct{}{}
	done := make(chan reply, 1)
	go func() { done <- a.do("POST", "/import/table", body) }()
	select {
	case r := <-done:
		t.Fatalf("it did not wait: %d", r.status)
	case <-time.After(300 * time.Millisecond):
	}
	<-e.srv.importing
	(<-done).want(t, 200)

	for field, v := range map[string]string{"host_ip": "fe80::1%eth0\nMatch exec x", "snmp_address": "fe80::1%a b"} {
		a.do("POST", "/devices", map[string]any{"name": "web2", "kind": "server", field: v}).want(t, 422)
	}
	cred := a.do("POST", "/credentials", map[string]any{"name": "jump", "kind": "ssh_password", "username": "j", "secret": "hunter2-secret"}).want(t, 201)
	a.do("POST", "/access-paths", map[string]any{"name": "dmz", "hops": []any{map[string]any{"host": "fe80::1%x -o ProxyCommand=id", "credential_id": cred.body["id"]}}}).want(t, 422)
}
