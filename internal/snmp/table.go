package snmp

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/gosnmp/gosnmp"
)

// Tables of the makers' own lists. Their rows are named by one number or by several (the unit, the
// input and the phase), and which columns a model has differs, so a row is kept as what it answered
// and each reader takes from it what is there.

// cells are the values of one row of a table, by column.
type cells struct {
	// ix are the numbers that name the row.
	ix []uint32
	at map[int]gosnmp.SnmpPDU
}

// grid reads columns of a table, and gives its rows in the order the device counts them. The first
// column should be one that every model has: where it is not there, the device is asked whether it has
// the table at all, and the other columns are read only then.
//
// A column marked with still does not move between two full readings.
func (r *run) grid(entry string, columns ...int) ([]*cells, error) {
	if r.none[entry] {
		return nil, nil
	}
	defer func() { r.expect = 0 }()
	by := map[string]*cells{}
	var rows []*cells
	for i, c := range columns {
		fixed := c < 0
		c = max(c, -c)
		if err := r.readColumn(entry+strconv.Itoa(c), fixed, maxOutlets, func(ix []uint32, v gosnmp.SnmpPDU) {
			k := join(ix)
			row := by[k]
			if row == nil {
				row = &cells{ix: ix, at: map[int]gosnmp.SnmpPDU{}}
				by[k] = row
				rows = append(rows, row)
			}
			row.at[c] = v
		}); err != nil {
			return nil, err
		}
		r.expect = uint32(min(len(rows), manyRows))
		if i == 0 && len(rows) == 0 && len(columns) > 1 && !r.recalling {
			if there, err := r.there(strings.TrimSuffix(entry, ".")); err != nil || !there[0] {
				return nil, err
			}
		}
	}
	// A column that began later has added rows at the end.
	slices.SortStableFunc(rows, func(a, b *cells) int { return slices.Compare(a.ix, b.ix) })
	return rows, nil
}

// join writes the numbers of a row as they are in a name.
func join(ix []uint32) string {
	b := make([]byte, 0, len(ix)*4)
	for i, n := range ix {
		if i > 0 {
			b = append(b, '.')
		}
		b = strconv.AppendUint(b, uint64(n), 10)
	}
	return string(b)
}

// there tells for each of some places in the tree whether the device has anything under it, with one
// question for all of them: what comes after a place is under it, or the place is empty.
func (r *run) there(places ...string) ([]bool, error) {
	out := make([]bool, len(places))
	res, err := r.ask(func() (*gosnmp.SnmpPacket, error) { return r.g.GetNext(places) })
	if err != nil {
		return out, err
	}
	for i, v := range res.Variables {
		if i < len(places) && v.Type != gosnmp.EndOfMibView && v.Type != gosnmp.NoSuchObject && v.Type != gosnmp.NoSuchInstance {
			_, out[i] = under(places[i], v.Name)
		}
	}
	return out, nil
}

// numeric is a cell as a number, whichever way the device writes it: some send a number as text.
func numeric(v gosnmp.SnmpPDU) (float64, bool) {
	switch x := v.Value.(type) {
	case nil:
		return 0, false
	case []byte:
		f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimRight(string(x), "\x00")), 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	case float32:
		return float64(x), !math.IsNaN(float64(x)) && !math.IsInf(float64(x), 0)
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case string:
		// A name in the tree, which is no number.
		return 0, false
	}
	return float64(number(v)), true
}

// has tells whether the row has a column.
func (c *cells) has(column int) bool { return c != nil && c.at[column].Value != nil }

// text is a column as text, and empty for one that is not there.
func (c *cells) text(column int) string {
	if c == nil {
		return ""
	}
	return text(c.at[column])
}

// state is a column as the number of a state, and -1 for one that is not there. No state of the lists
// read here is -1 for anything but "not known".
func (c *cells) state(column int) int64 {
	if c == nil {
		return -1
	}
	n, ok := numeric(c.at[column])
	if !ok {
		return -1
	}
	return int64(n)
}

// amount is a column that counts something (watts, amps), times scale; nil when it is not there, and
// for less than nothing, which is how devices say that they do not measure it.
func (c *cells) amount(column int, scale float64) *float64 {
	v := c.signed(column, scale)
	if v == nil || *v < 0 {
		return nil
	}
	return v
}

// signed is a column that may be below zero, as a temperature, times scale; nil when it is not there.
func (c *cells) signed(column int, scale float64) *float64 {
	if c == nil {
		return nil
	}
	n, ok := numeric(c.at[column])
	if !ok {
		return nil
	}
	n *= scale
	return &n
}

// amount is a single value that counts something, as cells.amount is of a column.
func amount(v gosnmp.SnmpPDU, scale float64) *float64 {
	return (&cells{at: map[int]gosnmp.SnmpPDU{0: v}}).amount(0, scale)
}

// signed is a single value that may be below zero.
func signed(v gosnmp.SnmpPDU, scale float64) *float64 {
	return (&cells{at: map[int]gosnmp.SnmpPDU{0: v}}).signed(0, scale)
}

// celsius is a temperature in degrees Celsius, of one that is in Fahrenheit where fahrenheit says so.
func celsius(v *float64, fahrenheit bool) *float64 {
	if v == nil || !fahrenheit {
		return v
	}
	c := (*v - 32) / 1.8
	return &c
}

// byNumber are rows by the numbers that name them, to find what another table says of the same part.
func byNumber(rows []*cells) map[string]*cells {
	out := make(map[string]*cells, len(rows))
	for _, c := range rows {
		out[join(c.ix)] = c
	}
	return out
}
