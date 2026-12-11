package _go

import (
	"testing"

	"github.com/dolthub/go-mysql-server/sql"

	"github.com/dolthub/doltgresql/core/id"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

func TestInfoSchemaRevisionDb(t *testing.T) {
	RunScripts(t, InfoSchemaRevisionDbScripts)
}

var InfoSchemaRevisionDbScripts = []ScriptTest{
	{
		Name: "info_schema changes with dolt_checkout",
		SetUpScript: []string{
			"create table t (a int primary key, b int);",
			"select dolt_commit('-Am', 'creating table t');",
			"select dolt_branch('b2');",
			"select dolt_branch('b3');",
			"select dolt_checkout('b2');",
			"alter table t add column c int;",
			"select dolt_commit('-am', 'added column c on branch b2');",
			"select dolt_checkout('b3');",
			"alter table t add column d int;",
			"select dolt_commit('-am', 'added column d on branch b3');",
			"select dolt_checkout('main');",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "select active_branch();",
				Expected: []sql.Row{{"main"}},
			},
			{
				Query:    "select column_name from information_schema.columns where table_catalog = 'postgres' and table_name = 't' order by 1;",
				Expected: []sql.Row{{"a"}, {"b"}},
			},
			{
				Query:            "select dolt_checkout('b2');",
				SkipResultsCheck: true,
			},
			{
				Query:    "select active_branch();",
				Expected: []sql.Row{{"b2"}},
			},
			{
				Query:    "select column_name from information_schema.columns where table_catalog = 'postgres' and table_name = 't' order by 1;",
				Expected: []sql.Row{{"a"}, {"b"}, {"c"}},
			},
			{
				Query:            "select dolt_checkout('b3');",
				SkipResultsCheck: true,
			},
			{
				Query:    "select active_branch();",
				Expected: []sql.Row{{"b3"}},
			},
			{
				Query:    "select column_name from information_schema.columns where table_catalog = 'postgres' and table_name = 't' order by 1;",
				Expected: []sql.Row{{"a"}, {"b"}, {"d"}},
			},
		},
	},
	{
		Name: "info_schema with detached HEAD",
		SetUpScript: []string{
			"create table t (a int primary key, b int);",
			"select dolt_commit('-Am', 'creating table t');",
			"select dolt_branch('b2');",
			"select dolt_branch('b3');",
			"select dolt_checkout('b2');",
			"alter table t add column c int;",
			"select dolt_commit('-am', 'added column c on branch b2');",
			"select dolt_tag('t2')",
			"select dolt_checkout('b3');",
			"alter table t add column d int;",
			"select dolt_commit('-am', 'added column d on branch b3');",
			"select dolt_tag('t3')",
			"select dolt_checkout('main');",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "select active_branch();",
				Expected: []sql.Row{{"main"}},
			},
			{
				Query:    "select column_name from information_schema.columns where table_catalog = 'postgres' and table_name = 't' order by 1;",
				Expected: []sql.Row{{"a"}, {"b"}},
			},
			{
				Query:            "use postgres/t2;",
				SkipResultsCheck: true,
			},
			{
				Query:    "select active_branch();",
				Expected: []sql.Row{{nil}},
			},
			{
				Query:    "select column_name from information_schema.columns where table_catalog = 'postgres/t2' and table_name = 't' order by 1;",
				Expected: []sql.Row{{"a"}, {"b"}, {"c"}},
			},
			{
				Query:            "use postgres/t3;",
				SkipResultsCheck: true,
			},
			{
				Query:    "select active_branch();",
				Expected: []sql.Row{{nil}},
			},
			{
				Query:    "select column_name from information_schema.columns where table_catalog = 'postgres/t3' and table_name = 't' order by 1;",
				Expected: []sql.Row{{"a"}, {"b"}, {"d"}},
			},
			{
				Query:    "select relname from pg_class where oid = 't'::regclass;",
				Expected: []sql.Row{{"t"}},
			},
		},
	},
	{
		Name: "check_constraints catalog is the revision database name",
		SetUpScript: []string{
			"create table t (a int primary key, b int, constraint t_b_chk check (b > 0));",
		},
		Assertions: []ScriptTestAssertion{
			{
				Query:    "select constraint_catalog from information_schema.check_constraints where constraint_name = 't_b_chk';",
				Expected: []sql.Row{{"postgres"}},
			},
			{
				Query:            `use "postgres/main";`,
				SkipResultsCheck: true,
			},
			{
				Query:    "select constraint_catalog from information_schema.check_constraints where constraint_name = 't_b_chk';",
				Expected: []sql.Row{{"postgres/main"}},
			},
		},
	},
}

func TestInfoSchemaPgCharMaxLength(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "information_schema._pg_char_max_length",
			Assertions: []ScriptTestAssertion{
				{
					// Issue #3495: varchar(10) has OID 1043 and typmod 14.
					Query:            `SELECT information_schema._pg_char_max_length(1043::oid, 14);`,
					Expected:         []sql.Row{{10}},
					ExpectedColNames: []string{"_pg_char_max_length"},
					ExpectedColTypes: []id.Type{pgtypes.Int32.ID},
				},
				{
					Query:    `SELECT information_schema._pg_char_max_length(1042::oid, 14);`,
					Expected: []sql.Row{{10}},
				},
				{
					Query:    `SELECT information_schema._pg_char_max_length(1560::oid, 10);`,
					Expected: []sql.Row{{10}},
				},
				{
					Query:    `SELECT information_schema._pg_char_max_length(1562::oid, 10);`,
					Expected: []sql.Row{{10}},
				},
				{
					Query: `SELECT information_schema._pg_char_max_length(1042::oid, -1),
						information_schema._pg_char_max_length(1043::oid, -1),
						information_schema._pg_char_max_length(1560::oid, -1),
						information_schema._pg_char_max_length(1562::oid, -1);`,
					Expected: []sql.Row{{nil, nil, nil, nil}},
				},
				{
					Query:    `SELECT information_schema._pg_char_max_length(NULL::oid, 14);`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT information_schema._pg_char_max_length(1043::oid, NULL::integer);`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT information_schema._pg_char_max_length(NULL::oid, NULL::integer);`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT information_schema._pg_char_max_length(NULL, NULL);`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query: `SELECT information_schema._pg_char_max_length(25::oid, 14),
						information_schema._pg_char_max_length(23::oid, 14),
						information_schema._pg_char_max_length(18::oid, 14),
						information_schema._pg_char_max_length(19::oid, 14),
						information_schema._pg_char_max_length(1015::oid, 14),
						information_schema._pg_char_max_length(0::oid, 14),
						information_schema._pg_char_max_length(999999::oid, 14);`,
					Expected: []sql.Row{{nil, nil, nil, nil, nil, nil, nil}},
				},
				{
					// Only -1 is a sentinel; other modifiers are used without validation.
					Query: `SELECT information_schema._pg_char_max_length(1042::oid, 0),
						information_schema._pg_char_max_length(1043::oid, 4),
						information_schema._pg_char_max_length(1043::oid, -2),
						information_schema._pg_char_max_length(1560::oid, 0),
						information_schema._pg_char_max_length(1562::oid, -2);`,
					Expected: []sql.Row{{-4, 0, -6, 0, -2}},
				},
				{
					Query: `SELECT information_schema._pg_char_max_length(1043::oid, 2147483647),
						information_schema._pg_char_max_length(1042::oid, '-2147483644'::integer),
						information_schema._pg_char_max_length(1560::oid, '-2147483648'::integer),
						information_schema._pg_char_max_length(1562::oid, 2147483647);`,
					Expected: []sql.Row{{2147483643, -2147483648, -2147483648, 2147483647}},
				},
				{
					Query:           `SELECT information_schema._pg_char_max_length(1042::oid, '-2147483648'::integer);`,
					ExpectedErr:     "integer out of range",
					ExpectedErrCode: "22003",
				},
				{
					Query:           `SELECT information_schema._pg_char_max_length(1043::oid, '-2147483645'::integer);`,
					ExpectedErr:     "integer out of range",
					ExpectedErrCode: "22003",
				},
				{
					// An unrelated OID must not evaluate the overflowing subtraction.
					Query:    `SELECT information_schema._pg_char_max_length(25::oid, '-2147483648'::integer);`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT information_schema._pg_char_max_length('varchar'::regtype::oid, 14);`,
					Expected: []sql.Row{{10}},
				},
				{
					Query:    `SELECT information_schema._pg_char_max_length($1::oid, $2::integer);`,
					BindVars: []any{uint32(1043), int32(14)},
					Expected: []sql.Row{{10}},
				},
			},
		},
		{
			Name: "information_schema._pg_char_max_length with catalog inputs",
			SetUpScript: []string{
				`CREATE DOMAIN char_max_length_domain AS varchar(10);`,
				`CREATE TABLE char_max_length_columns (
					id integer PRIMARY KEY, c char(10), v varchar(10), txt text,
					default_c character, unlimited_v varchar, b bit(10), vb bit varying(10),
					unlimited_vb bit varying, internal_c "char", va varchar(10)[], d char_max_length_domain
				);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT a.attname, information_schema._pg_char_max_length(a.atttypid, a.atttypmod)
						FROM pg_attribute a
						WHERE a.attrelid = 'char_max_length_columns'::regclass AND a.attnum > 0
						ORDER BY a.attnum;`,
					Expected: []sql.Row{
						{"id", nil}, {"c", 10}, {"v", 10}, {"txt", nil},
						{"default_c", 1}, {"unlimited_v", nil}, {"b", 10}, {"vb", 10},
						{"unlimited_vb", nil}, {"internal_c", nil}, {"va", nil}, {"d", nil},
					},
				},
			},
		},
	})
}

