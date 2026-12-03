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

package storage

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/dolthub/dolt/go/libraries/doltcore/doltdb"
	"github.com/dolthub/dolt/go/store/hash"
	"github.com/dolthub/dolt/go/store/prolly"
	"github.com/dolthub/dolt/go/store/prolly/tree"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRootTableMapIter(t *testing.T) {
	ctx := context.Background()
	ns := tree.NewTestNodeStore()
	addr, err := ns.Write(ctx, tree.NewEmptyTestNode())
	require.NoError(t, err)

	empty, err := prolly.NewEmptyAddressMap(ns)
	require.NoError(t, err)

	editor := empty.Editor()
	entries := []doltdb.TableName{
		{Name: "bare1"},
		{Name: "bare2"},
		{Schema: "r", Name: "t0"},
		{Schema: "r1", Name: "events"},
		{Schema: "r1", Name: "state"},
		{Schema: "r10", Name: "events"},
		{Schema: "r10", Name: "state"},
		{Schema: "r100", Name: "events"},
	}
	for _, tn := range entries {
		require.NoError(t, editor.Add(ctx, encodeTableNameForAddressMap(tn), addr))
	}

	am, err := editor.Flush(ctx)
	require.NoError(t, err)

	collect := func(schemaName string) []string {
		tm := RootTableMap{AddressMap: am, schemaName: schemaName}
		var names []string
		err := tm.Iter(ctx, func(name string, h hash.Hash) (bool, error) {
			require.Equal(t, addr, h)
			names = append(names, name)
			return false, nil
		})
		require.NoError(t, err)
		return names
	}

	assert.Equal(t, []string{"bare1", "bare2"}, collect(""))
	assert.Equal(t, []string{"t0"}, collect("r"))
	assert.Equal(t, []string{"events", "state"}, collect("r1"))
	assert.Equal(t, []string{"events", "state"}, collect("r10"))
	assert.Equal(t, []string{"events"}, collect("r100"))
	assert.Empty(t, collect("r2"))

	// Early stop terminates iteration immediately.
	tm := RootTableMap{AddressMap: am, schemaName: "r1"}
	var stopped []string
	err = tm.Iter(ctx, func(name string, _ hash.Hash) (bool, error) {
		stopped = append(stopped, name)
		return true, nil
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"events"}, stopped)

	// Errors propagate from callback.
	sentinel := errors.New("stop err")
	err = tm.Iter(ctx, func(_ string, _ hash.Hash) (bool, error) {
		return false, sentinel
	})
	assert.ErrorIs(t, err, sentinel)

	// Prefix-overlapping schema names must not match in decodeTableNameForAddressMap.
	_, ok := decodeTableNameForAddressMap([]byte("\x00r10\x00events"), "r1")
	assert.False(t, ok)

	_, ok = decodeTableNameForAddressMap(nil, "")
	assert.False(t, ok)

	name, ok := decodeTableNameForAddressMap([]byte("\x00r1\x00events"), "r1")
	assert.True(t, ok)
	assert.Equal(t, "events", name)
}

func TestRootTableMapIterMultiLevel(t *testing.T) {
	ctx := context.Background()
	ns := tree.NewTestNodeStore()
	addr, err := ns.Write(ctx, tree.NewEmptyTestNode())
	require.NoError(t, err)

	empty, err := prolly.NewEmptyAddressMap(ns)
	require.NoError(t, err)

	editor := empty.Editor()
	for i := 0; i < 1500; i++ {
		s := fmt.Sprintf("r%d", i)
		require.NoError(t, editor.Add(ctx, encodeTableNameForAddressMap(doltdb.TableName{Schema: s, Name: "events"}), addr))
		require.NoError(t, editor.Add(ctx, encodeTableNameForAddressMap(doltdb.TableName{Schema: s, Name: "state"}), addr))
	}

	am, err := editor.Flush(ctx)
	require.NoError(t, err)
	require.Greater(t, am.Height(), 1)

	for _, s := range []string{"r0", "r1", "r10", "r100", "r999", "r1499"} {
		tm := RootTableMap{AddressMap: am, schemaName: s}
		var names []string
		err = tm.Iter(ctx, func(name string, _ hash.Hash) (bool, error) {
			names = append(names, name)
			return false, nil
		})
		require.NoError(t, err)
		assert.Equal(t, []string{"events", "state"}, names)
	}

	// Default empty schema when all tables are in named schemas (start key past end of multi-level tree).
	defaultTm := RootTableMap{AddressMap: am, schemaName: ""}
	var defaultNames []string
	err = defaultTm.Iter(ctx, func(name string, _ hash.Hash) (bool, error) {
		defaultNames = append(defaultNames, name)
		return false, nil
	})
	require.NoError(t, err)
	assert.Empty(t, defaultNames)
}
