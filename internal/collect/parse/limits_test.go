package parse

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect/probe"
)

// A machine that makes up neighbors has as many kept as a switch may have.
func TestMostNeighbors(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"lldp":[{"interface":[`)
	for n := range maxNeighbors + 500 {
		if n > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"name":"e%d","chassis":[{"id":[{"value":"02:00:00:00:%02x:%02x"}]}]}`, n, n>>8&255, n&255)
	}
	b.WriteString(`]}]}`)
	res := ParseSections(&probe.Output{Complete: true, Sections: []probe.Section{{Name: "lldp", Code: "0", Out: []byte(b.String())}}}, nil)
	if len(res.Neighbors) != maxNeighbors {
		t.Errorf("%d neighbors", len(res.Neighbors))
	}
}