func TestInfoSchemaPgTrueTypID(t *testing.T) {
	// PostgreSQL defines this helper in src/backend/catalog/information_schema.sql:
	// https://github.com/postgres/postgres/blob/REL_15_STABLE/src/backend/catalog/information_schema.sql
	RunScripts(t, []ScriptTest{
		{
			Name: "information_schema._pg_truetypid catalog reproduction",
			Assertions: []ScriptTestAssertion{
				{
					// Issue #3496: pg_class.relname has the name type, whose OID is 19.
					Query: `SELECT information_schema._pg_truetypid(a.*, t.*)
						FROM pg_catalog.pg_attribute a
						JOIN pg_catalog.pg_type t ON a.atttypid = t.oid
						WHERE a.attrelid = 'pg_catalog.pg_class'::regclass AND a.attname = 'relname';`,
					Expected:         []sql.Row{{19}},
					ExpectedColTypes: []id.Type{pgtypes.Oid.ID},
				},
				{
					Query: `SELECT information_schema._pg_truetypid(pg_attribute.*, pg_type.*)
						FROM pg_catalog.pg_attribute
						JOIN pg_catalog.pg_type ON pg_attribute.atttypid = pg_type.oid
						WHERE pg_attribute.attrelid = 'pg_catalog.pg_class'::regclass AND pg_attribute.attname = 'relname';`,
					Expected: []sql.Row{{19}},
				},
				{
					Query:       `SELECT information_schema._pg_truetypid(23::oid, 23::oid);`,
					ExpectedErr: `function _pg_truetypid(oid, oid) does not exist`,
				},
				{
					Query: `SELECT information_schema._pg_truetypid(t.*, a.*)
						FROM pg_catalog.pg_attribute a CROSS JOIN pg_catalog.pg_type t;`,
					ExpectedErr: `function _pg_truetypid(pg_type, pg_attribute) does not exist`,
				},
				{
					Query:    `SELECT information_schema._pg_truetypid(NULL::pg_catalog.pg_attribute, NULL::pg_catalog.pg_type);`,
					Expected: []sql.Row{{nil}},
				},
				{
					// A column takes precedence over a table alias with the same name.
					Query:    `SELECT length(typname) FROM pg_catalog.pg_type typname WHERE oid = 23::oid;`,
					Expected: []sql.Row{{4}},
				},
			},
		},
		{
			Name: "information_schema._pg_truetypid types and domains",
			SetUpScript: []string{
				`CREATE TYPE truetypid_mood AS ENUM ('sad', 'happy');`,
				`CREATE DOMAIN truetypid_integer_domain AS integer;`,
				`CREATE DOMAIN truetypid_varchar_domain AS varchar(10);`,
				`CREATE DOMAIN truetypid_array_domain AS integer[];`,
				`CREATE DOMAIN truetypid_nested_domain AS truetypid_varchar_domain;`,
				`CREATE TABLE truetypid_columns (
					id integer PRIMARY KEY, c char(10), v varchar(10), txt text,
					b bit(10), vb bit varying(10), va varchar(10)[], internal_c "char",
					mood truetypid_mood, di truetypid_integer_domain, dv truetypid_varchar_domain,
					da truetypid_array_domain, dn truetypid_nested_domain, ad truetypid_integer_domain[]
				);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT a.attname, information_schema._pg_truetypid(a.*, t.*)
						FROM pg_catalog.pg_attribute a
						JOIN pg_catalog.pg_type t ON a.atttypid = t.oid
						WHERE a.attrelid = 'truetypid_columns'::regclass AND a.attnum BETWEEN 1 AND 8
						ORDER BY a.attnum;`,
					Expected: []sql.Row{
						{"id", 23}, {"c", 1042}, {"v", 1043}, {"txt", 25},
						{"b", 1560}, {"vb", 1562}, {"va", 1015}, {"internal_c", 18},
					},
				},
				{
					Query: `SELECT information_schema._pg_truetypid(a.*, t.*) = t.oid
						FROM pg_catalog.pg_attribute a
						JOIN pg_catalog.pg_type t ON a.atttypid = t.oid
						WHERE a.attrelid = 'truetypid_columns'::regclass AND a.attname = 'mood';`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Query: `SELECT a.attname, information_schema._pg_truetypid(a.*, t.*)
						FROM pg_catalog.pg_attribute a
						JOIN pg_catalog.pg_type t ON a.atttypid = t.oid
						WHERE a.attrelid = 'truetypid_columns'::regclass AND a.attname IN ('di', 'dv', 'da')
						ORDER BY a.attnum;`,
					Expected: []sql.Row{{"di", 23}, {"dv", 1043}, {"da", 1007}},
				},
				{
					// The helper unwraps one domain level, not every domain in the chain.
					Query: `SELECT information_schema._pg_truetypid(a.*, t.*) = (SELECT oid FROM pg_catalog.pg_type WHERE typname = 'truetypid_varchar_domain')
						FROM pg_catalog.pg_attribute a
						JOIN pg_catalog.pg_type t ON a.atttypid = t.oid
						WHERE a.attrelid = 'truetypid_columns'::regclass AND a.attname = 'dn';`,
					Expected: []sql.Row{{"t"}},
				},
				{
					// An array of domains is an array type, not a domain to unwrap.
					Query: `SELECT information_schema._pg_truetypid(a.*, t.*) = a.atttypid
						FROM pg_catalog.pg_attribute a
						JOIN pg_catalog.pg_type t ON a.atttypid = t.oid
						WHERE a.attrelid = 'truetypid_columns'::regclass AND a.attname = 'ad';`,
					Expected: []sql.Row{{"t"}},
				},
				{
					// PostgreSQL also accepts whole-row references without the star.
					Query: `SELECT information_schema._pg_truetypid(a, t)
						FROM pg_catalog.pg_attribute a
						JOIN pg_catalog.pg_type t ON a.atttypid = t.oid
						WHERE a.attrelid = 'truetypid_columns'::regclass AND a.attname = 'dv';`,
					Expected: []sql.Row{{1043}},
				},
				{
					// For a non-domain type row, return the attribute's type, not t.oid or t.typbasetype.
					Query: `SELECT information_schema._pg_truetypid(a.*, t.*)
						FROM pg_catalog.pg_attribute a CROSS JOIN pg_catalog.pg_type t
						WHERE a.attrelid = 'truetypid_columns'::regclass AND a.attname = 'id'
						AND t.oid = 1043::oid;`,
					Expected: []sql.Row{{23}},
				},
				{
					// The supplied type row determines the domain branch, even if the attribute differs.
					Query: `SELECT information_schema._pg_truetypid(a.*, t.*)
						FROM pg_catalog.pg_attribute a CROSS JOIN pg_catalog.pg_type t
						WHERE a.attrelid = 'truetypid_columns'::regclass AND a.attname = 'id'
						AND t.oid = (SELECT oid FROM pg_catalog.pg_type WHERE typname = 'truetypid_varchar_domain');`,
					Expected: []sql.Row{{1043}},
				},
				{
					Query: `SELECT information_schema._pg_truetypid(NULL, t.*)
						FROM pg_catalog.pg_type t WHERE t.oid = 23::oid;`,
					Expected: []sql.Row{{nil}},
				},
				{
					// STRICT applies even when the domain branch would not otherwise read the attribute.
					Query: `SELECT information_schema._pg_truetypid(NULL, t.*)
						FROM pg_catalog.pg_type t WHERE t.oid = (SELECT oid FROM pg_catalog.pg_type WHERE typname = 'truetypid_varchar_domain');`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query: `SELECT information_schema._pg_truetypid(a.*, NULL)
						FROM pg_catalog.pg_attribute a
						WHERE a.attrelid = 'truetypid_columns'::regclass AND a.attname = 'id';`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query:    `SELECT information_schema._pg_truetypid(NULL, NULL);`,
					Expected: []sql.Row{{nil}},
				},
				{
					// An absent attribute row is NULL even if the domain branch only reads t.
					Query: `SELECT information_schema._pg_truetypid(a.*, t.*)
						FROM pg_catalog.pg_type t LEFT JOIN pg_catalog.pg_attribute a ON false
						WHERE t.typname = 'truetypid_varchar_domain';`,
					Expected: []sql.Row{{nil}},
				},
				{
					Query: `SELECT information_schema._pg_truetypid(a.*, t.*)
						FROM pg_catalog.pg_attribute a LEFT JOIN pg_catalog.pg_type t ON false
						WHERE a.attrelid = 'truetypid_columns'::regclass AND a.attname = 'id';`,
					Expected: []sql.Row{{nil}},
				},
			},
		},
	})
}

