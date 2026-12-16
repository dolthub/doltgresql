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

package types_test

import (
	"context"
	"sync"
	"testing"

	"github.com/dolthub/go-mysql-server/sql"
	"github.com/stretchr/testify/require"

	"github.com/dolthub/doltgresql/server/initialization"
	pgtypes "github.com/dolthub/doltgresql/server/types"
	doltgresservercfg "github.com/dolthub/doltgresql/servercfg"
)

var initCatalogsOnce sync.Once

// initCatalogs initializes the global type and function catalogs, which DoltgresType.SQL and DoltgresType.IoOutput
// need in order to resolve output functions.
func initCatalogs() {
	initCatalogsOnce.Do(func() {
		initialization.InitializeProcess(nil, doltgresservercfg.DefaultServerConfig())
	})
}

// testAnyWrapper simulates *val.ExtendedValueWrapper, which is what Dolt returns for an adaptive value that is stored
// out-of-band, such as an array value larger than the target tuple size.
type testAnyWrapper struct {
	value any
}

func (w *testAnyWrapper) UnwrapAny(context.Context) (any, error) { return w.value, nil }
func (w *testAnyWrapper) IsExactLength() bool                    { return true }
func (w *testAnyWrapper) MaxByteLength() int64                   { return 4096 }
func (w *testAnyWrapper) Compare(context.Context, any) (int, bool, error) {
	return 0, false, nil
}
func (w *testAnyWrapper) Hash() any { return w.value }

// TestArraySQLWithAnyWrapper checks that the text result serialization of array types handles values wrapped in a
// sql.AnyWrapper, including wrapper values nested within the array.
func TestArraySQLWithAnyWrapper(t *testing.T) {
	initCatalogs()
	ctx := sql.NewEmptyContext()
	tests := []struct {
		name     string
		typ      *pgtypes.DoltgresType
		value    any
		expected string
	}{
		{
			name:     "int array",
			typ:      pgtypes.Int32Array,
			value:    &testAnyWrapper{value: []any{int32(1), nil, int32(3)}},
			expected: "{1,NULL,3}",
		},
		{
			name:     "nested int array",
			typ:      pgtypes.Int32Array,
			value:    &testAnyWrapper{value: []any{[]any{int32(1), int32(2)}, []any{int32(3), int32(4)}}},
			expected: "{{1,2},{3,4}}",
		},
		{
			name:     "bool array",
			typ:      pgtypes.BoolArray,
			value:    &testAnyWrapper{value: []any{true, false, nil}},
			expected: "{t,f,NULL}",
		},
		{
			name:     "wrapped element",
			typ:      pgtypes.Int32Array,
			value:    &testAnyWrapper{value: []any{&testAnyWrapper{value: int32(7)}, nil, int32(9)}},
			expected: "{7,NULL,9}",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actual, err := tt.typ.SQL(ctx, nil, tt.value)
			require.NoError(t, err)
			require.Equal(t, tt.expected, actual.ToString())
		})
	}
}

// TestArrayIoOutputWithAnyWrapper checks that the text output of array types handles values wrapped in a
// sql.AnyWrapper, including wrapper values nested within the array.
func TestArrayIoOutputWithAnyWrapper(t *testing.T) {
	initCatalogs()
	ctx := sql.NewEmptyContext()
	tests := []struct {
		name     string
		typ      *pgtypes.DoltgresType
		value    any
		expected string
	}{
		{
			name:     "int array",
			typ:      pgtypes.Int32Array,
			value:    &testAnyWrapper{value: []any{int32(1), nil, int32(3)}},
			expected: "{1,NULL,3}",
		},
		{
			name:     "nested int array",
			typ:      pgtypes.Int32Array,
			value:    &testAnyWrapper{value: []any{[]any{int32(1), int32(2)}, []any{int32(3), int32(4)}}},
			expected: "{{1,2},{3,4}}",
		},
		{
			name:     "wrapped element",
			typ:      pgtypes.Int32Array,
			value:    &testAnyWrapper{value: []any{&testAnyWrapper{value: int32(7)}, nil, int32(9)}},
			expected: "{7,NULL,9}",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actual, err := tt.typ.IoOutput(ctx, tt.value)
			require.NoError(t, err)
			require.Equal(t, tt.expected, actual)
		})
	}
}

// TestArraySerializeValueWithAnyWrapper checks that serializing an array handles values wrapped in a sql.AnyWrapper,
// including wrapper values nested within the array.
func TestArraySerializeValueWithAnyWrapper(t *testing.T) {
	ctx := sql.NewEmptyContext()
	plain := []any{int32(1), nil, int32(3)}
	expected, err := pgtypes.Int32Array.SerializeValue(ctx, plain)
	require.NoError(t, err)

	actual, err := pgtypes.Int32Array.SerializeValue(ctx, &testAnyWrapper{value: plain})
	require.NoError(t, err)
	require.Equal(t, expected, actual)

	plainWithNested := []any{[]any{int32(1), int32(2)}, []any{int32(3), int32(4)}}
	expectedNested, err := pgtypes.Int32Array.SerializeValue(ctx, plainWithNested)
	require.NoError(t, err)
	actualNested, err := pgtypes.Int32Array.SerializeValue(ctx, &testAnyWrapper{value: plainWithNested})
	require.NoError(t, err)
	require.Equal(t, expectedNested, actualNested)

	wrappedElementExpected, err := pgtypes.Int32Array.SerializeValue(ctx, []any{int32(1), int32(2)})
	require.NoError(t, err)
	wrappedElement := []any{&testAnyWrapper{value: int32(1)}, int32(2)}
	actualWrappedElement, err := pgtypes.Int32Array.SerializeValue(ctx, &testAnyWrapper{value: wrappedElement})
	require.NoError(t, err)
	require.Equal(t, wrappedElementExpected, actualWrappedElement)
}
