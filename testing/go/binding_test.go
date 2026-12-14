// Copyright 2025 Dolthub, Inc.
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
	"encoding/binary"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBindingWithOidZero tests the behavior of binding parameters when the client specifies a zero OID for any of
// the parameters.
func TestBindingWithOidZero(t *testing.T) {
	// Start up a test server
	ctx, connection, controller := CreateServer(t, "postgres")
	defer func() {
		connection.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()
	conn := connection.Default

	// Create a table to insert into
	_, err := connection.Exec(ctx, "CREATE TABLE my_table (id INT, name varchar(100));")
	require.NoError(t, err)

	args := [][]byte{
		[]byte(strconv.Itoa(42)),
		[]byte("Alice"),
	}
	paramOIDs := []uint32{0, pgtype.TextOID}
	paramFormats := []int16{0, 0}
	sql := "INSERT INTO my_table (id, name) VALUES ($1, $2);"

	// Execute a query with the zero OID and assert that we don't get an error
	resultReader := conn.PgConn().ExecParams(ctx, sql, args, paramOIDs, paramFormats, nil)
	result := resultReader.Read()
	require.NoError(t, result.Err)

	// The explicitly-typed parameter ($2) must be honored rather than discarded, and the
	// inferred parameter ($1) must resolve correctly, so the row must round-trip intact.
	var id int32
	var name string
	require.NoError(t, conn.QueryRow(ctx, "SELECT id, name FROM my_table").Scan(&id, &name))
	assert.Equal(t, int32(42), id)
	assert.Equal(t, "Alice", name)
}

// TestBindingInsertSelectWithOidZero verifies that INSERT target columns supply
// types for otherwise untyped parameters in a SELECT source.
func TestBindingInsertSelectWithOidZero(t *testing.T) {
	ctx, connection, controller := CreateServer(t, "postgres")
	defer func() {
		connection.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()
	conn := connection.Default

	_, err := connection.Exec(ctx, "CREATE TABLE t (id INT PRIMARY KEY, v BIGINT, label TEXT);")
	require.NoError(t, err)

	sql := "INSERT INTO t (id, v, label) SELECT $1, $2, $3"
	description, err := conn.PgConn().Prepare(ctx, "insert_select", sql, nil)
	require.NoError(t, err)
	assert.Equal(t, []uint32{pgtype.Int4OID, pgtype.Int8OID, pgtype.TextOID}, description.ParamOIDs)

	args := [][]byte{[]byte("12"), []byte("9223372036854775806"), []byte("inserted")}
	paramOIDs := []uint32{0, 0, 0}
	paramFormats := []int16{0, 0, 0}
	result := conn.PgConn().ExecParams(ctx,
		sql,
		args, paramOIDs, paramFormats, nil).Read()
	require.NoError(t, result.Err)

	var id int32
	var value int64
	var label string
	require.NoError(t, conn.QueryRow(ctx, "SELECT id, v, label FROM t").Scan(&id, &value, &label))
	assert.Equal(t, int32(12), id)
	assert.Equal(t, int64(9223372036854775806), value)
	assert.Equal(t, "inserted", label)
}

// TestBindingUnknownOidPrimaryKeyLookup verifies primary key lookups with a parameter that the client declares with the
// unknown type, as Npgsql does for NpgsqlDbType.Unknown (https://github.com/dolthub/doltgresql/issues/3748).
func TestBindingUnknownOidPrimaryKeyLookup(t *testing.T) {
	ctx, connection, controller := CreateServer(t, "postgres")
	defer func() {
		connection.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()
	conn := connection.Default

	_, err := connection.Exec(ctx, "CREATE TABLE npk (n NUMERIC PRIMARY KEY, v TEXT);")
	require.NoError(t, err)
	_, err = connection.Exec(ctx, "INSERT INTO npk VALUES (1, 'a'), (2, 'b'), (1.5, 'c');")
	require.NoError(t, err)

	paramOIDs := []uint32{pgtype.UnknownOID}
	paramFormats := []int16{0}
	for _, test := range []struct {
		key      string
		expected []string
	}{
		{key: "1", expected: []string{"a"}},
		{key: "1.50", expected: []string{"c"}},
		{key: "3", expected: nil},
	} {
		result := conn.PgConn().ExecParams(ctx, "SELECT v FROM npk WHERE n = $1;", [][]byte{[]byte(test.key)}, paramOIDs,
			paramFormats, nil).Read()
		require.NoError(t, result.Err)
		var values []string
		for _, row := range result.Rows {
			values = append(values, string(row[0]))
		}
		assert.Equal(t, test.expected, values, "key %s", test.key)
	}

	result := conn.PgConn().ExecParams(ctx, "UPDATE npk SET v = 'z' WHERE n = $1;", [][]byte{[]byte("1")}, paramOIDs,
		paramFormats, nil).Read()
	require.NoError(t, result.Err)
	assert.Equal(t, int64(1), result.CommandTag.RowsAffected())

	var v string
	require.NoError(t, conn.QueryRow(ctx, "SELECT v FROM npk WHERE n = 1;").Scan(&v))
	assert.Equal(t, "z", v)
}

// TestBindingBinaryNumeric verifies numeric parameters sent in the binary format, including the zero value that
// Npgsql sends with no digits (https://github.com/dolthub/doltgresql/issues/3747).
func TestBindingBinaryNumeric(t *testing.T) {
	ctx, connection, controller := CreateServer(t, "postgres")
	defer func() {
		connection.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()
	conn := connection.Default

	encodeNumeric := func(weight int16, sign uint16, dscale int16, digits ...int16) []byte {
		data := make([]byte, 8+2*len(digits))
		binary.BigEndian.PutUint16(data[0:], uint16(len(digits)))
		binary.BigEndian.PutUint16(data[2:], uint16(weight))
		binary.BigEndian.PutUint16(data[4:], sign)
		binary.BigEndian.PutUint16(data[6:], uint16(dscale))
		for i, digit := range digits {
			binary.BigEndian.PutUint16(data[8+2*i:], uint16(digit))
		}
		return data
	}
	paramOIDs := []uint32{pgtype.NumericOID}
	paramFormats := []int16{1}
	for _, test := range []struct {
		name     string
		param    []byte
		expected string
	}{
		{name: "zero", param: encodeNumeric(0, 0, 0), expected: "0"},
		{name: "zero with scale", param: encodeNumeric(0, 0, 1), expected: "0.0"},
		{name: "small fraction", param: encodeNumeric(-2, 0, 8, 1), expected: "0.00000001"},
		{name: "negative", param: encodeNumeric(0, 0x4000, 1, 12, 5000), expected: "-12.5"},
		{name: "trailing zero digits", param: encodeNumeric(1, 0, 0, 1), expected: "10000"},
		{name: "NaN", param: encodeNumeric(0, 0xC000, 0), expected: "NaN"},
		{name: "infinity", param: encodeNumeric(0, 0xD000, 0), expected: "Infinity"},
		{name: "negative infinity", param: encodeNumeric(0, 0xF000, 0), expected: "-Infinity"},
		{name: "negative zero", param: encodeNumeric(0, 0x4000, 0), expected: "0"},
		{name: "negative zero with scale", param: encodeNumeric(0, 0x4000, 2), expected: "0.00"},
		{name: "zero with nonzero weight", param: encodeNumeric(-3, 0, 2), expected: "0.00"},
		{name: "max digit", param: encodeNumeric(0, 0, 0, 9999), expected: "9999"},
		{name: "integer and fraction", param: encodeNumeric(0, 0, 4, 1, 1), expected: "1.0001"},
		{name: "scale pads fraction", param: encodeNumeric(0, 0, 6, 1, 5000), expected: "1.500000"},
		{name: "scale truncates fraction", param: encodeNumeric(0, 0, 2, 1, 5678), expected: "1.56"},
		{name: "scale truncates negative fraction", param: encodeNumeric(0, 0x4000, 2, 1, 5678), expected: "-1.56"},
		{name: "scale truncates to negative zero", param: encodeNumeric(-2, 0x4000, 2, 1), expected: "0.00"},
		{name: "integer with internal zero digit", param: encodeNumeric(2, 0, 0, 1, 0, 1), expected: "100000001"},
		{name: "large weight", param: encodeNumeric(5, 0, 0, 12), expected: "12" + strings.Repeat("0", 20)},
		{name: "beyond int64", param: encodeNumeric(5, 0, 0, 9223, 3720, 3685, 4775, 8080, 1234),
			expected: "922337203685477580801234"},
		{name: "beyond int64 with fraction", param: encodeNumeric(4, 0x4000, 4, 1, 2, 3, 4, 5, 6),
			expected: "-10002000300040005.0006"},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := conn.PgConn().ExecParams(ctx, "SELECT $1::numeric::text;", [][]byte{test.param}, paramOIDs,
				paramFormats, nil).Read()
			require.NoError(t, result.Err)
			require.Len(t, result.Rows, 1)
			assert.Equal(t, test.expected, string(result.Rows[0][0]))
		})
	}

	_, err := connection.Exec(ctx, "CREATE TABLE t (id INT PRIMARY KEY, n NUMERIC);")
	require.NoError(t, err)
	result := conn.PgConn().ExecParams(ctx, "INSERT INTO t VALUES (1, $1);", [][]byte{encodeNumeric(0, 0, 0)}, paramOIDs,
		paramFormats, nil).Read()
	require.NoError(t, result.Err)
	var n string
	require.NoError(t, conn.QueryRow(ctx, "SELECT n::text FROM t WHERE id = 1;").Scan(&n))
	assert.Equal(t, "0", n)

	withDigitCount := func(data []byte, ndigits int16) []byte {
		binary.BigEndian.PutUint16(data[0:], uint16(ndigits))
		return data
	}
	for _, test := range []struct {
		name          string
		param         []byte
		expectedError string
	}{
		{name: "invalid sign", param: encodeNumeric(0, 0x1234, 0), expectedError: "invalid sign"},
		{name: "sign with extra bits", param: encodeNumeric(0, 0x4001, 0), expectedError: "invalid sign"},
		{name: "truncated header", param: []byte{0, 0, 0, 0}, expectedError: "insufficient data left in message"},
		{name: "single byte", param: []byte{0}, expectedError: "insufficient data left in message"},
		{name: "missing digits", param: withDigitCount(encodeNumeric(0, 0, 0, 1), 2),
			expectedError: "insufficient data left in message"},
		{name: "truncated digit", param: encodeNumeric(0, 0, 0, 1)[:9], expectedError: "insufficient data left in message"},
		{name: "negative digit count", param: withDigitCount(encodeNumeric(0, 0, 0), -1),
			expectedError: "invalid length"},
		{name: "negative scale", param: encodeNumeric(0, 0, -1, 1), expectedError: "invalid scale"},
		{name: "digit too large", param: encodeNumeric(0, 0, 0, 10000), expectedError: "invalid digit"},
		{name: "negative digit", param: encodeNumeric(0, 0, 0, -1), expectedError: "invalid digit"},
		{name: "invalid digit after valid digit", param: encodeNumeric(1, 0, 0, 1, 10000), expectedError: "invalid digit"},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := conn.PgConn().ExecParams(ctx, "SELECT $1::numeric;", [][]byte{test.param}, paramOIDs,
				paramFormats, nil).Read()
			require.ErrorContains(t, result.Err, test.expectedError)
		})
	}

	// The connection must remain usable after rejecting malformed parameters.
	result = conn.PgConn().ExecParams(ctx, "SELECT $1::numeric::text;", [][]byte{encodeNumeric(0, 0, 0, 7)}, paramOIDs,
		paramFormats, nil).Read()
	require.NoError(t, result.Err)
	require.Len(t, result.Rows, 1)
	assert.Equal(t, "7", string(result.Rows[0][0]))
}

