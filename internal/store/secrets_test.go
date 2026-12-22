package store

import (
	"slices"
	"strings"
	"testing"
)

// Every place that a sealed secret is stored in is one that a change of the key goes through: one that is
// left out could not be opened after it.
func TestResealsEverySecret(t *testing.T) {
	var known []string
	for _, in := range sealedIn {
		known = append(known, in.table+"."+in.sealed)
	}
	n := 0
	for table, columns := range schemaOf(t, open(t)) {
		for _, c := range columns {
			if c.name != "sealed" && c.name != "secret" || strings.HasPrefix(table, "sqlite") {
				continue
			}
			n++
			if !slices.Contains(known, table+"."+c.name) {
				t.Errorf("%s.%s is not sealed anew", table, c.name)
			}
		}
	}
	if n != len(sealedIn) {
		t.Errorf("%d places in the database and %d known", n, len(sealedIn))
	}
}
