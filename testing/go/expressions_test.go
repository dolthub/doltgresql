// Copyright 2024 Dolthub, Inc.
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
	"testing"

	"github.com/dolthub/go-mysql-server/sql"
)

func TestIn(t *testing.T) {
	RunScriptsWithoutNormalization(t, []ScriptTest{
		anyTests("ANY"),
		anyTests("SOME"),
		{
			Name: "IN",
			SetUpScript: []string{
				`CREATE TABLE test (id INT);`,
				`INSERT INTO test VALUES (1), (3), (2);`,

				`CREATE TABLE test2 (id INT, test_id INT, txt text);`,
				`INSERT INTO test2 VALUES (1, 1, 'foo'), (2, 10, 'bar'), (3, 2, 'baz');`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT * FROM test WHERE id IN (2, 3, 4, 5);`,
					Expected: []sql.Row{{int32(3)}, {int32(2)}},
				},
				{
					Query:    `SELECT * FROM test WHERE id IN (4, 3, 2, 1, 0);`,
					Expected: []sql.Row{{int32(1)}, {int32(3)}, {int32(2)}},
				},
				{
					Query:    `SELECT * FROM test2 WHERE test_id IN (SELECT * FROM test WHERE id = 2);`,
					Expected: []sql.Row{{int32(3), int32(2), "baz"}},
				},
				{
					Query: `SELECT * FROM test2 WHERE test_id IN(SELECT * FROM test WHERE id > 0);`,
					Expected: []sql.Row{
						{int32(1), int32(1), "foo"},
						{int32(3), int32(2), "baz"},
					},
				},
				{
					Query:    `SELECT 4 IN (null, 1, 2, 3);`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT 4 IN (null, 1, 2, 3, 4);`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT NULL IN (null, 1, 2, 3);`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT 4 IN (1, 2, 3, null::int4);`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT 4 IN (1, 2, 3);`,
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT 4 IN (1, 2, 3, 4);`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT concat('a', 'b') in ('a', 'b', 'ab');`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT concat('a', 'b') in ('a', 'b');`,
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT concat('a', 'b') in ('a', NULL, 'b');`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT concat('a', NULL) in ('a', 'b', 'ab');`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT concat('a', NULL) in ('a', NULL);`,
					Expected: []sql.Row{{"t"}},
				},
			},
		},
		{
			Name: "NOT IN",
			SetUpScript: []string{
				`CREATE TABLE test (id INT);`,
				`INSERT INTO test VALUES (1), (3), (2);`,

				`CREATE TABLE test2 (id INT, test_id INT, txt text);`,
				`INSERT INTO test2 VALUES (1, 1, 'foo'), (2, 10, 'bar'), (3, 2, 'baz');`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT * FROM test WHERE id NOT IN (2, 3, 4, 5);`,
					Expected: []sql.Row{{int32(1)}},
				},
				{
					Query:    `SELECT * FROM test2 WHERE test_id NOT IN (SELECT * FROM test WHERE id = 2);`,
					Expected: []sql.Row{{int32(1), int32(1), "foo"}, {int32(2), int32(10), "bar"}},
				},
				{
					Query: `SELECT * FROM test2 WHERE test_id NOT IN (SELECT * FROM test WHERE id > 0);`,
					Expected: []sql.Row{
						{int32(2), int32(10), "bar"},
					},
				},
				{
					Query:    `SELECT 4 NOT IN (null, 1, 2, 3);`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT NULL NOT IN (null, 1, 2, 3);`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT 4 NOT IN (1, 2, 3);`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT 4 NOT IN (1, 2, 3, 4);`,
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT concat('a', 'b') NOT in ('a', 'b');`,
					Expected: []sql.Row{{"t"}},
				},
			},
		},
	})
}