func TestInfoSchemaColumns(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "information_schema.columns",
			SetUpScript: []string{
				"create table test_table (id int primary key, col1 varchar(255));",
				"create view test_view as select * from test_table;",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT DISTINCT table_schema FROM information_schema.columns ORDER BY table_schema;`,
					Expected: []sql.Row{
						{"information_schema"}, {"pg_catalog"}, {"public"},
					},
				},
				{
					Query: `SELECT table_catalog, table_schema, table_name, column_name FROM information_schema.columns WHERE table_schema='public' ORDER BY table_name;`,
					Expected: []sql.Row{
						{"postgres", "public", "test_table", "id"},
						{"postgres", "public", "test_table", "col1"},
						{"postgres", "public", "test_view", ""},
					},
				},
				{
					Query: `SELECT 
						columns.column_name, 
						pg_catalog.col_description(('"' || table_catalog || '"."' || table_schema || '"."' || table_name || '"')::regclass::oid, ordinal_position) AS description, 
						('"' || "udt_schema" || '"."' || "udt_name" || '"')::"regtype" AS "regtype", 
						pg_catalog.format_type("col_attr"."atttypid", "col_attr"."atttypmod") AS "format_type" 
						FROM "information_schema"."columns" 
						LEFT JOIN "pg_catalog"."pg_attribute" AS "col_attr" 
						ON "col_attr"."attname" = "columns"."column_name" AND "col_attr"."attrelid" = ( 
							SELECT "cls"."oid" FROM "pg_catalog"."pg_class" AS "cls" 
							LEFT JOIN "pg_catalog"."pg_namespace" AS "ns" ON "ns"."oid" = "cls"."relnamespace" 
							WHERE "cls"."relname" = "columns"."table_name" AND "ns"."nspname" = "columns"."table_schema" 
						) WHERE ("table_schema" = 'public' AND "table_name" = 'test_table');`,
					Expected: []sql.Row{
						{"id", nil, "integer", "integer"},
						{"col1", nil, "character varying", "character varying(255)"},
					},
				},
				{
					Query:    `CREATE SCHEMA test_schema;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SET SEARCH_PATH TO test_schema;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CREATE TABLE test_table2 (id2 INT);`,
					Expected: []sql.Row{},
				},
				{
					Query: `SELECT DISTINCT table_schema FROM information_schema.columns order by table_schema;`,
					Expected: []sql.Row{
						{"information_schema"}, {"pg_catalog"}, {"public"}, {"test_schema"},
					},
				},
				{
					Query: `SELECT table_catalog, table_schema, table_name, column_name FROM information_schema.columns WHERE table_schema='test_schema';`,
					Expected: []sql.Row{
						{"postgres", "test_schema", "test_table2", "id2"},
					},
				},
				{
					Query: "SELECT * FROM information_schema.columns WHERE table_name='test_table';",
					Expected: []sql.Row{
						{"postgres", "public", "test_table", "id", 1, nil, "NO", "integer", nil, nil, 32, 2, 0, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, "postgres", "pg_catalog", "int4", nil, nil, nil, nil, nil, "NO", "NO", nil, nil, nil, nil, nil, "NO", "NEVER", nil, "YES"},
						{"postgres", "public", "test_table", "col1", 2, nil, "YES", "character varying", 255, 1020, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, "postgres", "pg_catalog", "varchar", nil, nil, nil, nil, nil, "NO", "NO", nil, nil, nil, nil, nil, "NO", "NEVER", nil, "YES"},
					},
				},
				{
					Skip:  true, // TODO: Don't have complete view information to fill out these rows
					Query: "SELECT * FROM information_schema.columns WHERE table_name='test_view';",
					Expected: []sql.Row{
						{"postgres", "public", "test_view", "id", 1, nil, "YES", "integer", nil, nil, 32, 2, 0, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, "postgres", "pg_catalog", "int4", nil, nil, nil, nil, 1, "NO", "NO", nil, nil, nil, nil, nil, "NO", "NEVER", nil, "YES"},
						{"postgres", "public", "test_view", "col1", 2, nil, "YES", "character varying", 255, 1020, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, "postgres", "pg_catalog", "varchar", nil, nil, nil, nil, 2, "NO", "NO", nil, nil, nil, nil, nil, "NO", "NEVER", nil, "YES"},
					},
				},
				{
					Query: `SELECT columns.table_name, columns.column_name from "information_schema"."columns" WHERE table_name='test_table';`,
					Expected: []sql.Row{
						{"test_table", "id"},
						{"test_table", "col1"},
					},
				},
				{
					Query:    `CREATE TABLE testnumtypes (id INT PRIMARY KEY, col1 SMALLINT, col2 BIGINT, col3 REAL, col4 DOUBLE PRECISION, col5 NUMERIC, col6 DECIMAL(10, 2), col7 OID, col8 XID);`,
					Expected: []sql.Row{},
				},
				{
					Query: "SELECT column_name, ordinal_position, data_type, udt_name, numeric_precision, numeric_precision_radix, numeric_scale FROM information_schema.columns WHERE table_name='testnumtypes' ORDER BY ordinal_position ASC;",
					Expected: []sql.Row{
						{"id", 1, "integer", "int4", 32, 2, 0},
						{"col1", 2, "smallint", "int2", 16, 2, 0},
						{"col2", 3, "bigint", "int8", 64, 2, 0},
						{"col3", 4, "real", "float4", 24, 2, nil},
						{"col4", 5, "double precision", "float8", 53, 2, nil},
						{"col5", 6, "numeric", "numeric", nil, 10, nil},
						{"col6", 7, "numeric", "numeric", 10, 10, 2},
						{"col7", 8, "oid", "oid", nil, nil, nil},
						{"col8", 9, "xid", "xid", nil, nil, nil},
					},
				},
				{
					Query:    `CREATE TABLE teststringtypes (id INT PRIMARY KEY, col1 CHAR(10), col2 VARCHAR(10), col3 TEXT, col4 "char", col5 CHARACTER, col6 VARCHAR, col7 UUID);`,
					Expected: []sql.Row{},
				},
				{
					Query: "SELECT column_name, ordinal_position, data_type, udt_name, character_maximum_length, character_octet_length FROM information_schema.columns WHERE table_name='teststringtypes' ORDER BY ordinal_position ASC;",
					Expected: []sql.Row{
						{"id", 1, "integer", "int4", nil, nil},
						{"col1", 2, "character", "bpchar", 10, 40},
						{"col2", 3, "character varying", "varchar", 10, 40},
						{"col3", 4, "text", "text", nil, 1073741824},
						{"col4", 5, `"char"`, "char", nil, nil},
						{"col5", 6, "character", "bpchar", 1, 4},
						{"col6", 7, "character varying", "varchar", nil, 1073741824},
						{"col7", 8, "uuid", "uuid", nil, nil},
					},
				},
				{
					Query:    `CREATE TABLE testtimetypes (id INT PRIMARY KEY, col1 DATE, col2 TIME, col3 TIMESTAMP, col4 TIMESTAMPTZ,  col5 TIMETZ);`,
					Expected: []sql.Row{},
				},
				{
					// TODO: Test timestamps with precision when it is implemented
					Query: "SELECT column_name, ordinal_position, data_type, datetime_precision FROM information_schema.columns WHERE table_name='testtimetypes' ORDER BY ordinal_position ASC;",
					Expected: []sql.Row{
						{"id", 1, "integer", nil},
						{"col1", 2, "date", 0},
						{"col2", 3, "time without time zone", 6},
						{"col3", 4, "timestamp without time zone", 6},
						{"col4", 5, "timestamp with time zone", 6},
						{"col5", 6, "time with time zone", 6},
					},
				},
				{
					Query:    `SELECT p.oid AS oid, p.relname AS table_name, n.nspname as table_schema FROM pg_class AS p JOIN pg_namespace AS n ON p.relnamespace=n.oid WHERE (n.nspname='public' AND p.relkind='r') AND left(relname, 5) <> 'dolt_';`,
					Expected: []sql.Row{{2957635223, "test_table", "public"}},
				},
				{
					Query:    `select col_description(2957635223, ordinal_position) as comment from information_schema.columns limit 1;`,
					Expected: []sql.Row{{nil}},
				},
			},
		},
		{
			Name: "generation_expression",
			SetUpScript: []string{
				"CREATE TABLE t3328_issue (a INT, b INT GENERATED ALWAYS AS (a + 1) STORED);",
				"INSERT INTO t3328_issue (a) VALUES (1);",
				"CREATE TABLE t3328 (a INT PRIMARY KEY, s TEXT, b INT GENERATED ALWAYS AS (a + 1) STORED, c TEXT GENERATED ALWAYS AS (upper(s)) STORED, e INT GENERATED ALWAYS AS (a) STORED, f TEXT GENERATED ALWAYS AS (s || ')') STORED);",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "SELECT a, b FROM t3328_issue;",
					Expected: []sql.Row{{1, 2}},
				},
				{
					Query:    "SELECT is_generated, generation_expression, column_default FROM information_schema.columns WHERE table_name = 't3328_issue' AND column_name = 'b';",
					Expected: []sql.Row{{"ALWAYS", `("a" + 1)`, nil}},
				},
				{
					Query: "SELECT column_name, is_generated, generation_expression, column_default FROM information_schema.columns WHERE table_name = 't3328' ORDER BY ordinal_position;",
					Expected: []sql.Row{
						{"a", "NEVER", nil, nil},
						{"s", "NEVER", nil, nil},
						{"b", "ALWAYS", `("a" + 1)`, nil},
						{"c", "ALWAYS", `(upper("s"))`, nil},
						{"e", "ALWAYS", `("a")`, nil},
						{"f", "ALWAYS", `("s" || ')')`, nil},
					},
				},
			},
		},
		{
			Name: "xml columns",
			SetUpScript: []string{
				"CREATE TABLE t3337 (id INT PRIMARY KEY, doc pg_catalog.xml, docs xml[]);",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: "SELECT column_name, data_type, udt_schema, udt_name, character_maximum_length FROM information_schema.columns WHERE table_name = 't3337' ORDER BY ordinal_position;",
					Expected: []sql.Row{
						{"id", "integer", "pg_catalog", "int4", nil},
						{"doc", "xml", "pg_catalog", "xml", nil},
						{"docs", "ARRAY", "pg_catalog", "_xml", nil},
					},
				},
			},
		},
		{
			Name: "literal column defaults",
			SetUpScript: []string{
				"CREATE TABLE t3432 (i0 INTEGER NOT NULL DEFAULT 0, b0 BIGINT NOT NULL DEFAULT 0, s42 SMALLINT NOT NULL DEFAULT 42, d15 DOUBLE PRECISION NOT NULL DEFAULT 1.5, r0 REAL NOT NULL DEFAULT 0.0, bp BIGINT NOT NULL DEFAULT (0), n NUMERIC DEFAULT 1.5, bo BOOLEAN DEFAULT true, f8i DOUBLE PRECISION DEFAULT 3, t TEXT DEFAULT 'abc', v VARCHAR(10) DEFAULT 'x', i5 INTEGER DEFAULT '5', b5 BIGINT DEFAULT '5', d DATE DEFAULT '2020-01-01', bs BOOLEAN DEFAULT 'true', q TEXT DEFAULT 'it''s', bn BIGINT DEFAULT -5, big BIGINT DEFAULT 5000000000, nn NUMERIC DEFAULT -1.5, ni NUMERIC DEFAULT 7, tn TEXT DEFAULT NULL);",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: "SELECT column_name, column_default FROM information_schema.columns WHERE table_name = 't3432' ORDER BY ordinal_position;",
					Expected: []sql.Row{
						{"i0", "0"},
						{"b0", "0"},
						{"s42", "42"},
						{"d15", "1.5"},
						{"r0", "0.0"},
						{"bp", "0"},
						{"n", "1.5"},
						{"bo", "true"},
						{"f8i", "3"},
						{"t", "'abc'::text"},
						{"v", "'x'::character varying"},
						{"i5", "5"},
						{"b5", "'5'::bigint"},
						{"d", "'2020-01-01'::date"},
						{"bs", "true"},
						{"q", "'it''s'::text"},
						{"bn", "'-5'::integer"},
						{"big", "'5000000000'::bigint"},
						{"nn", "'-1.5'::numeric"},
						{"ni", "7"},
						{"tn", nil},
					},
				},
			},
		},
		{
			Name: "cast column defaults",
			SetUpScript: []string{
				"CREATE TABLE t3432_casts (bc0 BIGINT DEFAULT CAST(0 AS BIGINT), bc1 BIGINT DEFAULT 0::bigint, bc2 INTEGER DEFAULT 0::integer, bc3 INTEGER DEFAULT CAST(7 AS BIGINT), tc TEXT DEFAULT 'a'::text, tv VARCHAR(10) DEFAULT CAST('x' AS VARCHAR(10)), nc NUMERIC DEFAULT 1.5::numeric, fc REAL DEFAULT 1.5::real, ec INTEGER DEFAULT (1 + 2)::integer, ng BIGINT DEFAULT (-5)::bigint, nt TEXT DEFAULT (-5)::text, nm NUMERIC(3,1) DEFAULT CAST(1.5 AS NUMERIC(3,1)));",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: "SELECT column_name, column_default FROM information_schema.columns WHERE table_name = 't3432_casts' ORDER BY ordinal_position;",
					Expected: []sql.Row{
						{"bc0", "(0)::bigint"},
						{"bc1", "(0)::bigint"},
						{"bc2", "0"},
						{"bc3", "(7)::bigint"},
						{"tc", "'a'::text"},
						{"tv", "'x'::character varying(10)"},
						{"nc", "1.5"},
						{"fc", "(1.5)::real"},
						{"ec", "(1 + 2)"},
						{"ng", "('-5'::integer)::bigint"},
						{"nt", "('-5'::integer)::text"},
						{"nm", "1.5::numeric(3,1)"},
					},
				},
				{
					Query:    "INSERT INTO t3432_casts (bc0) VALUES (DEFAULT);",
					Expected: []sql.Row{},
				},
				{
					Query:    "SELECT ng, nt FROM t3432_casts;",
					Expected: []sql.Row{{-5, "-5"}},
				},
			},
		},
		{
			// A function, or a relation passed to a sequence function, is shown with its schema only when it is not
			// visible on the search path, and the constants passed to a function are shown with their types.
			Name: "function calls in column defaults",
			SetUpScript: []string{
				"CREATE SCHEMA s2;",
				"CREATE FUNCTION public.myf(x int) RETURNS int AS $$ SELECT x + 1 $$ LANGUAGE sql;",
				"CREATE FUNCTION s2.g(x int) RETURNS int AS $$ SELECT x + 2 $$ LANGUAGE sql;",
				"CREATE FUNCTION public.h(x text, y date) RETURNS int AS $$ SELECT 1 $$ LANGUAGE sql;",
				"CREATE SEQUENCE public.seq;",
				"CREATE SEQUENCE s2.seq2;",
				"CREATE TABLE public.t (id serial, a int DEFAULT myf(1), b int DEFAULT s2.g(1), c text DEFAULT upper('q'), d int DEFAULT length(upper('q')) + 1, e int DEFAULT nextval('seq'), f int DEFAULT nextval('s2.seq2'), g int DEFAULT h('a', '2020-01-01'), k text DEFAULT lower(upper('q')));",
				"CREATE TABLE s2.u (id serial);",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: "SELECT table_name, column_name, column_default FROM information_schema.columns WHERE table_name IN ('t', 'u') ORDER BY table_name, ordinal_position;",
					Expected: []sql.Row{
						{"t", "id", "nextval('t_id_seq'::regclass)"},
						{"t", "a", "myf(1)"},
						{"t", "b", "s2.g(1)"},
						{"t", "c", "upper('q'::text)"},
						{"t", "d", "(length(upper('q'::text)) + 1)"},
						{"t", "e", "nextval('seq'::regclass)"},
						{"t", "f", "nextval('s2.seq2'::regclass)"},
						{"t", "g", "h('a'::text, '2020-01-01'::date)"},
						{"t", "k", "lower(upper('q'::text))"},
						{"u", "id", "nextval('s2.u_id_seq'::regclass)"},
					},
				},
				{
					Query: "SET search_path = s2, public;",
				},
				{
					Query: "SELECT table_name, column_name, column_default FROM information_schema.columns WHERE table_name IN ('t', 'u') AND column_name IN ('id', 'b', 'f') ORDER BY table_name, ordinal_position;",
					Expected: []sql.Row{
						{"t", "id", "nextval('t_id_seq'::regclass)"},
						{"t", "b", "g(1)"},
						{"t", "f", "nextval('seq2'::regclass)"},
						{"u", "id", "nextval('u_id_seq'::regclass)"},
					},
				},
				{
					Query: "SET search_path = '';",
				},
				{
					Query: "SELECT table_name, column_name, column_default FROM information_schema.columns WHERE table_name IN ('t', 'u') ORDER BY table_name, ordinal_position;",
					Expected: []sql.Row{
						{"t", "id", "nextval('public.t_id_seq'::regclass)"},
						{"t", "a", "public.myf(1)"},
						{"t", "b", "s2.g(1)"},
						{"t", "c", "upper('q'::text)"},
						{"t", "d", "(length(upper('q'::text)) + 1)"},
						{"t", "e", "nextval('public.seq'::regclass)"},
						{"t", "f", "nextval('s2.seq2'::regclass)"},
						{"t", "g", "public.h('a'::text, '2020-01-01'::date)"},
						{"t", "k", "lower(upper('q'::text))"},
						{"u", "id", "nextval('s2.u_id_seq'::regclass)"},
					},
				},
			},
		},
	})
}

func TestInfoSchemaSchemata(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name:     "information_schema.schemata",
			Database: "newdb",
			SetUpScript: []string{
				"create schema test_schema",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT catalog_name, schema_name FROM information_schema.schemata order by schema_name;`,
					Expected: []sql.Row{
						{"newdb", "dolt"},
						{"newdb", "information_schema"},
						{"newdb", "pg_catalog"},
						{"newdb", "public"},
						{"newdb", "test_schema"},
					},
				},
				{
					Query: `SELECT * FROM information_schema.schemata order by schema_name;`,
					Expected: []sql.Row{
						{"newdb", "dolt", "", nil, nil, nil, nil},
						{"newdb", "information_schema", "", nil, nil, nil, nil},
						{"newdb", "pg_catalog", "", nil, nil, nil, nil},
						{"newdb", "public", "", nil, nil, nil, nil},
						{"newdb", "test_schema", "", nil, nil, nil, nil},
					},
				},
			},
		},
	})
}

