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
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

// TestResultSpoolingSessionSettings checks that encoding result rows doesn't race with the row iterator, which can
// change session settings that the encoding reads while earlier rows are still being encoded.
func TestResultSpoolingSessionSettings(t *testing.T) {
	RunScripts(t, []ScriptTest{{
		Name: "set_config in a projection while dates are encoded",
		Assertions: []ScriptTestAssertion{{
			Query: `SELECT set_config('datestyle', CASE WHEN g % 2 = 0 THEN 'ISO, MDY' ELSE 'SQL, DMY' END, false),
				DATE '2020-01-01' + g
				FROM generate_series(1, 5000) g`,
			SkipResultsCheck: true,
		}},
	}})
}

// TestResultSpoolingOutputSettingsPerRow checks that each result row is written in text with the output settings in
// effect when that row was produced, as PostgreSQL does, when a projection changes them partway through a result.
// These results are in text, so their rows may be encoded on a goroutine other than the session's.
func TestResultSpoolingOutputSettingsPerRow(t *testing.T) {
	const rows = 3000
	start := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

	dateStyles := []string{"ISO, MDY", "SQL, MDY", "German, DMY"}
	dateLayouts := []string{"2006-01-02", "01/02/2006", "02.01.2006"}
	var dateStyleRows [][]string
	for g := 1; g <= rows; g++ {
		date := start.AddDate(0, 0, g)
		dateStyleRows = append(dateStyleRows, []string{dateStyles[g%3], date.Format(dateLayouts[g%3])})
	}

	timeZones := []string{"UTC", "America/New_York", "Asia/Tokyo"}
	isoDateStyles := []string{"ISO, MDY", "ISO, DMY"}
	var timeZoneRows [][]string
	for g := 1; g <= rows; g++ {
		loc, err := time.LoadLocation(timeZones[g%3])
		require.NoError(t, err)
		instant := start.Add(time.Duration(g) * time.Hour)
		timeZoneRows = append(timeZoneRows, []string{
			timeZones[g%3],
			isoDateStyles[g%2],
			start.AddDate(0, 0, g).Format("2006-01-02"),
			instant.In(loc).Format("2006-01-02 15:04:05-07"),
		})
	}

	var literalRows [][]string
	for g := 1; g <= rows; g++ {
		literalRows = append(literalRows, []string{"abc", fmt.Sprint(g)})
	}

	var noticeRows [][]string
	var notices []ExpectedNotice
	for g := 1; g <= rows; g++ {
		noticeRows = append(noticeRows, []string{fmt.Sprint(g)})
		if g%500 == 0 {
			notices = append(notices, ExpectedNotice{Severity: "NOTICE", Message: fmt.Sprintf("row %d", g)})
		}
	}

	RunMessageFlowTests(t, []MessageFlowTest{
		{
			Name: "DateStyle changed by each row",
			Steps: []FlowStep{
				SimpleQuery{Query: "SET DateStyle = 'ISO, MDY'", Expected: []StatementResult{{Tag: "SET"}}},
				SimpleQuery{
					Query: fmt.Sprintf(`SELECT set_config('datestyle', CASE g %% 3 WHEN 0 THEN 'ISO, MDY' WHEN 1 THEN 'SQL, MDY' ELSE 'German, DMY' END, false),
						DATE '2020-01-01' + g
						FROM generate_series(1, %d) g`, rows),
					Expected: []StatementResult{{Tag: fmt.Sprintf("SELECT %d", rows), Rows: dateStyleRows}},
				},
			},
		},
		{
			Name: "TimeZone and DateStyle changed by each row",
			Steps: []FlowStep{
				SimpleQuery{Query: "SET DateStyle = 'ISO, MDY'", Expected: []StatementResult{{Tag: "SET"}}},
				SimpleQuery{Query: "SET TimeZone = 'UTC'", Expected: []StatementResult{{Tag: "SET"}}},
				SimpleQuery{
					Query: fmt.Sprintf(`SELECT set_config('timezone', CASE g %% 3 WHEN 0 THEN 'UTC' WHEN 1 THEN 'America/New_York' ELSE 'Asia/Tokyo' END, false),
						set_config('datestyle', CASE g %% 2 WHEN 0 THEN 'ISO, MDY' ELSE 'ISO, DMY' END, false),
						DATE '2020-01-01' + g,
						TIMESTAMPTZ '2020-01-01 00:00:00+00' + INTERVAL '1 hour' * g
						FROM generate_series(1, %d) g`, rows),
					Expected: []StatementResult{{Tag: fmt.Sprintf("SELECT %d", rows), Rows: timeZoneRows}},
				},
			},
		},
		{
			Name: "count(*) and untyped literals",
			Steps: []FlowStep{
				SimpleQuery{
					Query:    "SELECT g % 3, count(*) FROM generate_series(1, 3000) g GROUP BY g % 3 ORDER BY 1",
					Expected: []StatementResult{{Tag: "SELECT 3", Rows: [][]string{{"0", "1000"}, {"1", "1000"}, {"2", "1000"}}}},
				},
				SimpleQuery{
					Query:    fmt.Sprintf("SELECT 'abc', g FROM generate_series(1, %d) g", rows),
					Expected: []StatementResult{{Tag: fmt.Sprintf("SELECT %d", rows), Rows: literalRows}},
				},
			},
		},
		{
			Name: "notices raised while rows are sent",
			SetUpScript: []string{
				`CREATE FUNCTION noisy(i int) RETURNS int AS $$
				BEGIN
					IF i % 500 = 0 THEN
						RAISE NOTICE 'row %', i;
					END IF;
					RETURN i;
				END;
				$$ LANGUAGE plpgsql`,
			},
			Steps: []FlowStep{
				SimpleQuery{
					Query:           fmt.Sprintf("SELECT noisy(g) FROM generate_series(1, %d) g", rows),
					Expected:        []StatementResult{{Tag: fmt.Sprintf("SELECT %d", rows), Rows: noticeRows}},
					ExpectedNotices: notices,
				},
			},
		},
	})
}

