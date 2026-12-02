// Copyright 2025 Dolthub, Inc.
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
	"testing"

	"github.com/dolthub/go-mysql-server/sql"
)

// TestSelect covers SELECT syntax not covered by our MySQL select tests
func TestSelect(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "SELECT empty",
			Assertions: []ScriptTestAssertion{
				{
					Query:    "SELECT;",
					Expected: []sql.Row{nil},
				},
			},
		},
		{
			Name: "WHERE argument must be boolean",
			SetUpScript: []string{
				"CREATE TABLE where_bool (id int PRIMARY KEY, s text, v varchar(10), b boolean);",
				"INSERT INTO where_bool VALUES (1, 'a', 'x', true), (2, 'b', 'y', false);",
				"CREATE DOMAIN bool_dom AS boolean;",
			},
			Assertions: []ScriptTestAssertion{
				{Query: "SELECT id FROM where_bool WHERE s;", ExpectedErr: "argument of WHERE must be type boolean, not type text"},
				{Query: "SELECT id FROM where_bool WHERE v;", ExpectedErr: "argument of WHERE must be type boolean, not type character varying"},
				{Query: "SELECT id FROM where_bool WHERE id;", ExpectedErr: "argument of WHERE must be type boolean, not type integer"},
				{Query: "SELECT id FROM where_bool WHERE 1;", ExpectedErr: "argument of WHERE must be type boolean, not type integer"},
				{Query: "UPDATE where_bool SET b = true WHERE s;", ExpectedErr: "argument of WHERE must be type boolean, not type text"},
				{Query: "DELETE FROM where_bool WHERE id;", ExpectedErr: "argument of WHERE must be type boolean, not type integer"},
				{Query: "SELECT id FROM where_bool WHERE b;", Expected: []sql.Row{{1}}},
				{Query: "SELECT id FROM where_bool WHERE b::bool_dom;", Expected: []sql.Row{{1}}},
				{Query: "SELECT id FROM where_bool WHERE NULL;", Expected: []sql.Row{}},
				{Query: "SELECT id FROM where_bool WHERE id IN (SELECT id FROM where_bool WHERE s) ;", ExpectedErr: "argument of WHERE must be type boolean, not type text"},
				{Query: "SELECT id FROM where_bool WHERE s;", ExpectedErr: "argument of WHERE must be type boolean, not type text", ExpectedErrCode: "42804"},
				{Query: "DELETE FROM where_bool WHERE id;", ExpectedErr: "argument of WHERE must be type boolean, not type integer", ExpectedErrCode: "42804"},
			},
		},
		{
			Name: "SELECT DISTINCT ON",
			SetUpScript: []string{
				"CREATE TABLE test (v1 INT4, v2 INT4);",
				"INSERT INTO test VALUES (1, 3), (1, 4), (2, 3), (2, 4);",
				"CREATE TABLE test2 (v1 INT4, v2 INT4, v3 INT4);",
				"INSERT INTO test2 VALUES (1, 3, 5), (2, 3, 5), (1, 4, 5), (2, 4, 5);",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: "SELECT * FROM test ORDER BY v1, v2;",
					Expected: []sql.Row{
						{1, 3},
						{1, 4},
						{2, 3},
						{2, 4},
					},
				},
				{
					Query: "SELECT DISTINCT * FROM test ORDER BY v1, v2;",
					Expected: []sql.Row{
						{1, 3},
						{1, 4},
						{2, 3},
						{2, 4},
					},
				},
				{
					Query: "SELECT DISTINCT ON(v1) * FROM test ORDER BY v1, v2;",
					Expected: []sql.Row{
						{1, 3},
						{2, 3},
					},
				},
				{
					Query: "SELECT DISTINCT ON(v2) * FROM test ORDER BY v2, v1;",
					Expected: []sql.Row{
						{1, 3},
						{1, 4},
					},
				},
				{
					Query:       "SELECT DISTINCT ON(v1) * FROM test ORDER BY v2, v1;",
					ExpectedErr: sql.ErrDistinctOnMatchOrderBy.Message,
				},
				{
					Query: "SELECT DISTINCT ON(v2) * FROM test ORDER BY v2 DESC, v1 DESC;",
					Expected: []sql.Row{
						{2, 4},
						{2, 3},
					},
				},
				{
					Query: "SELECT DISTINCT ON(v2, v1) * FROM test2 ORDER BY v1, v2;",
					Expected: []sql.Row{
						{1, 3, 5},
						{1, 4, 5},
						{2, 3, 5},
						{2, 4, 5},
					},
				},
				{
					Query: "SELECT DISTINCT ON(v2, v1) * FROM test2 ORDER BY v1, v2 DESC;",
					Expected: []sql.Row{
						{1, 4, 5},
						{1, 3, 5},
						{2, 4, 5},
						{2, 3, 5},
					},
				},
				{
					Query: "SELECT DISTINCT ON(v2, v1) * FROM test2 ORDER BY v1, v2 LIMIT 1;",
					Expected: []sql.Row{
						{1, 3, 5},
					},
				},
				{
					Query: "SELECT DISTINCT ON(v2, v1) * FROM test2 ORDER BY v1, v2 DESC LIMIT 1;",
					Expected: []sql.Row{
						{1, 4, 5},
					},
				},
				{
					Query: "SELECT DISTINCT ON(v1, v2, v3) * FROM test2 ORDER BY v1, v2;",
					Expected: []sql.Row{
						{1, 3, 5},
						{1, 4, 5},
						{2, 3, 5},
						{2, 4, 5},
					},
				},
				{
					Query: "SELECT DISTINCT ON(v3) v1 FROM test2;",
					Expected: []sql.Row{
						{2},
					},
				},
				{
					Query:       "SELECT DISTINCT ON(v1, v3) * FROM test2 ORDER BY v1, v2;",
					ExpectedErr: sql.ErrDistinctOnMatchOrderBy.Message,
				},
				{
					Query:       "SELECT DISTINCT ON(v2) * FROM test2 ORDER BY v1, v2;",
					ExpectedErr: sql.ErrDistinctOnMatchOrderBy.Message,
				},
			},
		},
		{
			Name: "VALUES NULL type inference with ORDER BY",
			Assertions: []ScriptTestAssertion{
				{
					Query:    "SELECT v FROM (VALUES (NULL), (2), (1)) AS t(v) ORDER BY v + 0 ASC NULLS FIRST;",
					Expected: []sql.Row{{nil}, {1}, {2}},
				},
				{
					Query:    "SELECT v FROM (VALUES (NULL), (2), (1)) AS t(v) ORDER BY v + 0 ASC NULLS LAST;",
					Expected: []sql.Row{{1}, {2}, {nil}},
				},
				{
					Query:    "SELECT v FROM (VALUES (NULL), (2), (1)) AS t(v) ORDER BY v + 0 DESC NULLS FIRST;",
					Expected: []sql.Row{{nil}, {2}, {1}},
				},
				{
					Query:    "SELECT v FROM (VALUES (NULL), (2), (1)) AS t(v) ORDER BY v + 0 DESC NULLS LAST;",
					Expected: []sql.Row{{2}, {1}, {nil}},
				},
			},
		},
		{
			// https://github.com/dolthub/doltgresql/issues/3388
			Name: "ORDER BY NULL ordering",
			SetUpScript: []string{
				"CREATE TABLE null_ordering (id INT4 PRIMARY KEY, a INT4, b INT4);",
				"INSERT INTO null_ordering VALUES (1, NULL, 1), (2, NULL, NULL), (3, 1, 1), (4, 1, NULL), (5, 2, 2);",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "SELECT id FROM null_ordering ORDER BY a, id;",
					Expected: []sql.Row{{3}, {4}, {5}, {1}, {2}},
				},
				{
					Query:    "SELECT id FROM null_ordering ORDER BY a ASC NULLS FIRST, id;",
					Expected: []sql.Row{{1}, {2}, {3}, {4}, {5}},
				},
				{
					Query:    "SELECT id FROM null_ordering ORDER BY a ASC NULLS LAST, id;",
					Expected: []sql.Row{{3}, {4}, {5}, {1}, {2}},
				},
				{
					Query:    "SELECT id FROM null_ordering ORDER BY a NULLS FIRST, id;",
					Expected: []sql.Row{{1}, {2}, {3}, {4}, {5}},
				},
				{
					Query:    "SELECT id FROM null_ordering ORDER BY a NULLS LAST, id;",
					Expected: []sql.Row{{3}, {4}, {5}, {1}, {2}},
				},
				{
					Query:    "SELECT id FROM null_ordering ORDER BY a DESC, id;",
					Expected: []sql.Row{{1}, {2}, {5}, {3}, {4}},
				},
				{
					Query:    "SELECT id FROM null_ordering ORDER BY a DESC NULLS FIRST, id;",
					Expected: []sql.Row{{1}, {2}, {5}, {3}, {4}},
				},
				{
					Query:    "SELECT id FROM null_ordering ORDER BY a DESC NULLS LAST, id;",
					Expected: []sql.Row{{5}, {3}, {4}, {1}, {2}},
				},
				{
					Query:    "SELECT id FROM null_ordering ORDER BY a ASC NULLS LAST, b DESC NULLS FIRST;",
					Expected: []sql.Row{{4}, {3}, {5}, {2}, {1}},
				},
				{
					Query: "SELECT id, row_number() OVER (ORDER BY a ASC NULLS LAST, id) FROM null_ordering ORDER BY id;",
					Expected: []sql.Row{
						{1, int64(4)},
						{2, int64(5)},
						{3, int64(1)},
						{4, int64(2)},
						{5, int64(3)},
					},
				},
				{
					Query:    "SELECT array_agg(id ORDER BY a DESC NULLS FIRST, id) FROM null_ordering;",
					Expected: []sql.Row{{"{1,2,5,3,4}"}},
				},
			},
		},
		{
			Name: "select large limit",
			Assertions: []ScriptTestAssertion{
				{
					Query:       "select 1 limit 18446744073709551615",
					ExpectedErr: "limit/offset value 18446744073709551615 is outside of int64 range",
				},
				{
					Query:       "select 1 limit -18446744073709551616",
					ExpectedErr: "limit/offset value -18446744073709551616 is outside of int64 range",
				},
			},
		},
		{
			Name: "select values",
			Assertions: []ScriptTestAssertion{
				{
					Query: "select * from (values(1,'峰哥',18),(2,'王哥',20),(3,'张哥',22));",
					Expected: []sql.Row{
						{1, "峰哥", 18},
						{2, "王哥", 20},
						{3, "张哥", 22},
					},
				},
				{
					Query: "select * from (values(1,'峰哥',18),(2,'王哥',20),(3,'张哥',22)) x(id,name,age);",
					Expected: []sql.Row{
						{1, "峰哥", 18},
						{2, "王哥", 20},
						{3, "张哥", 22},
					},
					ExpectedColNames: []string{
						"id",
						"name",
						"age",
					},
				},
				{
					Query:    "select * from (values(1,'峰哥',18),(2,'王哥',20),(3,'张哥',22)) x(id,name,age) limit $1;",
					BindVars: []any{2}, // forcing this to use prepared statements
					Expected: []sql.Row{
						{1, "峰哥", 18},
						{2, "王哥", 20},
					},
					ExpectedColNames: []string{
						"id",
						"name",
						"age",
					},
				},
			},
		},
		{
			Name: "SELECT with no select expressions",
			SetUpScript: []string{
				"CREATE TABLE mytable (pk int primary key);",
				"INSERT INTO mytable VALUES (1), (2);",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "select from mytable;",
					Expected: []sql.Row{{}, {}},
				},
				{
					// https://github.com/dolthub/doltgresql/issues/1470
					Query:    "SELECT EXISTS (SELECT FROM mytable where pk > 0);",
					Expected: []sql.Row{{"t"}},
				},
			},
		},
		{
			// https://github.com/dolthub/doltgresql/issues/2576
			Name: "String literal alias preserved in column name",
			Assertions: []ScriptTestAssertion{
				{
					Query:            "SELECT 42 as z, 'bob' as bob;",
					Expected:         []sql.Row{{42, "bob"}},
					ExpectedColNames: []string{"z", "bob"},
				},
				{
					Query:            "SELECT 'hello';",
					Expected:         []sql.Row{{"hello"}},
					ExpectedColNames: []string{"?column?"},
				},
				{
					Query:            "SELECT 'a', 'b';",
					Expected:         []sql.Row{{"a", "b"}},
					ExpectedColNames: []string{"?column?", "?column?"},
				},
				{
					Query: `select 'select 1 as ones', 'select x.y, x.y*2 as double from generate_series(1,4) as x(y)'
union all
select 'drop table gexec_test', NULL
union all
select 'drop table gexec_test', 'select ''2000-01-01''::date as party_over'`,
					Expected: []sql.Row{
						{"select 1 as ones", "select x.y, x.y*2 as double from generate_series(1,4) as x(y)"},
						{"drop table gexec_test", nil},
						{"drop table gexec_test", "select '2000-01-01'::date as party_over"},
					},
					ExpectedColNames: []string{"?column?", "?column?"},
				},
			},
		},
		{
			Name: "column names of schema-qualified functions",
			SetUpScript: []string{
				`CREATE SCHEMA function_labels;`,
				`CREATE FUNCTION public.label_fn(integer) RETURNS integer LANGUAGE SQL AS 'SELECT $1 + 1';`,
				`CREATE FUNCTION function_labels.label_fn(integer) RETURNS integer LANGUAGE SQL AS 'SELECT $1 + 2';`,
				`CREATE FUNCTION function_labels."label.fn"(integer) RETURNS integer LANGUAGE SQL AS 'SELECT $1 + 3';`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT public.label_fn(1), function_labels.label_fn(1);`,
					Expected:         []sql.Row{{2, 3}},
					ExpectedColNames: []string{"label_fn", "label_fn"},
				},
				{
					Query:            `SELECT function_labels.label_fn(1) AS custom_label;`,
					Expected:         []sql.Row{{3}},
					ExpectedColNames: []string{"custom_label"},
				},
				{
					Query:            `SELECT function_labels."label.fn"(1);`,
					Expected:         []sql.Row{{4}},
					ExpectedColNames: []string{"label.fn"},
				},
			},
		},
		{
			// A function called in FROM without an alias keeps the column name given by its named OUT
			// parameter, and only the table takes the function's name; a table alias renames a
			// single-column result. Regression test for a fabricated table alias clobbering the OUT
			// parameter's column name (pg_partition_ancestors's relid, which psql's \d foreign-key
			// listing query references unqualified).
			Name: "column names of functions called in FROM",
			SetUpScript: []string{
				"CREATE TABLE ft (id integer primary key);",
				"INSERT INTO ft VALUES (1);",
			},
			Assertions: []ScriptTestAssertion{
				{
					// The named OUT parameter provides the column name when no alias is given
					Query:            "SELECT relid FROM pg_partition_ancestors('ft');",
					Expected:         []sql.Row{{"ft"}},
					ExpectedColNames: []string{"relid"},
				},
				{
					// The table takes the function's name, leaving the column name alone
					Query:            "SELECT pg_partition_ancestors.relid FROM pg_partition_ancestors('ft');",
					Expected:         []sql.Row{{"ft"}},
					ExpectedColNames: []string{"relid"},
				},
				{
					// A table alias renames a single-column function result
					Query:            "SELECT x FROM pg_partition_ancestors('ft') AS x;",
					Expected:         []sql.Row{{"ft"}},
					ExpectedColNames: []string{"x"},
				},
				{
					// The OUT parameter's name also survives an implicit lateral join
					Query:            "SELECT relid FROM ft, pg_partition_ancestors('ft');",
					Expected:         []sql.Row{{"ft"}},
					ExpectedColNames: []string{"relid"},
				},
				{
					// A function without named OUT parameters names its column after the function
					Query:            "SELECT unnest FROM unnest(ARRAY[1]);",
					Expected:         []sql.Row{{1}},
					ExpectedColNames: []string{"unnest"},
				},
			},
		},
		{
			Name: "derived table with duplicate column names",
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT * FROM (SELECT 1 AS a, 'x' AS a) t;`,
					Expected:         []sql.Row{{1, "x"}},
					ExpectedColNames: []string{"a", "a"},
				},
				{
					Query:            `SELECT *, ROW_NUMBER() OVER () AS n FROM (SELECT 1 AS a, 'x' AS a) t;`,
					Expected:         []sql.Row{{1, "x", 1}},
					ExpectedColNames: []string{"a", "a", "n"},
				},
				{
					Query:    `SELECT * FROM (SELECT 1, 2) t(a, a);`,
					Expected: []sql.Row{{1, 2}},
				},
			},
		},
		{
			// https://github.com/dolthub/doltgresql/issues/3851
			Name: "string literal containing a double quote in a function argument",
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT lower('"');`,
					Expected:         []sql.Row{{`"`}},
					ExpectedColNames: []string{"lower"},
				},
				{
					Query:            `SELECT replace('a', '"', 'b');`,
					Expected:         []sql.Row{{"a"}},
					ExpectedColNames: []string{"replace"},
				},
				{
					Query:            `SELECT '"';`,
					Expected:         []sql.Row{{`"`}},
					ExpectedColNames: []string{"?column?"},
				},
			},
		},
	})
}
