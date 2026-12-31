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
	"testing"

	"github.com/dolthub/go-mysql-server/sql"
)

func TestDomain(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name:        "create domain",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query:       `CREATE DOMAIN year AS integer CONSTRAINT not_null_c NOT NULL CONSTRAINT null_c  NULL;`,
					ExpectedErr: `conflicting NULL/NOT NULL constraints`,
				},
				{
					Query:       `CREATE DOMAIN year AS integer NULL NOT NULL;`,
					ExpectedErr: `conflicting NULL/NOT NULL constraints`,
				},
				{
					Query:    `CREATE DOMAIN year AS integer DEFAULT 1999 NOT NULL CONSTRAINT year_check CHECK (((VALUE >= 1901) AND (VALUE <= 2155)));`,
					Expected: []sql.Row{},
				},
				{
					Query:       `CREATE DOMAIN year AS integer CONSTRAINT year_check CHECK (((VALUE >= 1901) AND (VALUE <= 2155)));`,
					ExpectedErr: `type "year" already exists`,
				},
				{
					Query:    `CREATE DOMAIN year_with_check AS integer CONSTRAINT year_check CHECK (((VALUE >= 1901) AND (VALUE <= 2155)));`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CREATE DOMAIN year_with_two_checks AS integer CONSTRAINT year_check_min CHECK (VALUE >= 1901) CONSTRAINT year_check_max CHECK (VALUE <= 2155);`,
					Expected: []sql.Row{},
				},
				{
					Query:       `CREATE TABLE test_table (id int primary key, v non_existing_domain);`,
					ExpectedErr: `type "non_existing_domain" does not exist`,
				},
				{
					Query: `SELECT conname, contype, conrelid, contypid from pg_constraint WHERE conname IN ('year_check', 'year_check_min', 'year_check_max') ORDER BY conname;`,
					Expected: []sql.Row{
						{"year_check", "c", 0, 2637102637},
						{"year_check", "c", 0, 1287570634},
						{"year_check_max", "c", 0, 2938087575},
						{"year_check_min", "c", 0, 2938087575},
					},
				},
			},
		},
		{
			Name:        "multiple checks",
			SetUpScript: []string{},
			Assertions: []ScriptTestAssertion{
				{
					Query: `CREATE DOMAIN d1 AS integer CONSTRAINT check1 CHECK (VALUE > 100) CONSTRAINT check2 CHECK (VALUE < 200);`,
				},
				{
					Query: `SELECT conname, contype, conrelid, contypid from pg_constraint WHERE conname IN ('check1', 'check2') ORDER BY conname;`,
					Expected: []sql.Row{
						{"check1", "c", 0, 2005192443},
						{"check2", "c", 0, 2005192443},
					},
				},
				{
					Query: "create table t1 (pk int primary key, v d1);",
				},
				{
					Query:       "insert into t1 values (1, 50);",
					ExpectedErr: "constraint \"check1\"",
				},
				{
					Query: "insert into t1 values (2, 150);",
				},
				{
					Query:       "insert into t1 values (3, 250);",
					ExpectedErr: "constraint \"check2\"",
				},
				{
					Query: "CREATE DOMAIN d2 AS integer CHECK (VALUE > 300) CHECK (VALUE < 400);",
				},
				{
					Query: `SELECT conname, contype, conrelid, contypid from pg_constraint WHERE conname IN ('d2_check', 'd2_check1') ORDER BY conname;`,
					Expected: []sql.Row{
						{"d2_check", "c", 0, 1691630863},
						{"d2_check1", "c", 0, 1691630863},
					},
				},
				{
					Query: "CREATE DOMAIN d3 AS integer CONSTRAINT d3_check1 CHECK (VALUE > 300) CHECK (VALUE < 400);",
				},
				{
					// TODO: this is slightly different behavior from Postgres, but the important thing is two different names are generated
					Query: `SELECT conname, contype, conrelid, contypid from pg_constraint WHERE conname IN ('d3_check1', 'd3_check') ORDER BY conname;`,
					Expected: []sql.Row{
						{"d3_check", "c", 0, 2529148428},
						{"d3_check1", "c", 0, 2529148428},
					},
				},
			},
		},
		{
			Name: "create table with domain type",
			SetUpScript: []string{
				`CREATE DOMAIN year AS integer CONSTRAINT year_check CHECK (((VALUE >= 1901) AND (VALUE <= 2155)));`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `CREATE TABLE table_with_domain (pk int primary key, y year);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `INSERT INTO table_with_domain VALUES (1, 1999)`,
					Expected: []sql.Row{},
				},
				{
					Query:       `INSERT INTO table_with_domain VALUES (2, 1899)`,
					ExpectedErr: `constraint "year_check"`,
				},
				{
					Query:    `SELECT * FROM table_with_domain`,
					Expected: []sql.Row{{1, 1999}},
				},
			},
		},
		{
			Name: "create table with domain type with default value",
			SetUpScript: []string{
				`CREATE DOMAIN year AS integer DEFAULT 2000;`,
				`CREATE TABLE table_with_domain_with_default (pk int primary key, y year);`,
				`INSERT INTO table_with_domain_with_default VALUES (1, 1999)`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `INSERT INTO table_with_domain_with_default(pk) VALUES (2)`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT * FROM table_with_domain_with_default`,
					Expected: []sql.Row{{1, 1999}, {2, 2000}},
				},
			},
		},
		{
			Name: "update aliased table with domain default",
			SetUpScript: []string{
				`CREATE TABLE t0 (i INT PRIMARY KEY);`,
				`INSERT INTO t0 VALUES (1);`,
				`CREATE DOMAIN dom0 AS INT DEFAULT 7;`,
				`ALTER TABLE t0 ADD COLUMN c_dom dom0;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `UPDATE t0 AS u0 SET i = 2 WHERE u0.i = 1;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT * FROM t0;`,
					Expected: []sql.Row{{2, 7}},
				},
				{
					Query:    `UPDATE t0 AS u0 SET c_dom = 5 WHERE u0.i = 2;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `UPDATE t0 AS u0 SET c_dom = DEFAULT WHERE u0.i = 2;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT * FROM t0;`,
					Expected: []sql.Row{{2, 7}},
				},
			},
		},
		{
			Name: "domain constraints with aliases, schemas, explicit column attributes, and returning",
			SetUpScript: []string{
				`CREATE SCHEMA other;`,
				`CREATE DOMAIN pos AS INT DEFAULT 7 CONSTRAINT pos_check CHECK (VALUE > 0);`,
				`CREATE DOMAIN d_nullable AS INT;`,
				`CREATE TABLE other.t (i INT PRIMARY KEY, v pos DEFAULT 9, n d_nullable NOT NULL DEFAULT 3);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `INSERT INTO other.t(i) VALUES (1);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT * FROM other.t;`,
					Expected: []sql.Row{{1, 9, 3}},
				},
				{
					Query:       `INSERT INTO other.t VALUES (2, -1, 1);`,
					ExpectedErr: `constraint "pos_check"`,
				},
				{
					Query:       `INSERT INTO other.t VALUES (2, 1, NULL);`,
					ExpectedErr: `non-nullable`,
				},
				{
					Query:    `UPDATE other.t AS u SET i = 2 WHERE u.i = 1;`,
					Expected: []sql.Row{},
				},
				{
					Query:       `UPDATE other.t AS u SET v = -1 WHERE u.i = 2;`,
					ExpectedErr: `constraint "pos_check"`,
				},
				{
					Query:       `UPDATE other.t AS u SET v = -1 WHERE u.i = 2 RETURNING u.i;`,
					ExpectedErr: `constraint "pos_check"`,
				},
				{
					Query:       `INSERT INTO other.t VALUES (3, -1, 1) RETURNING i;`,
					ExpectedErr: `constraint "pos_check"`,
				},
				{
					Query:    `INSERT INTO other.t(i) VALUES (3) RETURNING i, v, n;`,
					Expected: []sql.Row{{3, 9, 3}},
				},
				{
					Query:    `UPDATE other.t AS u SET v = 5 WHERE u.i = 2 RETURNING u.i, u.v;`,
					Expected: []sql.Row{{2, 5}},
				},
				{
					Query:    `UPDATE other.t AS u SET v = DEFAULT WHERE u.i = 2;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT * FROM other.t ORDER BY i;`,
					Expected: []sql.Row{{2, 9, 3}, {3, 9, 3}},
				},
			},
		},
		{
			Name: "DEFAULT keyword uses the domain default",
			SetUpScript: []string{
				`CREATE DOMAIN dom7 AS INT DEFAULT 7;`,
				`CREATE TABLE t (pk INT PRIMARY KEY, v dom7, nn dom7 NOT NULL, own dom7 DEFAULT 9);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `INSERT INTO t VALUES (1, DEFAULT, DEFAULT, DEFAULT), (2, NULL, 1, NULL), (3, 1, 1, 1);`,
				},
				{
					Query: `INSERT INTO t (pk) VALUES (4);`,
				},
				{
					Query: `UPDATE t SET v = DEFAULT, nn = DEFAULT, own = DEFAULT WHERE pk = 3;`,
				},
				{
					Query: `INSERT INTO t VALUES (4, 1, 1, 1) ON CONFLICT (pk) DO UPDATE SET v = NULL, nn = DEFAULT;`,
				},
				{
					Query:    `SELECT * FROM t ORDER BY pk;`,
					Expected: []sql.Row{{1, 7, 7, 9}, {2, nil, 1, nil}, {3, 7, 7, 9}, {4, nil, 7, 9}},
				},
			},
		},
		{
			Name: "domain default is not stored on an added column",
			SetUpScript: []string{
				`CREATE DOMAIN dom7 AS INT DEFAULT 7;`,
				`CREATE TABLE t (pk INT PRIMARY KEY);`,
				`INSERT INTO t VALUES (1);`,
				`ALTER TABLE t ADD COLUMN v dom7, ADD COLUMN own dom7 DEFAULT 9, ADD COLUMN w dom7;`,
				`INSERT INTO t (pk) VALUES (2);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT column_name, column_default FROM information_schema.columns WHERE table_name = 't' ORDER BY ordinal_position;`,
					Expected: []sql.Row{{"pk", nil}, {"v", nil}, {"own", "9"}, {"w", nil}},
				},
				{
					Query:       `ALTER TABLE t ADD COLUMN v dom7;`,
					ExpectedErr: `already exists`,
				},
				{
					Query: `ALTER TABLE t ALTER COLUMN v TYPE INT;`,
				},
				{
					Query: `INSERT INTO t (pk) VALUES (3);`,
				},
				{
					Query:    `SELECT * FROM t ORDER BY pk;`,
					Expected: []sql.Row{{1, 7, 9, 7}, {2, 7, 9, 7}, {3, nil, 9, 7}},
				},
			},
		},
		{
			Name: "create table with domain type with not null constraint",
			SetUpScript: []string{
				`CREATE DOMAIN year AS integer NOT NULL;`,
				`CREATE TABLE tbl_not_null (pk int primary key, y year);`,
				`INSERT INTO tbl_not_null VALUES (1, 1999)`,
			},
			Assertions: []ScriptTestAssertion{
				{
					// TODO: the correct error msg: `domain year does not allow null values`
					Query:       `INSERT INTO tbl_not_null VALUES (2, null)`,
					ExpectedErr: `column name 'y' is non-nullable but attempted to set a value of null`,
				},
				{
					// TODO: the correct error msg: `domain year does not allow null values`
					Query:       `INSERT INTO tbl_not_null(pk) VALUES (2)`,
					ExpectedErr: `Field 'y' doesn't have a default value`,
				},
				{
					Query:    `SELECT * FROM tbl_not_null`,
					Expected: []sql.Row{{1, 1999}},
				},
			},
		},
		{
			Name: "update on table with domain type",
			SetUpScript: []string{
				`CREATE DOMAIN year AS integer NOT NULL CONSTRAINT year_check_min CHECK (VALUE >= 1901) CONSTRAINT year_check_max CHECK (VALUE <= 2155);`,
				`CREATE TABLE test_table (pk int primary key, y year);`,
				`INSERT INTO test_table VALUES (1, 1999), (2, 2000)`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `UPDATE test_table SET y = 1902 WHERE pk = 1;`,
					Expected: []sql.Row{},
				},
				{
					Query:       `UPDATE test_table SET y = 1900 WHERE pk = 1;`,
					ExpectedErr: `constraint "year_check_min"`,
				},
				{
					// TODO: the correct error msg: `domain year does not allow null values`
					Query:       `UPDATE test_table SET y = null WHERE pk = 1;`,
					ExpectedErr: `column name 'y' is non-nullable but attempted to set a value of null`,
				},
				{
					Query:    `SELECT * FROM test_table`,
					Expected: []sql.Row{{1, 1902}, {2, 2000}},
				},
			},
		},
		{
			Name: "domain type as text type",
			SetUpScript: []string{
				`CREATE DOMAIN non_empty_string AS text NULL CONSTRAINT name_check CHECK (VALUE <> '');`,
				`CREATE TABLE non_empty_string_t (id int primary key, first_name non_empty_string, last_name non_empty_string);`,
				`INSERT INTO non_empty_string_t VALUES (1, 'John', 'Doe')`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `INSERT INTO non_empty_string_t VALUES (2, 'Jane', 'Doe')`,
					Expected: []sql.Row{},
				},
				{
					Query:       `UPDATE non_empty_string_t SET last_name = '' WHERE first_name = 'Jane'`,
					ExpectedErr: `Check constraint "name_check" violated`,
				},
				{
					Query:    `UPDATE non_empty_string_t SET last_name = NULL WHERE first_name = 'Jane'`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT * FROM non_empty_string_t`,
					Expected: []sql.Row{{1, "John", "Doe"}, {2, "Jane", nil}},
				},
			},
		},
		{
			Name: "drop domain",
			SetUpScript: []string{
				`CREATE DOMAIN year AS integer CONSTRAINT year_check CHECK (((VALUE >= 1901) AND (VALUE <= 2155)));`,
				`CREATE TABLE table_with_domain (pk int primary key, y year);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       `DROP DOMAIN year;`,
					ExpectedErr: `cannot drop type year because other objects depend on it`,
				},
				{
					Query:    `DROP TABLE table_with_domain;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `DROP DOMAIN year;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `DROP DOMAIN IF EXISTS year;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `DROP DOMAIN IF EXISTS postgres.public.year;`,
					Expected: []sql.Row{},
				},
				{
					Query:       `DROP DOMAIN IF EXISTS mydb.public.year;`,
					ExpectedErr: `DROP DOMAIN is currently only supported for the current database`,
				},
				{
					Query:       `DROP DOMAIN non_existing_domain;`,
					ExpectedErr: `type "non_existing_domain" does not exist`,
				},
			},
		},
		{
			Name: "drop domain with dependent types",
			SetUpScript: []string{
				`CREATE DOMAIN d_base AS integer;`,
				`CREATE DOMAIN d_child AS d_base CHECK (VALUE > 0);`,
				`CREATE DOMAIN d_arr AS d_base[];`,
				`CREATE TYPE d_comp AS (f1 d_base, f2 text);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       `DROP DOMAIN d_base;`,
					ExpectedErr: `cannot drop type d_base because other objects depend on it`,
				},
				{
					Query:    `SELECT typname FROM pg_type WHERE typname IN ('d_base', 'd_child', 'd_arr', 'd_comp') ORDER BY typname;`,
					Expected: []sql.Row{{"d_arr"}, {"d_base"}, {"d_child"}, {"d_comp"}},
				},
				{
					Query:    `DROP DOMAIN d_child;`,
					Expected: []sql.Row{},
				},
				{
					Query:       `DROP DOMAIN d_base;`,
					ExpectedErr: `cannot drop type d_base because other objects depend on it`,
				},
				{
					Query:    `DROP DOMAIN d_arr;`,
					Expected: []sql.Row{},
				},
				{
					Query:       `DROP DOMAIN d_base;`,
					ExpectedErr: `cannot drop type d_base because other objects depend on it`,
				},
				{
					Query:    `DROP TYPE d_comp;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `DROP DOMAIN d_base;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT count(*) FROM pg_type WHERE typname LIKE 'd\_%';`,
					Expected: []sql.Row{{0}},
				},
			},
		},
		{
			Name: "drop domain used by another domain keeps pg_type readable",
			SetUpScript: []string{
				`CREATE DOMAIN domaindroptest int4;`,
				`CREATE DOMAIN dependenttypetest domaindroptest;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       `DROP DOMAIN domaindroptest;`,
					ExpectedErr: `cannot drop type domaindroptest because other objects depend on it`,
				},
				{
					// The total count changes whenever built-in types are added, so we only verify that pg_type can be read
					Query:            `SELECT count(*) FROM pg_type;`,
					SkipResultsCheck: true,
				},
				{
					Query:    `SELECT typname FROM pg_type WHERE typname IN ('domaindroptest', 'dependenttypetest') ORDER BY typname;`,
					Expected: []sql.Row{{"dependenttypetest"}, {"domaindroptest"}},
				},
			},
		},
		{
			Name: "drop type with dependent domain",
			SetUpScript: []string{
				`CREATE TYPE mood AS ENUM ('sad', 'happy');`,
				`CREATE DOMAIN happy_mood AS mood;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       `DROP TYPE mood;`,
					ExpectedErr: `cannot drop type mood because other objects depend on it`,
				},
				{
					Query:    `SELECT typname FROM pg_type WHERE typname IN ('mood', 'happy_mood') ORDER BY typname;`,
					Expected: []sql.Row{{"happy_mood"}, {"mood"}},
				},
				{
					Query:    `DROP DOMAIN happy_mood;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `DROP TYPE mood;`,
					Expected: []sql.Row{},
				},
			},
		},
		{
			Name: "drop type with unresolvable domain in collection",
			SetUpScript: []string{
				`CREATE TEMP TABLE recur1 (f1 int);`,
				`CREATE DOMAIN array_of_recur1 AS recur1[];`,
				`DROP TABLE recur1;`,
				`CREATE TYPE pp_colors AS ENUM ('green', 'blue', 'black');`,
				`CREATE TYPE pp_rectype AS (a int, b int);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `DROP TYPE pp_colors;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CREATE TABLE pp_recpart (a pp_rectype);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `DROP TABLE pp_recpart;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `DROP TYPE pp_rectype;`,
					Expected: []sql.Row{},
				},
			},
		},
		{
			Name: "domain array type column",
			SetUpScript: []string{
				`CREATE DOMAIN vc4 AS varchar(4);`,
				`CREATE TABLE t (pk int primary key, v vc4[]);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `INSERT INTO t VALUES (1, array['ab', 'cd']::vc4[]);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `INSERT INTO t VALUES (2, '{ef,gh}');`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT * FROM t ORDER BY pk;`,
					Expected: []sql.Row{{1, "{ab,cd}"}, {2, "{ef,gh}"}},
				},
			},
		},
		{
			Name: "composite type with a domain attribute",
			SetUpScript: []string{
				`CREATE DOMAIN ct_posint AS int4 CHECK (VALUE > 0);`,
				`CREATE TYPE ct_comp AS (f1 ct_posint, f2 text);`,
				`CREATE TABLE ct_test (id int PRIMARY KEY, v ct_comp);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `INSERT INTO ct_test VALUES (1, '(5,abc)');`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT id, v FROM ct_test ORDER BY id;`,
					Expected: []sql.Row{{1, "(5,abc)"}},
				},
				{
					Query:    `SELECT (v).f1, (v).f2 FROM ct_test ORDER BY id;`,
					Expected: []sql.Row{{5, "abc"}},
				},
			},
		},
		{
			Name: "explicit cast to domain type",
			SetUpScript: []string{
				`CREATE DOMAIN year_not_null AS integer NOT NULL CONSTRAINT year_check CHECK (((VALUE >= 1901) AND (VALUE <= 2155)));`,
				`CREATE TABLE test_table (year integer);`,
				`INSERT INTO test_table VALUES (2000), (2024);`,
				`CREATE TABLE my_table (id integer);`,
				`INSERT INTO my_table VALUES (2000), (2002);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT 1903::year_not_null;`,
					Expected: []sql.Row{{1903}},
				},
				{
					Query:    `SELECT 1903::year_not_null::text;`,
					Expected: []sql.Row{{"1903"}},
				},
				{
					Query:       `SELECT 1900::year_not_null;`,
					ExpectedErr: `value for domain year_not_null violates check constraint "year_check"`,
				},
				{
					Query:       `SELECT NULL::year_not_null;`,
					ExpectedErr: `domain year_not_null does not allow null values`,
				},
				{
					Query:    `SELECT year::year_not_null from test_table order by year;`,
					Expected: []sql.Row{{2000}, {2024}},
				},
				{
					Query: `INSERT INTO test_table VALUES (null);`,
				},
				{
					Query:       `SELECT year::year_not_null from test_table;`,
					ExpectedErr: `domain year_not_null does not allow null values`,
				},
				{
					Query:    `SELECT id::year_not_null from my_table order by id;`,
					Expected: []sql.Row{{2000}, {2002}},
				},
				{
					Query: `INSERT INTO my_table VALUES (2156);`,
				},
				{
					Query:       `SELECT id::year_not_null from my_table;`,
					ExpectedErr: `value for domain year_not_null violates check constraint "year_check"`,
				},
			},
		},
		{
			Name: "domains over array types",
			SetUpScript: []string{
				`CREATE DOMAIN domint4arr AS INT4[];`,
				`CREATE DOMAIN domvarchar4arr AS VARCHAR(4)[2][3];`,
				`CREATE TABLE domarr (pk INT PRIMARY KEY, i domint4arr, v domvarchar4arr);`,
				`INSERT INTO domarr VALUES (1, '{3,4}', '{{a,b},{c,d}}'), (2, NULL, NULL);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT '{1,2}'::domint4arr, '{{a},{b}}'::domvarchar4arr;`,
					Expected: []sql.Row{{"{1,2}", "{{a},{b}}"}},
				},
				{
					Query:    `SELECT * FROM domarr ORDER BY pk;`,
					Expected: []sql.Row{{1, "{3,4}", "{{a,b},{c,d}}"}, {2, nil, nil}},
				},
				{
					Query:    `SELECT i[2], v[2][1], pg_typeof(i[2]) FROM domarr ORDER BY pk;`,
					Expected: []sql.Row{{4, "c", "integer"}, {nil, nil, "integer"}},
				},
				{
					Query: `UPDATE domarr SET i = '{{1,2},{3,4}}' WHERE pk = 2;`,
				},
				{
					Query:    `SELECT i, array_ndims(i) FROM domarr ORDER BY pk;`,
					Expected: []sql.Row{{"{3,4}", 1}, {"{{1,2},{3,4}}", 2}},
				},
			},
		},
		{
			Name: "domain defaults that need a cast",
			SetUpScript: []string{
				`CREATE SEQUENCE seq1;`,
				`CREATE DOMAIN dom_seq AS INT DEFAULT nextval('seq1');`,
				`CREATE DOMAIN dom_date AS DATE DEFAULT '2020-01-02';`,
				`CREATE DOMAIN dom_json AS JSONB DEFAULT '{"a": 1}';`,
				`CREATE DOMAIN dom_arr AS INT[] DEFAULT '{1,2}';`,
				`CREATE TABLE t (pk INT PRIMARY KEY, s dom_seq, d dom_date, j dom_json, a dom_arr);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `INSERT INTO t (pk) VALUES (1), (2);`,
				},
				{
					Query: `SELECT pk, s, d::text, j::text, a::text FROM t ORDER BY pk;`,
					Expected: []sql.Row{
						{1, 1, "2020-01-02", `{"a": 1}`, "{1,2}"},
						{2, 2, "2020-01-02", `{"a": 1}`, "{1,2}"},
					},
				},
			},
		},
		{
			Name: "domain check on a table with its own check",
			SetUpScript: []string{
				`CREATE DOMAIN dom_neg AS INT CONSTRAINT neg CHECK (VALUE < 0);`,
				`CREATE TABLE t (pk INT PRIMARY KEY CHECK (pk > 0), v dom_neg);`,
				`INSERT INTO t VALUES (1, -1);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       `INSERT INTO t VALUES (2, 1);`,
					ExpectedErr: `Check constraint "neg" violated`,
				},
				{
					Query:       `UPDATE t SET v = 1;`,
					ExpectedErr: `Check constraint "neg" violated`,
				},
				{
					Query:    `SELECT * FROM t;`,
					Expected: []sql.Row{{1, -1}},
				},
			},
		},
	})
}
