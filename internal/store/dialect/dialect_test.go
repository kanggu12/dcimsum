package dialect

import "testing"

// Each thing that the databases say in another way, as the store writes it and as each reads it.
func TestSQL(t *testing.T) {
	for _, c := range []struct{ name, sqlite, postgres, mysql string }{
		{"parameters, but not in a text",
			`SELECT a FROM t WHERE a = ? AND b = 'why?' AND c = ?`,
			`SELECT a FROM t WHERE a = $1 AND b = 'why?' AND c = $2`,
			`SELECT a FROM t WHERE a = ? AND b = 'why?' AND c = ?`},
		{"a quote in a text",
			`SELECT 'it''s like ?' , "a ""b"" like" WHERE x = ?`,
			`SELECT 'it''s like ?' , "a ""b"" like" WHERE x = $1`,
			`SELECT 'it''s like ?' , "a ""b"" like" WHERE x = ?`},
		{"either case",
			`SELECT a FROM t WHERE a LIKE ? ESCAPE '\'`,
			`SELECT a FROM t WHERE a ILIKE $1 ESCAPE '\'`,
			`SELECT a FROM t WHERE a COLLATE utf8mb4_general_ci LIKE ? ESCAPE '\'`},
		{"text that is not like",
			`SELECT a FROM t WHERE t.a NOT LIKE 'left-%' AND b NOT IN (?) AND NOT b`,
			`SELECT a FROM t WHERE t.a NOT ILIKE 'left-%' AND b NOT IN ($1) AND NOT b`,
			`SELECT a FROM t WHERE t.a COLLATE utf8mb4_general_ci NOT LIKE 'left-%' AND b NOT IN (?) AND NOT b`},
		{"the largest of a column and of several values",
			`SELECT max(a), max(a, b, 0), min(min(a, b)) FROM t`,
			`SELECT max(a), greatest(a, b, 0), min(least(a, b)) FROM t`,
			`SELECT max(a), greatest(a, b, 0), min(least(a, b)) FROM t`},
		{"functions inside functions",
			`SELECT ifnull(iif(a > ?, 'x, (y', b), '')`,
			`SELECT coalesce(CASE WHEN a > $1 THEN 'x, (y' ELSE b END, '')`,
			`SELECT ifnull(if(a > ?, 'x, (y', b), '')`},
		{"types",
			`SELECT CAST(a AS INTEGER), CAST(b AS TEXT)`,
			`SELECT CAST(a AS BIGINT), CAST(b AS TEXT)`,
			`SELECT CAST(a AS SIGNED), CAST(b AS CHAR)`},
		{"joined texts in an order",
			`SELECT group_concat(name, ', ' ORDER BY id) FROM t`,
			`SELECT string_agg((name)::text, ', ' ORDER BY id) FROM t`,
			`SELECT group_concat(name ORDER BY id SEPARATOR ', ') FROM t`},
		{"a part of a JSON value, and the value itself",
			`SELECT json_extract(v, '$.mac'), json_extract(v, '$')`,
			`SELECT ((v)::jsonb ->> 'mac'), ((v)::jsonb #>> '{}')`,
			`SELECT if(CAST(json_type(json_extract(v, '$.mac')) AS CHAR) = 'NULL', NULL, CAST(json_unquote(json_extract(v, '$.mac')) AS CHAR)), ` +
				`if(CAST(json_type(json_extract(v, '$')) AS CHAR) = 'NULL', NULL, CAST(json_unquote(json_extract(v, '$')) AS CHAR))`},
		{"the elements of a list as values",
			`SELECT a FROM t WHERE a IN (SELECT value FROM json_each(?)) AND b = ?`,
			`SELECT a FROM t WHERE a IN (SELECT value FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(($1)::jsonb) = 'array' THEN ($1)::jsonb ELSE '[]' END) AS each_value(value)) AND b = $2`,
			`SELECT a FROM t WHERE a IN (SELECT value FROM JSON_TABLE(?, '$[*]' COLUMNS (value LONGTEXT COLLATE utf8mb4_0900_bin PATH '$')) each_value) AND b = ?`},
		{"the elements of a list as objects",
			`SELECT n.value FROM facts f, json_each(f.value) n WHERE f.id = ?`,
			`SELECT n.value FROM facts f, jsonb_array_elements_text(CASE WHEN jsonb_typeof((f.value)::jsonb) = 'array' THEN (f.value)::jsonb ELSE '[]' END) AS n(value) WHERE f.id = $1`,
			`SELECT n.value FROM facts f, JSON_TABLE(coalesce(f.value), '$[*]' COLUMNS (value JSON PATH '$')) n WHERE f.id = ?`},
		{"a row that is there already, and is left",
			`INSERT INTO t (a, b) VALUES (?, ?) ON CONFLICT DO NOTHING`,
			`INSERT INTO t (a, b) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
			`INSERT INTO t (a, b) VALUES (?, ?) ON DUPLICATE KEY UPDATE t.a = t.a`},
		{"a row that is there already, and is changed",
			`INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`,
			`INSERT INTO meta (key, value) VALUES ($1, $2) ON CONFLICT (key) DO UPDATE SET value = excluded.value`,
			"INSERT INTO meta (`key`, value) VALUES (?, ?) ON DUPLICATE KEY UPDATE value = VALUES(value)"},
		{"an index to read",
			`SELECT a FROM t INDEXED BY t_a WHERE a = ?`,
			`SELECT a FROM t  WHERE a = $1`,
			`SELECT a FROM t  WHERE a = ?`},
		{"nulls",
			`SELECT a FROM t ORDER BY a DESC NULLS LAST, b`,
			`SELECT a FROM t ORDER BY a DESC NULLS LAST, b`,
			`SELECT a FROM t ORDER BY a DESC , b`},
		{"a name that begins like a function",
			`SELECT max_power, t.length, length(a) FROM t`,
			`SELECT max_power, t.length, length(a) FROM t`,
			`SELECT max_power, t.length, char_length(a) FROM t`},
		{"one in the database's own words",
			Own + `SELECT ifnull(a, ?)`,
			Own + `SELECT ifnull(a, ?)`,
			Own + `SELECT ifnull(a, ?)`},
	} {
		if got := Postgres.SQL(c.sqlite); got != c.postgres {
			t.Errorf("%s, PostgreSQL:\n%s\nwant\n%s", c.name, got, c.postgres)
		}
		if got := MySQL.SQL(c.sqlite); got != c.mysql {
			t.Errorf("%s, MySQL:\n%s\nwant\n%s", c.name, got, c.mysql)
		}
	}
}
