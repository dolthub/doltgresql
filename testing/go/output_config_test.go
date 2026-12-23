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

// TestOutputConfig checks that the text output of date, time and interval values, and of regclass, follows the session
// settings that control it as they change within a session and within a transaction. The session caches those
// settings in an OutputConfig, so these tests check that every way a setting can change replaces the cached copy. The
// expected values are the output of PostgreSQL 16 for the same statements.
func TestOutputConfig(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "output follows TimeZone, DateStyle and IntervalStyle changed mid-session",
			SetUpScript: []string{
				"CREATE TABLE t (id int primary key, tstz timestamptz, ts timestamp, d date, iv interval)",
				"SET TimeZone = 'UTC'",
				"INSERT INTO t VALUES (1, '2024-01-15 12:34:56.789+00', '2024-01-15 12:34:56.789', '2024-01-15', '1 year 2 mons 3 days 04:05:06.5'), (2, '2024-07-04 23:00:00+00', '1999-12-31 23:59:59', '2000-02-29', '-1 days +02:00:00'), (3, '2024-12-31 23:59:59.999999+00', '2024-03-10 02:30:00', '2024-12-31', '-1 years -2 mons')",
				"RESET TimeZone",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:            "SET TimeZone = 'UTC'",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT tstz::text FROM t ORDER BY id",
					Expected: []sql.Row{{"2024-01-15 12:34:56.789+00"}, {"2024-07-04 23:00:00+00"}, {"2024-12-31 23:59:59.999999+00"}},
				},
				{
					Query:            "SET TimeZone = 'America/New_York'",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT tstz::text FROM t ORDER BY id",
					Expected: []sql.Row{{"2024-01-15 07:34:56.789-05"}, {"2024-07-04 19:00:00-04"}, {"2024-12-31 18:59:59.999999-05"}},
				},
				{
					Query:            "SET TimeZone = 'Asia/Kolkata'",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT tstz::text FROM t ORDER BY id",
					Expected: []sql.Row{{"2024-01-15 18:04:56.789+05:30"}, {"2024-07-05 04:30:00+05:30"}, {"2025-01-01 05:29:59.999999+05:30"}},
				},
				{
					Query:            "SET TimeZone = '+05:30'",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT tstz::text FROM t ORDER BY id",
					Expected: []sql.Row{{"2024-01-15 07:04:56.789-05:30"}, {"2024-07-04 17:30:00-05:30"}, {"2024-12-31 18:29:59.999999-05:30"}},
				},
				{
					Query:            "SET TimeZone = 'UTC'",
					SkipResultsCheck: true,
				},
				{
					Query:            "SET DateStyle = 'SQL, MDY'",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT ts::text, d::text FROM t ORDER BY id",
					Expected: []sql.Row{{"01/15/2024 12:34:56.789", "01/15/2024"}, {"12/31/1999 23:59:59", "02/29/2000"}, {"03/10/2024 02:30:00", "12/31/2024"}},
				},
				{
					Query:            "SET DateStyle = 'German'",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT ts::text, d::text FROM t ORDER BY id",
					Expected: []sql.Row{{"15.01.2024 12:34:56.789", "15.01.2024"}, {"31.12.1999 23:59:59", "29.02.2000"}, {"10.03.2024 02:30:00", "31.12.2024"}},
				},
				{
					Query:            "SET DateStyle = 'Postgres, MDY'",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT ts::text FROM t ORDER BY id",
					Expected: []sql.Row{{"Mon Jan 15 12:34:56.789 2024"}, {"Fri Dec 31 23:59:59 1999"}, {"Sun Mar 10 02:30:00 2024"}},
				},
				{
					Query:            "SET DateStyle = 'ISO, DMY'",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT tstz::text, ts::text, d::text FROM t ORDER BY id",
					Expected: []sql.Row{{"2024-01-15 12:34:56.789+00", "2024-01-15 12:34:56.789", "2024-01-15"}, {"2024-07-04 23:00:00+00", "1999-12-31 23:59:59", "2000-02-29"}, {"2024-12-31 23:59:59.999999+00", "2024-03-10 02:30:00", "2024-12-31"}},
				},
				{
					Query:    "SELECT '03/04/2024'::date::text",
					Expected: []sql.Row{{"2024-04-03"}},
				},
				{
					Query:            "SET DateStyle = 'ISO, MDY'",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT '03/04/2024'::date::text",
					Expected: []sql.Row{{"2024-03-04"}},
				},
				{
					Query:            "SET IntervalStyle = 'postgres_verbose'",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT iv::text FROM t ORDER BY id",
					Expected: []sql.Row{{"@ 1 year 2 mons 3 days 4 hours 5 mins 6.5 secs"}, {"@ 1 day -2 hours ago"}, {"@ 1 year 2 mons ago"}},
				},
				{
					Query:            "SET IntervalStyle = 'sql_standard'",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT iv::text FROM t ORDER BY id",
					Expected: []sql.Row{{"+1-2 +3 +4:05:06.5"}, {"+0-0 -1 +2:00:00"}, {"-1-2"}},
				},
				{
					Query:            "SET IntervalStyle = 'iso_8601'",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT iv::text FROM t ORDER BY id",
					Expected: []sql.Row{{"P1Y2M3DT4H5M6.5S"}, {"P-1DT2H"}, {"P-1Y-2M"}},
				},
				{
					Query:            "SET IntervalStyle = 'postgres'",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT iv::text FROM t ORDER BY id",
					Expected: []sql.Row{{"1 year 2 mons 3 days 04:05:06.5"}, {"-1 days +02:00:00"}, {"-1 years -2 mons"}},
				},
			},
		},
		{
			Name: "output follows settings changed mid-transaction",
			SetUpScript: []string{
				"CREATE TABLE t (id int primary key, tstz timestamptz, ts timestamp, d date, iv interval)",
				"SET TimeZone = 'UTC'",
				"INSERT INTO t VALUES (1, '2024-01-15 12:34:56.789+00', '2024-01-15 12:34:56.789', '2024-01-15', '1 year 2 mons 3 days 04:05:06.5'), (2, '2024-07-04 23:00:00+00', '1999-12-31 23:59:59', '2000-02-29', '-1 days +02:00:00'), (3, '2024-12-31 23:59:59.999999+00', '2024-03-10 02:30:00', '2024-12-31', '-1 years -2 mons')",
				"RESET TimeZone",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:            "SET TimeZone = 'UTC'",
					SkipResultsCheck: true,
				},
				{
					Query:            "BEGIN",
					SkipResultsCheck: true,
				},
				{
					Query:            "SET LOCAL TimeZone = 'Asia/Tokyo'",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT tstz::text FROM t ORDER BY id",
					Expected: []sql.Row{{"2024-01-15 21:34:56.789+09"}, {"2024-07-05 08:00:00+09"}, {"2025-01-01 08:59:59.999999+09"}},
				},
				{
					Query:            "SET LOCAL IntervalStyle = 'iso_8601'",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT iv::text FROM t ORDER BY id",
					Expected: []sql.Row{{"P1Y2M3DT4H5M6.5S"}, {"P-1DT2H"}, {"P-1Y-2M"}},
				},
				{
					Query:            "SAVEPOINT sp",
					SkipResultsCheck: true,
				},
				{
					Query:            "SET TimeZone = 'Europe/Paris'",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT tstz::text FROM t ORDER BY id",
					Expected: []sql.Row{{"2024-01-15 13:34:56.789+01"}, {"2024-07-05 01:00:00+02"}, {"2025-01-01 00:59:59.999999+01"}},
				},
				{
					Query:            "SET DateStyle = 'German'",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT d::text FROM t ORDER BY id",
					Expected: []sql.Row{{"15.01.2024"}, {"29.02.2000"}, {"31.12.2024"}},
				},
				{
					Query:            "ROLLBACK TO SAVEPOINT sp",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT tstz::text, d::text, iv::text FROM t ORDER BY id",
					Expected: []sql.Row{{"2024-01-15 21:34:56.789+09", "2024-01-15", "P1Y2M3DT4H5M6.5S"}, {"2024-07-05 08:00:00+09", "2000-02-29", "P-1DT2H"}, {"2025-01-01 08:59:59.999999+09", "2024-12-31", "P-1Y-2M"}},
				},
				{
					Query:            "COMMIT",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT tstz::text, iv::text FROM t ORDER BY id",
					Expected: []sql.Row{{"2024-01-15 12:34:56.789+00", "1 year 2 mons 3 days 04:05:06.5"}, {"2024-07-04 23:00:00+00", "-1 days +02:00:00"}, {"2024-12-31 23:59:59.999999+00", "-1 years -2 mons"}},
				},
				{
					Query:            "BEGIN",
					SkipResultsCheck: true,
				},
				{
					Query:            "SET TimeZone = 'America/New_York'",
					SkipResultsCheck: true,
				},
				{
					Query:            "SET IntervalStyle = 'sql_standard'",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT tstz::text, iv::text FROM t ORDER BY id",
					Expected: []sql.Row{{"2024-01-15 07:34:56.789-05", "+1-2 +3 +4:05:06.5"}, {"2024-07-04 19:00:00-04", "+0-0 -1 +2:00:00"}, {"2024-12-31 18:59:59.999999-05", "-1-2"}},
				},
				{
					Query:            "ROLLBACK",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT tstz::text, iv::text FROM t ORDER BY id",
					Expected: []sql.Row{{"2024-01-15 12:34:56.789+00", "1 year 2 mons 3 days 04:05:06.5"}, {"2024-07-04 23:00:00+00", "-1 days +02:00:00"}, {"2024-12-31 23:59:59.999999+00", "-1 years -2 mons"}},
				},
				{
					Query:            "BEGIN",
					SkipResultsCheck: true,
				},
				{
					Query:            "SET TimeZone = 'America/New_York'",
					SkipResultsCheck: true,
				},
				{
					Query:            "SET LOCAL IntervalStyle = 'postgres_verbose'",
					SkipResultsCheck: true,
				},
				{
					Query:            "COMMIT",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT tstz::text, iv::text FROM t ORDER BY id",
					Expected: []sql.Row{{"2024-01-15 07:34:56.789-05", "1 year 2 mons 3 days 04:05:06.5"}, {"2024-07-04 19:00:00-04", "-1 days +02:00:00"}, {"2024-12-31 18:59:59.999999-05", "-1 years -2 mons"}},
				},
			},
		},
		{
			Name: "output follows set_config",
			SetUpScript: []string{
				"CREATE TABLE t (id int primary key, tstz timestamptz, ts timestamp, d date, iv interval)",
				"SET TimeZone = 'UTC'",
				"INSERT INTO t VALUES (1, '2024-01-15 12:34:56.789+00', '2024-01-15 12:34:56.789', '2024-01-15', '1 year 2 mons 3 days 04:05:06.5'), (2, '2024-07-04 23:00:00+00', '1999-12-31 23:59:59', '2000-02-29', '-1 days +02:00:00'), (3, '2024-12-31 23:59:59.999999+00', '2024-03-10 02:30:00', '2024-12-31', '-1 years -2 mons')",
				"RESET TimeZone",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "SELECT set_config('TimeZone', 'Asia/Tokyo', false)",
					Expected: []sql.Row{{"Asia/Tokyo"}},
				},
				{
					Query:    "SELECT tstz::text FROM t ORDER BY id",
					Expected: []sql.Row{{"2024-01-15 21:34:56.789+09"}, {"2024-07-05 08:00:00+09"}, {"2025-01-01 08:59:59.999999+09"}},
				},
				{
					Query:            "BEGIN",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT set_config('IntervalStyle', 'postgres_verbose', true)",
					Expected: []sql.Row{{"postgres_verbose"}},
				},
				{
					Query:    "SELECT set_config('TimeZone', 'Europe/London', true)",
					Expected: []sql.Row{{"Europe/London"}},
				},
				{
					Query:    "SELECT tstz::text, iv::text FROM t ORDER BY id",
					Expected: []sql.Row{{"2024-01-15 12:34:56.789+00", "@ 1 year 2 mons 3 days 4 hours 5 mins 6.5 secs"}, {"2024-07-05 00:00:00+01", "@ 1 day -2 hours ago"}, {"2024-12-31 23:59:59.999999+00", "@ 1 year 2 mons ago"}},
				},
				{
					Query:            "COMMIT",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT tstz::text, iv::text FROM t ORDER BY id",
					Expected: []sql.Row{{"2024-01-15 21:34:56.789+09", "1 year 2 mons 3 days 04:05:06.5"}, {"2024-07-05 08:00:00+09", "-1 days +02:00:00"}, {"2025-01-01 08:59:59.999999+09", "-1 years -2 mons"}},
				},
				{
					Query:    "SELECT set_config('IntervalStyle', s, false) AS style, i::text FROM (VALUES ('iso_8601', interval '1 day 01:00:00'), ('sql_standard', interval '1 day 01:00:00'), ('postgres_verbose', interval '-1 day')) v(s, i)",
					Expected: []sql.Row{{"iso_8601", "P1DT1H"}, {"sql_standard", "1 1:00:00"}, {"postgres_verbose", "@ 1 day ago"}},
				},
				{
					Query:    "SELECT iv::text FROM t ORDER BY id",
					Expected: []sql.Row{{"@ 1 year 2 mons 3 days 4 hours 5 mins 6.5 secs"}, {"@ 1 day -2 hours ago"}, {"@ 1 year 2 mons ago"}},
				},
			},
		},
		{
			Name: "output follows RESET and RESET ALL",
			SetUpScript: []string{
				"CREATE TABLE t (id int primary key, tstz timestamptz, ts timestamp, d date, iv interval)",
				"SET TimeZone = 'UTC'",
				"INSERT INTO t VALUES (1, '2024-01-15 12:34:56.789+00', '2024-01-15 12:34:56.789', '2024-01-15', '1 year 2 mons 3 days 04:05:06.5'), (2, '2024-07-04 23:00:00+00', '1999-12-31 23:59:59', '2000-02-29', '-1 days +02:00:00'), (3, '2024-12-31 23:59:59.999999+00', '2024-03-10 02:30:00', '2024-12-31', '-1 years -2 mons')",
				"RESET TimeZone",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:            "SET DateStyle = 'German'",
					SkipResultsCheck: true,
				},
				{
					Query:            "SET IntervalStyle = 'iso_8601'",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT d::text, iv::text FROM t ORDER BY id",
					Expected: []sql.Row{{"15.01.2024", "P1Y2M3DT4H5M6.5S"}, {"29.02.2000", "P-1DT2H"}, {"31.12.2024", "P-1Y-2M"}},
				},
				{
					Query:            "RESET DateStyle",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT d::text, iv::text FROM t ORDER BY id",
					Expected: []sql.Row{{"2024-01-15", "P1Y2M3DT4H5M6.5S"}, {"2000-02-29", "P-1DT2H"}, {"2024-12-31", "P-1Y-2M"}},
				},
				{
					Query:            "SET DateStyle = 'SQL, MDY'",
					SkipResultsCheck: true,
				},
				{
					Query:            "RESET ALL",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT d::text, iv::text FROM t ORDER BY id",
					Expected: []sql.Row{{"2024-01-15", "1 year 2 mons 3 days 04:05:06.5"}, {"2000-02-29", "-1 days +02:00:00"}, {"2024-12-31", "-1 years -2 mons"}},
				},
			},
		},
		{
			Name: "regclass output follows search_path",
			SetUpScript: []string{
				"CREATE TABLE t (id int primary key, tstz timestamptz, ts timestamp, d date, iv interval)",
				"SET TimeZone = 'UTC'",
				"INSERT INTO t VALUES (1, '2024-01-15 12:34:56.789+00', '2024-01-15 12:34:56.789', '2024-01-15', '1 year 2 mons 3 days 04:05:06.5'), (2, '2024-07-04 23:00:00+00', '1999-12-31 23:59:59', '2000-02-29', '-1 days +02:00:00'), (3, '2024-12-31 23:59:59.999999+00', '2024-03-10 02:30:00', '2024-12-31', '-1 years -2 mons')",
				"RESET TimeZone",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:            "CREATE SCHEMA s2",
					SkipResultsCheck: true,
				},
				{
					Query:            "CREATE TABLE s2.r (id int primary key)",
					SkipResultsCheck: true,
				},
				{
					Query:            "CREATE SCHEMA postgres",
					SkipResultsCheck: true,
				},
				{
					Query:            "CREATE TABLE postgres.u (id int primary key)",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT 's2.r'::regclass::text, 'postgres.u'::regclass::text",
					Expected: []sql.Row{{"s2.r", "u"}},
				},
				{
					Query:            "SET search_path = s2, public",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT 's2.r'::regclass::text, 'postgres.u'::regclass::text",
					Expected: []sql.Row{{"r", "postgres.u"}},
				},
				{
					Query:            "BEGIN",
					SkipResultsCheck: true,
				},
				{
					Query:            "SET LOCAL search_path = public",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT 's2.r'::regclass::text, 'postgres.u'::regclass::text",
					Expected: []sql.Row{{"s2.r", "postgres.u"}},
				},
				{
					Query:            "COMMIT",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT 's2.r'::regclass::text, 'postgres.u'::regclass::text",
					Expected: []sql.Row{{"r", "postgres.u"}},
				},
				{
					Query:            "RESET search_path",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT 's2.r'::regclass::text, 'postgres.u'::regclass::text",
					Expected: []sql.Row{{"s2.r", "u"}},
				},
			},
		},
		{
			Name: "xml input follows xmloption",
			SetUpScript: []string{
				"CREATE TABLE t (id int primary key, tstz timestamptz, ts timestamp, d date, iv interval)",
				"SET TimeZone = 'UTC'",
				"INSERT INTO t VALUES (1, '2024-01-15 12:34:56.789+00', '2024-01-15 12:34:56.789', '2024-01-15', '1 year 2 mons 3 days 04:05:06.5'), (2, '2024-07-04 23:00:00+00', '1999-12-31 23:59:59', '2000-02-29', '-1 days +02:00:00'), (3, '2024-12-31 23:59:59.999999+00', '2024-03-10 02:30:00', '2024-12-31', '-1 years -2 mons')",
				"RESET TimeZone",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "SELECT xml_is_well_formed('abc')::text, 'abc'::xml::text",
					Expected: []sql.Row{{"true", "abc"}},
				},
				{
					Query:            "SET xmloption = document",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT xml_is_well_formed('abc')::text",
					Expected: []sql.Row{{"false"}},
				},
				{
					Query:       "SELECT 'abc'::xml",
					ExpectedErr: "invalid XML document",
				},
				{
					Query:            "SET xmloption = content",
					SkipResultsCheck: true,
				},
				{
					Query:    "SELECT xml_is_well_formed('abc')::text, 'abc'::xml::text",
					Expected: []sql.Row{{"true", "abc"}},
				},
			},
		},
		{
			Name: "COPY of a schema-qualified table does not change search_path",
			SetUpScript: []string{
				"CREATE SCHEMA app2",
				"CREATE TABLE app2.lookup (id int primary key)",
				"INSERT INTO app2.lookup VALUES (10), (20)",
				"CREATE TABLE app2.s2 (id int primary key, v text, r regclass)",
				"INSERT INTO app2.s2 VALUES (1, 'a', 'app2.lookup')",
				"CREATE TABLE app2.t (id int primary key, n int)",
				`CREATE FUNCTION app2.trig() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN SELECT count(*) INTO NEW.n FROM lookup; RETURN NEW; END $$`,
				"CREATE TRIGGER tr BEFORE INSERT ON app2.t FOR EACH ROW EXECUTE FUNCTION app2.trig()",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:            "SET search_path = public",
					SkipResultsCheck: true,
				},
				{
					// app2 is not on the search path while the COPY runs, so the regclass is written with its schema
					Query:            "COPY app2.s2 (id, v, r) TO STDOUT",
					CopyToStdOutFile: "copy-to-output-config.txt",
				},
				{
					Query:    "SELECT current_setting('search_path'), 'app2.lookup'::regclass::text",
					Expected: []sql.Row{{"public", "app2.lookup"}},
				},
				{
					Query:            "SET search_path = ''",
					SkipResultsCheck: true,
				},
				{
					// The trigger's unqualified table name is resolved with the session's search_path, which doesn't
					// include the schema of the table being copied into. Postgres reports relation "lookup" does not
					// exist, with the same SQLSTATE.
					Query:             "COPY app2.t (id) FROM STDIN",
					CopyFromStdInFile: "copy-from-output-config.txt",
					ExpectedErr:       "lookup (SQLSTATE 42P01)",
				},
				{
					Query:    "SELECT current_setting('search_path')",
					Expected: []sql.Row{{`""`}},
				},
				{
					Query:    "SELECT count(*) FROM app2.t",
					Expected: []sql.Row{{0}},
				},
				{
					Query:            "SET search_path = app2",
					SkipResultsCheck: true,
				},
				{
					Query:             "COPY app2.t (id) FROM STDIN",
					CopyFromStdInFile: "copy-from-output-config.txt",
				},
				{
					Query:    "SELECT id, n FROM app2.t",
					Expected: []sql.Row{{1, 2}},
				},
				{
					Query:    "SELECT current_setting('search_path')",
					Expected: []sql.Row{{"app2"}},
				},
			},
		},
	})
}
