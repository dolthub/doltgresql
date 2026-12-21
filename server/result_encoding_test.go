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

package server

import (
	"context"
	"testing"
	"time"

	"github.com/cockroachdb/apd/v3"
	"github.com/dolthub/dolt/go/libraries/doltcore/sqle"
	"github.com/dolthub/dolt/go/libraries/doltcore/sqle/dsess"
	"github.com/dolthub/go-mysql-server/sql"
	gmstypes "github.com/dolthub/go-mysql-server/sql/types"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"

	"github.com/dolthub/doltgresql/core"
	"github.com/dolthub/doltgresql/core/id"
	"github.com/dolthub/doltgresql/postgres/parser/duration"
	"github.com/dolthub/doltgresql/server/config"
	"github.com/dolthub/doltgresql/server/initialization"
	"github.com/dolthub/doltgresql/server/settings"
	pgtypes "github.com/dolthub/doltgresql/server/types"
	"github.com/dolthub/doltgresql/servercfg"
)

// newEncodingTestContext returns a context with a Doltgres session in UTC and the ISO DateStyle.
func newEncodingTestContext(t *testing.T) *sql.Context {
	initialization.InitializeProcess(nil, servercfg.DefaultServerConfig())
	vars := sqle.NewEngineVariables()
	config.InitWithRegistry(vars.System)
	sess := &dsess.DoltSession{Session: sql.NewBaseSessionWithVariables(vars)}
	ctx := sql.NewContextWithVariables(context.Background(), vars, sql.WithSession(sess))
	require.NoError(t, settings.Set(ctx, "TimeZone", "UTC", false, false))
	require.NoError(t, settings.Set(ctx, "DateStyle", "ISO, MDY", false, false))
	return ctx
}

// sessionlessContext returns a copy of |ctx| whose session is a sessionlessEncoding with |cfg|.
func sessionlessContext(ctx *sql.Context, cfg *core.OutputConfig) *sql.Context {
	encodeCtx := ctx.WithContext(ctx.Context)
	encodeCtx.Session = &sessionlessEncoding{cfg: cfg, logger: logrus.NewEntry(logrus.StandardLogger())}
	return encodeCtx
}

func TestEncodesWithoutSession(t *testing.T) {
	ctx := newEncodingTestContext(t)
	domain := &pgtypes.DoltgresType{ID: id.NewType("public", "posint"), TypType: pgtypes.TypeType_Domain, BaseTypeType: pgtypes.Int32}
	safe := sql.Schema{
		{Name: "b", Type: pgtypes.Bool},
		{Name: "i", Type: pgtypes.Int32},
		{Name: "n", Type: pgtypes.Numeric},
		{Name: "t", Type: pgtypes.Text},
		{Name: "v", Type: pgtypes.VarChar},
		{Name: "u", Type: pgtypes.Uuid},
		{Name: "j", Type: pgtypes.JsonB},
		{Name: "d", Type: pgtypes.Date},
		{Name: "ts", Type: pgtypes.Timestamp},
		{Name: "tstz", Type: pgtypes.TimestampTZ},
		{Name: "iv", Type: pgtypes.Interval},
		{Name: "rt", Type: pgtypes.Regtype},
		{Name: "unk", Type: pgtypes.Unknown},
		{Name: "dom", Type: domain},
		{Name: "count", Type: gmstypes.Int64},
		{Name: "u64", Type: gmstypes.Uint64},
		{Name: "dec", Type: gmstypes.MustCreateDecimalType(10, 2)},
	}
	require.True(t, encodesWithoutSession(ctx, safe, make([]int16, len(safe))))

	extension := &pgtypes.DoltgresType{ID: id.NewType("public", "vector"), TypType: pgtypes.TypeType_Base}
	enum := &pgtypes.DoltgresType{ID: id.NewType("public", "mood"), TypType: pgtypes.TypeType_Enum}
	regclassDomain := &pgtypes.DoltgresType{ID: id.NewType("public", "rel"), TypType: pgtypes.TypeType_Domain, BaseTypeType: pgtypes.Regclass}
	for _, test := range []struct {
		name string
		typ  sql.Type
	}{
		{"regclass", pgtypes.Regclass},
		{"regproc", pgtypes.Regproc},
		{"regprocedure", pgtypes.Regprocedure},
		{"record", pgtypes.Record},
		{"array", pgtypes.Int32Array},
		{"extension type", extension},
		{"enum", enum},
		{"domain over regclass", regclassDomain},
		{"GMS string type", gmstypes.Text},
		{"GMS bit type", gmstypes.MustCreateBitType(8)},
	} {
		t.Run(test.name, func(t *testing.T) {
			schema := append(sql.Schema{{Name: "i", Type: pgtypes.Int32}}, &sql.Column{Name: "c", Type: test.typ})
			require.False(t, encodesWithoutSession(ctx, schema, []int16{0, 0}), "text")
			require.False(t, encodesWithoutSession(ctx, schema, []int16{1, 1}), "binary")
		})
	}
	t.Run("binary format", func(t *testing.T) {
		require.True(t, encodesWithoutSession(ctx, safe, make([]int16, len(safe))))
		mixed := make([]int16, len(safe))
		for i := range mixed {
			mixed[i] = int16(i % 2)
		}
		require.True(t, encodesWithoutSession(ctx, safe, mixed))
	})
}

