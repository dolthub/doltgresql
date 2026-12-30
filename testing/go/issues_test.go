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
	"github.com/jackc/pgx/v5/pgproto3"

	"github.com/dolthub/doltgresql/core/id"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

func TestIssues(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "Issue #3753: pgx reports an error rather than zero columns for dolt_diff() with bind parameters",
			SetUpScript: []string{
				"CREATE TABLE t (id varchar(10) primary key);",
				"SELECT dolt_commit('-Am', 'base');",
				"INSERT INTO t VALUES ('a');",
				"SELECT dolt_commit('-Am', 'change');",
			},
			Assertions: []ScriptTestAssertion{
				{
					// pgx takes the result columns from the statement description, which is not known until Bind
					Query:       "select to_id, diff_type from dolt_diff($1, $2, $3);",
					BindVars:    []any{"HEAD~1", "HEAD", "t"},
					ExpectedErr: "are not known until Bind",
				},
				{
					Query:    "select to_id, diff_type from dolt_diff('HEAD~1', 'HEAD', 't');",
					Expected: []sql.Row{{"a", "added"}},
				},
			},
		},
		{
			Name: "Issue #3895: over-long branch and tag names are refused",
			Assertions: []ScriptTestAssertion{
				{
					Query:    "select dolt_branch(repeat('a', 1024));",
					Expected: []sql.Row{{int64(0)}},
				},
				{
					Query:       "select dolt_branch(repeat('b', 1025));",
					ExpectedErr: "is an invalid branch name",
				},
				{
					Query:       "select dolt_branch(repeat('c', 32768));",
					ExpectedErr: "is an invalid branch name",
				},
				{
					Query:    "select length(name) from dolt.branches order by 1;",
					Expected: []sql.Row{{int32(4)}, {int32(1024)}},
				},
				{
					Query:    "select count(*) from dolt_branch_control where length(branch) > 1024;",
					Expected: []sql.Row{{int64(0)}},
				},
				{
					Query:    "select dolt_tag(repeat('t', 1024), 'HEAD');",
					Expected: []sql.Row{{int64(0)}},
				},
				{
					Query:       "select dolt_tag(repeat('u', 1025), 'HEAD');",
					ExpectedErr: "not a valid user tag name",
				},
				{
					Query:       "select dolt_tag(repeat('n', 65536), 'HEAD');",
					ExpectedErr: "not a valid user tag name",
				},
				{
					Query:       "select dolt_tag(repeat('n', 65537), 'HEAD');",
					ExpectedErr: "not a valid user tag name",
				},
				{
					Query:    "select length(tag_name) from dolt.tags order by 1;",
					Expected: []sql.Row{{int32(1024)}},
				},
			},
		},
		{
			Name: "Issue #25: double-quoted args to dolt functions treated as identifiers",
			SetUpScript: []string{
				"create table tbl (pk int);",
				"insert into tbl values (1);",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       `select dolt_add(".");`,
					ExpectedErr: "could not be found in any table in scope",
				},
				{
					Query:    `select dolt_add('.');`,
					Expected: []sql.Row{{int64(0)}},
				},
				{
					Query:       `select dolt_commit("-m", "look ma");`,
					ExpectedErr: "could not be found in any table in scope",
				},
				{
					Query:    `select length(dolt_commit('-m', 'look ma')::text);`,
					Expected: []sql.Row{{32}},
				},
				{
					Query:       `select dolt_branch("br1");`,
					ExpectedErr: "could not be found in any table in scope",
				},
				{
					Query:    `select dolt_branch('br1');`,
					Expected: []sql.Row{{int64(0)}},
				},
			},
		},
		{
			Name: "Issue #2030: Drizzle relational query fails with BigInt error",
			SetUpScript: []string{
				`CREATE TABLE sub_entities (
  project_id VARCHAR(256) NOT NULL,
  entity_id  VARCHAR(256) NOT NULL,
  id         VARCHAR(256) NOT NULL,
  name       VARCHAR(256) NOT NULL,
  PRIMARY KEY (project_id, entity_id, id)
);
`,
				`
CREATE TABLE entities (
  project_id              VARCHAR(256) NOT NULL,
  id                      VARCHAR(256) NOT NULL,
  name                    VARCHAR(256) NOT NULL,
  default_sub_entity_id   VARCHAR(256),
  PRIMARY KEY (project_id, id)
);
`,
				`
CREATE TABLE conversations (
  id                 VARCHAR(256) NOT NULL,
  tenant_id          VARCHAR(256) NOT NULL,
  project_id         VARCHAR(256) NOT NULL,
  active_sub_agent_id VARCHAR(256) NOT NULL,
  PRIMARY KEY (tenant_id, project_id, id)
);
`,
				`INSERT INTO sub_entities (project_id, entity_id, id, name) VALUES
  ('projectA', 'entityA', 'subA1', 'Sub-Entity A1'),
  ('projectA', 'entityB', 'subB1', 'Sub-Entity B1');
`,
				`INSERT INTO entities (project_id, id, name, default_sub_entity_id) VALUES
  ('projectA', 'entityA', 'Entity A', 'subA1'),
  ('projectA', 'entityB', 'Entity B', 'subB1');
`,
				`INSERT INTO conversations (tenant_id, project_id, id, active_sub_agent_id) VALUES
  ('tenant1', 'projectA', 'conv1', 'subA1'),
  ('tenant1', 'projectA', 'conv2', 'subB1');
`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `select
  "entities"."project_id",
  "entities"."id",
  "entities"."name",
  "entities"."default_sub_entity_id",
  "entities_defaultSubEntity"."data" as "defaultSubEntity"
from "entities" "entities"
left join lateral (
  select json_build_array(
           "entities_defaultSubEntity"."project_id",
           "entities_defaultSubEntity"."entity_id",
           "entities_defaultSubEntity"."id",
           "entities_defaultSubEntity"."name"
         ) as "data"
  from (
    select * from "sub_entities" "entities_defaultSubEntity"
    where "entities_defaultSubEntity"."id" = "entities"."default_sub_entity_id"
    limit $1
  ) "entities_defaultSubEntity"
) "entities_defaultSubEntity" on true
where ("entities"."project_id" = $2 and "entities"."id" = $3)
limit $4`,
					BindVars: []any{
						int64(1),
						"projectA",
						"entityA",
						int64(1),
					},
					Expected: []sql.Row{
						{
							"projectA",
							"entityA",
							"Entity A",
							"subA1",
							`["projectA", "entityA", "subA1", "Sub-Entity A1"]`,
						},
					},
				},
				{
					Query: `select
  "entities"."project_id",
  "entities"."id",
  "entities"."name",
  "entities"."default_sub_entity_id",
  "entities_defaultSubEntity"."data" as "defaultSubEntity"
from "entities" "entities"
left join lateral (
  select json_build_array(
           "entities_defaultSubEntity"."project_id",
           "entities_defaultSubEntity"."entity_id",
           "entities_defaultSubEntity"."id",
           "entities_defaultSubEntity"."name"
         ) as "data"
  from (
    select * from "sub_entities" "entities_defaultSubEntity"
    where "entities_defaultSubEntity"."id" = "entities"."default_sub_entity_id"
    limit 1
  ) "entities_defaultSubEntity"
) "entities_defaultSubEntity" on true
where ("entities"."project_id" = 'projectA' and "entities"."id" = 'entityA')
limit 1`,
					Expected: []sql.Row{
						{
							"projectA",
							"entityA",
							"Entity A",
							"subA1",
							`["projectA", "entityA", "subA1", "Sub-Entity A1"]`,
						},
					},
				},
			},
		},
		{
			Name: "Issue #2049: bad control character in JSON string literal",
			SetUpScript: []string{
				`CREATE TABLE jsonb_test (id VARCHAR(256) NOT NULL PRIMARY KEY, "jsonbColumn" JSONB);`,
				`INSERT INTO jsonb_test VALUES ('test', '{"test": "value\n"}');`,
				`INSERT INTO jsonb_test VALUES ('test2', '{"test": "value\t"}');`,
				`INSERT INTO jsonb_test VALUES ('test3', '{"test": "value\r"}');`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: "SELECT * FROM jsonb_test;",
					// The pgx library incorrectly reinterprets our JSON value by replacing the individual newline
					// characters (ASCII 92,110) with the actual newline character (ASCII 10), which is incorrect for us.
					// Therefore, we have to use the raw returned values. To make it more clear, we aren't using a raw
					// string literal and instead escaping the characters in the byte slice. We also test other escape
					// characters that are replaced.
					ExpectedRaw: [][][]byte{
						{[]byte("test"), []byte("{\"test\": \"value\\n\"}")},
						{[]byte("test2"), []byte("{\"test\": \"value\\t\"}")},
						{[]byte("test3"), []byte("{\"test\": \"value\\r\"}")},
					},
				},
			},
		},
		{
			Name: "Issue #2197 Part 1: bugs with table composite types",
			SetUpScript: []string{
				`CREATE TABLE t1 (a INT, b VARCHAR(3));`,
				`CREATE TABLE t2(id SERIAL, t1 t1);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `INSERT INTO t2(t1) VALUES (ROW(1, 'abc'));`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT * FROM t2;`,
					Expected: []sql.Row{{1, "(1,abc)"}},
				},
				{
					Query:       `INSERT INTO t2(t1) VALUES (ROW('a', 'def'));`,
					ExpectedErr: "invalid input syntax for type",
				},
				{
					Query:       `INSERT INTO t2(t1) VALUES (ROW(true, 'def'));`,
					ExpectedErr: "Cannot cast type",
				},
				{
					Query:       `INSERT INTO t2(t1) VALUES (ROW(2, 'def', 'ghi'));`,
					ExpectedErr: "cannot cast type",
				},
				{
					Query:       `INSERT INTO t2(t1) VALUES (ROW(2));`,
					ExpectedErr: "cannot cast type",
				},
			},
		},
		{
			Name: "Issue #2197 Part 2: bugs with table composite types",
			SetUpScript: []string{
				`CREATE TABLE t1a (a INT4, b VARCHAR(3));`,
				`CREATE TABLE t1b (a INT4 NOT NULL, b VARCHAR(3) NOT NULL);`,
				`CREATE TABLE t2 (id SERIAL, t1a t1a, t1b t1b);`,
				`INSERT INTO t2 (t1a) VALUES (ROW(1, 'abc'));`,
				`INSERT INTO t2 (t1b) VALUES (ROW(1, 'abc'));`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT * FROM t2;`,
					Expected: []sql.Row{
						{1, "(1,abc)", nil},
						{2, nil, "(1,abc)"},
					},
				},
				{
					Query:    `ALTER TABLE t1a ADD COLUMN c VARCHAR(10);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `ALTER TABLE t1b ADD COLUMN c VARCHAR(10) NOT NULL;`,
					Expected: []sql.Row{},
				},
				{
					Query: `SELECT * FROM t2 ORDER BY id;`,
					Expected: []sql.Row{
						{1, "(1,abc,)", nil},
						{2, nil, "(1,abc,)"},
					},
				},
				{
					Query:    `ALTER TABLE t1a DROP COLUMN b;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `ALTER TABLE t1b DROP COLUMN b;`,
					Expected: []sql.Row{},
				},
				{
					Query: `SELECT * FROM t2 ORDER BY id;`,
					Expected: []sql.Row{
						{1, "(1,)", nil},
						{2, nil, "(1,)"},
					},
				},
				{
					Query:    `INSERT INTO t1a VALUES (2, 'def');`,
					Expected: []sql.Row{},
				},
				{
					Query:    `INSERT INTO t1b VALUES (3, 'xyzzy');`,
					Expected: []sql.Row{},
				},
				{
					Query:    `INSERT INTO t2 (t1a) SELECT ROW(a,c)::t1a FROM t1a;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `INSERT INTO t2 (t1b) SELECT ROW(a,c)::t1b FROM t1b;`,
					Expected: []sql.Row{},
				},
				{
					Query: `SELECT * FROM t2 ORDER BY id;`,
					Expected: []sql.Row{
						{1, "(1,)", nil},
						{2, nil, "(1,)"},
						{3, "(2,def)", nil},
						{4, nil, "(3,xyzzy)"},
					},
				},
				{
					Query: `SELECT ((t1a).@1), ((t1b).@2) FROM t2 ORDER BY id;`,
					Expected: []sql.Row{
						{1, nil},
						{nil, nil},
						{2, nil},
						{nil, "xyzzy"},
					},
				},
				{
					Query:    `UPDATE t2 SET t1a=ROW((t1a).a+100, (t1a).c)::t1a WHERE length(t1a::text) > 0;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `UPDATE t2 SET t1b=ROW((t1b).@1+100, (t1b).@2)::t1b WHERE length(t1b::text) > 0;`,
					Expected: []sql.Row{},
				},
				{
					Query: `SELECT * FROM t2 ORDER BY id;`,
					Expected: []sql.Row{
						{1, "(101,)", nil},
						{2, nil, "(101,)"},
						{3, "(102,def)", nil},
						{4, nil, "(103,xyzzy)"},
					},
				},
				{
					Query:       `SELECT (id).a FROM t2;`,
					ExpectedErr: "column notation .a applied to type",
				},
				{
					Query:       `SELECT (t1a).g FROM t2;`,
					ExpectedErr: `column "g" not found in data type`,
				},
				{
					Query:       `SELECT (t1a).@0 FROM t2;`,
					ExpectedErr: "out of bounds",
				},
				{
					Query:       `SELECT (t1a).@3 FROM t2;`,
					ExpectedErr: "out of bounds",
				},
				{
					Query:       `ALTER TABLE t1a ADD COLUMN d VARCHAR(10) DEFAULT 'abc';`,
					ExpectedErr: `cannot alter table "t1a" because column "t2.t1a" uses its row type`,
				},
				{
					Query:    `ALTER TABLE t1a ADD COLUMN d VARCHAR(10);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `ALTER TABLE t1a DROP COLUMN c;`,
					Expected: []sql.Row{},
				},
				{
					Query: `SELECT * FROM t2 ORDER BY id;`,
					Expected: []sql.Row{
						{1, "(101,)", nil},
						{2, nil, "(101,)"},
						{3, "(102,)", nil},
						{4, nil, "(103,xyzzy)"},
					},
				},
			},
		},
		{
			Name: "Issue #2299: nil pointer panic using DEFAULT on ENUM column",
			SetUpScript: []string{
				"CREATE TYPE team_role AS ENUM ('admin', 'editor', 'member');",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `CREATE TABLE users (id UUID PRIMARY KEY DEFAULT gen_random_uuid(), role team_role NOT NULL DEFAULT 'member');`,
					Expected: []sql.Row{},
				},
				{
					Query:    `INSERT INTO users (role) VALUES (DEFAULT);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT role FROM users;`,
					Expected: []sql.Row{{"member"}},
				},
			},
		},
		{
			Name: "Issue #2307: SELECT EXISTS returns INT2 instead of BOOL",
			SetUpScript: []string{
				"CREATE TABLE test (pk INT4);",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:            `SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_tables WHERE tablename = 'test');`,
					ExpectedColTypes: []id.Type{pgtypes.Bool.ID},
					Expected:         []sql.Row{{"t"}},
				},
				{
					Query:            `SELECT NOT EXISTS(SELECT 1 FROM pg_catalog.pg_tables WHERE tablename = 'test');`,
					ExpectedColTypes: []id.Type{pgtypes.Bool.ID},
					Expected:         []sql.Row{{"f"}},
				},
			},
		},
		{
			Name: "Issue #2548: timezone parser rejects valid time zone offset formats",
			SetUpScript: []string{
				"CREATE TABLE test (pk INT4 PRIMARY KEY, v1 TIMESTAMP WITH TIME ZONE);",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SET TimeZone = 'UTC-01:00';`,
					Expected: []sql.Row{},
				},
				{
					Query:    `INSERT INTO test VALUES (1, '2026-04-15 10:11:12');`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SET TimeZone = 'UTC-03:00';`,
					Expected: []sql.Row{},
				},
				{
					Query:    `INSERT INTO test VALUES (2, '2026-04-15 10:11:12');`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT (SELECT v1 FROM test WHERE pk = 2) - (SELECT v1 FROM test WHERE pk = 1);`,
					Expected: []sql.Row{{"-02:00:00"}},
				},
			},
		},
		{
			Name: "Issue #2604: dolt_merge syntax error with unique index and DEFAULT",
			SetUpScript: []string{
				"CREATE TABLE t (id INT PRIMARY KEY, a TEXT, b TEXT DEFAULT 'x');",
				"CREATE UNIQUE INDEX idx_t_a ON t(a);",
				"SELECT dolt_add('-A');",
				"SELECT dolt_commit('-m', 'schema');",
				"SELECT dolt_branch('f', 'main');",
				"SELECT dolt_checkout('f');",
				"INSERT INTO t (id, a) VALUES (1, 'feat');",
				"SELECT dolt_add('-A');",
				"SELECT dolt_commit('-m', 'feat');",
				"SELECT dolt_checkout('main');",
				"INSERT INTO t (id, a) VALUES (2, 'main');",
				"SELECT dolt_add('-A');",
				"SELECT dolt_commit('-m', 'main');",
				"SELECT dolt_checkout('f');",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "SELECT length(dolt_merge('main')::text) = 57;",
					Expected: []sql.Row{{"t"}},
				},
			},
		},
		{
			Name: "Issue #3116: dolt.branches.dirty does not have boolean output",
			SetUpScript: []string{
				"CREATE TABLE t3116 (id INT PRIMARY KEY);",
			},
			Assertions: []ScriptTestAssertion{
				{
					// The bare projection was already handled before this issue was filed; the shapes below,
					// with a filter or sort between the projection and the system table, were not.
					Query:            `SELECT dirty FROM dolt.branches;`,
					ExpectedColTypes: []id.Type{pgtypes.Bool.ID},
					Expected:         []sql.Row{{"t"}},
				},
				{
					Query:            `SELECT dirty FROM dolt.branches WHERE name = 'main';`,
					ExpectedColTypes: []id.Type{pgtypes.Bool.ID},
					Expected:         []sql.Row{{"t"}},
				},
				{
					Query:            `SELECT dirty FROM dolt.branches ORDER BY name;`,
					ExpectedColTypes: []id.Type{pgtypes.Bool.ID},
					Expected:         []sql.Row{{"t"}},
				},
				{
					Query:            `SELECT dirty FROM dolt.branches WHERE dirty = true;`,
					ExpectedColTypes: []id.Type{pgtypes.Bool.ID},
					Expected:         []sql.Row{{"t"}},
				},
				{
					Query:            `SELECT b.dirty FROM dolt.branches b ORDER BY b.name;`,
					ExpectedColTypes: []id.Type{pgtypes.Bool.ID},
					Expected:         []sql.Row{{"t"}},
				},
				{
					// Other dolt system tables expose boolean columns with the same problem
					Query:            `SELECT staged FROM dolt.status ORDER BY table_name;`,
					ExpectedColTypes: []id.Type{pgtypes.Bool.ID},
					Expected:         []sql.Row{{"f"}},
				},
				{
					Query:            `SELECT data_change, schema_change FROM dolt.diff ORDER BY table_name;`,
					ExpectedColTypes: []id.Type{pgtypes.Bool.ID, pgtypes.Bool.ID},
					Expected:         []sql.Row{{"f", "t"}},
				},
				{
					Query:            `SELECT dolt_commit('-Am', 'commit for issue 3116');`,
					SkipResultsCheck: true,
				},
				{
					Query:            `SELECT dirty FROM dolt.branches WHERE name = 'main';`,
					ExpectedColTypes: []id.Type{pgtypes.Bool.ID},
					Expected:         []sql.Row{{"f"}},
				},
			},
		},
		{
			Name: "Issue #3138: WITH ORDINALITY in correlated subquery internal error",
			SetUpScript: []string{
				"CREATE TABLE bug16_parent (id integer PRIMARY KEY);",
				"CREATE TABLE bug16_child  (id integer PRIMARY KEY, parent_id integer REFERENCES bug16_parent(id));",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT c.conname,
       array(SELECT colid FROM unnest(c.conkey) WITH ORDINALITY cols(colid, arridx) ORDER BY cols.arridx)
FROM pg_constraint c JOIN pg_class cl ON c.conrelid = cl.oid WHERE cl.relname = 'bug16_child' ORDER BY c.conname;`,
					Expected: []sql.Row{
						{"bug16_child_parent_id_fkey", "{2}"},
						{"bug16_child_pkey", "{1}"},
					},
				},
				{
					// non-correlated WITH ORDINALITY should still number rows correctly
					Query:    `SELECT colid, arridx FROM unnest(ARRAY[1,2]) WITH ORDINALITY cols(colid, arridx);`,
					Expected: []sql.Row{{1, 1}, {2, 2}},
				},
			},
		},
		{
			Name: "Issue #3097: bind parameters described as unknown OID, breaking pgx",
			SetUpScript: []string{
				"CREATE TABLE g_bool (id INT4 PRIMARY KEY, flag BOOLEAN);",
				"INSERT INTO g_bool VALUES (1, true), (2, false), (3, NULL);",
				"CREATE TABLE g_arr (id INT4 PRIMARY KEY, v INT4, vals INT4[]);",
				"INSERT INTO g_arr VALUES (1, 1, ARRAY[1,2,3]), (2, 2, ARRAY[4,5,6]);",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT count(*) FROM g_bool WHERE flag IS DISTINCT FROM $1;`,
					BindVars: []any{true},
					Expected: []sql.Row{{int64(2)}},
				},
				{
					Query:    `SELECT count(*) FROM g_bool WHERE flag IS NOT DISTINCT FROM $1;`,
					BindVars: []any{true},
					Expected: []sql.Row{{int64(1)}},
				},
				{
					Query:    `SELECT count(*) FROM g_arr WHERE $1 = ANY(vals);`,
					BindVars: []any{int32(2)},
					Expected: []sql.Row{{int64(1)}},
				},
				{
					// Uncorrelated subquery: the comparison doesn't depend on the outer row, so it's all-or-nothing.
					Query:    `SELECT count(*) FROM g_arr WHERE $1 = ANY(SELECT v FROM g_arr);`,
					BindVars: []any{int32(2)},
					Expected: []sql.Row{{int64(2)}},
				},
				{
					Query:    `SELECT count(*) FROM g_arr WHERE vals[$1] = 2;`,
					BindVars: []any{int32(2)},
					Expected: []sql.Row{{int64(1)}},
				},
				{
					Query:    `SELECT count(*) FROM g_arr WHERE coalesce($1, v) = 1;`,
					BindVars: []any{nil},
					Expected: []sql.Row{{int64(1)}},
				},
				{
					Query:    `SELECT count(*) FROM g_arr WHERE greatest($1, v) = 2;`,
					BindVars: []any{int32(0)},
					Expected: []sql.Row{{int64(1)}},
				},
				{
					Query:    `SELECT count(*) FROM g_arr WHERE least($1, v) = 1;`,
					BindVars: []any{int32(5)},
					Expected: []sql.Row{{int64(1)}},
				},
			},
		},
		{
			Name: "Issue #3111 (set-returning functions and max1Row spooling)",
			SetUpScript: []string{
				"CREATE TABLE bug14 (a integer, b integer);",
				"CREATE INDEX bug14_ab ON bug14 (a, b);",
				"CREATE TABLE arrtbl (pk integer PRIMARY KEY, arr integer[]);",
				"CREATE UNIQUE INDEX arrtbl_pk ON arrtbl (pk);",
				"INSERT INTO arrtbl VALUES (1, '{10,20,30}'), (2, '{40}');",
			},
			Assertions: []ScriptTestAssertion{
				{
					// Set-returning functions can multiply output rows, so a point lookup that produces a
					// single source row must not use the max1Row spooling shortcut.
					Query:    "SELECT unnest(indkey) FROM pg_index WHERE indexrelid = 'bug14_ab'::regclass;",
					Expected: []sql.Row{{1}, {2}},
				},
				{
					Query:    "SELECT unnest(arr) FROM arrtbl WHERE pk = 1;",
					Expected: []sql.Row{{10}, {20}, {30}},
				},
				{
					Query:    "SELECT generate_series(1, 3) FROM arrtbl WHERE pk = 2;",
					Expected: []sql.Row{{1}, {2}, {3}},
				},
			},
		},
		{
			Name: "Issue #3083: partial index on a non-empty table",
			SetUpScript: []string{
				"CREATE TABLE p (id int PRIMARY KEY, flag boolean NOT NULL DEFAULT false);",
				"INSERT INTO p (id) VALUES (1);",
				"CREATE TABLE t (id int PRIMARY KEY, k int NOT NULL, flag boolean NOT NULL DEFAULT false);",
				"INSERT INTO t (id, k, flag) VALUES (1, 10, false), (2, 20, true), (3, 30, false);",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "CREATE INDEX p_flagged ON p (id) WHERE flag;",
					Expected: []sql.Row{},
				},
				{
					Query:    "SELECT id FROM p WHERE flag AND id > 0 ORDER BY id;",
					Expected: []sql.Row{},
				},
				{
					Query:    "INSERT INTO p (id, flag) VALUES (2, true);",
					Expected: []sql.Row{},
				},
				{
					Query:    "SELECT id FROM p WHERE flag AND id > 0 ORDER BY id;",
					Expected: []sql.Row{{2}},
				},
				{
					Query:    "CREATE INDEX t_partial ON t (k) WHERE flag;",
					Expected: []sql.Row{},
				},
				{
					Query:    "CREATE UNIQUE INDEX t_partial_uniq ON t (k) WHERE flag;",
					Expected: []sql.Row{},
				},
			},
		},
		{
			Name: "Issue #3333: CHECK constraint calling a function",
			SetUpScript: []string{
				"CREATE TABLE t3333_issue (z TEXT CHECK (regexp_like(z::text, '^[0-9]+$')));",
				"CREATE TABLE t3333 (z TEXT PRIMARY KEY CHECK (z ~ '^[0-9]+$'), y TEXT CONSTRAINT y_chk CHECK (regexp_like(y, '^[a-z]+$')));",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "INSERT INTO t3333_issue VALUES ('12345');",
					Expected: []sql.Row{},
				},
				{
					Query:       "INSERT INTO t3333_issue VALUES ('abc');",
					ExpectedErr: "violated",
				},
				{
					Query:    "SELECT z FROM t3333_issue;",
					Expected: []sql.Row{{"12345"}},
				},
				{
					Query:    "INSERT INTO t3333 VALUES ('123', 'abc');",
					Expected: []sql.Row{},
				},
				{
					Query:       "INSERT INTO t3333 VALUES ('12a', 'abc');",
					ExpectedErr: "violated",
				},
				{
					Query:       "INSERT INTO t3333 VALUES ('124', 'ABC');",
					ExpectedErr: `Check constraint "y_chk" violated`,
				},
				{
					Query:    "SELECT check_clause FROM information_schema.check_constraints WHERE constraint_name = 'y_chk';",
					Expected: []sql.Row{{`regexp_like("y",'^[a-z]+$')`}},
				},
				{
					Query:    "SELECT * FROM t3333;",
					Expected: []sql.Row{{"123", "abc"}},
				},
			},
		},
		{
			Name: "Issue #3366 (multi-array unnest)",
			SetUpScript: []string{
				`CREATE TABLE bulk_example (id integer PRIMARY KEY, label text);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT * FROM unnest(ARRAY[1, 2]::integer[], ARRAY[3, 4]::integer[]);`,
					Expected: []sql.Row{{1, 3}, {2, 4}},
				},
				{
					Query:    `INSERT INTO bulk_example (id, label) SELECT * FROM unnest(ARRAY[1, 2]::integer[], ARRAY['a', 'b']::text[]);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT * FROM bulk_example ORDER BY id;`,
					Expected: []sql.Row{{1, "a"}, {2, "b"}},
				},
				{
					Query:    `INSERT INTO bulk_example (id, label) SELECT * FROM unnest(ARRAY[1, 3]::integer[], ARRAY['c', 'd']::text[]) ON CONFLICT (id) DO UPDATE SET label = EXCLUDED.label RETURNING *;`,
					Expected: []sql.Row{{1, "c"}, {3, "d"}},
				},
				{
					Query:    `SELECT * FROM bulk_example ORDER BY id;`,
					Expected: []sql.Row{{1, "c"}, {2, "b"}, {3, "d"}},
				},
			},
		},
		{
			Name: "Issue #3723: INSERT ... SELECT over two aliases of one table",
			SetUpScript: []string{
				"CREATE TABLE public.c (id uuid DEFAULT gen_random_uuid() PRIMARY KEY, name text NOT NULL, project text NOT NULL);",
				"CREATE TABLE public.e (source_id uuid NOT NULL, target_id uuid NOT NULL);",
				"INSERT INTO public.c (name, project) VALUES ('a', 'p1'), ('b', 'p1');",
				"CREATE TABLE public.ci (id int PRIMARY KEY, name text NOT NULL);",
				"CREATE TABLE public.di (id int PRIMARY KEY, name text NOT NULL);",
				"CREATE TABLE public.ei (source_id int NOT NULL, target_id int NOT NULL);",
				"INSERT INTO public.ci VALUES (1, 'a'), (2, 'b');",
				"INSERT INTO public.di VALUES (3, 'a'), (4, 'b');",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "SELECT s.name AS s, t.name AS t FROM public.c s, public.c t WHERE s.name = 'a' AND t.name = 'b';",
					Expected: []sql.Row{{"a", "b"}},
				},
				{
					Query:    "INSERT INTO public.e (source_id, target_id) SELECT s.id, t.id FROM public.c s, public.c t WHERE s.name = 'a' AND t.name = 'b';",
					Expected: []sql.Row{},
				},
				{
					Query:    "SELECT s.name AS s, t.name AS t FROM public.e x LEFT JOIN public.c s ON s.id = x.source_id LEFT JOIN public.c t ON t.id = x.target_id;",
					Expected: []sql.Row{{"a", "b"}},
				},
				{
					Query:    "INSERT INTO public.e (source_id, target_id) SELECT s.id, t.id FROM public.c s JOIN public.c t ON s.project = t.project WHERE s.name = 'b' AND t.name = 'a';",
					Expected: []sql.Row{},
				},
				{
					Query:    "INSERT INTO public.e (source_id, target_id) VALUES ((SELECT id FROM public.c WHERE name = 'a'), (SELECT id FROM public.c WHERE name = 'b'));",
					Expected: []sql.Row{},
				},
				{
					Query:    "SELECT s.name AS s, t.name AS t FROM public.e x LEFT JOIN public.c s ON s.id = x.source_id LEFT JOIN public.c t ON t.id = x.target_id ORDER BY 1, 2;",
					Expected: []sql.Row{{"a", "b"}, {"a", "b"}, {"b", "a"}},
				},
				{
					Query:    "INSERT INTO public.ei (source_id, target_id) SELECT s.id, t.id FROM public.ci s, public.ci t WHERE s.name = 'a' AND t.name = 'b';",
					Expected: []sql.Row{},
				},
				{
					Query:    "SELECT source_id, target_id FROM public.ei;",
					Expected: []sql.Row{{1, 2}},
				},
				{
					Query:    "INSERT INTO public.ei (source_id, target_id) SELECT s.id, t.id FROM public.ci s JOIN public.ci t ON s.id <> t.id WHERE s.name = 'b';",
					Expected: []sql.Row{},
				},
				{
					Query:    "INSERT INTO public.ei (source_id, target_id) VALUES ((SELECT id FROM public.ci WHERE name = 'a'), (SELECT id FROM public.ci WHERE name = 'b'));",
					Expected: []sql.Row{},
				},
				{
					Query:    "INSERT INTO public.ei (source_id, target_id) SELECT s.id, t.id FROM public.ci s, public.di t WHERE s.name = 'a' AND t.name = 'b';",
					Expected: []sql.Row{},
				},
				{
					Query:    "INSERT INTO public.ei (source_id, target_id) SELECT s.id, t.id FROM public.di s JOIN public.ci t ON s.name <> t.name WHERE s.name = 'a';",
					Expected: []sql.Row{},
				},
				{
					Query:    "INSERT INTO public.ei (source_id, target_id) SELECT ci.id, di.id FROM public.ci, public.di WHERE ci.name = 'b' AND di.name = 'a';",
					Expected: []sql.Row{},
				},
				{
					Query:    "SELECT source_id, target_id FROM public.ei ORDER BY 1, 2;",
					Expected: []sql.Row{{1, 2}, {1, 2}, {1, 4}, {2, 1}, {2, 3}, {3, 2}},
				},
			},
		},
		{
			Name: "Issue #3939: NOT EXISTS with two correlated predicates planned as a left outer merge join",
			SetUpScript: []string{
				"CREATE TABLE gl_recipe_r (id uuid PRIMARY KEY, grp uuid NOT NULL);",
				"CREATE INDEX gl_recipe_r_grp ON gl_recipe_r (grp);",
				"CREATE TABLE gl_recipe_l (id uuid PRIMARY KEY, k uuid, m uuid NOT NULL, st varchar(10) NOT NULL);",
				"CREATE INDEX gl_recipe_l_k ON gl_recipe_l (k);",
				"CREATE INDEX gl_recipe_l_m ON gl_recipe_l (m);",
				"ALTER TABLE gl_recipe_l ADD CONSTRAINT gl_recipe_l_k_fk FOREIGN KEY (k) REFERENCES gl_recipe_r (id);",
				`INSERT INTO gl_recipe_r VALUES
 ('00000000-0000-0007-0000-00000000000a', '00000000-0000-0007-0000-000000000001'),
 ('00000000-0000-0007-0000-000000000014', '00000000-0000-0007-0000-000000000001'),
 ('00000000-0000-0007-0000-00000000001e', '00000000-0000-0007-0000-000000000002');`,
				`INSERT INTO gl_recipe_l VALUES
 ('00000000-0000-0007-0000-0000000000a1', '00000000-0000-0007-0000-00000000000a', '00000000-0000-0007-0000-000000000002', 'active'),
 ('00000000-0000-0007-0000-0000000000a2', '00000000-0000-0007-0000-00000000000a', '00000000-0000-0007-0000-000000000001', 'active'),
 ('00000000-0000-0007-0000-0000000000b1', '00000000-0000-0007-0000-000000000014', '00000000-0000-0007-0000-000000000001', 'active'),
 ('00000000-0000-0007-0000-0000000000b2', '00000000-0000-0007-0000-00000000001e', '00000000-0000-0007-0000-000000000002', 'active'),
 ('00000000-0000-0007-0000-0000000000b3', '00000000-0000-0007-0000-00000000001e', '00000000-0000-0007-0000-000000000002', 'removed'),
 ('00000000-0000-0007-0000-0000000000b4', NULL,                                   '00000000-0000-0007-0000-000000000002', 'active'),
 ('00000000-0000-0007-0000-0000000000b5', '00000000-0000-0007-0000-000000000014', '00000000-0000-0007-0000-000000000009', 'active'),
 ('00000000-0000-0007-0000-0000000000b6', '00000000-0000-0007-0000-00000000001e', '00000000-0000-0007-0000-000000000009', 'active');`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT f.id FROM gl_recipe_l f
 WHERE f.st = 'active' AND f.k IS NOT NULL
   AND NOT EXISTS (SELECT 1 FROM gl_recipe_r s WHERE s.id = f.k AND s.grp = f.m)
 ORDER BY f.id;`,
					Expected: []sql.Row{
						{"00000000-0000-0007-0000-0000000000a1"},
						{"00000000-0000-0007-0000-0000000000b5"},
						{"00000000-0000-0007-0000-0000000000b6"},
					},
				},
				{
					Query: `SELECT f.id FROM gl_recipe_l f
 WHERE f.st = 'active' AND f.k IS NOT NULL
   AND EXISTS (SELECT 1 FROM gl_recipe_r s WHERE s.id = f.k AND s.grp = f.m)
 ORDER BY f.id;`,
					Expected: []sql.Row{
						{"00000000-0000-0007-0000-0000000000a2"},
						{"00000000-0000-0007-0000-0000000000b1"},
						{"00000000-0000-0007-0000-0000000000b2"},
					},
				},
			},
		},
		{
			Name: "Issue #4274",
			SetUpScript: []string{
				"CREATE TABLE t0 (f1 BOOLEAN);",
				"INSERT INTO t0 VALUES (FALSE);",
				"CREATE TABLE t1 (i INT);",
				"INSERT INTO t1 VALUES (1), (2), (3);",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "SELECT FALSE = ANY (SELECT (TRUE AND FALSE));",
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    "SELECT f1 FROM t0 WHERE f1 = ANY (SELECT (f1 AND TRUE) FROM t0);",
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    "SELECT FALSE < ANY (SELECT (TRUE OR FALSE));",
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    "SELECT FALSE = ALL (SELECT (f1 OR FALSE) FROM t0);",
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    "SELECT FALSE = ANY (SELECT NOT f1 FROM t0);",
					Expected: []sql.Row{{"f"}},
				},
				{
					Query:    "SELECT 1 = ANY (SELECT COUNT(*) FROM t0);",
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    "SELECT 1 = ALL (SELECT COUNT(*) FROM t1 GROUP BY i);",
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    "SELECT i FROM t1 WHERE 2 = ANY (SELECT COUNT(*) FROM t1 b WHERE b.i <= t1.i);",
					Expected: []sql.Row{{2}},
				},
				{
					Query:    "SELECT '2020-01-01'::date = ANY (SELECT COALESCE(NULL, '2020-01-01'::date));",
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:       "SELECT 1 = ANY (SELECT f1 AND TRUE FROM t0);",
					ExpectedErr: "operator does not exist: integer = boolean",
				},
				{
					Query:    "SELECT GREATEST(COUNT(*), 0), LEAST(COUNT(*), 0), ARRAY[COUNT(*), 0] FROM t0;",
					Expected: []sql.Row{{1, 0, "{1,0}"}},
				},
				{
					Query:    "SELECT i, GREATEST(COUNT(*), 0), ARRAY[COUNT(*), MAX(i)] FROM t1 GROUP BY i ORDER BY i;",
					Expected: []sql.Row{{1, 1, "{1,1}"}, {2, 1, "{1,2}"}, {3, 1, "{1,3}"}},
				},
				{
					Query:    "SELECT GREATEST(COALESCE(i, 1), 2) FROM t1 ORDER BY i;",
					Expected: []sql.Row{{2}, {2}, {3}},
				},
			},
		},
	})
}