func anyTests(name string) ScriptTest {
	tests := []ScriptTestAssertion{
		{
			Query:    `SELECT 3 = %s (ARRAY[1, 2, 3, 4, 5]);`,
			Expected: []sql.Row{{"t"}},
		},
		{
			Query:    `SELECT 3 = %s (ARRAY[1, 2, 4, 5]);`,
			Expected: []sql.Row{{"f"}},
		},
		{
			Query:    `SELECT 'a' = %s (ARRAY['c', 'a', 't']);`,
			Expected: []sql.Row{{"t"}},
		},
		{
			Query:    `SELECT 'a' = %s (ARRAY['c', 'at', 't']);`,
			Expected: []sql.Row{{"f"}},
		},
		{
			Query:    `SELECT 3 = %s (ARRAY[1.0, 2.1, 3.0, 5]);`,
			Expected: []sql.Row{{"t"}},
		},
		{
			Query:    `SELECT 6 > %s (ARRAY[1, 2, 3, 4, 5]);`,
			Expected: []sql.Row{{"t"}},
		},
		{
			Query:    `SELECT 6 < %s (ARRAY[1, 2, 3, 4, 5]);`,
			Expected: []sql.Row{{"f"}},
		},
		{
			Query:    `SELECT 6 <= %s (ARRAY[1, 2, 3, 4, 5]);`,
			Expected: []sql.Row{{"f"}},
		},
		{
			Query:    `SELECT 6 >= %s (ARRAY[1, 2, 3, 6, 5]);`,
			Expected: []sql.Row{{"t"}},
		},
		{
			Query:    `SELECT * FROM test WHERE id = %s(ARRAY[2, 3, 4, 5]);`,
			Expected: []sql.Row{{int32(3)}, {int32(2)}},
		},
		{
			Query:    `SELECT * FROM test WHERE id = %s(ARRAY[4, 3, 2, 1, 0]);`,
			Expected: []sql.Row{{int32(1)}, {int32(3)}, {int32(2)}},
		},
		{
			Query:    `SELECT * FROM test WHERE id = %s(ARRAY[4, 5, 6]);`,
			Expected: []sql.Row{},
		},
		{
			Query: `SELECT id FROM test3 WHERE 4 = %s(carr);`,
			Expected: []sql.Row{
				{int32(2)},
			},
		},
		{
			Query:    `SELECT * FROM test2 WHERE test_id = %s(SELECT * FROM test WHERE id = 2);`,
			Expected: []sql.Row{{int32(3), int32(2), "baz"}},
		},
		{
			Query:    `SELECT * FROM test2 WHERE test_id = %s(SELECT * FROM test WHERE id = 10);`,
			Expected: []sql.Row{},
		},
		{
			Query:    `SELECT * FROM test2 WHERE test_id = %s(SELECT * FROM test WHERE id > 1) AND txt = 'baz';`,
			Expected: []sql.Row{{int32(3), int32(2), "baz"}},
		},
		{
			Query: `SELECT * FROM test2 WHERE test_id > %s(SELECT * FROM test);`,
			Expected: []sql.Row{
				{int32(2), int32(10), "bar"},
				{int32(3), int32(2), "baz"},
			},
		},
		{
			Query: `SELECT * FROM test2 WHERE test_id = %s(SELECT * FROM test WHERE id > 0);`,
			Expected: []sql.Row{
				{int32(1), int32(1), "foo"},
				{int32(3), int32(2), "baz"},
			},
		},
		{
			Query: `SELECT "ns"."nspname" AS "table_schema",
       "t"."relname" AS "table_name",
       "cnst"."conname" AS "constraint_name",
       pg_get_constraintdef("cnst"."oid") AS "expression",
       CASE "cnst"."contype" 
           WHEN 'p' THEN 'PRIMARY'
           WHEN 'u' THEN 'UNIQUE'
           WHEN 'c' THEN 'CHECK'
           WHEN 'x' THEN 'EXCLUDE'
           END AS "constraint_type", 
    "a"."attname" AS "column_name" 
FROM "pg_catalog"."pg_constraint" "cnst" 
    INNER JOIN "pg_catalog"."pg_class" "t" ON "t"."oid" = "cnst"."conrelid"
    INNER JOIN "pg_catalog"."pg_namespace" "ns" ON "ns"."oid" = "cnst"."connamespace"
    LEFT JOIN "pg_catalog"."pg_attribute" "a" ON "a"."attrelid" = "cnst"."conrelid" AND "a"."attnum" = %s ("cnst"."conkey")
WHERE "t"."relkind" IN ('r', 'p') AND (("ns"."nspname" = 'public' AND "t"."relname" = 'test2'));`,
			Expected: []sql.Row{
				{"public", "test2", "test2_pkey", "PRIMARY KEY (id)", "PRIMARY", "id"},
			},
		},
	}

	formattedTests := make([]ScriptTestAssertion, len(tests))
	for i, test := range tests {
		formattedTests[i] = ScriptTestAssertion{
			Query:       fmt.Sprintf(test.Query, name),
			Skip:        test.Skip,
			Expected:    test.Expected,
			ExpectedErr: test.ExpectedErr,
		}
	}

	return ScriptTest{
		Name: name,
		SetUpScript: []string{
			`CREATE TABLE test (id INT);`,
			`INSERT INTO test VALUES (1), (3), (2);`,

			`CREATE TABLE test2 (id INT PRIMARY KEY, test_id INT, txt text);`,
			`INSERT INTO test2 VALUES (1, 1, 'foo'), (2, 10, 'bar'), (3, 2, 'baz');`,

			`CREATE TABLE test3 (id INT PRIMARY KEY, carr smallint[]);`,
			`INSERT INTO test3 VALUES (1, ARRAY[1, 2, 3]), (2, ARRAY[4, 5, 6]);`,
		},
		Assertions: formattedTests,
	}
}

