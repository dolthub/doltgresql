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

package pgcatalog

import (
	"math"
	"slices"

	"github.com/cockroachdb/errors"
	"github.com/dolthub/go-mysql-server/sql"

	"github.com/dolthub/doltgresql/core/id"
	"github.com/dolthub/doltgresql/server/tables"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// oidIndexedRow is a row of a pg_catalog table, along with the native value of its oid column (the first column).
type oidIndexedRow struct {
	oid uint32
	row sql.Row
}

// oidIndexedRows holds the oid index of a pg_catalog table for the duration of a query.
type oidIndexedRows struct {
	oidIdx *inMemIndexStorage[oidIndexedRow]
}

var _ BTreeStorageAccess[oidIndexedRow] = oidIndexedRows{}

// getIndex implements BTreeStorageAccess.
func (o oidIndexedRows) getIndex(name string) *inMemIndexStorage[oidIndexedRow] {
	return o.oidIdx
}

// oidIndexRangeConverter converts ranges over an oid column into bounds for an oidIndexedRows scan.
type oidIndexRangeConverter struct{}

var _ RangeConverter[oidIndexedRow] = oidIndexRangeConverter{}

// getIndexScanRange implements the interface RangeConverter.
func (oidIndexRangeConverter) getIndexScanRange(rng sql.Range, index sql.Index) (oidIndexedRow, bool, oidIndexedRow, bool) {
	var gte, lt oidIndexedRow
	lower, hasLowerBound, upper, hasUpperBound := oidRangeBounds(rng.(sql.MySQLRange)[0])
	if hasLowerBound && lower > math.MaxUint32 {
		// Nothing can be greater than the largest OID, so we use an empty range
		return gte, true, lt, true
	}
	if hasUpperBound && upper > math.MaxUint32 {
		// Every OID is less than the bound, so there is effectively no upper bound
		hasUpperBound = false
	}
	gte.oid = uint32(lower)
	lt.oid = uint32(upper)
	return gte, hasLowerBound, lt, hasUpperBound
}

// oidRangeBounds returns the inclusive lower bound and the exclusive upper bound of the given range over an oid column.
// The bounds are returned as uint64 so that they may exceed the largest OID.
func oidRangeBounds(rng sql.MySQLRangeColumnExpr) (lower uint64, hasLower bool, upper uint64, hasUpper bool) {
	if rng.HasLowerBound() {
		if key := sql.GetMySQLRangeCutKey(rng.LowerBound); key != nil {
			lower, hasLower = uint64(oidRangeKey(key)), true
			if _, ok := rng.LowerBound.(sql.Above); ok {
				lower++
			}
		}
	}
	if rng.HasUpperBound() {
		if key := sql.GetMySQLRangeCutKey(rng.UpperBound); key != nil {
			upper, hasUpper = uint64(oidRangeKey(key)), true
			if _, ok := rng.UpperBound.(sql.Above); ok {
				upper++
			}
		}
	}
	return lower, hasLower, upper, hasUpper
}

// oidRangeKey converts a range key over an oid column to its native OID.
func oidRangeKey(key any) uint32 {
	switch key := key.(type) {
	case id.Id:
		return idToOid(key)
	case uint32:
		return key
	default:
		panic(errors.Errorf("unexpected type %T for oid range key", key))
	}
}

// lessOidIndexedRows is a sort function for oidIndexedRow slices based on oid.
func lessOidIndexedRows(a, b []oidIndexedRow) bool {
	return a[0].oid < b[0].oid
}

// newOidIndex returns the unique index on the oid column of the given pg_catalog table.
func newOidIndex(tblName string) pgCatalogInMemIndex {
	return pgCatalogInMemIndex{
		name:        tblName + "_oid_index",
		tblName:     tblName,
		dbName:      PgCatalogName,
		uniq:        true,
		columnExprs: []sql.ColumnExpressionType{{Expression: tblName + ".oid", Type: pgtypes.Oid}},
	}
}

// lookupOidIndexPartitions returns the partitions for a lookup on an index created by newOidIndex.
func lookupOidIndexPartitions(lookup sql.IndexLookup) (sql.PartitionIter, error) {
	return &inMemIndexPartIter{
		part: inMemIndexPartition{
			idxName: lookup.Index.(pgCatalogInMemIndex).name,
			lookup:  lookup,
		},
	}, nil
}

// oidIndexScanIter returns the rows of the handler's table that match the lookup of the given partition, which must
// be on the index created by newOidIndex. All rows of the table are read from the handler's RowIter (with a nil
// partition) and indexed once per query.
func oidIndexScanIter(ctx *sql.Context, handler tables.Handler, partition inMemIndexPartition) (sql.RowIter, error) {
	pgCatalogCache, err := getPgCatalogCache(ctx)
	if err != nil {
		return nil, err
	}
	indexedRows, ok := pgCatalogCache.oidIndexes[handler.Name()]
	if !ok {
		rowIter, err := handler.RowIter(ctx, nil)
		if err != nil {
			return nil, err
		}
		rows, err := sql.RowIterToRows(ctx, rowIter)
		if err != nil {
			return nil, err
		}
		// Duplicate OIDs should not exist, but we use a non-unique storage so that no rows would be lost if they did
		indexedRows = oidIndexedRows{oidIdx: NewNonUniqueInMemIndexStorage[oidIndexedRow](lessOidIndexedRows)}
		for _, row := range rows {
			oidVal, ok := row[0].(id.Id)
			if !ok {
				return nil, errors.Errorf("unexpected type %T for the oid column of %s", row[0], handler.Name())
			}
			indexedRows.oidIdx.Add(oidIndexedRow{oid: idToOid(oidVal), row: row})
		}
		if pgCatalogCache.oidIndexes == nil {
			pgCatalogCache.oidIndexes = make(map[string]oidIndexedRows)
		}
		pgCatalogCache.oidIndexes[handler.Name()] = indexedRows
	}
	return &inMemIndexScanIter[oidIndexedRow]{
		lookup:         partition.lookup,
		rangeConverter: oidIndexRangeConverter{},
		btreeAccess:    indexedRows,
		rowConverter: func(r oidIndexedRow) sql.Row {
			return slices.Clone(r.row)
		},
	}, nil
}