// TestEncodeWithoutSessionMatchesSession checks that every type that may be encoded off the session's goroutine is
// written the same there, in text and in binary, as on the session's goroutine.
func TestEncodeWithoutSessionMatchesSession(t *testing.T) {
	ctx := newEncodingTestContext(t)
	numericTypmod, err := pgtypes.GetTypmodFromNumericPrecisionAndScale(10, 2)
	require.NoError(t, err)
	values := []struct {
		typ   *pgtypes.DoltgresType
		input any // a string is read with the type's input function; anything else is used as the value
	}{
		{pgtypes.Bool, "t"},
		{pgtypes.Int16, "-12"},
		{pgtypes.Int32, "123456"},
		{pgtypes.Int64, "-1234567890123"},
		{pgtypes.Oid, "42"},
		{pgtypes.Xid, "7"},
		{pgtypes.Cid, "3"},
		{pgtypes.Tid, "(1,2)"},
		{pgtypes.Float32, "1.5"},
		{pgtypes.Float64, "-2.25e10"},
		{pgtypes.Numeric, "123.456"},
		{pgtypes.Numeric.WithAttTypMod(numericTypmod), "123.45"},
		{pgtypes.Text, "hello"},
		{pgtypes.VarChar, "world"},
		{pgtypes.VarChar.WithAttTypMod(10 + 4), "short"},
		{pgtypes.BpChar.WithAttTypMod(6 + 4), "ab"},
		{pgtypes.Name, "a_name"},
		{pgtypes.InternalChar, "c"},
		{pgtypes.Bytea, "\\x0102ff"},
		{pgtypes.Uuid, "a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11"},
		{pgtypes.Inet, "192.168.0.1/24"},
		{pgtypes.Bit.WithAttTypMod(3), "101"},
		{pgtypes.VarBit, "10110"},
		{pgtypes.Json, `{"a": [1, 2]}`},
		{pgtypes.JsonB, `{"b": {"c": true}}`},
		{pgtypes.Xml, "<a>x</a>"},
		{pgtypes.Time, "12:34:56.789"},
		{pgtypes.TimeTZ, "12:34:56+02"},
		{pgtypes.Date, "2024-01-15"},
		{pgtypes.Timestamp, "2024-01-15 12:34:56.789"},
		{pgtypes.TimestampTZ, "2024-01-15 12:34:56.789+00"},
		{pgtypes.Interval, "1 year 2 mons 3 days 04:05:06.5"},
		{pgtypes.Regtype, "integer"},
		// The input functions of these read the catalog.
		{pgtypes.Regnamespace, id.NewNamespace("pg_catalog").AsId()},
		{pgtypes.Regrole, id.NewOID(10).AsId()},
		{pgtypes.Unknown, "abc"},
	}
	// GMS number types, such as those of count(*), with values of the Go types GMS gives them.
	gmsValues := []struct {
		typ sql.Type
		val any
	}{
		{gmstypes.Boolean, int8(1)},
		{gmstypes.Int8, int8(-5)},
		{gmstypes.Int16, int16(300)},
		{gmstypes.Int32, int32(-70000)},
		{gmstypes.Int64, int64(1234567890123)},
		{gmstypes.Uint8, uint8(200)},
		{gmstypes.Uint32, uint32(4000000000)},
		{gmstypes.Uint64, uint64(18000000000000000000)},
		{gmstypes.Float32, float32(1.5)},
		{gmstypes.Float64, float64(-2.25)},
		{gmstypes.MustCreateDecimalType(10, 2), apd.New(1234567, -2)},
	}
	schema := make(sql.Schema, 0, len(values)+len(gmsValues))
	row := make(sql.Row, 0, len(values)+len(gmsValues))
	for _, v := range gmsValues {
		schema = append(schema, &sql.Column{Name: v.typ.String(), Type: v.typ})
		row = append(row, v.val)
	}
	for _, v := range values {
		require.True(t, v.typ.EncodesWithoutSession(), v.typ.String())
		val := v.input
		if input, ok := v.input.(string); ok {
			val, err = v.typ.IoInput(ctx, input)
			require.NoError(t, err, v.typ.String())
		}
		schema = append(schema, &sql.Column{Name: v.typ.String(), Type: v.typ})
		row = append(row, val)
	}
	cfg, err := core.GetOutputConfig(ctx)
	require.NoError(t, err)
	for _, format := range []int16{1, 0} {
		formatCodes := make([]int16, len(schema))
		for i := range formatCodes {
			formatCodes[i] = format
		}
		// Off the session's goroutine first, so that only encodesWithoutSession has resolved the functions it uses.
		require.True(t, encodesWithoutSession(ctx, schema, formatCodes))
		offSession := make([][]byte, len(row))
		require.NoError(t, rowToBytesInto(sessionlessContext(ctx, cfg), schema, row, formatCodes, offSession))
		onSession := make([][]byte, len(row))
		require.NoError(t, rowToBytesInto(ctx, schema, row, formatCodes, onSession))
		for i := range row {
			require.Equal(t, onSession[i], offSession[i], "format %d, %s", format, schema[i].Name)
		}
	}
}