func TestInfoSchemaTables(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "information_schema.tables",
			SetUpScript: []string{
				"create table test_table (id int)",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT * FROM information_schema.tables WHERE table_name='test_table';`,
					Expected: []sql.Row{
						{"postgres", "public", "test_table", "BASE TABLE", nil, nil, nil, nil, nil, "YES", "NO", nil},
					},
				},
				{
					Query: `SELECT DISTINCT table_schema FROM information_schema.tables order by table_schema;`,
					Expected: []sql.Row{
						{"information_schema"}, {"pg_catalog"}, {"public"},
					},
				},
				{
					Query: `SELECT table_catalog, table_schema FROM information_schema.tables group by table_catalog, table_schema order by table_schema;`,
					Expected: []sql.Row{
						{"postgres", "information_schema"},
						{"postgres", "pg_catalog"},
						{"postgres", "public"},
					},
				},
				{
					Query: `SELECT table_catalog, table_schema, table_name FROM information_schema.tables WHERE table_schema='public';`,
					Expected: []sql.Row{
						{"postgres", "public", "test_table"},
					},
				},
				{
					Query:    `CREATE SCHEMA test_schema;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SET SEARCH_PATH TO test_schema;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CREATE TABLE test_table2 (id INT);`,
					Expected: []sql.Row{},
				},
				{
					Query: `SELECT DISTINCT table_schema FROM information_schema.tables order by table_schema;`,
					Expected: []sql.Row{
						{"information_schema"}, {"pg_catalog"}, {"public"}, {"test_schema"},
					},
				},
				{
					Query: `SELECT table_catalog, table_schema FROM information_schema.tables group by table_catalog, table_schema order by table_schema;`,
					Expected: []sql.Row{
						{"postgres", "information_schema"},
						{"postgres", "pg_catalog"},
						{"postgres", "public"},
						{"postgres", "test_schema"},
					},
				},
				{
					Query: `SELECT table_catalog, table_schema, table_name FROM information_schema.tables WHERE table_schema='test_schema';`,
					Expected: []sql.Row{
						{"postgres", "test_schema", "test_table2"},
					},
				},
				{
					Query: "SELECT table_catalog, table_schema, table_name, table_type FROM information_schema.tables WHERE table_schema = 'test_schema' ORDER BY table_name;",
					Expected: []sql.Row{
						{"postgres", "test_schema", "test_table2", "BASE TABLE"},
					},
				},
				{
					Query:    `SELECT "table_schema", "table_name", obj_description(('"' || "table_schema" || '"."' || "table_name" || '"')::regclass, 'pg_class') AS table_comment FROM "information_schema"."tables" WHERE ("table_schema" = 'test_schema' AND "table_name" = 'test_table2')`,
					Expected: []sql.Row{{"test_schema", "test_table2", nil}},
				},
				{
					Query:    `CREATE VIEW test_view AS SELECT * FROM test_table2;`,
					Expected: []sql.Row{},
				},
				{
					Query: `SELECT table_catalog, table_schema, table_name, table_type  FROM information_schema.tables WHERE table_schema='test_schema' OR table_schema='public';`,
					Expected: []sql.Row{
						{"postgres", "public", "test_table", "BASE TABLE"},
						{"postgres", "test_schema", "test_view", "VIEW"},
						{"postgres", "test_schema", "test_table2", "BASE TABLE"},
					},
				},
			},
		},
	})
}

func TestInfoSchemaViews(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "information_schema.views",
			SetUpScript: []string{
				"create table test_table (id int)",
				"create view test_view as select * from test_table",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT * FROM information_schema.views order by table_schema;`,
					Expected: []sql.Row{
						{"postgres", "public", "test_view", "SELECT * FROM test_table", "NONE", nil, nil, nil, nil, nil},
					},
				},
				{
					Query: `SELECT DISTINCT table_schema FROM information_schema.views order by table_schema;`,
					Expected: []sql.Row{
						{"public"},
					},
				},
				{
					Query: `SELECT table_catalog, table_schema FROM information_schema.views group by table_catalog, table_schema order by table_schema;`,
					Expected: []sql.Row{
						{"postgres", "public"},
					},
				},
				{
					Query: `SELECT table_catalog, table_schema, table_name FROM information_schema.views WHERE table_schema='public';`,
					Expected: []sql.Row{
						{"postgres", "public", "test_view"},
					},
				},
				{
					Query:    `CREATE SCHEMA test_schema;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SET SEARCH_PATH TO test_schema;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CREATE TABLE test_table2 (id int);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CREATE VIEW test_view2 as select * from test_table2;`,
					Expected: []sql.Row{},
				},
				{
					Query: `SELECT DISTINCT table_schema FROM information_schema.views order by table_schema;`,
					Expected: []sql.Row{
						{"public"},
						{"test_schema"},
					},
				},
				{
					Query: `SELECT table_catalog, table_schema FROM information_schema.views group by table_catalog, table_schema order by table_schema;`,
					Expected: []sql.Row{
						{"postgres", "public"},
						{"postgres", "test_schema"},
					},
				},
				{
					Query: `SELECT table_catalog, table_schema, table_name FROM information_schema.views WHERE table_schema='test_schema';`,
					Expected: []sql.Row{
						{"postgres", "test_schema", "test_view2"},
					},
				},
				{
					Query: "SELECT table_catalog, table_schema, table_name, view_definition FROM information_schema.views WHERE table_schema = 'test_schema' ORDER BY table_name;",
					Expected: []sql.Row{
						{"postgres", "test_schema", "test_view2", "SELECT * FROM test_table2"},
					},
				},
			},
		},
	})
}