// TestIssue3116WireFormat asserts, over the simple query protocol, that boolean columns of dolt system
// tables are sent in Postgres's text format ('t'/'f') rather than MySQL's ('1'/'0'), including when a
// filter or sort sits between the projection and the system table. Clients like psycopg2 use the simple
// protocol with text-format results and fail to parse '0'/'1' for a column whose declared type is boolean.
// The ScriptTest above cannot cover this: pgx negotiates binary-format results, which took a different
// (working) code path while the text path was broken.
func TestIssue3116WireFormat(t *testing.T) {
	RunMessageFlowTests(t, []MessageFlowTest{
		{
			Name: "Issue #3116: dolt system table booleans over the wire",
			SetUpScript: []string{
				"CREATE TABLE t3116 (id INT PRIMARY KEY);",
			},
			Steps: []FlowStep{
				SimpleQuery{
					Query:    "SELECT dirty FROM dolt.branches;",
					Expected: []StatementResult{{Tag: "SELECT 1", Rows: [][]string{{"t"}}}},
				},
				SimpleQuery{
					Query:    "SELECT dirty FROM dolt.branches WHERE name = 'main';",
					Expected: []StatementResult{{Tag: "SELECT 1", Rows: [][]string{{"t"}}}},
				},
				SimpleQuery{
					Query:    "SELECT dirty FROM dolt.branches ORDER BY name;",
					Expected: []StatementResult{{Tag: "SELECT 1", Rows: [][]string{{"t"}}}},
				},
				SimpleQuery{
					Query:    "SELECT dirty FROM dolt.branches WHERE dirty = true;",
					Expected: []StatementResult{{Tag: "SELECT 1", Rows: [][]string{{"t"}}}},
				},
				SimpleQuery{
					Query:    "SELECT staged FROM dolt.status ORDER BY table_name;",
					Expected: []StatementResult{{Tag: "SELECT 1", Rows: [][]string{{"f"}}}},
				},
				SimpleQuery{
					Query:    "SELECT data_change, schema_change FROM dolt.diff ORDER BY table_name;",
					Expected: []StatementResult{{Tag: "SELECT 1", Rows: [][]string{{"f", "t"}}}},
				},
			},
		},
	})
}