func TestBinaryLogic(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "AND",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT 1 = 1 AND 2 = 2;`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT (1 = 1 AND 2 = 2) AND (false);`,
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT (1 > 1 AND 2 = 2);`,
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT (1 = 1 AND 2 = 2) AND (false);`,
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT (1 = 1 AND 2 = 2) AND (true);`,
					Expected: []sql.Row{{"t"}},
				},
			},
		},
		{
			Name: "OR",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT 1 = 1 OR 2 = 2;`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT (1 = 1 AND 2 = 2) OR (false);`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT (1 > 1 OR 2 = 2);`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT (1 > 1 OR 2 > 2);`,
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT (1 > 1 OR 2 > 2) OR (true);`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT (1 = 1 AND 2 = 2) OR (true);`,
					Expected: []sql.Row{{"t"}},
				},
			},
		},
		{
			Name: "IS DISTINCT FROM",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT 1 IS DISTINCT FROM 2;`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT 2 IS DISTINCT FROM 2;`,
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT null IS DISTINCT FROM 2;`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT null IS DISTINCT FROM null;`,
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT 2 IS DISTINCT FROM null;`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT 2 IS DISTINCT FROM 2.5;`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT 2 IS DISTINCT FROM '2';`,
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:       `SELECT 2 IS DISTINCT FROM 'a';`,
					ExpectedErr: `invalid input syntax for type int4: "a"`,
				},
			},
		},
		{
			Name: "IS NOT DISTINCT FROM",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT 1 IS NOT DISTINCT FROM 2;`,
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT 2 IS NOT DISTINCT FROM 2;`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT null IS NOT DISTINCT FROM 2;`,
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT null IS NOT DISTINCT FROM null;`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT 2 IS NOT DISTINCT FROM null;`,
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT 2 IS NOT DISTINCT FROM 2.5;`,
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT 2 IS NOT DISTINCT FROM '2';`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:       `SELECT 2 IS NOT DISTINCT FROM 'a';`,
					ExpectedErr: `invalid input syntax for type int4: "a"`,
				},
			},
		},
		{
			// https://github.com/dolthub/doltgresql/issues/3096
			Name: "IS DISTINCT FROM and IS NOT DISTINCT FROM inside a subquery",
			SetUpScript: []string{
				`CREATE TABLE t_indf (id INT PRIMARY KEY, v TEXT);`,
				`INSERT INTO t_indf VALUES (1, 'a'), (2, NULL);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT count(*) FROM t_indf o WHERE EXISTS (SELECT 1 FROM t_indf i WHERE i.v IS NOT DISTINCT FROM o.v);`,
					Expected: []sql.Row{{2}},
				},
				{
					Query:    `SELECT count(*) FROM t_indf o WHERE EXISTS (SELECT 1 FROM t_indf i WHERE i.v IS DISTINCT FROM o.v);`,
					Expected: []sql.Row{{2}},
				},
			},
		},
		{
			// https://github.com/dolthub/doltgresql/issues/3981
			Name: "IS DISTINCT FROM, IS NOT DISTINCT FROM, and ANY with an operand rewritten by simplifyFilters",
			SetUpScript: []string{
				`CREATE TABLE d0 (a INT, b INT);`,
				`CREATE TABLE d1 (k INT, v INT);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT CASE WHEN (d0.b IS NOT DISTINCT FROM -1) THEN d1.k ELSE d0.a END
FROM d0 INNER JOIN d1 ON d0.a = d1.k
WHERE (d0.b IS NULL OR ((-2 BETWEEN -2 AND 10) IS TRUE));`,
					Expected: []sql.Row{},
				},
				{
					Query: `SELECT CASE WHEN (d0.b IS DISTINCT FROM -1) THEN d1.k ELSE d0.a END
FROM d0 INNER JOIN d1 ON d0.a = d1.k
WHERE (d0.b IS NULL OR ((-2 BETWEEN -2 AND 10) IS TRUE));`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT d0.a FROM d0 INNER JOIN d1 ON d0.a = d1.k WHERE (d0.b IS NULL OR ((-2 BETWEEN -2 AND 10) = ANY(ARRAY[true])));`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT d0.a FROM d0 INNER JOIN d1 ON d0.a = d1.k WHERE (d0.b IS NULL OR ((-2 BETWEEN -2 AND 10) = ANY(SELECT true)));`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT d0.a FROM d0 INNER JOIN d1 ON d0.a = d1.k WHERE (d0.b IS NULL OR ((-2 BETWEEN -2 AND 10) <> ALL(ARRAY[false])));`,
					Expected: []sql.Row{},
				},
				{
					Query:    `INSERT INTO d0 VALUES (1, -1), (2, NULL), (3, 5);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `INSERT INTO d1 VALUES (1, 10), (2, 20), (3, 30);`,
					Expected: []sql.Row{},
				},
				{
					Query: `SELECT CASE WHEN (d0.b IS NOT DISTINCT FROM -1) THEN d1.k ELSE d0.a * 10 END
FROM d0 INNER JOIN d1 ON d0.a = d1.k
WHERE (d0.b IS NULL OR ((-2 BETWEEN -2 AND 10) IS TRUE)) ORDER BY d0.a;`,
					Expected: []sql.Row{{1}, {20}, {30}},
				},
				{
					Query: `SELECT CASE WHEN (d0.b IS DISTINCT FROM -1) THEN d1.k ELSE d0.a * 10 END
FROM d0 INNER JOIN d1 ON d0.a = d1.k
WHERE (d0.b IS NULL OR ((-2 BETWEEN -2 AND 10) IS TRUE)) ORDER BY d0.a;`,
					Expected: []sql.Row{{10}, {2}, {3}},
				},
				{
					Query:    `SELECT d0.a FROM d0 INNER JOIN d1 ON d0.a = d1.k WHERE ((-2 BETWEEN -2 AND 10) = ANY(ARRAY[true])) ORDER BY d0.a;`,
					Expected: []sql.Row{{1}, {2}, {3}},
				},
				{
					Query:    `SELECT d0.a FROM d0 INNER JOIN d1 ON d0.a = d1.k WHERE ((-2 BETWEEN -2 AND 10) <> ALL(ARRAY[true])) ORDER BY d0.a;`,
					Expected: []sql.Row{},
				},
			},
		},
	})
}

// Note that our parser is more forgiving of array subscripts than the actual Postgres parser.
// We can handle this: SELECT ARRAY[1, 2, 3][1]
// But postgres requires: SELECT (ARRAY[1, 2, 3])[1]
func TestSubscript(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "array literal",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT ARRAY[1, 2, 3][1];`,
					Expected: []sql.Row{{1}},
				},
				{
					Query:    `SELECT (ARRAY[1, 2, 3])[3];`,
					Expected: []sql.Row{{3}},
				},
				{
					Query:    `SELECT (ARRAY[1, 2, 3])[1+1];`,
					Expected: []sql.Row{{2}},
				},
				{
					Query:    `SELECT ARRAY[1, 2, 3][0];`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT ARRAY[1, 2, 3][4];`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT ARRAY[1, 2, 3][null];`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT ARRAY['a', 'b', 'c'][2];`,
					Expected: []sql.Row{{"b"}},
				},
				{
					Query:    `SELECT ARRAY[1, 2, 3][1:3];`,
					Expected: []sql.Row{{"{1,2,3}"}},
				},
				{
					Query:       `SELECT ARRAY[1, 2, 3]['abc'];`,
					ExpectedErr: "integer: unhandled type: string",
				},
			},
		},
		{
			Name: "array column",
			SetUpScript: []string{
				`CREATE TABLE test (id INT, arr INT[]);`,
				`INSERT INTO test VALUES (1, ARRAY[1, 2, 3]), (2, ARRAY[4, 5, 6]);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT arr[2] FROM test order by 1;`,
					Expected: []sql.Row{{2}, {5}},
				},
			},
		},
		{
			Name: "array subquery",
			SetUpScript: []string{
				"CREATE TABLE test (id INT);",
				"INSERT INTO test VALUES (1), (2), (3);",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT (array(select id from test order by 1))[2]`,
					Expected: []sql.Row{{2}},
				},
			},
		},
		{
			Name: "null index on a non-array value",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT ('123'::jsonb)[NULL];`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT ('{"a": 1}'::jsonb)[NULL];`,
					Expected: []sql.Row{{nil}},
				},
			},
		},
		{
			Name: "name subscripts",
			SetUpScript: []string{
				`CREATE TABLE names (id INT PRIMARY KEY, n NAME);`,
				`INSERT INTO names VALUES (1, 'abc'), (2, NULL);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT ('abc'::name)[0], ('abc'::name)[1], ('abc'::name)[2]`,
					Expected: []sql.Row{{"a", "b", "c"}},
				},
				{
					// Bytes past the end of the name, up to NAMEDATALEN, are zero
					Query:    `SELECT ('abc'::name)[3] = '', ('abc'::name)[63] = ''`,
					Expected: []sql.Row{{"t", "t"}},
				},
				{
					Query:    `SELECT ('abc'::name)[-1] IS NULL, ('abc'::name)[64] IS NULL, ('abc'::name)[0][0] IS NULL`,
					Expected: []sql.Row{{"t", "t", "t"}},
				},
				{
					Query:    `SELECT pg_typeof(('abc'::name)[0])`,
					Expected: []sql.Row{{`"char"`}},
				},
				{
					Query:    `SELECT id, n[0] FROM names ORDER BY id`,
					Expected: []sql.Row{{1, "a"}, {2, nil}},
				},
				{
					Query:       `SELECT ('abc'::name)[0:1]`,
					ExpectedErr: "slices of fixed-length arrays not implemented",
				},
				{
					// From pg_dump's query for types
					Query:    `SELECT typname, typname[0] = '_' AND typelem != 0 AS isarray FROM pg_type WHERE typname IN ('int4', '_int4') ORDER BY typname`,
					Expected: []sql.Row{{"_int4", "t"}, {"int4", "f"}},
				},
			},
		},
		{
			Name: "jsonb subscripts",
			SetUpScript: []string{
				`CREATE TABLE docs (id INT PRIMARY KEY, j JSONB);`,
				`INSERT INTO docs VALUES (1, '{"a": {"b": [10, 20, 30]}, "1": "one"}'), (2, '[1, "two", {"c": 3}]'), (3, NULL);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT ('{"a": 1, "b": "two"}'::jsonb)['a'], ('{"a": 1, "b": "two"}'::jsonb)['b']`,
					Expected: []sql.Row{{`1`, `"two"`}},
				},
				{
					Query:    `SELECT ('[1, 2, 3]'::jsonb)[0], ('[1, 2, 3]'::jsonb)[2], ('[1, 2, 3]'::jsonb)[-1]`,
					Expected: []sql.Row{{`1`, `3`, `3`}},
				},
				{
					Query:    `SELECT j['a']['b'][1], j['a']['b'], j['1'], j[1] FROM docs WHERE id = 1`,
					Expected: []sql.Row{{`20`, `[10, 20, 30]`, `"one"`, `"one"`}},
				},
				{
					Query:    `SELECT j[1], j['1'], j[2]['c'] FROM docs WHERE id = 2`,
					Expected: []sql.Row{{`"two"`, `"two"`, `3`}},
				},
				{
					Query:    `SELECT id, j['a'] FROM docs ORDER BY id`,
					Expected: []sql.Row{{1, `{"b": [10, 20, 30]}`}, {2, nil}, {3, nil}},
				},
				{
					// Missing keys, out of range indexes, non-integer keys on arrays, and NULL subscripts are NULL
					Query:    `SELECT ('{"a": 1}'::jsonb)['z'] IS NULL, ('[1]'::jsonb)[5] IS NULL, ('[1]'::jsonb)['x'] IS NULL, ('{"a": 1}'::jsonb)[NULL] IS NULL, ('1'::jsonb)['a'] IS NULL`,
					Expected: []sql.Row{{"t", "t", "t", "t", "t"}},
				},
				{
					Query:    `SELECT pg_typeof(('{"a": 1}'::jsonb)['a'])`,
					Expected: []sql.Row{{"jsonb"}},
				},
				{
					Query:           `SELECT ('[1, 2]'::jsonb)[0:1]`,
					ExpectedErr:     "jsonb subscript does not support slices",
					ExpectedErrCode: "42804",
				},
				{
					Query:           `SELECT ('{"a": 1}'::jsonb)[1.5]`,
					ExpectedErr:     "subscript type numeric is not supported",
					ExpectedErrCode: "42804",
				},
				{
					Query:    `SELECT j['a']['b'][$1::int] FROM docs WHERE id = 1`,
					Expected: []sql.Row{{`10`}},
					BindVars: []any{0},
				},
			},
		},
		{
			Name: "int2vector and oidvector subscripts are zero-based",
			SetUpScript: []string{
				`CREATE TABLE vec (a INT, b INT);`,
				`CREATE INDEX vec_idx ON vec (b, a);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT ('1 2 3'::int2vector)[0], ('1 2 3'::int2vector)[2], ('1 2 3'::int2vector)[3] IS NULL`,
					Expected: []sql.Row{{1, 3, "t"}},
				},
				{
					Query:    `SELECT ('4 5 6'::oidvector)[0], ('4 5 6'::oidvector)[1]`,
					Expected: []sql.Row{{4, 5}},
				},
				{
					Query:    `SELECT ('1 2 3'::int2vector)[1:2]`,
					Expected: []sql.Row{{"2 3"}},
				},
				{
					// pg_index.indkey is an int2vector, so its first column is at 0
					Query:    `SELECT a0.attname, a1.attname FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid JOIN pg_attribute a0 ON a0.attrelid = i.indrelid AND a0.attnum = i.indkey[0] JOIN pg_attribute a1 ON a1.attrelid = i.indrelid AND a1.attnum = i.indkey[1] WHERE c.relname = 'vec_idx'`,
					Expected: []sql.Row{{"b", "a"}},
				},
			},
		},
		{
			Name: "types that do not support subscripting",
			Assertions: []ScriptTestAssertion{
				{
					Query:           `SELECT (1::int4)[1]`,
					ExpectedErr:     "cannot subscript type integer because it does not support subscripting",
					ExpectedErrCode: "42804",
				},
				{
					Query:           `SELECT ('abc'::text)[1]`,
					ExpectedErr:     "cannot subscript type text because it does not support subscripting",
					ExpectedErrCode: "42804",
				},
				{
					Query:           `SELECT ('{"a": 1}'::json)['a']`,
					ExpectedErr:     "cannot subscript type json because it does not support subscripting",
					ExpectedErrCode: "42804",
				},
			},
		},
	})
}

