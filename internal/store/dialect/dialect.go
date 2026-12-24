// Package dialect turns the SQL of the store into that of PostgreSQL and of MySQL.
//
// The store's SQL is written once, as SQLite reads it, and SQLite gets it untouched. The other
// databases say a short list of things in another way: the marks of the parameters, the functions
// on JSON, a row that is there already. This package knows that list and nothing else. A statement
// is read word by word, so text in quotes is never taken for a part of it, and what the list does
// not name goes through as it is: the tests of the store run on every database, and a statement
// that one of them does not take fails there.
package dialect

import (
	"strconv"
	"strings"
)

// Dialect is the SQL of one kind of database.
type Dialect struct {
	// Name is what the kind is called in a message.
	Name string
	// numbered is whether a parameter is $1 and not ?.
	numbered bool
	// words are those that are another word, or the same one in quotes as it is reserved.
	words map[string]string
	// calls are the functions that are written in another way, by their arguments.
	calls map[string]func(args []string) string
	// duplicate is whether a row that is there already is ON DUPLICATE KEY and not ON CONFLICT.
	duplicate bool
	// text is the collation that tells every letter apart, and a space at the end.
	text string
}

// Postgres is PostgreSQL's.
var Postgres = &Dialect{
	Name:     "PostgreSQL",
	numbered: true,
	words: map[string]string{
		// SQLite's LIKE takes ASCII letters in either case.
		"like": "ILIKE",
		// To SQLite a CROSS JOIN ... ON is a join in the order it is written in. MySQL takes that as a join.
		"cross": "INNER",
	},
	calls: map[string]func([]string) string{
		"ifnull": func(a []string) string { return "coalesce(" + strings.Join(a, ", ") + ")" },
		"iif":    func(a []string) string { return "CASE WHEN " + a[0] + " THEN " + a[1] + " ELSE " + a[2] + " END" },
		"max":    ofSeveral("max", "greatest"),
		"min":    ofSeveral("min", "least"),
		"instr":  func(a []string) string { return "strpos(" + a[0] + ", " + a[1] + ")" },
		"cast":   castAs(map[string]string{"INTEGER": "BIGINT"}),
		// The separator's argument may go on with the order, which both write in the same way.
		"group_concat": func(a []string) string { return "string_agg((" + a[0] + ")::text, " + a[1] + ")" },
		"json_extract": func(a []string) string {
			if key := jsonKey(a[1]); key != "" {
				return "((" + a[0] + ")::jsonb ->> '" + key + "')"
			}
			return "((" + a[0] + ")::jsonb #>> '{}')"
		},
		"json_array_length": func(a []string) string {
			return "CASE WHEN jsonb_typeof((" + a[0] + ")::jsonb) = 'array' THEN jsonb_array_length((" + a[0] + ")::jsonb) ELSE 0 END"
		},
	},
}

// MySQL is MySQL's, and MariaDB's but for what is below, on a connection that reads || and quotes as the standard does
// (see the store's modes).
var MySQL = &Dialect{
	Name: "MySQL",
	words: map[string]string{
		// Text is compared letter by letter, and SQLite's LIKE takes ASCII letters in either case.
		"like":   "COLLATE utf8mb4_general_ci LIKE",
		"match":  "`match`",
		"key":    "`key`",
		"before": "`before`",
	},
	calls: map[string]func([]string) string{
		"iif":  func(a []string) string { return "if(" + strings.Join(a, ", ") + ")" },
		"max":  ofSeveral("max", "greatest"),
		"min":  ofSeveral("min", "least"),
		"cast": castAs(map[string]string{"INTEGER": "SIGNED", "TEXT": "CHAR"}),
		// length is of bytes there.
		"length": func(a []string) string { return "char_length(" + a[0] + ")" },
		"group_concat": func(a []string) string {
			sep, order, _ := strings.Cut(a[1], " ORDER BY ")
			if order != "" {
				order = " ORDER BY " + order
			}
			return "group_concat(" + a[0] + order + " SEPARATOR " + sep + ")"
		},
		// The functions on JSON give text of a collation of their own, which no other text can be
		// compared with; CAST gives it the connection's. JSON's null is a text too, the word null.
		"json_extract": func(a []string) string {
			v := "json_extract(" + a[0] + ", " + a[1] + ")"
			return "if(CAST(json_type(" + v + ") AS CHAR) = 'NULL', NULL, CAST(json_unquote(" + v + ") AS CHAR))"
		},
		"json_array_length": func(a []string) string {
			return "if(CAST(json_type(" + a[0] + ") AS CHAR) = 'ARRAY', json_length(" + a[0] + "), 0)"
		},
	},
	duplicate: true,
	text:      "utf8mb4_0900_bin",
}

