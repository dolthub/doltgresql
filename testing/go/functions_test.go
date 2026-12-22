// Copyright 2023 Dolthub, Inc.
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
	"math"
	"strings"
	"testing"

	"github.com/dolthub/go-mysql-server/sql"

	"github.com/dolthub/doltgresql/core/id"
	"github.com/dolthub/doltgresql/server/functions"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

func TestAclDefault(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "acldefault",
			SetUpScript: []string{
				`CREATE ROLE alice;`,
				`CREATE ROLE "Weird Name";`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT acldefault('n', 'alice'::regrole::oid)`,
					Expected: []sql.Row{{"{alice=UC/alice}"}},
				},
				{
					Query:    `SELECT acldefault('r', 'alice'::regrole::oid)`,
					Expected: []sql.Row{{"{alice=arwdDxt/alice}"}},
				},
				{
					Query:    `SELECT acldefault('s', 'alice'::regrole::oid)`,
					Expected: []sql.Row{{"{alice=rwU/alice}"}},
				},
				{
					Query:    `SELECT acldefault('d', 'alice'::regrole::oid)`,
					Expected: []sql.Row{{"{=Tc/alice,alice=CTc/alice}"}},
				},
				{
					Query:    `SELECT acldefault('f', 'alice'::regrole::oid)`,
					Expected: []sql.Row{{"{=X/alice,alice=X/alice}"}},
				},
				{
					Query:    `SELECT acldefault('T', 'alice'::regrole::oid)`,
					Expected: []sql.Row{{"{=U/alice,alice=U/alice}"}},
				},
				{
					Query:    `SELECT acldefault('c', 'alice'::regrole::oid)`,
					Expected: []sql.Row{{"{}"}},
				},
				{
					Query:    `SELECT acldefault('n', '"Weird Name"'::regrole::oid)`,
					Expected: []sql.Row{{`{"\"Weird Name\"=UC/\"Weird Name\""}`}},
				},
				{
					Query:    `SELECT acldefault('n', 999999)`,
					Expected: []sql.Row{{"{999999=UC/999999}"}},
				},
				{
					Query:    `SELECT acldefault('n', 0)`,
					Expected: []sql.Row{{"{=UC/0}"}},
				},
				{
					Query:    `SELECT acldefault('n', NULL)`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:       `SELECT acldefault('x', 'alice'::regrole::oid)`,
					ExpectedErr: "unrecognized objtype abbreviation: x",
				},
				{
					Query:    `SELECT count(*) FROM (SELECT n.tableoid, n.oid, n.nspname, n.nspowner, n.nspacl, acldefault('n', n.nspowner) AS acldefault FROM pg_namespace n) s`,
					Expected: []sql.Row{{4}},
				},
			},
		},
	})
}

func TestAggregateFunctions(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "bool_and",
			SetUpScript: []string{
				`CREATE TABLE t1 (pk INT primary key, v1 BOOLEAN, v2 BOOLEAN);`,
				`INSERT INTO t1 VALUES (1, true, false), (2, true, true), (3, true, true);`,
				`CREATE TABLE t2 (v1 BOOLEAN);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT bool_and(v1), bool_and(v2) FROM t1;`,
					Expected: []sql.Row{{"t", "f"}},
				},
				{
					Query: `SELECT bool_and(v1 and v2) FROM t1;`,
					Expected: []sql.Row{
						{"f"},
					},
				},
				{
					Query: `SELECT bool_and(v1 and v2) FROM t1 where v1 and v2;`,
					Expected: []sql.Row{
						{"t"},
					},
				},
				{
					Query: `SELECT bool_and(v1) FROM t1 where pk > 10;`,
					Expected: []sql.Row{
						{nil},
					},
				},
				{
					Skip:  true, // building a values-derived table's type fails here, postgres is more permissive
					Query: `SELECT bool_and(a) FROM (VALUES(true),(false),(null)) r(a);`,
					Expected: []sql.Row{
						{"f"},
					},
				},
				{
					Query: `SELECT bool_and(a) FROM (VALUES(true),(false),(null::bool)) r(a);`,
					Expected: []sql.Row{
						{"f"},
					},
				},
				{
					Query: `SELECT bool_and(a) FROM (VALUES(null::bool),(true),(null::bool)) r(a);`,
					Expected: []sql.Row{
						{"t"},
					},
				},
				{
					Query: `SELECT bool_and(v1) FROM t2`,
					Expected: []sql.Row{
						{nil},
					},
				},
			},
		},
		{
			Name: "bool_or",
			SetUpScript: []string{
				`CREATE TABLE t1 (pk INT primary key, v1 BOOLEAN, v2 BOOLEAN);`,
				`INSERT INTO t1 VALUES (1, false, false), (2, true, true), (3, true, false);`,
				`CREATE TABLE t2 (v1 BOOLEAN);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT bool_or(v1), bool_or(v2) FROM t1;`,
					Expected: []sql.Row{{"t", "t"}},
				},
				{
					Query:    `SELECT bool_or(v1), bool_or(v2) FROM t1 where pk <> 2;`,
					Expected: []sql.Row{{"t", "f"}},
				},
				{
					Query: `SELECT bool_or(v1 and v2) FROM t1;`,
					Expected: []sql.Row{
						{"t"},
					},
				},
				{
					Query: `SELECT bool_or(v1) FROM t1 where pk > 10;`,
					Expected: []sql.Row{
						{nil},
					},
				},
				{
					Query: `SELECT bool_or(a) FROM (VALUES(true),(false),(null::bool)) r(a);`,
					Expected: []sql.Row{
						{"t"},
					},
				},
				{
					Query: `SELECT bool_or(a) FROM (VALUES(null::bool),(false),(null::bool)) r(a);`,
					Expected: []sql.Row{
						{"f"},
					},
				},
				{
					Query: `SELECT bool_or(v1) FROM t2`,
					Expected: []sql.Row{
						{nil},
					},
				},
			},
		},
		{
			Name: "json_agg",
			SetUpScript: []string{
				`SET TIME ZONE 'UTC'`,
				`CREATE TABLE json_agg_records (id int4, label text)`,
				`INSERT INTO json_agg_records VALUES (1, 'one'), (2, NULL)`,
				`CREATE TABLE json_agg_arrays (id int4 primary key, v int4[])`,
				`INSERT INTO json_agg_arrays VALUES (1, ARRAY[1,NULL,3]), (2, ARRAY[4,5,NULL])`,
				`CREATE TABLE json_agg_stored (id int4 primary key, amount numeric(40,20), payload json)`,
				`INSERT INTO json_agg_stored VALUES (1, 12345678901234567890.12345678901234567890, '{"kind":"stored"}')`,
				`CREATE DOMAIN json_agg_positive_int AS int4 CHECK (VALUE > 0)`,
				`CREATE FUNCTION json_agg_window_step(state int4, value int4) RETURNS int4 LANGUAGE SQL IMMUTABLE AS 'SELECT state + value'`,
				`CREATE AGGREGATE json_agg_window_custom (int4) (SFUNC = json_agg_window_step, STYPE = int4, INITCOND = '0')`,
				`CREATE SCHEMA json_agg_collision`,
				`CREATE FUNCTION json_agg_collision.json_agg(value int4) RETURNS int4 LANGUAGE SQL IMMUTABLE AS 'SELECT value'`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT json_agg(v) FROM (VALUES (1::int4),(2),(NULL)) AS t(v);`,
					Expected: []sql.Row{{`[1, 2, null]`}},
				},
				{
					Query:    `SELECT json_agg(v) FROM (VALUES ('quote"slash\line'::text),(E'line\nnext')) AS t(v);`,
					Expected: []sql.Row{{`["quote\"slash\\line", "line\nnext"]`}},
				},
				{
					Query:    `SELECT json_agg(v) FROM (VALUES (true),(false),(NULL::bool)) AS t(v);`,
					Expected: []sql.Row{{`[true, false, null]`}},
				},
				{
					Query:    `SELECT json_agg(v) FROM (VALUES (1.2300::numeric),('-4.5'::numeric),('NaN'::numeric)) AS t(v);`,
					Expected: []sql.Row{{`[1.2300, -4.5, "NaN"]`}},
				},
				{
					Query:    `SELECT json_agg(v) FROM (VALUES ('Infinity'::float8),('-Infinity'::float8),('NaN'::float8),(1.5::float8)) AS t(v);`,
					Expected: []sql.Row{{`["Infinity", "-Infinity", "NaN", 1.5]`}},
				},
				{
					Query:    `SELECT json_agg(v) FROM (VALUES ('2024-02-29'::date),('0001-01-01 BC'::date)) AS t(v);`,
					Expected: []sql.Row{{`["2024-02-29", "0001-01-01 BC"]`}},
				},
				{
					Query:    `SELECT json_agg(v) FROM (VALUES ('2024-02-29 12:34:56.123456'::timestamp),('2024-03-01 00:00:00'::timestamp)) AS t(v);`,
					Expected: []sql.Row{{`["2024-02-29T12:34:56.123456", "2024-03-01T00:00:00"]`}},
				},
				{
					Query:    `SELECT json_agg(v) FROM (VALUES ('550e8400-e29b-41d4-a716-446655440000'::uuid),('00000000-0000-0000-0000-000000000000'::uuid)) AS t(v);`,
					Expected: []sql.Row{{`["550e8400-e29b-41d4-a716-446655440000", "00000000-0000-0000-0000-000000000000"]`}},
				},
				{
					Query:    `SELECT json_agg(v) FROM (VALUES ('{"b": 2, "a": 1}'::json),('null'::json)) AS t(v);`,
					Expected: []sql.Row{{`[{"b": 2, "a": 1}, null]`}},
				},
				{
					Query:    `SELECT json_agg(v) FROM (VALUES ('{"b": 2, "a": 1}'::jsonb),('[1, null]'::jsonb)) AS t(v);`,
					Expected: []sql.Row{{`[{"a": 1, "b": 2}, [1, null]]`}},
				},
				{
					Query:    `SELECT json_agg(v) FROM (VALUES ('1'::json),('"two"'::json),('true'::json),('null'::json),('{"k":3}'::json),('[4]'::json)) AS t(v);`,
					Expected: []sql.Row{{`[1, "two", true, null, {"k":3}, [4]]`}},
				},
				{
					Query:    `SELECT json_agg(v) FROM json_agg_arrays;`,
					Expected: []sql.Row{{"[[1,null,3], \n [4,5,null]]"}},
				},
				{
					Query:    `SELECT json_agg(amount) FROM json_agg_stored;`,
					Expected: []sql.Row{{`[12345678901234567890.12345678901234567890]`}},
				},
				{
					Query:    `SELECT json_agg(r) FROM (SELECT * FROM json_agg_stored ORDER BY id) r;`,
					Expected: []sql.Row{{`[{"id":1,"amount":12345678901234567890.12345678901234567890,"payload":{"kind":"stored"}}]`}},
				},
				{
					Query:    `SELECT json_agg(NULL::text);`,
					Expected: []sql.Row{{`[null]`}},
				},
				{
					Query:    `SELECT json_agg(v) FROM (SELECT 1::int AS v WHERE false) AS t;`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT pg_typeof(json_agg(1));`,
					Expected: []sql.Row{{"json"}},
				},
				{
					Query:    `SELECT json_agg(r) FROM (SELECT * FROM json_agg_records ORDER BY id) r;`,
					Expected: []sql.Row{{`[{"id":1,"label":"one"}, ` + "\n " + `{"id":2,"label":null}]`}},
				},
				{
					Query: `SELECT g, json_agg(v) FROM (VALUES ('a',1),('a',2),('b',3),('b',NULL)) AS t(g,v) GROUP BY g ORDER BY g;`,
					Expected: []sql.Row{
						{"a", `[1, 2]`},
						{"b", `[3, null]`},
					},
				},
				{
					Query: `SELECT json_agg(v) OVER (ORDER BY id ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW) FROM (VALUES (1,10),(2,NULL),(3,30)) AS t(id,v) ORDER BY id;`,
					Expected: []sql.Row{
						{`[10]`},
						{`[10, null]`},
						{`[10, null, 30]`},
					},
				},
				{
					Query: `SELECT json_agg(v) OVER (ORDER BY id ROWS BETWEEN 1 PRECEDING AND 1 PRECEDING) FROM (VALUES (1,10),(2,20)) AS t(id,v) ORDER BY id;`,
					Expected: []sql.Row{
						{nil},
						{`[10]`},
					},
				},
				{
					Query:    `SELECT json_agg(v) FROM (VALUES ('\x00ff'::bytea),(NULL::bytea)) AS t(v);`,
					Expected: []sql.Row{{`["\\x00ff", null]`}},
				},
				{
					Query:    `SELECT json_agg(v) FROM (VALUES (1::json_agg_positive_int),(2::json_agg_positive_int)) AS t(v);`,
					Expected: []sql.Row{{`[1, 2]`}},
				},
				{
					Query:    `SELECT json_agg(DISTINCT v) FROM (VALUES (1),(1),(NULL),(NULL)) AS t(v);`,
					Expected: []sql.Row{{`[1, null]`}},
				},
				{
					Query:           `SELECT json_agg(DISTINCT v) OVER (PARTITION BY p ORDER BY id ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW) FROM (VALUES ('a',1,1),('a',2,2),('a',3,2),('b',1,NULL),('b',2,2),('b',3,2)) AS t(p,id,v);`,
					ExpectedErr:     `DISTINCT is not implemented for window functions`,
					ExpectedErrCode: "0A000",
				},
				{
					Query:           `SELECT json_agg(DISTINCT v) OVER (ORDER BY id ROWS BETWEEN 1 PRECEDING AND 1 PRECEDING) FROM (VALUES (1,1),(2,NULL)) AS t(id,v);`,
					ExpectedErr:     `DISTINCT is not implemented for window functions`,
					ExpectedErrCode: "0A000",
				},
				{
					Query:           `SELECT sum(DISTINCT v) OVER () FROM (VALUES (1),(1),(NULL)) AS t(v);`,
					ExpectedErr:     `DISTINCT is not implemented for window functions`,
					ExpectedErrCode: "0A000",
				},
				{
					Query:           `SELECT abs(DISTINCT v) OVER () FROM (VALUES (-1)) AS t(v);`,
					ExpectedErr:     `DISTINCT specified, but abs is not an aggregate function`,
					ExpectedErrCode: "42809",
				},
				{
					Query:           `SELECT json_agg_window_custom(DISTINCT v) OVER () FROM (VALUES (1),(1)) AS t(v);`,
					ExpectedErr:     `DISTINCT is not implemented for window functions`,
					ExpectedErrCode: "0A000",
				},
				{
					Query:           `SELECT json_agg_collision.json_agg(DISTINCT v) OVER () FROM (VALUES (1)) AS t(v);`,
					ExpectedErr:     `DISTINCT specified, but json_agg_collision.json_agg is not an aggregate function`,
					ExpectedErrCode: "42809",
				},
			},
		},
		{
			Name: "array_agg",
			SetUpScript: []string{
				`CREATE TABLE t1 (pk INT primary key, t timestamp, v varchar, f float[]);`,
				`INSERT INTO t1 VALUES 
                   (1, '2023-01-01 00:00:00', 'a', '{1.0, 2.0}'),
                   (2, '2023-01-02 00:00:00', 'b', '{3.0, 4.0}'),
                   (3, '2023-01-03 00:00:00', 'c', '{5.0, 6.0}');`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT array_agg(pk) FROM t1;`,
					Expected: []sql.Row{
						{"{1,2,3}"},
					},
				},
				{
					Query: `SELECT array_agg(t) FROM t1;`,
					Expected: []sql.Row{
						{`{"2023-01-01 00:00:00","2023-01-02 00:00:00","2023-01-03 00:00:00"}`},
					},
				},
				{
					Query: `SELECT array_agg(v) FROM t1;`,
					Expected: []sql.Row{
						{"{a,b,c}"},
					},
				},
				{
					Skip:  true, // Higher-level arrays don't work because they panic during output
					Query: `SELECT array_agg(f) FROM t1;`,
					Expected: []sql.Row{
						{"{{1.0,2.0},{3.0,4.0},{5.0,6.0}}"},
					},
				},
			},
		},
		{
			Name: "array_agg with order by",
			SetUpScript: []string{
				`CREATE TABLE test_data (
					id INT PRIMARY KEY, 
					name VARCHAR(50), 
					age INT, 
					score FLOAT, 
					created_at TIMESTAMP, 
					category CHAR(1),
					nullable_field VARCHAR(20)
				);`,
				`INSERT INTO test_data VALUES 
					(1, 'Alice', 25, 95.5, '2023-01-03 10:00:00', 'A', 'value1'),
					(2, 'Bob', 30, 87.2, '2023-01-01 09:30:00', 'B', NULL),
					(3, 'Charlie', 22, 92.8, '2023-01-02 11:15:00', 'A', 'value2'),
					(4, 'Diana', 28, 88.9, '2023-01-04 08:45:00', 'C', NULL),
					(5, 'Eve', 35, 94.1, '2023-01-05 14:20:00', 'B', 'value3'),
					(6, 'Frank', 26, 89.3, '2023-01-06 16:30:00', 'A', 'value4');`,
			},
			Assertions: []ScriptTestAssertion{
				// Basic ORDER BY ASC
				{
					Query: `SELECT array_agg(name ORDER BY age ASC) FROM test_data;`,
					Expected: []sql.Row{
						{"{Charlie,Alice,Frank,Diana,Bob,Eve}"},
					},
				},
				// Basic ORDER BY DESC
				{
					Query: `SELECT array_agg(name ORDER BY age DESC) FROM test_data;`,
					Expected: []sql.Row{
						{"{Eve,Bob,Diana,Frank,Alice,Charlie}"},
					},
				},
				// ORDER BY with integers
				{
					Query: `SELECT array_agg(id ORDER BY age) FROM test_data;`,
					Expected: []sql.Row{
						{"{3,1,6,4,2,5}"},
					},
				},
				// ORDER BY with floats
				{
					Query: `SELECT array_agg(name ORDER BY score DESC) FROM test_data;`,
					Expected: []sql.Row{
						{"{Alice,Eve,Charlie,Frank,Diana,Bob}"},
					},
				},
				// ORDER BY with timestamps
				{
					Query: `SELECT array_agg(name ORDER BY created_at ASC) FROM test_data;`,
					Expected: []sql.Row{
						{"{Bob,Charlie,Alice,Diana,Eve,Frank}"},
					},
				},
				// ORDER BY with VARCHAR/CHAR
				{
					Query: `SELECT array_agg(age ORDER BY name) FROM test_data;`,
					Expected: []sql.Row{
						{"{25,30,22,28,35,26}"},
					},
				},
				// Multiple columns in ORDER BY
				{
					Query: `SELECT array_agg(name ORDER BY category ASC, age DESC) FROM test_data;`,
					Expected: []sql.Row{
						{"{Frank,Alice,Charlie,Eve,Bob,Diana}"},
					},
				},
				// ORDER BY with mixed ASC/DESC
				{
					Query: `SELECT array_agg(id ORDER BY category ASC, score DESC) FROM test_data;`,
					Expected: []sql.Row{
						{"{1,3,6,5,2,4}"},
					},
				},
				// ORDER BY with expression
				{
					Query: `SELECT array_agg(name ORDER BY age * 2) FROM test_data;`,
					Expected: []sql.Row{
						{"{Charlie,Alice,Frank,Diana,Bob,Eve}"},
					},
				},
				// ORDER BY with string concatenation
				{
					Query: `SELECT array_agg(age ORDER BY category || name) FROM test_data;`,
					Expected: []sql.Row{
						{"{25,22,26,30,35,28}"},
					},
				},
				// ORDER BY with CASE expression
				{
					Query: `SELECT array_agg(name ORDER BY CASE WHEN age > 27 THEN 1 ELSE 0 END, age) FROM test_data;`,
					Expected: []sql.Row{
						{"{Charlie,Alice,Frank,Diana,Bob,Eve}"},
					},
				},
				// ORDER BY with NULL values (NULLS FIRST behavior)
				{
					Query: `SELECT array_agg(name ORDER BY nullable_field) FROM test_data;`,
					Expected: []sql.Row{
						{"{Alice,Charlie,Eve,Frank,Bob,Diana}"},
					},
				},
				// ORDER BY with GROUP BY
				{
					Query: `SELECT category, array_agg(name ORDER BY age) FROM test_data GROUP BY category ORDER BY category;`,
					Expected: []sql.Row{
						{"A", "{Charlie,Alice,Frank}"},
						{"B", "{Bob,Eve}"},
						{"C", "{Diana}"},
					},
				},
				// ORDER BY with subquery correlation
				{
					Query: `SELECT category, array_agg(name ORDER BY (SELECT COUNT(*) FROM test_data t2 WHERE t2.category = test_data.category AND t2.age < test_data.age)) FROM test_data GROUP BY category ORDER BY category;`,
					Expected: []sql.Row{
						{"A", "{Charlie,Alice,Frank}"},
						{"B", "{Bob,Eve}"},
						{"C", "{Diana}"},
					},
				},
				// ORDER BY with COALESCE for NULL handling
				{
					Query: `SELECT array_agg(name ORDER BY COALESCE(nullable_field, 'zzz')) FROM test_data;`,
					Expected: []sql.Row{
						{"{Alice,Charlie,Eve,Frank,Bob,Diana}"},
					},
				},
				// Complex ORDER BY with multiple expressions
				{
					Query: `SELECT array_agg(name ORDER BY LENGTH(name) DESC, name ASC) FROM test_data;`,
					Expected: []sql.Row{
						{"{Charlie,Alice,Diana,Frank,Bob,Eve}"},
					},
				},
				// ORDER BY with aggregated values in grouped context
				{
					Query: `SELECT category, array_agg(name ORDER BY score - (SELECT AVG(score) FROM test_data t2 WHERE t2.category = test_data.category)) FROM test_data GROUP BY category ORDER BY category;`,
					Expected: []sql.Row{
						{"A", "{Frank,Charlie,Alice}"},
						{"B", "{Bob,Eve}"},
						{"C", "{Diana}"},
					},
				},
				// ORDER BY with date functions
				{
					Query: `SELECT array_agg(name ORDER BY EXTRACT(hour FROM created_at)) FROM test_data;`,
					Expected: []sql.Row{
						{"{Diana,Bob,Alice,Charlie,Eve,Frank}"},
					},
				},
				// Empty result set
				{
					Query: `SELECT array_agg(name ORDER BY age) FROM test_data WHERE age > 100;`,
					Expected: []sql.Row{
						{nil},
					},
				},
				// ORDER BY with boolean expression
				{
					Query: `SELECT array_agg(name ORDER BY age > 27, age) FROM test_data;`,
					Expected: []sql.Row{
						{"{Charlie,Alice,Frank,Diana,Bob,Eve}"},
					},
				},
			},
		},
		{
			Name: "array agg with case statement",
			SetUpScript: []string{
				"CREATE TABLE t1 (pk INT primary key, v1 INT, v2 INT);",
				"INSERT INTO t1 VALUES (1, 10, 20), (2, 30, 40), (3, 50, 60);",
				"CREATE TABLE t2 (pk INT primary key, v1 INT, v2 TEXT);",
				"INSERT INTO t2 VALUES (1, 10, 'a'), (2, 20, 'b'), (3, 30, 'c');",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT array_agg(CASE WHEN v1 > 20 THEN v1 ELSE NULL END) FROM t1;`,
					Expected: []sql.Row{
						{"{NULL,30,50}"},
					},
				},
				{
					Query: `SELECT array_agg(CASE WHEN v1 >= 20 THEN v2 ELSE NULL END) FROM t2;`,
					Expected: []sql.Row{
						{"{NULL,b,c}"},
					},
				},
				{
					Query: `SELECT array_agg(CASE WHEN v1 > 20 THEN v1::text ELSE v2 END) FROM t2;`,
					Expected: []sql.Row{
						{"{a,b,30}"},
					},
				},
				{
					// Panic on type mixing, the logic for mixed types is hard-coded in GMS plan builder, needs
					// to be configurable. Postgres rejects this plan because of the type differences
					Skip:  true,
					Query: `SELECT array_agg(CASE WHEN v1 > 20 THEN v1 ELSE v2 END) FROM t2;`,
					Expected: []sql.Row{
						{"{a,b,30}"},
					},
				},
			},
		},
		{
			Name: "array_agg with DISTINCT",
			SetUpScript: []string{
				`CREATE TABLE test_items (
					id INT PRIMARY KEY,
					category TEXT NOT NULL,
					name TEXT NOT NULL
				);`,
				`INSERT INTO test_items (id, category, name) VALUES
					(1, 'A', 'foo'),
					(2, 'A', 'bar'),
					(3, 'B', 'baz'),
					(4, 'A', 'foo');`,
			},
			Assertions: []ScriptTestAssertion{
				{
					// Order is non-deterministic without ORDER BY; value reflects insertion-order of first occurrences
					Query: `SELECT array_agg(DISTINCT name) FROM test_items;`,
					Expected: []sql.Row{
						{"{foo,bar,baz}"},
					},
				},
				{
					// https://github.com/dolthub/doltgresql/issues/2334
					Query: `SELECT array_agg(DISTINCT name ORDER BY name ASC) FROM test_items;`,
					Expected: []sql.Row{
						{"{bar,baz,foo}"},
					},
				},
				{
					Query: `SELECT array_agg(DISTINCT name ORDER BY name DESC) FROM test_items;`,
					Expected: []sql.Row{
						{"{foo,baz,bar}"},
					},
				},
				{
					Query: `SELECT category, array_agg(DISTINCT name ORDER BY name ASC) FROM test_items GROUP BY category ORDER BY category;`,
					Expected: []sql.Row{
						{"A", "{bar,foo}"},
						{"B", "{baz}"},
					},
				},
				{
					Query: `SELECT array_agg(DISTINCT category ORDER BY category) FROM test_items;`,
					Expected: []sql.Row{
						{"{A,B}"},
					},
				},
			},
		},
		{
			Name: "array_agg with DISTINCT and composite types",
			SetUpScript: []string{
				`CREATE TYPE point_t AS (x INT, y INT);`,
				`CREATE TABLE points (id INT PRIMARY KEY, p point_t);`,
				`INSERT INTO points VALUES
					(1, ROW(1, 2)),
					(2, ROW(3, 4)),
					(3, ROW(1, 2)),
					(4, ROW(5, 6));`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT array_agg(DISTINCT p ORDER BY p) FROM points;`,
					Expected: []sql.Row{
						{`{"(1,2)","(3,4)","(5,6)"}`},
					},
				},
			},
		},
		{
			Name: "array_agg with DISTINCT handles NULL values",
			SetUpScript: []string{
				"CREATE TABLE t (v text);",
				"INSERT INTO t VALUES (NULL), (NULL), ('x');",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: "SELECT array_agg(DISTINCT v ORDER BY v NULLS FIRST)::text FROM t;",
					Expected: []sql.Row{
						{"{NULL,x}"},
					},
				},
				{
					Query: "SELECT array_agg(DISTINCT v)::text FROM (VALUES (NULL::text), (NULL::text)) AS vals(v);",
					Expected: []sql.Row{
						{"{NULL}"},
					},
				},
			},
		},
		{
			Name: "array_agg DISTINCT dedups semantically equal numerics",
			Assertions: []ScriptTestAssertion{
				{
					Query: "SELECT array_agg(DISTINCT v ORDER BY v)::text FROM (VALUES (1.0::numeric), (1.00::numeric)) AS vals(v);",
					Expected: []sql.Row{
						{"{1.0}"},
					},
				},
				{
					Query: `
				SELECT array_agg(DISTINCT v ORDER BY v)::text
				FROM (
					VALUES
						(1::numeric),
						(1.000000::numeric)
				) AS vals(v);
			`,
					Expected: []sql.Row{
						{"{1}"},
					},
				},
			},
		},
		{
			Name: "numeric SUM over COALESCE",
			SetUpScript: []string{
				`CREATE TABLE numeric_sum_values (grp INT, amount NUMERIC(10,2));`,
				`INSERT INTO numeric_sum_values VALUES
					(1, 12.50),
					(1, NULL),
					(2, NULL),
					(3, 99999999.99),
					(3, 0.01);`,
				`CREATE TABLE numeric_sum_groups (id INT PRIMARY KEY);`,
				`INSERT INTO numeric_sum_groups VALUES (1), (2);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT count(*), sum(coalesce(amount, 0)), pg_typeof(sum(coalesce(amount, 0))) FROM numeric_sum_values;`,
					Expected: []sql.Row{{int64(5), Numeric("100000012.50"), "numeric"}},
				},
				{
					Query: `SELECT grp, sum(coalesce(amount, 0)), pg_typeof(sum(coalesce(amount, 0))) FROM numeric_sum_values GROUP BY grp ORDER BY grp;`,
					Expected: []sql.Row{
						{1, Numeric("12.50"), "numeric"},
						{2, Numeric("0"), "numeric"},
						{3, Numeric("100000000.00"), "numeric"},
					},
				},
				{
					Query: `SELECT grp, amount,
						sum(coalesce(amount, 0)) OVER (PARTITION BY grp ORDER BY amount),
						pg_typeof(sum(coalesce(amount, 0)) OVER (PARTITION BY grp ORDER BY amount))
					FROM numeric_sum_values ORDER BY grp, amount;`,
					Expected: []sql.Row{
						{1, Numeric("12.50"), Numeric("12.50"), "numeric"},
						{1, nil, Numeric("12.50"), "numeric"},
						{2, nil, Numeric("0"), "numeric"},
						{3, Numeric("0.01"), Numeric("0.01"), "numeric"},
						{3, Numeric("99999999.99"), Numeric("100000000.00"), "numeric"},
					},
				},
				{
					Query: `SELECT grp,
						sum(coalesce(amount, 0)) FILTER (WHERE amount IS NOT NULL),
						pg_typeof(sum(coalesce(amount, 0)) FILTER (WHERE amount IS NOT NULL))
					FROM numeric_sum_values GROUP BY grp ORDER BY grp;`,
					Expected: []sql.Row{
						{1, Numeric("12.50"), "numeric"},
						{2, nil, "numeric"},
						{3, Numeric("100000000.00"), "numeric"},
					},
				},
				{
					Query: `SELECT grp, amount,
						sum(coalesce(amount, 0)) FILTER (WHERE amount > 1) OVER (PARTITION BY grp ORDER BY amount),
						pg_typeof(sum(coalesce(amount, 0)) FILTER (WHERE amount > 1) OVER (PARTITION BY grp ORDER BY amount))
					FROM numeric_sum_values ORDER BY grp, amount;`,
					Expected: []sql.Row{
						{1, Numeric("12.50"), Numeric("12.50"), "numeric"},
						{1, nil, Numeric("12.50"), "numeric"},
						{2, nil, nil, "numeric"},
						{3, Numeric("0.01"), nil, "numeric"},
						{3, Numeric("99999999.99"), Numeric("99999999.99"), "numeric"},
					},
				},
				{
					Query: `SELECT id,
						(SELECT sum(coalesce(amount, 0)) FROM numeric_sum_values WHERE grp = numeric_sum_groups.id),
						pg_typeof((SELECT sum(coalesce(amount, 0)) FROM numeric_sum_values WHERE grp = numeric_sum_groups.id))
					FROM numeric_sum_groups ORDER BY id;`,
					Expected: []sql.Row{
						{1, Numeric("12.50"), "numeric"},
						{2, Numeric("0"), "numeric"},
					},
				},
			},
		},
		{
			Name: "var_pop/var_samp/stddev_pop/stddev_samp with infinite and NaN float8 input",
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT sum(x::float8), avg(x::float8), var_pop(x::float8)::text FROM (VALUES ('infinity'), ('1')) v(x);`,
					Expected: []sql.Row{
						{math.Inf(1), math.Inf(1), "NaN"},
					},
				},
				{
					Query: `SELECT sum(x::float8), avg(x::float8), var_pop(x::float8)::text FROM (VALUES ('1'), ('infinity')) v(x);`,
					Expected: []sql.Row{
						{math.Inf(1), math.Inf(1), "NaN"},
					},
				},
				{
					Query: `SELECT var_pop(x::float8)::text FROM (VALUES ('infinity'), ('infinity')) v(x);`,
					Expected: []sql.Row{
						{"NaN"},
					},
				},
				{
					Query: `SELECT var_pop(x::float8)::text, var_samp(x::float8)::text, stddev_pop(x::float8)::text, stddev_samp(x::float8)::text FROM (VALUES ('infinity')) v(x);`,
					Expected: []sql.Row{
						{"NaN", nil, "NaN", nil},
					},
				},
				{
					Query: `SELECT var_pop(x::float8)::text, var_samp(x::float8)::text, stddev_pop(x::float8)::text, stddev_samp(x::float8)::text FROM (VALUES ('nan')) v(x);`,
					Expected: []sql.Row{
						{"NaN", nil, "NaN", nil},
					},
				},
				{
					Query: `SELECT var_pop(x::float8), var_samp(x::float8), stddev_pop(x::float8), stddev_samp(x::float8) FROM (VALUES (1::float8), (2::float8), (3::float8), (4::float8)) v(x);`,
					Expected: []sql.Row{
						{1.25, 1.6666666666666667, 1.118033988749895, 1.2909944487358056},
					},
				},
			},
		},
		{
			Name: "aggregate FILTER (WHERE ...)",
			SetUpScript: []string{
				"CREATE TABLE posts (id INT PRIMARY KEY, grp TEXT, status TEXT, n INT);",
				`INSERT INTO posts VALUES
					(1, 'a', 'published', 1),
					(2, 'a', 'draft', 2),
					(3, 'a', 'published', NULL),
					(4, 'b', 'published', 4),
					(5, 'b', 'draft', 5);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:            "SELECT COUNT(*), COUNT(*) FILTER (WHERE status = 'published') FROM posts;",
					Expected:         []sql.Row{{5, 3}},
					ExpectedColNames: []string{"count", "count"},
				},
				{
					Query:    "SELECT COUNT(n) FILTER (WHERE status = 'published') FROM posts;",
					Expected: []sql.Row{{2}},
				},
				{
					Query:    "SELECT COUNT(DISTINCT grp) FILTER (WHERE status = 'draft') FROM posts;",
					Expected: []sql.Row{{2}},
				},
				{
					Query:    "SELECT MIN(n) FILTER (WHERE status = 'draft'), MAX(n) FILTER (WHERE status = 'published') FROM posts;",
					Expected: []sql.Row{{2, 4}},
				},
				{
					Query: "SELECT grp, COUNT(*) FILTER (WHERE status = 'published'), COUNT(*) FROM posts GROUP BY grp ORDER BY grp;",
					Expected: []sql.Row{
						{"a", 2, 3},
						{"b", 1, 2},
					},
				},
				{
					Query:    "SELECT COUNT(*) FILTER (WHERE status = 'archived'), MAX(n) FILTER (WHERE status = 'archived') FROM posts;",
					Expected: []sql.Row{{0, nil}},
				},
				{
					Query:    "SELECT string_agg(status, ',') FILTER (WHERE id = 4) FROM posts;",
					Expected: []sql.Row{{"published"}},
				},
				{
					Query:    "SELECT array_agg(n ORDER BY id) FILTER (WHERE status = 'draft') FROM posts;",
					Expected: []sql.Row{{"{2,5}"}},
				},
			},
		},
		{
			Name: "aggregate FILTER keeps the aggregate's NULL handling",
			SetUpScript: []string{
				"CREATE TABLE filtered (id INT PRIMARY KEY, g TEXT, x INT, s TEXT, b BOOL);",
				"INSERT INTO filtered VALUES (1, 'a', 1, 'p', true), (2, 'a', NULL, 'q', false), (3, 'b', 3, NULL, true), (4, 'b', 4, 'r', NULL), (5, 'a', 5, 'p', true);",
				"CREATE FUNCTION count_all_step(int8, int4) RETURNS int8 LANGUAGE SQL AS 'SELECT $1 + 1';",
				"CREATE AGGREGATE count_all(int4) (SFUNC = count_all_step, STYPE = int8, INITCOND = '0');",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:            "SELECT array_agg(x ORDER BY id) FILTER (WHERE id > 1) FROM filtered;",
					Expected:         []sql.Row{{"{NULL,3,4,5}"}},
					ExpectedColNames: []string{"array_agg"},
				},
				{
					Query:    "SELECT json_agg(x) FILTER (WHERE id > 3) FROM filtered;",
					Expected: []sql.Row{{"[4, 5]"}},
				},
				{
					Query: "SELECT g, array_agg(x ORDER BY id) FILTER (WHERE b) FROM filtered GROUP BY g ORDER BY g;",
					Expected: []sql.Row{
						{"a", "{1,5}"},
						{"b", "{3}"},
					},
				},
				{
					// The step function is not strict, so this aggregate counts NULL inputs too
					Query:    "SELECT count_all(x) FILTER (WHERE id > 1), count_all(x) FROM filtered;",
					Expected: []sql.Row{{4, 5}},
				},
				{
					Query:    "SELECT xmlagg(xmlelement(name e, x)) FILTER (WHERE id > 3) FROM filtered;",
					Expected: []sql.Row{{"<e>4</e><e>5</e>"}},
				},
				{
					Query:    "SELECT bool_and(b) FILTER (WHERE id < 3), bool_or(b) FILTER (WHERE id > 3), stddev(x) FILTER (WHERE id > 2) FROM filtered;",
					Expected: []sql.Row{{"f", "t", Numeric("1.00000000000000000000")}},
				},
				{
					Query:    "SELECT string_agg(s, ',' ORDER BY s) FILTER (WHERE id > 1) FROM filtered;",
					Expected: []sql.Row{{"p,q,r"}},
				},
				{
					// The filter is applied before the aggregate's argument is evaluated
					Query:    "SELECT sum(10 / x) FILTER (WHERE x <> 0 AND x IS NOT NULL) FROM filtered;",
					Expected: []sql.Row{{17}},
				},
				{
					Query:    "SELECT count(DISTINCT g) FILTER (WHERE x > 2), min(x) FILTER (WHERE id > 1), max(x) FILTER (WHERE id < 5) FROM filtered;",
					Expected: []sql.Row{{2, 3, 4}},
				},
				{
					Query:    "SELECT count(*) FILTER (WHERE false), max(x) FILTER (WHERE false), sum(x) FILTER (WHERE NULL) FROM filtered;",
					Expected: []sql.Row{{0, nil, nil}},
				},
				{
					Query:    "SELECT g FROM filtered GROUP BY g HAVING count(*) FILTER (WHERE b) > 1;",
					Expected: []sql.Row{{"a"}},
				},
				{
					Query:    "SELECT g, count(*) FILTER (WHERE b) FROM filtered GROUP BY g ORDER BY count(*) FILTER (WHERE b), g;",
					Expected: []sql.Row{{"b", 1}, {"a", 2}},
				},
				{
					Query: "SELECT f.id, (SELECT count(*) FILTER (WHERE f2.x > f.id) FROM filtered f2) FROM filtered f ORDER BY f.id;",
					Expected: []sql.Row{
						{1, 3},
						{2, 3},
						{3, 2},
						{4, 1},
						{5, 0},
					},
				},
				{
					Query:    "SELECT count(*) FILTER (WHERE x IN (SELECT max(x) FROM filtered)) FROM filtered;",
					Expected: []sql.Row{{1}},
				},
				{
					Query: "SELECT id, sum(x) FILTER (WHERE x > 2) OVER (ORDER BY id), count(*) FILTER (WHERE b) OVER (ORDER BY id) FROM filtered ORDER BY id;",
					Expected: []sql.Row{
						{1, nil, 1},
						{2, nil, 1},
						{3, 3, 2},
						{4, 7, 2},
						{5, 12, 3},
					},
				},
				{
					Query: "SELECT id, sum(x) FILTER (WHERE b) OVER (PARTITION BY g ORDER BY id ROWS BETWEEN 1 PRECEDING AND CURRENT ROW) FROM filtered ORDER BY id;",
					Expected: []sql.Row{
						{1, 1},
						{2, 1},
						{3, 3},
						{4, 3},
						{5, 5},
					},
				},
				{
					Query:       "SELECT abs(x) FILTER (WHERE id > 1) FROM filtered;",
					ExpectedErr: "FILTER specified, but abs is not an aggregate function",
				},
				{
					Query:       "SELECT row_number() FILTER (WHERE id > 1) OVER () FROM filtered;",
					ExpectedErr: "FILTER is not implemented for non-aggregate window functions",
				},
				{
					Query:       "SELECT count(*) FILTER (WHERE sum(x) > 1) FROM filtered;",
					ExpectedErr: "aggregate functions are not allowed in FILTER",
				},
				{
					Query:       "SELECT array_agg(x) FILTER (WHERE count(*) > 1) FROM filtered;",
					ExpectedErr: "aggregate functions are not allowed in FILTER",
				},
				{
					Query:       "SELECT count(*) FILTER (WHERE row_number() OVER () > 1) FROM filtered;",
					ExpectedErr: "window functions are not allowed in FILTER",
				},
			},
		},
	})
}

// https://www.postgresql.org/docs/15/functions-math.html
func TestFunctionsMath(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "abs",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT abs((-32767)::int2), abs((-2147483647)::int4), abs((-9223372036854775807)::int8);`,
					Expected: []sql.Row{{int16(32767), int32(2147483647), int64(9223372036854775807)}},
				},
				{
					Query:           `SELECT abs((-32768)::int2);`,
					ExpectedErr:     "smallint out of range",
					ExpectedErrCode: "22003",
				},
				{
					Query:           `SELECT abs((-2147483648)::int4);`,
					ExpectedErr:     "integer out of range",
					ExpectedErrCode: "22003",
				},
				{
					Query:           `SELECT abs((-9223372036854775808)::int8);`,
					ExpectedErr:     "bigint out of range",
					ExpectedErrCode: "22003",
				},
			},
		},
		{
			Name: "cbrt",
			SetUpScript: []string{
				`CREATE TABLE test (pk INT primary key, v1 INT, v2 FLOAT4, v3 FLOAT8, v4 VARCHAR(255));`,
				`INSERT INTO test VALUES (1, -1, -2, -3, '-5'), (2, 7, 11, 13, '17'), (3, 19, -23, 29, '-31');`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT cbrt(v1), cbrt(v2), cbrt(v3) FROM test ORDER BY pk;`,
					Skip:  true, // Our values are slightly different
					Expected: []sql.Row{
						{-1.0, -1.259921049894873, -1.4422495703074083},
						{1.9129311827723892, 2.2239800905693157, 2.3513346877207573},
						{2.668401648721945, -2.8438669798515654, 3.0723168256858475},
					},
				},
				{
					Query:            `SELECT round(cbrt(v1)::numeric, 10), round(cbrt(v2)::numeric, 10), round(cbrt(v3)::numeric, 10) FROM test ORDER BY pk;`,
					ExpectedColNames: []string{"round", "round", "round"},
					Expected: []sql.Row{
						{Numeric("-1.0000000000"), Numeric("-1.2599210499"), Numeric("-1.4422495703")},
						{Numeric("1.9129311828"), Numeric("2.2239800906"), Numeric("2.3513346877")},
						{Numeric("2.6684016487"), Numeric("-2.8438669799"), Numeric("3.0723168257")},
					},
				},
				{
					Query:       `SELECT cbrt(v4) FROM test ORDER BY pk;`,
					ExpectedErr: "function cbrt(varchar(255)) does not exist",
				},
				{
					Query:            `SELECT cbrt('64');`,
					ExpectedColNames: []string{"cbrt"},
					Expected: []sql.Row{
						{4.0},
					},
				},
				{
					Query:            `SELECT round(cbrt('64'));`,
					ExpectedColNames: []string{"round"},
					Expected: []sql.Row{
						{4.0},
					},
				},
				{
					Query:            `SELECT round('NaN'::numeric);`,
					ExpectedColNames: []string{"round"},
					Expected:         []sql.Row{{Numeric("NaN")}},
				},
				{
					Query:            `SELECT 0::numeric::float8;`,
					ExpectedColNames: []string{"float8"},
					Expected:         []sql.Row{{0.0}},
				},
			},
		},
		{
			Name: "gcd",
			SetUpScript: []string{
				`CREATE TABLE test (pk INT primary key, v1 INT4, v2 INT8, v3 FLOAT8, v4 VARCHAR(255));`,
				`INSERT INTO test VALUES (1, -2, -4, -6, '-8'), (2, 10, 12, 14.14, '16.16'), (3, 18, -20, 22.22, '-24.24');`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT gcd(v1, 10), gcd(v2, 20) FROM test ORDER BY pk;`,
					ExpectedColNames: []string{"gcd", "gcd"},
					Expected: []sql.Row{
						{2, 4},
						{10, 4},
						{2, 20},
					},
				},
				{
					Query:       `SELECT gcd(v3, 10) FROM test ORDER BY pk;`,
					ExpectedErr: "function gcd(double precision, integer)",
				},
				{
					Query:       `SELECT gcd(v4, 10) FROM test ORDER BY pk;`,
					ExpectedErr: "function gcd(varchar(255), integer) does not exist",
				},
				{
					Query:            `SELECT gcd(36, '48');`,
					ExpectedColNames: []string{"gcd"},
					Expected: []sql.Row{
						{12},
					},
				},
				{
					Query:            `SELECT gcd('36', 48);`,
					ExpectedColNames: []string{"gcd"},
					Expected: []sql.Row{
						{12},
					},
				},
				{
					Query:            `SELECT gcd(1, 0), gcd(0, 1), gcd(0, 0);`,
					ExpectedColNames: []string{"gcd", "gcd", "gcd"},
					Expected: []sql.Row{
						{1, 1, 0},
					},
				},
			},
		},
		{
			Name: "lcm",
			SetUpScript: []string{
				`CREATE TABLE test (pk INT primary key, v1 INT4, v2 INT8, v3 FLOAT8, v4 VARCHAR(255));`,
				`INSERT INTO test VALUES (1, -2, -4, -6, '-8'), (2, 10, 12, 14.14, '16.16'), (3, 18, -20, 22.22, '-24.24');`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT lcm(v1, 10), lcm(v2, 20) FROM test ORDER BY pk;`,
					ExpectedColNames: []string{"lcm", "lcm"},
					Expected: []sql.Row{
						{10, 20},
						{10, 60},
						{90, 20},
					},
				},
				{
					Query:       `SELECT lcm(v3, 10) FROM test ORDER BY pk;`,
					ExpectedErr: "function lcm(double precision, integer)",
				},
				{
					Query:       `SELECT lcm(v4, 10) FROM test ORDER BY pk;`,
					ExpectedErr: "function lcm(varchar(255), integer) does not exist",
				},
				{
					Query: `SELECT lcm(36, '48');`,
					Expected: []sql.Row{
						{144},
					},
				},
				{
					Query: `SELECT lcm('36', 48);`,
					Expected: []sql.Row{
						{144},
					},
				},
				{
					Query: `SELECT lcm(1, 0), lcm(0, 1), lcm(0, 0);`,
					Expected: []sql.Row{
						{0, 0, 0},
					},
				},
			},
		},
		{
			Name: "power",
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT power(1::float8, 1::float8);`,
					Expected: []sql.Row{
						{1.0},
					},
				},
				{
					Query: `SELECT power(2::float8, 0.5::float8);`,
					Expected: []sql.Row{
						{1.4142135623730951},
					},
				},
				{
					Query: `SELECT power(0::float8, 0::float8);`,
					Expected: []sql.Row{
						{1.0},
					},
				},
				{
					Query: `SELECT power(4::float8, -1::float8);`,
					Expected: []sql.Row{
						{0.25},
					},
				},
				{
					Query: `SELECT power(-2::float8, -1::float8);`,
					Expected: []sql.Row{
						{-0.5},
					},
				},
				{
					Query:       `SELECT power(0::float8, -1::float8);`,
					ExpectedErr: `zero raised to a negative power is undefined`,
				},
				{
					Query: `SELECT power(1::numeric, 1::numeric)::float8;`,
					Expected: []sql.Row{
						{1.0},
					},
				},
				{
					Query: `SELECT power(2::numeric, 0.5::numeric)::float8;`,
					Skip:  true, // TODO: we don't handle non-integer exponents properly
					Expected: []sql.Row{
						{1.4142135623730951},
					},
				},
				{
					Query: `SELECT power(0::numeric, 0::numeric)::float8;`,
					Expected: []sql.Row{
						{1.0},
					},
				},
				{
					Query: `SELECT power(4::numeric, -1::numeric)::float8;`,
					Expected: []sql.Row{
						{0.25},
					},
				},
				{
					Query: `SELECT power(-2::numeric, -1::numeric)::float8;`,
					Expected: []sql.Row{
						{-0.5},
					},
				},
				{
					Query:       `SELECT power(0::numeric, -1::numeric);`,
					ExpectedErr: `zero raised to a negative power is undefined`,
				},
				{
					Query: `select power('3'::numeric, '-1'::numeric);`,
					Expected: []sql.Row{
						{Numeric("0.3333333333333333")},
					},
				},
				{
					Query: `select power('3'::numeric, '-3'::numeric);`,
					Expected: []sql.Row{
						{Numeric("0.0370370370370370")},
					},
				},
				{
					Query: `select power('Nan'::numeric, '-3'::numeric);`,
					Expected: []sql.Row{
						{Numeric("NaN")},
					},
				},
				{
					Query: `select power('inf'::numeric, '-3'::numeric);`,
					Expected: []sql.Row{
						{Numeric("0")},
					},
				},
				{
					Query: `select power('-inf'::numeric, '-3'::numeric);`,
					Expected: []sql.Row{
						{Numeric("0")},
					},
				},
				{
					Query: `select power('-inf'::numeric, '3'::numeric);`,
					Expected: []sql.Row{
						{Numeric("-Infinity")},
					},
				},
				{
					Query: `select power('-inf'::numeric, '4'::numeric);`,
					Expected: []sql.Row{
						{Numeric("Infinity")},
					},
				},
				{
					Query: `select power('0'::numeric, '3'::numeric);`,
					Expected: []sql.Row{
						{Numeric("0.0000000000000000")},
					},
				},
				{
					Query: `select power('-inf'::numeric, '-inf'::numeric);`,
					Expected: []sql.Row{
						{Numeric("0")},
					},
				},
				{
					Query: `select power('-inf'::numeric, 'inf'::numeric);`,
					Expected: []sql.Row{
						{Numeric("Infinity")},
					},
				},
				{
					Query: `select power('-inf'::numeric, 'nan'::numeric);`,
					Expected: []sql.Row{
						{Numeric("NaN")},
					},
				},
			},
		},
		{
			Name: "greatest/least",
			SetUpScript: []string{
				`create table t(a decimal(6, 2), b decimal(8, 5), c decimal(5, 1));`,
				`insert into t values (2.75, 8.8, 3.1);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT GREATEST(25, 6, 7, 10, 20, 54);`,
					ExpectedColNames: []string{"greatest"},
					Expected:         []sql.Row{{54}},
				},
				{
					Query:    `SELECT GREATEST(25, 6, 7, NULL, 20, 54);`,
					Expected: []sql.Row{{54}},
				},
				{
					Query:    `SELECT GREATEST(NULL, NULL);`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:            `SELECT LEAST(25, 6, 7, 10, 20, 54);`,
					ExpectedColNames: []string{"least"},
					Expected:         []sql.Row{{6}},
				},
				{
					Query:    `SELECT LEAST(25, 6, 7, NULL, 20, 54);`,
					Expected: []sql.Row{{6}},
				},
				{
					Query:    `SELECT LEAST(NULL, NULL);`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `select greatest(a, b, c), least(a, b, c) from t;`,
					Expected: []sql.Row{{Numeric("8.80000"), Numeric("2.75")}},
				},
			},
		},
		{
			Name: "num_nonnulls and num_nulls",
			Assertions: []ScriptTestAssertion{
				{
					// The OIDs are registered in the built-in catalog, so they must match Postgres.
					Query:    `SELECT 'num_nonnulls'::regproc::oid, 'num_nulls'::regproc::oid;`,
					Expected: []sql.Row{{440, 438}},
				},
				{
					Query:            `SELECT num_nonnulls(1, NULL);`,
					ExpectedColNames: []string{"num_nonnulls"},
					Expected:         []sql.Row{{1}},
				},
				{
					Query:            `SELECT num_nulls(1, NULL);`,
					ExpectedColNames: []string{"num_nulls"},
					Expected:         []sql.Row{{1}},
				},
				{
					Query:    `SELECT num_nonnulls(NULL);`,
					Expected: []sql.Row{{0}},
				},
				{
					Query:    `SELECT num_nulls(NULL);`,
					Expected: []sql.Row{{1}},
				},
				{
					Query:    `SELECT num_nonnulls(1, 2, 3), num_nulls(1, 2, 3);`,
					Expected: []sql.Row{{3, 0}},
				},
				{
					Query:    `SELECT num_nonnulls('a', NULL::int4, true, NULL::text, 1.5), num_nulls('a', NULL::int4, true, NULL::text, 1.5);`,
					Expected: []sql.Row{{3, 2}},
				},
				{
					Query:       `SELECT num_nonnulls();`,
					ExpectedErr: "function num_nonnulls() does not exist",
				},
				{
					Query:       `SELECT num_nulls();`,
					ExpectedErr: "function num_nulls() does not exist",
				},
				{
					Query:    `CREATE TABLE num_nulls_check (a uuid, b uuid, CONSTRAINT t_direction_check CHECK ((num_nonnulls(a, b) = 1)));`,
					Expected: []sql.Row{},
				},
				{
					Query:    `INSERT INTO num_nulls_check VALUES ('00000000-0000-0000-0000-000000000001', NULL);`,
					Expected: []sql.Row{},
				},
				{
					Query:       `INSERT INTO num_nulls_check VALUES ('00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000002');`,
					ExpectedErr: "Check constraint",
				},
				{
					Query:       `INSERT INTO num_nulls_check VALUES (NULL, NULL);`,
					ExpectedErr: "Check constraint",
				},
			},
		},
		{
			Name: "trunc",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT trunc(1.567::numeric, 2), trunc(-2.25::numeric, 1), trunc(123.456::numeric, -1), trunc(1.5::numeric), trunc(-1.5::numeric);`,
					Expected: []sql.Row{{Numeric("1.56"), Numeric("-2.2"), Numeric("120"), Numeric("1"), Numeric("-1")}},
				},
				{
					Query:    `SELECT trunc(1.5::numeric, 3), trunc(123::numeric, 2), trunc(1.567::numeric, 0), trunc(-987.654::numeric, -2), trunc(1e20::numeric, -3);`,
					Expected: []sql.Row{{Numeric("1.500"), Numeric("123.00"), Numeric("1"), Numeric("-900"), Numeric("100000000000000000000")}},
				},
				{
					Query:    `SELECT trunc(0.001::numeric, 2)::text, trunc(-0.001::numeric, 2)::text, trunc(-0.5::numeric)::text, trunc(5::numeric, -1)::text, trunc(123.456::numeric, -5)::text;`,
					Expected: []sql.Row{{"0.00", "0.00", "0", "0", "0"}},
				},
				{
					Query:    `SELECT trunc('NaN'::numeric), trunc('NaN'::numeric, 2), trunc('Infinity'::numeric), trunc('-Infinity'::numeric, 2);`,
					Expected: []sql.Row{{Numeric("NaN"), Numeric("NaN"), Numeric("Infinity"), Numeric("-Infinity")}},
				},
				{
					Query:    `SELECT trunc(1.567::float8), trunc(-1.567::float8);`,
					Expected: []sql.Row{{1.0, -1.0}},
				},
			},
		},
	})
}

func TestFunctionsOID(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "oid comparisons",
			SetUpScript: []string{
				`CREATE TABLE testing (pk INT primary key, v1 INT);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					// A raw OID of 0 given by a client and an internal null OID are the same value
					Query:    `SELECT 0::oid = 0, 0::oid <> 0, 0::oid < 1::oid, 845743985::oid = 845743985::oid, 845743985::oid = 845743986::oid;`,
					Expected: []sql.Row{{"t", "f", "t", "t", "f"}},
				},
				{
					// conparentid is a null OID internally, and clients compare it against a raw 0
					Query:    `SELECT conname FROM pg_catalog.pg_constraint WHERE conrelid = 'testing'::regclass AND conparentid = 0;`,
					Expected: []sql.Row{{"testing_pkey"}},
				},
				{
					// A relation's cached OID and the same OID given as a numeric literal are equal
					Query:    `SELECT ('testing'::regclass::oid)::text::oid = 'testing'::regclass::oid;`,
					Expected: []sql.Row{{"t"}},
				},
			},
		},
		{
			Name: "to_regclass",
			SetUpScript: []string{
				`CREATE TABLE testing (pk INT primary key, v1 INT UNIQUE);`,
				`CREATE TABLE "Testing2" (pk INT primary key, v1 INT);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT to_regclass('testing');`,
					ExpectedColNames: []string{"to_regclass"},
					Expected: []sql.Row{
						{"testing"},
					},
				},
				{
					Query: `SELECT to_regclass('Testing2');`,
					Expected: []sql.Row{
						{nil},
					},
				},
				{
					Query: `SELECT to_regclass('"Testing2"');`,
					Expected: []sql.Row{
						{`"Testing2"`},
					},
				},
				{
					Query: `SELECT to_regclass(('testing'::regclass)::text);`,
					Expected: []sql.Row{
						{"testing"},
					},
				},
				{
					Query: `SELECT to_regclass((('testing'::regclass)::oid)::text);`,
					Expected: []sql.Row{
						{nil},
					},
				},
				{
					// When the relation is from a schema on the search path, it is not qualified with the schema name
					Query: `SELECT to_regclass(('public.testing'::regclass)::text);`,
					Expected: []sql.Row{
						{"testing"},
					},
				},
				{
					// Clear out the current search_path setting to test fully qualified relation names
					Query:    `SET search_path = '';`,
					Expected: []sql.Row{},
				},
				{
					Query: `SELECT to_regclass(('public.testing'::regclass)::text);`,
					Expected: []sql.Row{
						{"public.testing"},
					},
				},
			},
		},
		{
			Name: "to_regproc",
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT to_regproc('acos');`,
					ExpectedColNames: []string{"to_regproc"},
					Expected: []sql.Row{
						{"acos"},
					},
				},
				{
					Query: `SELECT to_regproc('acos"');`,
					Expected: []sql.Row{
						{nil},
					},
				},
				{
					Query: `SELECT to_regproc(('acos'::regproc)::text);`,
					Expected: []sql.Row{
						{"acos"},
					},
				},
				{
					Query: `SELECT to_regproc((('acos'::regproc)::oid)::text);`,
					Expected: []sql.Row{
						{nil},
					},
				},
			},
		},
		{
			Name: "to_regtype",
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT to_regtype('integer');`,
					ExpectedColNames: []string{"to_regtype"},
					Expected: []sql.Row{
						{"integer"},
					},
				},
				{
					Query: `SELECT to_regtype('integer[]');`,
					Expected: []sql.Row{
						{"integer[]"},
					},
				},
				{
					Query: `SELECT to_regtype('int4');`,
					Expected: []sql.Row{
						{"integer"},
					},
				},
				{
					Query: `SELECT to_regtype('varchar');`,
					Expected: []sql.Row{
						{"character varying"},
					},
				},
				{
					Query: `SELECT to_regtype('pg_catalog.varchar');`,
					Expected: []sql.Row{
						{"character varying"},
					},
				},
				{
					Query: `SELECT to_regtype('varchar(10)');`,
					Expected: []sql.Row{
						{"character varying"},
					},
				},
				{
					Query: `SELECT to_regtype('char');`,
					Expected: []sql.Row{
						{"character"},
					},
				},
				{
					Query: `SELECT to_regtype('pg_catalog.char');`,
					Expected: []sql.Row{
						{`"char"`},
					},
				},
				{
					Query: `SELECT to_regtype('char(10)');`,
					Expected: []sql.Row{
						{"character"},
					},
				},
				{
					Query: `SELECT to_regtype('"char"');`,
					Expected: []sql.Row{
						{`"char"`},
					},
				},
				{
					Query: `SELECT to_regtype('pg_catalog."char"');`,
					Expected: []sql.Row{
						{`"char"`},
					},
				},
				{
					Query: `SELECT to_regtype('otherschema.char');`,
					Expected: []sql.Row{
						{nil},
					},
				},
				{
					Query: `SELECT to_regtype('timestamp');`,
					Expected: []sql.Row{
						{"timestamp without time zone"},
					},
				},
				{
					Query: `SELECT to_regtype('timestamp without time zone');`,
					Expected: []sql.Row{
						{"timestamp without time zone"},
					},
				},
				{
					Query: `SELECT to_regtype('integer"');`,
					Expected: []sql.Row{
						{nil},
					},
				},
				{
					Query: `SELECT to_regtype(('integer'::regtype)::text);`,
					Expected: []sql.Row{
						{"integer"},
					},
				},
				{
					Query: `SELECT to_regtype(('int'::regtype)::text);`,
					Expected: []sql.Row{
						{"integer"},
					},
				},
				{
					Query: `SELECT to_regtype((('integer'::regtype)::oid)::text);`,
					Expected: []sql.Row{
						{nil},
					},
				},
			},
		},
		{
			Name: "to_regprocedure",
			SetUpScript: []string{
				`CREATE FUNCTION tf() RETURNS trigger AS $$ BEGIN RETURN NULL; END; $$ LANGUAGE plpgsql;`,
				`CREATE FUNCTION f2(a INT, b TEXT) RETURNS INT AS $$ BEGIN RETURN 1; END; $$ LANGUAGE plpgsql;`,
				`CREATE FUNCTION f3(INT) RETURNS INT AS $$ BEGIN RETURN 1; END; $$ LANGUAGE plpgsql;`,
				`CREATE FUNCTION f3(TEXT) RETURNS INT AS $$ BEGIN RETURN 1; END; $$ LANGUAGE plpgsql;`,
				`CREATE SCHEMA s;`,
				`CREATE FUNCTION s.sf(INT) RETURNS INT AS $$ BEGIN RETURN 1; END; $$ LANGUAGE plpgsql;`,
				`CREATE PROCEDURE p1(INT) AS $$ BEGIN NULL; END; $$ LANGUAGE plpgsql;`,
				`CREATE TABLE t1 (pk INT PRIMARY KEY);`,
				`CREATE TRIGGER trg AFTER INSERT ON t1 FOR EACH ROW EXECUTE FUNCTION tf();`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT to_regprocedure('tf()');`,
					ExpectedColNames: []string{"to_regprocedure"},
					Expected:         []sql.Row{{"tf()"}},
				},
				{
					Query:    `SELECT to_regprocedure('pg_catalog.now()');`,
					Expected: []sql.Row{{"now()"}},
				},
				{
					Query:    `SELECT to_regprocedure('"tf"()');`,
					Expected: []sql.Row{{"tf()"}},
				},
				{
					Query:    `SELECT to_regprocedure('public.tf()');`,
					Expected: []sql.Row{{"tf()"}},
				},
				{
					Query:    `SELECT to_regprocedure(' tf ( ) ');`,
					Expected: []sql.Row{{"tf()"}},
				},
				{
					Query:    `SELECT to_regprocedure('f2(int, text)');`,
					Expected: []sql.Row{{"f2(integer,text)"}},
				},
				{
					Query:    `SELECT to_regprocedure('f2( integer , text ) ');`,
					Expected: []sql.Row{{"f2(integer,text)"}},
				},
				{
					Query:    `SELECT to_regprocedure('f2(int4, varchar)');`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT to_regprocedure('f3(text)');`,
					Expected: []sql.Row{{"f3(text)"}},
				},
				{
					Query:    `SELECT to_regprocedure('f3(bool)');`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT to_regprocedure('s.sf(int)');`,
					Expected: []sql.Row{{"s.sf(integer)"}},
				},
				{
					Query:    `SELECT to_regprocedure('sf(int)');`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT to_regprocedure('p1(int)');`,
					Expected: []sql.Row{{"p1(integer)"}},
				},
				{
					Query:    `SELECT to_regprocedure('abs(float8)');`,
					Expected: []sql.Row{{"abs(double precision)"}},
				},
				{
					Query:    `SELECT to_regprocedure('nosuch()');`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT to_regprocedure('nosuchschema.sf(int)');`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT pg_typeof(to_regprocedure('tf()'));`,
					Expected: []sql.Row{{"regprocedure"}},
				},
				{
					Query:    `SELECT to_regprocedure('revision_change()') IS NULL;`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT 1 FROM pg_trigger t WHERE t.tgname = 'trg' AND t.tgfoid = to_regprocedure('"tf"()');`,
					Expected: []sql.Row{{1}},
				},
				{
					Query:           `SELECT to_regprocedure('tf');`,
					ExpectedErr:     `expected a left parenthesis`,
					ExpectedErrCode: "22P02",
				},
				{
					Query:           `SELECT to_regprocedure('f2(int,text');`,
					ExpectedErr:     `expected a right parenthesis`,
					ExpectedErrCode: "22P02",
				},
				{
					Query:           `SELECT to_regprocedure('f2(int,)');`,
					ExpectedErr:     `expected a type name`,
					ExpectedErrCode: "22P02",
				},
				{
					Query:           `SELECT to_regprocedure('f2(int))');`,
					ExpectedErr:     `improper type name`,
					ExpectedErrCode: "22P02",
				},
				{
					Query:           `SELECT to_regprocedure('abs(nosuchtype)');`,
					ExpectedErr:     `type "nosuchtype" does not exist`,
					ExpectedErrCode: "42704",
				},
				{
					Query:    `SET search_path = s;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT to_regprocedure('s.sf(int)');`,
					Expected: []sql.Row{{"sf(integer)"}},
				},
				{
					Query:    `SELECT to_regprocedure('public.f2(int,text)');`,
					Expected: []sql.Row{{"public.f2(integer,text)"}},
				},
			},
		},
	})
}

func TestSystemInformationFunctions(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "pg_typeof",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT pg_typeof(42), pg_typeof('abc'::text), pg_typeof(ARRAY['a']);`,
					Expected: []sql.Row{{"integer", "text", "text[]"}},
				},
				{
					// A null value still has a type, so its type is what gets reported.
					Query:    `SELECT pg_typeof(NULL::int), pg_typeof(NULL::text[]);`,
					Expected: []sql.Row{{"integer", "text[]"}},
				},
				{
					// An untyped NULL has resolved to no type at all yet. PostgreSQL reports text here.
					Query:    `SELECT pg_typeof(NULL);`,
					Expected: []sql.Row{{"unknown"}},
				},
			},
		},
		{
			Name:     "current_database",
			Database: "test",
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT current_database();`,
					ExpectedColNames: []string{"current_database"},
					Expected: []sql.Row{
						{"test"},
					},
				},
				{
					Query:       `SELECT current_database;`,
					ExpectedErr: `column "current_database" could not be found in any table in scope`,
				},
				// TODO: Implement table function for current_database
				{
					Query: `SELECT * FROM current_database();`,
					Skip:  true,
					Expected: []sql.Row{
						{"test"},
					},
				},
				{
					Query:       `SELECT * FROM current_database;`,
					ExpectedErr: "table not found: current_database",
				},
			},
		},
		{
			Name:     "current_catalog",
			Database: "test",
			Assertions: []ScriptTestAssertion{
				{
					Skip:             true, // TODO: current_catalog currently returns current_database column name
					Query:            `SELECT current_catalog;`,
					ExpectedColNames: []string{"current_catalog"},
					Expected: []sql.Row{
						{"test"},
					},
				},
				{
					Query: `SELECT current_catalog;`,
					Expected: []sql.Row{
						{"test"},
					},
				},
				{
					Query:       `SELECT current_catalog();`,
					ExpectedErr: `ERROR: at or near "(": syntax error (SQLSTATE 42601)`,
				},
				// // TODO: Implement table function for current_catalog
				{
					Query: `SELECT * FROM current_catalog;`,
					Skip:  true,
					Expected: []sql.Row{
						{"test"},
					},
				},
				{
					Query:       `SELECT * FROM current_catalog();`,
					ExpectedErr: `ERROR: at or near "(": syntax error (SQLSTATE 42601)`,
				},
			},
		},
		{
			Name: "current_schema",
			Assertions: []ScriptTestAssertion{
				{
					Skip:             true, // TODO: current_schema currently returns column name in quotes
					Query:            `SELECT current_schema();`,
					ExpectedColNames: []string{"\"current_schema\""},
					Expected: []sql.Row{
						{"public"},
					},
				},
				{
					Query: `SELECT current_schema();`,
					Expected: []sql.Row{
						{"public"},
					},
				},
				{
					Query:    "CREATE SCHEMA test_schema;",
					Expected: []sql.Row{},
				},
				{
					Query:    `SET SEARCH_PATH TO test_schema;`,
					Expected: []sql.Row{},
				},
				{
					Query: `SELECT current_schema();`,
					Expected: []sql.Row{
						{"test_schema"},
					},
				},
				{
					Query:    `SET SEARCH_PATH TO public, test_schema;`,
					Expected: []sql.Row{},
				},
				{
					Query: `SELECT current_schema();`,
					Expected: []sql.Row{
						{"public"},
					},
				},
				{
					Query: `SELECT current_schema;`,
					Expected: []sql.Row{
						{"public"},
					},
				},
				{
					Query:    `SET SEARCH_PATH TO test_schema, public;`,
					Expected: []sql.Row{},
				},
				{
					Query: `SELECT current_schema();`,
					Expected: []sql.Row{
						{"test_schema"},
					},
				},
				// TODO: Implement table function for current_schema
				{
					Query: `SELECT * FROM current_schema();`,
					Skip:  true,
					Expected: []sql.Row{
						{"public"},
					},
				},
				{
					Query: `SELECT * FROM current_schema;`,
					Skip:  true,
					Expected: []sql.Row{
						{"public"},
					},
				},
			},
		},
		{
			Name: "current_schemas",
			Assertions: []ScriptTestAssertion{
				{ // "$user" expands to "postgres", which has no matching schema, so it is omitted
					Query:            `SELECT current_schemas(true);`,
					ExpectedColNames: []string{"current_schemas"},
					Expected: []sql.Row{
						{"{pg_catalog,public}"},
					},
				},
				{ // "$user" expands to "postgres", which has no matching schema, so it is omitted
					Query: `SELECT current_schemas(false);`,
					Expected: []sql.Row{
						{"{public}"},
					},
				},
				{
					Query:    "CREATE SCHEMA test_schema;",
					Expected: []sql.Row{},
				},
				{
					Query:    `SET SEARCH_PATH TO test_schema;`,
					Expected: []sql.Row{},
				},
				{
					Query: `SELECT current_schemas(true);`,
					Expected: []sql.Row{
						{"{pg_catalog,test_schema}"},
					},
				},
				{
					Query: `SELECT current_schemas(false);`,
					Expected: []sql.Row{
						{"{test_schema}"},
					},
				},
				{
					Query:    `SET SEARCH_PATH TO public, test_schema;`,
					Expected: []sql.Row{},
				},
				{
					Query: `SELECT current_schemas(true);`,
					Expected: []sql.Row{
						{"{pg_catalog,public,test_schema}"},
					},
				},
				{
					Query: `SELECT current_schemas(false);`,
					Expected: []sql.Row{
						{"{public,test_schema}"},
					},
				},
			},
		},
		{
			Name: "current_schema with nonexistent schemas on the search_path",
			SetUpScript: []string{
				`CREATE SCHEMA test_schema;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					// Search path entries that name no existing schema are omitted
					Query:    `SET search_path TO does_not_exist, test_schema, public;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT current_schema();`,
					Expected: []sql.Row{{"test_schema"}},
				},
				{
					Query:    `SELECT current_schemas(false);`,
					Expected: []sql.Row{{"{test_schema,public}"}},
				},
				{
					Query:    `SELECT current_schemas(true);`,
					Expected: []sql.Row{{"{pg_catalog,test_schema,public}"}},
				},
				{
					// When nothing on the search path exists, current_schema() is NULL and current_schemas() is
					// empty apart from the implicitly searched pg_catalog
					Query:    `SET search_path TO does_not_exist;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT current_schema();`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT current_schemas(false);`,
					Expected: []sql.Row{{"{}"}},
				},
				{
					Query:    `SELECT current_schemas(true);`,
					Expected: []sql.Row{{"{pg_catalog}"}},
				},
				{
					// A schema named twice on the search path is only searched, and reported, once
					Query:    `SET search_path TO test_schema, public, test_schema;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT current_schemas(false);`,
					Expected: []sql.Row{{"{test_schema,public}"}},
				},
				{
					// An explicit pg_catalog keeps its position instead of being prepended again
					Query:    `SET search_path TO public, pg_catalog;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT current_schemas(true);`,
					Expected: []sql.Row{{"{public,pg_catalog}"}},
				},
				{
					// Schema lookup is case-insensitive, but the schema's stored name is what gets reported
					Query:    `SET search_path TO TEST_SCHEMA;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT current_schema();`,
					Expected: []sql.Row{{"test_schema"}},
				},
			},
		},
		{
			Name: `current_schema with "$user" on the search_path`,
			Assertions: []ScriptTestAssertion{
				{
					// The default search_path leads with "$user", which expands to the session user, "postgres"
					Query:    `SHOW search_path;`,
					Expected: []sql.Row{{`"$user", public`}},
				},
				{
					// No schema named "postgres" exists yet, so the entry is omitted
					Query:    `SELECT current_schema();`,
					Expected: []sql.Row{{"public"}},
				},
				{
					Query:    `SELECT current_schemas(false);`,
					Expected: []sql.Row{{"{public}"}},
				},
				{
					Query:    `CREATE SCHEMA postgres;`,
					Expected: []sql.Row{},
				},
				{
					// ... and included once it does exist
					Query:    `SELECT current_schema();`,
					Expected: []sql.Row{{"postgres"}},
				},
				{
					Query:    `SELECT current_schemas(false);`,
					Expected: []sql.Row{{"{postgres,public}"}},
				},
				{
					// Setting the path explicitly keeps the quotes around "$user", which is what distinguishes
					// the placeholder from a schema of that literal name
					Query:    `SET search_path TO "$user", public;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SHOW search_path;`,
					Expected: []sql.Row{{`"$user", public`}},
				},
				{
					Query:    `SELECT current_schema();`,
					Expected: []sql.Row{{"postgres"}},
				},
			},
		},
		{
			// Every other assertion here runs as "postgres", so on its own it cannot tell "$user" expanding to
			// the session's user from a constant. This connects as a second user to pin that down.
			Name: `"$user" on the search_path expands to the connected user`,
			SetUpScript: []string{
				`CREATE USER tester PASSWORD 'password';`,
				`CREATE SCHEMA tester;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					// A schema named "tester" exists, but no schema is named after this session's user
					Username: "postgres",
					Password: "password",
					Query:    `SELECT current_schemas(false);`,
					Expected: []sql.Row{{"{public}"}},
				},
				{
					// The same unchanged setting names the tester schema for the session that owns the name
					Username: "tester",
					Password: "password",
					Query:    `SELECT current_schema();`,
					Expected: []sql.Row{{"tester"}},
				},
				{
					Username: "tester",
					Password: "password",
					Query:    `SELECT current_schemas(false);`,
					Expected: []sql.Row{{"{tester,public}"}},
				},
			},
		},
		{
			Name: "version",
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT version();`,
					ExpectedColNames: []string{"version"},
					Expected: []sql.Row{
						{"PostgreSQL 15.5"},
					},
				},
			},
		},
		{
			Name: "col_description",
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT col_description(100, 1);`,
					ExpectedColNames: []string{"col_description"},
					Expected: []sql.Row{
						{nil},
					},
				},
				{
					Query:       `SELECT col_description('not_a_table'::regclass, 1);`,
					ExpectedErr: `relation "not_a_table" does not exist`,
				},
				{
					Query:    `CREATE TABLE test_table (id INT);`,
					Expected: []sql.Row{},
				},
				{
					Skip:     true, // TODO: Implement column comments
					Query:    `COMMENT ON COLUMN test_table.id IS 'This is col id';`,
					Expected: []sql.Row{},
				},
				{
					Skip:             true, // TODO: Implement column object comments
					Query:            `SELECT col_description('test_table'::regclass, 1);`,
					ExpectedColNames: []string{"col_description"},
					Expected: []sql.Row{
						{"This is col id"},
					},
				},
			},
		},
		{
			Name: "obj_description",
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT obj_description(1003);`,
					ExpectedColNames: []string{"obj_description"},
					Expected: []sql.Row{
						{nil},
					},
				},
				{
					Query:            `SELECT obj_description(100, 'pg_class');`,
					ExpectedColNames: []string{"obj_description"},
					Expected: []sql.Row{
						{nil},
					},
				},
				{
					Query:       `SELECT obj_description('does-not-exist'::regproc, 'pg_class');`,
					ExpectedErr: `function "does-not-exist" does not exist`,
				},
				{
					Skip:             true, // TODO: Implement database object comments
					Query:            `SELECT obj_description('sinh'::regproc, 'pg_proc');`,
					ExpectedColNames: []string{"col_description"},
					Expected: []sql.Row{
						{"hyperbolic sine"},
					},
				},
			},
		},
		{
			Name: "shobj_description",
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT shobj_description(100, 'pg_class');`,
					ExpectedColNames: []string{"shobj_description"},
					Expected: []sql.Row{
						{nil},
					},
				},
				{
					Query:       `SELECT shobj_description('does-not-exist'::regproc, 'pg_class');`,
					ExpectedErr: `function "does-not-exist" does not exist`,
				},
				{
					Skip:     true, // TODO: Implement tablespaces
					Query:    `CREATE TABLESPACE tblspc_2 LOCATION '/';`,
					Expected: []sql.Row{},
				},
				{
					Skip:     true, // TODO: Implement shared database object comments
					Query:    `COMMENT ON TABLESPACE tblspc_2 IS 'Store a few of the things';`,
					Expected: []sql.Row{},
				},
				{
					Skip: true, // TODO: Implement shared database object comments
					Query: `SELECT shobj_description(
                 (SELECT oid FROM pg_tablespace WHERE spcname = 'tblspc_2'),
                 'pg_tablespace');`,
					ExpectedColNames: []string{"shobj_description"},
					Expected: []sql.Row{
						{"Store a few of the things"},
					},
				},
			},
		},
		{
			Name: "format_type",
			Assertions: []ScriptTestAssertion{
				// Without typemod
				{
					Query:            `SELECT format_type('integer'::regtype, null);`,
					ExpectedColNames: []string{"format_type"},
					Expected: []sql.Row{
						{"integer"},
					},
				},
				{
					Query: `SELECT format_type('character varying'::regtype, null);`,
					Expected: []sql.Row{
						{"character varying"},
					},
				},
				{
					Query: `SELECT format_type('varchar'::regtype, null);`,
					Expected: []sql.Row{
						{"character varying"},
					},
				},
				{
					Query: `SELECT format_type('date'::regtype, null);`,
					Expected: []sql.Row{
						{"date"},
					},
				},
				{
					Query: `SELECT format_type('timestamptz'::regtype, null);`,
					Expected: []sql.Row{
						{"timestamp with time zone"},
					},
				},
				{
					Query: `SELECT format_type('bool'::regtype, null);`,
					Expected: []sql.Row{
						{"boolean"},
					},
				},
				{
					Query: `SELECT format_type(1007, null);`,
					Expected: []sql.Row{
						{"integer[]"},
					},
				},
				{
					Query: `SELECT format_type('"char"'::regtype, null);`,
					Expected: []sql.Row{
						{`"char"`},
					},
				},
				{
					Query: `SELECT format_type('"char"[]'::regtype, null);`,
					Expected: []sql.Row{
						{"\"char\"[]"},
					},
				},
				{
					Query: `SELECT format_type(1002, null);`,
					Expected: []sql.Row{
						{"\"char\"[]"},
					},
				},
				{
					Query: `SELECT format_type('real[]'::regtype, null);`,
					Expected: []sql.Row{
						{"real[]"},
					},
				},
				// With typemod
				{
					Query: `SELECT format_type('character varying'::regtype, 100);`,
					Expected: []sql.Row{
						{"character varying(96)"},
					},
				},
				{
					Query: `SELECT format_type('text'::regtype, 0);`,
					Expected: []sql.Row{
						{"text(0)"},
					},
				},
				{
					Query: `SELECT format_type('text'::regtype, 4);`,
					Expected: []sql.Row{
						{"text(4)"},
					},
				},
				{
					Query: `SELECT format_type('text'::regtype, -1);`,
					Expected: []sql.Row{
						{"text"},
					},
				},
				{
					Query: `SELECT format_type('name'::regtype, 0);`,
					Expected: []sql.Row{
						{"name(0)"},
					},
				},
				{
					Query: `SELECT format_type('bpchar'::regtype, -1);`,
					Expected: []sql.Row{
						{"bpchar"},
					},
				},
				{
					Query: `SELECT format_type('bpchar'::regtype, 10);`,
					Expected: []sql.Row{
						{"character(6)"},
					},
				},
				{
					Query: `SELECT format_type('bpchar'::regtype, 10);`,
					Expected: []sql.Row{
						{"character(6)"},
					},
				},
				{
					Query: `SELECT format_type('character'::regtype, 4);`,
					Expected: []sql.Row{
						{"character"},
					},
				},
				{
					Query: `SELECT format_type('varchar'::regtype, 0);`,
					Expected: []sql.Row{
						{"character varying"},
					},
				},
				{
					Query: `SELECT format_type('"char"'::regtype, 0);`,
					Expected: []sql.Row{
						{"\"char\"(0)"},
					},
				},
				{
					Query: `SELECT format_type('numeric'::regtype, 12);`,
					Expected: []sql.Row{
						{"numeric(0,8)"},
					},
				},
				// OID does not exist
				{
					Query:            `SELECT format_type(874938247, 20);`,
					ExpectedColNames: []string{"format_type"},
					Expected: []sql.Row{
						{"???"},
					},
				},
				{
					Query:            `SELECT format_type(874938247, null);`,
					ExpectedColNames: []string{"format_type"},
					Expected: []sql.Row{
						{"???"},
					},
				},
				{
					Query:    `SELECT format_type('json'::regtype, NULL), format_type('json'::regtype, -1), format_type('_json'::regtype, NULL), format_type('jsonb'::regtype, NULL), format_type('_jsonb'::regtype, NULL);`,
					Expected: []sql.Row{{"json", "json", "json[]", "jsonb", "jsonb[]"}},
				},
				{
					Query:    `SELECT 'json'::regtype, 'jsonb'::regtype, '_json'::regtype, 'json[]'::regtype;`,
					Expected: []sql.Row{{"json", "jsonb", "json[]", "json[]"}},
				},
			},
		},
		{
			Name: "pg_get_constraintdef",
			SetUpScript: []string{
				`CREATE TABLE testing (pk INT primary key, v1 INT UNIQUE);`,
				`CREATE TABLE testing2 (pk INT primary key, pktesting INT REFERENCES testing(pk), v1 TEXT);`,
				`CREATE TABLE testing3 (pk1 INT, pk2 INT, PRIMARY KEY (pk1, pk2));`,
				// TODO: Uncomment when check constraints supported
				// `ALTER TABLE testing2 ADD CONSTRAINT v1_check CHECK (v1 != '');`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT pg_get_constraintdef(845743985);`,
					ExpectedColNames: []string{"pg_get_constraintdef"},
					Expected:         []sql.Row{{""}},
				},
				{
					Query:            `SELECT pg_get_constraintdef(oid) FROM pg_catalog.pg_constraint WHERE conrelid='testing'::regclass;`,
					ExpectedColNames: []string{"pg_get_constraintdef"},
					Expected: []sql.Row{
						{"PRIMARY KEY (pk)"},
						{"UNIQUE (v1)"},
					},
				},
				{
					Query: `SELECT pg_get_constraintdef(oid) FROM pg_catalog.pg_constraint WHERE conrelid='testing2'::regclass;`,
					Expected: []sql.Row{
						{"FOREIGN KEY (pktesting) REFERENCES testing(pk)"},
						{"PRIMARY KEY (pk)"},
					},
				},
				{
					Query: `SELECT pg_get_constraintdef(oid) FROM pg_catalog.pg_constraint WHERE conrelid='testing3'::regclass;`,
					Expected: []sql.Row{
						{"PRIMARY KEY (pk1, pk2)"},
					},
				},
				{
					Query: `SELECT pg_get_constraintdef(oid, true) FROM pg_catalog.pg_constraint WHERE conrelid='testing3'::regclass;`,
					Expected: []sql.Row{
						{"PRIMARY KEY (pk1, pk2)"},
					},
				},
				{
					Query: `SELECT pg_get_constraintdef(oid, false) FROM pg_catalog.pg_constraint WHERE conrelid='testing3'::regclass;`,
					Expected: []sql.Row{
						{"PRIMARY KEY (pk1, pk2)"},
					},
				},
			},
		},
		{
			Name: "pg_get_ruledef",
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT pg_get_ruledef(845743985);`,
					ExpectedColNames: []string{"pg_get_ruledef"},
					Expected:         []sql.Row{{nil}},
				},
				{
					Query:            `SELECT pg_get_ruledef(845743985, true);`,
					ExpectedColNames: []string{"pg_get_ruledef"},
					Expected:         []sql.Row{{nil}},
				},
				{
					Query:            `SELECT pg_get_ruledef(845743985, false);`,
					ExpectedColNames: []string{"pg_get_ruledef"},
					Expected:         []sql.Row{{nil}},
				},
			},
		},
		{
			Name: "pg_get_expr",
			SetUpScript: []string{
				`CREATE TABLE testing (id INT primary key);`,
				`CREATE TABLE temperature (celsius SMALLINT NOT NULL, fahrenheit SMALLINT NOT NULL GENERATED ALWAYS AS ((celsius * 9/5) + 32) STORED);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Skip:             true, // TODO: pg_attrdef.adbin not implemented
					Query:            `SELECT pg_get_expr(adbin, adrelid) FROM pg_catalog.pg_attrdef WHERE adrelid = 'temperature'::regclass;`,
					ExpectedColNames: []string{"pg_get_expr"},
					Expected:         []sql.Row{{"(celsius * 9 / 5 + 32)"}},
				},
				{
					Query:            `SELECT indexrelid, pg_get_expr(indpred, indrelid) FROM pg_catalog.pg_index WHERE indrelid='testing'::regclass;`,
					ExpectedColNames: []string{"indexrelid", "pg_get_expr"},
					Expected:         []sql.Row{{3757635986, nil}},
				},
				{
					Query:    `SELECT indexrelid, pg_get_expr(indpred, indrelid, true) FROM pg_catalog.pg_index WHERE indrelid='testing'::regclass;`,
					Expected: []sql.Row{{3757635986, nil}},
				},
				{
					Query:    `SELECT indexrelid, pg_get_expr(indpred, indrelid, NULL) FROM pg_catalog.pg_index WHERE indrelid='testing'::regclass;`,
					Expected: []sql.Row{{3757635986, nil}},
				},
			},
		},
		{
			Name: "pg_get_serial_sequence",
			SetUpScript: []string{
				`create table t0 (id INTEGER NOT NULL PRIMARY KEY);`,
				`create table t1 (id SERIAL PRIMARY KEY);`,
				`create sequence t2_id_seq START 1 INCREMENT 3;`,
				`create table t2 (id INTEGER NOT NULL DEFAULT nextval('t2_id_seq'));`,
				// TODO: ALTER SEQUENCE OWNED BY is not supported yet. When the sequence is created
				//       explicitly, separate from the column, the owner must be updated before
				//       pg_get_serial_sequence() will identify it.
				// `ALTER SEQUENCE t2_id_seq OWNED BY t2.id;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       `SELECT pg_get_serial_sequence('doesnotexist.t1', 'id');`,
					ExpectedErr: "does not exist",
				},
				{
					Query:       `SELECT pg_get_serial_sequence('doesnotexist', 'id');`,
					ExpectedErr: "does not exist",
				},
				{
					Query:       `SELECT pg_get_serial_sequence('t0', 'doesnotexist');`,
					ExpectedErr: "does not exist",
				},
				{
					// No sequence for column returns null
					Query:            `SELECT pg_get_serial_sequence('t0', 'id');`,
					ExpectedColNames: []string{"pg_get_serial_sequence"},
					Expected:         []sql.Row{{nil}},
				},
				{
					Query:            `SELECT pg_get_serial_sequence('public.t1', 'id');`,
					ExpectedColNames: []string{"pg_get_serial_sequence"},
					Expected:         []sql.Row{{"public.t1_id_seq"}},
				},
				{
					Query:            `SELECT pg_get_serial_sequence('"public"."t1"', 'id');`,
					ExpectedColNames: []string{"pg_get_serial_sequence"},
					Expected:         []sql.Row{{"public.t1_id_seq"}},
				},
				{
					// Test with no schema specified
					Query:            `SELECT pg_get_serial_sequence('t1', 'id');`,
					ExpectedColNames: []string{"pg_get_serial_sequence"},
					Expected:         []sql.Row{{"public.t1_id_seq"}},
				},
				{
					// TODO: This test shouldn't pass until we're able to use
					//       ALTER SEQUENCE OWNED BY to set the owning column.
					Skip:             true,
					Query:            `SELECT pg_get_serial_sequence('t2', 'id');`,
					ExpectedColNames: []string{"pg_get_serial_sequence"},
					Expected:         []sql.Row{{"public.t2_id_seq"}},
				},
			},
		},
		{
			Name: "current_setting function",
			Assertions: []ScriptTestAssertion{
				{
					Query:    "SET timezone TO '+00:00';",
					Expected: []sql.Row{},
				},
				{
					Query:    "SELECT current_setting('timezone')",
					Expected: []sql.Row{{"+00:00"}},
				},
				{
					Query:       "SELECT current_setting('wrong_input')",
					ExpectedErr: `unrecognized configuration parameter "wrong_input"`,
				},
				{
					Query:    "SELECT current_setting('wrong_input', true)",
					Expected: []sql.Row{{nil}},
				},
				{
					Query:       "SELECT current_setting('wrong_input', false)",
					ExpectedErr: `unrecognized configuration parameter "wrong_input"`,
				},
			},
		},
		{
			Name: "pg_show_all_settings",
			Assertions: []ScriptTestAssertion{
				{
					// TODO: add all config parameters
					Query: `SELECT name FROM pg_show_all_settings();`,
					Expected: []sql.Row{
						{"bytea_output"},
					},
				},
				{
					Query: `SELECT set_config('bytea_output','hex',false) FROM pg_show_all_settings() WHERE name = 'bytea_output';`,
					Expected: []sql.Row{
						{"hex"},
					},
				},
			},
		},
		{
			Name: "pg_options_to_table",
			SetUpScript: []string{
				`CREATE TABLE opts (k INT PRIMARY KEY, o TEXT[]);`,
				`INSERT INTO opts VALUES (1, ARRAY['b=1', 'a']), (2, NULL), (3, ARRAY[]::text[]), (4, ARRAY['z=it''s']);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					// Entries are split at the first "=", and an entry without one has a NULL value
					Query:            `SELECT * FROM pg_options_to_table(ARRAY['fillfactor=70', 'a=b=c', 'noval'])`,
					ExpectedColNames: []string{"option_name", "option_value"},
					Expected:         []sql.Row{{"fillfactor", "70"}, {"a", "b=c"}, {"noval", nil}},
				},
				{
					Query:    `SELECT option_value FROM pg_options_to_table('{x=1}'::text[])`,
					Expected: []sql.Row{{"1"}},
				},
				{
					Query:    `SELECT o.option_name FROM pg_options_to_table(ARRAY['x=1', 'y=2']) AS o WHERE o.option_value = '2'`,
					Expected: []sql.Row{{"y"}},
				},
				{
					Query:    `SELECT * FROM pg_options_to_table(NULL)`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT * FROM pg_options_to_table(ARRAY[NULL, 'x=1'])`,
					Expected: []sql.Row{{"x", "1"}},
				},
				{
					// In a SELECT list, each row is a record
					Query:    `SELECT pg_options_to_table(ARRAY['x=1', 'y'])`,
					Expected: []sql.Row{{[]any{"x", "1"}}, {[]any{"y", nil}}},
				},
				{
					// The form that pg_dump uses, correlated with the outer table
					Query: `SELECT k, array_to_string(ARRAY(SELECT quote_ident(option_name) || ' ' || quote_literal(option_value) FROM pg_options_to_table(o) ORDER BY option_name), ', ') FROM opts ORDER BY k`,
					Expected: []sql.Row{
						{1, `"b" '1'`},
						{2, ""},
						{3, ""},
						{4, `"z" 'it''s'`},
					},
				},
			},
		},
		{
			Name: "quote_literal and quote_nullable",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT quote_literal('abc'), quote_literal('it''s'), quote_literal(E'back\\slash'), quote_literal('')`,
					Expected: []sql.Row{{`'abc'`, `'it''s'`, `E'back\\slash'`, `''`}},
				},
				{
					// As in PostgreSQL, the value is converted using its cast to text, so true becomes 'true'
					Query:    `SELECT quote_literal(42), quote_literal(1.5::numeric), quote_literal(true), quote_literal('2024-01-02'::date)`,
					Expected: []sql.Row{{`'42'`, `'1.5'`, `'true'`, `'2024-01-02'`}},
				},
				{
					Query:    `SELECT quote_literal(NULL::text) IS NULL, quote_literal(NULL::int) IS NULL`,
					Expected: []sql.Row{{"t", "t"}},
				},
				{
					Query:    `SELECT quote_nullable('it''s'), quote_nullable(42), quote_nullable(NULL::text), quote_nullable(NULL::int)`,
					Expected: []sql.Row{{`'it''s'`, `'42'`, `NULL`, `NULL`}},
				},
				{
					Query:    `SELECT pg_typeof(quote_literal('abc'))`,
					Expected: []sql.Row{{"text"}},
				},
			},
		},
	})
}

func TestJsonFunctions(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "json_build_array",
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT json_build_array(1, 2, 3);`,
					ExpectedColNames: []string{"json_build_array"},
					Expected:         []sql.Row{{`[1,2,3]`}},
				},
				{
					Query:            `SELECT json_build_array(1, '2', 3);`,
					ExpectedColNames: []string{"json_build_array"},
					Expected:         []sql.Row{{`[1,"2",3]`}},
				},
				{
					Query:    `SELECT json_build_array(1, 'x', true, NULL, 1.50, ARRAY['a','<b>'], DATE '2024-02-29')::text;`,
					Expected: []sql.Row{{`[1, "x", true, null, 1.50, ["a","<b>"], "2024-02-29"]`}},
				},
				{
					Query:            `SELECT json_build_array();`,
					ExpectedColNames: []string{"json_build_array"},
					Expected:         []sql.Row{{`[]`}},
				},
			},
		},
		{
			Name: "json_build_object",
			SetUpScript: []string{
				`CREATE TABLE build_test (id INT8 PRIMARY KEY, name TEXT, active BOOL, price NUMERIC(10,2), created TIMESTAMP, doc JSONB);`,
				`INSERT INTO build_test VALUES (9007199254740993, 'a "b" <c>', true, 10.50, '2024-01-02 03:04:05', '{"z": 1, "k": [1, 2]}'), (2, NULL, NULL, NULL, NULL, NULL);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT json_build_object('a', 2, 'b', 4);`,
					ExpectedColNames: []string{"json_build_object"},
					Expected:         []sql.Row{{`{"a":2,"b":4}`}},
				},
				{
					Query:       `SELECT json_build_object('a', 2, 'b');`,
					ExpectedErr: "even number",
				},
				{
					Query:            `SELECT json_build_object(1, 2, 'b', 3);`,
					ExpectedColNames: []string{"json_build_object"},
					Expected:         []sql.Row{{`{"1":2,"b":3}`}},
				},
				{
					Query: `SELECT json_build_object('name', name, 'id', id, 'active', active, 'price', price, 'created', created, 'doc', doc)::text FROM build_test ORDER BY id;`,
					Expected: []sql.Row{
						{`{"name" : null, "id" : 2, "active" : null, "price" : null, "created" : null, "doc" : null}`},
						{`{"name" : "a \"b\" <c>", "id" : 9007199254740993, "active" : true, "price" : 10.50, "created" : "2024-01-02T03:04:05", "doc" : {"k": [1, 2], "z": 1}}`},
					},
				},
				{
					Query: `SELECT jsonb_build_object('name', name, 'id', id, 'active', active, 'price', price, 'created', created, 'doc', doc)::text FROM build_test ORDER BY id;`,
					Expected: []sql.Row{
						{`{"id": 2, "doc": null, "name": null, "price": null, "active": null, "created": null}`},
						{`{"id": 9007199254740993, "doc": {"k": [1, 2], "z": 1}, "name": "a \"b\" <c>", "price": 10.50, "active": true, "created": "2024-01-02T03:04:05"}`},
					},
				},
				{
					Query:    `SELECT json_build_object(true, 1, 1.50, 2, DATE '2024-02-29', 3)::text;`,
					Expected: []sql.Row{{`{"true" : 1, "1.50" : 2, "2024-02-29" : 3}`}},
				},
				{
					Query:       `SELECT json_build_object(NULL, 2);`,
					ExpectedErr: "argument 1 cannot be null",
				},
				{
					Query:       `SELECT json_build_object('a', 1, ARRAY[1, 2], 2);`,
					ExpectedErr: "key value must be scalar, not array, composite, or json",
				},
			},
		},
		{
			Name: "jsonb_build_array",
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT jsonb_build_array(1, 2, 3);`,
					ExpectedColNames: []string{"jsonb_build_array"},
					Expected:         []sql.Row{{`[1, 2, 3]`}},
				},
				{
					Query:            `SELECT jsonb_build_array(1, '2', 3);`,
					ExpectedColNames: []string{"jsonb_build_array"},
					Expected:         []sql.Row{{`[1, "2", 3]`}},
				},
				{
					Query:    `SELECT jsonb_build_array(1, 'x', true, NULL, 1.50, ARRAY['a','<b>'], DATE '2024-02-29')::text;`,
					Expected: []sql.Row{{`[1, "x", true, null, 1.50, ["a", "<b>"], "2024-02-29"]`}},
				},
				{
					Query:            `SELECT jsonb_build_array();`,
					ExpectedColNames: []string{"jsonb_build_array"},
					Expected:         []sql.Row{{`[]`}},
				},
			},
		},
		{
			Name: "jsonb_build_object",
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT jsonb_build_object('a', 2, 'b', 4);`,
					ExpectedColNames: []string{"jsonb_build_object"},
					Expected:         []sql.Row{{`{"a": 2, "b": 4}`}},
				},
				{
					Query:       `SELECT jsonb_build_object('a', 2, 'b');`,
					ExpectedErr: "even number",
				},
				{
					Query:            `SELECT jsonb_build_object(1, 2, 'b', 3);`,
					ExpectedColNames: []string{"jsonb_build_object"},
					Expected:         []sql.Row{{`{"1": 2, "b": 3}`}},
				},
			},
		},
		{
			Name: "json_build functions with mixed argument types",
			SetUpScript: []string{
				`SET TIME ZONE 'UTC';`,
				`CREATE TABLE people (id INT PRIMARY KEY, name TEXT, n NUMERIC(10,2), ts TIMESTAMP, d DATE, jb JSONB, arr INT[], b BOOL, vc VARCHAR(10));`,
				`INSERT INTO people VALUES (1, 'ann', 12.50, '2024-01-02 03:04:05', '2024-01-02', '{"b":1,"a":2}', '{1,2}', true, 'v<&>'), (2, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL);`,
				`CREATE TABLE docs (pk INT PRIMARY KEY, v JSONB);`,
				`INSERT INTO docs SELECT id, jsonb_build_object('id', id, 'price', n, 'half', 1.5, 'float', 2.5::float8, 'name', name) FROM people;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT json_build_object('id', id, 'name', name)::text FROM people ORDER BY id;`,
					Expected: []sql.Row{{`{"id" : 1, "name" : "ann"}`}, {`{"id" : 2, "name" : null}`}},
				},
				{
					Query:    `SELECT jsonb_build_object('id', id, 'name', name)::text FROM people ORDER BY id;`,
					Expected: []sql.Row{{`{"id": 1, "name": "ann"}`}, {`{"id": 2, "name": null}`}},
				},
				{
					Query:    `SELECT json_build_array(id, name, n, ts, d, jb, arr, b, vc)::text FROM people WHERE id = 1;`,
					Expected: []sql.Row{{`[1, "ann", 12.50, "2024-01-02T03:04:05", "2024-01-02", {"a": 2, "b": 1}, [1,2], true, "v<&>"]`}},
				},
				{
					Query:    `SELECT jsonb_build_array(id, name, n, ts, d, jb, arr, b, vc)::text FROM people WHERE id = 1;`,
					Expected: []sql.Row{{`[1, "ann", 12.50, "2024-01-02T03:04:05", "2024-01-02", {"a": 2, "b": 1}, [1, 2], true, "v<&>"]`}},
				},
				{
					Query:    `SELECT json_build_object('z', 1, 'a', 'x', 'z', true, 'n', NULL)::text;`,
					Expected: []sql.Row{{`{"z" : 1, "a" : "x", "z" : true, "n" : null}`}},
				},
				{
					Query:    `SELECT jsonb_build_object('z', 1, 'a', 'x', 'z', true, 'n', NULL)::text;`,
					Expected: []sql.Row{{`{"a": "x", "n": null, "z": true}`}},
				},
				{
					Query:    `SELECT json_build_object(true, 1, 2.50, 'x', '2024-01-02'::date, 3)::text;`,
					Expected: []sql.Row{{`{"true" : 1, "2.50" : "x", "2024-01-02" : 3}`}},
				},
				{
					Query:    `SELECT jsonb_build_array('a', 9007199254740993, 12345678901234567890.123, 1.10)::text;`,
					Expected: []sql.Row{{`["a", 9007199254740993, 12345678901234567890.123, 1.10]`}},
				},
				{
					Query:    `SELECT json_build_array(NULL, 1, interval '1 day', time '01:02')::text;`,
					Expected: []sql.Row{{`[null, 1, "1 day", "01:02:00"]`}},
				},
				{
					Query:    `SELECT json_build_object()::text, jsonb_build_object()::text;`,
					Expected: []sql.Row{{`{}`, `{}`}},
				},
				{
					// TODO: numbers read from storage lose their scale, so Postgres returns 12.50 for the price
					Query:    `SELECT jsonb_typeof(v->'price'), jsonb_typeof(v->'half'), jsonb_typeof(v->'float'), v::text FROM docs WHERE pk = 1;`,
					Expected: []sql.Row{{`number`, `number`, `number`, `{"id": 1, "half": 1.5, "name": "ann", "float": 2.5, "price": 12.5}`}},
				},
				{
					Query:       `SELECT json_build_object(name, id) FROM people;`,
					ExpectedErr: "argument 1 cannot be null",
				},
				{
					Query:       `SELECT jsonb_build_object('a', 1, NULL, 1);`,
					ExpectedErr: "argument 3: key must not be null",
				},
				{
					Query:       `SELECT json_build_object('{a}'::text[], 1);`,
					ExpectedErr: "key value must be scalar, not array, composite, or json",
				},
				{
					Query:       `SELECT json_build_object('{}'::json, 1);`,
					ExpectedErr: "key value must be scalar, not array, composite, or json",
				},
				{
					Query:       `SELECT json_build_object(ROW(1), 1);`,
					ExpectedErr: "key value must be scalar, not array, composite, or json",
				},
				{
					Query:    `SELECT to_json('<a>&'::text)::text, array_to_json(ARRAY['<a>&'])::text, row_to_json(ROW('<a>&'))::text;`,
					Expected: []sql.Row{{`"<a>&"`, `["<a>&"]`, `{"f1":"<a>&"}`}},
				},
			},
		},
		{
			Name: "to_json",
			SetUpScript: []string{
				`SET TIME ZONE 'UTC'`,
				`SET DateStyle = 'SQL, MDY'`,
				`CREATE TABLE to_json_test (id int4, label text)`,
				`INSERT INTO to_json_test VALUES (7, 'named')`,
				`CREATE DOMAIN to_json_int_domain AS int4`,
				`CREATE DOMAIN to_json_oid_domain AS oid`,
				`CREATE DOMAIN to_json_json_domain AS json`,
				`CREATE DOMAIN to_json_int_array_domain AS int4[]`,
				`CREATE TYPE to_json_named_record AS (id int4, label text)`,
				`CREATE DOMAIN to_json_named_record_domain AS to_json_named_record`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT to_json(E'quote " slash \\ newline\n'::text)`,
					Expected: []sql.Row{{`"quote \" slash \\ newline\n"`}},
				},
				{
					Query:    `SELECT to_json('<a> & b'::text), to_json(ARRAY['<a> & b'])`,
					Expected: []sql.Row{{`"<a> & b"`, `["<a> & b"]`}},
				},
				{
					Query:    `SELECT to_json(42::int4)`,
					Expected: []sql.Row{{"42"}},
				},
				{
					Query:    `SELECT pg_typeof(to_json(42)), pg_typeof(array_to_json(ARRAY[1])), pg_typeof(row_to_json(ROW(1)))`,
					Expected: []sql.Row{{"json", "json", "json"}},
				},
				{
					Query:    `SELECT to_json(123.450::numeric)`,
					Expected: []sql.Row{{"123.450"}},
				},
				{
					Query:    `SELECT to_json('NaN'::numeric), to_json('Infinity'::numeric), to_json('-Infinity'::numeric)`,
					Expected: []sql.Row{{`"NaN"`, `"Infinity"`, `"-Infinity"`}},
				},
				{
					Query:    `SELECT to_json(1.25::float8), to_json('NaN'::float8), to_json('Infinity'::float8), to_json('-Infinity'::float8)`,
					Expected: []sql.Row{{"1.25", `"NaN"`, `"Infinity"`, `"-Infinity"`}},
				},
				{
					Query:    `SELECT to_json(1e20::float8), to_json(1e-7::float8)`,
					Expected: []sql.Row{{"1e+20", "1e-07"}},
				},
				{
					Query:    `SELECT to_json(true)`,
					Expected: []sql.Row{{"true"}},
				},
				{
					Query:    `SELECT to_json(DATE '2024-02-29')`,
					Expected: []sql.Row{{`"2024-02-29"`}},
				},
				{
					Query:    `SELECT to_json(TIMESTAMP '2024-02-29 12:34:56.123456')`,
					Expected: []sql.Row{{`"2024-02-29T12:34:56.123456"`}},
				},
				{
					Query:    `SELECT to_json(TIMESTAMPTZ '2024-02-29 12:34:56.123456+05:30')`,
					Expected: []sql.Row{{`"2024-02-29T07:04:56.123456+00:00"`}},
				},
				{
					Query:    `SELECT to_json(DATE '0001-01-01 BC'), to_json(TIMESTAMP '0001-01-01 12:34:56.123456 BC'), to_json(TIMESTAMPTZ '0001-01-01 12:34:56.123456+00 BC')`,
					Expected: []sql.Row{{`"0001-01-01 BC"`, `"0001-01-01T12:34:56.123456 BC"`, `"0001-01-01T12:34:56.123456+00:00 BC"`}},
				},
				{
					Query:    `SELECT to_json('550e8400-e29b-41d4-a716-446655440000'::uuid)`,
					Expected: []sql.Row{{`"550e8400-e29b-41d4-a716-446655440000"`}},
				},
				{
					Query:    `SELECT to_json(23::oid), to_json('pg_class'::regclass), to_json('42'::xid)`,
					Expected: []sql.Row{{`"23"`, `"pg_class"`, `"42"`}},
				},
				{
					Query:    `SELECT to_json(7::to_json_int_domain), to_json(23::to_json_oid_domain)`,
					Expected: []sql.Row{{"7", `"23"`}},
				},
				{
					Query:    `SELECT to_json(ARRAY[1, NULL, 3]::to_json_int_array_domain)`,
					Expected: []sql.Row{{`[1,null,3]`}},
				},
				{
					Query:    `SELECT to_json((ROW(7, 'named')::to_json_named_record)::to_json_named_record_domain)`,
					Expected: []sql.Row{{`{"id":7,"label":"named"}`}},
				},
				{
					Query:    `SELECT to_json('{"b": 2, "a":1}'::json), to_json('{"b": 2, "a":1}'::jsonb)`,
					Expected: []sql.Row{{`{"b": 2, "a":1}`, `{"a": 1, "b": 2}`}},
				},
				{
					Query:    `SELECT to_json('{"b": 2, "a":1}'::to_json_json_domain)`,
					Expected: []sql.Row{{`{"b": 2, "a":1}`}},
				},
				{
					Query:    `SELECT to_json(E'\\x00ff'::bytea), to_json(INTERVAL '1 day 02:03:04.5')`,
					Expected: []sql.Row{{`"\\x00ff"`, `"1 day 02:03:04.5"`}},
				},
				{
					Query:    `SELECT to_json(ARRAY[1, NULL, 3]::int4[])`,
					Expected: []sql.Row{{`[1,null,3]`}},
				},
				{
					Query:    `SELECT to_json(ROW(1, 'x'::text, NULL::bool))`,
					Expected: []sql.Row{{`{"f1":1,"f2":"x","f3":null}`}},
				},
				{
					Query:    `SELECT to_json(t) FROM to_json_test t`,
					Expected: []sql.Row{{`{"id":7,"label":"named"}`}},
				},
				{
					Query:    `SELECT to_json(NULL::text)`,
					Expected: []sql.Row{{nil}},
				},
			},
		},
		{
			Name: "row_to_json anonymous row",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT row_to_json(row(1, 'foo'))`,
					Expected: []sql.Row{{`{"f1":1,"f2":"foo"}`}},
				},
				{
					Query:    `SELECT row_to_json(row(1, true, null))`,
					Expected: []sql.Row{{`{"f1":1,"f2":true,"f3":null}`}},
				},
				{
					Query:    `SELECT row_to_json(row(1, 2, 3), false)`,
					Expected: []sql.Row{{`{"f1":1,"f2":2,"f3":3}`}},
				},
				{

					Query:    `SELECT row_to_json(row(1, 2, 3), true)`,
					Expected: []sql.Row{{`{"f1":1,` + "\n " + `"f2":2,` + "\n " + `"f3":3}`}},
				},
			},
		},
		{
			Name: "row_to_json named columns",
			SetUpScript: []string{
				`CREATE TABLE rtj_test (id int4, name text)`,
				`INSERT INTO rtj_test VALUES (1, 'Alice'), (2, 'Bob')`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT row_to_json(t) FROM rtj_test t ORDER BY id`,
					Expected: []sql.Row{{`{"id":1,"name":"Alice"}`}, {`{"id":2,"name":"Bob"}`}},
				},
				{
					Query:    `SELECT row_to_json(t.*) FROM rtj_test t ORDER BY id`,
					Expected: []sql.Row{{`{"id":1,"name":"Alice"}`}, {`{"id":2,"name":"Bob"}`}},
				},
				{
					Skip:     true, // TODO: table alias as type
					Query:    `SELECT row_to_json(d.*) FROM (SELECT * FROM rtj_test) d ORDER BY id`,
					Expected: []sql.Row{{`{"id":1,"name":"Alice"}`}, {`{"id":2,"name":"Bob"}`}},
				},
			},
		},
	})
}

func TestArrayFunctions(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "unnest",
			SetUpScript: []string{
				`CREATE TABLE testing (id INT primary key, val1 smallint[]);`,
				`INSERT INTO testing VALUES (1, '{}'), (2, '{1}'), (3, '{1, 2}');`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT unnest(val1) FROM testing WHERE id=1;`,
					ExpectedColNames: []string{"unnest"},
					Expected:         []sql.Row{},
				},
				{
					Query:            `SELECT unnest(val1) FROM testing WHERE id=2;`,
					ExpectedColNames: []string{"unnest"},
					Expected:         []sql.Row{{1}},
				},
				{
					Query:    `SELECT unnest(val1) FROM testing WHERE id=3;`,
					Expected: []sql.Row{{1}, {2}},
				},
				{
					Skip:     true, // TODO: fix for this in gms breaks regression test
					Query:    `select * from unnest(array[1,2,3]);`,
					Expected: []sql.Row{{1}, {2}, {3}},
				},
				{
					Query:            `SELECT * FROM unnest(ARRAY[1, 2]::integer[], ARRAY[3, 4]::integer[]);`,
					ExpectedColNames: []string{"unnest", "unnest"},
					Expected:         []sql.Row{{1, 3}, {2, 4}},
				},
				{
					Query:    `SELECT * FROM unnest(ARRAY[1, 2, 3], ARRAY['a', 'b']::text[]);`,
					Expected: []sql.Row{{1, "a"}, {2, "b"}, {3, nil}},
				},
				{
					Query:    `SELECT * FROM unnest(ARRAY[]::int[], ARRAY['a']);`,
					Expected: []sql.Row{{nil, "a"}},
				},
				{
					Query:    `SELECT * FROM unnest(NULL::int[], ARRAY['a']);`,
					Expected: []sql.Row{{nil, "a"}},
				},
				{
					Query:            `SELECT a, b FROM unnest(ARRAY[1, 2], ARRAY['a', 'b']) AS t(a, b);`,
					ExpectedColNames: []string{"a", "b"},
					Expected:         []sql.Row{{1, "a"}, {2, "b"}},
				},
				{
					Query:    `SELECT * FROM unnest(ARRAY[1, 2], ARRAY['a', 'b'], ARRAY[true, false]);`,
					Expected: []sql.Row{{1, "a", "t"}, {2, "b", "f"}},
				},
				{
					Query:    `SELECT * FROM (SELECT 1) s, unnest(ARRAY[1, 2], ARRAY['a', 'b']);`,
					Expected: []sql.Row{{1, 1, "a"}, {1, 2, "b"}},
				},
				{
					Query:    `SELECT id, a, b FROM testing, unnest(val1, ARRAY['x', 'y', 'z']) AS t(a, b) ORDER BY id, b;`,
					Expected: []sql.Row{{1, nil, "x"}, {1, nil, "y"}, {1, nil, "z"}, {2, 1, "x"}, {2, nil, "y"}, {2, nil, "z"}, {3, 1, "x"}, {3, 2, "y"}, {3, nil, "z"}},
				},
				{
					Query:       `SELECT * FROM unnest(ARRAY[1, 2], 5);`,
					ExpectedErr: "function pg_catalog.unnest(integer) does not exist",
				},
				{
					Query:    `SELECT t.* FROM unnest(ARRAY[1, 2], ARRAY['a', 'b']) t;`,
					Expected: []sql.Row{{1, "a"}, {2, "b"}},
				},
				{
					Query:       `SELECT unnest(ARRAY[1, 2], ARRAY[3, 4]);`,
					ExpectedErr: "function unnest(integer[], integer[]) does not exist",
				},
				{
					Query:            `SELECT * FROM unnest(ARRAY[1, 2], ARRAY['a', 'b']) WITH ORDINALITY;`,
					ExpectedColNames: []string{"unnest", "unnest", "ordinality"},
					Expected:         []sql.Row{{1, "a", 1}, {2, "b", 2}},
				},
				{
					Query:            `SELECT * FROM unnest(ARRAY[1, 2], ARRAY['a', 'b']) WITH ORDINALITY AS t(x, y, n);`,
					ExpectedColNames: []string{"x", "y", "n"},
					Expected:         []sql.Row{{1, "a", 1}, {2, "b", 2}},
				},
				{
					Query:    `SELECT id, a, b, n FROM testing, unnest(val1, ARRAY['x', 'y']) WITH ORDINALITY AS t(a, b, n) ORDER BY id, n;`,
					Expected: []sql.Row{{1, nil, "x", 1}, {1, nil, "y", 2}, {2, 1, "x", 1}, {2, nil, "y", 2}, {3, 1, "x", 1}, {3, 2, "y", 2}},
				},
			},
		},
		{
			Name:        "array_to_json",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT array_to_json(ARRAY[1, 2, 3])`,
					Expected: []sql.Row{{"[1,2,3]"}},
				},
				{
					Query:    `SELECT array_to_json(ARRAY [jsonb '{"a":1}', jsonb '{"b":[2,3]}']);`,
					Expected: []sql.Row{{`[{"a":1},{"b":[2,3]}]`}},
				},
				{
					Query:    `SELECT array_to_json(ARRAY[1.5, 2.5]::float8[])`,
					Expected: []sql.Row{{"[1.5,2.5]"}},
				},
				{
					Query:    `SELECT array_to_json(ARRAY[1e20::float8, 1e-7::float8])`,
					Expected: []sql.Row{{"[1e+20,1e-07]"}},
				},
				{
					Query:    `SELECT array_to_json(ARRAY[true, false])`,
					Expected: []sql.Row{{"[true,false]"}},
				},
				{
					Query:    `SELECT array_to_json(ARRAY[DATE '2024-02-29', DATE '2025-01-01'])`,
					Expected: []sql.Row{{`["2024-02-29","2025-01-01"]`}},
				},
				{
					Query:    `SELECT array_to_json(ARRAY['a', 'b', 'c'])`,
					Expected: []sql.Row{{`["a","b","c"]`}},
				},
				{
					Query:    `SELECT array_to_json(ARRAY[1, NULL, 3])`,
					Expected: []sql.Row{{"[1,null,3]"}},
				},
				{
					Skip:     true, // TODO: https://github.com/dolthub/doltgresql/issues/3183
					Query:    `SELECT array_to_json('{{1,2},{3,4}}'::int[])`,
					Expected: []sql.Row{{"[[1,2],[3,4]]"}},
				},
				{
					Query:    `SELECT array_to_json(ARRAY[1, 2, 3], false);`,
					Expected: []sql.Row{{"[1,2,3]"}},
				},
				{
					Query:    `SELECT array_to_json(ARRAY[1, 2, 3], true)`,
					Expected: []sql.Row{{"[1,\n 2,\n 3]"}},
				},
			},
		},
		{
			Name:        "array_to_string",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT array_to_string(ARRAY[1, 2, 3, NULL, 5], ',', '*')`,
					Expected: []sql.Row{{"1,2,3,*,5"}},
				},
				{
					Query:    `SELECT array_to_string(ARRAY[1, 2, 3, NULL, 5], ',')`,
					Expected: []sql.Row{{"1,2,3,5"}},
				},
				{
					Query:    `SELECT array_to_string(ARRAY[37.89, 1.2], '_');`,
					Expected: []sql.Row{{"37.89_1.2"}},
				},
				{
					Skip:     true, // TODO: we currently return "37_1"
					Query:    `SELECT array_to_string(ARRAY[37.89::int4, 1.2::int4], '_');`,
					Expected: []sql.Row{{"38_1"}},
				},
			},
		},
		{
			// https://github.com/dolthub/doltgresql/issues/3108
			Name: "array_to_string on vector types (int2vector, oidvector)",
			SetUpScript: []string{
				`CREATE TABLE vectest (pk INT PRIMARY KEY, a INT, b INT);`,
				`CREATE INDEX vectest_ab ON vectest (a, b);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT array_to_string(indkey, ',') FROM pg_index WHERE indexrelid = 'vectest_ab'::regclass;`,
					Expected: []sql.Row{{"2,3"}},
				},
				{
					Query:    `SELECT array_to_string(indkey, ',') FROM pg_index WHERE indexrelid = 'vectest_pkey'::regclass;`,
					Expected: []sql.Row{{"1"}},
				},
				{
					Query:    `SELECT array_to_string(indclass, ',') FROM pg_index WHERE indexrelid = 'vectest_ab'::regclass;`,
					Expected: []sql.Row{{"15009,15009"}},
				},
			},
		},
		{
			Name: "string_to_array",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT string_to_array('a,b,c', ',');`,
					Expected: []sql.Row{{"{a,b,c}"}},
				},
				{
					Query:    `SELECT string_to_array('xx~^~yy~^~zz', '~^~', 'yy');`,
					Expected: []sql.Row{{"{xx,NULL,zz}"}},
				},
				{
					// NULL delimiter splits into individual characters
					Query:    `SELECT string_to_array('abc', NULL);`,
					Expected: []sql.Row{{"{a,b,c}"}},
				},
				{
					Query:    `SELECT string_to_array('abc', NULL, 'b');`,
					Expected: []sql.Row{{"{a,NULL,c}"}},
				},
				{
					// empty delimiter returns the whole string as a single element
					Query:    `SELECT string_to_array('abc', '');`,
					Expected: []sql.Row{{"{abc}"}},
				},
				{
					// empty input string returns an empty array
					Query:    `SELECT string_to_array('', ',');`,
					Expected: []sql.Row{{"{}"}},
				},
				{
					Query:    `SELECT string_to_array('', NULL);`,
					Expected: []sql.Row{{"{}"}},
				},
				{
					// NULL input string returns NULL
					Query:    `SELECT string_to_array(NULL, ',');`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT string_to_array(NULL, ',', 'a');`,
					Expected: []sql.Row{{nil}},
				},
				{
					// NULL null_string performs no NULL substitution
					Query:    `SELECT string_to_array('a,b,c', ',', NULL);`,
					Expected: []sql.Row{{"{a,b,c}"}},
				},
				{
					// delimiters at the edges produce empty-string fields
					Query:    `SELECT string_to_array(',a,,b,', ',');`,
					Expected: []sql.Row{{`{"",a,"",b,""}`}},
				},
				{
					// empty null_string maps empty fields to NULL
					Query:    `SELECT string_to_array(',a,', ',', '');`,
					Expected: []sql.Row{{"{NULL,a,NULL}"}},
				},
				{
					// result can be cast to other array types
					Query:    `SELECT string_to_array('1,2,3', ',')::int4[];`,
					Expected: []sql.Row{{"{1,2,3}"}},
				},
				{
					Query:    `SELECT array_length(string_to_array('a,b,c', ','), 1);`,
					Expected: []sql.Row{{int32(3)}},
				},
			},
		},
		{
			Name: "array_upper",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `select array_upper(ARRAY[1,2,3,4], 1);`,
					Expected: []sql.Row{{4}},
				},
				{
					Skip:     true, // TODO: multi-dimensional is not supported yet
					Query:    `select array_upper(ARRAY[1,2,3,4], 2);`,
					Expected: []sql.Row{{nil}},
				},
			},
		},
		{
			Name: "array_cat",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `select array_cat(ARRAY[1,2,3], ARRAY[4,5]);`,
					Expected: []sql.Row{{"{1,2,3,4,5}"}},
				},
				{
					Query:    `select array_cat(NULL, ARRAY[4,5]);`,
					Expected: []sql.Row{{"{4,5}"}},
				},
				{
					Query:    `select array_cat(ARRAY[1,2,3], NULL);`,
					Expected: []sql.Row{{"{1,2,3}"}},
				},
				{
					Query:    `select array_cat(NULL, NULL);`,
					Expected: []sql.Row{{nil}},
				},
			},
		},
		{
			Name: "array_length",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `select array_length(ARRAY[1,2,3,4,5], 1);`,
					Expected: []sql.Row{{5}},
				},
			},
		},
		{
			Name: "array_position and array_positions",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT array_position(ARRAY[1,2,3,4,5], 4);`,
					Expected: []sql.Row{{4}},
				},
				{
					Query:    `SELECT array_position(ARRAY[1,4,2,3,4,5,4], 4, 3);`,
					Expected: []sql.Row{{5}},
				},
				{
					Query:    `select array_position(NULL, 1);`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `select array_position(ARRAY[1,4,2,3,4,5,4], NULL);`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `select array_position(NULL, NULL);`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT array_positions(ARRAY[1,2,3,4,5,6,1,2,3,4,5,6], 4);`,
					Expected: []sql.Row{{"{4,10}"}},
				},
				{
					Query:    `select array_positions(NULL, 1);`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `select array_positions(ARRAY[1,4,2,3,4,5,4], NULL);`,
					Expected: []sql.Row{{"{}"}},
				},
				{
					Query:    `select array_positions(NULL, NULL);`,
					Expected: []sql.Row{{nil}},
				},
			},
		},
		{
			Name: "array_prepend",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT array_prepend(NULL, NULL);`,
					Expected: []sql.Row{{"{NULL}"}},
				},
				{
					Query:    `SELECT array_prepend(NULL, ARRAY[6]);`,
					Expected: []sql.Row{{"{NULL,6}"}},
				},
				{
					Query:    `SELECT array_prepend(5, NULL);`,
					Expected: []sql.Row{{"{5}"}},
				},
				{
					Query:    `SELECT array_prepend(5, ARRAY[6]);`,
					Expected: []sql.Row{{"{5,6}"}},
				},
			},
		},
	})
}

// TestCardinality checks array element counts for literals, table columns, and subqueries.
func TestCardinality(t *testing.T) {
	RunScripts(t, []ScriptTest{{
		Name:        "cardinality",
		SetUpScript: []string{"CREATE TABLE array_inputs (id int PRIMARY KEY, a int[]);", "INSERT INTO array_inputs VALUES (1,ARRAY[3,NULL,1,3]),(2,ARRAY[]::int[]),(3,NULL);"},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "SELECT cardinality(ARRAY[[1,NULL],[3,4]]), cardinality(ARRAY[]::int[]), cardinality(NULL::int[]);",
				Expected: []sql.Row{{4, 0, nil}},
			},
			{Query: "SELECT cardinality(ARRAY[[[1,2]],[[3,4]]]);", Expected: []sql.Row{{4}}},
			{
				Query:    "SELECT id, cardinality(a) FROM array_inputs ORDER BY id;",
				Expected: []sql.Row{{1, 4}, {2, 0}, {3, nil}},
			},
			{
				Query:    "SELECT cardinality((SELECT a FROM array_inputs WHERE id=1));",
				Expected: []sql.Row{{4}},
			},
			{
				Query:    "SELECT cardinality(ARRAY[[[[[[NULL::int]]]]]]);",
				Expected: []sql.Row{{1}},
			},
		},
	}})
}

// TestArrayLower checks array lower bounds for literals, table columns, and subqueries.
func TestArrayLower(t *testing.T) {
	RunScripts(t, []ScriptTest{{
		Name:        "array_lower",
		SetUpScript: []string{"CREATE TABLE array_inputs (id int PRIMARY KEY, a int[]);", "INSERT INTO array_inputs VALUES (1,ARRAY[3,NULL,1,3]),(2,ARRAY[]::int[]),(3,NULL);"},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "SELECT array_lower(ARRAY[[1,2],[3,4]],1),array_lower(ARRAY[[1,2],[3,4]],2),array_lower(ARRAY[1],2);",
				Expected: []sql.Row{{1, 1, nil}},
			},
			{
				Query:    "SELECT array_lower(ARRAY[]::int[],1),array_lower(NULL::int[],1),array_lower(ARRAY[1],0),array_lower('1 2'::int2vector,1);",
				Expected: []sql.Row{{nil, nil, nil, 0}},
			},
			{
				Query:    "SELECT id, array_lower(a,1) FROM array_inputs ORDER BY id;",
				Expected: []sql.Row{{1, 1}, {2, nil}, {3, nil}},
			},
			{
				Query:    "SELECT array_lower((SELECT a FROM array_inputs WHERE id=1),NULL), array_lower(ARRAY[1],-1), array_lower('1 2'::oidvector,1);",
				Expected: []sql.Row{{nil, nil, 0}},
			},
		},
	}})
}

// TestArrayFill checks array filling and invalid dimension errors for literals, table columns, and subqueries.
func TestArrayFill(t *testing.T) {
	RunScripts(t, []ScriptTest{{
		Name:        "array_fill",
		SetUpScript: []string{"CREATE TABLE array_inputs (id int PRIMARY KEY, a int[]);", "INSERT INTO array_inputs VALUES (1,ARRAY[3,NULL,1,3]),(2,ARRAY[]::int[]),(3,NULL);"},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "SELECT array_fill(7,ARRAY[2,3]),array_fill(NULL::int,ARRAY[2,2]),array_fill('x'::varchar,ARRAY[2],ARRAY[1]);",
				Expected: []sql.Row{{"{{7,7,7},{7,7,7}}", "{{NULL,NULL},{NULL,NULL}}", "{x,x}"}},
			},
			{
				Query:    "SELECT array_fill(1,ARRAY[]::int[]),array_fill(1,ARRAY[2,0]);",
				Expected: []sql.Row{{"{}", "{}"}},
			},
			{
				Query:           "SELECT array_fill(1,ARRAY[1,1,1,1,1,1,1]);",
				ExpectedErr:     "array",
				ExpectedErrCode: "54000",
			},
			{
				Query:           "SELECT array_fill(1,ARRAY[NULL]::int[]);",
				ExpectedErr:     "cannot be null",
				ExpectedErrCode: "22004",
			},
			{
				Query:           "SELECT array_fill(1,NULL::int[]);",
				ExpectedErr:     "cannot be null",
				ExpectedErrCode: "22004",
			},
			{
				Query:           "SELECT array_fill(1,ARRAY[2],ARRAY[0]);",
				ExpectedErr:     "array",
				ExpectedErrCode: "0A000",
			},
			{
				Query:           "SELECT array_fill(1,ARRAY[[2,2]]);",
				ExpectedErr:     "array",
				ExpectedErrCode: "2202E",
			},
			{
				Query:           "SELECT array_fill(1,ARRAY[2147483647,2]);",
				ExpectedErr:     "array",
				ExpectedErrCode: "54000",
			},
			{
				Query:    "SELECT id, array_fill(id,ARRAY[cardinality(a)]) FROM array_inputs WHERE id<3 ORDER BY id;",
				Expected: []sql.Row{{1, "{1,1,1,1}"}, {2, "{}"}},
			},
			{
				Query:    "SELECT array_fill((SELECT id FROM array_inputs WHERE id=1),(SELECT ARRAY[2,1]),(SELECT ARRAY[1,1]));",
				Expected: []sql.Row{{"{{1},{1}}"}},
			},
			{
				Query:           "SELECT array_fill(1,ARRAY[2],NULL::int[]);",
				ExpectedErr:     "cannot be null",
				ExpectedErrCode: "22004",
			},
			{
				Query:           "SELECT array_fill(1,ARRAY[2],ARRAY[NULL]::int[]);",
				ExpectedErr:     "cannot be null",
				ExpectedErrCode: "22004",
			},
			{
				Query:           "SELECT array_fill(1,ARRAY[2,2],ARRAY[1]);",
				ExpectedErr:     "wrong number of array subscripts",
				ExpectedErrCode: "2202E",
			},
			{
				Query:           "SELECT array_fill(1,ARRAY[-1]);",
				ExpectedErr:     "array size exceeds",
				ExpectedErrCode: "54000",
			},
		},
	}})
}

// TestArrayRemove checks removal of matching array elements for literals, table columns, and subqueries.
func TestArrayRemove(t *testing.T) {
	RunScripts(t, []ScriptTest{{
		Name:        "array_remove",
		SetUpScript: []string{"CREATE TABLE array_inputs (id int PRIMARY KEY, a int[]);", "INSERT INTO array_inputs VALUES (1,ARRAY[3,NULL,1,3]),(2,ARRAY[]::int[]),(3,NULL);"},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "SELECT array_remove(ARRAY[1,2,1,NULL],1), array_remove(ARRAY[1,NULL,2],NULL), array_remove(NULL::int[],1);",
				Expected: []sql.Row{{"{2,NULL}", "{1,2}", nil}},
			},
			{
				Query:    "SELECT array_remove(ARRAY[1,1],1), array_remove(ARRAY[]::text[],'a');",
				Expected: []sql.Row{{"{}", "{}"}},
			},
			{
				Query:           "SELECT array_remove(ARRAY[[1,2],[3,4]],2);",
				ExpectedErr:     "removing elements",
				ExpectedErrCode: "0A000",
			},
			{
				Query:    "SELECT id, array_remove(a,3) FROM array_inputs ORDER BY id;",
				Expected: []sql.Row{{1, "{NULL,1}"}, {2, "{}"}, {3, nil}},
			},
			{
				Query:    "SELECT array_remove((SELECT a FROM array_inputs WHERE id=1),(SELECT NULL::int));",
				Expected: []sql.Row{{"{3,1,3}"}},
			},
			{
				Query:    "SELECT array_remove(ARRAY['NaN'::numeric,1,'NaN'::numeric],'NaN'::numeric),array_remove(ARRAY['a','b'],'z');",
				Expected: []sql.Row{{"{1}", "{a,b}"}},
			},
		},
	}})
}

// TestArrayReplace checks replacement of matching array elements for literals, table columns, and subqueries.
func TestArrayReplace(t *testing.T) {
	RunScripts(t, []ScriptTest{{
		Name:        "array_replace",
		SetUpScript: []string{"CREATE TABLE array_inputs (id int PRIMARY KEY, a int[]);", "INSERT INTO array_inputs VALUES (1,ARRAY[3,NULL,1,3]),(2,ARRAY[]::int[]),(3,NULL);"},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "SELECT array_replace(ARRAY[[1,NULL],[1,4]],1,9), array_replace(ARRAY[[1,NULL],[1,4]],NULL,0);",
				Expected: []sql.Row{{"{{9,NULL},{9,4}}", "{{1,0},{1,4}}"}},
			},
			{
				Query:    "SELECT array_replace(ARRAY['a','b'],'a',NULL), array_replace(NULL::int[],1,2), array_replace(ARRAY[]::int[],1,2);",
				Expected: []sql.Row{{"{NULL,b}", nil, "{}"}},
			},
			{
				Query:    "SELECT id, array_replace(a,3,NULL) FROM array_inputs ORDER BY id;",
				Expected: []sql.Row{{1, "{NULL,NULL,1,NULL}"}, {2, "{}"}, {3, nil}},
			},
			{
				Query:    "SELECT array_replace((SELECT a FROM array_inputs WHERE id=1),(SELECT NULL::int),(SELECT 2));",
				Expected: []sql.Row{{"{3,2,1,3}"}},
			},
			{
				Query:    "SELECT array_replace(ARRAY[NULL,NULL]::int[],NULL,NULL),array_replace(ARRAY[1,2],9,0);",
				Expected: []sql.Row{{"{NULL,NULL}", "{1,2}"}},
			},
		},
	}})
}

// TestTrimArray checks trimming of the first array dimension for literals, table columns, and subqueries.
func TestTrimArray(t *testing.T) {
	RunScripts(t, []ScriptTest{{
		Name:        "trim_array",
		SetUpScript: []string{"CREATE TABLE array_inputs (id int PRIMARY KEY, a int[]);", "INSERT INTO array_inputs VALUES (1,ARRAY[3,NULL,1,3]),(2,ARRAY[]::int[]),(3,NULL);"},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "SELECT trim_array(ARRAY[[1,2],[3,4],[5,6]],1), trim_array(ARRAY[1,2],2), trim_array(NULL::int[],1);",
				Expected: []sql.Row{{"{{1,2},{3,4}}", "{}", nil}},
			},
			{
				Query:    "SELECT trim_array(ARRAY[]::int[],0);",
				Expected: []sql.Row{{"{}"}},
			},
			{
				Query:           "SELECT trim_array(ARRAY[[1,2],[3,4]],3);",
				ExpectedErr:     "number of elements",
				ExpectedErrCode: "2202E",
			},
			{
				Query:           "SELECT trim_array(ARRAY[1],-1);",
				ExpectedErr:     "number of elements",
				ExpectedErrCode: "2202E",
			},
			{
				Query:    "SELECT id, trim_array(a,0) FROM array_inputs ORDER BY id;",
				Expected: []sql.Row{{1, "{3,NULL,1,3}"}, {2, "{}"}, {3, nil}},
			},
			{
				Query:    "SELECT trim_array((SELECT a FROM array_inputs WHERE id=1),(SELECT 2));",
				Expected: []sql.Row{{"{3,NULL}"}},
			},
			{
				Query:    "SELECT trim_array(ARRAY[1],NULL),trim_array(ARRAY[[1,2],[3,4]],2);",
				Expected: []sql.Row{{nil, "{}"}},
			},
		},
	}})
}

// TestArrayReverse checks reversal of the first array dimension for literals, table columns, and subqueries.
func TestArrayReverse(t *testing.T) {
	RunScripts(t, []ScriptTest{{
		Name:        "array_reverse",
		SetUpScript: []string{"CREATE TABLE array_inputs (id int PRIMARY KEY, a int[]);", "INSERT INTO array_inputs VALUES (1,ARRAY[3,NULL,1,3]),(2,ARRAY[]::int[]),(3,NULL);"},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "SELECT array_reverse(ARRAY[[2,4],[3,1],[1,9]]), array_reverse(ARRAY[1,NULL,2]);",
				Expected: []sql.Row{{"{{1,9},{3,1},{2,4}}", "{2,NULL,1}"}},
			},
			{
				Query:    "SELECT array_reverse(ARRAY[]::int[]),array_reverse(NULL::int[]);",
				Expected: []sql.Row{{"{}", nil}},
			},
			{
				Query:    "SELECT id, array_reverse(a) FROM array_inputs ORDER BY id;",
				Expected: []sql.Row{{1, "{3,1,NULL,3}"}, {2, "{}"}, {3, nil}},
			},
			{
				Query:    "SELECT array_reverse((SELECT a FROM array_inputs WHERE id=1));",
				Expected: []sql.Row{{"{3,1,NULL,3}"}},
			},
			{
				Query:    "SELECT array_reverse(ARRAY[NULL]::int[]),array_reverse(ARRAY[[[1,2]],[[3,4]]]);",
				Expected: []sql.Row{{"{NULL}", "{{{3,4}},{{1,2}}}"}},
			},
		},
	}})
}

// TestArraySort checks array ordering and null placement for literals, table columns, and subqueries.
func TestArraySort(t *testing.T) {
	RunScripts(t, []ScriptTest{{
		Name:        "array_sort",
		SetUpScript: []string{"CREATE TABLE array_inputs (id int PRIMARY KEY, a int[]);", "INSERT INTO array_inputs VALUES (1,ARRAY[3,NULL,1,3]),(2,ARRAY[]::int[]),(3,NULL);"},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "SELECT array_sort(ARRAY[[2,4],[3,1],[1,9]]), array_sort(ARRAY[3,NULL,1,2]);",
				Expected: []sql.Row{{"{{1,9},{2,4},{3,1}}", "{1,2,3,NULL}"}},
			},
			{
				Query:    "SELECT array_sort(ARRAY[3,NULL,1],true), array_sort(ARRAY[3,NULL,1],true,false), array_sort(ARRAY[3,NULL,1],false,true);",
				Expected: []sql.Row{{"{NULL,3,1}", "{3,1,NULL}", "{NULL,1,3}"}},
			},
			{
				Query:    "SELECT array_sort(ARRAY[[1,NULL],[1,2],[NULL,1]]), array_sort(ARRAY[]::int[]), array_sort(NULL::int[]);",
				Expected: []sql.Row{{"{{1,2},{1,NULL},{NULL,1}}", "{}", nil}},
			},
			{
				Query:    "SELECT array_sort(ARRAY['z','a','m']),array_sort(ARRAY[1],NULL);",
				Expected: []sql.Row{{"{a,m,z}", nil}},
			},
			{
				Query:    "SELECT id, array_sort(a),array_sort(a,true),array_sort(a,true,false) FROM array_inputs ORDER BY id;",
				Expected: []sql.Row{{1, "{1,3,3,NULL}", "{NULL,3,3,1}", "{3,3,1,NULL}"}, {2, "{}", "{}", "{}"}, {3, nil, nil, nil}},
			},
			{
				Query:    "SELECT array_sort((SELECT a FROM array_inputs WHERE id=1)),array_sort((SELECT a FROM array_inputs WHERE id=1),false),array_sort((SELECT a FROM array_inputs WHERE id=1),false,true);",
				Expected: []sql.Row{{"{1,3,3,NULL}", "{1,3,3,NULL}", "{NULL,1,3,3}"}},
			},
			{
				Query:    "SELECT array_sort(ARRAY[[1,NULL],[1,NULL],[1,2]],true,false),array_sort(ARRAY[1],false,NULL),array_sort(ARRAY[NULL,NULL]::int[]);",
				Expected: []sql.Row{{"{{1,NULL},{1,NULL},{1,2}}", nil, "{NULL,NULL}"}},
			},
		},
	}})
}

// TestArrayContains checks array containment for literals, table columns, and subqueries.
func TestArrayContains(t *testing.T) {
	RunScripts(t, []ScriptTest{{
		Name:        "arraycontains",
		SetUpScript: []string{"CREATE TABLE array_inputs (id int PRIMARY KEY, a int[]);", "INSERT INTO array_inputs VALUES (1,ARRAY[3,NULL,1,3]),(2,ARRAY[]::int[]),(3,NULL);"},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "SELECT ARRAY[[1,2],[3,4]] @> ARRAY[4,1],ARRAY[1] @> ARRAY[1,1],ARRAY[NULL]::int[] @> ARRAY[NULL]::int[];",
				Expected: []sql.Row{{"t", "t", "f"}},
			},
			{
				Query:    "SELECT ARRAY['red','blue']::varchar[] @> ARRAY['red']::varchar[],ARRAY[1] @> ARRAY[]::int[],NULL::int[] @> ARRAY[1];",
				Expected: []sql.Row{{"t", "t", nil}},
			},
			{
				Query:    "SELECT id, a @> ARRAY[3,3], a @> ARRAY[]::int[] FROM array_inputs ORDER BY id;",
				Expected: []sql.Row{{1, "t", "t"}, {2, "f", "t"}, {3, nil, nil}},
			},
			{
				Query:    "SELECT (SELECT a FROM array_inputs WHERE id=1) @> (SELECT ARRAY[NULL]::int[]), ARRAY[]::int[] @> ARRAY[]::int[];",
				Expected: []sql.Row{{"f", "t"}},
			},
		},
	}})
}

// TestArrayContained checks reversed array containment for literals, table columns, and subqueries.
func TestArrayContained(t *testing.T) {
	RunScripts(t, []ScriptTest{{
		Name:        "arraycontained",
		SetUpScript: []string{"CREATE TABLE array_inputs (id int PRIMARY KEY, a int[]);", "INSERT INTO array_inputs VALUES (1,ARRAY[3,NULL,1,3]),(2,ARRAY[]::int[]),(3,NULL);"},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "SELECT ARRAY[4,1] <@ ARRAY[[1,2],[3,4]],ARRAY[5] <@ ARRAY[1,2],ARRAY[]::int[] <@ ARRAY[1];",
				Expected: []sql.Row{{"t", "f", "t"}},
			},
			{
				Query:    "SELECT id, a <@ ARRAY[1,3], ARRAY[]::int[] <@ a FROM array_inputs ORDER BY id;",
				Expected: []sql.Row{{1, "f", "t"}, {2, "t", "t"}, {3, nil, nil}},
			},
			{
				Query:    "SELECT (SELECT ARRAY[3,3]) <@ (SELECT a FROM array_inputs WHERE id=1), ARRAY[NULL]::int[] <@ ARRAY[NULL]::int[];",
				Expected: []sql.Row{{"t", "f"}},
			},
		},
	}})
}

// TestArrayOverlap checks shared array elements for literals, table columns, and subqueries.
func TestArrayOverlap(t *testing.T) {
	RunScripts(t, []ScriptTest{{
		Name:        "arrayoverlap",
		SetUpScript: []string{"CREATE TABLE array_inputs (id int PRIMARY KEY, a int[]);", "INSERT INTO array_inputs VALUES (1,ARRAY[3,NULL,1,3]),(2,ARRAY[]::int[]),(3,NULL);"},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "SELECT ARRAY[[1,2],[3,4]] && ARRAY[4,9],ARRAY[1,2] && ARRAY[9],ARRAY[NULL]::int[] && ARRAY[NULL]::int[];",
				Expected: []sql.Row{{"t", "f", "f"}},
			},
			{
				Query:    "SELECT ARRAY[]::int[] && ARRAY[1],NULL::int[] && ARRAY[1],ARRAY['a']::varchar[] && ARRAY['b','a']::varchar[];",
				Expected: []sql.Row{{"f", nil, "t"}},
			},
			{
				Query:    "SELECT id, a && ARRAY[1], a && ARRAY[NULL]::int[] FROM array_inputs ORDER BY id;",
				Expected: []sql.Row{{1, "t", "f"}, {2, "f", "f"}, {3, nil, nil}},
			},
			{
				Query:    "SELECT (SELECT a FROM array_inputs WHERE id=1) && (SELECT ARRAY[9]), ARRAY[]::int[] && ARRAY[]::int[];",
				Expected: []sql.Row{{"f", "f"}},
			},
		},
	}})
}

// TestUnnestMultidimensionalArguments checks flattening and padding of array arguments for literals, table columns, and subqueries.
func TestUnnestMultidimensionalArguments(t *testing.T) {
	RunScripts(t, []ScriptTest{{
		Name:        "multi-array unnest flattens each input",
		SetUpScript: []string{"CREATE TABLE array_inputs (id int PRIMARY KEY, a int[]);", "INSERT INTO array_inputs VALUES (1,ARRAY[3,NULL,1,3]),(2,ARRAY[]::int[]),(3,NULL);"},
		Assertions: []ScriptTestAssertion{
			{Query: "SELECT unnest('1 2'::int2vector);", Expected: []sql.Row{{1}, {2}}},

			{
				Query:    "SELECT * FROM unnest(ARRAY[[1,2],[3,4]],ARRAY['a','b']::varchar[]) AS u(n,label);",
				Expected: []sql.Row{{1, "a"}, {2, "b"}, {3, nil}, {4, nil}},
			},
			{
				Query:    "SELECT * FROM unnest(NULL::int[],ARRAY[[1,2],[3,4]]) AS u(a,b);",
				Expected: []sql.Row{{nil, 1}, {nil, 2}, {nil, 3}, {nil, 4}},
			},
			{
				Query:    "SELECT id, unnest(a) FROM array_inputs ORDER BY id;",
				Expected: []sql.Row{{1, 3}, {1, nil}, {1, 1}, {1, 3}},
			},
			{
				Query:    "SELECT * FROM unnest((SELECT a FROM array_inputs WHERE id=1),(SELECT ARRAY[9,8])) AS u(a,b);",
				Expected: []sql.Row{{3, 9}, {nil, 8}, {1, nil}, {3, nil}},
			},
			{
				Query:    "SELECT * FROM unnest(ARRAY[]::int[],NULL::int[]) AS u(a,b);",
				Expected: []sql.Row{},
			},
			{
				Query:    "SELECT * FROM unnest(ARRAY[[[1,2]],[[3,4]]],ARRAY[9,8,7]) WITH ORDINALITY AS u(a,b,n);",
				Expected: []sql.Row{{1, 9, 1}, {2, 8, 2}, {3, 7, 3}, {4, nil, 4}},
			},
			{
				Query:    "SELECT * FROM unnest(ARRAY[[NULL,NULL],[NULL,NULL]]::int[],ARRAY[9]) AS u(a,b);",
				Expected: []sql.Row{{nil, 9}, {nil, nil}, {nil, nil}, {nil, nil}},
			},
			{
				Query:    "SELECT * FROM unnest(ARRAY[[1,2]],ARRAY[[3],[4],[5]]) AS u(a,b);",
				Expected: []sql.Row{{1, 3}, {2, 4}, {nil, 5}},
			},
			{
				Query:    "SELECT * FROM unnest(ARRAY[[1,2]],ARRAY[]::text[],ARRAY[true,false,true]) AS u(a,b,c);",
				Expected: []sql.Row{{1, nil, "t"}, {2, nil, "f"}, {nil, nil, "t"}},
			},
			{
				Query:    "SELECT * FROM unnest(ARRAY[[[[[[1,2]]]]]],ARRAY[9]) AS u(a,b);",
				Expected: []sql.Row{{1, 9}, {2, nil}},
			},
			{
				Query:    "SELECT * FROM unnest(ARRAY[[1,2]],NULL::int[]) WITH ORDINALITY AS u(a,b,n);",
				Expected: []sql.Row{{1, nil, 1}, {2, nil, 2}},
			},
			{
				Query:    "SELECT * FROM unnest(ARRAY[]::int[],ARRAY[[1,2]]) WITH ORDINALITY AS u(a,b,n);",
				Expected: []sql.Row{{nil, 1, 1}, {nil, 2, 2}},
			},
			{
				Query:    "SELECT * FROM unnest(ARRAY[[1,1],[1,1]],ARRAY[2,2]) AS u(a,b);",
				Expected: []sql.Row{{1, 2}, {1, 2}, {1, nil}, {1, nil}},
			},
			{
				Query:    "SELECT id,u.v,u.label,u.n FROM array_inputs,unnest(a,ARRAY[9,8]) WITH ORDINALITY AS u(v,label,n) ORDER BY id,n;",
				Expected: []sql.Row{{1, 3, 9, 1}, {1, nil, 8, 2}, {1, 1, nil, 3}, {1, 3, nil, 4}, {2, nil, 9, 1}, {2, nil, 8, 2}, {3, nil, 9, 1}, {3, nil, 8, 2}},
			},
			{
				Query:    "SELECT * FROM unnest((SELECT a FROM array_inputs WHERE id=2),ARRAY[9]) AS u(a,b);",
				Expected: []sql.Row{{nil, 9}},
			},
			{
				Query:    "SELECT * FROM unnest((SELECT a FROM array_inputs WHERE id=3),ARRAY[9]) AS u(a,b);",
				Expected: []sql.Row{{nil, 9}},
			},
			{
				Query:    "SELECT * FROM unnest((SELECT a FROM array_inputs WHERE id=99),ARRAY[9]) AS u(a,b);",
				Expected: []sql.Row{{nil, 9}},
			},
			{
				Query:    "SELECT * FROM unnest((SELECT ARRAY[[1,2],[3,4]]),(SELECT ARRAY[NULL,9]::int[])) AS u(a,b);",
				Expected: []sql.Row{{1, nil}, {2, 9}, {3, nil}, {4, nil}},
			},
			{
				Query:    "SELECT unnest((SELECT a FROM array_inputs WHERE id=1));",
				Expected: []sql.Row{{3}, {nil}, {1}, {3}},
			},
			{
				Query:    "SELECT unnest(ARRAY[[NULL,NULL],[1,NULL]]::int[]);",
				Expected: []sql.Row{{nil}, {nil}, {1}, {nil}},
			},
			{
				Query:    "SELECT * FROM unnest(ARRAY[NULL]::int[],ARRAY[NULL]::text[]) WITH ORDINALITY AS u(a,b,n);",
				Expected: []sql.Row{{nil, nil, 1}},
			},
			{
				Query:    "SELECT * FROM unnest('1 2'::oidvector,ARRAY['a']::text[]) AS u(a,b);",
				Expected: []sql.Row{{1, "a"}, {2, nil}},
			},
			{
				Query:    "SELECT * FROM unnest('1 2'::int2vector,ARRAY[9,8,7]) AS u(a,b);",
				Expected: []sql.Row{{1, 9}, {2, 8}, {nil, 7}},
			},
			{
				Query:    "SELECT * FROM unnest(ARRAY[['a',NULL],['b','c']]::text[],ARRAY[[true,false]]) AS u(a,b);",
				Expected: []sql.Row{{"a", "t"}, {nil, "f"}, {"b", nil}, {"c", nil}},
			},
		},
	}})
}

func TestSchemaVisibilityInquiryFunctions(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "pg_function_is_visible",
			SetUpScript: []string{
				"CREATE SCHEMA myschema;",
				"SET search_path TO myschema;",
				"CREATE FUNCTION myfunc(a int) RETURNS int LANGUAGE sql AS 'SELECT a + 1';",
				"CREATE PROCEDURE myproc() LANGUAGE sql AS $$ SELECT 1 $$;",
				"CREATE SCHEMA testschema;",
				"SET search_path TO testschema;",
				"CREATE FUNCTION test_func(a int) RETURNS int LANGUAGE sql AS 'SELECT a + 2';",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT pg_function_is_visible(p.oid) FROM pg_catalog.pg_proc p WHERE p.proname = 'test_func';`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT pg_function_is_visible(p.oid) FROM pg_catalog.pg_proc p WHERE p.proname = 'myfunc';`,
					Expected: []sql.Row{{"f"}},
				},
				{
					// Procedures are also subject to visibility checks
					Query:    `SELECT pg_function_is_visible(p.oid) FROM pg_catalog.pg_proc p WHERE p.proname = 'myproc';`,
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SET search_path = 'myschema';`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT pg_function_is_visible(p.oid) FROM pg_catalog.pg_proc p WHERE p.proname = 'myfunc';`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT pg_function_is_visible(p.oid) FROM pg_catalog.pg_proc p WHERE p.proname = 'myproc';`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT pg_function_is_visible(p.oid) FROM pg_catalog.pg_proc p WHERE p.proname = 'test_func';`,
					Expected: []sql.Row{{"f"}},
				},
				{
					// Built-in functions live in pg_catalog, which is always on the search path.
					// OID 31 is byteaout.
					Query:    `SELECT pg_function_is_visible(31);`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT pg_function_is_visible(22);`, // not a function OID
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT pg_function_is_visible(845743985);`, // OID does not exist
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT pg_function_is_visible(NULL);`,
					Expected: []sql.Row{{nil}},
				},
			},
		},
		{
			Name: "pg_table_is_visible",
			SetUpScript: []string{
				"CREATE SCHEMA myschema;",
				"SET search_path TO myschema;",
				"CREATE TABLE mytable (id int, name text);",
				"INSERT INTO mytable VALUES (1,'desk'), (2,'chair');",
				"CREATE VIEW myview AS SELECT name FROM mytable;",
				"CREATE SCHEMA testschema;",
				"SET search_path TO testschema;",
				`CREATE TABLE test_table (pk INT primary key, v1 INT UNIQUE);`,
				"INSERT INTO test_table VALUES (1,5), (2,7);",
				"CREATE INDEX test_index ON test_table(v1);",
				"CREATE SEQUENCE test_seq START 39;",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT c.oid, c.relname AS table_name, n.nspname AS table_schema FROM pg_catalog.pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE (n.nspname='myschema' OR n.nspname='testschema') AND left(relname, 5) <> 'dolt_' order by relname;`,
					Expected: []sql.Row{
						{3905781870, "mytable", "myschema"},
						{3983475213, "myview", "myschema"},
						{3057657334, "test_index", "testschema"},
						{1539973141, "test_seq", "testschema"},
						{1952237395, "test_table", "testschema"},
						{3508950454, "test_table_pkey", "testschema"},
						{2590613415, "test_table_v1_key", "testschema"},
					},
				},
				{
					Query:    `SHOW search_path;`,
					Expected: []sql.Row{{"testschema"}},
				},
				{
					Query:    `select pg_table_is_visible(3057657334);`, // index from testschema
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `select pg_table_is_visible(1952237395);`, // table from testschema
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `select pg_table_is_visible(1539973141);`, // sequence from testschema
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `select pg_table_is_visible(3983475213);`, // view from myschema
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SET search_path = 'myschema';`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SHOW search_path;`,
					Expected: []sql.Row{{"myschema"}},
				},
				{
					Query:    `select pg_table_is_visible(3983475213);`, // view from myschema
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `select pg_table_is_visible(3905781870);`, // table from myschema
					Expected: []sql.Row{{"t"}},
				},
			},
		},
		{
			Name: "pg_type_is_visible",
			SetUpScript: []string{
				"CREATE SCHEMA myschema;",
				"SET search_path TO myschema;",
				"CREATE DOMAIN mydomain AS text;",
				"CREATE TYPE myenum AS ENUM ('a', 'b', 'c');",
				"CREATE SCHEMA testschema;",
				"SET search_path TO testschema;",
				"CREATE DOMAIN test_domain AS int;",
				"CREATE TYPE test_enum AS ENUM ('x', 'y', 'z');",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT t.oid, t.typname, n.nspname FROM pg_catalog.pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace WHERE n.nspname='myschema' OR n.nspname='testschema' ORDER BY t.typname;`,
					Expected: []sql.Row{
						{4183151504, "_mydomain", "myschema"},
						{2179370508, "_myenum", "myschema"},
						{2560281972, "_test_domain", "testschema"},
						{2798112218, "_test_enum", "testschema"},
						{340132571, "mydomain", "myschema"},
						{1684884017, "myenum", "myschema"},
						{2272253470, "test_domain", "testschema"},
						{1117094145, "test_enum", "testschema"},
					},
				},
				{
					Query:    `SHOW search_path;`,
					Expected: []sql.Row{{"testschema"}},
				},
				{
					Query:    `SELECT pg_type_is_visible(2272253470);`, // test_domain from testschema
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT pg_type_is_visible(1117094145);`, // test_enum from testschema
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT pg_type_is_visible(340132571);`, // mydomain from myschema
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT pg_type_is_visible(1684884017);`, // myenum from myschema
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SET search_path = 'myschema';`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SHOW search_path;`,
					Expected: []sql.Row{{"myschema"}},
				},
				{
					Query:    `SELECT pg_type_is_visible(340132571);`, // mydomain from myschema
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT pg_type_is_visible(1684884017);`, // myenum from myschema
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT pg_type_is_visible(2272253470);`, // test_domain from testschema
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT pg_type_is_visible(1117094145);`, // test_enum from testschema
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT pg_type_is_visible(999999);`, // non-existent type oid
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SET search_path = 'pg_catalog';`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT pg_type_is_visible('text'::regtype::oid);`, // built-in type should be visible in pg_catalog
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT pg_type_is_visible('int4'::regtype::oid);`, // built-in type should be visible in pg_catalog
					Expected: []sql.Row{{"t"}},
				},
			},
		},
		{
			Name:        "pg_collation_is_visible",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT pg_collation_is_visible(950);`, // C
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT pg_collation_is_visible(100);`, // default
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT pg_collation_is_visible(397);`, // an operator family, not a collation
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT pg_collation_is_visible(22);`, // invalid
					Expected: []sql.Row{{"f"}},
				},
			},
		},
		{
			Name:        "pg_opclass_is_visible",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT pg_opclass_is_visible(15000);`, // btree array_ops
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT pg_opclass_is_visible(397);`, // an operator family, not an operator class
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT pg_opclass_is_visible(22);`, // invalid
					Expected: []sql.Row{{"f"}},
				},
			},
		},
		{
			Name:        "pg_opfamily_is_visible",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT pg_opfamily_is_visible(397);`, // btree array_ops
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT pg_opfamily_is_visible(15000);`, // an operator class, not an operator family
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT pg_opfamily_is_visible(22);`, // invalid
					Expected: []sql.Row{{"f"}},
				},
			},
		},
		{
			Name:        "pg_operator_is_visible",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					// TODO: built-in operators are not yet cataloged, so no OID refers to a visible operator
					Query:    `SELECT pg_operator_is_visible(22);`,
					Expected: []sql.Row{{"f"}},
				},
			},
		},
		{
			Name:        "pg_conversion_is_visible",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					// TODO: encoding conversions are not yet cataloged, so no OID refers to a visible conversion
					Query:    `SELECT pg_conversion_is_visible(22);`,
					Expected: []sql.Row{{"f"}},
				},
			},
		},
		{
			Name:        "pg_ts_config_is_visible",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT pg_ts_config_is_visible(3748);`, // simple
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT pg_ts_config_is_visible(22);`, // invalid
					Expected: []sql.Row{{"f"}},
				},
			},
		},
		{
			Name:        "pg_ts_dict_is_visible",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT pg_ts_dict_is_visible(3765);`, // simple
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT pg_ts_dict_is_visible(22);`, // invalid
					Expected: []sql.Row{{"f"}},
				},
			},
		},
		{
			Name:        "pg_ts_template_is_visible",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT pg_ts_template_is_visible(3727);`, // simple
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT pg_ts_template_is_visible(22);`, // invalid
					Expected: []sql.Row{{"f"}},
				},
			},
		},
		{
			Name:        "pg_statistics_obj_is_visible",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					// TODO: extended statistics objects are not yet supported, so no OID refers to a visible one
					Query:    `SELECT pg_statistics_obj_is_visible(22);`,
					Expected: []sql.Row{{"f"}},
				},
			},
		},
	})
}

func TestSystemCatalogInformationFunctions(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name:        "getdatabaseencoding",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT getdatabaseencoding();`,
					Expected: []sql.Row{
						{"UTF8"},
					},
				},
			},
		},
		{
			Name:        "pg_encoding_to_char",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT pg_encoding_to_char(encoding) FROM pg_database WHERE datname = 'postgres';`,
					Expected: []sql.Row{
						{"UTF8"},
					},
				},
			},
		},
		{
			Name:        "pg_char_to_encoding",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT pg_char_to_encoding('UTF8');`,
					Expected: []sql.Row{
						{6},
					},
				},
				{
					Query: `SELECT pg_char_to_encoding('utf-8');`,
					Expected: []sql.Row{
						{6},
					},
				},
				{
					Query: `SELECT pg_char_to_encoding('LATIN1');`,
					Expected: []sql.Row{
						{8},
					},
				},
			},
		},
		{
			Name: "pg_get_function_arguments",
			SetUpScript: []string{
				`CREATE FUNCTION alt_func1(int) RETURNS int LANGUAGE sql AS 'SELECT $1 + 1';`,
				`CREATE TABLE cp_test (a int, b text);`,
				`CREATE OR REPLACE PROCEDURE ptest5(a int, b text, c int default 100)
				LANGUAGE SQL
				AS $$
					INSERT INTO cp_test VALUES(a, b);
					INSERT INTO cp_test VALUES(c, b);
				$$;`,
				`CREATE FUNCTION json_func(a json, b jsonb, c json[]) RETURNS int LANGUAGE sql AS 'SELECT 1';`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT pg_get_function_arguments(22)`, // invalid
					Expected: []sql.Row{
						{""},
					},
				},
				{
					// caches the function and procedure OIDs so that they can be used below
					Query: `SELECT oid, proname FROM pg_catalog.pg_proc WHERE proname = 'alt_func1' OR proname = 'ptest5';`,
					Expected: []sql.Row{
						{2891346960, "alt_func1"},
						{1886569565, "ptest5"},
					},
				},
				{
					Query: `SELECT pg_get_function_arguments(2891346960)`,
					Expected: []sql.Row{
						{"integer"},
					},
				},
				{
					Query: `SELECT pg_get_function_arguments(1886569565)`,
					Expected: []sql.Row{
						{"a integer, b text, c integer DEFAULT 100"},
					},
				},
				{
					Query:    `SELECT pg_get_function_arguments('json_func'::regproc);`,
					Expected: []sql.Row{{"a json, b jsonb, c json[]"}},
				},
			},
		},
		{
			Name: "pg_get_functiondef",
			SetUpScript: []string{
				`CREATE FUNCTION alt_func1(int) RETURNS int LANGUAGE sql AS 'SELECT $1 + 1';`,
				`CREATE TABLE cp_test (a int, b text);`,
				`CREATE OR REPLACE PROCEDURE ptest5(a int, b text, c int default 100)
				LANGUAGE SQL
				AS $$
					INSERT INTO cp_test VALUES(a, b);
					INSERT INTO cp_test VALUES(c, b);
				$$;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					// TODO: not supported yet
					Query: `SELECT pg_get_functiondef(22)`,
					Expected: []sql.Row{
						{""},
					},
				},
				{
					Skip:  true, // TODO: fails to convert oid to function id because it hasn't been cached.
					Query: `SELECT pg_get_functiondef(2891346960)`,
					Expected: []sql.Row{
						{"CREATE FUNCTION alt_func1(int) RETURNS int LANGUAGE sql AS 'SELECT $1 + 1'"},
					},
				},
				{
					Query: `SELECT oid, proname FROM pg_catalog.pg_proc WHERE proname = 'alt_func1' OR proname = 'ptest5';`,
					Expected: []sql.Row{
						{2891346960, "alt_func1"},
						{1886569565, "ptest5"},
					},
				},
				{
					Query: `SELECT pg_get_functiondef(2891346960)`,
					Expected: []sql.Row{
						{"CREATE FUNCTION alt_func1(int) RETURNS int LANGUAGE sql AS 'SELECT $1 + 1'"},
					},
				},
				{
					Query: `SELECT pg_get_functiondef(1886569565)`,
					Expected: []sql.Row{
						{"CREATE OR REPLACE PROCEDURE ptest5(a int, b text, c int default 100)\n\t\t\t\tLANGUAGE SQL\n\t\t\t\tAS $$\n\t\t\t\t\tINSERT INTO cp_test VALUES(a, b);\n\t\t\t\t\tINSERT INTO cp_test VALUES(c, b);\n\t\t\t\t$$"},
					},
				},
			},
		},
		{
			Name: "pg_get_indexdef",
			SetUpScript: []string{
				`CREATE TABLE idx_test (pk INT PRIMARY KEY, a INT, b INT, c TEXT);`,
				`CREATE UNIQUE INDEX idx_ab ON idx_test (a, b);`,
				`CREATE INDEX idx_c ON idx_test (c);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					// OID does not exist
					Query:            `SELECT pg_get_indexdef(845743985);`,
					ExpectedColNames: []string{"pg_get_indexdef"},
					Expected:         []sql.Row{{""}},
				},
				{
					Query:    `SELECT pg_get_indexdef('idx_test_pkey'::regclass::oid);`,
					Expected: []sql.Row{{"CREATE UNIQUE INDEX idx_test_pkey ON public.idx_test USING btree (pk)"}},
				},
				{
					Query:    `SELECT pg_get_indexdef('idx_ab'::regclass::oid);`,
					Expected: []sql.Row{{"CREATE UNIQUE INDEX idx_ab ON public.idx_test USING btree (a, b)"}},
				},
				{
					// A column number of 0 returns the whole definition, same as the one-argument form
					Query:    `SELECT pg_get_indexdef('idx_ab'::regclass::oid, 0, true);`,
					Expected: []sql.Row{{"CREATE UNIQUE INDEX idx_ab ON public.idx_test USING btree (a, b)"}},
				},
				{
					Query:    `SELECT pg_get_indexdef('idx_ab'::regclass::oid, 0, false);`,
					Expected: []sql.Row{{"CREATE UNIQUE INDEX idx_ab ON public.idx_test USING btree (a, b)"}},
				},
				{
					// A non-zero column number returns just that column's definition
					Query:    `SELECT pg_get_indexdef('idx_ab'::regclass::oid, 1, true);`,
					Expected: []sql.Row{{"a"}},
				},
				{
					Query:    `SELECT pg_get_indexdef('idx_ab'::regclass::oid, 2, false);`,
					Expected: []sql.Row{{"b"}},
				},
				{
					// Out-of-range column numbers return an empty string
					Query:    `SELECT pg_get_indexdef('idx_ab'::regclass::oid, 3, true);`,
					Expected: []sql.Row{{""}},
				},
				{
					Query:    `SELECT pg_get_indexdef('idx_ab'::regclass::oid, -1, true);`,
					Expected: []sql.Row{{""}},
				},
				{
					Query:    `SELECT pg_get_indexdef('idx_c'::regclass::oid, 1, true);`,
					Expected: []sql.Row{{"c"}},
				},
				{
					// OID does not exist
					Query:    `SELECT pg_get_indexdef(845743985, 0, true);`,
					Expected: []sql.Row{{""}},
				},
				{
					Query:    `SELECT pg_get_indexdef(845743985, 1, true);`,
					Expected: []sql.Row{{""}},
				},
				{
					// NULL arguments produce a NULL result
					Query:    `SELECT pg_get_indexdef(NULL, 1, true);`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT pg_get_indexdef('idx_ab'::regclass::oid, NULL, true);`,
					Expected: []sql.Row{{nil}},
				},
				{
					// The index listing query issued by psql's \d command
					Query: `SELECT c2.relname, i.indisprimary, i.indisunique, i.indisclustered, i.indisvalid, pg_catalog.pg_get_indexdef(i.indexrelid, 0, true),
  pg_catalog.pg_get_constraintdef(con.oid, true), contype, condeferrable, condeferred, i.indisreplident, c2.reltablespace
FROM pg_catalog.pg_class c, pg_catalog.pg_class c2, pg_catalog.pg_index i
  LEFT JOIN pg_catalog.pg_constraint con ON (conrelid = i.indrelid AND conindid = i.indexrelid AND contype IN ('p','u','x'))
WHERE c.oid = 'idx_test'::regclass AND c.oid = i.indrelid AND i.indexrelid = c2.oid
ORDER BY i.indisprimary DESC, c2.relname;`,
					Expected: []sql.Row{
						{"idx_test_pkey", "t", "t", "f", "t", "CREATE UNIQUE INDEX idx_test_pkey ON public.idx_test USING btree (pk)", "PRIMARY KEY (pk)", "p", "f", "f", "f", 0},
						{"idx_ab", "f", "t", "f", "t", "CREATE UNIQUE INDEX idx_ab ON public.idx_test USING btree (a, b)", "UNIQUE (a, b)", "u", "f", "f", "f", 0},
						{"idx_c", "f", "f", "f", "t", "CREATE INDEX idx_c ON public.idx_test USING btree (c)", nil, nil, nil, nil, "f", 0},
					},
				},
			},
		},
		{
			Name: "pg_get_function_result",
			SetUpScript: []string{
				`CREATE TABLE rt_t (a int, b text);`,
				`CREATE FUNCTION rf1(int) RETURNS int LANGUAGE sql AS 'SELECT $1';`,
				`CREATE FUNCTION rf2() RETURNS SETOF text LANGUAGE sql AS 'SELECT ''a''';`,
				`CREATE FUNCTION rf3(OUT a int, OUT b text) LANGUAGE sql AS 'SELECT 1, ''x''';`,
				`CREATE FUNCTION rf4(OUT a int, OUT b text) RETURNS SETOF record LANGUAGE sql AS 'SELECT 1, ''x''';`,
				`CREATE FUNCTION rf5() RETURNS TABLE(a int, b varchar(10)) LANGUAGE sql AS 'SELECT 1, ''x''';`,
				`CREATE FUNCTION rf6(x int, OUT y int) LANGUAGE sql AS 'SELECT $1';`,
				`CREATE FUNCTION rf7() RETURNS rt_t LANGUAGE sql AS 'SELECT 1, ''x''';`,
				`CREATE FUNCTION rf8() RETURNS void LANGUAGE sql AS '';`,
				`CREATE FUNCTION rf9() RETURNS int[] LANGUAGE sql AS 'SELECT NULL::int[]';`,
				`CREATE PROCEDURE rp1(a int) LANGUAGE sql AS '';`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT pg_get_function_result(22)`,
					Expected: []sql.Row{
						{nil},
					},
				},
				{
					Query: `SELECT proname, pg_get_function_result(oid) FROM pg_proc WHERE proname IN ('rf1', 'rf2', 'rf3', 'rf4', 'rf6', 'rf7', 'rf8', 'rf9', 'rp1') ORDER BY 1;`,
					Expected: []sql.Row{
						{"rf1", "integer"},
						{"rf2", "SETOF text"},
						{"rf3", "record"},
						{"rf4", "SETOF record"},
						{"rf6", "integer"},
						{"rf7", "rt_t"},
						{"rf8", "void"},
						{"rf9", "integer[]"},
						{"rp1", nil},
					},
				},
				{
					Query:    `SELECT pg_get_function_result(oid) FROM pg_proc WHERE proname = 'rf5';`,
					Expected: []sql.Row{{"TABLE(a integer, b character varying)"}},
					Skip:     true,
				},
			},
		},
		{
			Name: "pg_get_triggerdef",
			SetUpScript: []string{
				"CREATE TABLE trig_test (pk INT PRIMARY KEY, v1 INT);",
				"CREATE FUNCTION trig_fn() RETURNS trigger AS $$ BEGIN RETURN NEW; END; $$ LANGUAGE plpgsql;",
				"CREATE TRIGGER trig_before BEFORE INSERT ON trig_test FOR EACH ROW EXECUTE FUNCTION trig_fn();",
			},
			Assertions: []ScriptTestAssertion{
				{
					// not a trigger OID
					Query: `SELECT pg_get_triggerdef(22)`,
					Expected: []sql.Row{
						{""},
					},
				},
				{
					Query: `SELECT pg_get_triggerdef(t.oid) FROM pg_catalog.pg_trigger t WHERE t.tgname = 'trig_before';`,
					Expected: []sql.Row{
						{"CREATE TRIGGER trig_before BEFORE INSERT ON trig_test FOR EACH ROW EXECUTE FUNCTION trig_fn()"},
					},
				},
				{
					// The pretty flag only affects expression formatting, so both variants return the same text
					Query: `SELECT pg_get_triggerdef(t.oid, true) FROM pg_catalog.pg_trigger t WHERE t.tgname = 'trig_before';`,
					Expected: []sql.Row{
						{"CREATE TRIGGER trig_before BEFORE INSERT ON trig_test FOR EACH ROW EXECUTE FUNCTION trig_fn()"},
					},
				},
				{
					Query: `SELECT pg_get_triggerdef(t.oid, false) FROM pg_catalog.pg_trigger t WHERE t.tgname = 'trig_before';`,
					Expected: []sql.Row{
						{"CREATE TRIGGER trig_before BEFORE INSERT ON trig_test FOR EACH ROW EXECUTE FUNCTION trig_fn()"},
					},
				},
			},
		},
		{
			Name:        "pg_get_userbyid",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					// TODO: users and roles are not supported yet
					Query: `SELECT pg_get_userbyid(22)`,
					Expected: []sql.Row{
						{"postgres"},
					},
				},
			},
		},
		{
			Name: "pg_get_viewdef",
			SetUpScript: []string{
				"CREATE TABLE test (id int, name text)",
				"INSERT INTO test VALUES (1,'desk'), (2,'chair')",
				"CREATE VIEW test_view AS SELECT name FROM test",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT c.oid, c.relname AS table_name, n.nspname AS table_schema FROM pg_catalog.pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE (n.nspname='myschema' OR n.nspname='public') and left(relname, 5) <> 'dolt_';`,
					Expected: []sql.Row{
						{2707638987, "test_view", "public"},
						{1397286223, "test", "public"},
					},
				},
				{
					Query:    `select pg_get_viewdef(2707638987);`,
					Expected: []sql.Row{{"SELECT name FROM test"}},
				},
			},
		},
	})
}

func TestDateAndTimeFunction(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name:        "extract from date",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT EXTRACT(CENTURY FROM DATE '2022-02-02');`,
					Expected: []sql.Row{{Numeric("21")}},
				},
				{
					Query:    `SELECT EXTRACT(CENTURY FROM DATE '0002-12-31 BC');`,
					Expected: []sql.Row{{Numeric("-1")}},
				},
				{
					Query:    `SELECT EXTRACT(DAY FROM DATE '2022-02-02');`,
					Expected: []sql.Row{{Numeric("2")}},
				},
				{
					Query:    `SELECT EXTRACT(DECADE FROM DATE '2022-02-02');`,
					Expected: []sql.Row{{Numeric("202")}},
				},
				{
					Query:    `SELECT EXTRACT(DOW FROM DATE '2022-02-02');`,
					Expected: []sql.Row{{Numeric("3")}},
				},
				{
					Query:    `SELECT EXTRACT(DOY FROM DATE '2022-02-02');`,
					Expected: []sql.Row{{Numeric("33")}},
				},
				{
					Query:    `SELECT EXTRACT(EPOCH FROM DATE '2022-02-02');`,
					Expected: []sql.Row{{Numeric("1643760000")}},
				},
				{
					Query:       `SELECT EXTRACT(HOUR FROM DATE '2022-02-02');`,
					ExpectedErr: `unit "hour" not supported for type date`,
				},
				{
					Query:    `SELECT EXTRACT(ISODOW FROM DATE '2022-02-02');`,
					Expected: []sql.Row{{Numeric("3")}},
				},
				{
					Query:    `SELECT EXTRACT(ISOYEAR FROM DATE '2006-01-01');`,
					Expected: []sql.Row{{Numeric("2005")}},
				},
				{
					Query:    `SELECT EXTRACT(ISOYEAR FROM DATE '2006-01-02');`,
					Expected: []sql.Row{{Numeric("2006")}},
				},
				{
					Query:    `SELECT extract(julian from date '2021-06-23');`,
					Expected: []sql.Row{{Numeric("2459389")}},
				},
				{
					Query:       `SELECT EXTRACT(MICROSECONDS FROM DATE '2022-02-02');`,
					ExpectedErr: `unit "microseconds" not supported for type date`,
				},
				{
					Query:    `SELECT EXTRACT(MILLENNIUM FROM DATE '2022-02-02');`,
					Expected: []sql.Row{{Numeric("3")}},
				},
				{
					Query:       `SELECT EXTRACT(MILLISECONDS FROM DATE '2022-02-02');`,
					ExpectedErr: `unit "milliseconds" not supported for type date`,
				},
				{
					Query:       `SELECT EXTRACT(MINUTE FROM DATE '2022-02-02');`,
					ExpectedErr: `unit "minute" not supported for type date`,
				},
				{
					Query:    `SELECT EXTRACT(MONTH FROM DATE '2022-02-02');`,
					Expected: []sql.Row{{Numeric("2")}},
				},
				{
					Query:    `SELECT EXTRACT(QUARTER FROM DATE '2022-02-02');`,
					Expected: []sql.Row{{Numeric("1")}},
				},
				{
					Query:       `SELECT EXTRACT(SECOND FROM DATE '2022-02-02');`,
					ExpectedErr: `unit "second" not supported for type date`,
				},
				{
					Query:       `SELECT EXTRACT(TIMEZONE FROM DATE '2022-02-02');`,
					ExpectedErr: `unit "timezone" not supported for type date`,
				},
				{
					Query:       `SELECT EXTRACT(TIMEZONE_HOUR FROM DATE '2022-02-02');`,
					ExpectedErr: `unit "timezone_hour" not supported for type date`,
				},
				{
					Query:       `SELECT EXTRACT(TIMEZONE_MINUTE FROM DATE '2022-02-02');`,
					ExpectedErr: `unit "timezone_minute" not supported for type date`,
				},
				{
					Query:    `SELECT EXTRACT(WEEK FROM DATE '2022-02-02');`,
					Expected: []sql.Row{{Numeric("5")}},
				},
				{
					Query:    `SELECT EXTRACT(YEAR FROM DATE '2022-02-02');`,
					Expected: []sql.Row{{Numeric("2022")}},
				},
			},
		},
		{
			Name:        "extract from time without time zone",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:       `SELECT EXTRACT(CENTURY FROM TIME '17:12:28.5');`,
					ExpectedErr: `unit "century" not supported for type time without time zone`,
				},
				{
					Query:       `SELECT EXTRACT(DAY FROM TIME '17:12:28.5');`,
					ExpectedErr: `unit "day" not supported for type time without time zone`,
				},
				{
					Query:       `SELECT EXTRACT(DECADE FROM TIME '17:12:28.5');`,
					ExpectedErr: `unit "decade" not supported for type time without time zone`,
				},
				{
					Query:       `SELECT EXTRACT(DOW FROM TIME '17:12:28.5');`,
					ExpectedErr: `unit "dow" not supported for type time without time zone`,
				},
				{
					Query:       `SELECT EXTRACT(DOY FROM TIME '17:12:28.5');`,
					ExpectedErr: `unit "doy" not supported for type time without time zone`,
				},
				{
					Query:    `SELECT EXTRACT(EPOCH FROM TIME '17:12:28.5');`,
					Expected: []sql.Row{{Numeric("61948.500000")}},
				},
				{
					Query:    `SELECT EXTRACT(HOUR FROM TIME '17:12:28.5');`,
					Expected: []sql.Row{{Numeric("17")}},
				},
				{
					Query:       `SELECT EXTRACT(ISODOW FROM TIME '17:12:28.5');`,
					ExpectedErr: `unit "isodow" not supported for type time without time zone`,
				},
				{
					Query:       `SELECT EXTRACT(ISOYEAR FROM TIME '17:12:28.5');`,
					ExpectedErr: `unit "isoyear" not supported for type time without time zone`,
				},
				{
					Query:       `SELECT EXTRACT(JULIAN FROM TIME '17:12:28.5');`,
					ExpectedErr: `unit "julian" not supported for type time without time zone`,
				},
				{
					Query:    `SELECT EXTRACT(MICROSECONDS FROM TIME '17:12:28.5');`,
					Expected: []sql.Row{{Numeric("28500000")}},
				},
				{
					Query:       `SELECT EXTRACT(MILLENNIUM FROM TIME '17:12:28.5');`,
					ExpectedErr: `unit "millennium" not supported for type time without time zone`,
				},
				{
					Query:    `SELECT EXTRACT(MILLISECONDS FROM TIME '17:12:28.5');`,
					Expected: []sql.Row{{Numeric("28500.000")}},
				},
				{
					Query:    `SELECT EXTRACT(MINUTE FROM TIME '17:12:28.5');`,
					Expected: []sql.Row{{Numeric("12")}},
				},
				{
					Query:       `SELECT EXTRACT(MONTH FROM TIME '17:12:28.5');`,
					ExpectedErr: `unit "month" not supported for type time without time zone`,
				},
				{
					Query:       `SELECT EXTRACT(QUARTER FROM TIME '17:12:28.5');`,
					ExpectedErr: `unit "quarter" not supported for type time without time zone`,
				},
				{
					Query:    `SELECT EXTRACT(SECOND FROM TIME '17:12:28.5');`,
					Expected: []sql.Row{{Numeric("28.500000")}},
				},
				{
					Query:       `SELECT EXTRACT(TIMEZONE FROM TIME '17:12:28.5');`,
					ExpectedErr: `unit "timezone" not supported for type time without time zone`,
				},
				{
					Query:       `SELECT EXTRACT(TIMEZONE_HOUR FROM TIME '17:12:28.5');`,
					ExpectedErr: `unit "timezone_hour" not supported for type time without time zone`,
				},
				{
					Query:       `SELECT EXTRACT(TIMEZONE_MINUTE FROM TIME '17:12:28.5');`,
					ExpectedErr: `unit "timezone_minute" not supported for type time without time zone`,
				},
				{
					Query:       `SELECT EXTRACT(WEEK FROM TIME '17:12:28.5');`,
					ExpectedErr: `unit "week" not supported for type time without time zone`,
				},
				{
					Query:       `SELECT EXTRACT(YEAR FROM TIME '17:12:28.5');`,
					ExpectedErr: `unit "year" not supported for type time without time zone`,
				},
			},
		},
		{
			Name:        "extract from time with time zone",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:       `SELECT EXTRACT(CENTURY FROM TIME WITH TIME ZONE '17:12:28.5-03');`,
					ExpectedErr: `unit "century" not supported for type time`,
				},
				{
					Query:       `SELECT EXTRACT(DAY FROM TIME WITH TIME ZONE '17:12:28.5-03');`,
					ExpectedErr: `unit "day" not supported for type time`,
				},
				{
					Query:       `SELECT EXTRACT(DECADE FROM TIME WITH TIME ZONE '17:12:28.5-03');`,
					ExpectedErr: `unit "decade" not supported for type time`,
				},
				{
					Query:       `SELECT EXTRACT(DOW FROM TIME WITH TIME ZONE '17:12:28.5-03');`,
					ExpectedErr: `unit "dow" not supported for type time`,
				},
				{
					Query:       `SELECT EXTRACT(DOY FROM TIME WITH TIME ZONE '17:12:28.5-03');`,
					ExpectedErr: `unit "doy" not supported for type time`,
				},
				{
					Query:    `SELECT EXTRACT(EPOCH FROM TIME WITH TIME ZONE '17:12:28.5-03');`,
					Expected: []sql.Row{{Numeric("72748.500000")}},
				},
				{
					Query:    `SELECT EXTRACT(HOUR FROM TIME WITH TIME ZONE '17:12:28.5-03');`,
					Expected: []sql.Row{{Numeric("17")}},
				},
				{
					Query:       `SELECT EXTRACT(ISODOW FROM TIME WITH TIME ZONE '17:12:28.5-03');`,
					ExpectedErr: `unit "isodow" not supported for type time`,
				},
				{
					Query:       `SELECT EXTRACT(ISOYEAR FROM TIME WITH TIME ZONE '17:12:28.5-03');`,
					ExpectedErr: `unit "isoyear" not supported for type time`,
				},
				{
					Query:       `SELECT EXTRACT(JULIAN FROM TIME WITH TIME ZONE '17:12:28.5-03');`,
					ExpectedErr: `unit "julian" not supported for type time`,
				},
				{
					Query:    `SELECT EXTRACT(MICROSECONDS FROM TIME WITH TIME ZONE '17:12:28.5-03');`,
					Expected: []sql.Row{{Numeric("28500000")}},
				},
				{
					Query:       `SELECT EXTRACT(MILLENNIUM FROM TIME WITH TIME ZONE '17:12:28.5-03');`,
					ExpectedErr: `unit "millennium" not supported for type time`,
				},
				{
					Query:    `SELECT EXTRACT(MILLISECONDS FROM TIME WITH TIME ZONE '17:12:28.5-03');`,
					Expected: []sql.Row{{Numeric("28500.000")}},
				},
				{
					Query:    `SELECT EXTRACT(MINUTE FROM TIME WITH TIME ZONE '17:12:28.5-03');`,
					Expected: []sql.Row{{Numeric("12")}},
				},
				{
					Query:       `SELECT EXTRACT(MONTH FROM TIME WITH TIME ZONE '17:12:28.5-03');`,
					ExpectedErr: `unit "month" not supported for type time`,
				},
				{
					Query:       `SELECT EXTRACT(QUARTER FROM TIME WITH TIME ZONE '17:12:28.5-03');`,
					ExpectedErr: `unit "quarter" not supported for type time`,
				},
				{
					Query:    `SELECT EXTRACT(SECOND FROM TIME WITH TIME ZONE '17:12:28.5-03');`,
					Expected: []sql.Row{{Numeric("28.500000")}},
				},
				{
					Query:    `SELECT EXTRACT(TIMEZONE FROM TIME WITH TIME ZONE '17:12:28.5+03');`,
					Expected: []sql.Row{{Numeric("10800")}},
				},
				{
					Query:    `SELECT EXTRACT(TIMEZONE_HOUR FROM TIME WITH TIME ZONE '17:12:28.5-03');`,
					Expected: []sql.Row{{Numeric("-3")}},
				},
				{
					Query:    `SELECT EXTRACT(TIMEZONE_MINUTE FROM TIME WITH TIME ZONE '17:12:28.5-03:45');`,
					Expected: []sql.Row{{Numeric("-45")}},
				},
				{
					Query:       `SELECT EXTRACT(WEEK FROM TIME WITH TIME ZONE '17:12:28.5-03');`,
					ExpectedErr: `unit "week" not supported for type time`,
				},
				{
					Query:       `SELECT EXTRACT(YEAR FROM TIME WITH TIME ZONE '17:12:28.5-03');`,
					ExpectedErr: `unit "year" not supported for type time`,
				},
			},
		},
		{
			Name:        "extract from timestamp without time zone",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT EXTRACT(CENTURY FROM TIMESTAMP '2000-12-16 12:21:13');`,
					Expected: []sql.Row{{Numeric("20")}},
				},
				{
					Query:    `SELECT EXTRACT(CENTURY FROM TIMESTAMP '2001-02-16 20:38:40');`,
					Expected: []sql.Row{{Numeric("21")}},
				},
				{
					Query:    `SELECT EXTRACT(DAY FROM TIMESTAMP '2001-02-16 20:38:40');`,
					Expected: []sql.Row{{Numeric("16")}},
				},
				{
					Query:    `SELECT EXTRACT(DECADE FROM TIMESTAMP '2001-02-16 20:38:40');`,
					Expected: []sql.Row{{Numeric("200")}},
				},
				{
					Query:    `SELECT EXTRACT(DOW FROM TIMESTAMP '2001-02-16 20:38:40');`,
					Expected: []sql.Row{{Numeric("5")}},
				},
				{
					Query:    `SELECT EXTRACT(DOY FROM TIMESTAMP '2001-02-16 20:38:40');`,
					Expected: []sql.Row{{Numeric("47")}},
				},
				{
					Query:    `SELECT EXTRACT(EPOCH FROM TIMESTAMP '2001-02-16 20:38:40.12');`,
					Expected: []sql.Row{{Numeric("982355920.120000")}},
				},
				{
					Query:    `SELECT EXTRACT(HOUR FROM TIMESTAMP '2001-02-16 20:38:40');`,
					Expected: []sql.Row{{Numeric("20")}},
				},
				{
					Query:    `SELECT EXTRACT(ISODOW FROM TIMESTAMP '2001-02-18 20:38:40');`,
					Expected: []sql.Row{{Numeric("7")}},
				},
				{
					Query:    `SELECT EXTRACT(ISOYEAR FROM TIMESTAMP '2001-02-18 20:38:40');`,
					Expected: []sql.Row{{Numeric("2001")}},
				},
				{
					Skip:     true, // TODO: not supported yet
					Query:    `SELECT EXTRACT(JULIAN FROM TIMESTAMP '2001-02-18 20:38:40');`,
					Expected: []sql.Row{{Numeric("2451959.86018518518518518519")}},
				},
				{
					Query:    `SELECT EXTRACT(MICROSECONDS FROM TIMESTAMP '2001-02-18 20:38:40');`,
					Expected: []sql.Row{{Numeric("40000000")}},
				},
				{
					Query:    `SELECT EXTRACT(MILLENNIUM FROM TIMESTAMP '2001-02-16 20:38:40');`,
					Expected: []sql.Row{{Numeric("3")}},
				},
				{
					Query:    `SELECT EXTRACT(MILLENNIUM FROM TIMESTAMP '2000-02-16 20:38:40');`,
					Expected: []sql.Row{{Numeric("2")}},
				},
				{
					Query:    `SELECT EXTRACT(MILLISECONDS FROM TIMESTAMP '2000-02-16 20:38:40');`,
					Expected: []sql.Row{{Numeric("40000.000")}},
				},
				{
					Query:    `SELECT EXTRACT(MINUTE FROM TIMESTAMP '2001-02-16 20:38:40');`,
					Expected: []sql.Row{{Numeric("38")}},
				},
				{
					Query:    `SELECT EXTRACT(MONTH FROM TIMESTAMP '2001-02-16 20:38:40');`,
					Expected: []sql.Row{{Numeric("2")}},
				},
				{
					Query:    `SELECT EXTRACT(QUARTER FROM TIMESTAMP '2001-02-16 20:38:40');`,
					Expected: []sql.Row{{Numeric("1")}},
				},
				{
					Query:    `SELECT EXTRACT(SECOND FROM TIMESTAMP '2001-02-16 20:38:40');`,
					Expected: []sql.Row{{Numeric("40.000000")}},
				},
				{
					Query:       `SELECT EXTRACT(TIMEZONE FROM TIMESTAMP '2001-02-16 20:38:40');`,
					ExpectedErr: `unit "timezone" not supported for type timestamp without time zone`,
				},
				{
					Query:       `SELECT EXTRACT(TIMEZONE_HOUR FROM TIMESTAMP '2001-02-16 20:38:40');`,
					ExpectedErr: `unit "timezone_hour" not supported for type timestamp without time zone`,
				},
				{
					Query:       `SELECT EXTRACT(TIMEZONE_MINUTE FROM TIMESTAMP '2001-02-16 20:38:40');`,
					ExpectedErr: `unit "timezone_minute" not supported for type timestamp without time zone`,
				},
				{
					Query:    `SELECT EXTRACT(WEEK FROM TIMESTAMP '2001-02-16 20:38:40');`,
					Expected: []sql.Row{{Numeric("7")}},
				},
				{
					Query:    `SELECT EXTRACT(YEAR FROM TIMESTAMP '2001-02-16 20:38:40');`,
					Expected: []sql.Row{{Numeric("2001")}},
				},
			},
		},
		{
			// The TIMESTAMPTZ value gets converted to Local timezone / server timezone,
			// so set the server timezone to UTC. GitHub CI runs on UTC time zone.
			Name:        "extract from timestamp with time zone",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SET TIMEZONE TO 'UTC';`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT EXTRACT(CENTURY FROM TIMESTAMP WITH TIME ZONE '2001-02-16 12:38:40.12-05');`,
					Expected: []sql.Row{{Numeric("21")}},
				},
				{
					Query:    `SELECT EXTRACT(DAY FROM TIMESTAMP WITH TIME ZONE '2001-02-16 12:38:40.12-05');`,
					Expected: []sql.Row{{Numeric("16")}},
				},
				{
					Query:    `SELECT EXTRACT(DECADE FROM TIMESTAMP WITH TIME ZONE '2001-02-16 12:38:40.12-05');`,
					Expected: []sql.Row{{Numeric("200")}},
				},
				{
					Query:    `SELECT EXTRACT(DOW FROM TIMESTAMP WITH TIME ZONE '2001-02-16 12:38:40.12-05');`,
					Expected: []sql.Row{{Numeric("5")}},
				},
				{
					Query:    `SELECT EXTRACT(DOY FROM TIMESTAMP WITH TIME ZONE '2001-02-16 12:38:40.12-05');`,
					Expected: []sql.Row{{Numeric("47")}},
				},
				{
					Query:    `SELECT EXTRACT(EPOCH FROM TIMESTAMP WITH TIME ZONE '2001-02-16 12:38:40.12-05');`,
					Expected: []sql.Row{{Numeric("982345120.120000")}},
				},
				{
					Query:    `SELECT EXTRACT(HOUR FROM TIMESTAMP WITH TIME ZONE '2001-02-16 12:38:40.12-05');`,
					Expected: []sql.Row{{Numeric("17")}},
				},
				{
					Query:    `SELECT EXTRACT(ISODOW FROM TIMESTAMP WITH TIME ZONE '2001-02-16 12:38:40.12-05');`,
					Expected: []sql.Row{{Numeric("5")}},
				},
				{
					Query:    `SELECT EXTRACT(ISOYEAR FROM TIMESTAMP WITH TIME ZONE '2001-02-16 12:38:40.12-05');`,
					Expected: []sql.Row{{Numeric("2001")}},
				},
				{
					Skip:     true, // TODO: not supported yet
					Query:    `SELECT EXTRACT(JULIAN FROM TIMESTAMP WITH TIME ZONE '2001-02-16 12:38:40.12-05');`,
					Expected: []sql.Row{{Numeric("2451957.73518657407407407407")}},
				},
				{
					Skip:     true, // TODO: not supported yet
					Query:    `SELECT extract(julian from '2021-06-23 7:00:00-04'::timestamptz at time zone 'UTC+12');`,
					Expected: []sql.Row{{Numeric("2459388.95833333333333333333")}},
				},
				{
					Skip:     true, // TODO: not supported yet
					Query:    `SELECT extract(julian from '2021-06-23 8:00:00-04'::timestamptz at time zone 'UTC+12');`,
					Expected: []sql.Row{{Numeric("2459389.0000000000000000000000000000")}},
				},
				{
					Query:    `SELECT EXTRACT(MICROSECONDS FROM TIMESTAMP WITH TIME ZONE '2001-02-16 12:38:40.12-05');`,
					Expected: []sql.Row{{Numeric("40120000")}},
				},
				{
					Query:    `SELECT EXTRACT(MILLENNIUM FROM TIMESTAMP WITH TIME ZONE '2001-02-16 12:38:40.12-05');`,
					Expected: []sql.Row{{Numeric("3")}},
				},
				{
					Query:    `SELECT EXTRACT(MILLISECONDS FROM TIMESTAMP WITH TIME ZONE '2001-02-16 12:38:40.12-05');`,
					Expected: []sql.Row{{Numeric("40120.000")}},
				},
				{
					Query:    `SELECT EXTRACT(MINUTE FROM TIMESTAMP WITH TIME ZONE '2001-02-16 12:38:40.12-05');`,
					Expected: []sql.Row{{Numeric("38")}},
				},
				{
					Query:    `SELECT EXTRACT(MONTH FROM TIMESTAMP WITH TIME ZONE '2001-02-16 12:38:40.12-05');`,
					Expected: []sql.Row{{Numeric("2")}},
				},
				{
					Query:    `SELECT EXTRACT(QUARTER FROM TIMESTAMP WITH TIME ZONE '2001-02-16 12:38:40.12-05');`,
					Expected: []sql.Row{{Numeric("1")}},
				},
				{
					Query:    `SELECT EXTRACT(SECOND FROM TIMESTAMP WITH TIME ZONE '2001-02-16 12:38:40.12-05');`,
					Expected: []sql.Row{{Numeric("40.120000")}},
				},
				{
					Query:    `SELECT EXTRACT(TIMEZONE FROM TIMESTAMP WITH TIME ZONE '2001-02-16 12:38:40.12-05');`,
					Expected: []sql.Row{{Numeric("-28800")}},
				},
				{
					Query:    `SELECT EXTRACT(TIMEZONE_HOUR FROM TIMESTAMP WITH TIME ZONE '2001-02-16 12:38:40.12-05');`,
					Expected: []sql.Row{{Numeric("-8")}},
				},
				{
					Query:    `SELECT EXTRACT(TIMEZONE_MINUTE FROM TIMESTAMP WITH TIME ZONE '2001-02-16 12:38:40.12-05:45');`,
					Expected: []sql.Row{{Numeric("0")}},
				},
				{
					Query:    `SELECT EXTRACT(WEEK FROM TIMESTAMP WITH TIME ZONE '2001-02-16 12:38:40.12-05');`,
					Expected: []sql.Row{{Numeric("7")}},
				},
				{
					Query:    `SELECT EXTRACT(YEAR FROM TIMESTAMP WITH TIME ZONE '2001-02-16 12:38:40.12-05');`,
					Expected: []sql.Row{{Numeric("2001")}},
				},
				{
					Query:    `SET TIMEZONE TO DEFAULT;`,
					Expected: []sql.Row{},
				},
			},
		},
		{
			Name:        "extract from interval",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT EXTRACT(CENTURY FROM INTERVAL '2001 years');`,
					Expected: []sql.Row{{Numeric("20")}},
				},
				{
					Query:    `SELECT EXTRACT(DAY FROM INTERVAL '40 days 1 minute');`,
					Expected: []sql.Row{{Numeric("40")}},
				},
				{
					Query:    `select extract(decades from interval '1000 months');`,
					Expected: []sql.Row{{Numeric("8")}},
				},
				{
					Query:    `SELECT EXTRACT(EPOCH FROM INTERVAL '5 days 3 hours');`,
					Expected: []sql.Row{{Numeric("442800.000000")}},
				},
				{
					Query:    `select extract(epoch from interval '10 months 10 seconds');`,
					Expected: []sql.Row{{Numeric("25920010.000000")}},
				},
				{
					Query:    `select extract(hours from interval '10 months 65 minutes 10 seconds');`,
					Expected: []sql.Row{{Numeric("1")}},
				},
				{
					Query:    `select extract(microsecond from interval '10 months 65 minutes 10 seconds');`,
					Expected: []sql.Row{{Numeric("10000000")}},
				},
				{
					Query:    `SELECT EXTRACT(MILLENNIUM FROM INTERVAL '2001 years');`,
					Expected: []sql.Row{{Numeric("2")}},
				},
				{
					Query:    `select extract(millenniums from interval '3000 years 65 minutes 10 seconds');`,
					Expected: []sql.Row{{Numeric("3")}},
				},
				{
					Query:    `select extract(millisecond from interval '10 months 65 minutes 10 seconds');`,
					Expected: []sql.Row{{Numeric("10000.000")}},
				},
				{
					Query:    `select extract(minutes from interval '10 months 65 minutes 10 seconds');`,
					Expected: []sql.Row{{Numeric("5")}},
				},
				{
					Query:    `SELECT EXTRACT(MONTH FROM INTERVAL '2 years 3 months');`,
					Expected: []sql.Row{{Numeric("3")}},
				},
				{
					Query:    `SELECT EXTRACT(MONTH FROM INTERVAL '2 years 13 months');`,
					Expected: []sql.Row{{Numeric("1")}},
				},
				{
					Query:    `select extract(months from interval '20 months 65 minutes 10 seconds');`,
					Expected: []sql.Row{{Numeric("8")}},
				},
				{
					Query:    `select extract(quarter from interval '20 months 65 minutes 10 seconds');`,
					Expected: []sql.Row{{Numeric("3")}},
				},
				{
					Query:    `select extract(seconds from interval '65 minutes 10 seconds 5 millisecond');`,
					Expected: []sql.Row{{Numeric("10.005000")}},
				},
				{
					Query:    `select extract(years from interval '20 months 65 minutes 10 seconds');`,
					Expected: []sql.Row{{Numeric("1")}},
				},
			},
		},
		{
			Name:        "age",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT age(timestamp '2001-04-10', timestamp '1957-06-13');`,
					Expected: []sql.Row{{"43 years 9 mons 27 days"}},
				},
				{
					Query:    `SELECT age(timestamp '1957-06-13', timestamp '2001-04-10');`,
					Expected: []sql.Row{{"-43 years -9 mons -27 days"}},
				},
				{
					Query:    `SELECT age(timestamp '2001-06-13', timestamp '2001-04-10');`,
					Expected: []sql.Row{{"2 mons 3 days"}},
				},
				{
					Query:    `SELECT age(timestamp '2001-04-10', timestamp '2001-06-13');`,
					Expected: []sql.Row{{"-2 mons -3 days"}},
				},
				{
					Query:    `SELECT age(timestamp '2001-04-10 12:23:33', timestamp '1957-06-13 13:23:34.4');`,
					Expected: []sql.Row{{"43 years 9 mons 26 days 22:59:58.6"}},
				},
				{
					Query:    `SELECT age(timestamp '1957-06-13 13:23:34.4', timestamp '2001-04-10 12:23:33');`,
					Expected: []sql.Row{{"-43 years -9 mons -26 days -22:59:58.6"}},
				},
				{
					Query:    `SELECT age(current_date);`,
					Expected: []sql.Row{{"00:00:00"}},
				},
				{
					Query:    `SELECT age(current_date::timestamp);`,
					Expected: []sql.Row{{"00:00:00"}},
				},
				{
					Query:    `SELECT age(timestamptz '2013-07-01 12:00:00', timestamptz '2013-03-01 12:00:00');`,
					Expected: []sql.Row{{"4 mons"}},
				},
				{
					Skip:     true, // TODO: need to use the days in the month of the date
					Query:    `SELECT age(timestamptz '2013-03-01 00:00:00.500 UTC', timestamptz '2013-01-31 23:59:59.250 UTC');`,
					Expected: []sql.Row{{"28 days 00:00:01.25"}},
				},
			},
		},
		{
			Name:        "timezone",
			SetUpScript: []string{`SET timezone = '+06:30'`},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `select timezone(interval '2 minutes', timestamp with time zone '2001-02-16 20:38:40.12-05');`,
					Expected: []sql.Row{{"2001-02-17 01:40:40.12"}},
				},
				{
					Query:    `select timezone('UTC', timestamp with time zone '2001-02-16 20:38:40.12-05');`,
					Expected: []sql.Row{{"2001-02-17 01:38:40.12"}},
				},
				{
					Query:    `select timezone('-04:45', time with time zone '20:38:40.12-05');`,
					Expected: []sql.Row{{"06:23:40.12+04:45"}},
				},
				{
					Query:    `select timezone(interval '2 hours 2 minutes', time with time zone '20:38:40.12-05');`,
					Expected: []sql.Row{{"03:40:40.12+02:02"}},
				},
				{
					Query:    `select timezone('-04:45', timestamp '2001-02-16 20:38:40.12');`,
					Expected: []sql.Row{{"2001-02-16 09:23:40.12-06:30"}},
				},
				{
					Query:    `select timezone('-04:45:44', timestamp '2001-02-16 20:38:40.12');`,
					Expected: []sql.Row{{"2001-02-16 09:22:56.12-06:30"}},
				},
				{
					Query:    `select '2001-02-16 20:38:40.12'::timestamp at time zone '-04:45:44';`,
					Expected: []sql.Row{{"2001-02-16 09:22:56.12-06:30"}},
				},
				{
					Query:    `select timezone(interval '2 hours 2 minutes', timestamp '2001-02-16 20:38:40.12');`,
					Expected: []sql.Row{{"2001-02-16 12:06:40.12-06:30"}},
				},
				{
					Query:    `select '2024-08-22 14:47:57 -07' at time zone 'utc';`,
					Expected: []sql.Row{{"2024-08-22 21:47:57"}},
				},
				{
					Query:    `select round(extract(epoch from '2024-08-22 13:47:57-07' at time zone 'UTC')) as startup_time;`,
					Expected: []sql.Row{{Numeric("1724359677")}},
				},
				{
					Query:    `select timestamptz '2024-08-22 13:47:57-07' at time zone 'utc';`,
					Expected: []sql.Row{{"2024-08-22 20:47:57"}},
				},
				{
					Query:    `select timestamp '2024-08-22 13:47:57-07';`,
					Expected: []sql.Row{{"2024-08-22 13:47:57"}},
				},
				{
					Query:    `select timestamp '2024-08-22 13:47:57-07' at time zone 'utc';`,
					Expected: []sql.Row{{"2024-08-22 07:17:57-06:30"}},
				},
				{
					Query:    `select '2011-03-27 02:00:00'::timestamp at time zone '+01:00';`,
					Expected: []sql.Row{{"2011-03-26 20:30:00-06:30"}},
				},
				{
					Query:    `select '2011-03-27 02:00:00'::timestamp at time zone 'UTC';`,
					Expected: []sql.Row{{"2011-03-26 19:30:00-06:30"}},
				},
				{
					Query:    `select timezone('MSK', timestamp '2011-03-27 02:00:00');`,
					Expected: []sql.Row{{"2011-03-26 15:30:00-06:30"}},
				},
				{
					Query:    `select '2011-03-27 02:00:00'::timestamp at time zone 'MSK';`,
					Expected: []sql.Row{{"2011-03-26 15:30:00-06:30"}},
				},
				{
					Query:    `select '2024-03-05 10:00:00+00'::timestamptz at time zone 'Asia/Kolkata';`,
					Expected: []sql.Row{{"2024-03-05 15:30:00"}},
				},
				{
					Query:    `select '2024-03-05 10:00:00+00'::timestamptz at time zone 'America/New_York';`,
					Expected: []sql.Row{{"2024-03-05 05:00:00"}},
				},
				{
					Query:    `select '2024-07-01 10:00:00+00'::timestamptz at time zone 'America/New_York';`,
					Expected: []sql.Row{{"2024-07-01 06:00:00"}},
				},
				{
					Query:    `select '2024-03-05 10:00:00+00'::timestamptz at time zone interval '05:30';`,
					Expected: []sql.Row{{"2024-03-05 15:30:00"}},
				},
				{
					Query:    `select '2024-03-05 10:00:00+00'::timestamptz at time zone '+05:30';`,
					Expected: []sql.Row{{"2024-03-05 04:30:00"}},
				},
				{
					Query:    `select '2024-03-05 10:00:00+00'::timestamptz at time zone '-05:30';`,
					Expected: []sql.Row{{"2024-03-05 15:30:00"}},
				},
				{
					Query:    `select timezone('Asia/Kolkata', timestamp with time zone '2001-02-16 20:38:40.12-05');`,
					Expected: []sql.Row{{"2001-02-17 07:08:40.12"}},
				},
			},
		},
		{
			Name: "date_part",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `select date_part('month', date '2001-02-16');`,
					Expected: []sql.Row{{float64(2)}},
				},
				{
					Query:    `select date_part('minute', time without time zone '20:38:40');`,
					Expected: []sql.Row{{float64(38)}},
				},
				{
					Query:    `select date_part('second', time with time zone '20:38:40 UTC');`,
					Expected: []sql.Row{{float64(40)}},
				},
				{
					Query:    `select date_part('year', timestamp without time zone '2001-02-16 20:38:40');`,
					Expected: []sql.Row{{float64(2001)}},
				},
				{
					Query:    `select date_part('day', timestamp with time zone '2001-02-16 20:38:40 UTC');`,
					Expected: []sql.Row{{float64(16)}},
				},
				{
					Query:    `select date_part('month', interval '2 years 3 months');`,
					Expected: []sql.Row{{float64(3)}},
				},
			},
		},
		{
			Name: "date_trunc",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `select date_trunc('hour', timestamp '2001-02-16 20:38:40');`,
					Expected: []sql.Row{{"2001-02-16 20:00:00"}},
				},
				{
					Query: `SET timezone to '+06:30';`,
				},
				{
					Query:    `select date_trunc('day', timestamp with time zone '2001-02-16 20:38:40 UTC');`,
					Expected: []sql.Row{{"2001-02-16 00:00:00-06:30"}},
				},
				{
					Query:    `select date_trunc('day', timestamp with time zone '2001-02-16 20:38:40 UTC', '-07:00');`,
					Expected: []sql.Row{{"2001-02-16 10:30:00-06:30"}},
				},
				{
					Query: `SET timezone to '+06:30';`,
				},
				{
					Query:    `select date_trunc('hour', interval '2 days 10 hours 30 minutes');`,
					Expected: []sql.Row{{"2 days 10:00:00"}},
				},
			},
		},
		{
			Name: "to_date",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT to_date('1 4 1902', 'Q MM YYYY');`,
					Expected: []sql.Row{{"1902-04-01"}},
				},
				{
					Query:    `SELECT to_date('3 4 21 01', 'W MM CC YY');`,
					Expected: []sql.Row{{"2001-04-15"}},
				},
				{
					Query:    `SELECT to_date('2458872', 'J');`,
					Expected: []sql.Row{{"2020-01-23"}},
				},
				{
					Query:    `SELECT to_date('44-02-01 BC','YYYY-MM-DD BC');`,
					Expected: []sql.Row{{"0044-02-01 BC"}},
				},
				{
					Query:    `SELECT to_date('-44-02-01','YYYY-MM-DD');`,
					Expected: []sql.Row{{"0044-02-01 BC"}},
				},
				{
					Query:    `SELECT to_date('2011x 12x 18', 'YYYYxMMxDD');`,
					Expected: []sql.Row{{"2011-12-18"}},
				},
				{
					Query:    `SELECT to_date('2015 365', 'YYYY DDD');`,
					Expected: []sql.Row{{"2015-12-31"}},
				},
			},
		},
		{
			Name: "to_timestamp",
			Assertions: []ScriptTestAssertion{
				{
					Query: `SET timezone to '+06:30';`,
				},
				{
					Query:    `SELECT to_timestamp('2011-12-18 23:38:15', 'YYYY-MM-DD HH24:MI:SS');`,
					Expected: []sql.Row{{"2011-12-18 23:38:15-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2000-01-01 12:30:45', 'YYYY-MM-DD HH24:MI:SS');`,
					Expected: []sql.Row{{"2000-01-01 12:30:45-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('0097/Feb/16 --> 08:14:30', 'YYYY/Mon/DD --> HH:MI:SS');`,
					Expected: []sql.Row{{"0097-02-16 08:14:30-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('97/2/16 8:14:30', 'FMYYYY/FMMM/FMDD FMHH:FMMI:FMSS');`,
					Expected: []sql.Row{{"0097-02-16 08:14:30-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2011$03!18 23_38_15', 'YYYY-MM-DD HH24:MI:SS');`,
					Expected: []sql.Row{{"2011-03-18 23:38:15-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('1985 January 12', 'YYYY FMMonth DD');`,
					Expected: []sql.Row{{"1985-01-12 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('1985 FMMonth 12', 'YYYY "FMMonth" DD');`,
					Expected: []sql.Row{{"1985-01-12 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('1985 \\ 12', 'YYYY \\\\ DD');`,
					Expected: []sql.Row{{"1985-01-12 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('My birthday-> Year: 1976, Month: May, Day: 16', '"My birthday-> Year:" YYYY, "Month:" FMMonth, "Day:" DD');`,
					Expected: []sql.Row{{"1976-05-16 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('1,582nd VIII 21', 'Y,YYYth FMRM DD');`,
					Expected: []sql.Row{{"1582-08-21 00:00:00-06:30"}},
				},
				{
					Query: `SELECT to_timestamp('15 "text between quote marks" 98 54 45',
				  E'HH24 "\\"text between quote marks\\"" YY MI SS');`,
					Expected: []sql.Row{{"1998-01-01 15:54:45-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('05121445482000', 'MMDDHH24MISSYYYY');`,
					Expected: []sql.Row{{"2000-05-12 14:45:48-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2000January09Sunday', 'YYYYFMMonthDDFMDay');`,
					Expected: []sql.Row{{"2000-01-09 00:00:00-06:30"}},
				},
				{
					Query:       `SELECT to_timestamp('97/Feb/16', 'YYMonDD');`,
					ExpectedErr: "invalid value",
				},
				{
					Query:    `SELECT to_timestamp('97/Feb/16', 'YY:Mon:DD');`,
					Expected: []sql.Row{{"1997-02-16 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('97/Feb/16', 'FXYY:Mon:DD');`,
					Expected: []sql.Row{{"1997-02-16 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('97/Feb/16', 'FXYY/Mon/DD');`,
					Expected: []sql.Row{{"1997-02-16 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('19971116', 'YYYYMMDD');`,
					Expected: []sql.Row{{"1997-11-16 00:00:00-06:30"}},
				},
				{
					// TODO: this test passes but time library parsing does not allow year length to be more than 4
					//  the using pgx library for tests relies on it.
					// https://github.com/jackc/pgx/blob/master/pgtype/timestamptz.go#L312
					Skip:     true,
					Query:    `SELECT to_timestamp('20000-1116', 'FXYYYY-MMDD');`,
					Expected: []sql.Row{{"20000-11-16 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('1997 AD 11 16', 'YYYY BC MM DD');`,
					Expected: []sql.Row{{"1997-11-16 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('1997 BC 11 16', 'YYYY BC MM DD');`,
					Expected: []sql.Row{{"1997-11-16 00:00:00-06:30 BC"}},
				},
				{
					Query:    `SELECT to_timestamp('1997 A.D. 11 16', 'YYYY B.C. MM DD');`,
					Expected: []sql.Row{{"1997-11-16 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('1997 B.C. 11 16', 'YYYY B.C. MM DD');`,
					Expected: []sql.Row{{"1997-11-16 00:00:00-06:30 BC"}},
				},
				{
					Query:    `SELECT to_timestamp('9-1116', 'Y-MMDD');`,
					Expected: []sql.Row{{"2009-11-16 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('95-1116', 'YY-MMDD');`,
					Expected: []sql.Row{{"1995-11-16 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('995-1116', 'YYY-MMDD');`,
					Expected: []sql.Row{{"1995-11-16 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2005426', 'YYYYWWD');`,
					Expected: []sql.Row{{"2005-10-15 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2005300', 'YYYYDDD');`,
					Expected: []sql.Row{{"2005-10-27 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2005527', 'IYYYIWID');`,
					Expected: []sql.Row{{"2006-01-01 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('005527', 'IYYIWID');`,
					Expected: []sql.Row{{"2006-01-01 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('05527', 'IYIWID');`,
					Expected: []sql.Row{{"2006-01-01 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('5527', 'IIWID');`,
					Expected: []sql.Row{{"2006-01-01 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2005364', 'IYYYIDDD');`,
					Expected: []sql.Row{{"2006-01-01 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('20050302', 'YYYYMMDD');`,
					Expected: []sql.Row{{"2005-03-02 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2005 03 02', 'YYYYMMDD');`,
					Expected: []sql.Row{{"2005-03-02 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp(' 2005 03 02', 'YYYYMMDD');`,
					Expected: []sql.Row{{"2005-03-02 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('  20050302', 'YYYYMMDD');`,
					Expected: []sql.Row{{"2005-03-02 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2011-12-18 11:38 AM', 'YYYY-MM-DD HH12:MI PM');`,
					Expected: []sql.Row{{"2011-12-18 11:38:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2011-12-18 11:38 PM', 'YYYY-MM-DD HH12:MI PM');`,
					Expected: []sql.Row{{"2011-12-18 23:38:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2011-12-18 11:38 A.M.', 'YYYY-MM-DD HH12:MI P.M.');`,
					Expected: []sql.Row{{"2011-12-18 11:38:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2011-12-18 11:38 P.M.', 'YYYY-MM-DD HH12:MI P.M.');`,
					Expected: []sql.Row{{"2011-12-18 23:38:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2011-12-18 11:38 +05', 'YYYY-MM-DD HH12:MI TZH');`,
					Expected: []sql.Row{{"2011-12-18 00:08:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2011-12-18 11:38 -05', 'YYYY-MM-DD HH12:MI TZH');`,
					Expected: []sql.Row{{"2011-12-18 10:08:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2011-12-18 11:38 +05:20', 'YYYY-MM-DD HH12:MI TZH:TZM');`,
					Expected: []sql.Row{{"2011-12-17 23:48:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2011-12-18 11:38 -05:20', 'YYYY-MM-DD HH12:MI TZH:TZM');`,
					Expected: []sql.Row{{"2011-12-18 10:28:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2011-12-18 11:38 20', 'YYYY-MM-DD HH12:MI TZM');`,
					Expected: []sql.Row{{"2011-12-18 04:48:00-06:30"}},
				},
				{
					Skip:        true, // TODO: support formatting TZ
					Query:       `SELECT to_timestamp('2011-12-18 11:38 PST', 'YYYY-MM-DD HH12:MI TZ');`,
					ExpectedErr: `formatting field "TZ" is only supported in to_char`,
				},
				{
					Query:    `SELECT to_timestamp('2018-11-02 12:34:56.025', 'YYYY-MM-DD HH24:MI:SS.MS');`,
					Expected: []sql.Row{{"2018-11-02 12:34:56.025-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('44-02-01 11:12:13 BC','YYYY-MM-DD HH24:MI:SS BC');`,
					Expected: []sql.Row{{"0044-02-01 11:12:13-06:30 BC"}},
				},
				{
					Query:    `SELECT to_timestamp('-44-02-01 11:12:13','YYYY-MM-DD HH24:MI:SS');`,
					Expected: []sql.Row{{"0044-02-01 11:12:13-06:30 BC"}},
				},
				{
					Query:    `SELECT to_timestamp('-44-02-01 11:12:13 BC','YYYY-MM-DD HH24:MI:SS BC');`,
					Expected: []sql.Row{{"0044-02-01 11:12:13-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2011-12-18 23:38:15', 'YYYY-MM-DD  HH24:MI:SS');`,
					Expected: []sql.Row{{"2011-12-18 23:38:15-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2011-12-18  23:38:15', 'YYYY-MM-DD  HH24:MI:SS');`,
					Expected: []sql.Row{{"2011-12-18 23:38:15-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2011-12-18   23:38:15', 'YYYY-MM-DD  HH24:MI:SS');`,
					Expected: []sql.Row{{"2011-12-18 23:38:15-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2011-12-18  23:38:15', 'YYYY-MM-DD HH24:MI:SS');`,
					Expected: []sql.Row{{"2011-12-18 23:38:15-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2011-12-18  23:38:15', 'YYYY-MM-DD  HH24:MI:SS');`,
					Expected: []sql.Row{{"2011-12-18 23:38:15-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2011-12-18  23:38:15', 'YYYY-MM-DD   HH24:MI:SS');`,
					Expected: []sql.Row{{"2011-12-18 23:38:15-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2000+   JUN', 'YYYY/MON');`,
					Expected: []sql.Row{{"2000-06-01 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('  2000 +JUN', 'YYYY/MON');`,
					Expected: []sql.Row{{"2000-06-01 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp(' 2000 +JUN', 'YYYY//MON');`,
					Expected: []sql.Row{{"2000-06-01 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2000  +JUN', 'YYYY//MON');`,
					Expected: []sql.Row{{"2000-06-01 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2000 + JUN', 'YYYY MON');`,
					Expected: []sql.Row{{"2000-06-01 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2000 ++ JUN', 'YYYY  MON');`,
					Expected: []sql.Row{{"2000-06-01 00:00:00-06:30"}},
				},
				{
					Query:       `SELECT to_timestamp('2000 + - JUN', 'YYYY  MON');`,
					ExpectedErr: `invalid value "-" for "MON"`,
				},
				{
					Query:    `SELECT to_timestamp('2000 + + JUN', 'YYYY   MON');`,
					Expected: []sql.Row{{"2000-06-01 00:00:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2000 -10', 'YYYY TZH');`,
					Expected: []sql.Row{{"2000-01-01 03:30:00-06:30"}},
				},
				{
					Query:    `SELECT to_timestamp('2000 -10', 'YYYY  TZH');`,
					Expected: []sql.Row{{"1999-12-31 07:30:00-06:30"}},
				},
				{
					Query:       `SELECT to_timestamp('2005527', 'YYYYIWID');`,
					ExpectedErr: "invalid combination of date conventions",
				},
				{
					Query:       `SELECT to_timestamp('19971', 'YYYYMMDD');`,
					ExpectedErr: `source string too short for "MM" formatting field`,
				},
				{
					Query:       `SELECT to_timestamp('19971)24', 'YYYYMMDD');`,
					ExpectedErr: `invalid value "1)" for "MM"`,
				},
				{
					Query:       `SELECT to_timestamp('Friday 1-January-1999', 'DY DD MON YYYY');`,
					ExpectedErr: `invalid value "da" for "DD"`,
				},
				{
					Query:       `SELECT to_timestamp('Fri 1-January-1999', 'DY DD MON YYYY');`,
					ExpectedErr: `invalid value "uary" for "YYYY"`,
				},
				{
					Query:    `SELECT to_timestamp('Fri 1-Jan-1999', 'DY DD MON YYYY');`,
					Expected: []sql.Row{{"1999-01-01 00:00:00-06:30"}},
				},
				{
					Query:       `SELECT to_timestamp('1997-11-Jan-16', 'YYYY-MM-Mon-DD');`,
					ExpectedErr: `conflicting values for "Mon" field in formatting string`,
				},
				{
					Query:       `SELECT to_timestamp('199711xy', 'YYYYMMDD');`,
					ExpectedErr: `invalid value "xy" for "DD"`,
				},
				{
					Query:       `SELECT to_timestamp('10000000000', 'FMYYYY');`,
					ExpectedErr: `value for "YYYY" in source string is out of range`,
				},
				{
					Query:       `SELECT to_timestamp('2016-06-13 25:00:00', 'YYYY-MM-DD HH24:MI:SS');`,
					ExpectedErr: `date/time field value out of range`,
				},
				{
					Query:       `SELECT to_timestamp('2016-06-13 15:60:00', 'YYYY-MM-DD HH24:MI:SS');`,
					ExpectedErr: `date/time field value out of range`,
				},
				{
					Query:       `SELECT to_timestamp('2016-06-13 15:50:60', 'YYYY-MM-DD HH24:MI:SS');`,
					ExpectedErr: `date/time field value out of range`,
				},
				{
					Query:    `SELECT to_timestamp('2016-06-13 15:50:55', 'YYYY-MM-DD HH24:MI:SS');`,
					Expected: []sql.Row{{"2016-06-13 15:50:55-06:30"}},
				},
				{
					Query:       `SELECT to_timestamp('2016-06-13 15:50:55', 'YYYY-MM-DD HH:MI:SS');`,
					ExpectedErr: `hour "15" is invalid for the 12-hour clock`,
				},
				{
					Query:       `SELECT to_timestamp('2016-13-01 15:50:55', 'YYYY-MM-DD HH24:MI:SS');`,
					ExpectedErr: `date/time field value out of range`,
				},
				{
					Query:       `SELECT to_timestamp('2016-02-30 15:50:55', 'YYYY-MM-DD HH24:MI:SS');`,
					ExpectedErr: `date/time field value out of range`,
				},
				{
					Query:    `SELECT to_timestamp('2016-02-29 15:50:55', 'YYYY-MM-DD HH24:MI:SS');`,
					Expected: []sql.Row{{"2016-02-29 15:50:55-06:30"}},
				},
				{
					Query:       `SELECT to_timestamp('2015-02-29 15:50:55', 'YYYY-MM-DD HH24:MI:SS');`,
					ExpectedErr: `date/time field value out of range`,
				},
				{
					Query:    `SELECT to_timestamp('2015-02-11 86000', 'YYYY-MM-DD SSSS');`,
					Expected: []sql.Row{{"2015-02-11 23:53:20-06:30"}},
				},
				{
					Query:       `SELECT to_timestamp('2015-02-11 86400', 'YYYY-MM-DD SSSS');`,
					ExpectedErr: `date/time field value out of range`,
				},
				{
					Query:    `SELECT to_timestamp('2015-02-11 86000', 'YYYY-MM-DD SSSSS');`,
					Expected: []sql.Row{{"2015-02-11 23:53:20-06:30"}},
				},
				{
					Query:       `SELECT to_timestamp('2015-02-11 86400', 'YYYY-MM-DD SSSSS');`,
					ExpectedErr: `date/time field value out of range`,
				},
				{
					Query: `SET timezone to '+06:30';`,
				},
			},
		},
		{
			Name: "current_time and now functions",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT now()::timetz::text = current_time()::text;`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Skip:     true, // TODO: support precision
					Query:    `SELECT now()::timetz(4)::text = current_time(5)::text;`,
					Expected: []sql.Row{{false}},
				},
				{
					Query:    `SELECT length(to_char(current_date + 'now'::timetz, 'HH24:MI:SS.USTZH:TZM'));`,
					Expected: []sql.Row{{int32(21)}},
				},
				{
					Query: `SELECT length('now'::timetz::text) > length('now'::time::text);`,
					// Direct ::text casts trim trailing zeros from microseconds, making the length variable.
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT length(to_char('now'::time, 'HH24:MI:SS.US'));`,
					Expected: []sql.Row{{int32(15)}},
				},
			},
		},
		{
			Name: "make_timestamp",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT make_timestamp(2014, 12, 28, 6, 30, 45.887);`,
					Expected: []sql.Row{{"2014-12-28 06:30:45.887"}},
				},
				{
					Query:    `SELECT make_timestamp(-44, 3, 15, 12, 30, 15);`,
					Expected: []sql.Row{{"0044-03-15 12:30:15 BC"}},
				},
				{
					Query:    `SELECT make_timestamp(-1, 3, 15, 12, 30, 15);`,
					Expected: []sql.Row{{"0001-03-15 12:30:15 BC"}},
				},
				{
					Query:       `select make_timestamp(0, 7, 15, 12, 30, 15);`,
					ExpectedErr: `date field value out of range`,
				},
				{
					Query:       `select make_timestamp(2000, 0, 15, 12, 30, 15);`,
					ExpectedErr: `date field value out of range`,
				},
				{
					Query:       `select make_timestamp(2000, 7, 32, 12, 30, 15);`,
					ExpectedErr: `date field value out of range`,
				},
				{
					Query:       `select make_timestamp(2000, 7, 15, 25, 30, 15);`,
					ExpectedErr: `time field value out of range`,
				},
				{
					Query:       `select make_timestamp(2000, 7, 15, 2, 61, 15);`,
					ExpectedErr: `time field value out of range`,
				},
				{
					Query:       `select make_timestamp(2000, 7, 15, 25, 30, 61);`,
					ExpectedErr: `time field value out of range`,
				},
			},
		},
		{
			Name: "make_timestamptz",
			SetUpScript: []string{
				`SET timezone = '+06:30'`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT make_timestamptz(2014, 12, 28, 6, 30, 45.887);`,
					Expected: []sql.Row{{"2014-12-28 06:30:45.887-06:30"}},
				},
				{
					Query:    `SELECT make_timestamptz(-44, 3, 15, 12, 30, 15);`,
					Expected: []sql.Row{{"0044-03-15 12:30:15-06:30 BC"}},
				},
				{
					Query:    `SELECT make_timestamptz(-1, 3, 15, 12, 30, 15);`,
					Expected: []sql.Row{{"0001-03-15 12:30:15-06:30 BC"}},
				},
				{
					Query:       `select make_timestamptz(0, 7, 15, 12, 30, 15);`,
					ExpectedErr: `date field value out of range`,
				},
				{
					Query:       `SELECT make_timestamptz(1910, 12, 24, 0, 0, 0, 'Nehwon/Lankhmar');`,
					ExpectedErr: `time zone "Nehwon/Lankhmar" not recognized`,
				},
				{
					Query:    `SELECT make_timestamptz(1881, 12, 10, 0, 0, 0, 'Europe/Paris') AT TIME ZONE 'UTC';`,
					Expected: []sql.Row{{"1881-12-09 23:50:39"}},
				},
				{
					Query:    `SELECT make_timestamptz(2008, 12, 10, 10, 10, 10, 'EST');`,
					Expected: []sql.Row{{"2008-12-10 08:40:10-06:30"}},
				},
			},
		},
		{
			Name: "date_bin",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT date_bin('5 min'::interval, timestamp '2020-02-01 01:01:01', timestamp '2020-02-01 00:02:30');`,
					Expected: []sql.Row{{"2020-02-01 00:57:30"}},
				},
				{
					Query:       `SELECT date_bin('5 months'::interval, timestamp '2020-02-01 01:01:01', timestamp '2001-01-01');`,
					ExpectedErr: `timestamps cannot be binned into intervals containing months or years`,
				},
				{
					Query:       `SELECT date_bin('0 days'::interval, timestamp '1970-01-01 01:00:00' , timestamp '1970-01-01 00:00:00');`,
					ExpectedErr: `stride must be greater than zero`,
				},
			},
		},
		{
			// https://github.com/dolthub/doltgresql/issues/3090
			Name: "timestamp/timestamptz minus interval with day component",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT timestamp '2026-08-15 12:00:00' - interval '90 days';`,
					Expected: []sql.Row{{"2026-05-17 12:00:00"}},
				},
				{
					Query:    `SELECT timestamptz '2026-08-15 12:00:00+00' - interval '90 days';`,
					Expected: []sql.Row{{"2026-05-17 12:00:00+00"}},
				},
				{
					Query:    `SELECT timestamp '2026-08-15 12:00:00' - interval '1 hour';`,
					Expected: []sql.Row{{"2026-08-15 11:00:00"}},
				},
				{
					Query:    `SELECT (timestamp '2026-08-15 12:00:00' - interval '90 days') = timestamp '2026-08-15 12:00:00';`,
					Expected: []sql.Row{{"f"}},
				},
			},
		},
		{
			// https://github.com/dolthub/doltgresql/issues/3163
			Name: "timestamp/timestamptz plus/minus interval normalizes month-end overflow",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT timestamp '2026-03-31 12:00:00' - interval '1 month';`,
					Expected: []sql.Row{{"2026-02-28 12:00:00"}},
				},
				{
					Query:    `SELECT timestamptz '2026-03-31 12:00:00+00' - interval '1 month';`,
					Expected: []sql.Row{{"2026-02-28 12:00:00+00"}},
				},
				{
					Query:    `SELECT timestamp '2026-03-15 12:00:00' - interval '1 month';`,
					Expected: []sql.Row{{"2026-02-15 12:00:00"}},
				},
				{
					Query:    `SELECT timestamp '2026-01-31 00:00:00' + interval '1 month';`,
					Expected: []sql.Row{{"2026-02-28 00:00:00"}},
				},
			},
		},
		{
			// https://github.com/dolthub/doltgresql/pull/3162#discussion_r3825271782
			Name: "timestamp/timestamptz plus/minus interval preserves sub-second precision",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT timestamp '2026-08-15 12:00:00.750000' - interval '0.250000 seconds';`,
					Expected: []sql.Row{{"2026-08-15 12:00:00.5"}},
				},
				{
					Query:    `SELECT timestamptz '2026-08-15 12:00:00.750000+00' - interval '0.250000 seconds';`,
					Expected: []sql.Row{{"2026-08-15 12:00:00.5+00"}},
				},
				{
					Query:    `SELECT timestamp '2026-08-15 12:00:00.5' + interval '0.25 seconds';`,
					Expected: []sql.Row{{"2026-08-15 12:00:00.75"}},
				},
			},
		},
		{
			// https://github.com/dolthub/doltgresql/pull/3162
			Name: "timestamp/timestamptz plus/minus interval errors on out-of-range results",
			Assertions: []ScriptTestAssertion{
				{
					Query:       `SELECT timestamp '2026-01-01' + interval '1000000000 years';`,
					ExpectedErr: "timestamp out of range",
				},
				{
					Query:       `SELECT timestamp '2026-01-01' - interval '1000000000 years';`,
					ExpectedErr: "timestamp out of range",
				},
				{
					Query:       `SELECT timestamptz '2026-01-01+00' + interval '1000000000 years';`,
					ExpectedErr: "timestamp out of range",
				},
				{
					// Confirms the session/connection survives an out-of-range error.
					Query:    `SELECT timestamp '2026-01-01' + interval '1 day';`,
					Expected: []sql.Row{{"2026-01-02 00:00:00"}},
				},
				{
					// A large interval that stays within the supported range should still work.
					Query:    `SELECT timestamp '2026-01-01' + interval '290000 years';`,
					Expected: []sql.Row{{"292026-01-01 00:00:00"}},
				},
			},
		},
		{
			// https://github.com/dolthub/doltgresql/issues/3705
			Name: "date minus interval uses calendar months",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT '2024-03-15'::DATE - INTERVAL '1 month';`,
					Expected: []sql.Row{{"2024-02-15 00:00:00"}},
				},
				{
					Query:    `SELECT '2024-03-31'::DATE - INTERVAL '1 month';`,
					Expected: []sql.Row{{"2024-02-29 00:00:00"}},
				},
				{
					Query:    `SELECT '2024-02-29'::DATE - INTERVAL '1 year';`,
					Expected: []sql.Row{{"2023-02-28 00:00:00"}},
				},
				{
					Query:    `SELECT '2024-03-15'::DATE + INTERVAL '-1 month';`,
					Expected: []sql.Row{{"2024-02-15 00:00:00"}},
				},
				{
					Query:    `SELECT '2024-03-15'::TIMESTAMP - INTERVAL '1 month';`,
					Expected: []sql.Row{{"2024-02-15 00:00:00"}},
				},
				{
					Query:    `SELECT '2024-03-15'::DATE - INTERVAL '-1 month';`,
					Expected: []sql.Row{{"2024-04-15 00:00:00"}},
				},
				{
					Query:    `SELECT '2024-03-15'::DATE - INTERVAL '1 year 2 months 3 days 04:05:06.789';`,
					Expected: []sql.Row{{"2023-01-11 19:54:53.211"}},
				},
				{
					Query:           `SELECT '4714-11-24 BC'::DATE - INTERVAL '1 day';`,
					ExpectedErr:     "timestamp out of range",
					ExpectedErrCode: "22008",
				},
			},
		},
		{
			Name: "date and timestamptz conversions use the session time zone",
			SetUpScript: []string{
				`CREATE TABLE ev (id INT PRIMARY KEY, at TIMESTAMPTZ);`,
				`INSERT INTO ev VALUES (1, '2024-03-05 20:00:00-08');`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SET TIME ZONE 'America/Los_Angeles';`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT '2024-03-05'::DATE::TIMESTAMPTZ::TEXT;`,
					Expected: []sql.Row{{"2024-03-05 00:00:00-08"}},
				},
				{
					Query:    `SELECT TO_CHAR('2024-03-05'::DATE, 'YYYY-MM-DD');`,
					Expected: []sql.Row{{"2024-03-05"}},
				},
				{
					Query:    `SELECT id FROM ev WHERE at >= '2024-03-05'::DATE AND at < '2024-03-06'::DATE;`,
					Expected: []sql.Row{{1}},
				},
				{
					Query:    `SELECT '2024-03-06 02:00:00+00'::TIMESTAMPTZ::DATE::TEXT;`,
					Expected: []sql.Row{{"2024-03-05"}},
				},
				{
					Query: `SELECT '2024-03-05 00:00:00-08'::TIMESTAMPTZ = '2024-03-05'::DATE, '2024-03-05'::DATE = '2024-03-05 00:00:00-08'::TIMESTAMPTZ, ` +
						`at <> '2024-03-05'::DATE, '2024-03-06'::DATE <> at, at > '2024-03-05'::DATE, '2024-03-06'::DATE > at, ` +
						`at <= '2024-03-05'::DATE, '2024-03-06'::DATE <= at, '2024-03-05'::DATE < at, '2024-03-06'::DATE >= at FROM ev;`,
					Expected: []sql.Row{{"t", "t", "t", "t", "t", "t", "f", "f", "t", "t"}},
				},
				{
					Query:    `SET TIME ZONE 'Asia/Tokyo';`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT '2024-03-05'::DATE::TIMESTAMPTZ::TEXT;`,
					Expected: []sql.Row{{"2024-03-05 00:00:00+09"}},
				},
				{
					Query:    `SELECT '2024-03-05 20:00:00+00'::TIMESTAMPTZ::DATE::TEXT;`,
					Expected: []sql.Row{{"2024-03-06"}},
				},
				{
					Query:    `SELECT TO_CHAR('2024-03-05'::DATE, 'YYYY-MM-DD HH24');`,
					Expected: []sql.Row{{"2024-03-05 00"}},
				},
				{
					Query:    `SET TIME ZONE 'UTC';`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT '2024-03-05'::DATE::TIMESTAMPTZ::TEXT;`,
					Expected: []sql.Row{{"2024-03-05 00:00:00+00"}},
				},
				{
					Query:    `SELECT '2024-03-06 02:00:00+00'::TIMESTAMPTZ::DATE::TEXT;`,
					Expected: []sql.Row{{"2024-03-06"}},
				},
			},
		},
	})
}

func TestStringFunction(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "regexp_replace",
			SetUpScript: []string{
				`CREATE TABLE tt (s text);`,
				`INSERT INTO tt VALUES ('555-123-4567'), ('John Smith');`,
				`UPDATE tt SET s = regexp_replace(s, '(\w+) (\w+)', '\2, \1');`,
				`UPDATE tt SET s = regexp_replace(s, '-', '');`,
			},
			Assertions: []ScriptTestAssertion{
				{Query: `SELECT s FROM tt ORDER BY s;`, Expected: []sql.Row{{"555123-4567"}, {"Smith, John"}}},
				{Query: `SELECT regexp_replace('foobarbaz', 'b..', 'X');`, Expected: []sql.Row{{"fooXbaz"}}},
				{Query: `SELECT regexp_replace('foobarbaz', 'b..', 'X', 'g');`, Expected: []sql.Row{{"fooXX"}}},
				{Query: `SELECT regexp_replace('foobarbaz', 'b(..)', 'X\1Y', 'g');`, Expected: []sql.Row{{"fooXarYXazY"}}},
				{Query: `SELECT regexp_replace('fooBARbaz', 'bar', 'X', 'i');`, Expected: []sql.Row{{"fooXbaz"}}},
				{Query: `SELECT regexp_replace('fooBARbaz', 'b..', 'X', 'gi');`, Expected: []sql.Row{{"fooXX"}}},
				{Query: `SELECT regexp_replace('abc', 'b', '[\&]');`, Expected: []sql.Row{{"a[b]c"}}},
				{Query: `SELECT regexp_replace('abc', 'b', '\\');`, Expected: []sql.Row{{`a\c`}}},
				{Query: `SELECT regexp_replace('abc', 'b', '\q');`, Expected: []sql.Row{{`a\qc`}}},
				{Query: `SELECT regexp_replace('abc', 'b', 'x\');`, Expected: []sql.Row{{`ax\c`}}},
				{Query: `SELECT regexp_replace('abc', '(b)', '<\2>');`, Expected: []sql.Row{{"a<>c"}}},
				{Query: `SELECT regexp_replace('abc', '(b)', '$1');`, Expected: []sql.Row{{"a$1c"}}},
				{Query: `SELECT regexp_replace('abc', 'x*', '-', 'g');`, Expected: []sql.Row{{"-a-b-c-"}}},
				{Query: `SELECT regexp_replace('abc', 'b*', '-', 'g');`, Expected: []sql.Row{{"-a-c-"}}},
				{Query: `SELECT regexp_replace('abc', 'x', 'y');`, Expected: []sql.Row{{"abc"}}},
				{Query: `SELECT regexp_replace('a.b', '.', 'x', 'gq');`, Expected: []sql.Row{{"axb"}}},
				{Query: `SELECT regexp_replace(NULL, 'b', 'x');`, Expected: []sql.Row{{nil}}},
				{Query: `SELECT regexp_replace('abc', 'b', 'x', NULL);`, Expected: []sql.Row{{nil}}},
				{Query: `SELECT regexp_replace('abc', 'b', 'x', 'z');`, ExpectedErr: `invalid regular expression option: "z"`},
				{Query: `SELECT regexp_replace('abc', '(?i)B', 'x');`, Expected: []sql.Row{{"axc"}}},
				{Query: `SELECT regexp_replace('abc', '(?g)b', 'x');`, ExpectedErr: `invalid embedded option`},
				{Query: `SELECT regexp_replace('a.b.c', '\.', '-', 'g');`, Expected: []sql.Row{{"a-b-c"}}},
				{Query: `SELECT regexp_replace('a.b.c', '***=.', '-', 'g');`, Expected: []sql.Row{{"a-b-c"}}},
				{Query: `SELECT regexp_replace('foobar', 'o b  # comment', '_', 'x');`, Expected: []sql.Row{{"fo_ar"}}},
				{Query: `SELECT regexp_replace('日本語日本語', '本', 'X', 'g');`, Expected: []sql.Row{{"日X語日X語"}}},
				{Query: `SELECT regexp_replace('aaa', 'a', '\&\&', 'g');`, Expected: []sql.Row{{"aaaaaa"}}},
				{Query: `SELECT regexp_replace('2026-11-20', '(\d+)-(\d+)-(\d+)', '\3/\2/\1');`, Expected: []sql.Row{{"20/11/2026"}}},
				{Query: `SELECT regexp_replace('ab', '(a)|(b)', '[\1\2]', 'g');`, Expected: []sql.Row{{"[a][b]"}}},
				{Query: `SELECT regexp_replace('', 'x*', '-');`, Expected: []sql.Row{{"-"}}},
				{Query: `SELECT regexp_replace('abc', '(', 'x');`, ExpectedErr: `invalid regular expression`},
				{Query: `SELECT regexp_split_to_array('a,b', ',', 'g');`, ExpectedErr: `does not support the "global" option`},
				{Query: `SELECT regexp_replace(s, '\s+', '', 'g') FROM (VALUES ('a b  c'), (' d ')) v(s) ORDER BY 1;`, Expected: []sql.Row{{"abc"}, {"d"}}},
				{Query: `SELECT regexp_replace('A PostgreSQL function', 'A|e|i|o|u', 'X', 1, 2);`, Expected: []sql.Row{{"A PXstgreSQL function"}}},
				{Query: `SELECT regexp_replace('A PostgreSQL function', 'a|e|i|o|u', 'X', 1, 3, 'i');`, Expected: []sql.Row{{"A PostgrXSQL function"}}},
				{Query: `SELECT regexp_replace('A PostgreSQL function', 'a|e|i|o|u', 'X', 1, 0, 'i');`, Expected: []sql.Row{{"X PXstgrXSQL fXnctXXn"}}},
				{Query: `SELECT regexp_replace('foobarbaz', 'b..', 'X', 1);`, Expected: []sql.Row{{"fooXbaz"}}},
				{Query: `SELECT regexp_replace('foobarbaz', 'b..', 'X', 5);`, Expected: []sql.Row{{"foobarX"}}},
				{Query: `SELECT regexp_replace('aaa', 'a', 'X', 2, 0);`, Expected: []sql.Row{{"aXX"}}},
				{Query: `SELECT regexp_replace('aaa', 'a', 'X', 1, 1, 'g');`, Expected: []sql.Row{{"Xaa"}}},
				{Query: `SELECT regexp_replace('abc', 'b', 'X', 1, 2);`, Expected: []sql.Row{{"abc"}}},
				{Query: `SELECT regexp_replace('abc', 'b', 'X', 10);`, Expected: []sql.Row{{"abc"}}},
				{Query: `SELECT regexp_replace('日本語日本語', '本', 'X', 3);`, Expected: []sql.Row{{"日本語日X語"}}},
				{Query: `SELECT regexp_replace('foobarbaz', 'b(..)', '<\1>', 1, 2);`, Expected: []sql.Row{{"foobar<az>"}}},
				{Query: `SELECT regexp_replace('abc', 'b', 'X', NULL, 1);`, Expected: []sql.Row{{nil}}},
				{Query: `SELECT regexp_replace('abc', 'b', 'X', 0);`, ExpectedErr: `invalid value for parameter "start": 0`},
				{Query: `SELECT regexp_replace('abc', 'b', 'X', 1, -1);`, ExpectedErr: `invalid value for parameter "n": -1`},
			},
		},
		{Name: "regexp_split_to_array", Assertions: []ScriptTestAssertion{
			{Query: `SELECT regexp_split_to_array('statement_timeout=1000', '=');`, Expected: []sql.Row{{"{statement_timeout,1000}"}}},
			{Query: `SELECT (regexp_split_to_array((regexp_split_to_array('default_transaction_isolation=read committed,serializable', '='))[2], ','))[1];`, Expected: []sql.Row{{"read committed"}}},
			{Query: `SELECT regexp_split_to_array('a,b;c', '[,;]');`, Expected: []sql.Row{{"{a,b,c}"}}},
			{Query: `SELECT regexp_split_to_array('a,b,c', '(,)');`, Expected: []sql.Row{{"{a,b,c}"}}},
			{Query: `SELECT regexp_split_to_array(',a,,b,', ',');`, Expected: []sql.Row{{"{\"\",a,\"\",b,\"\"}"}}},
			{Query: `SELECT regexp_split_to_array('abc', 'xyz');`, Expected: []sql.Row{{"{abc}"}}},
			{Query: `SELECT regexp_split_to_array('', ',');`, Expected: []sql.Row{{"{\"\"}"}}},
			{Query: `SELECT regexp_split_to_array('', '');`, Expected: []sql.Row{{"{\"\"}"}}},
			{Query: `SELECT regexp_split_to_array('abc', '');`, Expected: []sql.Row{{"{a,b,c}"}}},
			{Query: `SELECT regexp_split_to_array('abc', '^|$');`, Expected: []sql.Row{{"{abc}"}}},
			{Query: `SELECT regexp_split_to_array('abc', 'b*');`, Expected: []sql.Row{{"{a,c}"}}},
			{Query: `SELECT regexp_split_to_array('a b  c', E'\\s*');`, Expected: []sql.Row{{"{a,b,c}"}}},
			{Query: `SELECT regexp_split_to_array('日本語', '');`, Expected: []sql.Row{{"{日,本,語}"}}},
			{Query: `SELECT regexp_split_to_array('aXXbxxc', 'xx', 'i');`, Expected: []sql.Row{{"{a,b,c}"}}},
			{Query: `SELECT regexp_split_to_array('aXXbxxc', 'xx', 'ic');`, Expected: []sql.Row{{"{aXXb,c}"}}},
			{Query: `SELECT regexp_split_to_array('aXXbxxc', 'xx', 'ci');`, Expected: []sql.Row{{"{a,b,c}"}}},
			{Query: `SELECT regexp_split_to_array('a.b*c', '.', 'q');`, Expected: []sql.Row{{"{a,b*c}"}}},
			{Query: `SELECT regexp_split_to_array('a.b*c', '.', 'qi');`, Expected: []sql.Row{{"{a,b*c}"}}},
			{Query: `SELECT regexp_split_to_array('a,b', ',', 'e');`, Expected: []sql.Row{{"{a,b}"}}},
			{Query: `SELECT regexp_split_to_array('a+b++c', '+', 'b');`, Expected: []sql.Row{{"{a,b,\"\",c}"}}},
			{Query: `SELECT regexp_split_to_array('a,,b', E'\\(,\\)\\{2\\}', 'b');`, Expected: []sql.Row{{"{a,b}"}}},
			// BRE grouping and bounds require basic mode and one backslash in the pattern.
			{Query: `SELECT regexp_split_to_array('a,,b', $re$\(,\)\{2\}$re$, 'b');`, Expected: []sql.Row{{"{a,b}"}}},
			{Query: `SELECT regexp_split_to_array('a,,b', $re$\(,\)\{2\}$re$);`, Expected: []sql.Row{{`{"a,,b"}`}}},
			{Query: `SELECT regexp_split_to_array('a,,b', $re$\\(,\\)\\{2\\}$re$, 'b');`, Expected: []sql.Row{{`{"a,,b"}`}}},
			{Query: `SELECT regexp_split_to_array(E'a\nb', '.');`, Expected: []sql.Row{{"{\"\",\"\",\"\",\"\"}"}}},
			{Query: `SELECT regexp_split_to_array(E'a\nb', '.', 'n');`, Expected: []sql.Row{{"{\"\",\"\n\",\"\"}"}}},
			{Query: `SELECT regexp_split_to_array(E'a\nb', '.', 'p');`, Expected: []sql.Row{{"{\"\",\"\n\",\"\"}"}}},
			{Query: `SELECT regexp_split_to_array(E'a\nb', '.', 'w');`, Expected: []sql.Row{{"{\"\",\"\",\"\",\"\"}"}}},
			{Query: `SELECT regexp_split_to_array(E'a\nb', '.', 's');`, Expected: []sql.Row{{"{\"\",\"\",\"\",\"\"}"}}},
			{Query: `SELECT regexp_split_to_array(E'a\nb', '^', 'n');`, Expected: []sql.Row{{"{\"a\n\",b}"}}},
			{Query: `SELECT regexp_split_to_array(E'a\nb', '^', 'm');`, Expected: []sql.Row{{"{\"a\n\",b}"}}},
			{Query: `SELECT regexp_split_to_array(E'a\nb', '^', 'p');`, Expected: []sql.Row{{"{\"a\nb\"}"}}},
			{Query: `SELECT regexp_split_to_array(E'a\nb', '^', 'w');`, Expected: []sql.Row{{"{\"a\n\",b}"}}},
			{Query: `SELECT regexp_split_to_array(E'a\nb', '[^,]+', 'n');`, Expected: []sql.Row{{"{\"\",\"\n\",\"\"}"}}},
			{Query: `SELECT regexp_split_to_array('a,b;c', ' , | ; # delimiters', 'x');`, Expected: []sql.Row{{"{a,b,c}"}}},
			{Query: `SELECT regexp_split_to_array('a b#c', '[ #]', 'x');`, Expected: []sql.Row{{"{a,b,c}"}}},
			{Query: `SELECT regexp_split_to_array('a b', ' ', 'xt');`, Expected: []sql.Row{{"{a,b}"}}},
			{Query: `SELECT regexp_split_to_array('a,b', '[[:space:],]', 'x');`, Expected: []sql.Row{{"{a,b}"}}},
			{Query: `SELECT regexp_split_to_array('a[b c', $$\[ | \ $$, 'x');`, Expected: []sql.Row{{"{a,b,c}"}}},
			{Query: `SELECT regexp_split_to_array('a#b c', $$\# | \ $$, 'x');`, Expected: []sql.Row{{"{a,b,c}"}}},
			{Query: `SELECT regexp_split_to_array('a]b c', $$[\] ]$$, 'x');`, Expected: []sql.Row{{"{a,b,c}"}}},
			{Query: `SELECT regexp_split_to_array('a b', $$[[:space\:]]$$, 'x');`, ExpectedErr: "invalid regular expression", ExpectedErrCode: "2201B"},
			{Query: `SELECT regexp_split_to_array('a b', $$[[:space:\]]$$, 'x');`, ExpectedErr: "invalid regular expression", ExpectedErrCode: "2201B"},
			{Query: `SELECT regexp_split_to_array('aXXb', '(?i)xx');`, Expected: []sql.Row{{"{a,b}"}}},
			{Query: `SELECT regexp_split_to_array('aXXbxxc', '(?c)xx', 'i');`, Expected: []sql.Row{{"{aXXb,c}"}}},
			{Query: `SELECT regexp_split_to_array('a.b', '***=.', 'q');`, Expected: []sql.Row{{"{a.b}"}}},
			{Query: `SELECT regexp_split_to_array('a.b', '***:.', 'q');`, Expected: []sql.Row{{"{a.b}"}}},
			{Query: `SELECT regexp_split_to_array('aXXb', E'X\\+', 'b');`, Expected: []sql.Row{{"{aXXb}"}}},
			{Query: `SELECT regexp_split_to_array('aX+b', E'X\\+', 'b');`, Expected: []sql.Row{{"{a,b}"}}},
			{Query: `SELECT regexp_split_to_array('aX?b', E'X\\?', 'b');`, Expected: []sql.Row{{"{a,b}"}}},
			{Query: `SELECT regexp_split_to_array('aX|Yb', E'X\\|Y', 'b');`, Expected: []sql.Row{{"{a,b}"}}},
			{Query: `SELECT regexp_split_to_array('aXXb', '***:(?i)x');`, Expected: []sql.Row{{"{a,\"\",b}"}}},
			{Query: `SELECT regexp_split_to_array('a.b', '***=.');`, Expected: []sql.Row{{"{a,b}"}}},
			{Query: `SELECT regexp_split_to_array('a,b', '***:,', 'b');`, Expected: []sql.Row{{"{a,b}"}}},
			{Query: `SELECT regexp_split_to_array('abX', 'a|ab');`, Expected: []sql.Row{{"{\"\",X}"}}},
			{Query: `SELECT regexp_split_to_array('xabcy', 'a.*?c');`, Expected: []sql.Row{{"{x,y}"}}},
			{Query: `SELECT regexp_split_to_array(NULL, ',');`, Expected: []sql.Row{{nil}}},
			{Query: `SELECT regexp_split_to_array('abc', NULL);`, Expected: []sql.Row{{nil}}},
			{Query: `SELECT regexp_split_to_array('abc', ',', NULL);`, Expected: []sql.Row{{nil}}},
			{Query: `SELECT regexp_split_to_array(NULL, '[', 'g');`, Expected: []sql.Row{{nil}}},
			{Query: `SELECT regexp_split_to_array('a,b'::varchar, ','::text);`, Expected: []sql.Row{{"{a,b}"}}},
			{Query: `SELECT regexp_split_to_array('abc', '[');`, ExpectedErr: "invalid regular expression", ExpectedErrCode: "2201B"},
			{Query: `SELECT regexp_split_to_array('abc', ',','g');`, ExpectedErr: "does not support the \"global\" option", ExpectedErrCode: "22023"},
			{Query: `SELECT regexp_split_to_array('abc', ',','z');`, ExpectedErr: "invalid regular expression option", ExpectedErrCode: "22023"},
			{Query: `SELECT regexp_split_to_array('abc', ',','I');`, ExpectedErr: "invalid regular expression option", ExpectedErrCode: "22023"},
			{Query: `SELECT regexp_split_to_array('abc', ',',' i');`, ExpectedErr: "invalid regular expression option", ExpectedErrCode: "22023"},
			{Query: `SELECT regexp_split_to_array('abc'::text);`, ExpectedErr: "does not exist"},
			{Query: `SELECT regexp_split_to_array(123, ','::text);`, ExpectedErr: "does not exist"},
		}},
		{Name: "regexp_split_to_array rows", Assertions: []ScriptTestAssertion{
			{Query: `CREATE TABLE split_inputs (id int PRIMARY KEY, value text, delimiter text, flags text);`},
			{Query: `INSERT INTO split_inputs VALUES (1, 'aXb', 'x', 'i'), (2, 'c,d', ',', ''), (3, NULL, '[', 'g'), (4, 'text', NULL, ''), (5, 'text', ',', NULL);`},
			{Query: `SELECT id, regexp_split_to_array(value, delimiter, flags) FROM split_inputs ORDER BY id;`, Expected: []sql.Row{{int32(1), "{a,b}"}, {int32(2), "{c,d}"}, {int32(3), nil}, {int32(4), nil}, {int32(5), nil}}},
			{Query: `SELECT pg_catalog.regexp_split_to_array('a,b', ',');`, Expected: []sql.Row{{"{a,b}"}}},
			{Query: `SELECT regexp_split_to_array('a,b', ',', '', '');`, ExpectedErr: "does not exist"},
		}},
		{
			Name: "starts_with",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT starts_with('a.b', 'a.'), starts_with('axb', 'a.'), starts_with('abc', 'a%');`,
					Expected: []sql.Row{{"t", "f", "f"}},
				},
				{
					Query:    `SELECT starts_with('alphabet', 'alph');`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT starts_with('alphabet', 'pha'), starts_with('alphabet', 'alphabetical');`,
					Expected: []sql.Row{{"f", "f"}},
				},
				{
					Query:    `SELECT starts_with('alphabet', 'alphabet'), starts_with('Alphabet', 'alph');`,
					Expected: []sql.Row{{"t", "f"}},
				},
				{
					Query:    `SELECT starts_with('', ''), starts_with('abc', ''), starts_with('', 'a');`,
					Expected: []sql.Row{{"t", "t", "f"}},
				},
				{
					Query:    `SELECT starts_with(NULL, 'a'), starts_with('abc', NULL), starts_with(NULL, NULL);`,
					Expected: []sql.Row{{nil, nil, nil}},
				},
				{
					Query:    `SELECT starts_with('éclair', 'é'), starts_with('日本語', '日本'), starts_with('éclair', 'e');`,
					Expected: []sql.Row{{"t", "t", "f"}},
				},
				{
					Query:    `SELECT pg_catalog.starts_with('alphabet'::varchar, 'alph'::text), starts_with('alphabet'::name, 'alph');`,
					Expected: []sql.Row{{"t", "t"}},
				},
				{
					Query:    `SELECT starts_with('abc '::text, 'abc '), starts_with('abc '::char(4), 'abc ');`,
					Expected: []sql.Row{{"t", "f"}},
				},
				{
					Query:    `SELECT starts_with(nspname, 'pg_') FROM pg_catalog.pg_namespace WHERE nspname = 'pg_catalog';`,
					Expected: []sql.Row{{"t"}},
				},
			},
		},
		{
			Name: "starts_with invalid arguments",
			Assertions: []ScriptTestAssertion{
				{
					Query:       `SELECT starts_with();`,
					ExpectedErr: "function starts_with() does not exist",
				},
				{
					Query:       `SELECT starts_with('abc'::text);`,
					ExpectedErr: "function starts_with(text) does not exist",
				},
				{
					Query:       `SELECT starts_with('abc'::text, 'a'::text, 'b'::text);`,
					ExpectedErr: "function starts_with(text, text, text) does not exist",
				},
				{
					Query:       `SELECT starts_with(123, '1'::text);`,
					ExpectedErr: "function starts_with(integer, text) does not exist",
				},
				{
					Query:       `SELECT starts_with('true'::text, true);`,
					ExpectedErr: "function starts_with(text, boolean) does not exist",
				},
			},
		},
		{
			Name:        "use name type for text type input",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT ascii('name'::name)`,
					Expected: []sql.Row{{110}},
				},
				{
					Query:    "SELECT bit_length('name'::name);",
					Expected: []sql.Row{{32}},
				},
				{
					Query:    "SELECT btrim(' name  '::name);",
					Expected: []sql.Row{{"name"}},
				},
				{
					Query:    "SELECT initcap('name'::name);",
					Expected: []sql.Row{{"Name"}},
				},
				{
					Query:    "SELECT left('name'::name, 2);",
					Expected: []sql.Row{{"na"}},
				},
				{
					Query:    "SELECT length('name'::name);",
					Expected: []sql.Row{{4}},
				},
				{
					Query:    "SELECT lower('naMe'::name);",
					Expected: []sql.Row{{"name"}},
				},
				{
					Query:    "SELECT lpad('name'::name, 7, '*');",
					Expected: []sql.Row{{"***name"}},
				},
			},
		},
		{
			Name:        "quote_ident",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `select quote_ident('hi"bye');`,
					Expected: []sql.Row{{`"hi""bye"`}},
				},
				{
					Query:    `select quote_ident('hi""bye');`,
					Expected: []sql.Row{{`"hi""""bye"`}},
				},
				{
					Query:    `select quote_ident('hi"""bye');`,
					Expected: []sql.Row{{`"hi""""""bye"`}},
				},
				{
					Query:    `select quote_ident('hi"b"ye');`,
					Expected: []sql.Row{{`"hi""b""ye"`}},
				},
			},
		},
		{
			Name: "lpad and rpad",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT lpad('hi', 5, ''), lpad('hello', 3, ''), lpad('hi', 2, ''), lpad('', 3, '');`,
					Expected: []sql.Row{{"hi", "hel", "hi", ""}},
				},
				{
					Query:    `SELECT rpad('hi', 5, ''), rpad('hello', 3, ''), rpad('hi', 2, ''), rpad('', 3, '');`,
					Expected: []sql.Row{{"hi", "hel", "hi", ""}},
				},
				{
					Query:    `SELECT length(lpad('hi', 5, '')), length(rpad('hi', 5, '')), octet_length(rpad('日本', 5, '')), length(rpad('', 3, ''));`,
					Expected: []sql.Row{{2, 2, 6, 0}},
				},
				{
					Query:    `SELECT lpad('hi', 5, 'xy'), lpad('hello', 3, 'xy'), lpad('日本', 5, '語'), lpad('日本語', 2, ''), lpad('hi', 0, ''), lpad('hi', -1, '');`,
					Expected: []sql.Row{{"xyxhi", "hel", "語語語日本", "日本", "", ""}},
				},
				{
					Query:    `SELECT rpad('hi', 5, 'xy'), rpad('hello', 3, 'xy'), rpad('日本', 5, '語'), rpad('日本語', 2, ''), rpad('hi', 0, ''), rpad('hi', -1, '');`,
					Expected: []sql.Row{{"hixyx", "hel", "日本語語語", "日本", "", ""}},
				},
				{
					Query:    `SELECT lpad('hi', 5), rpad('hi', 5) || '|';`,
					Expected: []sql.Row{{"   hi", "hi   |"}},
				},
				{
					Query:    `SELECT id, lpad(s, n, f), rpad(s, n, f) FROM (VALUES (1, 'hi', 5, ''), (2, 'hello', 3, ''), (3, 'hi', 5, 'xy')) v(id, s, n, f) ORDER BY id;`,
					Expected: []sql.Row{{1, "hi", "hi"}, {2, "hel", "hel"}, {3, "xyxhi", "hixyx"}},
				},
			},
		},
		{
			Name:        "translate",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `select translate('12345', '143', 'ax');`,
					Expected: []sql.Row{{`a2x5`}},
				},
				{
					Query:    `select translate('12345', '143', 'axs');`,
					Expected: []sql.Row{{`a2sx5`}},
				},
				{
					Query:    `select translate('12345', '143', 'axsl');`,
					Expected: []sql.Row{{`a2sx5`}},
				},
				{
					Query:    `select translate('こんにちは', 'ん', 'a');`,
					Expected: []sql.Row{{`こaにちは`}},
				},
			},
		},
		{
			Name: "repeat",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT repeat('ab', 3), repeat('ab', 0), repeat('ab', -1), repeat('', 5), repeat('日', 2), repeat('ab', -2147483648);`,
					Expected: []sql.Row{{"ababab", "", "", "", "日日", ""}},
				},
				{
					Query:    `SELECT n, repeat('x', n), length(repeat('x', n)) FROM (VALUES (-3), (0), (2)) v(n) ORDER BY n;`,
					Expected: []sql.Row{{-3, "", 0}, {0, "", 0}, {2, "xx", 2}},
				},
			},
		},
		{
			Name:        "substring with integer arg",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT substr('hello', 2)`,
					Expected: []sql.Row{{"ello"}},
				},
				{
					Query:    `SELECT substring('hello', 2)`,
					Expected: []sql.Row{{"ello"}},
				},
			},
		},
		{
			Name:        "substring with integer args",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT substr('hello', 2, 3)`,
					Expected: []sql.Row{{"ell"}},
				},
				{
					Query:    `SELECT substring('hello', 2, 3)`,
					Expected: []sql.Row{{"ell"}},
				},
			},
		},
		{
			Name:        "substring with integer args, expanded form",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:       `SELECT substr('hello' from 2 for 3)`,
					ExpectedErr: "syntax error",
				},
				{
					Query:    `SELECT substring('hello' from 2 for 3)`,
					Expected: []sql.Row{{"ell"}},
				},
				{
					Query:       `SELECT substr('hello' from 2)`,
					ExpectedErr: "syntax error",
				},
				{
					Query:    `SELECT substring('hello' from 2)`,
					Expected: []sql.Row{{"ello"}},
				},
				{
					Query:       `SELECT substr('hello' for 3)`,
					ExpectedErr: "syntax error",
				},
				{
					Query:    `SELECT substring('hello' for 3)`,
					Skip:     true, // ERROR: function substring(unknown, bigint, integer) does not exist
					Expected: []sql.Row{{"hel"}},
				},
			},
		},
		{
			Name:        "substring with regex",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "SELECT substring('hello', 'l+')",
					Expected: []sql.Row{{"ll"}},
				},
				{
					Query:    "SELECT substring('hello' FROM 'l+')",
					Expected: []sql.Row{{"ll"}},
				},
				{
					Query:    `SELECT substring('hello.' similar 'hello#.' escape '#')`,
					Skip:     true, // syntax error
					Expected: []sql.Row{{"hello."}},
				},
				{
					Query:    `SELECT substring('Thomas' similar '%#"o_a#"_' escape '#')`,
					Skip:     true, // syntax error
					Expected: []sql.Row{{"oma"}},
				},
			},
		},
		{
			Name: "string_agg",
			SetUpScript: []string{
				"CREATE TABLE test (pk INT primary key, v1 INT, v2 TEXT);",
				"INSERT INTO test VALUES (1, 1, 'a'), (2, 2, 'b'), (3, 3, 'c'), (4, 4, 'd'), (5, 5, 'e');",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT string_agg(v1::text, ',') FROM test;`,
					Expected: []sql.Row{
						{"1,2,3,4,5"},
					},
				},
				{
					Query: `SELECT string_agg(v2, '|') FROM test;`,
					Expected: []sql.Row{
						{"a|b|c|d|e"},
					},
				},
				{
					Query: `SELECT STRING_AGG(concat(v1::text, v2), ' * ') FROM test;`,
					Expected: []sql.Row{
						{"1a * 2b * 3c * 4d * 5e"},
					},
				},
				{
					Skip:  true, // can't use expressions for separator because GROUP_CONCAT can't at the moment
					Query: `SELECT STRING_agg(concat(v1::text, v2), CONCAT(' *', ' ') ORDER BY V1 DESC) FROM test;`,
					Expected: []sql.Row{
						{"5e * 4d * 3c * 2b * 1a"},
					},
				},
				{
					Query:       `SELECT STRING_AGG(v2, '*', v1) FROM test;`,
					ExpectedErr: "string_agg requires two arguments",
				},
				{
					Query:       `SELECT STRING_AGG(v2) FROM test;`,
					ExpectedErr: "string_agg requires two arguments",
				},
				{
					Query: `SELECT STRING_AGG(concat(v1::text, v2), ' * '::text) FROM test;`,
					Expected: []sql.Row{
						{"1a * 2b * 3c * 4d * 5e"},
					},
				},
				{
					Query: `SELECT STRING_AGG(concat(v1::text, v2), 8::text) FROM test;`,
					Expected: []sql.Row{
						{"1a82b83c84d85e"},
					},
				},
			},
		},
		{
			Name: "string_agg is not cut at 1024 characters",
			SetUpScript: []string{
				"CREATE TABLE parts (id INT PRIMARY KEY, s TEXT);",
				"INSERT INTO parts SELECT g, repeat('x', 100) FROM generate_series(1, 50) AS g;",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "SELECT length(string_agg(s, '')) FROM parts;",
					Expected: []sql.Row{{5000}},
				},
				{
					Query:    "SELECT length(string_agg(s, ',' ORDER BY id)) FROM parts;",
					Expected: []sql.Row{{5049}},
				},
			},
		},
		{
			Name: "concat",
			Assertions: []ScriptTestAssertion{
				{ // https://github.com/dolthub/doltgresql/issues/2547
					Query:    `SELECT LENGTH(CONCAT('', NULL, ''));`,
					Expected: []sql.Row{{0}},
				},
				{
					Query:    `SELECT CONCAT('a', NULL, 'b');`,
					Expected: []sql.Row{{"ab"}},
				},
				{
					Query:    `SELECT CONCAT(1, 2, true);`,
					Expected: []sql.Row{{"12t"}},
				},
				{
					Query:    `SELECT CONCAT(1::int2, 2::int4, true::bool, false::text);`,
					Expected: []sql.Row{{"12tfalse"}},
				},
				{
					Query:    `SELECT CONCAT('b');`,
					Expected: []sql.Row{{"b"}},
				},
				{
					Query:    `SELECT CONCAT(NULL);`,
					Expected: []sql.Row{{""}},
				},
			},
		},
		{
			Name:        "encode",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT encode('\x1234567890abcdef00'::bytea, 'hex');`,
					Expected: []sql.Row{{"1234567890abcdef00"}},
				},
				{
					Query:    `SELECT encode('\x1234567890abcdef00'::bytea, 'base64');`,
					Expected: []sql.Row{{"EjRWeJCrze8A"}},
				},
				{
					Skip:     true, // TODO fix
					Query:    `SELECT encode('\x1234567890abcdef00'::bytea, 'escape');`,
					Expected: []sql.Row{{`\x124Vx\220\253\315\357\000`}},
				},
				{
					Query:    `SELECT encode(''::bytea, 'hex');`,
					Expected: []sql.Row{{""}},
				},
				{
					Query:    `SELECT encode('hello'::bytea, 'escape');`,
					Expected: []sql.Row{{"hello"}},
				},
				{
					Query:    `SELECT encode('\x5c'::bytea, 'escape');`,
					Expected: []sql.Row{{`\\`}},
				},
				{
					Query:       `SELECT encode('hello'::bytea, 'bogus');`,
					ExpectedErr: "unrecognized encoding",
				},
				{
					Query:    `SELECT encode(NULL, 'hex');`,
					Expected: []sql.Row{{nil}},
				},
			},
		},
		{
			Name: "convert_from and decode",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT convert_from('\x68656c6c6f'::BYTEA, 'UTF8'), convert_from(decode('68656c6c6f', 'hex'), 'UTF8'), convert_from('\xc3a9'::BYTEA, 'UTF8'), convert_from('\xe9'::BYTEA, 'LATIN1');`,
					Expected: []sql.Row{{"hello", "hello", "é", "é"}},
				},
				{
					Query:    `SELECT convert_from('\xa4a2'::BYTEA, 'EUC_JP'), convert_from('\x82a0'::BYTEA, 'SJIS');`,
					Expected: []sql.Row{{"あ", "あ"}},
				},
				{
					Query:    `SELECT decode('aGVsbG8=', 'base64'), decode('abc\000', 'escape'), decode('a\\b', 'escape'), decode('68 65', 'hex');`,
					Expected: []sql.Row{{[]byte("hello"), []byte{0x61, 0x62, 0x63, 0x00}, []byte(`a\b`), []byte("he")}},
				},
				{
					Query:       `SELECT convert_from('\xff'::BYTEA, 'UTF8');`,
					ExpectedErr: `invalid byte sequence for encoding "UTF8": 0xff`,
				},
				{
					Query:       `SELECT convert_from('\xa4'::BYTEA, 'EUC_JP');`,
					ExpectedErr: `invalid byte sequence for encoding "EUC_JP": 0xa4`,
				},
				{
					Query:       `SELECT convert_from('\x41a4'::BYTEA, 'EUC_JP');`,
					ExpectedErr: `invalid byte sequence for encoding "EUC_JP": 0xa4`,
				},
				{
					Query:       `SELECT convert_from('\xa4a2ff'::BYTEA, 'EUC_JP');`,
					ExpectedErr: `invalid byte sequence for encoding "EUC_JP": 0xff`,
				},
				{
					Query:       `SELECT convert_from('\x82'::BYTEA, 'SJIS');`,
					ExpectedErr: `invalid byte sequence for encoding "SJIS": 0x82`,
				},
				{
					Query:       `SELECT convert_from('\x68'::BYTEA, 'NOPE');`,
					ExpectedErr: `invalid source encoding name "NOPE"`,
				},
				{
					Query:       "SELECT decode('6', 'hex');",
					ExpectedErr: "invalid hexadecimal data: odd number of digits",
				},
				{
					Query:       "SELECT decode('6g', 'hex');",
					ExpectedErr: `invalid hexadecimal digit: "g"`,
				},
				{
					Query:       "SELECT decode('abc', 'nope');",
					ExpectedErr: `unrecognized encoding: "nope"`,
				},
			},
		},
		{
			Name:        "format",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT format('hello'), format('%s', 'a'), format('x %s y %s', 'a', 'b'), format('100%% %s', 'a');`,
					Expected: []sql.Row{{"hello", "a", "x a y b", "100% a"}},
				},
				{
					Query:    `SELECT format('%I', 'my table'), format('INSERT INTO %I VALUES (1)', 'log');`,
					Expected: []sql.Row{{`"my table"`, "INSERT INTO log VALUES (1)"}},
				},
				{
					Query:    `SELECT format('%I %I %I %I', 'Abc', 'user', 'select', 'a"b');`,
					Expected: []sql.Row{{`"Abc" "user" "select" "a""b"`}},
				},
				{
					Query:    `SELECT format('%L', 'it''s'), format('%L', 'a\b'), format('%L', 12);`,
					Expected: []sql.Row{{`'it''s'`, `E'a\\b'`, `'12'`}},
				},
				{
					Query:    `SELECT format('%s %s', 1, true), format('%s %L', ARRAY[true,false], true), format('%s', 'a', 'b');`,
					Expected: []sql.Row{{"1 t", "{t,f} 't'", "a"}},
				},
				{
					Query:    `SELECT format(NULL), format(NULL, 'a'), format('%s|%L|', NULL, NULL);`,
					Expected: []sql.Row{{nil, nil, "|NULL|"}},
				},
				{
					Query:    `SELECT format('%2$s %1$s %s', 'a', 'b');`,
					Expected: []sql.Row{{"b a b"}},
				},
				{
					Query:    `SELECT format('|%5s|%-5s|%*s|%-*s|%*s|', 'ab', 'cd', 4, 'ef', 4, 'gh', -4, 'ij');`,
					Expected: []sql.Row{{"|   ab|cd   |  ef|gh  |ij  |"}},
				},
				{
					Query:    `SELECT format('|%*s|', NULL, 'ab'), format('|%*s|', '3'::text, 'ab'), format('|%3s|', 'éé');`,
					Expected: []sql.Row{{"|ab|", "| ab|", "| éé|"}},
				},
				{
					Query:           `SELECT format(1234.5678, 2);`,
					ExpectedErr:     "function format(numeric, integer) does not exist",
					ExpectedErrCode: "42883",
				},
				{
					Query:           `SELECT format('%I', NULL);`,
					ExpectedErr:     "null values cannot be formatted as an SQL identifier",
					ExpectedErrCode: "22004",
				},
				{
					Query:           `SELECT format('%s');`,
					ExpectedErr:     "too few arguments for format()",
					ExpectedErrCode: "22023",
				},
				{
					Query:           `SELECT format('|%*2$s|%1$*2$s|', 'ab', 5);`,
					ExpectedErr:     "too few arguments for format()",
					ExpectedErrCode: "22023",
				},
				{
					Query:           `SELECT format('%');`,
					ExpectedErr:     "unterminated format() type specifier",
					ExpectedErrCode: "22023",
				},
				{
					Query:           `SELECT format('%1');`,
					ExpectedErr:     "unterminated format() type specifier",
					ExpectedErrCode: "22023",
				},
				{
					Query:           `SELECT format('%d', 1);`,
					ExpectedErr:     `unrecognized format() type specifier "d"`,
					ExpectedErrCode: "22023",
				},
				{
					Query:           `SELECT format('%é', 1);`,
					ExpectedErr:     `unrecognized format() type specifier "é"`,
					ExpectedErrCode: "22023",
				},
				{
					Query:           `SELECT format('%0$s', 1);`,
					ExpectedErr:     "format specifies argument 0, but arguments are numbered from 1",
					ExpectedErrCode: "22023",
				},
				{
					Query:           `SELECT format('%*0$s', 1);`,
					ExpectedErr:     "format specifies argument 0, but arguments are numbered from 1",
					ExpectedErrCode: "22023",
				},
				{
					Query:           `SELECT format('%*1s', 1);`,
					ExpectedErr:     `width argument position must be ended by "$"`,
					ExpectedErrCode: "22023",
				},
				{
					Query:           `SELECT format('%99999999999s', 1);`,
					ExpectedErr:     "number is out of range",
					ExpectedErrCode: "22003",
				},
				{
					Query:           `SELECT format('|%*s|', 'x'::text, 'ab');`,
					ExpectedErr:     `invalid input syntax for type integer: "x"`,
					ExpectedErrCode: "22P02",
					Skip:            true, // the int4 input error names the type int4 rather than integer
				},
				{
					Query:    `SELECT format('%s %s', VARIADIC ARRAY['a', 'b']);`,
					Expected: []sql.Row{{"a b"}},
					Skip:     true, // VARIADIC is not yet supported when calling a function
				},
				{
					Query:           `SELECT format('%2147483647s', 'a');`,
					ExpectedErr:     "out of memory",
					ExpectedErrCode: "54000",
				},
				{
					Query:           `SELECT format('%*s', -2147483647, 'a');`,
					ExpectedErr:     "out of memory",
					ExpectedErrCode: "54000",
				},
				{
					Query:           `SELECT format('%*s', -2147483648, 'a');`,
					ExpectedErr:     "number is out of range",
					ExpectedErrCode: "22003",
				},
				{
					Query:           `SELECT format('%1073741820s', 'a');`,
					ExpectedErr:     "invalid memory alloc request size 1073741824",
					ExpectedErrCode: "XX000",
					Skip:            true, // lengths just below the limit report out of memory instead
				},
			},
		},
		{
			Name: "format builds dynamic SQL in a trigger function",
			SetUpScript: []string{
				`CREATE TABLE t (id TEXT PRIMARY KEY);`,
				`CREATE TABLE log (v TEXT);`,
				`CREATE FUNCTION f() RETURNS TRIGGER LANGUAGE plpgsql AS $f$
BEGIN EXECUTE format('INSERT INTO %I VALUES (%L)', 'log', NEW.id); RETURN NULL; END $f$;`,
				`CREATE TRIGGER tr AFTER INSERT ON t FOR EACH ROW EXECUTE FUNCTION f();`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `INSERT INTO t VALUES ('a');`,
				},
				{
					Query:    `SELECT v FROM log;`,
					Expected: []sql.Row{{"a"}},
				},
			},
		},
		{
			Name: "format builds dynamic SQL in functions",
			SetUpScript: []string{
				`CREATE FUNCTION make_table(name TEXT) RETURNS TEXT LANGUAGE plpgsql AS $$
BEGIN
	IF to_regclass(format('%I', name)) IS NULL THEN
		EXECUTE format('CREATE TABLE %I (id INT PRIMARY KEY, note TEXT)', name);
		RETURN 'created';
	END IF;
	RETURN 'exists';
END;
$$;`,
				`CREATE FUNCTION add_note(name TEXT, id INT, note TEXT) RETURNS TEXT LANGUAGE plpgsql AS $$
DECLARE
	stmt TEXT := format('INSERT INTO %I VALUES (%s, %L)', name, id, note);
BEGIN
	EXECUTE stmt;
	RETURN stmt;
END;
$$;`,
				`CREATE FUNCTION count_rows(name TEXT) RETURNS BIGINT LANGUAGE plpgsql AS $$
DECLARE
	n BIGINT;
BEGIN
	EXECUTE format('SELECT count(*) FROM %I', name) INTO n;
	RETURN n;
END;
$$;`,
				`CREATE FUNCTION count_notes(name TEXT, note TEXT) RETURNS BIGINT LANGUAGE plpgsql AS $$
DECLARE
	n BIGINT;
BEGIN
	EXECUTE format('SELECT count(*) FROM %I WHERE note = $1', name) INTO n USING note;
	RETURN n;
END;
$$;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT make_table('My Table');`,
					Expected: []sql.Row{{"created"}},
				},
				{
					Query:    `SELECT make_table('My Table');`,
					Expected: []sql.Row{{"exists"}},
				},
				{
					Query:    `SELECT make_table('plain');`,
					Expected: []sql.Row{{"created"}},
				},
				{
					Query:    `SELECT add_note('My Table', 1, 'it''s');`,
					Expected: []sql.Row{{`INSERT INTO "My Table" VALUES (1, 'it''s')`}},
				},
				{
					Query:    `SELECT add_note('My Table', 2, NULL);`,
					Expected: []sql.Row{{`INSERT INTO "My Table" VALUES (2, NULL)`}},
				},
				{
					Query:    `SELECT add_note('My Table', 3, 'back\slash');`,
					Expected: []sql.Row{{`INSERT INTO "My Table" VALUES (3, E'back\\slash')`}},
				},
				{
					Query:    `SELECT * FROM "My Table" ORDER BY id;`,
					Expected: []sql.Row{{1, "it's"}, {2, nil}, {3, `back\slash`}},
				},
				{
					Query:    `SELECT count_rows('My Table'), count_rows('plain');`,
					Expected: []sql.Row{{3, 0}},
				},
				{
					Query:    `SELECT count_notes('My Table', 'it''s'), count_notes('My Table', 'nope');`,
					Expected: []sql.Row{{1, 0}},
					Skip:     true, // a $1 inside a string literal is replaced by the function's first argument
				},
				{
					Query: `DO $$
BEGIN
	EXECUTE format('UPDATE %1$I SET note = %2$L WHERE note IS NULL OR note <> %2$L', 'My Table', 'same');
END;
$$;`,
				},
				{
					Query:    `SELECT * FROM "My Table" ORDER BY id;`,
					Expected: []sql.Row{{1, "same"}, {2, "same"}, {3, "same"}},
				},
				{
					Query:           `SELECT add_note('missing', 1, 'x');`,
					ExpectedErr:     `relation "missing" does not exist`,
					ExpectedErrCode: "42P01",
					Skip:            true, // a missing table is reported as "table not found: missing"
				},
			},
		},
		{
			Name: "format builds dynamic SQL in an audit trigger",
			SetUpScript: []string{
				`CREATE TABLE src (id TEXT PRIMARY KEY);`,
				`CREATE TABLE audit (tbl TEXT, op TEXT, id TEXT);`,
				`CREATE FUNCTION audit_row() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
	EXECUTE format('INSERT INTO %I VALUES (%L, %L, %L)', 'audit', TG_TABLE_NAME, TG_OP, NEW.id);
	RETURN NEW;
END;
$$;`,
				`CREATE TRIGGER src_audit AFTER INSERT OR UPDATE ON src FOR EACH ROW EXECUTE FUNCTION audit_row();`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `INSERT INTO src VALUES ('a'), ('b''c');`,
				},
				{
					Query: `UPDATE src SET id = 'd' WHERE id = 'a';`,
				},
				{
					Query:    `SELECT * FROM audit ORDER BY op, id;`,
					Expected: []sql.Row{{"src", "INSERT", "a"}, {"src", "INSERT", "b'c"}, {"src", "UPDATE", "d"}},
				},
			},
		},
		{
			Name: "strpos and position count characters in multibyte text",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT strpos('héllo', 'l');`,
					Expected: []sql.Row{{3}},
				},
				{
					Query:    `SELECT position('テ' IN '日本語テキスト');`,
					Expected: []sql.Row{{4}},
				},
				{
					Query:    `SELECT strpos('hello', 'l');`,
					Expected: []sql.Row{{3}},
				},
				{
					Query:    `SELECT substr('héllo', strpos('héllo', 'l'));`,
					Expected: []sql.Row{{"llo"}},
				},
				{
					Query:    `SELECT substr('日本語テキスト', position('テ' IN '日本語テキスト'));`,
					Expected: []sql.Row{{"テキスト"}},
				},
				{
					Query:    `SELECT strpos('日本語', '');`,
					Expected: []sql.Row{{1}},
				},
				{
					Query:    `SELECT strpos('日本語', 'x');`,
					Expected: []sql.Row{{0}},
				},
			},
		},
		{
			// https://github.com/dolthub/doltgresql/issues/4173
			Name: "split_part field positions",
			Assertions: []ScriptTestAssertion{
				{Query: `SELECT split_part('a_b_c', '_', 1);`, Expected: []sql.Row{{"a"}}},
				{Query: `SELECT split_part('a_b_c', '_', 3);`, Expected: []sql.Row{{"c"}}},
				{Query: `SELECT split_part('a_b_c', '_', 4);`, Expected: []sql.Row{{""}}},
				{Query: `SELECT split_part('a_b_c', '_', -1);`, Expected: []sql.Row{{"c"}}},
				{Query: `SELECT split_part('a_b_c', '_', -3);`, Expected: []sql.Row{{"a"}}},
				{Query: `SELECT split_part('a_b_c', '_', -4);`, Expected: []sql.Row{{""}}},
				{Query: `SELECT split_part('ab', '', -1);`, Expected: []sql.Row{{"ab"}}},
				{Query: `SELECT split_part('a', '_', 2147483647);`, Expected: []sql.Row{{""}}},
				{Query: `SELECT split_part('a', '_', -2147483647);`, Expected: []sql.Row{{""}}},
				{Query: `SELECT split_part('a', '_', -2147483648);`, Expected: []sql.Row{{""}}},
				{Query: `SELECT split_part('ab', '', -2147483648);`, Expected: []sql.Row{{""}}},
				{Query: `SELECT split_part('a', '_', 0);`, ExpectedErr: "field position must not be zero"},
			},
		},
		{
			Name: "left and right with multibyte characters",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT LEFT('héllo', 2) AS l2, RIGHT('héllo', 4) AS r4;`,
					Expected: []sql.Row{{"hé", "éllo"}},
				},
				{
					Query:    `SELECT LEFT('日本語', 1) AS l1, OCTET_LENGTH(LEFT('日本語', 1)) AS bytes;`,
					Expected: []sql.Row{{"日", 3}},
				},
				{
					Query:    `SELECT LEFT('caté', -1) AS l, OCTET_LENGTH(LEFT('caté', -1)) AS bytes;`,
					Expected: []sql.Row{{"cat", 3}},
				},
				{
					Query:    `SELECT RIGHT('日本語', -1), LEFT('héllo', -2), RIGHT('héllo', -2), LEFT('日本語', 5), RIGHT('日本語', 5);`,
					Expected: []sql.Row{{"本語", "hél", "llo", "日本語", "日本語"}},
				},
			},
		},
	})
}

func TestParseIdent(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "signatures and array result",
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT parse_ident('public'), parse_ident('"SomeSchema".some_table');`,
					Expected:         []sql.Row{{"{public}", "{SomeSchema,some_table}"}},
					ExpectedColTypes: []id.Type{pgtypes.TextArray.ID, pgtypes.TextArray.ID},
				},
				{
					Query:    `SELECT parse_ident('Schema.Table'::text, true), parse_ident('Schema.Table'::text, false);`,
					Expected: []sql.Row{{"{schema,table}", "{schema,table}"}},
				},
				{
					Query:    `SELECT pg_catalog.parse_ident('public'), pg_catalog.parse_ident('"SomeSchema".some_table', false);`,
					Expected: []sql.Row{{"{public}", "{SomeSchema,some_table}"}},
				},
				{
					Query:    `SELECT to_regprocedure('pg_catalog.parse_ident(text, boolean)')::oid;`,
					Expected: []sql.Row{{1268}},
				},
				{
					Query:    `SELECT parse_ident('Schema.Table'::varchar), parse_ident('public'::name);`,
					Expected: []sql.Row{{"{schema,table}", "{public}"}},
				},
				{
					Query:    `SELECT (parse_ident('"SomeSchema".some_table'))[1], (parse_ident('"SomeSchema".some_table'))[2], (parse_ident('public'))[2];`,
					Expected: []sql.Row{{"SomeSchema", "some_table", nil}},
				},
				{
					Query:    `SELECT pg_typeof(parse_ident('public')), array_length(parse_ident('a.b.c.d.e'), 1);`,
					Expected: []sql.Row{{"text[]", 5}},
				},
				{
					Query:    `SELECT parse_ident($1::text, $2::boolean);`,
					BindVars: []any{`"SomeSchema".SomeTable(integer)`, false},
					Expected: []sql.Row{{"{SomeSchema,sometable}"}},
				},
			},
		},
		{
			Name: "quoted identifiers",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT parse_ident('"SomeSchema".someTable'), parse_ident('"SomeSchema"."SomeTable"');`,
					Expected: []sql.Row{{"{SomeSchema,sometable}", "{SomeSchema,SomeTable}"}},
				},
				{
					Query:    `SELECT (parse_ident('"schema.with.dots"."table name"'))[1], (parse_ident('"schema.with.dots"."table name"'))[2];`,
					Expected: []sql.Row{{"schema.with.dots", "table name"}},
				},
				{
					Query:    `SELECT (parse_ident('"a""b"."c""d"'))[1], (parse_ident('"a""b"."c""d"'))[2];`,
					Expected: []sql.Row{{`a"b`, `c"d`}},
				},
				{
					Query:    `SELECT (parse_ident('"""foo"""'))[1], (parse_ident('""""'))[1];`,
					Expected: []sql.Row{{`"foo"`, `"`}},
				},
				{
					Query:    `SELECT (parse_ident('"  spaced  "'))[1], (parse_ident('"123"'))[1], (parse_ident('"char"'))[1];`,
					Expected: []sql.Row{{"  spaced  ", "123", "char"}},
				},
				{
					Query:    `SELECT (parse_ident('"comma,brace{and}slash\"'))[1], (parse_ident('"O''Brien"'))[1];`,
					Expected: []sql.Row{{`comma,brace{and}slash\`, "O'Brien"}},
				},
				{
					Query:    `SELECT (parse_ident(E'"line\nnext"'))[1];`,
					Expected: []sql.Row{{"line\nnext"}},
				},
				{
					Query:    `SELECT parse_ident('"NULL"."a,b"');`,
					Expected: []sql.Row{{`{"NULL","a,b"}`}},
				},
			},
		},
		{
			Name: "unquoted identifiers and whitespace",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT parse_ident('_Schema9.Table$1'), parse_ident('select.from');`,
					Expected: []sql.Row{{"{_schema9,table$1}", "{select,from}"}},
				},
				{
					Query:    `SELECT parse_ident('  First . "  Second  " . Third  ');`,
					Expected: []sql.Row{{`{first,"  Second  ",third}`}},
				},
				{
					Query:    `SELECT parse_ident(E' \t\n\r\fFirst\t.\nSecond\r\f ');`,
					Expected: []sql.Row{{"{first,second}"}},
				},
				{
					// PostgreSQL folds ASCII letters, preserving non-ASCII case in UTF-8.
					Query:    `SELECT parse_ident('ÄBC.ÖDEF'), parse_ident('日本語.テーブル'), parse_ident('🐘.TABLE');`,
					Expected: []sql.Row{{"{Äbc,Ödef}", "{日本語,テーブル}", "{🐘,table}"}},
				},
				{
					// Identifier parsing does not perform Unicode normalization.
					Query:    "SELECT (parse_ident('E\u0301COLE'))[1];",
					Expected: []sql.Row{{"e\u0301cole"}},
				},
				{
					// Non-breaking spaces are identifier characters, not scanner whitespace.
					Query:    "SELECT (parse_ident('\u00a0FOO\u00a0'))[1];",
					Expected: []sql.Row{{"\u00a0foo\u00a0"}},
				},
			},
		},
		{
			Name: "non-strict trailing input",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT parse_ident('Schema.Function(integer, text)', false);`,
					Expected: []sql.Row{{"{schema,function}"}},
				},
				{
					Query:    `SELECT parse_ident('foo.boo[]', false), parse_ident('aaa.a%b', false);`,
					Expected: []sql.Row{{"{foo,boo}", "{aaa,a}"}},
				},
				{
					Query:    `SELECT parse_ident('foo bar.baz', false), parse_ident('foo;bar', false);`,
					Expected: []sql.Row{{"{foo}", "{foo}"}},
				},
				{
					Query:    `SELECT parse_ident('"Foo"bar', false), parse_ident('foo"bar', false);`,
					Expected: []sql.Row{{"{Foo}", "{foo}"}},
				},
				{
					Query:    `SELECT parse_ident('"Foo"."Bar" (integer)', false);`,
					Expected: []sql.Row{{"{Foo,Bar}"}},
				},
				{
					Query:    `SELECT parse_ident(E'foo\013bar', false), parse_ident('foo/*comment*/.bar', false);`,
					Expected: []sql.Row{{"{foo}", "{foo}"}},
				},
			},
		},
		{
			Name: "long identifiers",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT (parse_ident(repeat('A', 100)))[1];`,
					Expected: []sql.Row{{strings.Repeat("a", 100)}},
				},
				{
					Query:    `SELECT length((parse_ident('"' || repeat('X', 100) || '".' || repeat('Y', 100)))[1]), length((parse_ident('"' || repeat('X', 100) || '".' || repeat('Y', 100)))[2]);`,
					Expected: []sql.Row{{100, 100}},
				},
				{
					Query:    `SELECT length((parse_ident(repeat('Ä', 100)))[1]), octet_length((parse_ident(repeat('Ä', 100)))[1]);`,
					Expected: []sql.Row{{100, 200}},
				},
			},
		},
		{
			Name: "null arguments",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT parse_ident(NULL), parse_ident(NULL::text);`,
					Expected: []sql.Row{{nil, nil}},
				},
				{
					Query:    `SELECT parse_ident(NULL, true), parse_ident(NULL, false), parse_ident(NULL, NULL);`,
					Expected: []sql.Row{{nil, nil, nil}},
				},
				{
					Query:    `SELECT parse_ident('public', NULL::boolean), parse_ident('invalid..name', NULL::boolean);`,
					Expected: []sql.Row{{nil, nil}},
				},
			},
		},
		{
			Name: "column arguments",
			SetUpScript: []string{
				`CREATE TABLE parse_ident_inputs (id integer PRIMARY KEY, input text, strict_mode boolean);`,
				`INSERT INTO parse_ident_inputs VALUES (1, 'PUBLIC', true), (2, '"SomeSchema".SomeTable', false), (3, NULL, true), (4, 'invalid..name', NULL);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT id, parse_ident(input, strict_mode) FROM parse_ident_inputs ORDER BY id;`,
					Expected: []sql.Row{{1, "{public}"}, {2, "{SomeSchema,sometable}"}, {3, nil}, {4, nil}},
				},
				{
					Query:    `SELECT id, parse_ident(input) FROM parse_ident_inputs WHERE id < 4 ORDER BY id;`,
					Expected: []sql.Row{{1, "{public}"}, {2, "{SomeSchema,sometable}"}, {3, nil}},
				},
			},
		},
		{
			Name: "PostgREST computed relationship schema",
			SetUpScript: []string{
				`CREATE FUNCTION public.parse_ident_computed_rel(integer) RETURNS integer LANGUAGE SQL AS 'SELECT $1';`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT (parse_ident(p.pronamespace::regnamespace::text))[1] AS schema FROM pg_catalog.pg_proc p WHERE p.proname = 'parse_ident_computed_rel';`,
					Expected: []sql.Row{{"public"}},
				},
			},
		},
	})
}

func TestParseIdentInvalidInput(t *testing.T) {
	// These inputs must fail even in non-strict mode: no valid identifier was
	// found, or a dot requires another identifier, or the quoted part is invalid.
	invalidInputs := []string{
		`''`,
		`' '`,
		`E'\t\n\r\f'`,
		`'.'`,
		`'.foo'`,
		`'foo.'`,
		`'foo . '`,
		`'foo..bar'`,
		`'foo.123'`,
		`'123'`,
		`'$foo'`,
		`'""'`,
		`'"unterminated'`,
		`'foo."unterminated'`,
		`'foo.""'`,
		`E'\013foo'`,
		`'/*comment*/foo'`,
	}
	var assertions []ScriptTestAssertion
	for _, input := range invalidInputs {
		for _, mode := range []string{"", ", true", ", false"} {
			assertions = append(assertions, ScriptTestAssertion{
				Query:           fmt.Sprintf("SELECT parse_ident(%s%s);", input, mode),
				ExpectedErr:     "string is not a valid identifier",
				ExpectedErrCode: "22023",
			})
		}
	}
	RunScripts(t, []ScriptTest{{Name: "invalid identifiers in either mode", Assertions: assertions}})
}

func TestParseIdentStrictInput(t *testing.T) {
	// Both the default and explicit strict mode reject characters left after the
	// final identifier. Non-strict counterparts are covered in TestParseIdent.
	trailingInputs := []string{
		`'Schema.Function(integer, text)'`,
		`'foo.boo[]'`,
		`'aaa.a%b'`,
		`'foo bar.baz'`,
		`'foo;bar'`,
		`'"Foo"bar'`,
		`'foo"bar'`,
		`'"Foo"."Bar" (integer)'`,
		`E'foo\013bar'`,
		`'foo/*comment*/.bar'`,
	}
	var assertions []ScriptTestAssertion
	for _, input := range trailingInputs {
		for _, mode := range []string{"", ", true"} {
			assertions = append(assertions, ScriptTestAssertion{
				Query:           fmt.Sprintf("SELECT parse_ident(%s%s);", input, mode),
				ExpectedErr:     "string is not a valid identifier",
				ExpectedErrCode: "22023",
			})
		}
	}
	RunScripts(t, []ScriptTest{{Name: "strict trailing input", Assertions: assertions}})
}

func TestFormatFunctions(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "test to_char",
			SetUpScript: []string{
				`CREATE TABLE TIMESTAMP_TBL (d1 timestamp(2) without time zone);`,
				`INSERT INTO TIMESTAMP_TBL VALUES ('1997-02-10 17:32:01-0800');`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT to_char(timestamp '2021-09-15 21:43:56.123456789', 'YYYY-MM-DD HH24:MI:SS.MS');`,
					Expected: []sql.Row{
						{"2021-09-15 21:43:56.123"},
					},
				},
				{
					Query: `SELECT to_char(timestamp '2021-09-15 21:43:56.123456789', 'HH HH12 HH24 hh hh12 hh24 H h hH Hh');`,
					Expected: []sql.Row{
						{"09 09 21 09 09 21 H h hH Hh"},
					},
				},
				{
					Query: `SELECT to_char(timestamp '2021-09-15 21:43:56.123456789', 'MI mi M m');`,
					Expected: []sql.Row{
						{"43 43 M m"},
					},
				},
				{
					Query: `SELECT to_char(timestamp '2021-09-15 21:43:56.123456789', 'SS ss S s MS ms Ms mS US us Us uS');`,
					Expected: []sql.Row{
						{"56 56 S s 123 123 Ms mS 123457 123457 Us uS"},
					},
				},
				{
					Query: `SELECT to_char(timestamp '2021-09-15 21:43:56.123456789', 'Y,YYY y,yyy YYYY yyyy YYY yyy YY yy Y y');`,
					Expected: []sql.Row{
						{"2,021 2,021 2021 2021 021 021 21 21 1 1"},
					},
				},
				{
					Query: `SELECT to_char(timestamp '2021-09-15 21:43:56.123456789', 'MONTH Month month MON Mon mon MM mm Mm mM');`,
					Expected: []sql.Row{
						{"SEPTEMBER September september SEP Sep sep 09 09 Mm mM"},
					},
				},
				{
					Query: `SELECT to_char(timestamp '2021-09-15 21:43:56.123456789', 'DAY Day day DDD ddd DY Dy dy DD dd D d');`,
					Expected: []sql.Row{
						{"WEDNESDAY Wednesday wednesday 258 258 WED Wed wed 15 15 4 4"},
					},
				},
				{
					Query: `SELECT to_char(timestamp '2021-09-15 21:43:56.123456789', 'DAY Day day DDD ddd DY Dy dy DD dd D d');`,
					Expected: []sql.Row{
						{"WEDNESDAY Wednesday wednesday 258 258 WED Wed wed 15 15 4 4"},
					},
				},
				{
					Query: `SELECT to_char(timestamp '2021-09-15 21:43:56.123456789', 'IW iw');`,
					Expected: []sql.Row{
						{"37 37"},
					},
				},
				{
					Query: `SELECT to_char(timestamp '2021-09-15 21:43:56.123456789', 'AM PM am pm A.M. P.M. a.m. p.m.');`,
					Expected: []sql.Row{
						{"PM PM pm pm P.M. P.M. p.m. p.m."},
					},
				},
				{
					Query: `SELECT to_char(timestamp '2021-09-15 21:43:56.123456789', 'Q q');`,
					Expected: []sql.Row{
						{"3 3"},
					},
				},
				{
					Query: `SELECT to_char('2012-12-12 12:00'::timestamptz, 'YYYY-MM-DD SSSS');`,
					Expected: []sql.Row{
						{"2012-12-12 43200"},
					},
				},
				{
					Query: `SET timezone = '-06:30';`,
				},
				{
					Query: `SELECT to_char('2012-12-12 12:00'::timestamptz, 'YYYY-MM-DD HH:MI:SS TZH:TZM');`,
					Expected: []sql.Row{
						{"2012-12-12 12:00:00 +06:30"},
					},
				},
				{
					Query: `SELECT to_char('2012-12-12 12:00 -02:00'::timestamptz, 'YYYY-MM-DD HH:MI:SS TZH:TZM');`,
					Expected: []sql.Row{
						{"2012-12-12 08:30:00 +06:30"},
					},
				},
				{
					Query: `SELECT to_char('2012-12-12 12:00 -02:00'::timestamptz, 'TZ');`,
					Expected: []sql.Row{
						{""},
					},
				},
				{
					Query: `SET timezone = 'UTC';`,
				},
				{
					Query: `SELECT to_char('2012-12-12 12:00 -02:00'::timestamptz, 'TZ tz');`,
					Expected: []sql.Row{
						{"UTC utc"},
					},
				},
				{
					Query: `SELECT to_char(d1, 'Y,YYY YYYY YYY YY Y CC Q MM WW DDD DD D J') FROM TIMESTAMP_TBL;`,
					Expected: []sql.Row{
						{"1,997 1997 997 97 7 20 1 02 06 041 10 2 2450490"},
					},
				},
				{
					Query: `SELECT to_char(d1, 'DAY Day day DY Dy dy MONTH Month month RM MON Mon mon') FROM TIMESTAMP_TBL;`,
					Expected: []sql.Row{
						{`MONDAY    Monday    monday    MON Mon mon FEBRUARY  February  february  II   FEB Feb feb`},
					},
				},
			},
		},
	})
}

func TestUnknownFunctions(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name:        "unknown functions",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:       `SELECT unknown_func();`,
					ExpectedErr: `function: 'unknown_func' not found`,
				},
			},
		},
		{
			Name: "Unsupported group_concat syntax",
			SetUpScript: []string{
				"CREATE TABLE x (pk int)",
				"INSERT INTO x VALUES (1),(2),(3),(4),(NULL)",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       `SELECT group_concat(pk ORDER BY pk) FROM x;`,
					ExpectedErr: "is not yet supported", // error message is kind of nonsensical, we just want to make sure there isn't a panic
				},
			},
		},
	})
}

func TestSelectFromFunctions(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name:        "select * FROM functions",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT array_to_string(ARRAY[1, 2, 3, NULL, 5], ',', '*')`,
					Expected: []sql.Row{{"1,2,3,*,5"}},
				},
				{
					Query:    `SELECT * FROM array_to_string(ARRAY[1, 2, 3, NULL, 5], ',', '*')`,
					Expected: []sql.Row{{"1,2,3,*,5"}},
				},
				{
					Query:    `SELECT * FROM array_to_string(ARRAY[37.89, 1.2], '_');`,
					Expected: []sql.Row{{"37.89_1.2"}},
				},
				{
					Query:    `SELECT * FROM format_type('text'::regtype, 4);`,
					Expected: []sql.Row{{"text(4)"}},
				},
				{
					Query:    `SELECT * from format_type(874938247, 20);`,
					Expected: []sql.Row{{"???"}},
				},
				{
					Query: `SELECT * FROM to_char(timestamp '2021-09-15 21:43:56.123456789', 'IW iw');`,
					Expected: []sql.Row{
						{"37 37"},
					},
				},
				{
					Query: `SELECT * from format_type('text'::regtype, -1);`,
					Expected: []sql.Row{
						{"text"},
					},
				},
				{
					Query:    `SELECT "left" FROM left('name'::name, 2);`,
					Expected: []sql.Row{{"na"}},
				},
				{
					Query:    "SELECT length FROM length('name'::name);",
					Expected: []sql.Row{{4}},
				},
				{
					Query:    "SELECT lower FROM lower('naMe'::name);",
					Expected: []sql.Row{{"name"}},
				},
				{
					Query:    "SELECT * FROM lpad('name'::name, 7, '*');",
					Expected: []sql.Row{{"***name"}},
				},
			},
		},
		{
			Name: "test select  from dolt_ functions",
			Skip: true, // need a way for single-row functions to declare a schema like table functions do, maybe just by modeling them as table functions in the first place
			SetUpScript: []string{
				"CREATE TABLE test (pk INT primary key, v1 INT, v2 TEXT);",
				"INSERT INTO test VALUES (1, 1, 'a'), (2, 2, 'b'), (3, 3, 'c'), (4, 4, 'd'), (5, 5, 'e');",
				"call dolt_commit('-Am', 'first table');",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `select * from dolt_branch('newBranch')`,
					Expected: []sql.Row{{0}},
				},
				{
					Query:    `select status from dolt_checkout('newBranch')`,
					Expected: []sql.Row{{0}},
				},
				{
					Query: `insert into test values (6, 6, 'f')`,
				},
				{
					Query:    `select length(commit_hash) > 0 from (select commit_hash from dolt_commit('-Am', 'added f') as result)`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    "select dolt_checkout('main')",
					Expected: []sql.Row{{0}},
				},
				{
					Query:    `select fast_forward, conflicts from dolt_merge('newBranch')`,
					Expected: []sql.Row{{"t", 0}},
				},
			},
		},
	})
}

func TestSetReturningFunctions(t *testing.T) {
	RunScripts(
		t,
		[]ScriptTest{
			{
				Name: "generate_series",
				Assertions: []ScriptTestAssertion{
					{
						Query:    `SELECT generate_series(1,3)`,
						Expected: []sql.Row{{1}, {2}, {3}},
					},
					{
						Query:    `SELECT generate_series(1,6,2)`,
						Expected: []sql.Row{{1}, {3}, {5}},
					},
					{
						Query:       `SELECT generate_series(1::int4,6::int4,0::int4)`,
						ExpectedErr: "step size cannot equal zero",
					},
					{
						Query:    `SELECT generate_series(6,1,-2)`,
						Expected: []sql.Row{{6}, {4}, {2}},
					},
					{
						Query:    `SELECT generate_series(1.5,6,2)`,
						Expected: []sql.Row{{Numeric("1.5")}, {Numeric("3.5")}, {Numeric("5.5")}},
					},
					{
						Query:       `SELECT generate_series(1::int8,6::int8,0::int8)`,
						ExpectedErr: "step size cannot equal zero",
					},
					{
						Query:    `SELECT generate_series(6,2.2,-2)`,
						Expected: []sql.Row{{Numeric("6")}, {Numeric("4")}},
					},
					{
						Query: `SELECT generate_series('2008-03-01 00:00'::timestamp,'2008-03-02 12:00', '10 hours');`,
						Expected: []sql.Row{
							{"2008-03-01 00:00:00"},
							{"2008-03-01 10:00:00"},
							{"2008-03-01 20:00:00"},
							{"2008-03-02 06:00:00"},
						},
					},
					{
						Query: `SELECT generate_series('2008-03-02 12:00'::timestamp,'2008-03-01 00:00'::timestamp, '-10 hours');`,
						Expected: []sql.Row{
							{"2008-03-02 12:00:00"},
							{"2008-03-02 02:00:00"},
							{"2008-03-01 16:00:00"},
							{"2008-03-01 06:00:00"},
						},
					},
				},
			},
			{
				Name: "generate_series as table function",
				Assertions: []ScriptTestAssertion{
					{
						Query:    `SELECT * FROM generate_series(1,3)`,
						Expected: []sql.Row{{1}, {2}, {3}},
					},
					{
						Query:    `SELECT * FROM generate_series(1,6,2)`,
						Expected: []sql.Row{{1}, {3}, {5}},
					},
					{
						Query:       `SELECT * FROM generate_series(-100::numeric, 100::numeric, 0::numeric);`,
						ExpectedErr: `step size cannot equal zero`,
					},
					{
						Query: `SELECT * FROM generate_series('2008-03-02 12:00'::timestamp,'2008-03-01 00:00'::timestamp, '-10 hours'::interval);`,
						Expected: []sql.Row{
							{"2008-03-02 12:00:00"},
							{"2008-03-02 02:00:00"},
							{"2008-03-01 16:00:00"},
							{"2008-03-01 06:00:00"},
						},
					},
					{
						Query:       `select * from generate_series('2020-01-01 00:00'::timestamp, '2020-01-02 03:00'::timestamp, '0 hour'::interval);`,
						ExpectedErr: `step size cannot equal zero`,
					},
					{
						Skip:  true, // TODO: cannot cast unknown to interval, but this should work
						Query: `SELECT * FROM generate_series('2008-03-02 12:00'::timestamp,'2008-03-01 00:00'::timestamp, '-10 hours');`,
						Expected: []sql.Row{
							{"2008-03-02 12:00:00"},
							{"2008-03-02 02:00:00"},
							{"2008-03-01 16:00:00"},
							{"2008-03-01 06:00:00"},
						},
					},
					{
						Query:    `SELECT generate_series('1.2'::numeric,2.4)`,
						Expected: []sql.Row{{Numeric("1.2")}, {Numeric("2.2")}},
					},
					{
						Query:    `SELECT generate_series('1.2'::numeric,1.4,0.1)`,
						Expected: []sql.Row{{Numeric("1.2")}, {Numeric("1.3")}, {Numeric("1.4")}},
					},
					{
						Query:       `SELECT generate_series('Nan'::numeric,1.4,0.1)`,
						ExpectedErr: `start value cannot be NaN`,
					},
					{
						Query:       `SELECT generate_series('NaN'::numeric,1.4)`,
						ExpectedErr: `start value cannot be NaN`,
					},
					{
						Query:       `SELECT generate_series('1.2'::numeric,'Infinity',0.1)`,
						ExpectedErr: `stop value cannot be infinity`,
					},
					{
						Query:       `SELECT generate_series('1.2'::numeric,'-Infinity')`,
						ExpectedErr: `stop value cannot be infinity`,
					},
					{
						Query:       `SELECT generate_series('1.2'::numeric,1.4,'NAN')`,
						ExpectedErr: `step value cannot be NaN`,
					},
				},
			},
			{
				// The projection materialized below the sort expands the set-returning function; the final
				// projection must reference the expanded column rather than re-evaluate it, which multiplied
				// the rows again and clobbered the sort order.
				Name: "aliased SRF alongside scalar columns with ORDER BY",
				SetUpScript: []string{
					"CREATE TABLE srf_sort (id integer PRIMARY KEY, arr integer[]);",
					"INSERT INTO srf_sort VALUES (7, '{101,202,303}'), (8, '{44}');",
				},
				Assertions: []ScriptTestAssertion{
					{
						Query:            `SELECT id AS source_id, unnest(arr) AS elem FROM srf_sort WHERE id = 7 ORDER BY elem DESC;`,
						Expected:         []sql.Row{{7, 303}, {7, 202}, {7, 101}},
						ExpectedColNames: []string{"source_id", "elem"},
					},
					{
						// run a second time in the same session
						Query:    `SELECT id AS source_id, unnest(arr) AS elem FROM srf_sort WHERE id = 7 ORDER BY elem DESC;`,
						Expected: []sql.Row{{7, 303}, {7, 202}, {7, 101}},
					},
					{
						Query:    `SELECT id AS source_id, unnest(arr) AS elem FROM srf_sort ORDER BY elem DESC;`,
						Expected: []sql.Row{{7, 303}, {7, 202}, {7, 101}, {8, 44}},
					},
					{
						Query:    `SELECT id AS source_id, generate_series(1, 2) AS n FROM srf_sort ORDER BY n, source_id;`,
						Expected: []sql.Row{{7, 1}, {8, 1}, {7, 2}, {8, 2}},
					},
					{
						// no ORDER BY: the SRF alias is still materialized below the final projection
						Query:    `SELECT id AS source_id, unnest(arr) AS elem FROM srf_sort WHERE id = 7;`,
						Expected: []sql.Row{{7, 101}, {7, 202}, {7, 303}},
					},
				},
			},
			{
				Name: "generate_series as table function with column alias",
				Assertions: []ScriptTestAssertion{
					{
						Query:            `SELECT * FROM generate_series(1,3) AS s(r)`,
						Expected:         []sql.Row{{1}, {2}, {3}},
						ExpectedColNames: []string{"r"},
					},
					{
						Query:    `SELECT r FROM generate_series(1,3) AS s(r)`,
						Expected: []sql.Row{{1}, {2}, {3}},
					},
					{
						Query:    `SELECT r + 1 FROM generate_series(1,3) AS s(r) WHERE r > 1`,
						Expected: []sql.Row{{3}, {4}},
					},
					{
						Query:            `SELECT * FROM generate_series(1, array_upper(current_schemas(false), 1)) AS s(r)`,
						Expected:         []sql.Row{{1}},
						ExpectedColNames: []string{"r"},
					},
				},
			},
			{
				Name: "table function WITH ORDINALITY",
				Assertions: []ScriptTestAssertion{
					{
						Query:    `SELECT * FROM generate_series(2,4) WITH ORDINALITY`,
						Expected: []sql.Row{{2, 1}, {3, 2}, {4, 3}},
					},
					{
						Query:            `SELECT * FROM generate_series(2,4) WITH ORDINALITY AS a(n, ord)`,
						Expected:         []sql.Row{{2, 1}, {3, 2}, {4, 3}},
						ExpectedColNames: []string{"n", "ord"},
					},
					{
						Query:    `SELECT ord, n FROM generate_series(2,4) WITH ORDINALITY AS a(n, ord) ORDER BY ord DESC`,
						Expected: []sql.Row{{3, 4}, {2, 3}, {1, 2}},
					},
					{
						Query:    `SELECT n FROM generate_series(5,7) WITH ORDINALITY AS a(n, ord) WHERE ord = 2`,
						Expected: []sql.Row{{6}},
					},
				},
			},
			{
				Name: "pg_partition_ancestors",
				SetUpScript: []string{
					"CREATE TABLE anc_test (pk INT PRIMARY KEY, v1 INT);",
					"CREATE VIEW anc_view AS SELECT pk FROM anc_test;",
					"CREATE TABLE anc_child (pk INT PRIMARY KEY, apk INT REFERENCES anc_test(pk));",
				},
				Assertions: []ScriptTestAssertion{
					{
						// Partitioning is not supported, so a relation's only ancestor is itself
						Query:            `SELECT * FROM pg_partition_ancestors('anc_test'::regclass);`,
						Expected:         []sql.Row{{"anc_test"}},
						ExpectedColNames: []string{"relid"},
					},
					{
						Query:    `SELECT * FROM pg_partition_ancestors('anc_test'::regclass) WITH ORDINALITY AS a(relid, depth);`,
						Expected: []sql.Row{{"anc_test", 1}},
					},
					{
						// Relations that aren't tables or indexes return an empty set
						Query:    `SELECT * FROM pg_partition_ancestors('anc_view'::regclass);`,
						Expected: []sql.Row{},
					},
					{
						// OID does not exist
						Query:    `SELECT * FROM pg_partition_ancestors(845743985);`,
						Expected: []sql.Row{},
					},
					{
						// The foreign-key listing query issued by psql's \d command
						Query: `SELECT conrelid = 'anc_child'::pg_catalog.regclass AS sametable,
       conname, pg_catalog.pg_get_constraintdef(oid, true) AS condef, conrelid::pg_catalog.regclass::text AS ontable
FROM pg_catalog.pg_constraint, pg_catalog.pg_partition_ancestors('anc_child'::regclass)
WHERE conrelid = relid AND contype = 'f' AND conparentid = 0
ORDER BY sametable DESC, conname;`,
						Expected: []sql.Row{{"t", "anc_child_apk_fkey", "FOREIGN KEY (apk) REFERENCES anc_test(pk)", "anc_child"}},
					},
					{
						// The referenced-by listing query issued by psql's \d command
						Query: `SELECT conname, conrelid::pg_catalog.regclass::text AS ontable,
       pg_catalog.pg_get_constraintdef(oid, true) AS condef
FROM pg_catalog.pg_constraint c
WHERE confrelid IN (SELECT pg_catalog.pg_partition_ancestors('anc_test'::regclass)
                    UNION ALL VALUES ('anc_test'::pg_catalog.regclass))
      AND contype = 'f' AND conparentid = 0
ORDER BY conname;`,
						Expected: []sql.Row{{"anc_child_apk_fkey", "anc_child", "FOREIGN KEY (apk) REFERENCES anc_test(pk)"}},
					},
				},
			},
			{
				Name: "set-returning function as join operand",
				SetUpScript: []string{
					"CREATE TABLE test1 (id INT PRIMARY KEY);",
					"INSERT INTO test1 VALUES (1), (2), (4);",
				},
				Assertions: []ScriptTestAssertion{
					{
						Query:            `SELECT id, r FROM test1 LEFT JOIN generate_series(1,3) s(r) ON id = r ORDER BY id;`,
						Expected:         []sql.Row{{1, 1}, {2, 2}, {4, nil}},
						ExpectedColNames: []string{"id", "r"},
					},
					{
						Query:    `SELECT id, r FROM test1 JOIN generate_series(1,3) AS s(r) ON id = s.r ORDER BY id;`,
						Expected: []sql.Row{{1, 1}, {2, 2}},
					},
					{
						Query:    `SELECT id, r FROM generate_series(1,3) s(r) LEFT JOIN test1 ON id = r ORDER BY r;`,
						Expected: []sql.Row{{1, 1}, {2, 2}, {nil, 3}},
					},
				},
			},
			{
				// Regression test for query used by DBeaver
				Name: "generate_series as table function used in pgJDBC-style enum catalog query",
				SetUpScript: []string{
					"CREATE TYPE status_enum AS ENUM ('one', 'two', 'three');",
					"CREATE TABLE test1 (id INT, status status_enum);",
					"INSERT INTO test1 VALUES (1, 'one'), (2, 'two'), (3, 'three');",
				},
				Assertions: []ScriptTestAssertion{
					{
						Query: `SELECT
    typinput = 'pg_catalog.array_in'::regproc AS is_array,
    typtype,
    typname
FROM pg_catalog.pg_type
LEFT JOIN (
    SELECT ns.oid AS nspoid, ns.nspname, r.r
    FROM pg_namespace AS ns
    JOIN (
        SELECT
            s.r,
            (current_schemas(false))[s.r] AS nspname
        FROM generate_series(
            1,
            array_upper(current_schemas(false), 1)
        ) AS s(r)
    ) AS r USING (nspname)
) AS sp ON sp.nspoid = typnamespace
WHERE pg_type.oid = (
    SELECT atttypid
    FROM pg_attribute
    WHERE attrelid = 'test1'::regclass
      AND attname = 'status'
)
ORDER BY sp.r, pg_type.oid DESC;`,
						Expected: []sql.Row{{"f", "e", "status_enum"}},
					},
				},
			},
			{
				Name: "nested generate_series",
				SetUpScript: []string{
					`CREATE TABLE nested_srf (a INT PRIMARY KEY)`,
					`INSERT INTO nested_srf VALUES (1), (2)`,
				},
				Assertions: []ScriptTestAssertion{
					{
						Query: `SELECT generate_series(1, generate_series(1, 3))`,
						Expected: []sql.Row{
							{1}, {1}, {2}, {1}, {2}, {3},
						},
					},
					{
						Query: `SELECT generate_series(1, generate_series(1, generate_series(1, 2)))`,
						Expected: []sql.Row{
							{1}, {1}, {1}, {2},
						},
					},
					{
						// Set-returning functions at the same level are evaluated in lockstep, with NULL once exhausted
						Query: `SELECT generate_series(1, generate_series(1, 3)), generate_series(1, 2)`,
						Expected: []sql.Row{
							{1, 1}, {1, 2}, {2, 2}, {1, nil}, {2, nil}, {3, nil},
						},
					},
					{
						Query: `SELECT generate_series(1, generate_series(1, 3)) AS x, 'a' AS y`,
						Expected: []sql.Row{
							{1, "a"}, {1, "a"}, {2, "a"}, {1, "a"}, {2, "a"}, {3, "a"},
						},
					},
					{
						Query: `SELECT generate_series(1, generate_series(1, 2) + 1) * 10`,
						Expected: []sql.Row{
							{10}, {20}, {10}, {20}, {30},
						},
					},
					{
						Query:    `SELECT generate_series(1, generate_series(3, 1))`,
						Expected: []sql.Row{},
					},
					{
						Query: `SELECT a, generate_series(a, generate_series(a, a + 1)) FROM nested_srf ORDER BY a`,
						Expected: []sql.Row{
							{1, 1}, {1, 1}, {1, 2}, {2, 2}, {2, 2}, {2, 3},
						},
					},
					{
						// Rows inside a correlated subquery are prefixed with the outer row
						Query: `SELECT a, (SELECT sum(g) FROM (SELECT generate_series(a, generate_series(a, a + 1)) AS g) s) FROM nested_srf ORDER BY a`,
						Expected: []sql.Row{
							{1, 4}, {2, 7},
						},
					},
				},
			},
			{
				Name: "limit, offset, sort",
				Assertions: []ScriptTestAssertion{
					{
						Query: `SELECT a, generate_series(1,2) FROM (VALUES(1),(2),(3)) r(a) LIMIT 2 OFFSET 2;`,
						Expected: []sql.Row{
							{2, 1},
							{2, 2},
						},
					},
					{
						Query: `SELECT a, generate_series(1,2) FROM (VALUES(1),(2),(3)) r(a) ORDER BY 1;`,
						Expected: []sql.Row{
							{1, 1},
							{1, 2},
							{2, 1},
							{2, 2},
							{3, 1},
							{3, 2},
						},
					},
				},
			},
			{
				Name: "generate_series with table",
				SetUpScript: []string{
					"CREATE TABLE t1 (pk INT primary key, v1 INT);",
					"INSERT INTO t1 VALUES (1, 1), (2, 2), (3, 3);",
				},
				Assertions: []ScriptTestAssertion{
					{
						Query: `SELECT generate_series(1,3), pk from t1`,
						Expected: []sql.Row{
							{1, 1},
							{2, 1},
							{3, 1},
							{1, 2},
							{2, 2},
							{3, 2},
							{1, 3},
							{2, 3},
							{3, 3},
						},
					},
					{
						Query: `SELECT generate_series(1,3) + pk, pk from t1`,
						Expected: []sql.Row{
							{2, 1},
							{3, 1},
							{4, 1},
							{3, 2},
							{4, 2},
							{5, 2},
							{4, 3},
							{5, 3},
							{6, 3},
						},
					},
				},
			},
			{
				Name: "set returning function as table function: generate_series",
				Skip: true, // select * from functions does not work yet
				Assertions: []ScriptTestAssertion{
					{
						Query:    `select * from generate_series(1,3)`,
						Expected: []sql.Row{{1}, {2}, {3}},
					},
					{
						Query:    `select sum(null::int4) from generate_series(1,3);`,
						Expected: []sql.Row{{nil}},
					},
					{
						Query: `SELECT * from generate_series('2008-03-01 00:00'::timestamp,'2008-03-02 12:00', '10 hours');`,
						Expected: []sql.Row{
							{"2008-03-01 00:00:00"},
							{"2008-03-01 10:00:00"},
							{"2008-03-01 20:00:00"},
							{"2008-03-02 06:00:00"},
						},
					},
				},
			},
			{
				Name: "generate_subscripts",
				SetUpScript: []string{
					"CREATE TABLE t1 (pk INT primary key, v1 INT[]);",
					"INSERT INTO t1 VALUES (1, ARRAY[1, 2, 3]), (2, ARRAY[4, 5]), (3, NULL);",
				},
				Assertions: []ScriptTestAssertion{
					{
						Query: "select generate_subscripts(v1, 1) from t1 where pk = 1",
						Expected: []sql.Row{
							{1}, {2}, {3},
						},
					},
					{
						Query: "select generate_subscripts(v1, 1) + 100 from t1 where pk = 1",
						Expected: []sql.Row{
							{101}, {102}, {103},
						},
					},
					{
						Query:    "select generate_subscripts(v1, 1) from t1 where pk = 3",
						Expected: []sql.Row{},
					},
					{
						Query: "select generate_subscripts(v1, 1), v1 from t1",
						Expected: []sql.Row{
							{1, "{1,2,3}"},
							{2, "{1,2,3}"},
							{3, "{1,2,3}"},
							{1, "{4,5}"},
							{2, "{4,5}"},
						},
					},
				},
			},
			{
				Name: "generate_subscripts as table function with scalar alias",
				SetUpScript: []string{
					"CREATE TABLE array_alias_test (id INT primary key, values_array INT[]);",
					"INSERT INTO array_alias_test VALUES (1, ARRAY[10, 20, 30]), (2, NULL), (3, ARRAY[]::INT[]);",
					`CREATE OR REPLACE FUNCTION calculate_bonus(
    IN current_salary NUMERIC,
    OUT bonus_amount NUMERIC,
    OUT new_total_salary NUMERIC
) AS $$
BEGIN
    bonus_amount := current_salary * 0.10;
    new_total_salary := current_salary + bonus_amount;
END;
$$ LANGUAGE plpgsql;`,
				},
				Assertions: []ScriptTestAssertion{
					{
						Query: "SELECT k FROM generate_subscripts(ARRAY[1, 2, 3], 1) AS k;",
						Expected: []sql.Row{
							{1}, {2}, {3},
						},
					},
					{
						Query:    "SELECT ARRAY(SELECT k + 1 FROM generate_subscripts(ARRAY[10, 20, 30], 1) AS k ORDER BY k);",
						Expected: []sql.Row{{"{2,3,4}"}},
					},
					{
						Query: "SELECT ARRAY(SELECT values_array[k] + 1 FROM generate_subscripts(values_array, 1) AS k ORDER BY k) FROM array_alias_test WHERE id = 1;",
						Expected: []sql.Row{
							{"{11,21,31}"},
						},
					},
					{
						Query:    "SELECT k FROM generate_subscripts(NULL::INT[], 1) AS k ORDER BY k;",
						Expected: []sql.Row{},
					},
					{
						Query:    "SELECT k FROM generate_subscripts(ARRAY[]::INT[], 1) AS k ORDER BY k;",
						Expected: []sql.Row{},
					},
					{
						Query:    "SELECT k FROM generate_subscripts(ARRAY[10, 20]::INT[], NULL::INT) AS k ORDER BY k;",
						Expected: []sql.Row{},
					},
					{
						Query:    "SELECT generate_subscripts(NULL::INT[], 1);",
						Expected: []sql.Row{},
					},
					{
						Query:    "SELECT idx FROM generate_subscripts(NULL::INT[], 1) AS k(idx) ORDER BY idx;",
						Expected: []sql.Row{},
					},
					{
						Query:    "SELECT id, ARRAY(SELECT k FROM generate_subscripts(values_array, 1) AS k ORDER BY k) FROM array_alias_test ORDER BY id;",
						Expected: []sql.Row{{1, "{1,2,3}"}, {2, "{}"}, {3, "{}"}},
					},
					{
						Query: "SELECT c.bonus_amount, c.new_total_salary, k FROM calculate_bonus(5000) AS c CROSS JOIN generate_subscripts(ARRAY[10,20], 1) AS k ORDER BY k;",
						Expected: []sql.Row{
							{Numeric("500.00"), Numeric("5500.00"), 1},
							{Numeric("500.00"), Numeric("5500.00"), 2},
						},
					},
					{
						Query:    "SELECT c.bonus_amount, c.new_total_salary FROM calculate_bonus(5000) AS c;",
						Expected: []sql.Row{{Numeric("500.00"), Numeric("5500.00")}},
					},
					{
						Query: "SELECT k, c.bonus_amount, c.new_total_salary FROM generate_subscripts(ARRAY[10,20], 1) AS k CROSS JOIN calculate_bonus(5000) AS c ORDER BY k;",
						Expected: []sql.Row{
							{1, Numeric("500.00"), Numeric("5500.00")},
							{2, Numeric("500.00"), Numeric("5500.00")},
						},
					},
					{
						Query: "SELECT k, j FROM generate_subscripts(ARRAY[10,20], 1) AS k CROSS JOIN generate_subscripts(ARRAY[30,40], 1) AS j ORDER BY k, j;",
						Expected: []sql.Row{
							{1, 1}, {1, 2}, {2, 1}, {2, 2},
						},
					},
					{
						Query: "SELECT c.bonus, c.total, k.idx FROM calculate_bonus(5000) AS c(bonus,total) CROSS JOIN generate_subscripts(ARRAY[10,20], 1) AS k(idx) ORDER BY k.idx;",
						Expected: []sql.Row{
							{Numeric("500.00"), Numeric("5500.00"), 1},
							{Numeric("500.00"), Numeric("5500.00"), 2},
						},
					},
				},
			},
			{
				Name: "generate_subscripts with join",
				SetUpScript: []string{
					"CREATE TABLE t1 (a INT[]);",
					"CREATE TABLE t2 (b int[]);",
					"INSERT INTO t1 VALUES (ARRAY[1]), (ARRAY[1, 2, 3])",
					"INSERT INTO t2 VALUES (ARRAY[9,10])",
				},
				Assertions: []ScriptTestAssertion{
					{
						Query: "select generate_subscripts(a, 1), a, generate_subscripts(b, 1), b from t1, t2;",
						Expected: []sql.Row{
							{1, "{1}", 1, "{9,10}"},
							{nil, "{1}", 2, "{9,10}"},
							{1, "{1,2,3}", 1, "{9,10}"},
							{2, "{1,2,3}", 2, "{9,10}"},
							{3, "{1,2,3}", nil, "{9,10}"},
						},
					},
				},
			},
			{
				Name: "generate_subscripts and generate_series combined",
				SetUpScript: []string{
					"CREATE TABLE t1 (a INT[]);",
					"INSERT INTO t1 VALUES (ARRAY[1, 2, 3]), (ARRAY[4, 5]);",
				},
				Assertions: []ScriptTestAssertion{
					{
						Query: "select generate_subscripts(a, 1), a, generate_series(1,4) from t1;",
						Expected: []sql.Row{
							{1, "{1,2,3}", 1},
							{2, "{1,2,3}", 2},
							{3, "{1,2,3}", 3},
							{nil, "{1,2,3}", 4},
							{1, "{4,5}", 1},
							{2, "{4,5}", 2},
							{nil, "{4,5}", 3},
							{nil, "{4,5}", 4},
						},
					},
				},
			},
			{
				Name: "generate_subscripts on 0-indexed array types",
				Assertions: []ScriptTestAssertion{
					{
						Query: "SELECT generate_subscripts('1 2 3'::int2vector, 1);",
						Expected: []sql.Row{
							{0},
							{1},
							{2},
						},
					},
					{
						Query: "SELECT generate_subscripts('1 2 3'::oidvector, 1);",
						Expected: []sql.Row{
							{0},
							{1},
							{2},
						},
					},
				},
			},
			{
				Name: "set generation with other func calls",
				SetUpScript: []string{
					"CREATE sequence test_seq START WITH 1 INCREMENT BY 3;",
				},
				Assertions: []ScriptTestAssertion{
					{
						Query: `SELECT generate_series(1, 5), nextval('test_seq')`,
						Expected: []sql.Row{
							{1, 1},
							{2, 4},
							{3, 7},
							{4, 10},
							{5, 13},
						},
					},
				},
			},
			{
				Name: "generate_series as table function and projection",
				Assertions: []ScriptTestAssertion{
					{
						Query:    `SELECT *, unnest(ARRAY['cat', 'dog', 'bird']) AS animal FROM generate_series(1, 3);`,
						Expected: []sql.Row{{1, "cat"}, {1, "dog"}, {1, "bird"}, {2, "cat"}, {2, "dog"}, {2, "bird"}, {3, "cat"}, {3, "dog"}, {3, "bird"}},
					},
				},
			},
			{
				Name: "insert with set returning function",
				SetUpScript: []string{
					"create table hash_parted (a int, b int, c int);",
				},
				Assertions: []ScriptTestAssertion{
					{
						Query:    `insert into hash_parted values(0, generate_series(1,3), generate_series(5,8));`,
						Expected: []sql.Row{},
					},
					{
						Query:       `insert into hash_parted values(0, generate_series(11,12), generate_series(51,54)), (1, generate_series(1,3), generate_series(5,8));`,
						ExpectedErr: `set-returning functions are not allowed in VALUES`,
					},
					{
						Query:    `select * from hash_parted;`,
						Expected: []sql.Row{{0, 1, 5}, {0, 2, 6}, {0, 3, 7}, {0, nil, 8}},
					},
				},
			},
		},
	)
}

func TestPgRelationIsUpdatable(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "invalid and stale relation OIDs",
			SetUpScript: []string{
				`CREATE TABLE saved_oid (relation regclass)`,
				`CREATE TABLE dropped_probe (id INT)`,
				`INSERT INTO saved_oid VALUES ('dropped_probe'::regclass)`,
				`DROP TABLE dropped_probe`,
			},
			Assertions: []ScriptTestAssertion{
				{Query: `SELECT pg_catalog.pg_relation_is_updatable(0::regclass, true)`, Expected: []sql.Row{{int32(0)}}},
				{Query: `SELECT pg_relation_is_updatable(4294967295::oid::regclass, false)`, Expected: []sql.Row{{int32(0)}}},
				{Query: `SELECT pg_relation_is_updatable(relation, true) FROM saved_oid`, Expected: []sql.Row{{int32(0)}}},
				{Query: `SELECT pg_relation_is_updatable('missing_relation'::regclass, true)`, ExpectedErr: `relation "missing_relation" does not exist`},
			},
		},
		{
			Name: "relation capabilities",
			SetUpScript: []string{
				`CREATE TABLE updatable_probe (id INT PRIMARY KEY)`,
				`CREATE INDEX probe_idx ON updatable_probe (id)`,
				`CREATE SEQUENCE probe_seq`,
			},
			Assertions: []ScriptTestAssertion{
				// Also check the literal PostgreSQL mask independently of the implementation constants.
				{Query: `SELECT pg_relation_is_updatable('updatable_probe'::regclass, true), pg_relation_is_updatable('updatable_probe'::regclass, false)`, Expected: []sql.Row{{functions.RelationUpdatable | functions.RelationInsertable | functions.RelationDeletable, int32(28)}}},
				{Query: `SELECT pg_relation_is_updatable('probe_idx'::regclass, true), pg_relation_is_updatable('probe_seq'::regclass, true)`, Expected: []sql.Row{{int32(0), int32(0)}}},
				{Query: `SELECT pg_relation_is_updatable(NULL::regclass, true), pg_relation_is_updatable('updatable_probe'::regclass, NULL)`, Expected: []sql.Row{{nil, nil}}},
				{Query: `SELECT pg_typeof(pg_relation_is_updatable('updatable_probe'::regclass, true))`, Expected: []sql.Row{{"integer"}}},
			},
		},
		{
			Name: "read-only relations",
			SetUpScript: []string{
				`CREATE TABLE view_source (id INT)`,
				`CREATE VIEW simple_probe AS SELECT id FROM view_source`,
				`CREATE VIEW aggregate_probe AS SELECT count(*) FROM view_source`,
				`CREATE VIEW nested_probe AS SELECT * FROM simple_probe`,
			},
			Assertions: []ScriptTestAssertion{
				// Doltgres does not yet support writes through views, including simple views.
				{Query: `SELECT pg_relation_is_updatable('simple_probe'::regclass, true), pg_relation_is_updatable('simple_probe'::regclass, false)`, Expected: []sql.Row{{int32(0), int32(0)}}},
				{Query: `SELECT pg_relation_is_updatable('aggregate_probe'::regclass, true), pg_relation_is_updatable('nested_probe'::regclass, true)`, Expected: []sql.Row{{int32(0), int32(0)}}},
				{Query: `SELECT pg_relation_is_updatable('pg_catalog.pg_class'::regclass, true)`, Expected: []sql.Row{{int32(0)}}},
			},
		},
		{
			Name: "capabilities do not depend on table privileges",
			SetUpScript: []string{
				`CREATE TABLE protected_probe (id INT)`,
				`CREATE USER capability_reader PASSWORD 'password'`,
				`REVOKE ALL ON protected_probe FROM PUBLIC`,
			},
			Assertions: []ScriptTestAssertion{
				{Username: "capability_reader", Password: "password", Query: `SELECT pg_relation_is_updatable('public.protected_probe'::regclass, true)`, Expected: []sql.Row{{functions.RelationUpdatable | functions.RelationInsertable | functions.RelationDeletable}}},
				{Username: "capability_reader", Password: "password", Query: `INSERT INTO public.protected_probe VALUES (1)`, ExpectedErr: "permission denied"},
			},
		},
	})
}

func TestPgIsOtherTempSchema(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name:        "ordinary namespaces and invalid OIDs",
			SetUpScript: []string{`CREATE SCHEMA temp_schema_probe`},
			Assertions: []ScriptTestAssertion{
				{Query: `SELECT pg_catalog.pg_is_other_temp_schema(0::oid), pg_is_other_temp_schema(4294967295::oid)`, Expected: []sql.Row{{"f", "f"}}},
				{Query: `SELECT pg_is_other_temp_schema(NULL::oid)`, Expected: []sql.Row{{nil}}},
				{Query: `SELECT nspname, pg_is_other_temp_schema(oid) FROM pg_catalog.pg_namespace WHERE nspname IN ('public', 'pg_catalog', 'temp_schema_probe') ORDER BY nspname`, Expected: []sql.Row{{"pg_catalog", "f"}, {"public", "f"}, {"temp_schema_probe", "f"}}},
				{Query: `SELECT pg_typeof(pg_is_other_temp_schema(0::oid))`, Expected: []sql.Row{{"boolean"}}},
				{Query: `SELECT pg_is_other_temp_schema('invalid'::oid)`, ExpectedErr: `invalid input syntax for type oid`},
			},
		},
		{
			Name: "temporary tables do not create session namespaces",
			SetUpScript: []string{
				`CREATE TEMP TABLE temp_schema_probe (id INT)`,
				`INSERT INTO temp_schema_probe VALUES (1)`,
			},
			Assertions: []ScriptTestAssertion{
				{Query: `SELECT count(*) FROM pg_catalog.pg_namespace WHERE pg_is_other_temp_schema(oid)`, Expected: []sql.Row{{int64(0)}}},
				// An explicit username opens a second connection while keeping the default session alive.
				{Username: "postgres", Password: "password", Query: `CREATE TEMP TABLE temp_schema_probe (id INT)`},
				{Username: "postgres", Password: "password", Query: `INSERT INTO temp_schema_probe VALUES (2)`},
				{Username: "postgres", Password: "password", Query: `SELECT * FROM temp_schema_probe`, Expected: []sql.Row{{int32(2)}}},
				{Username: "postgres", Password: "password", Query: `SELECT count(*) FROM pg_catalog.pg_namespace WHERE pg_is_other_temp_schema(oid)`, Expected: []sql.Row{{int64(0)}}},
				{Query: `SELECT * FROM temp_schema_probe`, Expected: []sql.Row{{int32(1)}}},
				{Query: `SELECT count(*) FROM pg_catalog.pg_namespace WHERE pg_is_other_temp_schema(oid)`, Expected: []sql.Row{{int64(0)}}},
			},
		},
	})
}

func TestVolatileFilterPredicates(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			// https://github.com/dolthub/dolt/issues/12960
			Name: "volatile selection and join predicates evaluate per row",
			SetUpScript: []string{
				`CREATE TABLE r (g INT PRIMARY KEY)`,
				`INSERT INTO r SELECT generate_series(1, 1000)`,
				`CREATE SEQUENCE s`,
				`CREATE SEQUENCE s_udf`,
				`CREATE SEQUENCE s_plpgsql`,
				`CREATE FUNCTION next_udf() RETURNS bigint LANGUAGE sql AS $$ SELECT nextval('s_udf') $$`,
				`CREATE FUNCTION next_plpgsql() RETURNS bigint LANGUAGE plpgsql AS $$ BEGIN RETURN nextval('s_plpgsql'); END; $$`,
				`CREATE TABLE d (name TEXT PRIMARY KEY)`,
				`INSERT INTO d VALUES ('postgres'), ('other')`,
			},
			Assertions: []ScriptTestAssertion{
				{Query: `SELECT count(*) BETWEEN 1 AND 999 FROM r WHERE random() > 0.5`, Expected: []sql.Row{{"t"}}},
				{Query: `SELECT count(*) BETWEEN 1 AND 999 FROM r a JOIN r b ON a.g = b.g AND random() > 0.5`, Expected: []sql.Row{{"t"}}},
				{Query: `SELECT count(*) FROM r WHERE nextval('s') > 0`, Expected: []sql.Row{{int64(1000)}}},
				{Query: `SELECT nextval('s')`, Expected: []sql.Row{{int64(1001)}}},
				{Query: `SELECT count(*) BETWEEN 1 AND 999 FROM r WHERE g > random() * 1000`, Expected: []sql.Row{{"t"}}},
				{Query: `EXPLAIN SELECT g FROM r WHERE g > random() * 1000`, Expected: []sql.Row{{"Filter"}, {" ├─ r.g > random() * 1000"}, {" └─ Table"}, {"     ├─ name: r"}, {"     └─ columns: [g]"}}},
				{Query: `SELECT count(*) FROM r WHERE gen_random_uuid() != gen_random_uuid()`, Expected: []sql.Row{{int64(1000)}}},
				{Query: `SELECT count(*) FROM r WHERE gen_random_uuid() = gen_random_uuid()`, Expected: []sql.Row{{int64(0)}}},
				{Query: `SELECT count(*) >= 1 FROM r WHERE g IN (floor(random() * 1000)::int, 1)`, Expected: []sql.Row{{"t"}}},
				{Query: `SELECT count(*) FROM r WHERE next_udf() > 0`, Expected: []sql.Row{{int64(1000)}}},
				{Query: `SELECT nextval('s_udf')`, Expected: []sql.Row{{int64(1001)}}},
				{Query: `SELECT count(*) FROM r WHERE next_plpgsql() > 0`, Expected: []sql.Row{{int64(1000)}}},
				{Query: `SELECT nextval('s_plpgsql')`, Expected: []sql.Row{{int64(1001)}}},
				{Query: `SELECT name FROM d WHERE name = current_database()`, Expected: []sql.Row{{"postgres"}}},
			},
		},
	})
}
