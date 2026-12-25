package mcp

import "slices"

// allTools are the tools in the order they are listed in: by what they are about, and in each
// part looking before changing. Fields have the API's names, or longer ones where those are short.
func allTools() []*tool {
	return slices.Concat(lookTools(), deviceTools(), modelTools(), fieldTools(), lifeTools(), placeTools(), teamTools(), spaceTools(), chainTools(), photoTools(), networkTools(), patchTools(), faultTools(), workTools(), checkTools(), clusterTools(), collectTools(), gatewayTools(), definitionTools(), powerTools(), netboxTools(), opendcimTools(), serverTools(), generalTools())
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
