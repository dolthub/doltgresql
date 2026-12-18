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

package duration

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestFormatWithStyle checks each IntervalStyle against the output of PostgreSQL 16, which was produced by casting
// (interval '1 month' * <months> + interval '1 day' * <days> + interval '1 microsecond' * <micros>) to text under each
// style. The value is built by arithmetic because IntervalStyle also changes how a literal is read.
func TestFormatWithStyle(t *testing.T) {
	tests := []struct {
		months, days, micros int64
		postgres             string
		postgresVerbose      string
		sqlStandard          string
		iso8601              string
	}{
		{0, 0, 0, "00:00:00", "@ 0", "0", "PT0S"},
		{14, 0, 0, "1 year 2 mons", "@ 1 year 2 mons", "1-2", "P1Y2M"},
		{-14, 0, 0, "-1 years -2 mons", "@ 1 year 2 mons ago", "-1-2", "P-1Y-2M"},
		{12, 0, 0, "1 year", "@ 1 year", "1-0", "P1Y"},
		{1, 0, 0, "1 mon", "@ 1 mon", "0-1", "P1M"},
		{-1, 0, 0, "-1 mons", "@ 1 mon ago", "-0-1", "P-1M"},
		{0, 1, 0, "1 day", "@ 1 day", "1 0:00:00", "P1D"},
		{0, -1, 0, "-1 days", "@ 1 day ago", "-1 0:00:00", "P-1D"},
		{0, 3, 0, "3 days", "@ 3 days", "3 0:00:00", "P3D"},
		{0, 0, 1000000, "00:00:01", "@ 1 sec", "0:00:01", "PT1S"},
		{0, 0, -1000000, "-00:00:01", "@ 1 sec ago", "-0:00:01", "PT-1S"},
		{0, 0, 500000, "00:00:00.5", "@ 0.5 secs", "0:00:00.5", "PT0.5S"},
		{0, 0, -500000, "-00:00:00.5", "@ 0.5 secs ago", "-0:00:00.5", "PT-0.5S"},
		{0, 0, 1, "00:00:00.000001", "@ 0.000001 secs", "0:00:00.000001", "PT0.000001S"},
		{0, 0, -1, "-00:00:00.000001", "@ 0.000001 secs ago", "-0:00:00.000001", "PT-0.000001S"},
		{0, 0, 3723000001, "01:02:03.000001", "@ 1 hour 2 mins 3.000001 secs", "1:02:03.000001", "PT1H2M3.000001S"},
		{0, 0, -3723000001, "-01:02:03.000001", "@ 1 hour 2 mins 3.000001 secs ago", "-1:02:03.000001", "PT-1H-2M-3.000001S"},
		{0, 0, 90061000000, "25:01:01", "@ 25 hours 1 min 1 sec", "25:01:01", "PT25H1M1S"},
		{0, 0, 360000000000000, "100000:00:00", "@ 100000 hours", "100000:00:00", "PT100000H"},
		{14, 3, 14706000000, "1 year 2 mons 3 days 04:05:06", "@ 1 year 2 mons 3 days 4 hours 5 mins 6 secs", "+1-2 +3 +4:05:06", "P1Y2M3DT4H5M6S"},
		{-14, -3, -14706000000, "-1 years -2 mons -3 days -04:05:06", "@ 1 year 2 mons 3 days 4 hours 5 mins 6 secs ago", "-1-2 -3 -4:05:06", "P-1Y-2M-3DT-4H-5M-6S"},
		{-22, 44, 0, "-1 years -10 mons +44 days", "@ 1 year 10 mons -44 days ago", "-1-10 +44 +0:00:00", "P-1Y-10M44D"},
		{-20, 24, 94455769533, "-1 years -8 mons +24 days 26:14:15.769533", "@ 1 year 8 mons -24 days -26 hours -14 mins -15.769533 secs ago", "-1-8 +24 +26:14:15.769533", "P-1Y-8M24DT26H14M15.769533S"},
		{-5, 15, -8526139262, "-5 mons +15 days -02:22:06.139262", "@ 5 mons -15 days 2 hours 22 mins 6.139262 secs ago", "-0-5 +15 -2:22:06.139262", "P-5M15DT-2H-22M-6.139262S"},
		{0, 1, -3600000000, "1 day -01:00:00", "@ 1 day -1 hours", "+0-0 +1 -1:00:00", "P1DT-1H"},
		{0, -1, 3600000000, "-1 days +01:00:00", "@ 1 day -1 hours ago", "+0-0 -1 +1:00:00", "P-1DT1H"},
		{1, -1, 0, "1 mon -1 days", "@ 1 mon -1 days", "+0-1 -1 +0:00:00", "P1M-1D"},
		{-1, 1, 0, "-1 mons +1 day", "@ 1 mon -1 days ago", "-0-1 +1 +0:00:00", "P-1M1D"},
		{1, 0, -1000000, "1 mon -00:00:01", "@ 1 mon -1 sec", "+0-1 +0 -0:00:01", "P1MT-1S"},
		{-1, 0, 1000000, "-1 mons +00:00:01", "@ 1 mon -1 sec ago", "-0-1 +0 +0:00:01", "P-1MT1S"},
		{0, 2, -500000, "2 days -00:00:00.5", "@ 2 days -0.5 secs", "+0-0 +2 -0:00:00.5", "P2DT-0.5S"},
		{0, -2, 500000, "-2 days +00:00:00.5", "@ 2 days -0.5 secs ago", "+0-0 -2 +0:00:00.5", "P-2DT0.5S"},
		{0, 0, 60000000, "00:01:00", "@ 1 min", "0:01:00", "PT1M"},
		{0, 0, -60000000, "-00:01:00", "@ 1 min ago", "-0:01:00", "PT-1M"},
		{13, -2, 61500000, "1 year 1 mon -2 days +00:01:01.5", "@ 1 year 1 mon -2 days 1 min 1.5 secs", "+1-1 -2 +0:01:01.5", "P1Y1M-2DT1M1.5S"},
		{0, 0, 1500000, "00:00:01.5", "@ 1.5 secs", "0:00:01.5", "PT1.5S"},
		{-3, 0, 0, "-3 mons", "@ 3 mons ago", "-0-3", "P-3M"},
		{0, 0, 86400000000, "24:00:00", "@ 24 hours", "24:00:00", "PT24H"},
		{25, 0, 10000, "2 years 1 mon 00:00:00.01", "@ 2 years 1 mon 0.01 secs", "+2-1 +0 +0:00:00.01", "P2Y1MT0.01S"},
		{-25, -10, -10000, "-2 years -1 mons -10 days -00:00:00.01", "@ 2 years 1 mon 10 days 0.01 secs ago", "-2-1 -10 -0:00:00.01", "P-2Y-1M-10DT-0.01S"},
	}
	for _, test := range tests {
		d := MakeDuration(test.micros*nanosInMicro, test.days, test.months)
		name := fmt.Sprintf("%d months %d days %d micros", test.months, test.days, test.micros)
		require.Equal(t, test.postgres, d.StringWithStyle(IntervalStylePostgres), name)
		require.Equal(t, test.postgresVerbose, d.StringWithStyle(IntervalStylePostgresVerbose), name)
		require.Equal(t, test.sqlStandard, d.StringWithStyle(IntervalStyleSQLStandard), name)
		require.Equal(t, test.iso8601, d.StringWithStyle(IntervalStyleISO8601), name)
	}
}

func TestParseIntervalStyle(t *testing.T) {
	for name, want := range map[string]IntervalStyle{
		"postgres":         IntervalStylePostgres,
		"postgres_verbose": IntervalStylePostgresVerbose,
		"sql_standard":     IntervalStyleSQLStandard,
		"iso_8601":         IntervalStyleISO8601,
	} {
		got, ok := ParseIntervalStyle(name)
		require.True(t, ok, name)
		require.Equal(t, want, got, name)
	}
	_, ok := ParseIntervalStyle("sql")
	require.False(t, ok)
}
