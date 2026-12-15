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

func TestCallNamedArguments(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			// https://github.com/dolthub/doltgresql/issues/3978
			Name: "named notation with plpgsql procedure",
			SetUpScript: []string{
				`CREATE TABLE organizations (id SERIAL PRIMARY KEY, type VARCHAR, name VARCHAR, url VARCHAR);`,
				`CREATE TABLE organization_locations (organization_id INT, subdivision_code VARCHAR);`,
				`CREATE PROCEDURE add_organization(p_type VARCHAR, p_name VARCHAR, p_url VARCHAR, p_subdivision_codes VARCHAR[]) AS $$
DECLARE
	v_id INT;
BEGIN
	IF p_type IS NULL OR p_type = 'organization' OR p_type = 'team' THEN
		INSERT INTO organizations (type, name, url) VALUES (COALESCE(p_type, 'organization'), p_name, p_url) RETURNING id INTO v_id;
	ELSE
		RAISE EXCEPTION 'unknown organization type: %', p_type;
	END IF;
	INSERT INTO organization_locations SELECT v_id, unnest(p_subdivision_codes);
END;
$$ LANGUAGE plpgsql;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `CALL add_organization('team', 'Positional', 'https://positional.com', ARRAY['US-MN']);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CALL add_organization(p_type => 'team', p_name => 'Named', p_url => 'https://named.com', p_subdivision_codes => ARRAY['US-WI', 'US-IA']);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CALL add_organization(p_subdivision_codes => ARRAY['US-ND'], p_url => 'https://reordered.com', p_name => 'Reordered', p_type => 'organization');`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CALL add_organization(NULL, 'Mixed', p_subdivision_codes => ARRAY['US-SD'], p_url => 'https://mixed.com');`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CALL add_organization(p_type := 'team', p_name := 'ColonEquals', p_url := 'https://colonequals.com', p_subdivision_codes := ARRAY['US-MT']);`,
					Expected: []sql.Row{},
				},
				{
					Query: `SELECT o.id, o.type, o.name, o.url, l.subdivision_code FROM organizations o JOIN organization_locations l ON o.id = l.organization_id ORDER BY o.id, l.subdivision_code;`,
					Expected: []sql.Row{
						{1, "team", "Positional", "https://positional.com", "US-MN"},
						{2, "team", "Named", "https://named.com", "US-IA"},
						{2, "team", "Named", "https://named.com", "US-WI"},
						{3, "organization", "Reordered", "https://reordered.com", "US-ND"},
						{4, "organization", "Mixed", "https://mixed.com", "US-SD"},
						{5, "team", "ColonEquals", "https://colonequals.com", "US-MT"},
					},
				},
				{
					Query:       `CALL add_organization(p_type => 'other', p_name => 'Bad', p_url => 'https://bad.com', p_subdivision_codes => ARRAY['US-MN']);`,
					ExpectedErr: "unknown organization type: other",
				},
				{
					Query:       `CALL add_organization(p_type => 'team', p_name => 'Missing', p_url => 'https://missing.com');`,
					ExpectedErr: "does not exist",
				},
				{
					Query:       `CALL add_organization(p_type => 'team', p_name => 'Unknown', p_url => 'https://unknown.com', p_codes => ARRAY['US-MN']);`,
					ExpectedErr: "does not exist",
				},
				{
					Query:       `CALL add_organization(p_type => 'team', p_type => 'team', p_url => 'https://dup.com', p_subdivision_codes => ARRAY['US-MN']);`,
					ExpectedErr: `argument name "p_type" used more than once`,
				},
				{
					Query:       `CALL add_organization(p_type => 'team', 'Positional', 'https://positional.com', ARRAY['US-MN']);`,
					ExpectedErr: "positional argument cannot follow named argument",
				},
				{
					Query:       `CALL add_organization('team', p_type => 'team', p_url => 'https://positional.com', p_subdivision_codes => ARRAY['US-MN']);`,
					ExpectedErr: "does not exist",
				},
			},
		},
		{
			Name: "named notation with defaults and sql procedure",
			SetUpScript: []string{
				`CREATE TABLE test (a INT4, b INT4, c TEXT);`,
				`CREATE PROCEDURE insert_test(a INT4, b INT4 DEFAULT 20, c TEXT DEFAULT 'default') LANGUAGE SQL AS $$
					INSERT INTO test VALUES (a, b, c);
				$$;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `CALL insert_test(a => 1);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CALL insert_test(c => 'two', a => 2);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CALL insert_test(3, c => 'three');`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CALL insert_test(b => 44, a => 4, c => 'four');`,
					Expected: []sql.Row{},
				},
				{
					Query: `SELECT * FROM test ORDER BY a;`,
					Expected: []sql.Row{
						{1, 20, "default"},
						{2, 20, "two"},
						{3, 20, "three"},
						{4, 44, "four"},
					},
				},
				{
					Query:       `CALL insert_test(b => 5);`,
					ExpectedErr: "does not exist",
				},
			},
		},
		{
			Name: "named notation with overloaded procedures",
			SetUpScript: []string{
				`CREATE TABLE test (v TEXT);`,
				`CREATE PROCEDURE overloaded(x INT4) LANGUAGE SQL AS $$ INSERT INTO test VALUES ('x int'); $$;`,
				`CREATE PROCEDURE overloaded(y INT4, z TEXT DEFAULT 'z') LANGUAGE SQL AS $$ INSERT INTO test VALUES ('y int ' || z); $$;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `CALL overloaded(y => 1);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CALL overloaded(x => 1);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CALL overloaded(z => 'zz', y => 1);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT * FROM test ORDER BY v;`,
					Expected: []sql.Row{{"x int"}, {"y int z"}, {"y int zz"}},
				},
			},
		},
		{
			Name: "named notation edge cases",
			SetUpScript: []string{
				`CREATE TABLE t (v TEXT);`,
				`CREATE PROCEDURE p(a INT4, b TEXT DEFAULT 'b') LANGUAGE SQL AS $$ INSERT INTO t VALUES (a::text || ':' || b); $$;`,
				`CREATE PROCEDURE kw(type TEXT, name TEXT, value TEXT) LANGUAGE SQL AS $$ INSERT INTO t VALUES ('kw:' || type || name || value); $$;`,
				`CREATE PROCEDURE ov(x INT4) LANGUAGE SQL AS $$ INSERT INTO t VALUES ('ov int'); $$;`,
				`CREATE PROCEDURE ov(x TEXT) LANGUAGE SQL AS $$ INSERT INTO t VALUES ('ov text'); $$;`,
				`CREATE PROCEDURE amb(x INT4, y INT4 DEFAULT 0) LANGUAGE SQL AS $$ INSERT INTO t VALUES ('amb y'); $$;`,
				`CREATE PROCEDURE amb(x INT4, z TEXT DEFAULT 'z') LANGUAGE SQL AS $$ INSERT INTO t VALUES ('amb z'); $$;`,
				`CREATE PROCEDURE io(INOUT x INT4, y INT4) LANGUAGE plpgsql AS $$ BEGIN x := x + y; END; $$;`,
				`CREATE PROCEDURE outer_p() LANGUAGE plpgsql AS $$ BEGIN CALL p(b => 'nested', a => 9); END; $$;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `CALL p(A => 1);`,
					Expected: []sql.Row{},
				},
				{
					Query:       `CALL p("A" => 1);`,
					ExpectedErr: "does not exist",
				},
				{
					Query:    `CALL public.p(a => 2);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CALL p(a=>3,b=>'nospace');`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CALL p(a => 1 + 3, b => 'expr' || '!');`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CALL kw(value => 'v', type => 't', name => 'n');`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CALL ov(x => 1);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CALL ov(x => 'a');`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CALL amb(x => 1, z => 'zz');`,
					Expected: []sql.Row{},
				},
				{
					Query:       `CALL amb(x => 1);`,
					ExpectedErr: "is not unique",
				},
				{
					Query:    `CALL io(y => 2, x => 40);`,
					Expected: []sql.Row{{42}},
				},
				{
					Query:    `CALL outer_p();`,
					Expected: []sql.Row{},
				},
				{
					Query:       `CALL p(1, 'b', b => 'c');`,
					ExpectedErr: "does not exist",
				},
				{
					Query:       `CALL p(1, 'b', 'c');`,
					ExpectedErr: "does not exist",
				},
				{
					Query: `SELECT * FROM t ORDER BY v;`,
					Expected: []sql.Row{
						{"1:b"}, {"2:b"}, {"3:nospace"}, {"4:expr!"}, {"9:nested"},
						{"amb z"}, {"kw:tnv"}, {"ov int"}, {"ov text"},
					},
				},
			},
		},
		{
			Name: "named notation ranks overloads with different parameter orders",
			SetUpScript: []string{
				`CREATE TABLE t (id SERIAL PRIMARY KEY, v TEXT);`,
				`CREATE PROCEDURE p(a INT4, b INT4) LANGUAGE SQL AS $$ INSERT INTO t (v) VALUES ('p int ' || a::text || ' ' || b::text); $$;`,
				`CREATE PROCEDURE p(b INT8, a INT8) LANGUAGE SQL AS $$ INSERT INTO t (v) VALUES ('p bigint ' || a::text || ' ' || b::text); $$;`,
				// Same as above, but declared in the opposite order
				`CREATE PROCEDURE q(b INT8, a INT8) LANGUAGE SQL AS $$ INSERT INTO t (v) VALUES ('q bigint ' || a::text || ' ' || b::text); $$;`,
				`CREATE PROCEDURE q(a INT4, b INT4) LANGUAGE SQL AS $$ INSERT INTO t (v) VALUES ('q int ' || a::text || ' ' || b::text); $$;`,
				// Parameters that use their defaults do not affect which overload is chosen
				`CREATE PROCEDURE d(a INT4, x INT4 DEFAULT 7) LANGUAGE SQL AS $$ INSERT INTO t (v) VALUES ('d int ' || a::text || ' ' || x::text); $$;`,
				`CREATE PROCEDURE d(y TEXT DEFAULT 'y', a INT8 DEFAULT 0) LANGUAGE SQL AS $$ INSERT INTO t (v) VALUES ('d bigint ' || a::text || ' ' || y); $$;`,
				// Each overload is an exact match for one of the arguments
				`CREATE PROCEDURE tie(a INT4, b INT8) LANGUAGE SQL AS $$ INSERT INTO t (v) VALUES ('tie 1'); $$;`,
				`CREATE PROCEDURE tie(b INT4, c TEXT DEFAULT 'c', a INT8 DEFAULT 0) LANGUAGE SQL AS $$ INSERT INTO t (v) VALUES ('tie 2'); $$;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `CALL p(a => 1::int, b => 2::int);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CALL p(b => 4::int, a => 3::int);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CALL p(a => 5::bigint, b => 6::bigint);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CALL p(a => 7::bigint, b => 8::int);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CALL q(a => 1::int, b => 2::int);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CALL d(a => 1::int);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CALL d(a => 2::bigint);`,
					Expected: []sql.Row{},
				},
				{
					Query:       `CALL tie(a => 1::int, b => 2::int);`,
					ExpectedErr: "procedure tie(a => integer, b => integer) is not unique",
				},
				{
					Query:       `CALL p(a => true, b => false);`,
					ExpectedErr: "procedure p(a => boolean, b => boolean) does not exist",
				},
				{
					Query: `SELECT v FROM t ORDER BY id;`,
					Expected: []sql.Row{
						{"p int 1 2"}, {"p int 3 4"}, {"p bigint 5 6"}, {"p bigint 7 8"},
						{"q int 1 2"}, {"d int 1 7"}, {"d bigint 2 y"},
					},
				},
			},
		},
		{
			Name: "CALL with placeholders for OUT parameters",
			SetUpScript: []string{
				`CREATE PROCEDURE p(x INT4, OUT answer INT4) LANGUAGE plpgsql AS $$ BEGIN answer := x + 1; END; $$;`,
				`CREATE PROCEDURE lead(OUT answer INT4, x INT4) LANGUAGE plpgsql AS $$ BEGIN answer := COALESCE(answer, 0) + x + 1; END; $$;`,
				`CREATE PROCEDURE s(x INT4, OUT answer INT4) LANGUAGE SQL AS $$ SELECT x + 1; $$;`,
				`CREATE PROCEDURE m(x INT4, OUT a INT4, INOUT b TEXT, OUT c TEXT) LANGUAGE plpgsql AS $$ BEGIN a := x; b := b || '!'; c := 'c'; END; $$;`,
				`CREATE PROCEDURE only_out(OUT answer INT4) LANGUAGE plpgsql AS $$ BEGIN answer := 3; END; $$;`,
				`CREATE PROCEDURE df(x INT4, OUT answer INT4, y INT4 DEFAULT 5) LANGUAGE plpgsql AS $$ BEGIN answer := x + y; END; $$;`,
				`CREATE PROCEDURE df(OUT answer INT4, x INT4 DEFAULT 5) LANGUAGE plpgsql AS $$ BEGIN answer := x; END; $$;`,
				`CREATE PROCEDURE ov(x INT4, OUT a INT4) LANGUAGE plpgsql AS $$ BEGIN a := 1; END; $$;`,
				`CREATE PROCEDURE ov(x INT8, OUT a TEXT) LANGUAGE plpgsql AS $$ BEGIN a := 'big'; END; $$;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `CALL p(41, NULL);`,
					Expected: []sql.Row{{42}},
				},
				{
					Query:    `CALL p(answer => NULL, x => 41);`,
					Expected: []sql.Row{{42}},
				},
				{
					Query:    `CALL p(41, answer => NULL);`,
					Expected: []sql.Row{{42}},
				},
				{
					Query:    `CALL p($1::int, $2);`,
					BindVars: []any{41, nil},
					Expected: []sql.Row{{42}},
				},
				{ // Placeholders are never evaluated
					Query:    `CALL p(41, 1/0);`,
					Expected: []sql.Row{{42}},
				},
				{
					Query:    `CALL lead(100, 41);`,
					Expected: []sql.Row{{42}},
				},
				{
					Query:    `CALL s(41, NULL);`,
					Expected: []sql.Row{{42}},
				},
				{
					Query:    `CALL s(answer => NULL, x => 41);`,
					Expected: []sql.Row{{42}},
				},
				{
					Query:    `CALL m(1, NULL, 'b', NULL);`,
					Expected: []sql.Row{{1, "b!", "c"}},
				},
				{
					Query:    `CALL m(c => NULL, b => 'b', a => NULL, x => 1);`,
					Expected: []sql.Row{{1, "b!", "c"}},
				},
				{
					Query:    `CALL only_out(NULL);`,
					Expected: []sql.Row{{3}},
				},
				{
					Query:    `CALL df(x => 1, answer => NULL, y => 3);`,
					Expected: []sql.Row{{4}},
				},
				{
					Query:    `CALL df(NULL);`,
					Expected: []sql.Row{{5}},
				},
				{
					Query:    `CALL ov(1, NULL);`,
					Expected: []sql.Row{{1}},
				},
				{
					Query:    `CALL ov(1, NULL::text);`,
					Expected: []sql.Row{{"big"}},
				},
				{
					Query:    `CALL ov(a => NULL, x => 1::bigint);`,
					Expected: []sql.Row{{"big"}},
				},
				{
					Query:       `CALL df(1, NULL);`,
					ExpectedErr: `is not unique`,
				},
				{
					Query:       `CALL p(41);`,
					ExpectedErr: `procedure p(integer) does not exist`,
				},
				{
					Query:       `CALL p(x => 41);`,
					ExpectedErr: `procedure p(x => integer) does not exist`,
				},
				{
					Query:       `CALL only_out();`,
					ExpectedErr: `procedure only_out() does not exist`,
				},
				{
					Query:       `CALL p(41, 'abc'::text);`,
					ExpectedErr: `procedure p(integer, text) does not exist`,
				},
			},
		},
		{
			Name: "named notation is not yet supported for function calls",
			SetUpScript: []string{
				`CREATE FUNCTION add_one(x INT4) RETURNS INT4 LANGUAGE SQL AS $$ SELECT x + 1; $$;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       `SELECT add_one(x => 1);`,
					ExpectedErr: "named argument notation is not yet supported",
				},
			},
		},
	})
}
