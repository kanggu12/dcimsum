package main

// The command of the page that holds a few devices beside each other.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// cellWidth is as far as one value goes in the table; --json has all of it.
const cellWidth = 46

// compared is a line of the comparison as the API gives it.
type compared struct {
	Key     string `json:"key"`
	Part    string `json:"part"`
	Differs bool   `json:"differs"`
	Cells   []struct {
		Value json.RawMessage `json:"value"`
		Odd   bool            `json:"odd"`
		Why   string          `json:"why"`
	} `json:"cells"`
}

// compareCmd prints two to eight devices beside each other, line by line.
func compareCmd(args []string, stdout, stderr io.Writer) error {
	l := newLook("compare", stdout, stderr)
	all := l.Bool("all", false, "the lines in which they are alike as well, and what every machine has of its own")
	only := l.String("fact", "", "only the lines whose name starts with this, as memory or storage.disks")
	names, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	if len(names) < 2 || len(names) > 8 {
		return fmt.Errorf("give the names of two to eight devices")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(names))
	for _, n := range names {
		id, err := findDevice(c, n)
		if err != nil {
			return err
		}
		if s := strconv.FormatInt(id, 10); !slices.Contains(ids, s) {
			ids = append(ids, s)
		}
	}
	if len(ids) < 2 {
		return fmt.Errorf("that is one device under several names")
	}
	path := "/devices/compare?ids=" + strings.Join(ids, ",")
	if !*all {
		path += "&differing=true"
	}
	var got struct {
		Devices []struct {
			Name string `json:"name"`
		} `json:"devices"`
		Same      int               `json:"same"`
		Different int               `json:"different"`
		Rows      []json.RawMessage `json:"rows"`
	}
	var raw json.RawMessage
	if _, err := c.do(http.MethodGet, path, nil, &raw); err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		return err
	}
	lines, err := readAs[compared](got.Rows)
	if err != nil {
		return err
	}
	kept := got.Rows[:0:0]
	lines = slices.DeleteFunc(lines, func(x compared) bool { return !strings.HasPrefix(x.Key, *only) })
	if *l.asJSON {
		if *only == "" {
			return l.json(raw)
		}
		for _, r := range got.Rows {
			var x compared
			if json.Unmarshal(r, &x) == nil && strings.HasPrefix(x.Key, *only) {
				kept = append(kept, r)
			}
		}
		return l.json(kept)
	}
	var p page
	if _, err := c.do(http.MethodGet, "/facts", nil, &p); err != nil {
		return err
	}
	catalog, err := readAs[factKind](p.Items)
	if err != nil {
		return err
	}
	kinds := map[string]factKind{}
	for _, k := range catalog {
		kinds[k.Key] = k
	}
	heads := []string{""}
	for _, d := range got.Devices {
		heads = append(heads, d.Name)
	}
	rows := make([][]string, 0, len(lines))
	for _, x := range lines {
		row := []string{strings.TrimSpace(strings.TrimPrefix(x.Key, "record.") + " " + x.Part)}
		for _, cell := range x.Cells {
			v := cut(cellOf(cell.Value, kinds[x.Key]), cellWidth)
			switch {
			case cell.Why == "none":
				v = "-"
			case cell.Why != "":
				v = "(" + strings.ReplaceAll(cell.Why, "_", " ") + ")"
			}
			if cell.Odd {
				v = "* " + v
			}
			row = append(row, v)
		}
		rows = append(rows, row)
	}
	if len(rows) > 0 {
		if err := l.table(heads, rows); err != nil {
			return err
		}
	}
	// With --fact the counts are of the lines shown: the server's are of every fact, and stood
	// over a table of a few. Of the differing lines only, how many are the same is not known.
	diff, same := got.Different, got.Same
	if *only != "" {
		diff, same = 0, 0
		for _, x := range lines {
			if x.Differs {
				diff++
			} else {
				same++
			}
		}
	}
	if *only != "" && !*all {
		fmt.Fprintf(stderr, "%d different", diff)
	} else {
		fmt.Fprintf(stderr, "%d different, %d the same", diff, same)
	}
	if diff > 0 {
		fmt.Fprint(stderr, "; * is not what most of them have, or not what the first has")
	}
	fmt.Fprintln(stderr)
	return nil
}

// cellOf writes one value on a line: for a part, its columns in the order of the catalog.
func cellOf(raw json.RawMessage, k factKind) string {
	var part map[string]json.RawMessage
	if json.Unmarshal(raw, &part) != nil || part == nil {
		return factText(raw, k.Unit)
	}
	var words []string
	for _, c := range k.Columns {
		if v := factText(part[c.Key], c.Unit); v != "" {
			words = append(words, v)
		}
	}
	return strings.Join(words, " ")
}

// cut shortens a text to n characters, the last three of them dots.
func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-3]) + "..."
	}
	return s
}