func TestCoalesce(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			// https://github.com/dolthub/doltgresql/issues/4276
			Name: "COALESCE folded to NULL in filter conditions",
			SetUpScript: []string{
				`CREATE TABLE t0 (k INT PRIMARY KEY)`,
				`INSERT INTO t0 VALUES (1)`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT a.k, b.k FROM t0 AS a LEFT JOIN t0 AS b ON COALESCE((CAST(NULL AS BOOLEAN) OR FALSE), CAST(NULL AS BOOLEAN))`,
					Expected: []sql.Row{{1, nil}},
				},
				{
					Query:    `SELECT a.k, b.k FROM t0 AS a INNER JOIN t0 AS b ON COALESCE((CAST(NULL AS BOOLEAN) OR FALSE), CAST(NULL AS BOOLEAN))`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT k FROM t0 WHERE COALESCE((CAST(NULL AS BOOLEAN) OR FALSE), CAST(NULL AS BOOLEAN))`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT a.k, b.k FROM t0 AS a LEFT JOIN t0 AS b ON COALESCE((CAST(NULL AS BOOLEAN) OR FALSE), TRUE)`,
					Expected: []sql.Row{{1, 1}},
				},
			},
		},
		{
			// https://github.com/dolthub/doltgresql/issues/2332
			Name: "COALESCE(NULL, col) in UPDATE",
			SetUpScript: []string{
				`CREATE TABLE t (id UUID PRIMARY KEY, val INTEGER NOT NULL DEFAULT 0, d DATE)`,
				`INSERT INTO t VALUES ('00000000-0000-0000-0000-000000000001', 42, '2026-01-01')`,
			},
			Assertions: []ScriptTestAssertion{
				{
					// Should be a no-op; val stays 42.
					Query:            `UPDATE t SET val = COALESCE(NULL, val) WHERE id = '00000000-0000-0000-0000-000000000001'`,
					SkipResultsCheck: true,
				},
				{
					Query:    `SELECT val FROM t WHERE id = '00000000-0000-0000-0000-000000000001'`,
					Expected: []sql.Row{{int32(42)}},
				},
				{
					// Should be a no-op; d stays '2026-01-01'.
					Query:            `UPDATE t SET d = COALESCE(NULL, d) WHERE id = '00000000-0000-0000-0000-000000000001'`,
					SkipResultsCheck: true,
				},
				{
					Query:    `SELECT d FROM t WHERE id = '00000000-0000-0000-0000-000000000001'`,
					Expected: []sql.Row{{"2026-01-01"}},
				},
			},
		},
		{
			Name: "COALESCE type resolution in SELECT",
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT COALESCE(NULL, 42)`,
					Expected: []sql.Row{{int32(42)}},
				},
				{
					Query:    `SELECT COALESCE(NULL, NULL)`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT COALESCE(NULL, NULL, 'hello')`,
					Expected: []sql.Row{{"hello"}},
				},
				{
					Query:    `SELECT COALESCE(1, 2, 3)`,
					Expected: []sql.Row{{int32(1)}},
				},
				{
					Query:    `SELECT COALESCE(NULL, 2, 3)`,
					Expected: []sql.Row{{int32(2)}},
				},
				{
					// Explicit cast workaround still works.
					Query:    `SELECT COALESCE(NULL::integer, 42)`,
					Expected: []sql.Row{{int32(42)}},
				},
			},
		},
		{
			Name: "COALESCE with mixed types",
			Assertions: []ScriptTestAssertion{
				{
					Query:       `SELECT COALESCE('a'::TEXT, 1::INTEGER)`,
					ExpectedErr: `types text and integer cannot be matched`,
				},
				{
					// smallint and bigint are compatible via numeric promotion; result is bigint.
					Query:    `SELECT COALESCE(NULL, 1::SMALLINT, 2::BIGINT) AS v;`,
					Expected: []sql.Row{{int64(1)}},
				},
			},
		},
	})
}

func TestCase(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			// https://github.com/dolthub/doltgresql/issues/4172
			Name: "constant boolean expressions folded in a WHERE clause stay boolean",
			SetUpScript: []string{
				`CREATE TABLE b3 (f1 BOOLEAN);`,
				`INSERT INTO b3 VALUES (FALSE), (TRUE);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT DISTINCT f1 FROM b3
WHERE ((CASE WHEN (TRUE IS DISTINCT FROM TRUE)
             THEN ((f1 >= FALSE) > FALSE)
             ELSE (FALSE OR FALSE)
        END > FALSE) <> FALSE)
GROUP BY f1;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT f1 FROM b3 WHERE (CASE WHEN f1 THEN TRUE ELSE (FALSE OR FALSE) END) > FALSE;`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT f1 FROM b3 WHERE (CASE WHEN f1 THEN FALSE ELSE (TRUE AND TRUE) END) > FALSE;`,
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT f1 FROM b3 WHERE (CASE WHEN f1 THEN FALSE ELSE (NOT FALSE) END) > FALSE;`,
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT f1 FROM b3 WHERE f1 = (starts_with('a','b') OR starts_with('c','d'));`,
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT f1 FROM b3 WHERE COALESCE(NULL::bool, (FALSE OR FALSE)) = f1;`,
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    `SELECT f1 FROM b3 WHERE (FALSE OR FALSE)::text = 'false' ORDER BY f1;`,
					Expected: []sql.Row{{"f"}, {"t"}},
				},
			},
		},
		{
			// https://github.com/dolthub/doltgresql/issues/2980
			Name: "CASE with mixed numeric column and integer literal branches",
			SetUpScript: []string{
				`CREATE TABLE t (status text, price numeric(10,2));`,
				`INSERT INTO t VALUES ('confirmed', 100.00), ('confirmed', 20.50), ('pending', 7.00);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT pg_typeof(CASE WHEN status='confirmed' THEN price ELSE 0 END)::text FROM t LIMIT 1;`,
					Expected: []sql.Row{{"numeric"}},
				},
				{
					Query:    `SELECT SUM(CASE WHEN status='confirmed' THEN price ELSE 0 END) FROM t;`,
					Expected: []sql.Row{{Numeric("120.50")}},
				},
				{
					Query:    `SELECT SUM(CASE WHEN status='confirmed' THEN price ELSE 0::numeric END) FROM t;`,
					Expected: []sql.Row{{Numeric("120.50")}},
				},
				{
					Query:    `SELECT SUM(CASE WHEN status='confirmed' THEN price ELSE CAST(0 AS NUMERIC(10,2)) END) FROM t;`,
					Expected: []sql.Row{{Numeric("120.50")}},
				},
				{
					Query:    `SELECT SUM(CASE WHEN status='confirmed' THEN price END) FROM t;`,
					Expected: []sql.Row{{Numeric("120.50")}},
				},
				{
					Query:    `SELECT MAX(CASE WHEN status='confirmed' THEN price ELSE 0 END) FROM t;`,
					Expected: []sql.Row{{Numeric("100.00")}},
				},
				{
					Query:    `SELECT MIN(CASE WHEN status='confirmed' THEN price ELSE 0 END) FROM t;`,
					Expected: []sql.Row{{Numeric("0.00")}},
				},
				{
					Query:    `SELECT SUM(CASE WHEN status='confirmed' THEN 1 ELSE 0 END) FROM t;`,
					Expected: []sql.Row{{int64(2)}},
				},
			},
		},
	})
}
