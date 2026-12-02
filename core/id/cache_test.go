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

package id

import (
	"fmt"
	"hash/crc32"
	"math"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func modifiedChecksum(id Id, prefix byte) uint32 {
	underlyingBytes := id.UnderlyingBytes()
	modifiedBytes := make([]byte, len(underlyingBytes)+1)
	modifiedBytes[0] = prefix
	copy(modifiedBytes[1:], underlyingBytes)
	return crc32.Checksum(modifiedBytes, crcTable)
}

func TestCacheCollisionPrimary(t *testing.T) {
	cache := newCache()

	// Both table IDs produce the same primary CRC32C checksum (4064699657).
	id1 := NewTable("public", "0wc_zff1fbk0").AsId()
	id2 := NewTable("public", "66_1chlfspsk").AsId()
	primary1 := crc32.Checksum(id1.UnderlyingBytes(), crcTable)
	primary2 := crc32.Checksum(id2.UnderlyingBytes(), crcTable)
	require.Equal(t, primary1, primary2)
	require.Greater(t, primary1, uint32(builtinOidLimit))

	oid1 := cache.ToOID(id1)
	require.Equal(t, primary1, oid1)

	oid2 := cache.ToOID(id2)
	require.NotEqual(t, oid1, oid2)
	require.Greater(t, oid2, uint32(builtinOidLimit))

	// Both IDs must remain consistently mapped in both directions.
	require.Equal(t, oid1, cache.ToOID(id1))
	require.Equal(t, oid2, cache.ToOID(id2))
	require.Equal(t, id1, cache.ToInternal(oid1))
	require.Equal(t, id2, cache.ToInternal(oid2))
}

func TestCacheCollisionLowPrimaryOID(t *testing.T) {
	cache := newCache()

	// This table ID has a primary CRC32C checksum <= builtinOidLimit (7785).
	lowID := NewTable("public", "t35464").AsId()
	primary := crc32.Checksum(lowID.UnderlyingBytes(), crcTable)
	require.LessOrEqual(t, primary, uint32(builtinOidLimit))

	assigned := cache.ToOID(lowID)
	require.Greater(t, assigned, uint32(builtinOidLimit))
	require.Equal(t, lowID, cache.ToInternal(assigned))
	require.Equal(t, Id(""), cache.ToInternal(primary))
	require.Equal(t, assigned, cache.ToOID(lowID))
}

func TestCacheCollisionModifiedBytesLoop(t *testing.T) {
	cache := newCache()
	target := NewTable("public", "modified_loop_target").AsId()

	// Occupy the primary checksum and prefixes 0..254 so only prefix 255 is available.
	primary := crc32.Checksum(target.UnderlyingBytes(), crcTable)
	blocker := NewTable("public", "blocker").AsId()
	cache.toInternal[primary] = blocker

	for i := 0; i < 255; i++ {
		oid := modifiedChecksum(target, byte(i))
		if oid > builtinOidLimit {
			cache.toInternal[oid] = NewTable("public", fmt.Sprintf("blocker_%d", i)).AsId()
		}
	}

	expected := modifiedChecksum(target, 255)
	require.Greater(t, expected, uint32(builtinOidLimit))

	assigned := cache.ToOID(target)
	require.Equal(t, expected, assigned)
	require.Equal(t, target, cache.ToInternal(assigned))
	require.Equal(t, blocker, cache.ToInternal(primary))
}

func TestCacheCollisionLastResortFallback(t *testing.T) {
	cache := newCache()
	target := NewTable("public", "last_resort_target").AsId()

	// Occupy primary and all 256 modified-byte checksums.
	primary := crc32.Checksum(target.UnderlyingBytes(), crcTable)
	cache.toInternal[primary] = NewTable("public", "primary_blocker").AsId()

	for i := 0; i <= 255; i++ {
		oid := modifiedChecksum(target, byte(i))
		cache.toInternal[oid] = NewTable("public", fmt.Sprintf("mod_blocker_%d", i)).AsId()
	}

	// Also occupy the top two fallback slots to verify the downward scan skips occupied OIDs.
	topBlocker1 := NewTable("public", "top_blocker_1").AsId()
	topBlocker2 := NewTable("public", "top_blocker_2").AsId()
	cache.toInternal[math.MaxUint32] = topBlocker1
	cache.toInternal[math.MaxUint32-1] = topBlocker2

	assigned := cache.ToOID(target)
	require.Equal(t, uint32(math.MaxUint32-2), assigned)
	require.Equal(t, target, cache.ToInternal(assigned))
	require.Equal(t, topBlocker1, cache.ToInternal(math.MaxUint32))
	require.Equal(t, topBlocker2, cache.ToInternal(math.MaxUint32-1))
}

func TestCacheConcurrentToOID(t *testing.T) {
	cache := newCache()
	const workers = 64
	const numIDs = 100

	for n := 0; n < numIDs; n++ {
		target := NewTable("public", fmt.Sprintf("concurrent_table_%d", n)).AsId()
		results := make([]uint32, workers)
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(workers)

		for w := 0; w < workers; w++ {
			go func(idx int) {
				defer wg.Done()
				<-start
				results[idx] = cache.ToOID(target)
			}(w)
		}

		close(start)
		wg.Wait()

		expected := results[0]
		require.Greater(t, expected, uint32(builtinOidLimit))
		for w := 1; w < workers; w++ {
			require.Equal(t, expected, results[w])
		}

		require.Equal(t, target, cache.ToInternal(expected))
	}

	// Null mapping plus one mapping per distinct ID; no orphaned reverse entries.
	require.Len(t, cache.toOID, numIDs+1)
	require.Len(t, cache.toInternal, numIDs+1)
}

func TestCacheConcurrentCollidingIDs(t *testing.T) {
	cache := newCache()
	id1 := NewTable("public", "0wc_zff1fbk0").AsId()
	id2 := NewTable("public", "66_1chlfspsk").AsId()

	const workersPerID = 32
	results1 := make([]uint32, workersPerID)
	results2 := make([]uint32, workersPerID)
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(workersPerID * 2)

	for w := 0; w < workersPerID; w++ {
		go func(idx int) {
			defer wg.Done()
			<-start
			results1[idx] = cache.ToOID(id1)
		}(w)
		go func(idx int) {
			defer wg.Done()
			<-start
			results2[idx] = cache.ToOID(id2)
		}(w)
	}

	close(start)
	wg.Wait()

	oid1 := results1[0]
	oid2 := results2[0]
	require.NotEqual(t, oid1, oid2)
	require.Greater(t, oid1, uint32(builtinOidLimit))
	require.Greater(t, oid2, uint32(builtinOidLimit))

	for w := 1; w < workersPerID; w++ {
		require.Equal(t, oid1, results1[w])
		require.Equal(t, oid2, results2[w])
	}

	require.Equal(t, id1, cache.ToInternal(oid1))
	require.Equal(t, id2, cache.ToInternal(oid2))
	require.Len(t, cache.toOID, 3)
	require.Len(t, cache.toInternal, 3)
}

func TestCacheSetBuiltIn(t *testing.T) {
	cache := newCache()
	id1 := NewNamespace("custom_builtin_1").AsId()
	id2 := NewNamespace("custom_builtin_2").AsId()

	cache.setBuiltIn(id1, 100)
	require.Equal(t, uint32(100), cache.ToOID(id1))
	require.Equal(t, id1, cache.ToInternal(100))

	// OID above builtinOidLimit must panic.
	require.Panics(t, func() {
		cache.setBuiltIn(id2, builtinOidLimit+1)
	})
}

func TestCacheUpdate(t *testing.T) {
	cache := newCache()
	oldID := NewTable("public", "old_name").AsId()
	newID := NewTable("public", "new_name").AsId()

	oldOID := cache.ToOID(oldID)
	prevNewOID := cache.ToOID(newID)
	require.NotEqual(t, oldOID, prevNewOID)

	cache.update(oldID, newID)

	require.Equal(t, oldOID, cache.ToOID(newID))
	require.Equal(t, newID, cache.ToInternal(oldOID))
	require.Equal(t, Id(""), cache.ToInternal(prevNewOID))
	require.False(t, cache.Exists(oldID))
	require.True(t, cache.Exists(newID))
}

func TestCacheSectionOID(t *testing.T) {
	cache := newCache()
	rawID := NewOID(12345).AsId()

	require.Equal(t, uint32(12345), cache.ToOID(rawID))
	require.False(t, cache.Exists(rawID))
	require.Equal(t, Id(""), cache.ToInternal(12345))
}
