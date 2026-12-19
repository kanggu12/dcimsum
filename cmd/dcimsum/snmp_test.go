package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestSNMPCommands is what the commands say of a switch and a PDU read over SNMP, from a server
// that answers with such.
func TestSNMPCommands(t *testing.T) {
	ownConfig(t)
	answers := map[string]string{
		"/api/v1/devices":         `{"items":[{"id":7,"name":"leaf-01","version":3}],"total":1}`,
		"/api/v1/devices/7":       `{"id":7,"name":"leaf-01","kind":"switch","status":"active","host_ip":"192.0.2.7","snmp_enabled":true,"snmp_address":"198.51.100.7:1161"}`,
		"/api/v1/devices/7/facts": `{"facts":[],"drift":[],"missing":[],"neighbors":[]}`,
		"/api/v1/facts":           `{"items":[],"total":0}`,
		"/api/v1/devices/7/macs":  `{"items":[{"port":"Eth1","mac":"02:00:00:00:00:01","vlan":20,"owner_id":9,"owner_name":"web","interface":"eno1"},{"port":"Eth2","mac":"02:00:00:00:00:02","vlan":0}],"total":2}`,
		"/api/v1/devices/7/ports": `{"items":[{"port":"Eth1","cable":null,"seen":[{"device_name":"web","port":"eno1","by":"mac"}],"state":"learned"}],"total":1}`,
		"/api/v1/cables/links": `{"items":[{"a":{"device_id":1,"device_name":"db","port":"eno1"},"b":{"device_id":7,"device_name":"leaf-01","port":"Eth3"},"both":true,"by":"lldp"},
			{"a":{"device_id":9,"device_name":"web","port":"eno1"},"b":{"device_id":7,"device_name":"leaf-01","port":"Eth1"},"by":"mac"}],"total":2}`,
		"/api/v1/cables/connect": `{"created":1,"completed":0}`,
		"/api/v1/collect":        `{"job_id":4}`,
		"/api/v1/devices/bulk":   `{"items":[]}`,
		"/api/v1/devices/7/pdu": `{"rated_w":7360,"count":24,"load_w":400,"alone_w":800,"read":1,"measured_w":4120,"measured_a":6.5,"measured_at":"2026-12-01T00:00:00Z",
			"outlets":[{"port":"1","device_name":"web","device_port":"psu1","power_w":800,"cords":2,"measured_w":412,"state":"on"}]}`,
	}
	var sent string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := answers[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodPost {
			b, _ := io.ReadAll(r.Body)
			sent = string(b)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, body)
	}))
	t.Cleanup(s.Close)
	t.Setenv("DCIMSUM_SERVER", s.URL)
	t.Setenv("DCIMSUM_TOKEN", "dcs_made_up")

	want(t, []string{"device", "leaf-01"}, "snmp", "198.51.100.7:1161")
	want(t, []string{"macs", "leaf-01"}, "PORT", "Eth1", "02:00:00:00:00:01", "20", "web eno1")
	if l := jsonItems(t, "macs", "leaf-01", "eth1"); len(l) != 2 {
		t.Errorf("addresses: %v", l)
	}
	wantError(t, []string{"macs"}, "give the switch")
	want(t, []string{"ports", "leaf-01"}, "web eno1 (by its MAC address)", "learned")
	want(t, []string{"pdu", "leaf-01"}, "It measures 4.1 kW and 6.5 A itself", "MEASURED", "412", "on")

	want(t, []string{"links"}, "db eno1", "seen from both ends", "web eno1", "by its MAC address")
	if l := jsonItems(t, "links", "--by", "mac"); len(l) != 1 || l[0]["by"] != "mac" {
		t.Errorf("links by MAC address: %v", l)
	}
	// What only a MAC table tells is not recorded unless it is asked for.
	want(t, []string{"links", "--record"}, "Recorded 1 cable")
	if strings.Contains(sent, `"device_id":9`) || !strings.Contains(sent, `"device_id":1`) {
		t.Errorf("recorded %s", sent)
	}
	want(t, []string{"links", "--record", "--by", "mac"}, "Recorded 1 cable")
	if !strings.Contains(sent, `"device_id":9`) || strings.Contains(sent, `"device_id":1,`) {
		t.Errorf("recorded %s", sent)
	}
	wantError(t, []string{"links", "--by", "eye"}, "--by is lldp or mac")

	want(t, []string{"collect", "leaf-01", "--only", "snmp"}, "Collecting from 1 device")
	if !strings.Contains(sent, `"sources":["snmp"]`) {
		t.Errorf("asked for %s", sent)
	}
	want(t, []string{"set", "leaf-01", "--snmp", "on"})
	if !strings.Contains(sent, `"snmp_enabled":true`) {
		t.Errorf("set %s", sent)
	}
	wantError(t, []string{"set", "leaf-01", "--snmp", "maybe"}, "--snmp is on or off")
}
