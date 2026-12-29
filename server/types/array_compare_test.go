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

package types

import (
	"math"
	"testing"

	"github.com/cockroachdb/apd/v3"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/stretchr/testify/require"

	"github.com/dolthub/doltgresql/core/id"
)

// TestArrayCompareAndSerializedCompareNullElements verifies that DoltgresType.Compare and
// DoltgresType.SerializedCompare agree and follow PostgreSQL's array_cmp ordering where NULL array
// elements sort greater than any non-NULL element and equal to NULL.
func TestArrayCompareAndSerializedCompareNullElements(t *testing.T) {
	ctx := sql.NewEmptyContext()

	assertBothCompare := func(t *testing.T, typ *DoltgresType, a, b any, want int) {
		t.Helper()

		got, err := typ.Compare(ctx, a, b)
		require.NoError(t, err)
		require.Equal(t, want, got, "Compare(%v, %v)", a, b)

		gotRev, err := typ.Compare(ctx, b, a)
		require.NoError(t, err)
		require.Equal(t, -want, gotRev, "Compare(%v, %v) antisymmetry", b, a)

		aBytes, err := typ.SerializeValue(ctx, a)
		require.NoError(t, err)
		bBytes, err := typ.SerializeValue(ctx, b)
		require.NoError(t, err)

		gotSer, err := typ.SerializedCompare(ctx, aBytes, bBytes)
		require.NoError(t, err)
		require.Equal(t, want, gotSer, "SerializedCompare(%v, %v)", a, b)

		gotSerRev, err := typ.SerializedCompare(ctx, bBytes, aBytes)
		require.NoError(t, err)
		require.Equal(t, -want, gotSerRev, "SerializedCompare(%v, %v) antisymmetry", b, a)
	}

	t.Run("int32 array pairwise cases", func(t *testing.T) {
		cases := []struct {
			name string
			a    any
			b    any
			want int
		}{
			{
				name: "NULL element greater than non-NULL element",
				a:    []any{nil},
				b:    []any{int32(1), int32(3)},
				want: 1,
			},
			{
				name: "second position NULL greater than non-NULL",
				a:    []any{int32(1), nil},
				b:    []any{int32(1), int32(2)},
				want: 1,
			},
			{
				name: "equal single NULL elements",
				a:    []any{nil},
				b:    []any{nil},
				want: 0,
			},
			{
				name: "equal arrays with trailing NULL",
				a:    []any{int32(1), nil},
				b:    []any{int32(1), nil},
				want: 0,
			},
			{
				name: "empty array less than NULL-element array",
				a:    []any{},
				b:    []any{nil},
				want: -1,
			},
			{
				name: "shorter NULL prefix less than longer",
				a:    []any{nil},
				b:    []any{nil, int32(1)},
				want: -1,
			},
			{
				name: "NULL then non-NULL less than NULL then NULL",
				a:    []any{nil, int32(1)},
				b:    []any{nil, nil},
				want: -1,
			},
			{
				name: "non-NULL difference before NULL decides order",
				a:    []any{int32(1), nil},
				b:    []any{int32(2), int32(1)},
				want: -1,
			},
			{
				name: "2D array with NULL element greater than non-NULL",
				a:    []any{[]any{int32(1), nil}},
				b:    []any{[]any{int32(1), int32(2)}},
				want: 1,
			},
			{
				name: "2D NULL array greater than 1D NULL array by dims",
				a:    []any{[]any{nil}},
				b:    []any{nil},
				want: 1,
			},
			{
				name: "whole-array nil less than empty array",
				a:    nil,
				b:    []any{},
				want: -1,
			},
			{
				name: "whole-array nil less than NULL-element array",
				a:    nil,
				b:    []any{nil},
				want: -1,
			},
			{
				name: "whole-array nil equals nil",
				a:    nil,
				b:    nil,
				want: 0,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				assertBothCompare(t, Int32Array, tc.a, tc.b, tc.want)
			})
		}
	})

	t.Run("int32 array total order transitivity", func(t *testing.T) {
		ordered := []any{
			nil,
			[]any{},
			[]any{int32(1), int32(2)},
			[]any{int32(1), nil},
			[]any{int32(2)},
			[]any{nil},
			[]any{[]any{nil}},
			[]any{nil, int32(1)},
			[]any{nil, nil},
		}
		for i := range ordered {
			assertBothCompare(t, Int32Array, ordered[i], ordered[i], 0)
			for j := i + 1; j < len(ordered); j++ {
				assertBothCompare(t, Int32Array, ordered[i], ordered[j], -1)
			}
		}
	})

	t.Run("text array with NULL elements", func(t *testing.T) {
		assertBothCompare(t, TextArray, []any{"a", nil}, []any{"a", "z"}, 1)
		assertBothCompare(t, TextArray, []any{nil}, []any{""}, 1)
		assertBothCompare(t, TextArray, []any{nil}, []any{nil}, 0)
		assertBothCompare(t, TextArray, []any{}, []any{nil}, -1)
	})

	t.Run("bool array with NULL elements", func(t *testing.T) {
		assertBothCompare(t, BoolArray, []any{nil}, []any{true}, 1)
		assertBothCompare(t, BoolArray, []any{false, nil}, []any{false, true}, 1)
	})

	t.Run("float64 array with NaN and NULL elements", func(t *testing.T) {
		assertBothCompare(t, Float64Array, []any{nil}, []any{math.NaN()}, 1)
		assertBothCompare(t, Float64Array, []any{math.Inf(1), nil}, []any{math.Inf(1), math.Inf(1)}, 1)
	})

	t.Run("numeric array with NULL elements", func(t *testing.T) {
		big := apd.New(99999999, -2)
		one := apd.New(10, -1)
		oneZero := apd.New(100, -2)
		two := apd.New(20, -1)
		assertBothCompare(t, NumericArray, []any{nil}, []any{big}, 1)
		assertBothCompare(t, NumericArray, []any{one, nil}, []any{oneZero, two}, 1)
	})

	t.Run("domain over int32 array", func(t *testing.T) {
		domArr := NewDomainType(ctx, Int32Array, "", false, nil, id.NewType("public", "_dom_int4_arr"), id.NewType("public", "dom_int4_arr"))
		assertBothCompare(t, domArr, []any{nil}, []any{int32(1), int32(3)}, 1)
		assertBothCompare(t, domArr, []any{[]any{int32(1), int32(2)}}, []any{int32(1), int32(2)}, 1)
		assertBothCompare(t, domArr, []any{[]any{int32(1), nil}}, []any{[]any{int32(1), int32(2)}}, 1)
	})

	t.Run("composite array with NULL elements and NULL fields", func(t *testing.T) {
		compType := NewCompositeType(ctx, id.Null, nil, id.NewType("public", "pair"), []CompositeAttribute{
			NewCompositeAttribute(ctx, id.Null, "a", Int32, 1, ""),
			NewCompositeAttribute(ctx, id.Null, "b", Int32, 2, ""),
		})
		compArrType := CreateArrayTypeFromBaseType(compType)

		rec12 := []RecordValue{{Value: int32(1), Type: Int32}, {Value: int32(2), Type: Int32}}
		rec1Null := []RecordValue{{Value: int32(1), Type: Int32}, {Value: nil, Type: Int32}}

		got, err := compArrType.Compare(ctx, []any{nil}, []any{rec12})
		require.NoError(t, err)
		require.Equal(t, 1, got)

		got, err = compArrType.Compare(ctx, []any{rec1Null}, []any{rec12})
		require.NoError(t, err)
		require.Equal(t, 1, got)

		got, err = compArrType.Compare(ctx, []any{rec1Null}, []any{rec1Null})
		require.NoError(t, err)
		require.Equal(t, 0, got)
	})
}