func TestInfoSchemaSequences(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "information_schema.sequences",
			SetUpScript: []string{
				"create sequence standard as smallint;",
				"create schema test_schema",
				"create table test_schema.test_table (id serial);",
				"create sequence big increment by 3 start with 10 minvalue 1 cycle;",
				"create sequence negative increment by -1",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: "select * from information_schema.sequences where sequence_name = 'standard';",
					Expected: []sql.Row{
						{"postgres", "public", "standard", "smallint", 16, 2, 0, "1", "1", "32767", "1", "NO"},
					},
				},
				{
					Query: "select sequence_schema,sequence_name,data_type,numeric_precision from information_schema.sequences where sequence_name = 'test_table_id_seq';",
					Expected: []sql.Row{
						{"test_schema", "test_table_id_seq", "integer", 32},
					},
				},
				{
					Query: "select sequence_name,data_type,numeric_precision,minimum_value,increment,cycle_option from information_schema.sequences where sequence_name = 'big';",
					Expected: []sql.Row{
						{"big", "bigint", 64, "1", "3", "YES"},
					},
				},
				{
					Query: "select sequence_name, increment from information_schema.sequences where sequence_name = 'negative';",
					Expected: []sql.Row{
						{"negative", "-1"},
					},
				},
			},
		},
	})
}