// TestBindingInt4ToBigintWithUntypedNull is a regression test for
// https://github.com/dolthub/doltgresql/issues/2973: an int4-typed parameter bound to
// a BIGINT column was silently corrupted whenever the same statement also had an untyped
// (OID 0) NULL parameter.
func TestBindingInt4ToBigintWithUntypedNull(t *testing.T) {
	ctx, connection, controller := CreateServer(t, "postgres")
	defer func() {
		connection.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()
	conn := connection.Default

	_, err := connection.Exec(ctx, "CREATE TABLE t1 (a BIGINT, b INT, f BOOLEAN);")
	require.NoError(t, err)

	aBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(aBytes, 1)
	bBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(bBytes, 2)

	// $1 is explicitly int4 and 4 bytes wide even though it targets a BIGINT column;
	// $3 is an untyped NULL (OID 0).
	args := [][]byte{aBytes, bBytes, nil}
	paramOIDs := []uint32{pgtype.Int4OID, pgtype.Int4OID, 0}
	paramFormats := []int16{1, 1, 1}
	sql := "INSERT INTO t1 (a, b, f) VALUES ($1, $2, $3);"

	resultReader := conn.PgConn().ExecParams(ctx, sql, args, paramOIDs, paramFormats, nil)
	result := resultReader.Read()
	require.NoError(t, result.Err)

	rows, err := conn.Query(ctx, "SELECT a, b, f FROM t1")
	require.NoError(t, err)
	defer rows.Close()
	require.True(t, rows.Next())
	var a int64
	var b int32
	var f *bool
	require.NoError(t, rows.Scan(&a, &b, &f))
	assert.Equal(t, int64(1), a)
	assert.Equal(t, int32(2), b)
	assert.Nil(t, f)
	assert.False(t, rows.Next())
}

// TestBindingWhereClauseInt4ToBigintWithUntypedNull is a regression test for
// https://github.com/dolthub/doltgresql/issues/2973, triggered via a WHERE-clause comparison
// rather than an INSERT VALUES tuple. go-mysql-server's planbuilder (sql/planbuilder/scalar.go,
// buildScalar) assigns a bindvar's inferred type from whatever column it's compared against, so
// this is a distinct code path from the INSERT case but the same underlying corruption class.
func TestBindingWhereClauseInt4ToBigintWithUntypedNull(t *testing.T) {
	ctx, connection, controller := CreateServer(t, "postgres")
	defer func() {
		connection.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()
	conn := connection.Default

	_, err := connection.Exec(ctx, "CREATE TABLE t2 (a BIGINT, f BOOLEAN);")
	require.NoError(t, err)
	_, err = connection.Exec(ctx, "INSERT INTO t2 VALUES (1, true), (2, false);")
	require.NoError(t, err)

	aBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(aBytes, 1)

	// $1 is explicitly int4 and compared against a BIGINT column; $2 is an untyped NULL,
	// referenced elsewhere in the WHERE clause so the statement actually binds it.
	args := [][]byte{aBytes, nil}
	paramOIDs := []uint32{pgtype.Int4OID, 0}
	paramFormats := []int16{1, 1}
	sql := "SELECT a, f FROM t2 WHERE a = $1 AND (f = $2 OR f IS NOT NULL);"

	resultReader := conn.PgConn().ExecParams(ctx, sql, args, paramOIDs, paramFormats, nil)
	result := resultReader.Read()
	require.NoError(t, result.Err)
	require.Len(t, result.Rows, 1)
	assert.Equal(t, "1", string(result.Rows[0][0]))
	assert.Equal(t, "t", string(result.Rows[0][1]))
}

// TestBindingUpdateInt4ToBigintWithUntypedNull is a regression test for
// https://github.com/dolthub/doltgresql/issues/2973, triggered via an UPDATE ... SET assignment
// rather than an INSERT VALUES tuple.
func TestBindingUpdateInt4ToBigintWithUntypedNull(t *testing.T) {
	ctx, connection, controller := CreateServer(t, "postgres")
	defer func() {
		connection.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()
	conn := connection.Default

	_, err := connection.Exec(ctx, "CREATE TABLE t3 (id INT PRIMARY KEY, a BIGINT, f BOOLEAN);")
	require.NoError(t, err)
	_, err = connection.Exec(ctx, "INSERT INTO t3 VALUES (1, 0, true);")
	require.NoError(t, err)

	aBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(aBytes, 42)

	// $1 is explicitly int4 and assigned to a BIGINT column; $2 is an untyped NULL.
	args := [][]byte{aBytes, nil}
	paramOIDs := []uint32{pgtype.Int4OID, 0}
	paramFormats := []int16{1, 1}
	sql := "UPDATE t3 SET a = $1, f = $2 WHERE id = 1;"

	resultReader := conn.PgConn().ExecParams(ctx, sql, args, paramOIDs, paramFormats, nil)
	result := resultReader.Read()
	require.NoError(t, result.Err)

	var a int64
	var f *bool
	require.NoError(t, conn.QueryRow(ctx, "SELECT a, f FROM t3 WHERE id = 1").Scan(&a, &f))
	assert.Equal(t, int64(42), a)
	assert.Nil(t, f)
}

// TestBindingFloat4ToDoubleWithUntypedNull is a regression test for
// https://github.com/dolthub/doltgresql/issues/2973, for a non-integer narrowing type pair
// (float4 -> float8/DOUBLE PRECISION).
func TestBindingFloat4ToDoubleWithUntypedNull(t *testing.T) {
	ctx, connection, controller := CreateServer(t, "postgres")
	defer func() {
		connection.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()
	conn := connection.Default

	_, err := connection.Exec(ctx, "CREATE TABLE t4 (a DOUBLE PRECISION, f BOOLEAN);")
	require.NoError(t, err)

	aBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(aBytes, math.Float32bits(3.5))

	// $1 is explicitly float4 and targets a DOUBLE PRECISION (float8) column; $2 is an
	// untyped NULL.
	args := [][]byte{aBytes, nil}
	paramOIDs := []uint32{pgtype.Float4OID, 0}
	paramFormats := []int16{1, 1}
	sql := "INSERT INTO t4 (a, f) VALUES ($1, $2);"

	resultReader := conn.PgConn().ExecParams(ctx, sql, args, paramOIDs, paramFormats, nil)
	result := resultReader.Read()
	require.NoError(t, result.Err)

	var a float64
	var f *bool
	require.NoError(t, conn.QueryRow(ctx, "SELECT a, f FROM t4").Scan(&a, &f))
	assert.Equal(t, float64(3.5), a)
	assert.Nil(t, f)
}

// TestBindingInt8ToIntColumnWithUntypedNull is a regression test for
// https://github.com/dolthub/doltgresql/issues/2973, for the mirror-image (narrowing) direction:
// the client explicitly declares $1 as int8 (8 bytes) even though it targets an INT (int4)
// column.
func TestBindingInt8ToIntColumnWithUntypedNull(t *testing.T) {
	ctx, connection, controller := CreateServer(t, "postgres")
	defer func() {
		connection.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()
	conn := connection.Default

	_, err := connection.Exec(ctx, "CREATE TABLE t5 (a INT, f BOOLEAN);")
	require.NoError(t, err)

	aBytes := make([]byte, 8)
	binary.BigEndian.PutUint64(aBytes, uint64(7))

	args := [][]byte{aBytes, nil}
	paramOIDs := []uint32{pgtype.Int8OID, 0}
	paramFormats := []int16{1, 1}
	sql := "INSERT INTO t5 (a, f) VALUES ($1, $2);"

	resultReader := conn.PgConn().ExecParams(ctx, sql, args, paramOIDs, paramFormats, nil)
	result := resultReader.Read()
	require.NoError(t, result.Err)

	var a int32
	var f *bool
	require.NoError(t, conn.QueryRow(ctx, "SELECT a, f FROM t5").Scan(&a, &f))
	assert.Equal(t, int32(7), a)
	assert.Nil(t, f)
}

// TestBindingShortParameterOIDsArray is a regression test for a defect found from
// https://github.com/dolthub/doltgresql/issues/2973: Postgres allows a Parse message's
// ParameterOIDs to specify types for only a prefix of the actual placeholders.
func TestBindingShortParameterOIDsArray(t *testing.T) {
	ctx, connection, controller := CreateServer(t, "postgres")
	defer func() {
		connection.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()
	conn := connection.Default

	_, err := connection.Exec(ctx, "CREATE TABLE t6 (a INT, b INT);")
	require.NoError(t, err)

	args := [][]byte{[]byte(strconv.Itoa(1)), []byte(strconv.Itoa(2))}
	// Only $1's OID is specified; $2 is omitted entirely rather than given an explicit 0.
	paramOIDs := []uint32{pgtype.Int4OID}
	paramFormats := []int16{0, 0}
	sql := "INSERT INTO t6 (a, b) VALUES ($1, $2);"

	resultReader := conn.PgConn().ExecParams(ctx, sql, args, paramOIDs, paramFormats, nil)
	result := resultReader.Read()
	require.NoError(t, result.Err)

	var a, b int32
	require.NoError(t, conn.QueryRow(ctx, "SELECT a, b FROM t6").Scan(&a, &b))
	assert.Equal(t, int32(1), a)
	assert.Equal(t, int32(2), b)
}

func TestIssue2386(t *testing.T) {
	// https://github.com/dolthub/doltgresql/issues/2386
	ctx, connection, controller := CreateServer(t, "postgres")
	defer func() {
		connection.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()
	conn := connection.Default
	_, err := connection.Exec(ctx, "CREATE TABLE users (id INT PRIMARY KEY, name TEXT NOT NULL);")
	require.NoError(t, err)
	_, err = connection.Exec(ctx, "INSERT INTO users VALUES (1, 'alice'), (2, 'bob'), (3, 'carol'), (4, 'dave');")
	require.NoError(t, err)
	targetIDs := []int32{1, 3}
	rows, err := conn.Query(ctx,
		`SELECT id, name FROM users WHERE id = ANY($1)`,
		targetIDs,
	)
	require.NoError(t, err)
	defer rows.Close()
	i := 0
	for rows.Next() {
		var id int32
		var name string
		err = rows.Scan(&id, &name)
		require.NoError(t, err)
		switch i {
		case 0:
			require.Equal(t, int32(1), id)
			require.Equal(t, "alice", name)
		case 1:
			require.Equal(t, int32(3), id)
			require.Equal(t, "carol", name)
		default:
			t.FailNow()
		}
		i++
	}
}

func TestBindingWithTextArray(t *testing.T) {
	ctx, connection, controller := CreateServer(t, "postgres")
	defer func() {
		connection.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()
	conn := connection.Default

	m := pgtype.NewMap()
	textArray := []string{"foo", "bar"}

	plan := m.PlanEncode(pgtype.TextArrayOID, pgtype.BinaryFormatCode, textArray)
	encodedArr, err := plan.Encode(textArray, nil)
	require.NoError(t, err)

	args := [][]byte{encodedArr}
	paramOIDs := []uint32{1009}
	paramFormats := []int16{1}
	sql := "SELECT $1::text[]"

	resultReader := conn.PgConn().ExecParams(ctx, sql, args, paramOIDs, paramFormats, nil)
	result := resultReader.Read()
	require.NoError(t, result.Err)
}

// TestBindingOnConflictDoUpdateWithUntypedNull tests bind var type inferrence for
// ON CONFLICT DO UPDATE statements.
func TestBindingOnConflictDoUpdateWithUntypedNull(t *testing.T) {
	ctx, connection, controller := CreateServer(t, "postgres")
	defer func() {
		connection.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()
	conn := connection.Default

	_, err := connection.Exec(ctx, "CREATE TABLE tconf (id INT PRIMARY KEY, a BIGINT, f BOOLEAN);")
	require.NoError(t, err)
	_, err = connection.Exec(ctx, "INSERT INTO tconf VALUES (1, 0, true);")
	require.NoError(t, err)

	aBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(aBytes, 42)

	// $1 is explicitly int4 and assigned to a BIGINT column via ON CONFLICT DO UPDATE;
	// $2 is an untyped NULL.
	args := [][]byte{aBytes, nil}
	paramOIDs := []uint32{pgtype.Int4OID, 0}
	paramFormats := []int16{1, 1}
	sql := "INSERT INTO tconf (id, a) VALUES (1, 0) ON CONFLICT (id) DO UPDATE SET a = $1, f = $2;"

	resultReader := conn.PgConn().ExecParams(ctx, sql, args, paramOIDs, paramFormats, nil)
	result := resultReader.Read()
	require.NoError(t, result.Err)

	var a int64
	var f *bool
	require.NoError(t, conn.QueryRow(ctx, "SELECT a, f FROM tconf WHERE id = 1").Scan(&a, &f))
	assert.Equal(t, int64(42), a)
	assert.Nil(t, f)
}

// TestBindingMultipleInferredAndExplicitOIDsInterleaved tests the OID-merge logic by interleaving
// multiple unspecified (OID 0) positions with multiple explicit, narrower-than-column OIDs.
func TestBindingMultipleInferredAndExplicitOIDsInterleaved(t *testing.T) {
	ctx, connection, controller := CreateServer(t, "postgres")
	defer func() {
		connection.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()
	conn := connection.Default

	_, err := connection.Exec(ctx, "CREATE TABLE t7 (a INT, b BIGINT, c INT, d DOUBLE PRECISION, e BOOLEAN);")
	require.NoError(t, err)

	bBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(bBytes, 22)
	dBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(dBytes, math.Float32bits(4.5))

	// $1 (-> a) and $3 (-> c) are unspecified (OID 0); $2 is explicit int4 targeting a BIGINT
	// column, $4 is explicit float4 targeting a DOUBLE PRECISION column, $5 is an untyped NULL.
	args := [][]byte{[]byte(strconv.Itoa(11)), bBytes, []byte(strconv.Itoa(33)), dBytes, nil}
	paramOIDs := []uint32{0, pgtype.Int4OID, 0, pgtype.Float4OID, 0}
	paramFormats := []int16{0, 1, 0, 1, 1}
	sql := "INSERT INTO t7 (a, b, c, d, e) VALUES ($1, $2, $3, $4, $5);"

	resultReader := conn.PgConn().ExecParams(ctx, sql, args, paramOIDs, paramFormats, nil)
	result := resultReader.Read()
	require.NoError(t, result.Err)

	var a, c int32
	var b int64
	var d float64
	var e *bool
	require.NoError(t, conn.QueryRow(ctx, "SELECT a, b, c, d, e FROM t7").Scan(&a, &b, &c, &d, &e))
	assert.Equal(t, int32(11), a)
	assert.Equal(t, int64(22), b)
	assert.Equal(t, int32(33), c)
	assert.Equal(t, float64(4.5), d)
	assert.Nil(t, e)
}

// TestBindingJSONBExtractPathTextWithUntypedParam tests that an untyped parameter
// compared against the result of `jsonb #>> text[]` is correctly inferred as JSONB (not TEXT).
// https://github.com/dolthub/doltgresql/issues/3012.
func TestBindingJSONBExtractPathTextWithUntypedParam(t *testing.T) {
	ctx, connection, controller := CreateServer(t, "postgres")
	defer func() {
		connection.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()
	conn := connection.Default

	_, err := connection.Exec(ctx, "CREATE TABLE t8 (id TEXT PRIMARY KEY, props JSONB);")
	require.NoError(t, err)
	_, err = connection.Exec(ctx, `INSERT INTO t8 VALUES ('a', '{"name":"Alice"}');`)
	require.NoError(t, err)

	// $1 is untyped (OID 0) and must be inferred as text, since `#>>` returns text even
	// though its left operand (props) is jsonb.
	args := [][]byte{[]byte("Alice")}
	paramOIDs := []uint32{0}
	paramFormats := []int16{0}
	sql := "SELECT count(*) FROM t8 WHERE props #>> array['name']::text[] = $1"

	resultReader := conn.PgConn().ExecParams(ctx, sql, args, paramOIDs, paramFormats, nil)
	result := resultReader.Read()
	require.NoError(t, result.Err)
	require.Len(t, result.Rows, 1)
	assert.Equal(t, "1", string(result.Rows[0][0]))
}

// TestBindingExplicitCastToTimestamptzPreservesOffset is a regression test for
// https://github.com/dolthub/doltgresql/issues/3093
func TestBindingExplicitCastToTimestamptzPreservesOffset(t *testing.T) {
	ctx, connection, controller := CreateServer(t, "postgres")
	defer func() {
		connection.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()
	conn := connection.Default

	_, err := connection.Exec(ctx, "CREATE TABLE t9 (id INT PRIMARY KEY, ts timestamptz);")
	require.NoError(t, err)

	// Use an offset that doesn't match the test server's local zone, so a bug that drops the
	// offset entirely (rather than double-applying it) can't coincidentally still pass.
	const text = "2026-08-21 12:00:00+05:00"
	want := time.Date(2026, 8, 21, 12, 0, 0, 0, time.FixedZone("", 5*3600))
	_, err = connection.Exec(ctx, "INSERT INTO t9 VALUES (1, $1)", want)
	require.NoError(t, err)

	// Standalone cast: the placeholder's inferred type must be timestamptz, not timestamp, so
	// the embedded offset is honored rather than discarded.
	var castBack time.Time
	err = conn.QueryRow(ctx, "SELECT $1::timestamptz", text).Scan(&castBack)
	require.NoError(t, err)
	assert.True(t, castBack.Equal(want), "got %v, want %v", castBack, want)

	// The same cast used in a WHERE clause comparison must match the stored row.
	var count int
	err = conn.QueryRow(ctx, "SELECT count(*) FROM t9 WHERE ts = $1::timestamptz", text).Scan(&count)
	require.NoError(t, err)
	assert.Equal(t, 1, count)
}

// TestBindingExplain verifies that EXPLAIN of statements with bind parameters reports their parameters and binds them,
// rather than panicking (https://github.com/dolthub/doltgresql/issues/3875).
func TestBindingExplain(t *testing.T) {
	ctx, connection, controller := CreateServer(t, "postgres")
	defer func() {
		connection.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()
	conn := connection.Default

	_, err := connection.Exec(ctx, "CREATE TABLE t (id INT PRIMARY KEY, v TEXT);")
	require.NoError(t, err)
	_, err = connection.Exec(ctx, "INSERT INTO t VALUES (1, 'a'), (2, 'b');")
	require.NoError(t, err)

	sql := "EXPLAIN SELECT v FROM t WHERE id = $1"
	for _, paramOID := range []uint32{pgtype.Int4OID, 0} {
		result := conn.PgConn().ExecParams(ctx, sql, [][]byte{[]byte("1")}, []uint32{paramOID}, []int16{0}, nil).Read()
		require.NoError(t, result.Err, "parameter OID %d", paramOID)
		assert.NotEmpty(t, result.Rows, "parameter OID %d", paramOID)
	}

	// The prepared statement must describe its parameter, which is what drivers such as pgx check before binding.
	description, err := conn.PgConn().Prepare(ctx, "explain_bind", sql, nil)
	require.NoError(t, err)
	assert.Equal(t, []uint32{pgtype.Int4OID}, description.ParamOIDs)

	var plan string
	require.NoError(t, conn.QueryRow(ctx, sql, 1).Scan(&plan))
	assert.NotEmpty(t, plan)

	// Test EXPLAIN of DML, CTAS, opaque subqueries/CTEs/UNIONs, and window frames with bind parameters.
	explainCases := []struct {
		name         string
		query        string
		expectedOIDs []uint32
		args         [][]byte
	}{
		{
			name:         "explain_cte",
			query:        "EXPLAIN WITH cte AS (SELECT v FROM t WHERE id = $1) SELECT * FROM cte",
			expectedOIDs: []uint32{pgtype.Int4OID},
			args:         [][]byte{[]byte("1")},
		},
		{
			name:         "explain_union",
			query:        "EXPLAIN SELECT v FROM t WHERE id = $1 UNION SELECT v FROM t WHERE id = $2",
			expectedOIDs: []uint32{pgtype.Int4OID, pgtype.Int4OID},
			args:         [][]byte{[]byte("1"), []byte("2")},
		},
		{
			name:         "explain_subquery",
			query:        "EXPLAIN SELECT v FROM t WHERE id IN (SELECT id FROM t WHERE v = $1)",
			expectedOIDs: []uint32{pgtype.TextOID},
			args:         [][]byte{[]byte("a")},
		},
		{
			name:         "explain_subquery_in_cte",
			query:        "EXPLAIN WITH cte AS (SELECT (SELECT v FROM t WHERE id = $1) AS v) SELECT * FROM cte",
			expectedOIDs: []uint32{pgtype.Int4OID},
			args:         [][]byte{[]byte("1")},
		},
		{
			name:         "explain_insert_values",
			query:        "EXPLAIN INSERT INTO t VALUES ($1, $2)",
			expectedOIDs: []uint32{pgtype.Int4OID, pgtype.TextOID},
			args:         [][]byte{[]byte("3"), []byte("c")},
		},
		{
			name:         "explain_insert_select",
			query:        "EXPLAIN INSERT INTO t (id, v) SELECT $1, $2",
			expectedOIDs: []uint32{pgtype.Int4OID, pgtype.TextOID},
			args:         [][]byte{[]byte("3"), []byte("c")},
		},
		{
			name:         "explain_insert_on_conflict",
			query:        "EXPLAIN INSERT INTO t VALUES ($1, $2) ON CONFLICT (id) DO UPDATE SET v = $3",
			expectedOIDs: []uint32{pgtype.Int4OID, pgtype.TextOID, pgtype.TextOID},
			args:         [][]byte{[]byte("1"), []byte("x"), []byte("y")},
		},
		{
			name:         "explain_update",
			query:        "EXPLAIN UPDATE t SET v = $1 WHERE id = $2",
			expectedOIDs: []uint32{pgtype.TextOID, pgtype.Int4OID},
			args:         [][]byte{[]byte("updated"), []byte("1")},
		},
		{
			name:         "explain_delete",
			query:        "EXPLAIN DELETE FROM t WHERE id = $1",
			expectedOIDs: []uint32{pgtype.Int4OID},
			args:         [][]byte{[]byte("1")},
		},
		{
			name:         "explain_ctas",
			query:        "EXPLAIN CREATE TABLE t_explain_ctas AS SELECT v FROM t WHERE id = $1",
			expectedOIDs: []uint32{pgtype.Int4OID},
			args:         [][]byte{[]byte("1")},
		},
		{
			name:         "explain_window_rows_frame",
			query:        "EXPLAIN SELECT id, sum(id) OVER (ORDER BY id ROWS BETWEEN $1 PRECEDING AND $2 FOLLOWING) FROM t",
			expectedOIDs: []uint32{pgtype.Int8OID, pgtype.Int8OID},
			args:         [][]byte{[]byte("1"), []byte("1")},
		},
		{
			name:         "explain_json_cte",
			query:        "EXPLAIN (FORMAT JSON) WITH cte AS (SELECT v FROM t WHERE id = $1) SELECT * FROM cte",
			expectedOIDs: []uint32{pgtype.Int4OID},
			args:         [][]byte{[]byte("1")},
		},
		{
			name:         "explain_json_window_rows_frame",
			query:        "EXPLAIN (FORMAT JSON) SELECT id, sum(id) OVER (ORDER BY id ROWS BETWEEN $1 PRECEDING AND $2 FOLLOWING) FROM t",
			expectedOIDs: []uint32{pgtype.Int8OID, pgtype.Int8OID},
			args:         [][]byte{[]byte("1"), []byte("1")},
		},
		{
			name:         "explain_json_insert_on_conflict",
			query:        "EXPLAIN (FORMAT JSON) INSERT INTO t VALUES ($1, $2) ON CONFLICT (id) DO UPDATE SET v = $3",
			expectedOIDs: []uint32{pgtype.Int4OID, pgtype.TextOID, pgtype.TextOID},
			args:         [][]byte{[]byte("1"), []byte("x"), []byte("y")},
		},
	}

	for _, tc := range explainCases {
		t.Run(tc.name, func(t *testing.T) {
			desc, err := conn.PgConn().Prepare(ctx, tc.name, tc.query, nil)
			require.NoError(t, err)
			assert.Equal(t, tc.expectedOIDs, desc.ParamOIDs)

			zeroOIDs := make([]uint32, len(tc.args))
			formats := make([]int16, len(tc.args))
			res := conn.PgConn().ExecParams(ctx, tc.query, tc.args, zeroOIDs, formats, nil).Read()
			require.NoError(t, res.Err)
			assert.NotEmpty(t, res.Rows)
		})
	}

	// Confirm none of the EXPLAIN statements mutated table data or created t_explain_ctas.
	var count int
	require.NoError(t, conn.QueryRow(ctx, "SELECT count(*) FROM t").Scan(&count))
	assert.Equal(t, 2, count)

	var v string
	require.NoError(t, conn.QueryRow(ctx, "SELECT v FROM t WHERE id = 1").Scan(&v))
	assert.Equal(t, "a", v)

	_, err = connection.Exec(ctx, "SELECT * FROM t_explain_ctas")
	require.Error(t, err)
}

// TestBindingWindowFramesAndInsertSelectWrappers verifies parameter inference and execution for window frame bounds,
// named windows, CTAS, and INSERT ... SELECT statements wrapped in LIMIT or omitting explicit column lists.
func TestBindingWindowFramesAndInsertSelectWrappers(t *testing.T) {
	ctx, connection, controller := CreateServer(t, "postgres")
	defer func() {
		connection.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()
	conn := connection.Default

	_, err := connection.Exec(ctx, "CREATE TABLE t (id INT PRIMARY KEY, v TEXT);")
	require.NoError(t, err)
	_, err = connection.Exec(ctx, "INSERT INTO t VALUES (1, 'a'), (2, 'b'), (3, 'c');")
	require.NoError(t, err)

	t.Run("window ROWS frame bounds", func(t *testing.T) {
		query := "SELECT id, sum(id) OVER (ORDER BY id ROWS BETWEEN $1 PRECEDING AND $2 FOLLOWING) FROM t ORDER BY id"
		desc, err := conn.PgConn().Prepare(ctx, "win_rows", query, nil)
		require.NoError(t, err)
		assert.Equal(t, []uint32{pgtype.Int8OID, pgtype.Int8OID}, desc.ParamOIDs)

		res := conn.PgConn().ExecParams(ctx, query, [][]byte{[]byte("1"), []byte("1")}, []uint32{0, 0}, []int16{0, 0}, nil).Read()
		require.NoError(t, res.Err)
		require.Len(t, res.Rows, 3)
		assert.Equal(t, "3", string(res.Rows[0][1]))
		assert.Equal(t, "6", string(res.Rows[1][1]))
		assert.Equal(t, "5", string(res.Rows[2][1]))
	})

	t.Run("window RANGE frame bounds", func(t *testing.T) {
		query := "SELECT id, sum(id) OVER (ORDER BY id RANGE BETWEEN $1 PRECEDING AND $2 FOLLOWING) FROM t ORDER BY id"
		desc, err := conn.PgConn().Prepare(ctx, "win_range", query, nil)
		require.NoError(t, err)
		assert.Equal(t, []uint32{pgtype.Int4OID, pgtype.Int4OID}, desc.ParamOIDs)

		res := conn.PgConn().ExecParams(ctx, query, [][]byte{[]byte("1"), []byte("1")}, []uint32{0, 0}, []int16{0, 0}, nil).Read()
		require.NoError(t, res.Err)
		require.Len(t, res.Rows, 3)
		assert.Equal(t, "3", string(res.Rows[0][1]))
		assert.Equal(t, "6", string(res.Rows[1][1]))
		assert.Equal(t, "5", string(res.Rows[2][1]))
	})

	t.Run("named window frame bounds", func(t *testing.T) {
		query := "SELECT id, sum(id) OVER w FROM t WINDOW w AS (PARTITION BY (id > $1) ORDER BY id ROWS BETWEEN $2 PRECEDING AND $3 FOLLOWING) ORDER BY id"
		desc, err := conn.PgConn().Prepare(ctx, "named_win_rows", query, nil)
		require.NoError(t, err)
		assert.Equal(t, []uint32{pgtype.Int4OID, pgtype.Int8OID, pgtype.Int8OID}, desc.ParamOIDs)

		res := conn.PgConn().ExecParams(ctx, query, [][]byte{[]byte("1"), []byte("1"), []byte("1")}, []uint32{0, 0, 0}, []int16{0, 0, 0}, nil).Read()
		require.NoError(t, res.Err)
		require.Len(t, res.Rows, 3)
		assert.Equal(t, "1", string(res.Rows[0][1]))
		assert.Equal(t, "5", string(res.Rows[1][1]))
		assert.Equal(t, "5", string(res.Rows[2][1]))
	})

	t.Run("named window timestamp RANGE frame bounds", func(t *testing.T) {
		_, err := connection.Exec(ctx, "CREATE TABLE events (id INT PRIMARY KEY, ts TIMESTAMP);")
		require.NoError(t, err)
		_, err = connection.Exec(ctx, "INSERT INTO events VALUES (1, '2026-01-01 00:00:00'), (2, '2026-01-01 01:00:00'), (3, '2026-01-01 04:00:00');")
		require.NoError(t, err)

		query := "SELECT id, sum(id) OVER w FROM events WINDOW w AS (ORDER BY ts RANGE BETWEEN $1 PRECEDING AND $2 FOLLOWING) ORDER BY id"
		desc, err := conn.PgConn().Prepare(ctx, "named_win_ts_range", query, nil)
		require.NoError(t, err)
		assert.Equal(t, []uint32{pgtype.IntervalOID, pgtype.IntervalOID}, desc.ParamOIDs)

		explainQuery := "EXPLAIN " + query
		explainDesc, err := conn.PgConn().Prepare(ctx, "explain_named_win_ts_range", explainQuery, nil)
		require.NoError(t, err)
		assert.Equal(t, []uint32{pgtype.IntervalOID, pgtype.IntervalOID}, explainDesc.ParamOIDs)

		res := conn.PgConn().ExecParams(ctx, explainQuery, [][]byte{[]byte("1 hour"), []byte("1 hour")}, []uint32{0, 0}, []int16{0, 0}, nil).Read()
		require.NoError(t, res.Err)
		assert.NotEmpty(t, res.Rows)
	})

	t.Run("window frame compound offset expression does not override argument parameter type", func(t *testing.T) {
		query := "SELECT row_number() OVER (ORDER BY id ROWS length($1) PRECEDING) FROM t WHERE v = $1"
		desc, err := conn.PgConn().Prepare(ctx, "win_rows_length_where", query, nil)
		require.NoError(t, err)
		assert.Equal(t, []uint32{pgtype.TextOID}, desc.ParamOIDs)

		res := conn.PgConn().ExecParams(ctx, query, [][]byte{[]byte("a")}, []uint32{0}, []int16{0}, nil).Read()
		require.NoError(t, res.Err)
		require.Len(t, res.Rows, 1)
		assert.Equal(t, "1", string(res.Rows[0][0]))

		// Also verify when the typed cast precedes the window frame offset expression.
		castQuery := "SELECT $1::text, row_number() OVER (ORDER BY id ROWS length($1) PRECEDING) FROM t ORDER BY id"
		castDesc, err := conn.PgConn().Prepare(ctx, "win_rows_length_cast", castQuery, nil)
		require.NoError(t, err)
		assert.Equal(t, []uint32{pgtype.TextOID}, castDesc.ParamOIDs)

		castRes := conn.PgConn().ExecParams(ctx, castQuery, [][]byte{[]byte("a")}, []uint32{0}, []int16{0}, nil).Read()
		require.NoError(t, castRes.Err)
		require.Len(t, castRes.Rows, 3)
		assert.Equal(t, "a", string(castRes.Rows[0][0]))
		assert.Equal(t, "1", string(castRes.Rows[0][1]))
	})

	t.Run("window RANGE frame over timestamp domain infers interval", func(t *testing.T) {
		_, err := connection.Exec(ctx, "CREATE DOMAIN event_time AS timestamp;")
		require.NoError(t, err)
		_, err = connection.Exec(ctx, "CREATE DOMAIN nested_event_time AS event_time;")
		require.NoError(t, err)

		query := "SELECT $1::interval, row_number() OVER (ORDER BY ts::event_time RANGE $1 PRECEDING) FROM events ORDER BY id"
		desc, err := conn.PgConn().Prepare(ctx, "win_range_domain_cast", query, nil)
		require.NoError(t, err)
		assert.Equal(t, []uint32{pgtype.IntervalOID}, desc.ParamOIDs)

		res := conn.PgConn().ExecParams(ctx, query, [][]byte{[]byte("1 hour")}, []uint32{0}, []int16{0}, nil).Read()
		require.NoError(t, res.Err)
		require.Len(t, res.Rows, 3)
		assert.Equal(t, "01:00:00", string(res.Rows[0][0]))
		assert.Equal(t, "1", string(res.Rows[0][1]))

		nestedQuery := "SELECT row_number() OVER (ORDER BY ts::nested_event_time RANGE $1 PRECEDING) FROM events ORDER BY id"
		nestedDesc, err := conn.PgConn().Prepare(ctx, "win_range_nested_domain", nestedQuery, nil)
		require.NoError(t, err)
		assert.Equal(t, []uint32{pgtype.IntervalOID}, nestedDesc.ParamOIDs)

		nestedRes := conn.PgConn().ExecParams(ctx, nestedQuery, [][]byte{[]byte("1 hour")}, []uint32{0}, []int16{0}, nil).Read()
		require.NoError(t, nestedRes.Err)
		require.Len(t, nestedRes.Rows, 3)
		assert.Equal(t, "1", string(nestedRes.Rows[0][0]))
	})

	t.Run("subquery inside opaque derived table", func(t *testing.T) {
		query := "SELECT * FROM (SELECT (SELECT v FROM t WHERE id = $1) AS v) AS s"
		desc, err := conn.PgConn().Prepare(ctx, "subquery_in_derived", query, nil)
		require.NoError(t, err)
		assert.Equal(t, []uint32{pgtype.Int4OID}, desc.ParamOIDs)

		res := conn.PgConn().ExecParams(ctx, query, [][]byte{[]byte("2")}, []uint32{0}, []int16{0}, nil).Read()
		require.NoError(t, res.Err)
		require.Len(t, res.Rows, 1)
		assert.Equal(t, "b", string(res.Rows[0][0]))
	})

	t.Run("INSERT SELECT with LIMIT and untyped parameters", func(t *testing.T) {
		query := "INSERT INTO t (id, v) SELECT $1, $2 FROM t LIMIT $3"
		desc, err := conn.PgConn().Prepare(ctx, "ins_sel_limit", query, nil)
		require.NoError(t, err)
		assert.Equal(t, []uint32{pgtype.Int4OID, pgtype.TextOID, pgtype.Int4OID}, desc.ParamOIDs)

		res := conn.PgConn().ExecParams(ctx, query, [][]byte{[]byte("10"), []byte("ten"), []byte("1")}, []uint32{0, 0, 0}, []int16{0, 0, 0}, nil).Read()
		require.NoError(t, res.Err)

		var v string
		require.NoError(t, conn.QueryRow(ctx, "SELECT v FROM t WHERE id = 10").Scan(&v))
		assert.Equal(t, "ten", v)
	})

	t.Run("INSERT SELECT without column list", func(t *testing.T) {
		query := "INSERT INTO t SELECT $1, $2"
		desc, err := conn.PgConn().Prepare(ctx, "ins_sel_nocols", query, nil)
		require.NoError(t, err)
		assert.Equal(t, []uint32{pgtype.Int4OID, pgtype.TextOID}, desc.ParamOIDs)

		res := conn.PgConn().ExecParams(ctx, query, [][]byte{[]byte("11"), []byte("eleven")}, []uint32{0, 0}, []int16{0, 0}, nil).Read()
		require.NoError(t, res.Err)

		var v string
		require.NoError(t, conn.QueryRow(ctx, "SELECT v FROM t WHERE id = 11").Scan(&v))
		assert.Equal(t, "eleven", v)
	})

	t.Run("CREATE TABLE AS SELECT with parameter", func(t *testing.T) {
		query := "CREATE TABLE t_ctas AS SELECT id, v FROM t WHERE id = $1"
		desc, err := conn.PgConn().Prepare(ctx, "ctas_bind", query, nil)
		require.NoError(t, err)
		assert.Equal(t, []uint32{pgtype.Int4OID}, desc.ParamOIDs)

		res := conn.PgConn().ExecParams(ctx, query, [][]byte{[]byte("2")}, []uint32{0}, []int16{0}, nil).Read()
		require.NoError(t, res.Err)

		var v string
		require.NoError(t, conn.QueryRow(ctx, "SELECT v FROM t_ctas WHERE id = 2").Scan(&v))
		assert.Equal(t, "b", v)
	})

	t.Run("excess bound values returns error instead of panicking", func(t *testing.T) {
		res := conn.PgConn().ExecParams(ctx, "SELECT 1", [][]byte{[]byte("42")}, []uint32{pgtype.Int4OID}, []int16{0}, nil).Read()
		require.Error(t, res.Err)
		assert.Contains(t, res.Err.Error(), "bind message supplies 1 parameters, but the prepared statement has 0")
	})
}
