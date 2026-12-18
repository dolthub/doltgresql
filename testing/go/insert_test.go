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

func TestInsert(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "simple insert",
			SetUpScript: []string{
				"CREATE TABLE mytable (id INT PRIMARY KEY, name TEXT)",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:            "INSERT INTO mytable (id, name) VALUES (1, 'hello')",
					SkipResultsCheck: true,
				},
				{
					Query:            "INSERT INTO mytable (ID, naME) VALUES (2, 'world')",
					SkipResultsCheck: true,
				},
				{
					Query: "SELECT * FROM mytable order by id",
					Expected: []sql.Row{
						{1, "hello"},
						{2, "world"},
					},
				},
			},
		},
		{
			Name: "keyless insert",
			SetUpScript: []string{
				"CREATE TABLE mytable (id INT, name TEXT)",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:            "INSERT INTO mytable (id, name) VALUES (1, 'hello')",
					SkipResultsCheck: true,
				},
				{
					Query:            "INSERT INTO mytable (ID, naME) VALUES (2, 'world')",
					SkipResultsCheck: true,
				},
				{
					Query: "SELECT * FROM mytable order by id",
					Expected: []sql.Row{
						{1, "hello"},
						{2, "world"},
					},
				},
			},
		},
		{
			Name: "on conflict clause",
			SetUpScript: []string{
				"CREATE TABLE mytable (id INT primary key, name TEXT)",
				"create table t2 (id int primary key, c1 text, c2 text)",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:            "INSERT INTO mytable (id, name) VALUES (1, 'hello')",
					SkipResultsCheck: true,
				},
				{
					Query:            "INSERT INTO mytable (ID, naME) VALUES (2, 'world')",
					SkipResultsCheck: true,
				},
				{
					Query:            "INSERT INTO mytable (ID, naME) VALUES (1, 'world') ON CONFLICT (id) DO UPDATE SET name = 'world'",
					SkipResultsCheck: true,
				},
				{
					Query:            "INSERT INTO mytable (ID, naME) VALUES (2, 'hello') ON CONFLICT (id) DO UPDATE SET name = 'conflict'",
					SkipResultsCheck: true,
				},
				{
					Query: "INSERT INTO mytable (ID, naME) VALUES (1, 'not inserted') ON CONFLICT (id) DO NOTHING",
				},
				{
					Query: "SELECT * FROM mytable order by id",
					Expected: []sql.Row{
						{1, "world"},
						{2, "conflict"},
					},
				},
				{
					Query: "INSERT INTO mytable (ID, naME) VALUES (1, 'hello') ON CONFLICT (id) DO UPDATE set name = concat('new', name)",
				},
				{
					Query: "SELECT * FROM mytable order by id",
					Expected: []sql.Row{
						{1, "newworld"},
						{2, "conflict"},
					},
				},
				{
					Query:            "INSERT INTO t2 (id, c1, c2) VALUES (1, 'hello', 'world'), (2, 'world', 'hello')",
					SkipResultsCheck: true,
				},
				{
					Query:            "INSERT INTO t2 (id, c1, c2) VALUES (1, 'hello', 'world') ON CONFLICT (id) DO UPDATE SET c1 = 'conflict', c2 = c1",
					SkipResultsCheck: true,
				},
				{
					Query:            "INSERT INTO t2 (id, c1, c2) VALUES (2, 'hello', 'world') ON CONFLICT (id) DO UPDATE SET c2 = c1",
					SkipResultsCheck: true,
				},
				{
					Query: "SELECT * FROM t2 order by id",
					Expected: []sql.Row{
						{1, "conflict", "conflict"},
						{2, "world", "world"},
					},
				},
				{
					Query: `INSERT INTO t2 (id, c1, c2) 
VALUES ($1, $2, $3)
ON CONFLICT (id) do update set c1 = $4`,
					BindVars: []any{1, "x", "y", "no conflict expected"},
				},
			},
		},
		{
			Name: "conditional on conflict update",
			SetUpScript: []string{
				"CREATE TABLE conditional_upsert (id INT PRIMARY KEY, version INT, note TEXT)",
				"INSERT INTO conditional_upsert VALUES (1, 5, 'original'), (2, 1, 'second')",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       "INSERT INTO conditional_upsert VALUES (1, 6, 'advanced') ON CONFLICT (id) DO UPDATE SET version = 6, note = 'advanced' WHERE conditional_upsert.version < 6",
					ExpectedTag: "INSERT 0 1",
				},
				{
					Query:       "INSERT INTO conditional_upsert VALUES (1, 6, 'advanced') ON CONFLICT (id) DO UPDATE SET version = 6, note = 'advanced' WHERE conditional_upsert.version <= 6",
					ExpectedTag: "INSERT 0 1",
				},
				{
					Query:       "INSERT INTO conditional_upsert VALUES (1, 4, 'stale') ON CONFLICT (id) DO UPDATE SET version = 4, note = 'stale' WHERE conditional_upsert.version < 4",
					ExpectedTag: "INSERT 0 0",
				},
				{
					Query:       "INSERT INTO conditional_upsert VALUES (1, 7, 'one'), (2, 0, 'two'), (3, 3, 'three') ON CONFLICT (id) DO UPDATE SET version = 7, note = 'updated' WHERE conditional_upsert.version <= 5",
					ExpectedTag: "INSERT 0 2",
				},
				{
					Query:       "INSERT INTO conditional_upsert VALUES (2, 8, 'null predicate') ON CONFLICT (id) DO UPDATE SET version = 8 WHERE NULL",
					ExpectedTag: "INSERT 0 0",
				},
				{
					Query:       "INSERT INTO conditional_upsert VALUES (2, $1, 'bound') ON CONFLICT (id) DO UPDATE SET version = $1, note = 'bound' WHERE conditional_upsert.version < $1",
					BindVars:    []any{8},
					ExpectedTag: "INSERT 0 1",
				},
				{
					Query:    "INSERT INTO conditional_upsert VALUES (1, 9, 'proposed') ON CONFLICT (id) DO UPDATE SET version = excluded.version, note = excluded.note WHERE conditional_upsert.version < excluded.version RETURNING id, version, note",
					Expected: []sql.Row{{1, 9, "proposed"}},
				},
				{
					Query:    "INSERT INTO conditional_upsert VALUES (1, 10, 'casted') ON CONFLICT (id) DO UPDATE SET version = excluded.version::BIGINT, note = excluded.note WHERE conditional_upsert.version < excluded.version RETURNING id, version",
					Expected: []sql.Row{{1, 10}},
				},
				{
					Query:    "INSERT INTO conditional_upsert SELECT 1, 11::BIGINT, 'selected' ON CONFLICT (id) DO UPDATE SET version = excluded.version, note = excluded.note WHERE conditional_upsert.version < excluded.version RETURNING id, version, note",
					Expected: []sql.Row{{1, 11, "selected"}},
				},
				{
					Query: "SELECT * FROM conditional_upsert ORDER BY id",
					Expected: []sql.Row{
						{1, 11, "selected"},
						{2, 8, "bound"},
						{3, 3, "three"},
					},
				},
			},
		},
		{
			// https://github.com/dolthub/doltgresql/issues/3917
			Name: "insert with a table alias",
			SetUpScript: []string{
				"CREATE TABLE ai_t (id int PRIMARY KEY, version int NOT NULL)",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       "INSERT INTO ai_t AS stored (id, version) VALUES (1, 1)",
					ExpectedTag: "INSERT 0 1",
				},
				{
					Query:    "INSERT INTO ai_t AS stored (id, version) VALUES (1, 1) ON CONFLICT (id) DO UPDATE SET version = stored.version + 1 RETURNING version",
					Expected: []sql.Row{{2}},
				},
				{
					Query:    "INSERT INTO ai_t AS stored VALUES (1, 10), (2, 5) ON CONFLICT (id) DO UPDATE SET version = stored.version + excluded.version WHERE stored.version < 3 RETURNING stored.id, stored.version",
					Expected: []sql.Row{{1, 12}, {2, 5}},
				},
				{
					Query:    "INSERT INTO ai_t AS stored VALUES (1, 10) ON CONFLICT (id) DO UPDATE SET version = excluded.version WHERE stored.version > 100 RETURNING *",
					Expected: []sql.Row{},
				},
				{
					Query:    "INSERT INTO public.ai_t AS s VALUES (3, 1) RETURNING s.*",
					Expected: []sql.Row{{3, 1}},
				},
				{
					Query:    "INSERT INTO ai_t AS s VALUES (3, 1) ON CONFLICT DO NOTHING RETURNING s.id",
					Expected: []sql.Row{},
				},
				{
					Query:    "INSERT INTO ai_t AS s SELECT id + 10, version FROM ai_t WHERE id < 3 RETURNING s.id",
					Expected: []sql.Row{{11}, {12}},
				},
				{
					Query:    "INSERT INTO ai_t AS s VALUES (1, 0) ON CONFLICT (id) DO UPDATE SET version = s.version * 2 RETURNING s.version",
					Expected: []sql.Row{{24}},
				},
				{
					Query:    "INSERT INTO ai_t AS s SELECT 2, 7 ON CONFLICT (id) DO UPDATE SET version = s.version + excluded.version WHERE s.version < excluded.version RETURNING s.id, s.version",
					Expected: []sql.Row{{2, 12}},
				},
				{
					Query:       "INSERT INTO ai_t AS s VALUES (1, 0) ON CONFLICT (id) DO UPDATE SET version = ai_t.version + 1",
					ExpectedErr: "ai_t",
				},
				{
					Query:       "INSERT INTO ai_t AS s VALUES (50, 0) RETURNING ai_t.id",
					ExpectedErr: "ai_t",
				},
				{
					Query: "SELECT * FROM ai_t ORDER BY id",
					Expected: []sql.Row{
						{1, 24},
						{2, 12},
						{3, 1},
						{11, 12},
						{12, 5},
					},
				},
			},
		},
		{
			Name: "on conflict update returning with check constraint",
			SetUpScript: []string{
				"CREATE TABLE checked_upsert (id INT PRIMARY KEY, a TEXT CHECK (a <> ''), b TEXT, c TEXT)",
				"INSERT INTO checked_upsert VALUES (1, 'x', 'y', 'z')",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "INSERT INTO checked_upsert VALUES (1, 'x', 'y', 'z') ON CONFLICT (id) DO UPDATE SET a = 'n1', b = 'n2' RETURNING id, a, b",
					Expected: []sql.Row{{1, "n1", "n2"}},
				},
				{
					Query:    "INSERT INTO checked_upsert VALUES (2, 'x', 'y', 'z') ON CONFLICT (id) DO UPDATE SET a = 'n1', b = 'n2' RETURNING id, a, b",
					Expected: []sql.Row{{2, "x", "y"}},
				},
			},
		},
		{
			// https://github.com/dolthub/doltgresql/issues/3789
			Name: "on conflict update on tables with expression indexes",
			SetUpScript: []string{
				"CREATE TABLE b (id INT PRIMARY KEY, s TEXT, u TEXT)",
				"CREATE INDEX ib ON b ((length(u)))",
				"INSERT INTO b (id, s, u) VALUES (1, 'a', 'x')",
				"CREATE TABLE d (id INT PRIMARY KEY, c1 TEXT, c2 TEXT, c3 TEXT)",
				"CREATE INDEX id3 ON d ((length(c3)))",
				"INSERT INTO d VALUES (1, 'a', 'b', 'c')",
				"CREATE TABLE h (id INT PRIMARY KEY, s TEXT, u TEXT)",
				"CREATE INDEX ih1 ON h ((length(s)))",
				"CREATE INDEX ih2 ON h ((lower(u)))",
				"INSERT INTO h VALUES (1, 'a', 'x')",
				"CREATE TABLE j (id INT PRIMARY KEY, s TEXT)",
				"CREATE INDEX ij ON j ((length(s)))",
				"INSERT INTO j VALUES (1, 'a')",
				"CREATE TABLE l (id INT PRIMARY KEY, payload TEXT)",
				"CREATE INDEX il ON l ((md5(payload)))",
				"INSERT INTO l VALUES (1, 'first')",
				"CREATE TABLE g (id INT PRIMARY KEY, s TEXT, n INT GENERATED ALWAYS AS (length(s)) STORED)",
				"CREATE INDEX ig ON g ((upper(s)))",
				"INSERT INTO g (id, s) VALUES (1, 'a')",
				"CREATE TABLE ue (id INT PRIMARY KEY, s TEXT, u TEXT)",
				"CREATE UNIQUE INDEX uue ON ue ((md5(u)))",
				"INSERT INTO ue VALUES (1, 'a', 'x')",
				"CREATE TABLE p (id INT PRIMARY KEY, s TEXT, u TEXT)",
				"CREATE INDEX ip ON p (u)",
				"INSERT INTO p VALUES (1, 'a', 'x')",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       "INSERT INTO b (id, s, u) VALUES (1, 'ZZZ', 'Y') ON CONFLICT (id) DO UPDATE SET s = excluded.s",
					ExpectedTag: "INSERT 0 1",
				},
				{
					Query:    "SELECT * FROM b",
					Expected: []sql.Row{{1, "ZZZ", "x"}},
				},
				{
					Query: "INSERT INTO b VALUES (1, 'QQ', 'Y') ON CONFLICT (id) DO UPDATE SET s = excluded.s",
				},
				{
					Query:    "SELECT * FROM b",
					Expected: []sql.Row{{1, "QQ", "x"}},
				},
				{
					Query: "INSERT INTO b (u, s, id) VALUES ('Y', 'TT', 1) ON CONFLICT (id) DO UPDATE SET s = excluded.s",
				},
				{
					Query:    "SELECT * FROM b",
					Expected: []sql.Row{{1, "TT", "x"}},
				},
				{
					Query: "INSERT INTO b (id, s, u) SELECT 1, 'SS', 'Y' ON CONFLICT (id) DO UPDATE SET s = excluded.s",
				},
				{
					Query:    "SELECT * FROM b",
					Expected: []sql.Row{{1, "SS", "x"}},
				},
				{
					Query: "INSERT INTO b (id, s, u) VALUES (1, 'WW', 'yy') ON CONFLICT (id) DO UPDATE SET u = excluded.u",
				},
				{
					Query:    "SELECT * FROM b",
					Expected: []sql.Row{{1, "SS", "yy"}},
				},
				{
					Query:    "INSERT INTO b (id, s, u) VALUES (1, 'VV', 'zzz') ON CONFLICT (id) DO UPDATE SET s = b.s || excluded.s, u = excluded.u || b.u WHERE length(b.u) < length(excluded.u) RETURNING *",
					Expected: []sql.Row{{1, "SSVV", "zzzyy"}},
				},
				{
					Query:       "INSERT INTO b (id, s, u) VALUES (1, 'no', 'z') ON CONFLICT (id) DO UPDATE SET s = excluded.s WHERE length(b.u) < length(excluded.u)",
					ExpectedTag: "INSERT 0 0",
				},
				{
					Query:    "INSERT INTO b (id, s, u) VALUES (1, 'm1', 'u1'), (2, 'm2', 'u2') ON CONFLICT (id) DO UPDATE SET s = excluded.s, u = excluded.u RETURNING *",
					Expected: []sql.Row{{1, "m1", "u1"}, {2, "m2", "u2"}},
				},
				{
					Query:    "SELECT * FROM b ORDER BY id",
					Expected: []sql.Row{{1, "m1", "u1"}, {2, "m2", "u2"}},
				},
				{
					Query: "INSERT INTO d VALUES (1, 'X1', 'X2', 'X3') ON CONFLICT (id) DO UPDATE SET c2 = excluded.c2",
				},
				{
					Query:    "SELECT * FROM d",
					Expected: []sql.Row{{1, "a", "X2", "c"}},
				},
				{
					Query: "INSERT INTO h VALUES (1, 'ZZZ', 'Y') ON CONFLICT (id) DO UPDATE SET s = excluded.s",
				},
				{
					Query:    "SELECT * FROM h",
					Expected: []sql.Row{{1, "ZZZ", "x"}},
				},
				{
					Query: "INSERT INTO h VALUES (1, 'Q', 'W') ON CONFLICT (id) DO UPDATE SET u = excluded.u",
				},
				{
					Query:    "SELECT * FROM h",
					Expected: []sql.Row{{1, "ZZZ", "W"}},
				},
				{
					Query:    "SELECT id FROM h WHERE lower(u) = 'w'",
					Expected: []sql.Row{{1}},
				},
				{
					Query: "INSERT INTO j VALUES (1, 'ZZZ') ON CONFLICT (id) DO UPDATE SET s = excluded.s",
				},
				{
					Query:    "SELECT * FROM j",
					Expected: []sql.Row{{1, "ZZZ"}},
				},
				{
					Query:    "SELECT id FROM j WHERE length(s) = 3",
					Expected: []sql.Row{{1}},
				},
				{
					Query: "INSERT INTO l VALUES (1, 'second') ON CONFLICT (id) DO UPDATE SET payload = excluded.payload",
				},
				{
					Query:    "SELECT * FROM l",
					Expected: []sql.Row{{1, "second"}},
				},
				{
					Query:    "SELECT id FROM l WHERE md5(payload) = md5('second')",
					Expected: []sql.Row{{1}},
				},
				{
					Query: "INSERT INTO g (id, s) VALUES (1, 'ZZZ') ON CONFLICT (id) DO UPDATE SET s = excluded.s",
				},
				{
					Query:    "SELECT * FROM g",
					Expected: []sql.Row{{1, "ZZZ", 3}},
				},
				{
					Query: "INSERT INTO ue VALUES (1, 'c', 'y') ON CONFLICT (id) DO UPDATE SET s = excluded.s, u = excluded.u",
				},
				{
					Query:    "SELECT * FROM ue",
					Expected: []sql.Row{{1, "c", "y"}},
				},
				{
					Query: "INSERT INTO p VALUES (1, 'ZZZ', 'Y') ON CONFLICT (id) DO UPDATE SET s = excluded.s",
				},
				{
					Query:    "SELECT * FROM p",
					Expected: []sql.Row{{1, "ZZZ", "x"}},
				},
			},
		},
		{
			Name: "on conflict do nothing only ignores uniqueness conflicts",
			SetUpScript: []string{
				"CREATE TABLE conflict_parent (id INT PRIMARY KEY)",
				"CREATE TABLE conflict_child (id INT PRIMARY KEY, parent_id INT NOT NULL REFERENCES conflict_parent(id), positive INT CHECK (positive > 0))",
				"CREATE TABLE self_referencing_child (id INT PRIMARY KEY, parent_id INT REFERENCES self_referencing_child(id))",
				"CREATE TABLE secondary_unique_child (id INT PRIMARY KEY, unique_value INT UNIQUE, parent_id INT REFERENCES conflict_parent(id))",
				"CREATE TABLE conflict_arbiter (id INT PRIMARY KEY, unique_value INT UNIQUE, a INT, b INT, UNIQUE (a, b))",
				"CREATE TABLE invalid_conflict_target (id INT PRIMARY KEY, non_unique INT)",
				"CREATE TABLE crossed_conflict (id INT PRIMARY KEY, unique_value INT UNIQUE)",
				"CREATE TABLE crossed_keyless_conflict (a INT UNIQUE, b INT UNIQUE)",
				"CREATE TABLE crossed_partial_conflict (a INT, b INT UNIQUE)",
				"CREATE UNIQUE INDEX a_partial ON crossed_partial_conflict (a) WHERE b > 0",
				"CREATE UNIQUE INDEX z_full ON crossed_partial_conflict (a)",
				"INSERT INTO conflict_parent VALUES (1)",
				"INSERT INTO conflict_child VALUES (1, 1, 1)",
				"INSERT INTO secondary_unique_child VALUES (1, 10, 1)",
				"INSERT INTO conflict_arbiter VALUES (1, 10, 20, 30)",
				"INSERT INTO crossed_conflict VALUES (1, 10), (2, 20)",
				"INSERT INTO crossed_keyless_conflict VALUES (1, 10), (2, 20)",
				"INSERT INTO crossed_partial_conflict VALUES (1, 10), (2, 20)",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:           "INSERT INTO conflict_child VALUES (2, 999, 1) ON CONFLICT DO NOTHING",
					ExpectedErr:     "Foreign key violation",
					ExpectedErrCode: "23503",
				},
				{
					Query:           "INSERT INTO conflict_child VALUES (2, 1, -1) ON CONFLICT DO NOTHING",
					ExpectedErr:     "Check constraint",
					ExpectedErrCode: "23514",
				},
				{
					Query: "INSERT INTO conflict_child VALUES (1, 999, 1) ON CONFLICT DO NOTHING",
				},
				{
					Query: "INSERT INTO secondary_unique_child VALUES (2, 10, 999) ON CONFLICT DO NOTHING",
				},
				{
					Query: "SELECT * FROM secondary_unique_child ORDER BY id",
					Expected: []sql.Row{
						{1, 10, 1},
					},
				},
				{
					Query: "INSERT INTO conflict_arbiter VALUES (1, 11, 21, 31) ON CONFLICT (id) DO NOTHING",
				},
				{
					Query:           "INSERT INTO conflict_arbiter VALUES (2, 10, 21, 31) ON CONFLICT (id) DO NOTHING",
					ExpectedErr:     "duplicate unique key given",
					ExpectedErrCode: "23505",
				},
				{
					Query: "INSERT INTO conflict_arbiter VALUES (2, 11, 20, 30) ON CONFLICT (a, b) DO NOTHING",
				},
				{
					Query: "INSERT INTO conflict_arbiter VALUES (2, 10, 21, 31) ON CONFLICT DO NOTHING",
				},
				{
					Query: "SELECT * FROM conflict_arbiter ORDER BY id",
					Expected: []sql.Row{
						{1, 10, 20, 30},
					},
				},
				{
					Query:           "INSERT INTO invalid_conflict_target VALUES (1, 10) ON CONFLICT (non_unique) DO NOTHING",
					ExpectedErr:     "there is no unique or exclusion constraint matching the ON CONFLICT specification",
					ExpectedErrCode: "42P10",
				},
				{
					Query:           "INSERT INTO invalid_conflict_target VALUES (1, 10) ON CONFLICT (missing) DO NOTHING",
					ExpectedErr:     `column "missing" could not be found in any table in scope`,
					ExpectedErrCode: "42703",
				},
				{
					Query: "SELECT * FROM invalid_conflict_target",
				},
				{
					Query: "INSERT INTO crossed_conflict VALUES (1, 20) ON CONFLICT (id) DO NOTHING",
				},
				{
					Query: "INSERT INTO crossed_conflict VALUES (1, 20) ON CONFLICT (unique_value) DO NOTHING",
				},
				{
					Query: "INSERT INTO crossed_conflict VALUES (3, 30), (3, 10) ON CONFLICT (id) DO NOTHING",
				},
				{
					Query: "SELECT * FROM crossed_conflict ORDER BY id",
					Expected: []sql.Row{
						{1, 10},
						{2, 20},
						{3, 30},
					},
				},
				{
					Query: "INSERT INTO crossed_keyless_conflict VALUES (3, 30), (3, 10) ON CONFLICT (a) DO NOTHING",
				},
				{
					Query: "SELECT * FROM crossed_keyless_conflict ORDER BY a",
					Expected: []sql.Row{
						{1, 10},
						{2, 20},
						{3, 30},
					},
				},
				{
					Query: "INSERT INTO crossed_partial_conflict VALUES (3, -1), (3, 10) ON CONFLICT (a) DO NOTHING",
				},
				{
					Query: "SELECT * FROM crossed_partial_conflict ORDER BY a",
					Expected: []sql.Row{
						{1, 10},
						{2, 20},
						{3, -1},
					},
				},
				{
					Query: "INSERT INTO self_referencing_child VALUES (1, 1) ON CONFLICT DO NOTHING",
				},
				{
					Query: "SELECT * FROM self_referencing_child",
					Expected: []sql.Row{
						{1, 1},
					},
				},
				{
					Query:    "INSERT INTO conflict_child VALUES (1, 1, 1), (2, 1, 1) ON CONFLICT DO NOTHING RETURNING id",
					Expected: []sql.Row{{2}},
				},
				{
					Query: "SELECT * FROM conflict_child ORDER BY id",
					Expected: []sql.Row{
						{1, 1, 1},
						{2, 1, 1},
					},
				},
				{
					Query:           "INSERT INTO conflict_child VALUES (2, 1, 1), (3, 999, 1) ON CONFLICT DO NOTHING",
					ExpectedErr:     "Foreign key violation",
					ExpectedErrCode: "23503",
				},
				{
					Query: "SELECT * FROM conflict_child ORDER BY id",
					Expected: []sql.Row{
						{1, 1, 1},
						{2, 1, 1},
					},
				},
			},
		},
		{
			Name: "null and unspecified default values",
			SetUpScript: []string{
				"CREATE TABLE t (i INT DEFAULT NULL, j INT)",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:            "INSERT INTO t VALUES (default, default)",
					SkipResultsCheck: true,
				},
				{
					Query: "SELECT * FROM t",
					Expected: []sql.Row{
						{nil, nil},
					},
				},
			},
		},
		{
			Name: "default values compatibility",
			SetUpScript: []string{
				"CREATE TABLE ordinary_defaults (a INT DEFAULT 1, b INT DEFAULT 2)",
				"CREATE TABLE generated_defaults (a INT DEFAULT 1, b INT GENERATED ALWAYS AS (a + 1) STORED)",
				"CREATE TABLE identity_defaults (id BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY, v INT DEFAULT 5)",
				"CREATE TEMP TABLE serial_defaults (small_id SMALLSERIAL, id SERIAL PRIMARY KEY, big_id BIGSERIAL, v INT DEFAULT 5)",
				"CREATE TABLE rejected_empty_rows (a INT DEFAULT 1, b INT DEFAULT 2)",
				"CREATE TABLE required_defaults (a INT NOT NULL, b INT DEFAULT 2)",
				"INSERT INTO required_defaults VALUES (9, 9)",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       "INSERT INTO ordinary_defaults DEFAULT VALUES",
					ExpectedTag: "INSERT 0 1",
				},
				{
					Query: "SELECT * FROM ordinary_defaults",
					Expected: []sql.Row{
						{1, 2},
					},
				},
				{
					Query:       "INSERT INTO generated_defaults DEFAULT VALUES",
					ExpectedTag: "INSERT 0 1",
				},
				{
					Query: "SELECT * FROM generated_defaults",
					Expected: []sql.Row{
						{1, 2},
					},
				},
				{
					Query:       "INSERT INTO identity_defaults DEFAULT VALUES",
					ExpectedTag: "INSERT 0 1",
				},
				{
					Query:       "INSERT INTO identity_defaults VALUES (DEFAULT, DEFAULT), (DEFAULT, DEFAULT)",
					ExpectedTag: "INSERT 0 2",
				},
				{
					Query: "SELECT * FROM identity_defaults ORDER BY id",
					Expected: []sql.Row{
						{1, 5},
						{2, 5},
						{3, 5},
					},
				},
				{
					Query:       "INSERT INTO serial_defaults DEFAULT VALUES",
					ExpectedTag: "INSERT 0 1",
				},
				{
					Query:       "INSERT INTO serial_defaults DEFAULT VALUES",
					ExpectedTag: "INSERT 0 1",
				},
				{
					Query: "SELECT * FROM serial_defaults ORDER BY id",
					Expected: []sql.Row{
						{1, 1, 1, 5},
						{2, 2, 2, 5},
					},
				},
				{
					Query:           "INSERT INTO rejected_empty_rows VALUES ()",
					ExpectedErr:     "syntax error",
					ExpectedErrCode: "42601",
				},
				{
					Query:           "INSERT INTO rejected_empty_rows VALUES (), ()",
					ExpectedErr:     "syntax error",
					ExpectedErrCode: "42601",
				},
				{
					Query:           "INSERT INTO rejected_empty_rows () VALUES ()",
					ExpectedErr:     "syntax error",
					ExpectedErrCode: "42601",
				},
				{
					Query:           "INSERT INTO rejected_empty_rows (a) VALUES ()",
					ExpectedErr:     "syntax error",
					ExpectedErrCode: "42601",
				},
				{
					Query:    "SELECT COUNT(*) FROM rejected_empty_rows",
					Expected: []sql.Row{{int64(0)}},
				},
				{
					Query:       "INSERT INTO ordinary_defaults VALUES (DEFAULT, DEFAULT), (3, DEFAULT)",
					ExpectedTag: "INSERT 0 2",
				},
				{
					Query: "SELECT * FROM ordinary_defaults ORDER BY a",
					Expected: []sql.Row{
						{1, 2},
						{1, 2},
						{3, 2},
					},
				},
				{
					Query:       "INSERT INTO generated_defaults VALUES (DEFAULT, DEFAULT), (3, DEFAULT)",
					ExpectedTag: "INSERT 0 2",
				},
				{
					Query: "SELECT * FROM generated_defaults ORDER BY a",
					Expected: []sql.Row{
						{1, 2},
						{1, 2},
						{3, 4},
					},
				},
				{
					Query:           "INSERT INTO required_defaults VALUES (DEFAULT, DEFAULT), (5, DEFAULT)",
					ExpectedErr:     "non-nullable",
					ExpectedErrCode: "23502",
				},
				{
					Query: "SELECT * FROM required_defaults",
					Expected: []sql.Row{
						{9, 9},
					},
				},
			},
		},
		{
			Name: "types",
			SetUpScript: []string{
				`create table child (i2 int2, i4 int4, i8 int8, f float, d double precision, v varchar, vl varchar(100), t text, j json, ts timestamp);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `insert into child values (1, 2, 3, 4.5, 6.7, 'hello', 'world', 'text', '{"a": 1}', '2021-01-01 00:00:00');`,
				},
				{
					Query: `select * from child;`,
					Expected: []sql.Row{
						{int16(1), int32(2), int64(3), float32(4.5), float64(6.7), "hello", "world", "text", `{"a": 1}`, "2021-01-01 00:00:00"},
					},
				},
			},
		},
		{
			Name: "insert returning",
			SetUpScript: []string{
				"CREATE TABLE t (i serial, j INT)",
				"CREATE TABLE u (u uuid DEFAULT 'ac1f3e2d-1e4b-4d3e-8b1f-2b7f1e7f0e3d', j INT)",
				"CREATE TABLE s (v1 varchar DEFAULT 'hello', v2 varchar DEFAULT 'world')",
				"CREATE SCHEMA ts",
				"CREATE TABLE ts.t (i serial, j INT)",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: "INSERT INTO t (j) VALUES (5), (6), (7) RETURNING i",
					Expected: []sql.Row{
						{1}, {2}, {3},
					},
				},
				{
					Query: "INSERT INTO t (j) VALUES (5), (6), (7) RETURNING i+3",
					Expected: []sql.Row{
						{7}, {8}, {9},
					},
				},
				{
					Query: "INSERT INTO t (j) VALUES (5), (6), (7) RETURNING i+j, j-3*i",
					Expected: []sql.Row{
						{12, -16}, {14, -18}, {16, -20},
					},
				},
				{
					Query: "INSERT INTO u (j) VALUES (5), (6), (7) RETURNING u",
					Expected: []sql.Row{
						{"ac1f3e2d-1e4b-4d3e-8b1f-2b7f1e7f0e3d"}, {"ac1f3e2d-1e4b-4d3e-8b1f-2b7f1e7f0e3d"}, {"ac1f3e2d-1e4b-4d3e-8b1f-2b7f1e7f0e3d"},
					},
				},
				{
					Query: "INSERT INTO s (v2) VALUES (' a') RETURNING concat(v1, v2)",
					Expected: []sql.Row{
						{"hello a"},
					},
				},
				{
					Query: "INSERT INTO s (v1) VALUES ('sup ') RETURNING concat(v1, v2)",
					Expected: []sql.Row{
						{"sup world"},
					},
				},
				{
					Query: "INSERT INTO s (v2, v1) VALUES ('def', 'abc'), ('xyz', 'uvw') RETURNING concat(v1, v2), concat(v2, v1), 100",
					Expected: []sql.Row{
						{"abcdef", "defabc", 100},
						{"uvwxyz", "xyzuvw", 100},
					},
				},
				{
					Query:       "INSERT INTO t (j) VALUES (5), (6), (7) RETURNING i, doesnotexist",
					ExpectedErr: "could not be found",
				},
				{
					Query:       "INSERT INTO t (j) VALUES (5), (6), (7) RETURNING i, doesnotexist(j)",
					ExpectedErr: "function: 'doesnotexist' not found",
				},
				{
					Query:    "INSERT INTO public.t (j) VALUES (8) RETURNING t.j",
					Expected: []sql.Row{{8}},
				},
				{
					Query:    "INSERT INTO public.t (j) VALUES (9) RETURNING public.t.j",
					Expected: []sql.Row{{9}},
				},
				{
					Query:    "INSERT INTO ts.t (j) VALUES (10) RETURNING ts.t.j",
					Expected: []sql.Row{{10}},
				},
				{
					Query:    "INSERT INTO public.t (j) VALUES ($1) RETURNING j;",
					BindVars: []any{11},
					Expected: []sql.Row{{11}},
				},
				{
					Query:    "INSERT INTO public.t (j) VALUES ($1) RETURNING t.j;",
					BindVars: []any{12},
					Expected: []sql.Row{{12}},
				},
				{
					Query:    "INSERT INTO public.t (j) VALUES ($1) RETURNING public.t.j;",
					BindVars: []any{13},
					Expected: []sql.Row{{13}},
				},
			},
		},
		{
			Name: "insert iso8601 timestamptz literal",
			SetUpScript: []string{
				"CREATE TABLE django_migrations (id serial primary key, app varchar, name varchar, applied timestamptz)",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `INSERT INTO "django_migrations" ("app", "name", "applied") VALUES ('contenttypes', '0001_initial', '2025-03-24T19:21:59.690479+00:00'::timestamptz) RETURNING "django_migrations"."id"`,
					Expected: []sql.Row{{1}},
				},
			},
		},
		{
			Name: "insert on conflict do nothing returning",
			SetUpScript: []string{
				"CREATE TABLE t4 (k INT PRIMARY KEY, v TEXT);",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "INSERT INTO t4 VALUES (1, 'a') ON CONFLICT DO NOTHING RETURNING k, v;",
					Expected: []sql.Row{{1, "a"}},
				},
				{
					Query:    "INSERT INTO t4 VALUES (1, 'b'), (2, 'c') ON CONFLICT DO NOTHING RETURNING k;",
					Expected: []sql.Row{{2}},
				},
				{
					Query:    "INSERT INTO t4 VALUES (1, 'b') ON CONFLICT (k) DO NOTHING RETURNING *;",
					Expected: []sql.Row{},
				},
				{
					Query:    "SELECT * FROM t4 ORDER BY k;",
					Expected: []sql.Row{{1, "a"}, {2, "c"}},
				},
			},
		},
		{
			// https://github.com/dolthub/doltgresql/issues/4176
			Name: "insert on conflict do update setting a NOT NULL column to NULL",
			SetUpScript: []string{
				`CREATE TABLE u7 (id INT PRIMARY KEY, v TEXT NOT NULL, n INT);`,
				`INSERT INTO u7 VALUES (1, 'alpha', 1);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:           `INSERT INTO u7 VALUES (1, 'beta', 2) ON CONFLICT (id) DO UPDATE SET v = NULL;`,
					ExpectedErr:     "non-nullable",
					ExpectedErrCode: "23502",
				},
				{
					Query:           `INSERT INTO u7 VALUES (2, 'gamma', 2), (1, 'beta', 2) ON CONFLICT (id) DO UPDATE SET v = NULLIF(EXCLUDED.v, 'beta');`,
					ExpectedErr:     "non-nullable",
					ExpectedErrCode: "23502",
				},
				{
					Query:    `SELECT * FROM u7;`,
					Expected: []sql.Row{{1, "alpha", 1}},
				},
				{
					Query:    `INSERT INTO u7 VALUES (1, 'beta', 2) ON CONFLICT (id) DO UPDATE SET v = EXCLUDED.v, n = NULL;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT * FROM u7;`,
					Expected: []sql.Row{{1, "beta", nil}},
				},
			},
		},
		{
			Name: "INSERT ... SELECT with the same function in multiple columns",
			SetUpScript: []string{
				`CREATE TABLE t (i int, x text, y text);`,
				`CREATE TABLE u (i int, x uuid, y uuid, z uuid);`,
				`CREATE TABLE n (i int, x int, y numeric);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `INSERT INTO t SELECT i, upper('a' || i::text), upper('b' || i::text) FROM generate_series(1, 3) AS g(i);`,
				},
				{
					Query: `SELECT i, x, y FROM t ORDER BY i;`,
					Expected: []sql.Row{
						{1, "A1", "B1"},
						{2, "A2", "B2"},
						{3, "A3", "B3"},
					},
				},
				{
					Query: `INSERT INTO t SELECT 10, md5('a'), md5('b');`,
				},
				{
					Query: `INSERT INTO t SELECT i + 20, upper('a' || i::text), upper('b' || i::text) FROM (SELECT 1 AS i UNION ALL SELECT 2) AS g;`,
				},
				{
					Query: `WITH s AS (SELECT i FROM generate_series(1, 2) g(i)) INSERT INTO t SELECT i + 30, upper('a' || i::text), upper('b' || i::text) FROM s;`,
				},
				{
					Query: `INSERT INTO t SELECT i + 40, to_char(timestamp '2026-01-01 00:00:00', 'YYYY-MM-DD'), to_char(timestamp '2026-06-01 00:00:00', 'YYYY-MM-DD') FROM generate_series(1, 1) AS g(i);`,
				},
				{
					Query: `SELECT i, x, y FROM t WHERE i >= 10 ORDER BY i;`,
					Expected: []sql.Row{
						{10, "0cc175b9c0f1b6a831c399e269772661", "92eb5ffee6ae2fec3ad71c777531578f"},
						{21, "A1", "B1"},
						{22, "A2", "B2"},
						{31, "A1", "B1"},
						{32, "A2", "B2"},
						{41, "2026-01-01", "2026-06-01"},
					},
				},
				{
					Query: `INSERT INTO u SELECT i, md5('a' || i::text)::uuid, md5('b' || i::text)::uuid, md5('c' || i::text)::uuid FROM generate_series(1, 2) AS g(i);`,
				},
				{
					Query: `SELECT i, x, y, z FROM u ORDER BY i;`,
					Expected: []sql.Row{
						{1, "8a8bb7cd-343a-a2ad-99b7-d762030857a2", "edbab455-72c7-2a5d-9440-b40bcc0500c0", "a9f7e979-65d6-cf79-9a52-9102a973b8b9"},
						{2, "693a9fdd-4c2f-d070-0968-fba0d07ff3c0", "fbfba2e4-5c20-45dc-5cab-22a5afe83d9d", "9ab62b5e-f34a-9854-38bf-df7ee0102229"},
					},
				},
				{
					Query: `INSERT INTO n SELECT i, abs(i - 10), round(i * 2.5, 1) FROM generate_series(1, 2) AS g(i);`,
				},
				{
					Query: `INSERT INTO n SELECT i, abs(i - 10), abs(i - 20) FROM generate_series(3, 3) AS g(i);`,
				},
				{
					Query: `SELECT i, x, y FROM n ORDER BY i;`,
					Expected: []sql.Row{
						{1, 9, Numeric("2.5")},
						{2, 8, Numeric("5.0")},
						{3, 7, Numeric("17")},
					},
				},
			},
		},
	})
}
