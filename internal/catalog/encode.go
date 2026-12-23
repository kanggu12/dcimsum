package catalog

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Encode writes models as the file in the binary has them: a line for each under a line for its maker,
// compressed. scripts/devicetypes uses it. The same models give the same bytes.
func Encode(commit, date string, list []*Entry) ([]byte, error) {
	letter := func(m map[string]string, v string) (string, error) {
		for k, name := range m {
			if name == v {
				return k, nil
			}
		}
		return "", fmt.Errorf("%q has no letter in the file", v)
	}
	list = slices.Clone(list)
	slices.SortStableFunc(list, func(a, b *Entry) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Maker), strings.ToLower(b.Maker)), cmp.Compare(a.Maker, b.Maker), cmp.Compare(strings.ToLower(a.Model), strings.ToLower(b.Model)), cmp.Compare(a.Model, b.Model))
	})
	var b strings.Builder
	b.WriteString(firstLine + "\t" + commit + "\t" + date + "\n")
	maker := ""
	for _, e := range list {
		if e.Maker != maker {
			maker = e.Maker
			b.WriteString("#" + maker + "\n")
		}
		what, err := letter(kinds, e.Kind)
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", e.Maker, e.Model, err)
		}
		if e.Half {
			what += "h"
		}
		if e.Airflow != "" {
			air, err := letter(airflows, e.Airflow)
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", e.Maker, e.Model, err)
			}
			what += strings.ToUpper(air)
		}
		height, weight := "", ""
		if e.HeightU != nil {
			height = strconv.FormatFloat(*e.HeightU, 'f', -1, 64)
		}
		if e.WeightKG > 0 {
			weight = strconv.FormatFloat(e.WeightKG, 'f', -1, 64)
		}
		line := []string{e.Model, e.Part, what, height, weight}
		for _, p := range [][]Ports{e.Inlets, e.Network, e.Console, e.Outlets, e.Front, e.Rear, e.Bays} {
			s := writePorts(p)
			// A name with one of the marks of the file in it would be read as something else.
			if fmt.Sprint(readPorts(s)) != fmt.Sprint(p) && len(p) > 0 {
				return nil, fmt.Errorf("%s %s: the ports %q are not read as they were", e.Maker, e.Model, s)
			}
			line = append(line, s)
		}
		text := strings.TrimRight(strings.Join(line, "\t"), "\t")
		if strings.Count(text, "\t") >= len(line) || strings.ContainsAny(text, "\n") || strings.HasPrefix(text, "#") {
			return nil, fmt.Errorf("%s %s: a name has a tab or a line break in it", e.Maker, e.Model)
		}
		b.WriteString(text + "\n")
	}
	var out bytes.Buffer
	z, err := gzip.NewWriterLevel(&out, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := z.Write([]byte(b.String())); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