// TestResultSpoolingExtendedProtocol checks the values of a result that the client receives partly in binary, as pgx
// asks for them over the extended protocol, which may be encoded on a goroutine other than the session's.
func TestResultSpoolingExtendedProtocol(t *testing.T) {
	const rows = 1000
	ctx, conn, controller := CreateServer(t, "postgres")
	defer func() {
		conn.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()
	for _, query := range []string{
		"SET TimeZone = 'UTC'",
		`CREATE TABLE ext (id int primary key, i8 bigint, f float8, n numeric, s text, v varchar(20), b bool, d date,
			ts timestamp, tstz timestamptz, iv interval, u uuid, j jsonb, by bytea)`,
		fmt.Sprintf(`INSERT INTO ext SELECT g, g::bigint * 1000000000, g / 4.0, (g || '.25')::numeric, 's' || g, 'v' || g, g %% 2 = 0,
			DATE '2020-01-01' + g, TIMESTAMP '2020-01-01 00:00:00' + INTERVAL '1 minute' * g,
			TIMESTAMPTZ '2020-01-01 00:00:00+00' + INTERVAL '1 hour' * g, INTERVAL '1 day' * g,
			('00000000-0000-0000-0000-' || lpad(g::text, 12, '0'))::uuid, ('{"g": ' || g || '}')::jsonb, '\x01ff'::bytea
			FROM generate_series(1, %d) g`, rows),
	} {
		_, err := conn.Exec(ctx, query)
		require.NoError(t, err, query)
	}

	// The time zone changes with each row, which doesn't change what the client receives for timestamptz.
	result, err := conn.Current.Query(ctx, `SELECT set_config('timezone', CASE id % 2 WHEN 0 THEN 'UTC' ELSE 'Asia/Tokyo' END, false),
		id, i8, f, n, s, v, b, d, ts, tstz, iv, u, j, by FROM ext ORDER BY id`)
	require.NoError(t, err)
	defer result.Close()
	start := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	g := 0
	for result.Next() {
		g++
		var setting, s, v, u string
		var id int32
		var i8 int64
		var f, n float64
		var b bool
		var d, ts, tstz time.Time
		var iv pgtype.Interval
		var j map[string]any
		var by []byte
		require.NoError(t, result.Scan(&setting, &id, &i8, &f, &n, &s, &v, &b, &d, &ts, &tstz, &iv, &u, &j, &by))
		require.Equal(t, int32(g), id)
		require.Equal(t, []string{"UTC", "Asia/Tokyo"}[g%2], setting)
		require.Equal(t, int64(g)*1000000000, i8)
		require.Equal(t, float64(g)/4, f)
		require.Equal(t, float64(g)+0.25, n)
		require.Equal(t, fmt.Sprintf("s%d", g), s)
		require.Equal(t, fmt.Sprintf("v%d", g), v)
		require.Equal(t, g%2 == 0, b)
		require.True(t, start.AddDate(0, 0, g).Equal(d), "%v", d)
		require.True(t, start.Add(time.Duration(g)*time.Minute).Equal(ts), "%v", ts)
		require.True(t, start.Add(time.Duration(g)*time.Hour).Equal(tstz), "%v", tstz)
		require.Equal(t, pgtype.Interval{Days: int32(g), Valid: true}, iv)
		require.Equal(t, fmt.Sprintf("00000000-0000-0000-0000-%012d", g), u)
		require.Equal(t, map[string]any{"g": float64(g)}, j)
		require.Equal(t, []byte{0x01, 0xff}, by)
	}
	require.NoError(t, result.Err())
	require.Equal(t, rows, g)

	// count(*) has a GMS type, and an untyped literal the unknown type.
	result, err = conn.Current.Query(ctx, "SELECT id % 500, count(*), 'abc' FROM ext GROUP BY id % 500 ORDER BY 1")
	require.NoError(t, err)
	defer result.Close()
	groups := 0
	for result.Next() {
		var group int32
		var count int64
		var literal string
		require.NoError(t, result.Scan(&group, &count, &literal))
		require.Equal(t, int32(groups), group)
		require.Equal(t, int64(rows/500), count)
		require.Equal(t, "abc", literal)
		groups++
	}
	require.NoError(t, result.Err())
	require.Equal(t, 500, groups)
}
