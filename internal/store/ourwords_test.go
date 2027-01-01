package store

import (
	"context"
	"regexp"
	"testing"

	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// notOurWords are the columns that look like those of names and are not asked for them, each with why.
var notOurWords = map[string]string{
	// An address is seen by its looks wherever it stands, and a host in a URL with it.
	"alert_channels.address_hint": "address", "audit.ip": "address", "cluster_nodes.addresses": "address", "clusters.url": "address",
	"gateways.address": "address", "gateways.addresses": "address", "host_keys.address": "address", "identity_providers.metadata_url": "address",
	"identity_providers.sign_in_url": "address", "netboxes.trust_addresses": "address", "netboxes.url": "address", "observed_addresses.address": "address",
	"observed_neighbors.mgmt_address": "address", "opendcims.url": "address", "scan_finds.address": "address", "scans.addresses": "address",
	"secret_stores.url": "address", "servers.address": "address", "sessions.ip": "address", "tickets.url": "address", "tls_pins.address": "address",
	"work_orders.ticket_url": "address", "firmware_wants.url": "address", "label_printers.address": "address",
	// The words of parts and of settings, which would take the parts out of the text.
	"custom_fields.name": "a label", "device_roles.name": "a kind of device", "power_circuits.name": "a breaker, as the PDU itself calls it",
	"snmp_definitions.name": "a kind of device", "spares.name": "a kind of part", "disposal_disks.name": "a bay", "devices.serial_log": "a setting", "identity_providers.email_claim": "a setting",
	// What a person calls something of their own in dcimsum, which no device knows.
	"saved_views.name": "of dcimsum alone", "tokens.name": "of dcimsum alone", "netbox_items.name": "a copy of what is recorded",
	"alert_channels.name": "of dcimsum alone", "alert_channels.target_name": "of dcimsum alone",
	// These are called as the product is, and a device may well run a Keycloak of its own.
	"identity_providers.name": "of dcimsum alone", "secret_stores.name": "of dcimsum alone", "opendcims.name": "of dcimsum alone",
	"label_templates.name": "of dcimsum alone", "label_printers.name": "of dcimsum alone",
	"text_pictures.name": "a key made of random letters", "sqlite_sequence.name": "of the database",
}

// Every column that holds a name, a host or a serial number is asked for its words, or is left out for a reason: one
// that is added and forgotten would leave its names in a file that is shown to anybody.
func TestOurWordsKnowsEveryName(t *testing.T) {
	// The columns are the same in every database.
	storetest.OnlySQLite(t)
	s := open(t)
	rows, err := s.Read().QueryContext(context.Background(), `SELECT m.name, p.name FROM sqlite_master m JOIN pragma_table_info(m.name) p
		WHERE m.type = 'table' AND (p.name LIKE '%name' OR p.name LIKE '%host%' OR p.name LIKE '%address%' OR p.name LIKE '%serial%'
			OR p.name LIKE '%ip' OR p.name LIKE '%email%' OR p.name LIKE '%url%' OR p.name LIKE '%asset%' OR p.name LIKE '%contract%') ORDER BY 1, 2`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			t.Fatal(err)
		}
		at := table + "." + column
		seen[at] = true
		asked := false
		from := regexp.MustCompile(`SELECT (DISTINCT )?` + column + ` FROM ` + table + `\b`)
		for _, w := range ourWords {
			asked = asked || from.MatchString(w.query)
		}
		if why := notOurWords[at]; !asked && why == "" {
			t.Errorf("%s is not asked for its words: add it to ourWords, or to notOurWords with why", at)
		} else if asked && why != "" {
			t.Errorf("%s is asked for its words and is said not to be: %s", at, why)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for at := range notOurWords {
		if !seen[at] {
			t.Errorf("%s is not there any more", at)
		}
	}
}