func TestIssuesWire(t *testing.T) {
	RunWireScripts(t, []WireScriptTest{
		{
			Name: "Issue #3753: dolt_diff() table function accepts bind parameters",
			SetUpScript: []string{
				"CREATE TABLE t (id varchar(10) primary key);",
				"SELECT dolt_commit('-Am', 'base');",
				"INSERT INTO t VALUES ('a');",
				"SELECT dolt_commit('-Am', 'change');",
			},
			Assertions: []WireScriptTestAssertion{
				{
					// Npgsql's unprepared flow: the result columns are taken from the portal, which is planned with the bound values
					Send: []pgproto3.FrontendMessage{
						&pgproto3.Parse{Query: "select to_id, diff_type from dolt_diff($1, $2, $3)", ParameterOIDs: []uint32{25, 25, 25}},
						&pgproto3.Bind{Parameters: [][]byte{[]byte("HEAD~1"), []byte("HEAD"), []byte("t")}},
						&pgproto3.Describe{ObjectType: 'P'},
						&pgproto3.Execute{},
						&pgproto3.Sync{},
					},
					Receive: []pgproto3.BackendMessage{
						&pgproto3.ParseComplete{},
						&pgproto3.BindComplete{},
						&pgproto3.RowDescription{
							Fields: []pgproto3.FieldDescription{
								{Name: []byte("to_id"), TableAttributeNumber: 1, DataTypeOID: 1043, DataTypeSize: -1, TypeModifier: 14},
								{Name: []byte("diff_type"), TableAttributeNumber: 2, DataTypeOID: 25, DataTypeSize: -1, TypeModifier: -1},
							},
						},
						&pgproto3.DataRow{Values: [][]byte{[]byte("a"), []byte("added")}},
						&pgproto3.CommandComplete{CommandTag: []byte("SELECT 1")},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
					},
				},
				{
					// Npgsql's prepared flow and pgx's default flow take the result columns from the statement description,
					// which cannot be known until the parameters are bound. Describe reports an error rather than an empty
					// RowDescription, which would cause clients to silently read rows with zero columns. Binding the
					// statement and describing the portal still works.
					Send: []pgproto3.FrontendMessage{
						&pgproto3.Parse{Name: "dolt_diff_stmt", Query: "select to_id, diff_type from dolt_diff($1, $2, $3)", ParameterOIDs: []uint32{25, 25, 25}},
						&pgproto3.Describe{ObjectType: 'S', Name: "dolt_diff_stmt"},
						&pgproto3.Sync{},
						&pgproto3.Bind{PreparedStatement: "dolt_diff_stmt", Parameters: [][]byte{[]byte("HEAD~1"), []byte("HEAD"), []byte("t")}},
						&pgproto3.Describe{ObjectType: 'P'},
						&pgproto3.Execute{},
						&pgproto3.Sync{},
					},
					Receive: []pgproto3.BackendMessage{
						&pgproto3.ParseComplete{},
						&pgproto3.ErrorResponse{Severity: "ERROR", Code: "0A000", Message: `cannot describe prepared statement "dolt_diff_stmt": its result columns depend on table function parameters and are not known until Bind; describe the portal instead`},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
						&pgproto3.BindComplete{},
						&pgproto3.RowDescription{
							Fields: []pgproto3.FieldDescription{
								{Name: []byte("to_id"), TableAttributeNumber: 1, DataTypeOID: 1043, DataTypeSize: -1, TypeModifier: 14},
								{Name: []byte("diff_type"), TableAttributeNumber: 2, DataTypeOID: 25, DataTypeSize: -1, TypeModifier: -1},
							},
						},
						&pgproto3.DataRow{Values: [][]byte{[]byte("a"), []byte("added")}},
						&pgproto3.CommandComplete{CommandTag: []byte("SELECT 1")},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
					},
				},
				{
					// Unknown-typed parameters, with only the table name as a parameter
					Send: []pgproto3.FrontendMessage{
						&pgproto3.Parse{Query: "select to_id, diff_type from dolt_diff('HEAD~1', 'HEAD', $1)"},
						&pgproto3.Bind{Parameters: [][]byte{[]byte("t")}},
						&pgproto3.Describe{ObjectType: 'P'},
						&pgproto3.Execute{},
						&pgproto3.Sync{},
					},
					Receive: []pgproto3.BackendMessage{
						&pgproto3.ParseComplete{},
						&pgproto3.BindComplete{},
						&pgproto3.RowDescription{
							Fields: []pgproto3.FieldDescription{
								{Name: []byte("to_id"), TableAttributeNumber: 1, DataTypeOID: 1043, DataTypeSize: -1, TypeModifier: 14},
								{Name: []byte("diff_type"), TableAttributeNumber: 2, DataTypeOID: 25, DataTypeSize: -1, TypeModifier: -1},
							},
						},
						&pgproto3.DataRow{Values: [][]byte{[]byte("a"), []byte("added")}},
						&pgproto3.CommandComplete{CommandTag: []byte("SELECT 1")},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
					},
				},
				{
					// The dot form, with a non-text parameter, reports the invalid argument once it is bound
					Send: []pgproto3.FrontendMessage{
						&pgproto3.Parse{Query: "select * from dolt_diff('HEAD~1..HEAD', $1)", ParameterOIDs: []uint32{23}},
						&pgproto3.Bind{Parameters: [][]byte{[]byte("1")}},
						&pgproto3.Sync{},
					},
					Receive: []pgproto3.BackendMessage{
						&pgproto3.ParseComplete{},
						&pgproto3.ErrorResponse{Severity: "ERROR", Code: "22023", Message: "Invalid argument to dolt_diff: 1"},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
					},
				},
				{
					// Errors unrelated to table function parameters are still reported by Parse
					Send: []pgproto3.FrontendMessage{
						&pgproto3.Parse{Query: "select missing from dolt_diff('HEAD~1', 'HEAD', 't') where to_id = $1"},
						&pgproto3.Sync{},
					},
					Receive: []pgproto3.BackendMessage{
						&pgproto3.ErrorResponse{Severity: "ERROR", Code: "42703", Message: `column "missing" could not be found in any table in scope`},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
					},
				},
				{
					// Errors unrelated to table function parameters are still reported by Parse when the statement has one
					Send: []pgproto3.FrontendMessage{
						&pgproto3.Parse{Query: "select * from missing_table cross join dolt_diff($1, 'HEAD', 't')", ParameterOIDs: []uint32{25}},
						&pgproto3.Sync{},
					},
					Receive: []pgproto3.BackendMessage{
						&pgproto3.ErrorResponse{Severity: "ERROR", Code: "42P01", Message: "table not found: missing_table"},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
					},
				},
				{
					Send: []pgproto3.FrontendMessage{
						&pgproto3.Parse{Query: "select * from dolt_diff($1, 'HEAD', 't', 'extra', 'args')", ParameterOIDs: []uint32{25}},
						&pgproto3.Sync{},
					},
					Receive: []pgproto3.BackendMessage{
						&pgproto3.ErrorResponse{Severity: "ERROR", Code: "42883", Message: "function 'dolt_diff' expected 3 arguments, 5 received"},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
					},
				},
			},
		},
		{
			Name: "Issue #2546: string literal described as invalid OID 705",
			Assertions: []WireScriptTestAssertion{
				{
					Send: []pgproto3.FrontendMessage{
						&pgproto3.Query{String: "SELECT 'foo';"},
					},
					Receive: []pgproto3.BackendMessage{
						&pgproto3.RowDescription{
							Fields: []pgproto3.FieldDescription{
								{
									Name:                 []byte("?column?"),
									TableOID:             0,
									TableAttributeNumber: 0,
									DataTypeOID:          25,
									DataTypeSize:         -1,
									TypeModifier:         -1,
									Format:               0,
								},
							},
						},
						&pgproto3.DataRow{Values: [][]byte{[]byte("foo")}},
						&pgproto3.CommandComplete{CommandTag: []byte("SELECT 1")},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
					},
				},
			},
		},
		{
			Name: "Issue #3097: bind parameters described as unknown OID, breaking pgx",
			SetUpScript: []string{
				"CREATE TABLE g_arr (id INT4 PRIMARY KEY, v INT4, vals INT4[]);",
			},
			Assertions: []WireScriptTestAssertion{
				{
					Send: []pgproto3.FrontendMessage{
						&pgproto3.Parse{Name: "s1", Query: "SELECT count(*) FROM g_arr WHERE $1 = ANY(vals)"},
						&pgproto3.Describe{ObjectType: 'S', Name: "s1"},
						&pgproto3.Sync{},
					},
					Receive: []pgproto3.BackendMessage{
						&pgproto3.ParseComplete{},
						&pgproto3.ParameterDescription{ParameterOIDs: []uint32{23}}, // int4
						&pgproto3.RowDescription{
							Fields: []pgproto3.FieldDescription{
								{Name: []byte("count"), TableAttributeNumber: 1, DataTypeOID: 20, DataTypeSize: 20, TypeModifier: -1},
							},
						},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
					},
				},
				{
					Send: []pgproto3.FrontendMessage{
						&pgproto3.Parse{Name: "s2", Query: "SELECT count(*) FROM g_arr WHERE $1 = ANY(SELECT v FROM g_arr)"},
						&pgproto3.Describe{ObjectType: 'S', Name: "s2"},
						&pgproto3.Sync{},
					},
					Receive: []pgproto3.BackendMessage{
						&pgproto3.ParseComplete{},
						&pgproto3.ParameterDescription{ParameterOIDs: []uint32{23}}, // int4
						&pgproto3.RowDescription{
							Fields: []pgproto3.FieldDescription{
								{Name: []byte("count"), TableAttributeNumber: 1, DataTypeOID: 20, DataTypeSize: 20, TypeModifier: -1},
							},
						},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
					},
				},
				{
					Send: []pgproto3.FrontendMessage{
						&pgproto3.Parse{Name: "s3", Query: "SELECT count(*) FROM g_arr WHERE vals[$1] = 2"},
						&pgproto3.Describe{ObjectType: 'S', Name: "s3"},
						&pgproto3.Sync{},
					},
					Receive: []pgproto3.BackendMessage{
						&pgproto3.ParseComplete{},
						&pgproto3.ParameterDescription{ParameterOIDs: []uint32{23}}, // int4
						&pgproto3.RowDescription{
							Fields: []pgproto3.FieldDescription{
								{Name: []byte("count"), TableAttributeNumber: 1, DataTypeOID: 20, DataTypeSize: 20, TypeModifier: -1},
							},
						},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
					},
				},
				{
					Send: []pgproto3.FrontendMessage{
						&pgproto3.Parse{Name: "s4", Query: "SELECT count(*) FROM g_arr WHERE coalesce($1, v) = 1"},
						&pgproto3.Describe{ObjectType: 'S', Name: "s4"},
						&pgproto3.Sync{},
					},
					Receive: []pgproto3.BackendMessage{
						&pgproto3.ParseComplete{},
						&pgproto3.ParameterDescription{ParameterOIDs: []uint32{23}}, // int4
						&pgproto3.RowDescription{
							Fields: []pgproto3.FieldDescription{
								{Name: []byte("count"), TableAttributeNumber: 1, DataTypeOID: 20, DataTypeSize: 20, TypeModifier: -1},
							},
						},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
					},
				},
				{
					Send: []pgproto3.FrontendMessage{
						&pgproto3.Parse{Name: "s5", Query: "SELECT count(*) FROM g_arr WHERE greatest($1, v) = 1"},
						&pgproto3.Describe{ObjectType: 'S', Name: "s5"},
						&pgproto3.Sync{},
					},
					Receive: []pgproto3.BackendMessage{
						&pgproto3.ParseComplete{},
						&pgproto3.ParameterDescription{ParameterOIDs: []uint32{23}}, // int4
						&pgproto3.RowDescription{
							Fields: []pgproto3.FieldDescription{
								{Name: []byte("count"), TableAttributeNumber: 1, DataTypeOID: 20, DataTypeSize: 20, TypeModifier: -1},
							},
						},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
					},
				},
			},
		},
		{
			Name: "Issue #2557: unescaped newlines in JSON output",
			Assertions: []WireScriptTestAssertion{
				{
					Send: []pgproto3.FrontendMessage{
						&pgproto3.Parse{
							Name:  "stmt_name1",
							Query: `SELECT '{"v":"a\\nb"}'::jsonb;`,
						},
						&pgproto3.Sync{},
					},
					Receive: []pgproto3.BackendMessage{
						&pgproto3.ParseComplete{},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
					},
				},
				{
					Send: []pgproto3.FrontendMessage{
						&pgproto3.Bind{
							PreparedStatement: "stmt_name1",
							ResultFormatCodes: []int16{0},
						},
						&pgproto3.Execute{},
						&pgproto3.Close{
							ObjectType: 'P',
						},
						&pgproto3.Sync{},
					},
					Receive: []pgproto3.BackendMessage{
						&pgproto3.BindComplete{},
						&pgproto3.DataRow{
							Values: [][]byte{
								[]byte(`{"v": "a\\nb"}`),
							},
						},
						&pgproto3.CommandComplete{CommandTag: []byte("SELECT 1")},
						&pgproto3.CloseComplete{},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
					},
				},
				{
					Send: []pgproto3.FrontendMessage{
						&pgproto3.Parse{
							Name:  "stmt_name2",
							Query: `SELECT $${"v":"a\\nb"}$$::jsonb;`,
						},
						&pgproto3.Sync{},
					},
					Receive: []pgproto3.BackendMessage{
						&pgproto3.ParseComplete{},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
					},
				},
				{
					Send: []pgproto3.FrontendMessage{
						&pgproto3.Bind{
							PreparedStatement: "stmt_name2",
							ResultFormatCodes: []int16{0},
						},
						&pgproto3.Execute{},
						&pgproto3.Close{
							ObjectType: 'P',
						},
						&pgproto3.Sync{},
					},
					Receive: []pgproto3.BackendMessage{
						&pgproto3.BindComplete{},
						&pgproto3.DataRow{
							Values: [][]byte{
								[]byte(`{"v": "a\\nb"}`),
							},
						},
						&pgproto3.CommandComplete{CommandTag: []byte("SELECT 1")},
						&pgproto3.CloseComplete{},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
					},
				},
				{
					Send: []pgproto3.FrontendMessage{
						&pgproto3.Parse{
							Name:  "stmt_name3",
							Query: `SELECT $${"v":"a\\\nb"}$$::jsonb;`,
						},
						&pgproto3.Sync{},
					},
					Receive: []pgproto3.BackendMessage{
						&pgproto3.ParseComplete{},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
					},
				},
				{
					Send: []pgproto3.FrontendMessage{
						&pgproto3.Bind{
							PreparedStatement: "stmt_name3",
							ResultFormatCodes: []int16{0},
						},
						&pgproto3.Execute{},
						&pgproto3.Close{
							ObjectType: 'P',
						},
						&pgproto3.Sync{},
					},
					Receive: []pgproto3.BackendMessage{
						&pgproto3.BindComplete{},
						&pgproto3.DataRow{
							Values: [][]byte{
								[]byte(`{"v": "a\\\nb"}`),
							},
						},
						&pgproto3.CommandComplete{CommandTag: []byte("SELECT 1")},
						&pgproto3.CloseComplete{},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
					},
				},
				{
					Send: []pgproto3.FrontendMessage{
						&pgproto3.Parse{
							Name:  "stmt_name4",
							Query: `select json '{ "a":  "dollar \\u0024 character" }' ->> 'a' as not_an_escape;`,
						},
						&pgproto3.Sync{},
					},
					Receive: []pgproto3.BackendMessage{
						&pgproto3.ParseComplete{},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
					},
				},
				{
					Send: []pgproto3.FrontendMessage{
						&pgproto3.Bind{
							PreparedStatement: "stmt_name4",
							ResultFormatCodes: []int16{0},
						},
						&pgproto3.Execute{},
						&pgproto3.Close{
							ObjectType: 'P',
						},
						&pgproto3.Sync{},
					},
					Receive: []pgproto3.BackendMessage{
						&pgproto3.BindComplete{},
						&pgproto3.DataRow{
							Values: [][]byte{
								[]byte(`dollar \u0024 character`),
							},
						},
						&pgproto3.CommandComplete{CommandTag: []byte("SELECT 1")},
						&pgproto3.CloseComplete{},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
					},
				},
			},
		},
		{
			Name: "Issue #3111 (set-returning functions and max1Row spooling)",
			SetUpScript: []string{
				"CREATE TABLE bug14 (a integer, b integer);",
				"CREATE INDEX bug14_ab ON bug14 (a, b);",
				"CREATE TABLE arrtbl (pk integer PRIMARY KEY, arr integer[]);",
				"INSERT INTO arrtbl VALUES (1, '{10,20,30}'), (2, '{40}');",
			},
			Assertions: []WireScriptTestAssertion{
				{
					Send: []pgproto3.FrontendMessage{
						&pgproto3.Query{String: "SELECT unnest(indkey) FROM pg_index WHERE indexrelid = 'bug14_ab'::regclass;"},
					},
					Receive: []pgproto3.BackendMessage{
						&pgproto3.RowDescription{
							Fields: []pgproto3.FieldDescription{
								{
									Name:                 []byte("unnest"),
									TableOID:             0,
									TableAttributeNumber: 1,
									DataTypeOID:          21,
									DataTypeSize:         2,
									TypeModifier:         -1,
									Format:               0,
								},
							},
						},
						&pgproto3.DataRow{Values: [][]byte{[]byte("1")}},
						&pgproto3.DataRow{Values: [][]byte{[]byte("2")}},
						&pgproto3.CommandComplete{CommandTag: []byte("SELECT 2")},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
					},
				},
				{
					Send: []pgproto3.FrontendMessage{
						&pgproto3.Query{String: "SELECT unnest(arr) FROM arrtbl WHERE pk = 1;"},
					},
					Receive: []pgproto3.BackendMessage{
						&pgproto3.RowDescription{
							Fields: []pgproto3.FieldDescription{
								{
									Name:                 []byte("unnest"),
									TableOID:             0,
									TableAttributeNumber: 1,
									DataTypeOID:          23,
									DataTypeSize:         4,
									TypeModifier:         -1,
									Format:               0,
								},
							},
						},
						&pgproto3.DataRow{Values: [][]byte{[]byte("10")}},
						&pgproto3.DataRow{Values: [][]byte{[]byte("20")}},
						&pgproto3.DataRow{Values: [][]byte{[]byte("30")}},
						&pgproto3.CommandComplete{CommandTag: []byte("SELECT 3")},
						&pgproto3.ReadyForQuery{TxStatus: 'I'},
					},
				},
			},
		},
	})
}
