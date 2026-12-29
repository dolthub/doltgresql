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
	"testing"

	"github.com/dolthub/go-mysql-server/sql"
)

// TestArrayComparisonNullElements verifies PostgreSQL array comparison semantics where NULL array elements sort
// greater than any non-NULL element and equal to NULL, while whole-array SQL NULLs preserve standard SQL NULL behavior.
func TestArrayComparisonNullElements(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "array comparison operators with NULL elements",
			Assertions: []ScriptTestAssertion{
				{
					Query:    "SELECT '{NULL}'::int[] < '{1,3}'::int[], '{NULL}'::int[] > '{1,3}'::int[], '{1,NULL}'::int[] < '{1,2}'::int[], '{1,NULL}'::int[] > '{1,2}'::int[];",
					Expected: []sql.Row{{"f", "t", "f", "t"}},
				},
				{
					Query:    "SELECT '{NULL}'::int[] <= '{1,3}'::int[], '{NULL}'::int[] >= '{1,3}'::int[], '{1,NULL}'::int[] <= '{1,2}'::int[], '{1,NULL}'::int[] >= '{1,2}'::int[];",
					Expected: []sql.Row{{"f", "t", "f", "t"}},
				},
				{
					Query:    "SELECT '{NULL}'::int[] = '{NULL}'::int[], '{NULL}'::int[] <> '{NULL}'::int[], '{1,NULL}'::int[] = '{1,NULL}'::int[], '{1,NULL}'::int[] <> '{1,NULL}'::int[];",
					Expected: []sql.Row{{"t", "f", "t", "f"}},
				},
				{
					Query:    "SELECT '{1,NULL}'::int[] = '{1,2}'::int[], '{1,NULL}'::int[] <> '{1,2}'::int[];",
					Expected: []sql.Row{{"f", "t"}},
				},
				{
					Query:    "SELECT '{}'::int[] < '{NULL}'::int[], '{NULL}'::int[] > '{}'::int[], '{NULL}'::int[] < '{NULL,1}'::int[], '{NULL,1}'::int[] < '{NULL,NULL}'::int[];",
					Expected: []sql.Row{{"t", "t", "t", "t"}},
				},
				{
					Query:    "SELECT '{NULL,1}'::int[] > '{1,NULL}'::int[], '{1,NULL}'::int[] < '{2,1}'::int[];",
					Expected: []sql.Row{{"t", "t"}},
				},
				{
					Query:    "SELECT '{{1,NULL}}'::int[] > '{{1,2}}'::int[], '{{1,NULL}}'::int[] < '{{1,2}}'::int[], '{{NULL}}'::int[] > '{NULL}'::int[];",
					Expected: []sql.Row{{"t", "f", "t"}},
				},
				{
					Query:    "SELECT '{NULL}'::int[] IS DISTINCT FROM '{NULL}'::int[], '{NULL}'::int[] IS NOT DISTINCT FROM '{NULL}'::int[], '{1,NULL}'::int[] IS DISTINCT FROM '{1,2}'::int[];",
					Expected: []sql.Row{{"f", "t", "t"}},
				},
				{
					Query:    "SELECT btarraycmp('{NULL}'::int[], '{1,3}'::int[]), btarraycmp('{1,3}'::int[], '{NULL}'::int[]), btarraycmp('{NULL}'::int[], '{NULL}'::int[]);",
					Expected: []sql.Row{{1, -1, 0}},
				},
				{
					Query:    "SELECT NULL::int[] < '{1}'::int[], NULL::int[] > '{1}'::int[], NULL::int[] = '{NULL}'::int[], NULL::int[] <> '{NULL}'::int[], '{NULL}'::int[] <= NULL::int[], '{NULL}'::int[] >= NULL::int[];",
					Expected: []sql.Row{{nil, nil, nil, nil, nil, nil}},
				},
				{
					Query:    "SELECT NULL::int[] IS DISTINCT FROM '{NULL}'::int[], NULL::int[] IS NOT DISTINCT FROM NULL::int[];",
					Expected: []sql.Row{{"t", "t"}},
				},
			},
		},
		{
			Name: "array comparison with NULL elements across element types",
			SetUpScript: []string{
				"CREATE DOMAIN dom_int_arr AS int[];",
				"CREATE TYPE pair AS (a int, b int);",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT '{a,NULL}'::text[] > '{a,z}'::text[], '{a,NULL}'::text[] < '{a,z}'::text[], '{NULL}'::text[] > '{""}'::text[], '{NULL}'::text[] = '{NULL}'::text[];`,
					Expected: []sql.Row{{"t", "f", "t", "t"}},
				},
				{
					Query:    "SELECT '{NULL}'::bool[] > '{true}'::bool[], '{false,NULL}'::bool[] > '{false,true}'::bool[];",
					Expected: []sql.Row{{"t", "t"}},
				},
				{
					Query:    "SELECT '{NULL}'::float8[] > '{NaN}'::float8[], '{NaN}'::float8[] < '{NULL}'::float8[], '{Infinity,NULL}'::float8[] > '{Infinity,Infinity}'::float8[];",
					Expected: []sql.Row{{"t", "t", "t"}},
				},
				{
					Query:    "SELECT '{NULL}'::numeric[] > '{999999.99}'::numeric[], '{1.0,NULL}'::numeric[] > '{1.00,2.0}'::numeric[];",
					Expected: []sql.Row{{"t", "t"}},
				},
				{
					Query:    "SELECT '{NULL}'::varchar(5)[] > '{zzzzz}'::varchar(5)[];",
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    `SELECT ARRAY[NULL::jsonb] > ARRAY['{"a":1}'::jsonb], ARRAY[NULL::jsonb] < ARRAY['{"a":1}'::jsonb];`,
					Expected: []sql.Row{{"t", "f"}},
				},
				{
					Query:    "SELECT GREATEST('{1,2}'::int[], '{1,NULL}'::int[], '{NULL}'::int[]), LEAST('{1,2}'::int[], '{1,NULL}'::int[], '{NULL}'::int[]);",
					Expected: []sql.Row{{"{NULL}", "{1,2}"}},
				},
				{
					Query:    "SELECT '{NULL}'::dom_int_arr < '{1,3}'::dom_int_arr, '{NULL}'::dom_int_arr > '{1,3}'::dom_int_arr, '{{1,NULL}}'::dom_int_arr > '{{1,2}}'::dom_int_arr, '{{1,2}}'::dom_int_arr > '{1,2}'::dom_int_arr;",
					Expected: []sql.Row{{"f", "t", "t", "t"}},
				},
				{
					Query:    "SELECT ARRAY[NULL::pair] > ARRAY[ROW(1, 2)::pair], ARRAY[ROW(1, NULL)::pair] > ARRAY[ROW(1, 2)::pair], ARRAY[ROW(1, NULL)::pair] < ARRAY[ROW(1, 2)::pair], ARRAY[ROW(1, NULL)::pair] = ARRAY[ROW(1, NULL)::pair];",
					Expected: []sql.Row{{"t", "t", "f", "t"}},
				},
			},
		},
		{
			Name: "ORDER BY, aggregates, DISTINCT, GROUP BY, and indexes on arrays with NULL elements",
			SetUpScript: []string{
				"CREATE TABLE arr_order (id INT PRIMARY KEY, a INT[]);",
				"INSERT INTO arr_order VALUES (1, '{}'), (2, '{1,2}'), (3, '{1,NULL}'), (4, '{2}'), (5, '{NULL}'), (6, '{NULL,1}'), (7, NULL), (8, '{1,NULL}');",
				"CREATE TABLE arr_idx (id INT PRIMARY KEY, a INT[]);",
				"CREATE INDEX arr_idx_a ON arr_idx (a);",
				"INSERT INTO arr_idx VALUES (1, '{}'), (2, '{1,2}'), (3, '{1,NULL}'), (4, '{2}'), (5, '{NULL}'), (6, '{NULL,1}'), (7, NULL);",
				"CREATE TABLE arr_pk (a INT[] PRIMARY KEY, b INT);",
				"INSERT INTO arr_pk VALUES ('{}', 1), ('{1,2}', 2), ('{1,NULL}', 3), ('{2}', 4), ('{NULL}', 5), ('{NULL,1}', 6);",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: "SELECT id, a FROM arr_order ORDER BY a ASC, id ASC;",
					Expected: []sql.Row{
						{1, "{}"},
						{2, "{1,2}"},
						{3, "{1,NULL}"},
						{8, "{1,NULL}"},
						{4, "{2}"},
						{5, "{NULL}"},
						{6, "{NULL,1}"},
						{7, nil},
					},
				},
				{
					Query: "SELECT id, a FROM arr_order ORDER BY a DESC, id ASC;",
					Expected: []sql.Row{
						{7, nil},
						{6, "{NULL,1}"},
						{5, "{NULL}"},
						{4, "{2}"},
						{3, "{1,NULL}"},
						{8, "{1,NULL}"},
						{2, "{1,2}"},
						{1, "{}"},
					},
				},
				{
					Query: "SELECT id, a FROM arr_order ORDER BY a ASC NULLS FIRST, id ASC;",
					Expected: []sql.Row{
						{7, nil},
						{1, "{}"},
						{2, "{1,2}"},
						{3, "{1,NULL}"},
						{8, "{1,NULL}"},
						{4, "{2}"},
						{5, "{NULL}"},
						{6, "{NULL,1}"},
					},
				},
				{
					Query:    "SELECT MIN(a), MAX(a) FROM arr_order;",
					Expected: []sql.Row{{"{}", "{NULL,1}"}},
				},
				{
					Query: "SELECT DISTINCT a FROM arr_order ORDER BY a;",
					Expected: []sql.Row{
						{"{}"},
						{"{1,2}"},
						{"{1,NULL}"},
						{"{2}"},
						{"{NULL}"},
						{"{NULL,1}"},
						{nil},
					},
				},
				{
					Query: "SELECT a, count(*) FROM arr_order GROUP BY a ORDER BY a;",
					Expected: []sql.Row{
						{"{}", 1},
						{"{1,2}", 1},
						{"{1,NULL}", 2},
						{"{2}", 1},
						{"{NULL}", 1},
						{"{NULL,1}", 1},
						{nil, 1},
					},
				},
				{
					Query:    "SELECT id FROM arr_idx WHERE a > '{1,2}' ORDER BY a, id;",
					Expected: []sql.Row{{3}, {4}, {5}, {6}},
				},
				{
					Query:    "SELECT id FROM arr_idx WHERE a < '{1,NULL}' ORDER BY a, id;",
					Expected: []sql.Row{{1}, {2}},
				},
				{
					Query:    "SELECT id FROM arr_idx WHERE a = '{NULL}' ORDER BY id;",
					Expected: []sql.Row{{5}},
				},
				{
					Query:    "SELECT id FROM arr_idx ORDER BY a, id;",
					Expected: []sql.Row{{1}, {2}, {3}, {4}, {5}, {6}, {7}},
				},
				{
					Query:    "SELECT a, b FROM arr_pk ORDER BY a;",
					Expected: []sql.Row{{"{}", 1}, {"{1,2}", 2}, {"{1,NULL}", 3}, {"{2}", 4}, {"{NULL}", 5}, {"{NULL,1}", 6}},
				},
				{
					Query:    "SELECT b FROM arr_pk WHERE a > '{1,2}' ORDER BY a;",
					Expected: []sql.Row{{3}, {4}, {5}, {6}},
				},
				{
					Query:    "SELECT b FROM arr_pk WHERE a < '{NULL}' ORDER BY a;",
					Expected: []sql.Row{{1}, {2}, {3}, {4}},
				},
				{
					Query:    "SELECT b FROM arr_pk WHERE a = '{1,NULL}';",
					Expected: []sql.Row{{3}},
				},
			},
		},
	})
}