func TestInfoSchemaTriggers(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "information_schema.triggers",
			SetUpScript: []string{
				"CREATE TABLE t3330_issue (a INT);",
				"CREATE FUNCTION report_row() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE NOTICE 'trigger fired for a = %', NEW.a; RETURN NEW; END; $$;",
				"CREATE TRIGGER t_report BEFORE INSERT ON t3330_issue FOR EACH ROW EXECUTE FUNCTION report_row();",
				"INSERT INTO t3330_issue VALUES (1);",
				"CREATE TABLE t3330 (a INT PRIMARY KEY, b INT);",
				"CREATE FUNCTION f3330() RETURNS trigger AS $$ BEGIN RETURN NEW; END; $$ LANGUAGE plpgsql;",
				"CREATE TRIGGER tr_b BEFORE INSERT OR UPDATE ON t3330 FOR EACH ROW EXECUTE FUNCTION f3330();",
				"CREATE TRIGGER tr_a AFTER INSERT ON t3330 FOR EACH ROW EXECUTE FUNCTION f3330('x', 'y''z');",
				"CREATE TRIGGER tr_c BEFORE INSERT ON t3330 FOR EACH ROW EXECUTE FUNCTION f3330();",
				"CREATE TRIGGER tr_d BEFORE DELETE OR UPDATE ON t3330 FOR EACH ROW WHEN (old.b > 1) EXECUTE FUNCTION f3330();",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "SELECT trigger_name, event_manipulation, event_object_table FROM information_schema.triggers WHERE event_object_table = 't3330_issue';",
					Expected: []sql.Row{{"t_report", "INSERT", "t3330_issue"}},
				},
				{
					Query: "SELECT trigger_catalog, trigger_schema, trigger_name, event_manipulation, event_object_catalog, event_object_schema, event_object_table, action_order, action_condition, action_statement, action_orientation, action_timing, action_reference_old_table, action_reference_new_table, action_reference_old_row, action_reference_new_row, created FROM information_schema.triggers WHERE event_object_table = 't3330' ORDER BY trigger_name, event_manipulation;",
					Expected: []sql.Row{
						{"postgres", "public", "tr_a", "INSERT", "postgres", "public", "t3330", 1, nil, "EXECUTE FUNCTION f3330('x', 'y''z')", "ROW", "AFTER", nil, nil, nil, nil, nil},
						{"postgres", "public", "tr_b", "INSERT", "postgres", "public", "t3330", 1, nil, "EXECUTE FUNCTION f3330()", "ROW", "BEFORE", nil, nil, nil, nil, nil},
						{"postgres", "public", "tr_b", "UPDATE", "postgres", "public", "t3330", 1, nil, "EXECUTE FUNCTION f3330()", "ROW", "BEFORE", nil, nil, nil, nil, nil},
						{"postgres", "public", "tr_c", "INSERT", "postgres", "public", "t3330", 2, nil, "EXECUTE FUNCTION f3330()", "ROW", "BEFORE", nil, nil, nil, nil, nil},
						{"postgres", "public", "tr_d", "DELETE", "postgres", "public", "t3330", 1, "(old.b > 1)", "EXECUTE FUNCTION f3330()", "ROW", "BEFORE", nil, nil, nil, nil, nil},
						{"postgres", "public", "tr_d", "UPDATE", "postgres", "public", "t3330", 2, "(old.b > 1)", "EXECUTE FUNCTION f3330()", "ROW", "BEFORE", nil, nil, nil, nil, nil},
					},
				},
			},
		},
	})
}