func TestEncodeWithoutSessionUsesSnapshot(t *testing.T) {
	ctx := newEncodingTestContext(t)
	schema := sql.Schema{
		{Name: "d", Type: pgtypes.Date},
		{Name: "tstz", Type: pgtypes.TimestampTZ},
		{Name: "iv", Type: pgtypes.Interval},
	}
	formatCodes := make([]int16, len(schema))
	require.True(t, encodesWithoutSession(ctx, schema, formatCodes))
	row := sql.Row{
		time.Date(2024, 1, 15, 0, 0, 0, 0, time.UTC),
		time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC),
		duration.MakeDuration(0, 3, 14), // 1 year 2 mons 3 days
	}

	// The snapshot is taken from the session before its settings change, and rows are encoded with it.
	require.NoError(t, settings.Set(ctx, "TimeZone", "Asia/Tokyo", false, false))
	require.NoError(t, settings.Set(ctx, "DateStyle", "German, DMY", false, false))
	require.NoError(t, settings.Set(ctx, "IntervalStyle", "iso_8601", false, false))
	cfg, err := core.GetOutputConfig(ctx)
	require.NoError(t, err)
	require.NoError(t, settings.Set(ctx, "TimeZone", "UTC", false, false))
	require.NoError(t, settings.Set(ctx, "DateStyle", "ISO, MDY", false, false))
	require.NoError(t, settings.Set(ctx, "IntervalStyle", "postgres", false, false))

	out := make([][]byte, len(row))
	require.NoError(t, rowToBytesInto(sessionlessContext(ctx, cfg), schema, row, formatCodes, out))
	require.Equal(t, []string{"15.01.2024", "15.01.2024 21:00:00+09", "P1Y2M3D"}, []string{string(out[0]), string(out[1]), string(out[2])})
}

func TestEncodeWithoutSessionFailsOnSessionUse(t *testing.T) {
	ctx := newEncodingTestContext(t)
	cfg, err := core.GetOutputConfig(ctx)
	require.NoError(t, err)
	// GMS string types read the session's character set, so encodesWithoutSession never allows them. If one got
	// through, encoding panics rather than using the session.
	schema := sql.Schema{{Name: "s", Type: gmstypes.Text}}
	require.Panics(t, func() {
		_ = rowToBytesInto(sessionlessContext(ctx, cfg), schema, sql.Row{"abc"}, []int16{0}, make([][]byte, 1))
	})
}
