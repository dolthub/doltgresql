// Copyright 2026 Dolthub, Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package _go

import (
	"fmt"
	"strings"
	"testing"

	"github.com/dolthub/go-mysql-server/sql"
)

// TestExtendedTypesOutOfBand tests that values of extended types, such as arrays and composites, are usable once they're
// large enough to be stored out-of-band. https://github.com/dolthub/doltgresql/issues/4198
func TestExtendedTypesOutOfBand(t *testing.T) {
	const size = 1000
	intStrs := make([]string, size)
	for i := range intStrs {
		intStrs[i] = fmt.Sprint(i + 1)
	}
	csv := strings.Join(intStrs, ",")
	arrayText := "{" + csv + "}"
	jsonText := "[" + csv + "]"

	query := func(q string, rows ...sql.Row) ScriptTestAssertion {
		return ScriptTestAssertion{Query: q, Expected: rows}
	}

	RunScripts(t, []ScriptTest{
		{
			Name: "arrays",
			SetUpScript: []string{
				"CREATE TABLE t (id bigint PRIMARY KEY, vals bigint[]);",
				"INSERT INTO t SELECT 1, array_agg(i) FROM generate_series(1,1000) i;",
				"INSERT INTO t VALUES (2, ARRAY[1,2,3]), (3, NULL);",
				"CREATE TABLE dest (id bigint PRIMARY KEY, vals bigint[]);",
				"CREATE TABLE dest_text (id bigint PRIMARY KEY, vals text[]);",
				"CREATE TABLE texts (id bigint PRIMARY KEY, vals text[]);",
				"INSERT INTO texts SELECT 1, array_agg(i::text) FROM generate_series(1,1000) i;",
				"CREATE TABLE nested (id bigint PRIMARY KEY, vals bigint[]);",
				"INSERT INTO nested SELECT 1, ARRAY[vals, vals] FROM t WHERE id = 1;",
				`CREATE FUNCTION plpgsql_len(a bigint[]) RETURNS int AS $$ BEGIN RETURN array_length(a, 1) + a[2]; END; $$ LANGUAGE plpgsql;`,
				`CREATE FUNCTION plpgsql_into() RETURNS bigint AS $$
					DECLARE
						a bigint[];
						x bigint;
						total bigint := 0;
					BEGIN
						SELECT vals INTO a FROM t WHERE id = 1;
						FOREACH x IN ARRAY a LOOP
							total := total + x;
						END LOOP;
						RETURN total;
					END; $$ LANGUAGE plpgsql;`,
				`CREATE FUNCTION sql_len(a bigint[]) RETURNS int AS $$ SELECT array_length(a, 1) $$ LANGUAGE sql;`,
			},
			Assertions: []ScriptTestAssertion{
				query("SELECT vals FROM t WHERE id = 1;", sql.Row{arrayText}),
				query("SELECT vals::text FROM t WHERE id = 1;", sql.Row{arrayText}),
				query("SELECT vals::text[]::text FROM t WHERE id = 1;", sql.Row{arrayText}),
				query("SELECT vals::text FROM texts;", sql.Row{arrayText}),
				query("SELECT row_to_json(t)::text FROM t WHERE id = 1;", sql.Row{`{"id":1,"vals":` + jsonText + `}`}),
				query("SELECT ROW(id, vals)::text FROM t WHERE id = 1;", sql.Row{`(1,"` + arrayText + `")`}),
				query("SELECT array_to_json(vals)::text FROM t WHERE id = 1;", sql.Row{jsonText}),
				query("SELECT to_json(vals)::text FROM t WHERE id = 1;", sql.Row{jsonText}),
				query("SELECT json_agg(vals)::text FROM t WHERE id = 1;", sql.Row{"[" + jsonText + "]"}),
				query("SELECT array_length(vals, 1), cardinality(vals), array_upper(vals, 1) FROM t WHERE id = 1;", sql.Row{1000, 1000, 1000}),
				query("SELECT array_to_string(vals, ',') FROM t WHERE id = 1;", sql.Row{csv}),
				query("SELECT array_position(vals, 900::bigint) FROM t WHERE id = 1;", sql.Row{900}),
				query("SELECT vals[900], (vals[2:3])::text FROM t WHERE id = 1;", sql.Row{900, "{2,3}"}),
				query("SELECT id FROM t WHERE 900 = ANY(vals);", sql.Row{1}),
				query("SELECT id FROM t WHERE 0 < ALL(vals) ORDER BY id;", sql.Row{1}, sql.Row{2}),
				query("SELECT id FROM t WHERE vals @> ARRAY[900]::bigint[];", sql.Row{1}),
				query("SELECT id FROM t WHERE vals && ARRAY[900]::bigint[];", sql.Row{1}),
				query("SELECT a.id, b.id FROM t a JOIN t b ON a.vals = b.vals ORDER BY a.id;", sql.Row{1, 1}, sql.Row{2, 2}),
				query("SELECT id FROM t WHERE vals IS DISTINCT FROM NULL ORDER BY id;", sql.Row{1}, sql.Row{2}),
				query("SELECT id FROM t WHERE (id, vals) = (SELECT id, vals FROM t WHERE id = 1);", sql.Row{1}),
				query("SELECT id FROM t WHERE vals IN (SELECT vals FROM t WHERE id = 1);", sql.Row{1}),
				query("SELECT cardinality(vals || 5::bigint), cardinality(vals || vals) FROM t WHERE id = 1;", sql.Row{1001, 2000}),
				query("SELECT cardinality(COALESCE(vals, ARRAY[1]::bigint[])) FROM t ORDER BY id;", sql.Row{1000}, sql.Row{3}, sql.Row{1}),
				query("SELECT cardinality(ARRAY[vals, vals]) FROM t WHERE id = 1;", sql.Row{2000}),
				query("SELECT cardinality(ARRAY(SELECT vals FROM t WHERE id = 1));", sql.Row{1000}),
				query("SELECT cardinality(array_agg(vals)) FROM t WHERE id = 1;", sql.Row{1000}),
				query("SELECT count(*), sum(u) FROM (SELECT unnest(vals) AS u FROM t WHERE id = 1) s;", sql.Row{1000, Numeric("500500")}),
				query("SELECT count(*), sum(u) FROM t, unnest(t.vals) AS u WHERE id = 1;", sql.Row{1000, Numeric("500500")}),
				query("SELECT id FROM t ORDER BY vals, id;", sql.Row{2}, sql.Row{1}, sql.Row{3}),
				query("SELECT cardinality(vals), count(*) FROM t WHERE id < 3 GROUP BY vals ORDER BY 1;", sql.Row{3, 1}, sql.Row{1000, 1}),
				query("SELECT count(DISTINCT vals) FROM t;", sql.Row{2}),
				query("SELECT cardinality(vals) FROM (SELECT DISTINCT vals FROM t WHERE id < 3) s ORDER BY 1;", sql.Row{3}, sql.Row{1000}),
				query("SELECT cardinality(max(vals)) FROM t;", sql.Row{1000}),
				query("SELECT plpgsql_len(vals), sql_len(vals) FROM t WHERE id = 1;", sql.Row{1002, 1000}),
				query("SELECT plpgsql_into();", sql.Row{500500}),
				query("SELECT array_ndims(vals), cardinality(vals), vals[2][900] FROM nested;", sql.Row{2, 2000, 900}),
				query("INSERT INTO dest SELECT * FROM t;"),
				query("SELECT count(*) FROM dest JOIN t ON dest.vals = t.vals;", sql.Row{2}),
				query("INSERT INTO dest_text SELECT * FROM t;"),
				query("SELECT vals::text FROM dest_text WHERE id = 1;", sql.Row{arrayText}),
				query("UPDATE t SET vals[1] = 7 WHERE id = 1;"),
				query("SELECT vals[1], vals[2], cardinality(vals) FROM t WHERE id = 1;", sql.Row{7, 2, 1000}),
				query("UPDATE t SET vals = array_append(vals, 8::bigint) WHERE id = 1;"),
				query("SELECT vals[1001] FROM t WHERE id = 1;", sql.Row{8}),
				query("ALTER TABLE t ALTER COLUMN vals TYPE text[];"),
				query("SELECT vals[1001] FROM t WHERE id = 1;", sql.Row{"8"}),
			},
		},
		{
			Name: "composites and domains",
			SetUpScript: []string{
				"CREATE TYPE comp AS (n int, s text);",
				"CREATE DOMAIN big_arr AS bigint[];",
				"CREATE TABLE t (id int PRIMARY KEY, c comp, d big_arr, cs comp[]);",
				"INSERT INTO t SELECT 1, ROW(5, repeat('x', 5000))::comp, array_agg(i), array_agg(ROW(i, 'y')::comp) FROM generate_series(1,1000) i;",
			},
			Assertions: []ScriptTestAssertion{
				query("SELECT c::text FROM t;", sql.Row{"(5," + strings.Repeat("x", 5000) + ")"}),
				query("SELECT c FROM t;", sql.Row{"(5," + strings.Repeat("x", 5000) + ")"}),
				query("SELECT (c).n, length((c).s) FROM t;", sql.Row{5, 5000}),
				query("SELECT id FROM t WHERE c = ROW(5, repeat('x', 5000))::comp;", sql.Row{1}),
				query("SELECT length(row_to_json(c)::text) FROM t;", sql.Row{5000 + len(`{"n":5,"s":""}`)}),
				query("SELECT d::text FROM t;", sql.Row{arrayText}),
				query("SELECT cardinality(d), d[900] FROM t;", sql.Row{1000, 900}),
				query("SELECT cardinality(cs), (cs[900]).n FROM t;", sql.Row{1000, 900}),
			},
		},
		{
			Name: "binary wire format",
			SetUpScript: []string{
				"CREATE TABLE t (id bigint PRIMARY KEY, vals bigint[]);",
				"INSERT INTO t SELECT 1, array_agg(i) FROM generate_series(1,1000) i;",
			},
			Assertions: []ScriptTestAssertion{
				{Query: "SELECT vals FROM t WHERE id = $1;", BindVars: []any{int64(1)}, Expected: []sql.Row{{arrayText}}},
			},
		},
		{
			// The same value is stored inline or out-of-band depending on the size of the rest of the row
			Name: "equal values stored both inline and out-of-band",
			SetUpScript: []string{
				"CREATE TABLE t (id int PRIMARY KEY, vals int[], pad int[]);",
				"INSERT INTO t SELECT 1, array_agg(i), NULL FROM generate_series(1,180) i;",
				"INSERT INTO t SELECT 2, array_agg(i), array_agg(i) FROM generate_series(1,180) i;",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "SELECT count(DISTINCT vals) FROM t;",
					Expected: []sql.Row{{1}},
				},
				{
					Query:    "SELECT count(*) FROM t GROUP BY vals;",
					Expected: []sql.Row{{2}},
				},
				query("SELECT count(*) FROM (SELECT DISTINCT vals FROM t) s;", sql.Row{1}),
				query("SELECT count(*) FROM t a JOIN t b ON a.vals = b.vals;", sql.Row{4}),
				query("SELECT cardinality(vals), cardinality(pad) FROM t ORDER BY id;", sql.Row{180, nil}, sql.Row{180, 180}),
			},
		},
		{
			Name: "triggers and indexes",
			SetUpScript: []string{
				"CREATE TABLE t (id int PRIMARY KEY, vals int[], n int);",
				`CREATE FUNCTION trig() RETURNS trigger AS $$ BEGIN NEW.n := cardinality(OLD.vals) + cardinality(NEW.vals); RETURN NEW; END; $$ LANGUAGE plpgsql;`,
				"CREATE TRIGGER tr BEFORE UPDATE ON t FOR EACH ROW EXECUTE FUNCTION trig();",
				"INSERT INTO t SELECT 1, array_agg(i), 0 FROM generate_series(1,1000) i;",
				"CREATE INDEX idx ON t (vals);",
			},
			Assertions: []ScriptTestAssertion{
				query("UPDATE t SET id = 2;"),
				query("SELECT id, n, cardinality(vals) FROM t;", sql.Row{2, 2000, 1000}),
				query("SELECT id FROM t WHERE vals = (SELECT array_agg(i::int) FROM generate_series(1,1000) i);", sql.Row{2}),
				query("SELECT id FROM t WHERE vals > ARRAY[1,2]::int[] ORDER BY vals;", sql.Row{2}),
				query("DELETE FROM t WHERE vals > ARRAY[1,2]::int[];"),
				query("SELECT count(*) FROM t;", sql.Row{0}),
			},
		},
		{
			Name: "dolt_patch",
			SetUpScript: []string{
				"CREATE TABLE t (id bigint PRIMARY KEY, vals bigint[], n int);",
				"SELECT dolt_commit('-Am', 'create table');",
				"INSERT INTO t SELECT 1, array_agg(i), 0 FROM generate_series(1,1000) i;",
				"SELECT dolt_commit('-Am', 'add row');",
				"UPDATE t SET n = 1;",
				"SELECT dolt_commit('-Am', 'update other column');",
				"UPDATE t SET vals[1] = 7;",
			},
			Assertions: []ScriptTestAssertion{
				query("SELECT statement FROM dolt_patch('HEAD~2', 'HEAD~1', 't') WHERE diff_type = 'data';",
					sql.Row{"INSERT INTO \"t\" (\"id\",\"vals\",\"n\") VALUES (1,'" + arrayText + "',0);"}),
				query("SELECT statement FROM dolt_patch('HEAD~1', 'HEAD', 't') WHERE diff_type = 'data';",
					sql.Row{"UPDATE \"t\" SET \"n\"=1 WHERE \"id\"=1;"}),
				query("SELECT statement FROM dolt_patch('HEAD', 'WORKING', 't') WHERE diff_type = 'data';",
					sql.Row{"UPDATE \"t\" SET \"vals\"='{7," + csv[2:] + "}' WHERE \"id\"=1;"}),
			},
		},
		{
			Name: "extension types",
			SetUpScript: []string{
				"CREATE EXTENSION vector;",
				"CREATE TABLE t (id int PRIMARY KEY, v vector(1000));",
				"INSERT INTO t VALUES (1, '" + jsonText + "');",
			},
			Assertions: []ScriptTestAssertion{
				query("SELECT v::text FROM t;", sql.Row{jsonText}),
				query("SELECT v FROM t;", sql.Row{jsonText}),
				query("SELECT vector_dims(v), v <-> v FROM t;", sql.Row{1000, 0.0}),
				query("SELECT id FROM t ORDER BY v <-> v;", sql.Row{1}),
				query("SELECT cardinality(v::real[]) FROM t;", sql.Row{1000}),
			},
		},
	})
}