func TestInfoSchemaConstraints(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "information_schema constraint views use Postgres columns",
			SetUpScript: []string{
				"CREATE TABLE t (id serial PRIMARY KEY, name text);",
				"CREATE TABLE parent (a INT, b INT, c INT UNIQUE, PRIMARY KEY (a, b));",
				"CREATE TABLE child (id INT PRIMARY KEY, pb INT, pa INT, pc INT, CONSTRAINT child_ab_fk FOREIGN KEY (pa, pb) REFERENCES parent (a, b) ON DELETE CASCADE, CONSTRAINT child_c_fk FOREIGN KEY (pc) REFERENCES parent (c) MATCH FULL ON UPDATE SET NULL, CONSTRAINT child_pc_chk CHECK (pc > 0));",
			},
			Assertions: []ScriptTestAssertion{
				{
					// Query used by Cycle ORM to find a table's primary key
					Query: `SELECT key_column_usage.column_name
FROM information_schema.table_constraints
JOIN information_schema.key_column_usage
  ON key_column_usage.table_name = table_constraints.table_name
 AND key_column_usage.table_schema = table_constraints.table_schema
 AND key_column_usage.constraint_name = table_constraints.constraint_name
WHERE table_constraints.constraint_type = 'PRIMARY KEY'
  AND key_column_usage.table_schema = 'public'
  AND key_column_usage.table_name = 't';`,
					ExpectedColNames: []string{"column_name"},
					Expected:         []sql.Row{{"id"}},
				},
				{
					Query: "SELECT * FROM information_schema.table_constraints WHERE table_schema = 'public' AND constraint_name NOT LIKE '%_not_null' ORDER BY table_name, constraint_name;",
					ExpectedColNames: []string{"constraint_catalog", "constraint_schema", "constraint_name", "table_catalog", "table_schema", "table_name",
						"constraint_type", "is_deferrable", "initially_deferred", "enforced", "nulls_distinct"},
					Expected: []sql.Row{
						{"postgres", "public", "child_ab_fk", "postgres", "public", "child", "FOREIGN KEY", "NO", "NO", "YES", nil},
						{"postgres", "public", "child_c_fk", "postgres", "public", "child", "FOREIGN KEY", "NO", "NO", "YES", nil},
						{"postgres", "public", "child_pc_chk", "postgres", "public", "child", "CHECK", "NO", "NO", "YES", nil},
						{"postgres", "public", "child_pkey", "postgres", "public", "child", "PRIMARY KEY", "NO", "NO", "YES", nil},
						{"postgres", "public", "parent_c_key", "postgres", "public", "parent", "UNIQUE", "NO", "NO", "YES", "YES"},
						{"postgres", "public", "parent_pkey", "postgres", "public", "parent", "PRIMARY KEY", "NO", "NO", "YES", nil},
						{"postgres", "public", "t_pkey", "postgres", "public", "t", "PRIMARY KEY", "NO", "NO", "YES", nil},
					},
				},
				{
					// As in Postgres 15, NOT NULL columns are check constraints named <namespace oid>_<table oid>_<attnum>_not_null
					Query: `SELECT tc.table_name, a.attname, tc.constraint_type, tc.enforced, tc.nulls_distinct, cc.check_clause
FROM information_schema.table_constraints tc
JOIN information_schema.check_constraints cc ON cc.constraint_schema = tc.constraint_schema AND cc.constraint_name = tc.constraint_name
JOIN pg_catalog.pg_namespace n ON n.nspname = tc.table_schema
JOIN pg_catalog.pg_class c ON c.relnamespace = n.oid AND c.relname = tc.table_name
JOIN pg_catalog.pg_attribute a ON a.attrelid = c.oid
WHERE tc.table_schema = 'public' AND tc.constraint_name = n.oid::text || '_' || c.oid::text || '_' || a.attnum::text || '_not_null'
ORDER BY 1, 2;`,
					Expected: []sql.Row{
						{"child", "id", "CHECK", "YES", nil, "id IS NOT NULL"},
						{"parent", "a", "CHECK", "YES", nil, "a IS NOT NULL"},
						{"parent", "b", "CHECK", "YES", nil, "b IS NOT NULL"},
						{"t", "id", "CHECK", "YES", nil, "id IS NOT NULL"},
					},
				},
				{
					// NOT NULL columns are not shown in constraint_column_usage or key_column_usage
					Query:    "SELECT count(*) FROM information_schema.constraint_column_usage WHERE constraint_name LIKE '%_not_null';",
					Expected: []sql.Row{{0}},
				},
				{
					Query: "SELECT * FROM information_schema.key_column_usage WHERE table_schema = 'public' ORDER BY table_name, constraint_name, ordinal_position;",
					ExpectedColNames: []string{"constraint_catalog", "constraint_schema", "constraint_name", "table_catalog", "table_schema", "table_name",
						"column_name", "ordinal_position", "position_in_unique_constraint"},
					Expected: []sql.Row{
						{"postgres", "public", "child_ab_fk", "postgres", "public", "child", "pa", 1, 1},
						{"postgres", "public", "child_ab_fk", "postgres", "public", "child", "pb", 2, 2},
						{"postgres", "public", "child_c_fk", "postgres", "public", "child", "pc", 1, 1},
						{"postgres", "public", "child_pkey", "postgres", "public", "child", "id", 1, nil},
						{"postgres", "public", "parent_c_key", "postgres", "public", "parent", "c", 1, nil},
						{"postgres", "public", "parent_pkey", "postgres", "public", "parent", "a", 1, nil},
						{"postgres", "public", "parent_pkey", "postgres", "public", "parent", "b", 2, nil},
						{"postgres", "public", "t_pkey", "postgres", "public", "t", "id", 1, nil},
					},
				},
				{
					Query: "SELECT * FROM information_schema.referential_constraints WHERE constraint_schema = 'public' ORDER BY constraint_name;",
					ExpectedColNames: []string{"constraint_catalog", "constraint_schema", "constraint_name", "unique_constraint_catalog",
						"unique_constraint_schema", "unique_constraint_name", "match_option", "update_rule", "delete_rule"},
					Expected: []sql.Row{
						{"postgres", "public", "child_ab_fk", "postgres", "public", "parent_pkey", "NONE", "NO ACTION", "CASCADE"},
						{"postgres", "public", "child_c_fk", "postgres", "public", "parent_c_key", "FULL", "SET NULL", "NO ACTION"},
					},
				},
			},
		},
	})
}

