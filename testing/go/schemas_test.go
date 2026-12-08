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
	"testing"

	"github.com/dolthub/go-mysql-server/sql"
)

var SchemaTests = []ScriptTest{
	{
		Name: "implicit schema with index gets created in public schema",
		SetUpScript: []string{
			"create table employees (id int, last_name varchar(255), first_name varchar(255), primary key(id));",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query: "INSERT INTO employees VALUES (1, 'John', 'Doe'), (2, 'Jane', 'Doe');",
			},
			{
				Query: "SELECT * FROM employees;",
				Expected: []sql.Row{
					{1, "John", "Doe"},
					{2, "Jane", "Doe"},
				},
			},
			{
				Query: "SELECT * FROM public.employees;",
				Expected: []sql.Row{
					{1, "John", "Doe"},
					{2, "Jane", "Doe"},
				},
			},
		},
	},
	{
		Name: "table gets created in public schema by default",
		SetUpScript: []string{
			"CREATE TABLE test (pk BIGINT PRIMARY KEY, v1 BIGINT);",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query: "INSERT INTO public.test VALUES (1, 1), (2, 2);",
			},
			{
				Query: "SELECT * FROM public.test;",
				Expected: []sql.Row{
					{1, 1},
					{2, 2},
				},
			},
		},
	},
	{
		Name: "table creation respects search_path",
		SetUpScript: []string{
			"create schema postgres",
			// "$user" comes before public by default
			"CREATE TABLE test (pk BIGINT PRIMARY KEY, v1 BIGINT);",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query: "INSERT INTO postgres.test VALUES (1, 1), (2, 2);",
			},
			{
				Query: "SELECT * FROM postgres.test;",
				Expected: []sql.Row{
					{1, 1},
					{2, 2},
				},
			},
		},
	},
	{
		Name: "drop table",
		SetUpScript: []string{
			"CREATE TABLE t1 (pk BIGINT PRIMARY KEY, v1 BIGINT);",
			"CREATE TABLE t2 (pk BIGINT PRIMARY KEY, v1 BIGINT);",
			"CREATE TABLE t3 (pk BIGINT PRIMARY KEY, v1 BIGINT);",
			"CREATE TABLE t4 (pk BIGINT PRIMARY KEY, v1 BIGINT);",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query: "INSERT INTO t1 VALUES (1, 1), (2, 2);",
			},
			{
				Query: "INSERT INTO t2 VALUES (3, 3), (4, 4);",
			},
			{
				Query: "INSERT INTO t3 VALUES (1, 1), (2, 2);",
			},
			{
				Query: "INSERT INTO t4 VALUES (3, 3), (4, 4);",
			},
			{
				Query: "drop table t1",
			},
			{
				Query: "drop table public.t2",
			},
			{
				Query: "drop table if exists t3",
			},
			{
				Query: "drop table if exists public.t4",
			},
			{
				Query:       "INSERT INTO t1 VALUES (1, 1), (2, 2);",
				ExpectedErr: "not found",
			},
			{
				Query:       "INSERT INTO t2 VALUES (3, 3), (4, 4);",
				ExpectedErr: "not found",
			},
			{
				Query:       "INSERT INTO t3 VALUES (1, 1), (2, 2);",
				ExpectedErr: "not found",
			},
			{
				Query:       "INSERT INTO t4 VALUES (3, 3), (4, 4);",
				ExpectedErr: "not found",
			},
			{
				Query: "drop table if exists t1",
			},
			{
				Query:       "drop table t1",
				ExpectedErr: "not found",
			},
		},
	},
	{
		Name: "alter table",
		Skip: true, // alter table not supported yet
		SetUpScript: []string{
			"CREATE TABLE t1 (pk BIGINT PRIMARY KEY, v1 BIGINT);",
			"CREATE TABLE t2 (pk BIGINT PRIMARY KEY, v1 BIGINT);",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query: "alter table t1 add column v2 BIGINT;",
			},
			{
				Query: "alter table public.t2 add column v2 BIGINT;",
			},
			{
				Query: "INSERT INTO t1 VALUES (5, 5, 5), (6, 6, 6);",
			},
			{
				Query: "INSERT INTO public.t2 VALUES (7, 7, 7), (8, 8, 8);",
			},
		},
	},
	{
		Name: "table creation fails with no schema available",
		SetUpScript: []string{
			"set search_path to ''",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query:       "CREATE TABLE test (pk BIGINT PRIMARY KEY, v1 BIGINT);",
				ExpectedErr: "no schema has been selected to create in",
			},
			{
				Query: `set search_path to "$user"`,
			},
			{
				// only available schema doesn't exist
				Query:       "CREATE TABLE test (pk BIGINT PRIMARY KEY, v1 BIGINT);",
				ExpectedErr: "no schema has been selected to create in",
			},
			{
				Query: `create schema postgres`,
			},
			{
				Query: "CREATE TABLE test (pk BIGINT PRIMARY KEY, v1 BIGINT);",
			},
		},
	},
	{
		// pg_dump emits schema-qualified DDL under an empty search_path, so a type reference in a column default has
		// to survive being persisted and re-parsed with no search path to resolve it against.
		Name: "qualified type in a column default with an empty search path",
		SetUpScript: []string{
			"SELECT pg_catalog.set_config('search_path', '', false);",
			"CREATE TYPE public.registration_status AS ENUM ('PENDING', 'APPROVED', 'REJECTED');",
			`CREATE TABLE public.registration_request (
				id int NOT NULL,
				status public.registration_status DEFAULT 'PENDING'::public.registration_status NOT NULL
			);`,
		},
		Assertions: []ScriptTestAssertion{
			{
				Query: "ALTER TABLE ONLY public.registration_request ADD CONSTRAINT registration_request_pkey PRIMARY KEY (id);",
			},
			{
				Query: "INSERT INTO public.registration_request (id) VALUES (1);",
			},
			{
				Query: "SELECT id, status FROM public.registration_request;",
				Expected: []sql.Row{
					{1, "PENDING"},
				},
			},
		},
	},
	{
		// The same round trip has to keep the schema straight when the bare type name is ambiguous.
		Name: "qualified type in a column default when the type name is ambiguous",
		SetUpScript: []string{
			"CREATE SCHEMA schema1;",
			"CREATE SCHEMA schema2;",
			"CREATE TYPE schema1.status AS ENUM ('one');",
			"CREATE TYPE schema2.status AS ENUM ('two');",
			"CREATE TABLE public.t1 (id int NOT NULL, status schema2.status DEFAULT 'two'::schema2.status NOT NULL);",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query: "ALTER TABLE ONLY public.t1 ADD CONSTRAINT t1_pkey PRIMARY KEY (id);",
			},
			{
				Query: "INSERT INTO public.t1 (id) VALUES (1);",
			},
			{
				Query: "SELECT id, status FROM public.t1;",
				Expected: []sql.Row{
					{1, "two"},
				},
			},
		},
	},
	{
		// An unqualified function name resolves through the search path, and not through the schema of a table that
		// the statement references. Column defaults keep the schema of the function they resolved to.
		Name: "unqualified function calls resolve through the search path, not the table's schema",
		SetUpScript: []string{
			"CREATE SCHEMA s2;",
			"CREATE TABLE s2.n (x int);",
			"INSERT INTO s2.n VALUES (1);",
			"CREATE FUNCTION public.myf(x int) RETURNS int AS $$ SELECT x + 1 $$ LANGUAGE sql;",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "SELECT myf(x) FROM s2.n;",
				Expected: []sql.Row{{2}},
			},
			{
				Query: "CREATE FUNCTION s2.myf(x int) RETURNS int AS $$ SELECT x + 100 $$ LANGUAGE sql;",
			},
			{
				Query:    "SELECT myf(x) FROM s2.n;",
				Expected: []sql.Row{{2}},
			},
			{
				Query:            "SELECT s2.myf(x) FROM s2.n;",
				Expected:         []sql.Row{{101}},
				ExpectedColNames: []string{"myf"},
			},
			{
				Query:    "SELECT x FROM s2.n WHERE myf(x) = 2;",
				Expected: []sql.Row{{1}},
			},
			{
				Query: "ALTER TABLE s2.n ADD COLUMN y int DEFAULT myf(1);",
			},
			{
				Query:    "SELECT x, y FROM s2.n;",
				Expected: []sql.Row{{1, 2}},
			},
			{
				Query: "SET search_path = s2, public;",
			},
			{
				Query:    "SELECT myf(x) FROM s2.n;",
				Expected: []sql.Row{{101}},
			},
			{
				Query: "INSERT INTO s2.n (x) VALUES (5);",
			},
			{
				Query: "SET search_path = '';",
			},
			{
				Query: "INSERT INTO s2.n (x) VALUES (6);",
			},
			{
				Query:    "SELECT x, y FROM s2.n ORDER BY x;",
				Expected: []sql.Row{{1, 2}, {5, 2}, {6, 2}},
			},
		},
	},
	{
		// An unqualified name matches the overloads in every schema on the search path, where pg_catalog comes first
		// unless the path places it later. An overload hides any with the same parameter types later on the path.
		Name: "unqualified function calls match overloads across the search path",
		SetUpScript: []string{
			"CREATE SCHEMA s2;",
			"CREATE FUNCTION public.upper(x text) RETURNS text AS $$ SELECT 'shadowed' $$ LANGUAGE sql;",
			"CREATE FUNCTION public.myf(x int) RETURNS int AS $$ SELECT 1 $$ LANGUAGE sql;",
			"CREATE FUNCTION s2.myf(x bigint) RETURNS int AS $$ SELECT 2 $$ LANGUAGE sql;",
			"CREATE FUNCTION public.myg(x int) RETURNS int AS $$ SELECT 1 $$ LANGUAGE sql;",
			"CREATE FUNCTION s2.myg(x int) RETURNS int AS $$ SELECT 2 $$ LANGUAGE sql;",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "SELECT upper('q');",
				Expected: []sql.Row{{"Q"}},
			},
			{
				Query:    "SELECT public.upper('q');",
				Expected: []sql.Row{{"shadowed"}},
			},
			{
				Query:    "SELECT myf(1), myg(1);",
				Expected: []sql.Row{{1, 1}},
			},
			{
				Query: "SET search_path = s2, public;",
			},
			{
				Query:    "SELECT myf(1), myf(1::bigint), myg(1);",
				Expected: []sql.Row{{1, 2, 2}},
			},
			{
				Query: "SET search_path = public, pg_catalog;",
			},
			{
				Query:    "SELECT upper('q');",
				Expected: []sql.Row{{"shadowed"}},
			},
		},
	},
	{
		// A built-in function in a column expression keeps being called once a search path places a function with the
		// same name and parameter types ahead of pg_catalog
		Name: "built-in function calls in column expressions are not shadowed by later functions",
		SetUpScript: []string{
			"CREATE TABLE t (a int PRIMARY KEY, b text DEFAULT upper('q'), c text GENERATED ALWAYS AS (upper(b)) STORED, CONSTRAINT chk_len CHECK (length('abc') = 3));",
			"ALTER TABLE t ADD COLUMN d text DEFAULT upper('r');",
			"ALTER TABLE t ADD CONSTRAINT chk_abs CHECK (abs(a) >= 0);",
			"CREATE FUNCTION public.upper(text) RETURNS text AS $$ SELECT 'shadowed' $$ LANGUAGE sql;",
			"CREATE FUNCTION public.length(text) RETURNS int AS $$ SELECT 0 $$ LANGUAGE sql;",
			"CREATE FUNCTION public.abs(int) RETURNS int AS $$ SELECT -1 $$ LANGUAGE sql;",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query: "SET search_path = public, pg_catalog;",
			},
			{
				Query:    "SELECT upper('q');",
				Expected: []sql.Row{{"shadowed"}},
			},
			{
				Query: "INSERT INTO t (a) VALUES (1);",
			},
			{
				Query:    "SELECT * FROM t;",
				Expected: []sql.Row{{1, "Q", "Q", "R"}},
			},
			{
				Query: "RESET search_path;",
			},
			{
				// TODO: Postgres shows the generation expression as upper(b)
				Query: "SELECT column_name, column_default, generation_expression FROM information_schema.columns WHERE table_name = 't' ORDER BY ordinal_position;",
				Expected: []sql.Row{
					{"a", nil, nil},
					{"b", "upper('q'::text)", nil},
					{"c", nil, `(upper("b"))`},
					{"d", "upper('r'::text)", nil},
				},
			},
			{
				// TODO: Postgres shows check clauses in parentheses, without quoting column names
				Query: "SELECT constraint_name, check_clause FROM information_schema.check_constraints WHERE constraint_name NOT LIKE '%_not_null' ORDER BY constraint_name;",
				Expected: []sql.Row{
					{"chk_abs", `abs("a") >= 0`},
					{"chk_len", "length('abc'::text) = 3"},
				},
			},
			{
				Query: "SELECT conname, pg_get_constraintdef(oid) FROM pg_constraint WHERE contype = 'c' ORDER BY conname;",
				Expected: []sql.Row{
					{"chk_abs", `chk_abs CHECK abs("a") >= 0 ENFORCED`},
					{"chk_len", "chk_len CHECK length('abc'::text) = 3 ENFORCED"},
				},
			},
			{
				Query: "SHOW CREATE TABLE t;",
				Expected: []sql.Row{{"t", "CREATE TABLE \"t\" (\n" +
					"  \"a\" integer NOT NULL,\n" +
					"  \"b\" text DEFAULT (upper('q'::text)),\n" +
					"  \"c\" text GENERATED ALWAYS AS (upper(\"b\")) STORED,\n" +
					"  \"d\" text DEFAULT (upper('r'::text)),\n" +
					"  PRIMARY KEY (\"a\"),\n" +
					"  CONSTRAINT \"chk_abs\" CHECK (abs(\"a\") >= 0),\n" +
					"  CONSTRAINT \"chk_len\" CHECK (length('abc'::text) = 3)\n" +
					")"}},
			},
			{
				// A built-in function is shown with its schema when the search path hides it, as Postgres does
				Query: "SET search_path = public, pg_catalog;",
			},
			{
				Query: "SELECT column_name, column_default FROM information_schema.columns WHERE table_name = 't' AND column_default IS NOT NULL ORDER BY ordinal_position;",
				Expected: []sql.Row{
					{"b", "pg_catalog.upper('q'::text)"},
					{"d", "pg_catalog.upper('r'::text)"},
				},
			},
			{
				Query: "SELECT constraint_name, check_clause FROM information_schema.check_constraints WHERE constraint_name NOT LIKE '%_not_null' ORDER BY constraint_name;",
				Expected: []sql.Row{
					{"chk_abs", `pg_catalog.abs("a") >= 0`},
					{"chk_len", "pg_catalog.length('abc'::text) = 3"},
				},
			},
			{
				Query: "SHOW CREATE TABLE t;",
				Expected: []sql.Row{{"t", "CREATE TABLE \"t\" (\n" +
					"  \"a\" integer NOT NULL,\n" +
					"  \"b\" text DEFAULT (pg_catalog.upper('q'::text)),\n" +
					"  \"c\" text GENERATED ALWAYS AS (pg_catalog.upper(\"b\")) STORED,\n" +
					"  \"d\" text DEFAULT (pg_catalog.upper('r'::text)),\n" +
					"  PRIMARY KEY (\"a\"),\n" +
					"  CONSTRAINT \"chk_abs\" CHECK (pg_catalog.abs(\"a\") >= 0),\n" +
					"  CONSTRAINT \"chk_len\" CHECK (pg_catalog.length('abc'::text) = 3)\n" +
					")"}},
			},
		},
	},
	{
		Name: "search path returns user table before public table",
		SetUpScript: []string{
			"create schema postgres",
			"CREATE TABLE public.test (pk BIGINT PRIMARY KEY, v1 BIGINT);",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query: "INSERT INTO public.test VALUES (1, 1);",
			},
			{
				Query: "SELECT * FROM test;",
				Expected: []sql.Row{
					{1, 1},
				},
			},
			{
				Query: "CREATE TABLE postgres.test (pk BIGINT PRIMARY KEY, v1 BIGINT);",
			},
			{
				Query:    "INSERT INTO postgres.test VALUES (2, 2);",
				Expected: []sql.Row{},
			},
			{
				Query: "SELECT * FROM test;",
				Expected: []sql.Row{
					{2, 2},
				},
			},
		},
	},
	{
		Name: "empty search path will not resolve tables",
		SetUpScript: []string{
			"CREATE TABLE public.test (pk BIGINT PRIMARY KEY, v1 BIGINT);",
			"set search_path to ''",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query: "INSERT INTO public.test VALUES (1, 1);",
			},
			{
				Query:           "SELECT * FROM test;",
				ExpectedErr:     `table not found: test`, // TODO: `relation "test" does not exist`
				ExpectedErrCode: "42P01",
			},
			{
				Query: "SELECT * FROM public.test;",
				Expected: []sql.Row{
					{1, 1},
				},
			},
		},
	},
	{
		Name: "public schema qualifier",
		SetUpScript: []string{
			"CREATE TABLE public.test (pk BIGINT PRIMARY KEY, v1 BIGINT);",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "INSERT INTO public.test VALUES (1, 1), (2, 2);",
				Expected: []sql.Row{},
			},
			{
				Query: "SELECT * FROM public.test;",
				Expected: []sql.Row{
					{1, 1},
					{2, 2},
				},
			},
		},
	},
	{
		Name: "public schema qualifier, multiple tables",
		SetUpScript: []string{
			"CREATE TABLE public.test (pk BIGINT PRIMARY KEY, v1 BIGINT);",
			"CREATE TABLE public.test2 (pk BIGINT PRIMARY KEY, v1 BIGINT);",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "INSERT INTO public.test VALUES (1, 1), (2, 2);",
				Expected: []sql.Row{},
			},
			{
				Query:    "INSERT INTO public.test2 VALUES (3, 3), (4, 4);",
				Expected: []sql.Row{},
			},
			{
				Query: "SELECT * FROM public.test;",
				Expected: []sql.Row{
					{1, 1},
					{2, 2},
				},
			},
			{
				Query: "SELECT * FROM public.test2;",
				Expected: []sql.Row{
					{3, 3},
					{4, 4},
				},
			},
		},
	},
	{
		Name: "public db and schema qualifier",
		SetUpScript: []string{
			"CREATE TABLE postgres.public.test (pk BIGINT PRIMARY KEY, v1 BIGINT);",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "INSERT INTO postgres.public.test VALUES (1, 1), (2, 2);",
				Expected: []sql.Row{},
			},
			{
				Query: "SELECT * FROM postgres.public.test;",
				Expected: []sql.Row{
					{1, 1},
					{2, 2},
				},
			},
		},
	},
	{
		Name: "create new schema",
		Assertions: []ScriptTestAssertion{
			{
				Query: "create schema mySchema",
			},
			{
				Query: "create schema otherSchema",
			},
			{
				Query: "CREATE TABLE mySchema.test (pk BIGINT PRIMARY KEY, v1 BIGINT);",
			},
			{
				Query: "insert into mySchema.test values (1,1), (2,2)",
			},
			{
				Query: "CREATE TABLE otherSchema.test (pk BIGINT PRIMARY KEY, v1 BIGINT);",
			},
			{
				Query: "insert into otherSchema.test values (3,3), (4,4)",
			},
			{
				Query: "SELECT * FROM mySchema.test;",
				Expected: []sql.Row{
					{1, 1},
					{2, 2},
				},
			},
			{
				Query: "SELECT * FROM otherSchema.test;",
				Expected: []sql.Row{
					{3, 3},
					{4, 4},
				},
			},
		},
	},
	{
		Name: "Create schema authorized role",
		Assertions: []ScriptTestAssertion{
			{
				Query: "create schema AUTHORIZATION myUser",
			},
			{
				Query: "CREATE TABLE myUser.test (pk BIGINT PRIMARY KEY, v1 BIGINT);",
			},
			{
				Query: "insert into myUser.test values (1,1), (2,2)",
			},
			{
				Query:       "CREATE SCHEMA myuser",
				ExpectedErr: "schema exists",
			},
		},
	},
	{
		Name: "create schema invalid names",
		Assertions: []ScriptTestAssertion{
			{
				Query:       `create schema ""`,
				ExpectedErr: "cannot be empty",
			},
			{
				Query:       "create schema dolt_123",
				Skip:        true, // TODO: reserve the dolt_ namespace
				ExpectedErr: "invalid schema name",
			},
		},
	},
	{
		Name: "schema already exists",
		Assertions: []ScriptTestAssertion{
			{
				Query: "create schema mySchema",
			},
			{
				Query:       "create schema MYSCHEMA",
				ExpectedErr: "can't create schema myschema; schema exists",
			},
		},
	},
	{
		Name: "create new schema (diff order)",
		Assertions: []ScriptTestAssertion{
			{
				Query: "create schema mySchema",
			},
			{
				Query: "create schema otherSchema",
			},
			{
				Query: "CREATE TABLE mySchema.test (pk BIGINT PRIMARY KEY, v1 BIGINT);",
			},
			{
				Query:    "insert into mySchema.test values (1,1), (2,2)",
				Expected: []sql.Row{},
			},
			{
				Query: "SELECT * FROM mySchema.test;",
				Expected: []sql.Row{
					{1, 1},
					{2, 2},
				},
			},
			{
				Query: "CREATE TABLE otherSchema.test (pk BIGINT PRIMARY KEY, v1 BIGINT);",
			},
			{
				Query:    "insert into otherSchema.test values (3,3), (4,4)",
				Expected: []sql.Row{},
			},
			{
				Query: "SELECT * FROM otherSchema.test;",
				Expected: []sql.Row{
					{3, 3},
					{4, 4},
				},
			},
		},
	},
	{
		Name: "insert, update, delete with schema",
		Assertions: []ScriptTestAssertion{
			{
				Query: "create schema mySchema",
			},
			{
				Query: "create schema otherSchema",
			},
			{
				Query: "CREATE TABLE mySchema.test (pk BIGINT PRIMARY KEY, v1 BIGINT);",
			},
			{
				Query: "CREATE TABLE otherSchema.test (pk BIGINT PRIMARY KEY, v1 BIGINT);",
			},
			{
				Query: "insert into mySchema.test values (1,1), (2,2)",
			},
			{
				Query:    "insert into otherSchema.test values (3,3), (4,4)",
				Expected: []sql.Row{},
			},
			{
				Query: "update mySchema.test set v1 = 3 where pk = 1",
			},
			{
				Query: "update otherSchema.test set v1 = 4 where pk = 3",
			},
			{
				Query: "delete from mySchema.test where pk = 2",
			},
			{
				Query: "delete from otherSchema.test where pk = 4",
			},
			{
				Query: "SELECT * FROM mySchema.test;",
				Expected: []sql.Row{
					{1, 3},
				},
			},
			{
				Query: "SELECT * FROM otherSchema.test;",
				Expected: []sql.Row{
					{3, 4},
				},
			},
		},
	},
	{
		Name: "schema does not exist",
		Assertions: []ScriptTestAssertion{
			{
				Query: "create schema mySchema",
			},
			{
				Query: "CREATE TABLE mySchema.test (pk BIGINT PRIMARY KEY, v1 BIGINT);",
			},
			{
				Query:       "CREATE TABLE otherSchema.test (pk BIGINT PRIMARY KEY, v1 BIGINT);",
				ExpectedErr: "database schema not found",
			},
			{
				Query: "insert into mySchema.test values (1,1), (2,2)",
			},
			{
				Query:       "insert into otherSchema.test values (3,3), (4,4)",
				ExpectedErr: "table not found",
			},
			{
				Query: "SELECT * FROM mySchema.test;",
				Expected: []sql.Row{
					{1, 1},
					{2, 2},
				},
			},
			{
				Query:       "SELECT * FROM otherSchema.test;",
				ExpectedErr: "table not found",
			},
		},
	},
	{
		Name: "create new database and new schema",
		SetUpScript: []string{
			"CREATE DATABASE db2;",
			"USE db2;",
			"create schema schema2;",
			"use postgres",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query: "CREATE TABLE db2.schema2.test (pk BIGINT PRIMARY KEY, v1 BIGINT);",
			},
			{
				Query: "INSERT INTO db2.schema2.test VALUES (1, 1), (2, 2);",
			},
			{
				Query: "SELECT * FROM db2.schema2.test;",
				Expected: []sql.Row{
					{1, 1},
					{2, 2},
				},
			},
		},
	},
	{
		Name: "non default schema qualifier",
		SetUpScript: []string{
			"CREATE SCHEMA myschema",
			"SET search_path = 'myschema'",
			"CREATE TABLE mytbl (pk BIGINT PRIMARY KEY, v1 BIGINT);",
			"INSERT INTO mytbl VALUES (1, 1), (2, 2)",
			"CREATE VIEW myvw AS SELECT pk+3, v1 from mytbl",
			"SET search_path TO DEFAULT",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "SHOW search_path",
				Expected: []sql.Row{{`"$user", public`}},
			},
			{
				Query:       "SELECT * FROM mytbl;",
				ExpectedErr: "table not found",
			},
			{
				Query:       "SELECT * FROM myvw;",
				ExpectedErr: "table not found",
			},
			{
				Query: "SELECT * FROM myschema.mytbl;",
				Expected: []sql.Row{
					{1, 1},
					{2, 2},
				},
			},
			{
				Query: "SELECT * FROM myschema.myvw;",
				Expected: []sql.Row{
					{4, 1},
					{5, 2},
				},
			},
		},
	},
	{
		Name: "add new table in new schema, commit, status",
		SetUpScript: []string{
			"CREATE SCHEMA myschema",
			"Create table myschema.mytbl (pk BIGINT PRIMARY KEY, v1 BIGINT);",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query: "SELECT * FROM dolt.status;",
				Expected: []sql.Row{
					{"myschema.mytbl", "f", "new table"},
					{"myschema", "f", "new schema"},
				},
			},
			{
				Query: "select dolt_add('.')",
				Expected: []sql.Row{
					{int64(0)},
				},
			},
			{
				Query: "SELECT * FROM dolt.status;",
				Expected: []sql.Row{
					{"myschema.mytbl", "t", "new table"},
					{"myschema", "t", "new schema"},
				},
			},
			{
				Query:            "select dolt_commit('-m', 'new table in new schema')",
				SkipResultsCheck: true,
			},
			{
				Query:    "SELECT * FROM dolt.status;",
				Expected: []sql.Row{},
			},
			{
				Query: "select message from dolt.log order by date desc limit 1",
				Expected: []sql.Row{
					{"new table in new schema"},
				},
			},
		},
	},
	{
		Name: "add new table in new schema, commit -Am",
		SetUpScript: []string{
			"CREATE SCHEMA myschema",
			"Create table myschema.mytbl (pk BIGINT PRIMARY KEY, v1 BIGINT);",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query: "SELECT * FROM dolt.status;",
				Expected: []sql.Row{
					{"myschema.mytbl", "f", "new table"},
					{"myschema", "f", "new schema"},
				},
			},
			{
				Query:            "select dolt_commit('-Am', 'new table in new schema')",
				SkipResultsCheck: true,
			},
			{
				Query:    "SELECT * FROM dolt.status;",
				Expected: []sql.Row{},
			},
			{
				Query: "select message from dolt.log order by date desc limit 1",
				Expected: []sql.Row{
					{"new table in new schema"},
				},
			},
		},
	},
	{
		Name: "merge new table in new schema",
		SetUpScript: []string{
			"select dolt_checkout('-b', 'branch1')",
			"CREATE SCHEMA branchschema",
			"Create table branchschema.mytbl (pk BIGINT PRIMARY KEY, v1 BIGINT);",
			"INSERT INTO branchschema.mytbl VALUES (1, 1), (2, 2)",
			"Create table branchschema.mytbl2 (pk BIGINT PRIMARY KEY, v1 BIGINT);",
			"INSERT INTO branchschema.mytbl2 VALUES (3, 3), (4, 4)",
			"select dolt_commit('-Am', 'new table in new schema')",
			"select dolt_checkout('main')",
			"create schema mainschema",
			"create table mainschema.maintable (pk BIGINT PRIMARY KEY, v1 BIGINT);",
			"insert into mainschema.maintable values (5, 5), (6, 6)",
			"select dolt_commit('-Am', 'new table in main')",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "select length(dolt_merge('branch1')::text)",
				Expected: []sql.Row{{57}},
			},
			{
				Query: "SELECT * from mainschema.maintable",
				Expected: []sql.Row{
					{5, 5},
					{6, 6},
				},
			},
			{
				Query: "SELECT * from branchschema.mytbl",
				Expected: []sql.Row{
					{1, 1},
					{2, 2},
				},
			},
			{
				Query: "SELECT * from branchschema.mytbl2",
				Expected: []sql.Row{
					{3, 3},
					{4, 4},
				},
			},
		},
	},
	{
		Name: "create new schema with no tables, add and commit",
		SetUpScript: []string{
			"CREATE SCHEMA myschema",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "SELECT * FROM dolt.status;",
				Expected: []sql.Row{{"myschema", "f", "new schema"}},
			},
			{
				Query: "select dolt_add('.')",
				Expected: []sql.Row{
					{int64(0)},
				},
			},
			{
				Query:    "SELECT * FROM dolt.status;",
				Expected: []sql.Row{{"myschema", "t", "new schema"}},
			},
			{
				Query:            "select dolt_commit('-m', 'new schema')",
				SkipResultsCheck: true,
			},
			{
				Query:    "SELECT * FROM dolt.status;",
				Expected: []sql.Row{},
			},
			{
				Query: "select message from dolt.log order by date desc limit 1",
				Expected: []sql.Row{
					{"new schema"},
				},
			},
		},
	},
	{
		Name: "USE branches",
		SetUpScript: []string{
			`USE "postgres/main"`,
			"CREATE SCHEMA myschema",
			"SET search_path = 'myschema'",
			"CREATE TABLE mytbl (pk BIGINT PRIMARY KEY, v1 BIGINT);",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "SELECT active_branch();",
				Expected: []sql.Row{{"main"}},
			},
			{
				Query: "SELECT current_schemas(true);",
				Expected: []sql.Row{
					{"{pg_catalog,myschema}"},
				},
			},
			{
				Query: "SELECT catalog_name, schema_name FROM information_schema.schemata;",
				Expected: []sql.Row{
					{"postgres", "dolt"},
					{"postgres", "myschema"},
					{"postgres", "pg_catalog"},
					{"postgres", "public"},
					{"postgres", "information_schema"},
					{"postgres/main", "dolt"},
					{"postgres/main", "myschema"},
					{"postgres/main", "pg_catalog"},
					{"postgres/main", "public"},
					{"postgres/main", "information_schema"}},
			},
			{
				Query: "SELECT schema_name FROM information_schema.schemata WHERE catalog_name = 'postgres/main';",
				Expected: []sql.Row{
					{"dolt"},
					{"myschema"},
					{"pg_catalog"},
					{"public"},
					{"information_schema"},
				},
			},
			{
				Query: "SELECT schema_name FROM information_schema.schemata WHERE catalog_name = 'postgres';",
				Expected: []sql.Row{
					{"dolt"},
					{"myschema"},
					{"pg_catalog"},
					{"public"},
					{"information_schema"},
				},
			},
			{
				Query:    "SELECT * FROM mytbl;",
				Expected: []sql.Row{},
			},
			{
				Query: "SELECT schemaname, tablename FROM pg_catalog.pg_tables WHERE schemaname not in ('pg_catalog', 'information_schema', 'dolt') and left(tablename, 5) <> 'dolt_';",
				Expected: []sql.Row{
					{"myschema", "mytbl"},
				},
			},
			{
				Query: "SELECT * FROM dolt.status;",
				Expected: []sql.Row{
					{"myschema.mytbl", "f", "new table"},
					{"myschema", "f", "new schema"},
				},
			},
			{
				Query:            "SELECT dolt_commit('-A', '-m', 'Add mytbl');",
				SkipResultsCheck: true,
			},
			{
				Query:    "SELECT * FROM dolt.status;",
				Expected: []sql.Row{},
			},
			{
				Query:    "SELECT dolt_branch('newbranch')",
				Expected: []sql.Row{{int64(0)}},
			},
			{
				Query:    "USE 'postgres/newbranch'",
				Expected: []sql.Row{},
			},
			{
				Query: "SELECT current_schemas(true);",
				Expected: []sql.Row{
					{"{pg_catalog,myschema}"},
				},
			},
			{
				Query:    "CREATE SCHEMA newbranchschema;",
				Expected: []sql.Row{},
			},
			{
				Query:    "SET search_path TO 'newbranchschema'",
				Expected: []sql.Row{},
			},
			{
				Query: "SELECT current_schemas(true);",
				Expected: []sql.Row{
					{"{pg_catalog,newbranchschema}"},
				},
			},
			{
				Query:    "CREATE TABLE mytbl2 (pk BIGINT PRIMARY KEY, v1 BIGINT);",
				Expected: []sql.Row{},
			},
			{
				Query: "SELECT schema_name FROM information_schema.schemata WHERE catalog_name = 'postgres/newbranch';",
				Expected: []sql.Row{
					{"dolt"},
					{"myschema"},
					{"newbranchschema"},
					{"pg_catalog"},
					{"public"},
					{"information_schema"},
				},
			},
			{
				Query: "SELECT schema_name FROM information_schema.schemata WHERE catalog_name = 'postgres';",
				Expected: []sql.Row{
					{"dolt"},
					{"myschema"},
					{"pg_catalog"},
					{"public"},
					{"information_schema"},
				},
			},
			{
				Query: "SELECT schemaname, tablename FROM pg_catalog.pg_tables WHERE schemaname not in ('pg_catalog', 'information_schema', 'dolt') and left(tablename, 5) <> 'dolt_';",
				Expected: []sql.Row{
					{"myschema", "mytbl"},
					{"newbranchschema", "mytbl2"},
				},
			},
		},
	},
	{
		Name: "drop schema",
		SetUpScript: []string{
			"CREATE SCHEMA dropme",
			`CREATE schema "hasTables"`,
			"CREATE TABLE hasTables.t1 (pk BIGINT PRIMARY KEY, v1 BIGINT);",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query: "Show schemas",
				Expected: []sql.Row{
					{"dolt"},
					{"dropme"},
					{"hasTables"},
					{"pg_catalog"},
					{"public"},
					{"information_schema"},
				},
			},
			{
				Query:    "DROP SCHEMA dropme;",
				Expected: []sql.Row{},
			},
			{
				Query: "Show schemas",
				Expected: []sql.Row{
					{"dolt"},
					{"hasTables"},
					{"pg_catalog"},
					{"public"},
					{"information_schema"},
				},
			},
			{
				Query:       "DROP SCHEMA dropme;",
				ExpectedErr: "database schema not found",
			},
			{
				Query: "drop schema if exists dropme;",
			},
			{
				Query:       "DROP SCHEMA hasTables;",
				ExpectedErr: "cannot drop schema hastables because other objects depend on it",
			},
			{
				Skip:  true, // not implemented yet
				Query: "drop schema hasTables cascade;",
			},
			{
				Query: "create schema hastype;",
			},
			{
				Query: "create type hastype.mytype as enum('a', 'b', 'c');",
			},
			{
				Query:       "DROP SCHEMA hastype;",
				ExpectedErr: "cannot drop schema hastype because other objects depend on it",
			},
			{
				Query: "create schema hassequence;",
			},
			{
				Query: "create sequence hassequence.myseq start 1 increment 1;",
			},
			{
				Query:       "DROP SCHEMA hassequence;",
				ExpectedErr: "cannot drop schema hassequence because other objects depend on it",
			},
		},
	},
	{
		Name: "schema names that are prefixes of other schema names",
		SetUpScript: []string{
			"CREATE SCHEMA r1;",
			"CREATE SCHEMA r10;",
			"CREATE SCHEMA r100;",
			"CREATE TABLE r10.events (id int PRIMARY KEY, body text);",
			"CREATE TABLE r100.events (id int PRIMARY KEY, body text);",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "INSERT INTO r10.events VALUES (1, 'ten');",
				Expected: []sql.Row{},
			},
			{
				Query:    "INSERT INTO r100.events VALUES (2, 'hundred');",
				Expected: []sql.Row{},
			},
			{
				Query:    "SELECT table_schema, table_name FROM information_schema.tables WHERE table_schema IN ('r1', 'r10', 'r100') ORDER BY table_schema, table_name;",
				Expected: []sql.Row{{"r10", "events"}, {"r100", "events"}},
			},
			{
				Query:    "DROP SCHEMA r1;",
				Expected: []sql.Row{},
			},
			{
				Query:    "CREATE SCHEMA r1;",
				Expected: []sql.Row{},
			},
			{
				Query:    "CREATE TABLE r1.events (id int PRIMARY KEY, body text);",
				Expected: []sql.Row{},
			},
			{
				Query:    "INSERT INTO r1.events VALUES (3, 'one');",
				Expected: []sql.Row{},
			},
			{
				Query:    "SELECT id, body FROM r1.events;",
				Expected: []sql.Row{{3, "one"}},
			},
			{
				Query:    "SELECT id, body FROM r10.events;",
				Expected: []sql.Row{{1, "ten"}},
			},
			{
				Query:    "SELECT id, body FROM r100.events;",
				Expected: []sql.Row{{2, "hundred"}},
			},
			{
				Query: "SELECT table_name, staged, status FROM dolt.status ORDER BY table_name;",
				Expected: []sql.Row{
					{"r1", "f", "new schema"},
					{"r1.events", "f", "new table"},
					{"r10", "f", "new schema"},
					{"r10.events", "f", "new table"},
					{"r100", "f", "new schema"},
					{"r100.events", "f", "new table"},
				},
			},
			{
				Query:            "SELECT dolt_commit('-Am', 'prefix schemas');",
				SkipResultsCheck: true,
			},
			{
				Query:    "SELECT * FROM dolt.status;",
				Expected: []sql.Row{},
			},
		},
	},
	{
		Name: "DROP TABLE IF EXISTS outside search_path with shadowing public table",
		SetUpScript: []string{
			"CREATE SCHEMA s;",
			"CREATE TABLE public.t (id int PRIMARY KEY, v text);",
			"INSERT INTO public.t VALUES (1, 'pub');",
			"CREATE TABLE s.t (id int PRIMARY KEY, v text);",
			"INSERT INTO s.t VALUES (1, 's');",
			"CREATE TABLE s.only_in_s (id int PRIMARY KEY);",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "DROP TABLE IF EXISTS s.only_in_s;",
				Expected: []sql.Row{},
			},
			{
				Query:       "SELECT * FROM s.only_in_s;",
				ExpectedErr: "table not found",
			},
			{
				Query:    "DROP TABLE IF EXISTS s.t;",
				Expected: []sql.Row{},
			},
			{
				Query:       "SELECT * FROM s.t;",
				ExpectedErr: "table not found",
			},
			{
				// Dropping again with IF EXISTS must succeed even though public.t still exists.
				Query:    "DROP TABLE IF EXISTS s.t;",
				Expected: []sql.Row{},
			},
			{
				Query:    "DROP TABLE IF EXISTS nonexistent_schema.t;",
				Expected: []sql.Row{},
			},
			{
				Query:    "SELECT id, v FROM public.t;",
				Expected: []sql.Row{{1, "pub"}},
			},
		},
	},
	{
		Name: "ALTER TABLE RENAME TO and RENAME COLUMN outside search_path with shadowing and cross-schema FKs",
		SetUpScript: []string{
			"CREATE SCHEMA s;",
			"CREATE SCHEMA s2;",
			"CREATE TABLE public.t1 (id int PRIMARY KEY, v text);",
			"INSERT INTO public.t1 VALUES (1, 'pub');",
			"CREATE TABLE s.t1 (id int PRIMARY KEY, v text);",
			"INSERT INTO s.t1 VALUES (1, 's');",
			"CREATE TABLE s2.child (id int PRIMARY KEY, p_id int REFERENCES s.t1(id));",
			"INSERT INTO s2.child VALUES (10, 1);",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "ALTER TABLE s.t1 RENAME TO t2;",
				Expected: []sql.Row{},
			},
			{
				// public.t1 must be untouched.
				Query:    "SELECT id, v FROM public.t1;",
				Expected: []sql.Row{{1, "pub"}},
			},
			{
				Query:       "SELECT * FROM s.t1;",
				ExpectedErr: "table not found",
			},
			{
				Query:    "SELECT id, v FROM s.t2;",
				Expected: []sql.Row{{1, "s"}},
			},
			{
				// Cross-schema FK from s2.child must now reference s.t2.
				Query:    "INSERT INTO s.t2 VALUES (2, 's2');",
				Expected: []sql.Row{},
			},
			{
				Query:    "INSERT INTO s2.child VALUES (20, 2);",
				Expected: []sql.Row{},
			},
			{
				Query:           "INSERT INTO s2.child VALUES (21, 999);",
				ExpectedErr:     "Foreign key violation",
				ExpectedErrCode: "23503",
			},
			{
				// Renaming the referenced column on s.t2 must update s2.child's FK without failing or touching schema s.
				Query:    "ALTER TABLE s.t2 RENAME COLUMN id TO pid;",
				Expected: []sql.Row{},
			},
			{
				Query:    "INSERT INTO s.t2 VALUES (3, 's3');",
				Expected: []sql.Row{},
			},
			{
				Query:    "INSERT INTO s2.child VALUES (30, 3);",
				Expected: []sql.Row{},
			},
			{
				Query:           "INSERT INTO s2.child VALUES (31, 999);",
				ExpectedErr:     "Foreign key violation",
				ExpectedErrCode: "23503",
			},
		},
	},
	{
		Name: "DROP CONSTRAINT unique index and DROP INDEX outside search_path with shadowing public objects",
		SetUpScript: []string{
			"CREATE SCHEMA s;",
			"CREATE SCHEMA s2;",
			"CREATE TABLE public.u (id int PRIMARY KEY, k int, CONSTRAINT uq_k UNIQUE (k));",
			"CREATE INDEX idx_v ON public.u (k);",
			"INSERT INTO public.u VALUES (1, 100);",
			"CREATE TABLE s.u (id int PRIMARY KEY, k int, CONSTRAINT uq_k UNIQUE (k));",
			"CREATE INDEX idx_v ON s.u (k);",
			"INSERT INTO s.u VALUES (1, 100);",
			"CREATE TABLE s2.p_idx (id int PRIMARY KEY, code int);",
			"CREATE UNIQUE INDEX same_idx ON s2.p_idx (code);",
			"CREATE TABLE s2.c_idx (id int PRIMARY KEY, code int REFERENCES s2.p_idx (code));",
			"INSERT INTO s2.p_idx VALUES (1, 42);",
			"INSERT INTO s2.c_idx VALUES (1, 42);",
			"CREATE TABLE s.other_idx (id int PRIMARY KEY, code int);",
			"CREATE UNIQUE INDEX same_idx ON s.other_idx (code);",
		},
		Assertions: []ScriptTestAssertion{
			{
				// Dropping unique constraint on s.u must drop s.u's constraint, leaving public.u's intact.
				Query:    "ALTER TABLE s.u DROP CONSTRAINT uq_k;",
				Expected: []sql.Row{},
			},
			{
				Query:    "INSERT INTO s.u VALUES (2, 100);",
				Expected: []sql.Row{},
			},
			{
				Query:       "INSERT INTO public.u VALUES (2, 100);",
				ExpectedErr: "duplicate unique key",
			},
			{
				// DROP INDEX s.idx_v must drop s.idx_v, leaving public.idx_v intact.
				Query:    "DROP INDEX s.idx_v;",
				Expected: []sql.Row{},
			},
			{
				Query:       "DROP INDEX s.idx_v;",
				ExpectedErr: "unable to find index",
			},
			{
				Query:    "DROP INDEX IF EXISTS s.idx_v;",
				Expected: []sql.Row{},
			},
			{
				Query:    "DROP INDEX IF EXISTS nonexistent_schema.idx_v;",
				Expected: []sql.Row{},
			},
			{
				Query:    "DROP INDEX public.idx_v;",
				Expected: []sql.Row{},
			},
			{
				// Dropping s.same_idx must not corrupt s2.c_idx's FK referencing s2.p_idx(same_idx).
				Query:    "DROP INDEX s.same_idx;",
				Expected: []sql.Row{},
			},
			{
				Query:    "INSERT INTO s2.p_idx VALUES (2, 99);",
				Expected: []sql.Row{},
			},
			{
				Query:    "INSERT INTO s2.c_idx VALUES (2, 99);",
				Expected: []sql.Row{},
			},
			{
				Query:           "INSERT INTO s2.c_idx VALUES (3, 777);",
				ExpectedErr:     "Foreign key violation",
				ExpectedErrCode: "23503",
			},
		},
	},
	{
		Name: "TRUNCATE and unfiltered DELETE outside search_path with shadowing public FKs",
		SetUpScript: []string{
			"CREATE SCHEMA s;",
			"CREATE TABLE public.tp (id int PRIMARY KEY);",
			"CREATE TABLE public.tc (id int PRIMARY KEY, p_id int REFERENCES public.tp(id));",
			"INSERT INTO public.tp VALUES (1);",
			"INSERT INTO public.tc VALUES (1, 1);",
			"CREATE TABLE s.tp (id int PRIMARY KEY);",
			"INSERT INTO s.tp VALUES (1);",
			"CREATE TABLE s.rp (id int PRIMARY KEY);",
			"CREATE TABLE s.rc (id int PRIMARY KEY, p_id int REFERENCES s.rp(id));",
			"INSERT INTO s.rp VALUES (1);",
			"INSERT INTO s.rc VALUES (1, 1);",
		},
		Assertions: []ScriptTestAssertion{
			{
				// s.tp has no referencing FK even though public.tp does: TRUNCATE s.tp must succeed.
				Query:    "TRUNCATE TABLE s.tp;",
				Expected: []sql.Row{},
			},
			{
				Query:    "SELECT count(*) FROM s.tp;",
				Expected: []sql.Row{{0}},
			},
			{
				Query:    "SELECT count(*) FROM public.tp;",
				Expected: []sql.Row{{1}},
			},
			{
				// s.rp IS referenced by s.rc (outside search_path): TRUNCATE s.rp must be rejected.
				Query:       "TRUNCATE TABLE s.rp;",
				ExpectedErr: "cannot truncate table rp as it is referenced in foreign key",
			},
			{
				// Unfiltered DELETE FROM s.rp must also fail FK check (must not be rewritten to bypass FK).
				Query:           "DELETE FROM s.rp;",
				ExpectedErr:     "Foreign key violation",
				ExpectedErrCode: "23503",
			},
			{
				Query:    "SELECT count(*) FROM s.rp;",
				Expected: []sql.Row{{1}},
			},
		},
	},
	{
		Name: "DROP PRIMARY KEY outside search_path adjusts FKs in target schema",
		SetUpScript: []string{
			"CREATE SCHEMA s;",
			"CREATE TABLE public.pk_p (id int PRIMARY KEY);",
			"CREATE TABLE public.pk_c (id int PRIMARY KEY, p_id int REFERENCES public.pk_p(id));",
			"CREATE TABLE s.pk_p (id int PRIMARY KEY);",
			"CREATE TABLE s.pk_c (id int PRIMARY KEY, p_id int REFERENCES s.pk_p(id));",
			"INSERT INTO s.pk_p VALUES (1);",
			"INSERT INTO s.pk_c VALUES (1, 1);",
		},
		Assertions: []ScriptTestAssertion{
			{
				// Dropping PK on s.pk_p without a backup index must fail because s.pk_c references it.
				Query:       "ALTER TABLE s.pk_p DROP CONSTRAINT pk_p_pkey;",
				ExpectedErr: "needed in foreign key constraint",
			},
			{
				// Adding a unique index on s.pk_p allows dropping the PK by rebinding s.pk_c's FK to the backup index.
				Query:    "CREATE UNIQUE INDEX idx_pk_backup ON s.pk_p (id);",
				Expected: []sql.Row{},
			},
			{
				Query:    "ALTER TABLE s.pk_p DROP CONSTRAINT pk_p_pkey;",
				Expected: []sql.Row{},
			},
			{
				Query:    "INSERT INTO s.pk_p VALUES (2);",
				Expected: []sql.Row{},
			},
			{
				Query:    "INSERT INTO s.pk_c VALUES (2, 2);",
				Expected: []sql.Row{},
			},
			{
				Query:           "INSERT INTO s.pk_c VALUES (3, 999);",
				ExpectedErr:     "Foreign key violation",
				ExpectedErrCode: "23503",
			},
		},
	},
	{
		Name: "multi-schema delta commit validation with pre-existing conflicts",
		SetUpScript: []string{
			"CREATE SCHEMA s1;",
			"CREATE SCHEMA s2;",
			"CREATE TABLE s1.t (pk int PRIMARY KEY, v int);",
			"CREATE TABLE s2.t (pk int PRIMARY KEY, v int);",
			"SELECT dolt_commit('-Am', 'init');",
			"SELECT dolt_checkout('-b', 'other');",
			"INSERT INTO s1.t VALUES (1, 10);",
			"SELECT dolt_commit('-Am', 'other edit');",
			"SELECT dolt_checkout('main');",
			"INSERT INTO s1.t VALUES (1, 20);",
			"SELECT dolt_commit('-Am', 'main edit');",
			"SET dolt_allow_commit_conflicts = on;",
			"SELECT dolt_merge('other');",
			"SET dolt_allow_commit_conflicts = off;",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "INSERT INTO s2.t VALUES (1, 100);",
				Expected: []sql.Row{},
			},
			{
				Query:    "SELECT * FROM s2.t;",
				Expected: []sql.Row{{1, 100}},
			},
			{
				Query:       "SELECT dolt_commit('-Am', 'should fail on unforced conflict');",
				ExpectedErr: "the table(s) s1.t are in conflict",
			},
			{
				Query:            "SELECT dolt_commit('-Am', 'force commit', '--force');",
				SkipResultsCheck: true,
			},
			{
				Query:    "INSERT INTO s2.t VALUES (2, 200);",
				Expected: []sql.Row{},
			},
			{
				Query:            "SELECT dolt_commit('-Am', 'commit unrelated schema change');",
				SkipResultsCheck: true,
			},
			{
				Query:    "SELECT * FROM s2.t ORDER BY pk;",
				Expected: []sql.Row{{1, 100}, {2, 200}},
			},
		},
	},
	// More tests:
	// * alter table statements, when they work better
	// * AS OF (when supported)
	// * revision qualifiers
	// * more statement types
	// * INSERT INTO schema1 SELECT FROM schema2
	// * Subqueries accessing different schemas in the same SELECT
	// * Joins across schemas
	// * Table names matching schema names. For example, test1.test1, test1.test2, test2.test1, test2.test2
}

func TestSchemas(t *testing.T) {
	RunScripts(t, SchemaTests)
}