// MariaDB is that of MySQL with a name of its own for how text is compared.
var MariaDB = func() *Dialect {
	d := *MySQL
	d.Name, d.text = "MariaDB", "utf8mb4_nopad_bin"
	return &d
}()

// Text is the collation that tells every letter apart, where one has to be named.
func (d *Dialect) Text() string { return d.text }

// ofSeveral is the function that picks one of several values, which in SQLite has the name of the
// one over many rows.
func ofSeveral(one, several string) func([]string) string {
	return func(a []string) string {
		if len(a) > 1 {
			return several + "(" + strings.Join(a, ", ") + ")"
		}
		return one + "(" + a[0] + ")"
	}
}

// castAs names the types of a CAST as the database does.
func castAs(types map[string]string) func([]string) string {
	return func(a []string) string {
		at := strings.LastIndex(a[0], " AS ")
		if at < 0 {
			return "CAST(" + a[0] + ")"
		}
		t := a[0][at+4:]
		if to, ok := types[strings.ToUpper(t)]; ok {
			t = to
		}
		return "CAST(" + a[0][:at] + " AS " + t + ")"
	}
}

// jsonKey is the key in a path of one step ('$.mac'), and empty for the value itself ('$').
func jsonKey(path string) string {
	key, ok := strings.CutPrefix(strings.Trim(path, "'"), "$.")
	if !ok {
		return ""
	}
	return key
}

// Own begins a statement that is in the database's own SQL already, as those of its migrations are.
const Own = "/* as it is */ "

// SQL is a statement of the store in the words of d.
func (d *Dialect) SQL(query string) string {
	if strings.HasPrefix(query, Own) {
		return query
	}
	r := reader{d: d, s: query}
	return r.until(false)
}

// reader goes through a statement.
type reader struct {
	d *Dialect
	s string
	i int
	// n is how many parameters there were so far.
	n int
	// last is the word before the one being read, and the one before that.
	last, before string
	// table and column are those an INSERT writes to: the first column, which a row that is there
	// already is set to what it has.
	table, column string
}

// until reads to the end, or to the parenthesis that closes the one before it, which it takes.
func (r *reader) until(inside bool) string {
	var b strings.Builder
	for r.i < len(r.s) {
		switch c := r.s[r.i]; {
		case c == '\'' || c == '"':
			b.WriteString(r.quoted(c))
		case c == '?':
			r.i++
			b.WriteString(r.mark())
		case c == '(':
			r.i++
			b.WriteByte('(')
			b.WriteString(r.until(true))
			b.WriteByte(')')
		case c == ')' && inside:
			r.i++
			return b.String()
		case isWord(c):
			b.WriteString(r.word())
		default:
			r.i++
			b.WriteByte(c)
		}
	}
	return b.String()
}

// mark is the next parameter.
func (r *reader) mark() string {
	if !r.d.numbered {
		return "?"
	}
	r.n++
	return "$" + strconv.Itoa(r.n)
}

// quoted is a text or a name in quotes, as it is.
func (r *reader) quoted(q byte) string {
	start := r.i
	for r.i++; r.i < len(r.s); r.i++ {
		if r.s[r.i] != q {
			continue
		}
		// Two of them are one in the text.
		if r.i+1 < len(r.s) && r.s[r.i+1] == q {
			r.i++
			continue
		}
		r.i++
		break
	}
	return r.s[start:r.i]
}

