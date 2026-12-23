// Copyright 2024 Dolthub, Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package types

import (
	"testing"

	"github.com/dolthub/go-mysql-server/sql"
	"github.com/stretchr/testify/require"
)

// TestSerializationConsistency checks that all types serialization and deserialization.
func TestSerializationConsistency(t *testing.T) {
	for _, typ := range GetAllBuitInTypes() {
		t.Run(typ.Name(), func(t *testing.T) {
			serializedType := typ.Serialize()
			dt, err := DeserializeType(sql.NewEmptyContext(), serializedType)
			require.NoError(t, err)
			dgt := dt.(*DoltgresType)
			// require.Equal: Function equality cannot be determined and will always fail.
			expected := typ.Copy()
			expected.SerializationFunc = nil
			expected.DeserializationFunc = nil
			dgt.SerializationFunc = nil
			dgt.DeserializationFunc = nil
			require.Equal(t, expected, dgt)
		})
	}
}

// TestJsonValueType operates as a line of defense to prevent accidental changes to JSON type values. If this test
// fails, then a JsonValueType was changed that should not have been changed.
func TestJsonValueType(t *testing.T) {
	types := []struct {
		JsonValueType
		Value byte
		Name  string
	}{
		{JsonValueType_Object, 0, "Object"},
		{JsonValueType_Array, 1, "Array"},
		{JsonValueType_String, 2, "String"},
		{JsonValueType_Number, 3, "Number"},
		{JsonValueType_Boolean, 4, "Boolean"},
		{JsonValueType_Null, 5, "Null"},
	}
	allValues := make(map[byte]string)
	for _, typ := range types {
		if byte(typ.JsonValueType) != typ.Value {
			t.Logf("JSON value type `%s` has been changed from its permanent value of `%d` to `%d`",
				typ.Name, typ.Value, byte(typ.JsonValueType))
			t.Fail()
		} else if existingName, ok := allValues[typ.Value]; ok {
			t.Logf("JSON value type `%s` has the same value as `%s`: `%d`",
				typ.Name, existingName, typ.Value)
			t.Fail()
		} else {
			allValues[typ.Value] = typ.Name
		}
	}
}

func TestArrayVersionZeroRejectsMultidimensional(t *testing.T) {
	ctx := sql.NewEmptyContext()
	serializedType := Int32Array.Serialize()
	serializedType[0] = 0 // The leading byte is the version
	dt, err := DeserializeType(ctx, serializedType)
	require.NoError(t, err)
	oldType := dt.(*DoltgresType)
	require.Equal(t, uint8(0), oldType.serializedVersion)
	require.True(t, oldType.Equals(Int32Array))

	flat := []any{int32(1), int32(2), int32(3), int32(4)}
	oldSerialized, err := oldType.SerializeValue(ctx, flat)
	require.NoError(t, err)
	newSerialized, err := Int32Array.SerializeValue(ctx, flat)
	require.NoError(t, err)
	require.Equal(t, oldSerialized, newSerialized)

	nested := []any{[]any{int32(1), int32(2)}, []any{int32(3), int32(4)}}
	_, err = oldType.SerializeValue(ctx, nested)
	require.ErrorContains(t, err, "multidimensional arrays are not supported")
	newSerialized, err = Int32Array.SerializeValue(ctx, nested)
	require.NoError(t, err)
	deserialized, err := oldType.DeserializeValue(ctx, newSerialized)
	require.NoError(t, err)
	require.Equal(t, nested, deserialized)
}

func TestInflateArrayValidation(t *testing.T) {
	t.Run("valid shapes", func(t *testing.T) {
		res, err := InflateArray([]any{}, nil)
		require.NoError(t, err)
		require.Equal(t, []any{}, res)

		res, err = InflateArray([]any{}, []int32{0})
		require.NoError(t, err)
		require.Equal(t, []any{}, res)

		res, err = InflateArray([]any{}, []int32{2, 0})
		require.NoError(t, err)
		require.Equal(t, []any{}, res)

		res, err = InflateArray([]any{1, 2, 3}, []int32{3})
		require.NoError(t, err)
		require.Equal(t, []any{1, 2, 3}, res)

		res, err = InflateArray([]any{1, 2, 3, 4}, []int32{2, 2})
		require.NoError(t, err)
		require.Equal(t, []any{[]any{1, 2}, []any{3, 4}}, res)
	})

	t.Run("invalid shapes rejected without excessive allocation", func(t *testing.T) {
		cases := []struct {
			name      string
			flattened []any
			dims      []int32
		}{
			{
				name:      "huge first dim with negative second dim",
				flattened: []any{nil, nil},
				dims:      []int32{0x7fffffff, -2},
			},
			{
				name:      "first dim larger than flattened length",
				flattened: []any{1, 2},
				dims:      []int32{0x7fffffff, 1},
			},
			{
				name:      "negative first dim",
				flattened: []any{1, 2},
				dims:      []int32{-2, -1},
			},
			{
				name:      "negative dim with empty flattened",
				flattened: []any{},
				dims:      []int32{-1},
			},
			{
				name:      "non-zero dims with empty flattened",
				flattened: []any{},
				dims:      []int32{2, 3},
			},
			{
				name:      "zero dim with non-empty flattened",
				flattened: []any{1, 2},
				dims:      []int32{0, 2},
			},
			{
				name:      "product mismatch",
				flattened: []any{1, 2, 3},
				dims:      []int32{2, 2},
			},
			{
				name:      "int64 multiplication overflow",
				flattened: []any{1},
				dims:      []int32{0x7fffffff, 0x7fffffff, 0x7fffffff},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, err := InflateArray(tc.flattened, tc.dims)
				require.Error(t, err)
			})
		}
	})
}

func TestOnlyArrayTypesUseArrayTypeVersion(t *testing.T) {
	for _, typ := range GetAllBuitInTypes() {
		expectedVersion := byte(0)
		if typ.IsArrayType() {
			expectedVersion = arrayTypeVersion
		}
		require.Equal(t, expectedVersion, typ.Serialize()[0], typ.Name())
	}
}
