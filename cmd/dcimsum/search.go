package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// hitWords are what the kinds of thing are called in the search's table.
var hitWords = map[string]string{"power_source": "power source", "power_panel": "panel", "power_circuit": "circuit", "work_order": "work order", "spare": "spare part", "rack_reservation": "reservation"}

// searchCmd finds things of every kind by what is written on them.
func searchCmd(args []string, stdout, stderr io.Writer) error {
	l := newLook("search", stdout, stderr)
	kind := l.String("kind", "", "only these kinds, separated by commas: room, rack, device, cable, power_source, power_panel, power_circuit, work_order, spare, rack_reservation")
	limit := l.Int("limit", 10, "how many of each kind at most, from 1 to 50")
	text, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if strings.TrimSpace(strings.Join(text, " ")) == "" {
		return errors.New("give the text to look for: dcimsum search A1-02")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q := url.Values{"q": {strings.Join(text, " ")}, "limit": {strconv.Itoa(*limit)}}
	if *kind != "" {
		q.Set("kind", *kind)
	}
	var raw struct {
		Items []json.RawMessage `json:"items"`
		More  []string          `json:"more"`
	}
	if _, err := c.do(http.MethodGet, "/search?"+q.Encode(), nil, &raw); err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(raw.Items)
	}
	type hit struct {
		Entity string `json:"entity"`
		Name   string `json:"name"`
		Detail string `json:"detail"`
		Where  string `json:"where"`
		State  string `json:"state"`
	}
	items, err := readAs[hit](raw.Items)
	if err != nil {
		return err
	}
	word := func(entity string) string { return cmp.Or(hitWords[entity], entity) }
	rows := make([][]string, len(items))
	for i, h := range items {
		// A work order says how far it is where the others say what tells them apart.
		detail := h.Detail
		if h.State != "" {
			detail = strings.TrimSpace(strings.ReplaceAll(h.State, "_", " ") + "  " + h.Detail)
		}
		rows[i] = []string{word(h.Entity), h.Name, detail, h.Where}
	}
	if err := l.table([]string{"KIND", "NAME", "DETAIL", "WHERE"}, rows); err != nil {
		return err
	}
	l.counted(len(items), "found", "found")
	for _, k := range raw.More {
		io.WriteString(stderr, "There are more of the kind "+visible(word(k))+"; --limit or --kind shows them.\n")
	}
	return nil
}
