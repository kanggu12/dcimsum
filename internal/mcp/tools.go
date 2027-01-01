package mcp

import (
	"slices"
	"strconv"
	"strings"
)

// part is tools about one thing. A client whose model has little room is offered some of them: all tools together take it as
// much as a short book.
type part struct {
	// Name is what a client asks for it by. The part without one is offered always: where to look first, and the way to the
	// rest of the API.
	Name  string
	tools func() []*tool
}

// parts are the tools in the order they are listed in: by what they are about, and in each part looking before changing.
// Fields have the API's names, or longer ones where those are short.
var parts = []part{
	{"", lookTools},
	{"devices", func() []*tool {
		return slices.Concat(deviceTools(), modelTools(), firmwareTools(), fieldTools(), lifeTools(), leavingTools())
	}},
	{"racks", func() []*tool { return slices.Concat(placeTools(), teamTools(), spaceTools()) }},
	{"power", func() []*tool { return slices.Concat(chainTools(), energyTools(), powerTools()) }},
	{"photos", photoTools},
	{"network", func() []*tool { return slices.Concat(networkTools(), patchTools(), labelTools()) }},
	{"issues", func() []*tool { return slices.Concat(faultTools(), rcaTools(), reliabilityTools()) }},
	{"work", func() []*tool { return slices.Concat(workTools(), checkTools()) }},
	{"clusters", clusterTools},
	{"collection", func() []*tool { return slices.Concat(collectTools(), gatewayTools(), definitionTools()) }},
	{"import", func() []*tool { return slices.Concat(netboxTools(), opendcimTools()) }},
	{"system", serverTools},
	{"", generalTools},
}

// allTools are the tools of all parts, each with the name of its own.
func allTools() []*tool {
	var out []*tool
	for _, p := range parts {
		for _, t := range p.tools() {
			t.part = p.Name
			out = append(out, t)
		}
	}
	return out
}

// PartNames are the parts that a client may ask for.
func PartNames() []string {
	var out []string
	for _, p := range parts {
		if p.Name != "" {
			out = append(out, p.Name)
		}
	}
	return out
}

// PartsOf reads names of parts with commas between, as "devices,issues". None at all is all of them. The error names those
// there are.
func PartsOf(text string) ([]string, error) {
	var out []string
	for name := range strings.SplitSeq(text, ",") {
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		if !slices.Contains(PartNames(), name) {
			return nil, wrong("tools", "There are no tools "+strconv.Quote(name)+". There are: "+strings.Join(PartNames(), ", ")+".")
		}
		out = append(out, name)
	}
	return out, nil
}

// Pages are the arguments of a list that is read a page at a time. The tools embed them, and the
// schema is made of exported fields alone.
type Pages struct {
	Limit  int `json:"limit,omitempty" minimum:"1" maximum:"500" default:"50" doc:"How many at most."`
	Offset int `json:"offset,omitempty" minimum:"0" doc:"How many to skip: next in the last answer says how many."`
}

// size is how many are asked for.
func (p *Pages) size() int {
	if p.Limit == 0 {
		return 50
	}
	return p.Limit
}

// cutTo is the part of a list that was read whole which the pages ask for.
func cutTo[T any](p *Pages, all []T) []T {
	from := min(p.Offset, len(all))
	return all[from:min(from+p.size(), len(all))]
}