func isWord(c byte) bool {
	return c == '_' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

// take is the next word as it is written, after the space before it.
func (r *reader) take() string {
	r.space()
	start := r.i
	for r.i < len(r.s) && isWord(r.s[r.i]) {
		r.i++
	}
	return r.s[start:r.i]
}

func (r *reader) space() {
	for r.i < len(r.s) && strings.IndexByte(" \t\n", r.s[r.i]) >= 0 {
		r.i++
	}
}

// peek is the next word in small letters, without taking it.
func (r *reader) peek() string {
	at := r.i
	w := r.take()
	r.i = at
	return strings.ToLower(w)
}

// word is a word, or a function and its arguments, or a part of the statement that begins with it.
func (r *reader) word() string {
	w := r.take()
	low := strings.ToLower(w)
	last, before := r.last, r.before
	r.last, r.before = low, last
	call := r.i < len(r.s) && r.s[r.i] == '('
	switch {
	case call && low == "json_each":
		r.i++
		return r.each()
	case call && r.d.calls[low] != nil:
		r.i++
		return r.d.calls[low](r.args())
	case low == "indexed" && r.peek() == "by":
		// Which index to read is SQLite's to be told.
		r.take()
		r.take()
		return ""
	case before == "insert" && last == "into":
		r.table = w
		if rest := r.s[r.i:]; strings.HasPrefix(rest, " (") {
			end := 2
			for end < len(rest) && isWord(rest[end]) {
				end++
			}
			r.column = rest[2:end]
		}
		return w
	}
	if r.d.duplicate {
		if out, ok := r.mysql(w, low, last); ok {
			return out
		}
	}
	if to, ok := r.d.words[low]; ok {
		return to
	}
	return w
}

// mysql is what MySQL writes in another way than the others.
func (r *reader) mysql(w, low, last string) (string, bool) {
	switch low {
	case "not":
		// The collation is of the text before it: name COLLATE x NOT LIKE y.
		if r.peek() == "like" {
			r.last = strings.ToLower(r.take())
			return strings.Replace(r.d.words["like"], "LIKE", "NOT LIKE", 1), true
		}
	case "key":
		switch last {
		case "primary", "foreign", "unique", "duplicate":
			return w, true
		}
	case "on":
		if r.peek() != "conflict" {
			return "", false
		}
		r.take()
		r.space()
		if r.i < len(r.s) && r.s[r.i] == '(' {
			r.i++
			r.until(true)
		}
		r.take() // DO
		if r.peek() == "nothing" {
			r.take()
			// A column set to what it has: IGNORE would also let a wrong value through.
			c := r.table + "." + r.name(r.column)
			return "ON DUPLICATE KEY UPDATE " + c + " = " + c, true
		}
		r.take() // UPDATE
		r.take() // SET
		return "ON DUPLICATE KEY UPDATE", true
	case "excluded":
		if r.i < len(r.s) && r.s[r.i] == '.' {
			r.i++
			return "VALUES(" + r.name(r.take()) + ")", true
		}
	case "nulls":
		// Nulls are the least there as in SQLite, which is where the store wants them when it says
		// so: last going down and first going up.
		r.take()
		return "", true
	}
	return "", false
}

// name is a column's name, in quotes when it is a reserved word.
func (r *reader) name(c string) string {
	if to, ok := r.d.words[strings.ToLower(c)]; ok {
		return to
	}
	return c
}

// args are the arguments of a call up to the parenthesis that closes it, each in d's words.
func (r *reader) args() []string {
	var out []string
	var b strings.Builder
	for r.i < len(r.s) {
		switch c := r.s[r.i]; {
		case c == '\'' || c == '"':
			b.WriteString(r.quoted(c))
		case c == '?':
			r.i++
			b.WriteString(r.mark())
		case c == '(':
			r.i++
			b.WriteByte('(')
			b.WriteString(r.until(true))
			b.WriteByte(')')
		case c == ',':
			r.i++
			out = append(out, strings.TrimSpace(b.String()))
			b.Reset()
		case c == ')':
			r.i++
			return append(out, strings.TrimSpace(b.String()))
		case isWord(c):
			b.WriteString(r.word())
		default:
			r.i++
			b.WriteByte(c)
		}
	}
	return append(out, strings.TrimSpace(b.String()))
}

// each is json_each, the elements of an array as rows with the column value. With a name after it
// the elements are objects, of which json_extract takes a part; without one they are plain values.
func (r *reader) each() string {
	arg := r.args()[0]
	at := r.i
	name := strings.ToLower(r.take())
	switch name {
	case "", "where", "on", "join", "group", "order", "union", "limit":
		r.i, name = at, ""
	}
	if r.d.duplicate {
		if arg != "?" {
			// MySQL refuses a column of a view here, as those are that somebody of some places reads, and takes any
			// expression of it.
			arg = "coalesce(" + arg + ")"
		}
		if name == "" {
			// MariaDB takes a tag in capitals for one in small letters otherwise.
			return "JSON_TABLE(" + arg + ", '$[*]' COLUMNS (value LONGTEXT COLLATE " + r.d.text + " PATH '$')) each_value"
		}
		return "JSON_TABLE(" + arg + ", '$[*]' COLUMNS (value JSON PATH '$')) " + name
	}
	if name == "" {
		name = "each_value"
	}
	// What is no array, as the null of an empty list, has no elements; PostgreSQL would refuse it.
	arg = "(" + arg + ")::jsonb"
	return "jsonb_array_elements_text(CASE WHEN jsonb_typeof(" + arg + ") = 'array' THEN " + arg + " ELSE '[]' END) AS " + name + "(value)"
}
