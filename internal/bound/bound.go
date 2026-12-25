// Package bound has limits for what other machines answer. A device, a mail server or a NetBox
// may be broken or in someone else's hands, and what it sends must not cost the server more than
// what any honest one would.
package bound

import (
	"errors"
	"net"
	"sync/atomic"
)

// Items counts what a JSON text makes the reader allocate for: its objects, and the other values
// that stand in lists. A list of nulls holds no object, and still each null becomes a whole
// struct in a Go slice: 12 KB of them, compressed, took 1.4 GB. The count stops at most. The text
// need not be valid; what is not JSON is refused by whoever reads it next.
func Items(data []byte, most int) int {
	// stack says of each open bracket whether it is a list's. Its depth is bounded as
	// encoding/json bounds it.
	stack := make([]bool, 0, 32)
	n, value := 0, false // value: a list's next value may start here
	for i := 0; i < len(data) && n < most; i++ {
		switch c := data[i]; c {
		case ' ', '\t', '\r', '\n', ':':
		case '{', '[':
			if c == '{' || value {
				n++
			}
			if len(stack) >= 10000 {
				return most
			}
			stack = append(stack, c == '[')
			value = c == '['
		case '}', ']':
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			value = false
		case ',':
			value = len(stack) > 0 && stack[len(stack)-1]
		default:
			if value {
				n++
				value = false
			}
			if c == '"' {
				// To the end of the string, over what is escaped.
				for i++; i < len(data) && data[i] != '"'; i++ {
					if data[i] == '\\' {
						i++
					}
				}
			}
		}
	}
	return n
}

// Values counts the values of a JSON text, those of objects among them, for one that is read without a form of its own:
// there each member of an object is a value of its own in memory, whatever it is called. The count stops at most.
func Values(data []byte, most int) int {
	n := 1
	for i := 0; i < len(data) && n < most; i++ {
		switch data[i] {
		case '{', '[', ',':
			n++
		case '"':
			// To the end of the string, over what is escaped.
			for i++; i < len(data) && data[i] != '"'; i++ {
				if data[i] == '\\' {
					i++
				}
			}
		}
	}
	return n
}

// ErrTooMuch is the end of a connection whose other side sent more than it was given.
var ErrTooMuch = errors.New("the other side sent more than it has to say")

// Conn is c with no more than most bytes to read from it. Protocols of lines are read a line at a
// time however long it is, and one that never ends fills the memory.
func Conn(c net.Conn, most int64) net.Conn {
	b := &conn{Conn: c}
	b.left.Store(most)
	return b
}

type conn struct {
	net.Conn
	left atomic.Int64
}

func (c *conn) Read(b []byte) (int, error) {
	left := c.left.Load()
	if left <= 0 {
		return 0, ErrTooMuch
	}
	if int64(len(b)) > left {
		b = b[:left]
	}
	n, err := c.Conn.Read(b)
	c.left.Add(int64(-n))
	return n, err
}
