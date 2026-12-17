package drift

import "testing"

// Names that look alike and are of different things are a difference, not a match.
func TestAlikeIsNotTheSame(t *testing.T) {
	for _, c := range []struct {
		name string
		r    Recorded
		o    Observed
		same bool
	}{
		// Hostnames: both with a domain, compared whole.
		{"same name in another domain", Recorded{Hostname: "web1.prod.example.com"}, Observed{Hostname: "web1", FQDN: "web1.dev.example.com"}, false},
		{"a name cut short of its domain", Recorded{Hostname: "leaf-01.mgmt"}, Observed{FQDN: "leaf-01.mgmt.example.net"}, true},
		{"localhost says nothing", Recorded{Hostname: "gpu01"}, Observed{Hostname: "localhost"}, true},
		{"localhost and another name", Recorded{Hostname: "gpu01"}, Observed{Hostname: "localhost.localdomain", FQDN: "gpu02.cluster"}, false},
		// Models: whole words, in order.
		{"a model number one digit longer", Recorded{Model: "PowerEdge R650"}, Observed{Model: "PowerEdge R6505"}, false},
		{"part of a model number", Recorded{Model: "R6"}, Observed{Model: "PowerEdge R760"}, false},
		{"the model with its family in front", Recorded{Model: "R650"}, Observed{Model: "Dell PowerEdge R650"}, true},
		{"a model number written with a dash", Recorded{Model: "SYS-1029P-TRT"}, Observed{Model: "SYS1029PTRT"}, true},
		// Vendors: nothing left of a name is no name, and a start of a name is a whole word.
		{"a name that is only company words", Recorded{Manufacturer: "Computer Corp"}, Observed{Manufacturer: "Supermicro"}, false},
		{"the start of another name", Recorded{Manufacturer: "AS"}, Observed{Manufacturer: "ASUSTeK Computer Inc."}, false},
		{"a name and more words", Recorded{Manufacturer: "Dell"}, Observed{Manufacturer: "Dell EMC"}, true},
		{"two names of one company", Recorded{Manufacturer: "HP"}, Observed{Manufacturer: "HPE"}, true},
		{"one name written apart", Recorded{Manufacturer: "Supermicro"}, Observed{Manufacturer: "Super Micro Computer, Inc."}, true},
	} {
		if got := Compute(c.r, c.o); (got == nil) != c.same {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}