func TestInfoSchemaConstraintColumnUsage(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			// https://github.com/dolthub/doltgresql/issues/3752
			Name: "information_schema foreign key metadata across schemas",
			SetUpScript: []string{
				"CREATE TABLE p (a INT, b INT, PRIMARY KEY (a, b));",
				"CREATE TABLE c (id INT PRIMARY KEY, a INT, b INT, CONSTRAINT fk_c FOREIGN KEY (a, b) REFERENCES p (a, b));",
				"CREATE SCHEMA s;",
				"CREATE TABLE s.p (a INT, b INT, PRIMARY KEY (a, b));",
				"CREATE TABLE s.c (id INT PRIMARY KEY, a INT, b INT, CONSTRAINT fk_c FOREIGN KEY (a, b) REFERENCES s.p (a, b));",
				"CREATE TABLE k (x INT, y TEXT, z INT, CONSTRAINT k_chk CHECK (x > 0 AND y <> 'z'));",
				"CREATE TABLE a (id INT PRIMARY KEY);",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: "SELECT * FROM information_schema.constraint_column_usage WHERE table_schema IN ('public', 's') AND table_name <> 'a' ORDER BY table_schema, table_name, constraint_name, column_name;",
					ExpectedColNames: []string{"table_catalog", "table_schema", "table_name", "column_name",
						"constraint_catalog", "constraint_schema", "constraint_name"},
					Expected: []sql.Row{
						{"postgres", "public", "c", "id", "postgres", "public", "c_pkey"},
						{"postgres", "public", "k", "x", "postgres", "public", "k_chk"},
						{"postgres", "public", "k", "y", "postgres", "public", "k_chk"},
						{"postgres", "public", "p", "a", "postgres", "public", "fk_c"},
						{"postgres", "public", "p", "b", "postgres", "public", "fk_c"},
						{"postgres", "public", "p", "a", "postgres", "public", "p_pkey"},
						{"postgres", "public", "p", "b", "postgres", "public", "p_pkey"},
						{"postgres", "s", "c", "id", "postgres", "s", "c_pkey"},
						{"postgres", "s", "p", "a", "postgres", "s", "fk_c"},
						{"postgres", "s", "p", "b", "postgres", "s", "fk_c"},
						{"postgres", "s", "p", "a", "postgres", "s", "p_pkey"},
						{"postgres", "s", "p", "b", "postgres", "s", "p_pkey"},
					},
				},
				{
					Query: "SELECT constraint_schema, constraint_name, unique_constraint_schema, unique_constraint_name FROM information_schema.referential_constraints ORDER BY constraint_schema;",
					Expected: []sql.Row{
						{"public", "fk_c", "public", "p_pkey"},
						{"s", "fk_c", "s", "p_pkey"},
					},
				},
				{
					// Common foreign key listing
					Query: `SELECT kcu.column_name, ccu.table_name AS foreign_table_name, ccu.column_name AS foreign_column_name
FROM information_schema.table_constraints tc
JOIN information_schema.key_column_usage kcu ON tc.constraint_name = kcu.constraint_name AND tc.table_schema = kcu.table_schema
JOIN information_schema.constraint_column_usage ccu ON ccu.constraint_name = tc.constraint_name AND ccu.table_schema = tc.table_schema
WHERE tc.constraint_type = 'FOREIGN KEY' AND tc.table_schema = 'public'
ORDER BY 1, 3;`,
					Expected: []sql.Row{{"a", "p", "a"}, {"a", "p", "b"}, {"b", "p", "a"}, {"b", "p", "b"}},
				},
				{
					Query:    "SELECT table_schema, column_name FROM information_schema.key_column_usage WHERE constraint_name IN (SELECT constraint_name FROM information_schema.table_constraints WHERE constraint_type = 'FOREIGN KEY') ORDER BY 1, 2;",
					Expected: []sql.Row{{"public", "a"}, {"public", "b"}, {"s", "a"}, {"s", "b"}},
				},
				{
					// Used to panic while planning the hash join
					Query:    "SELECT tc.constraint_name FROM information_schema.table_constraints tc JOIN information_schema.constraint_column_usage ccu ON tc.constraint_name = ccu.constraint_name WHERE tc.table_name = 'a';",
					Expected: []sql.Row{{"a_pkey"}},
				},
				{
					Query:    "SELECT tc.constraint_name FROM information_schema.table_constraints tc JOIN information_schema.constraint_column_usage ccu ON tc.constraint_name = ccu.constraint_name WHERE (tc.table_schema, tc.table_name) = ('public', 'a');",
					Expected: []sql.Row{{"a_pkey"}},
				},
				{
					// Referenced columns matched by position
					Query: `SELECT kcu.table_name, kcu.column_name, kcu2.table_name AS ref_table, kcu2.column_name AS ref_column
FROM information_schema.referential_constraints rc
JOIN information_schema.key_column_usage kcu ON kcu.constraint_schema = rc.constraint_schema AND kcu.constraint_name = rc.constraint_name
JOIN information_schema.key_column_usage kcu2 ON kcu2.constraint_schema = rc.unique_constraint_schema AND kcu2.constraint_name = rc.unique_constraint_name AND kcu2.ordinal_position = kcu.position_in_unique_constraint
WHERE rc.constraint_schema = 's'
ORDER BY 2;`,
					Expected: []sql.Row{{"c", "a", "p", "a"}, {"c", "b", "p", "b"}},
				},
			},
		},
		{
			// https://github.com/dolthub/doltgresql/issues/3752
			Name:     "information_schema foreign key metadata with varchar columns",
			Database: "r_d5",
			SetUpScript: []string{
				"CREATE SCHEMA s;",
				"CREATE TABLE s.p (a VARCHAR(10), b VARCHAR(10), PRIMARY KEY (a, b));",
				"CREATE TABLE s.c (id VARCHAR(10) PRIMARY KEY, a VARCHAR(10), b VARCHAR(10), CONSTRAINT fk_c FOREIGN KEY (a, b) REFERENCES s.p (a, b));",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "SELECT table_name, column_name, constraint_name FROM information_schema.constraint_column_usage WHERE table_schema = 's' AND constraint_name NOT LIKE '%_not_null' ORDER BY 3, 1, 2;",
					Expected: []sql.Row{{"c", "id", "c_pkey"}, {"p", "a", "fk_c"}, {"p", "b", "fk_c"}, {"p", "a", "p_pkey"}, {"p", "b", "p_pkey"}},
				},
				{
					Query:    "SELECT constraint_catalog, constraint_name, unique_constraint_catalog, unique_constraint_schema, unique_constraint_name, unique_constraint_name IS NULL FROM information_schema.referential_constraints WHERE constraint_schema = 's';",
					Expected: []sql.Row{{"r_d5", "fk_c", "r_d5", "s", "p_pkey", "f"}},
				},
				{
					Query: `SELECT tc.table_name, kcu.column_name, ccu.table_name AS foreign_table_name, ccu.column_name AS foreign_column_name
FROM information_schema.table_constraints tc
JOIN information_schema.key_column_usage kcu ON tc.constraint_name = kcu.constraint_name AND tc.table_schema = kcu.table_schema
JOIN information_schema.constraint_column_usage ccu ON ccu.constraint_name = tc.constraint_name AND ccu.table_schema = tc.table_schema
WHERE tc.constraint_type = 'FOREIGN KEY' AND tc.table_schema = 's'
ORDER BY 2, 4;`,
					Expected: []sql.Row{{"c", "a", "p", "a"}, {"c", "a", "p", "b"}, {"c", "b", "p", "a"}, {"c", "b", "p", "b"}},
				},
				{
					Query: `SELECT kcu.table_name, kcu.column_name, kcu2.table_name, kcu2.column_name
FROM information_schema.referential_constraints rc
JOIN information_schema.key_column_usage kcu ON kcu.constraint_schema = rc.constraint_schema AND kcu.constraint_name = rc.constraint_name
JOIN information_schema.key_column_usage kcu2 ON kcu2.constraint_schema = rc.unique_constraint_schema AND kcu2.constraint_name = rc.unique_constraint_name AND kcu2.ordinal_position = kcu.position_in_unique_constraint
WHERE rc.constraint_schema = 's'
ORDER BY 2;`,
					Expected: []sql.Row{{"c", "a", "p", "a"}, {"c", "b", "p", "b"}},
				},
				{
					Query: `SELECT table_name, column_name FROM information_schema.key_column_usage
WHERE table_schema = 's' AND constraint_name IN (
  SELECT constraint_name FROM information_schema.table_constraints WHERE table_schema = 's' AND constraint_type = 'FOREIGN KEY')
ORDER BY 2;`,
					Expected: []sql.Row{{"c", "a"}, {"c", "b"}},
				},
			},
		},
	})
}
