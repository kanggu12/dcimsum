// Package series counts on from a name, for things made several at once: node-08, node-09, node-10.
package series

import (
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

// lastDigits finds the last number in a name, for counting on from it.
var lastDigits = regexp.MustCompile(`^(.*?)(\d+)(\D*)$`)

// Names are n names that count on from the first: its last number goes up by one each, as
// wide as it was written (node-08, node-09, node-10), as the page that adds many does it. A name
// without a number gets one.
func Names(first string, n int) []string {
	if n == 1 {
		return []string{first}
	}
	out := make([]string, n)
	m := lastDigits.FindStringSubmatch(first)
	if m == nil {
		dash := "-"
		if first == "" || strings.ContainsAny(first[len(first)-1:], "-_. ") {
			dash = ""
		}
		width := max(2, len(strconv.Itoa(n)))
		for i := range out {
			out[i] = fmt.Sprintf("%s%s%0*d", first, dash, width, i+1)
		}
		return out
	}
	at, _ := new(big.Int).SetString(m[2], 10)
	for i := range out {
		num := at.String()
		if pad := len(m[2]) - len(num); pad > 0 {
			num = strings.Repeat("0", pad) + num
		}
		out[i] = m[1] + num + m[3]
		at.Add(at, big.NewInt(1))
	}
	return out
}
