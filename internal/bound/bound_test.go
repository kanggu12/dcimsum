package bound

import (
	"errors"
	"io"
	"net"
	"strings"
	"testing"
)

func TestItems(t *testing.T) {
	for text, want := range map[string]int{
		``:                                    0,
		`null`:                                0,
		`{}`:                                  1,
		`{"a":1,"b":"x,y","c":null}`:          1,
		`[]`:                                  0,
		`[null,null , null]`:                  3,
		`[1,"a,b","\"[,",true]`:               4,
		`[{"a":[1,2]},{}]`:                    4,
		`[[],[null]]`:                         3,
		`{"a":[{"b":[[1]]}],"c":[0.5]}`:       5,
		`{"Temperatures":[null,null]}`:        3,
		`["\\",null]`:                         2,
		`[` + strings.Repeat("0,", 99) + `0]`: 100,
	} {
		if got := Items([]byte(text), 1000); got != want {
			t.Errorf("%.40s: %d, want %d", text, got, want)
		}
	}
	if got := Items([]byte("["+strings.Repeat("null,", 5000)), 100); got != 100 {
		t.Errorf("it counted on to %d", got)
	}
	if got := Items([]byte(strings.Repeat("[", 20000)), 100000); got != 100000 {
		t.Errorf("a deep text counts %d", got)
	}
}

func TestConn(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	go func() {
		defer b.Close()
		io.WriteString(b, strings.Repeat("x", 300))
	}()
	got, err := io.ReadAll(Conn(a, 100))
	if len(got) != 100 || !errors.Is(err, ErrTooMuch) {
		t.Errorf("%d bytes, %v", len(got), err)
	}
}

func TestValues(t *testing.T) {
	for text, want := range map[string]int{
		`null`:                         1,
		`{"a":1,"b":"x,y{[","c":[]}`:   5,
		`[{},{}]`:                      5,
		`{"a\",":1,"b":{"c":1,"d":2}}`: 5,
	} {
		if got := Values([]byte(text), 1000); got != want {
			t.Errorf("%s: %d, want %d", text, got, want)
		}
	}
	// Members of one object, of which Items counts one.
	many := []byte(`{` + strings.Repeat(`"a":1,`, 5000) + `"b":1}`)
	if got := Values(many, 100); got != 100 {
		t.Errorf("it counted on to %d", got)
	}
	if got := Items(many, 100); got != 1 {
		t.Errorf("Items counts %d", got)
	}
}
