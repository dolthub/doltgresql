// Copyright 2024 Dolthub, Inc.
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
	"io"

	"github.com/dolthub/go-mysql-server/sql"

	"github.com/dolthub/doltgresql/core/id"
	"github.com/dolthub/doltgresql/server/functions"
	"github.com/dolthub/doltgresql/server/tables"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// PgAttrdefName is a constant to the pg_attrdef name.
const PgAttrdefName = "pg_attrdef"

// InitPgAttrdef handles registration of the pg_attrdef handler.
func InitPgAttrdef() {
	tables.AddHandler(PgCatalogName, PgAttrdefName, PgAttrdefHandler{})
}

// PgAttrdefHandler is the handler for the pg_attrdef table.
type PgAttrdefHandler struct{}

var _ tables.Handler = PgAttrdefHandler{}
var _ tables.IndexedTableHandler = PgAttrdefHandler{}

// Name implements the interface tables.Handler.
func (p PgAttrdefHandler) Name() string {
	return PgAttrdefName
}

// RowIter implements the interface tables.Handler.
func (p PgAttrdefHandler) RowIter(ctx *sql.Context, partition sql.Partition) (sql.RowIter, error) {
	if idxPart, ok := partition.(inMemIndexPartition); ok {
		return oidIndexScanIter(ctx, p, idxPart)
	}
	// Use cached data from this process if it exists
	pgCatalogCache, err := getPgCatalogCache(ctx)
	if err != nil {
		return nil, err
	}

	if pgCatalogCache.attrdefCols == nil {
		var attrdefCols []functions.ItemColumnDefault
		var attrdefTableOIDs []id.Id
		err := functions.IterateCurrentDatabase(ctx, functions.Callbacks{
			ColumnDefault: func(ctx *sql.Context, _ functions.ItemSchema, table functions.ItemTable, col functions.ItemColumnDefault) (cont bool, err error) {
				attrdefCols = append(attrdefCols, col)
				attrdefTableOIDs = append(attrdefTableOIDs, table.OID.AsId())
				return true, nil
			},
		})
		if err != nil {
			return nil, err
		}
		pgCatalogCache.attrdefCols = attrdefCols
		pgCatalogCache.attrdefTableOIDs = attrdefTableOIDs
	}

	return &pgAttrdefRowIter{
		cols:      pgCatalogCache.attrdefCols,
		tableOIDs: pgCatalogCache.attrdefTableOIDs,
		idx:       0,
	}, nil
}

// Indexes implements the interface tables.IndexedTableHandler.
func (p PgAttrdefHandler) Indexes() ([]sql.Index, error) {
	return []sql.Index{newOidIndex(PgAttrdefName)}, nil
}

// LookupPartitions implements the interface tables.IndexedTableHandler.
func (p PgAttrdefHandler) LookupPartitions(ctx *sql.Context, lookup sql.IndexLookup) (sql.PartitionIter, error) {
	return lookupOidIndexPartitions(lookup)
}

// PkSchema implements the interface tables.Handler.
func (p PgAttrdefHandler) PkSchema() sql.PrimaryKeySchema {
	return sql.PrimaryKeySchema{
		Schema:     pgAttrdefSchema,
		PkOrdinals: nil,
	}
}

// pgAttrdefSchema is the schema for pg_attrdef.
var pgAttrdefSchema = sql.Schema{
	{Name: "oid", Type: pgtypes.Oid, Default: nil, Nullable: false, Source: PgAttrdefName},
	{Name: "adrelid", Type: pgtypes.Oid, Default: nil, Nullable: false, Source: PgAttrdefName},
	{Name: "adnum", Type: pgtypes.Int16, Default: nil, Nullable: false, Source: PgAttrdefName},
	{Name: "adbin", Type: pgtypes.Text, Default: nil, Nullable: false, Source: PgAttrdefName}, // TODO: collation C, type pg_node_tree
}

// pgAttrdefRowIter is the sql.RowIter for the pg_attrdef table.
type pgAttrdefRowIter struct {
	cols      []functions.ItemColumnDefault
	tableOIDs []id.Id
	idx       int
}

var _ sql.RowIter = (*pgAttrdefRowIter)(nil)

// Next implements the interface sql.RowIter.
func (iter *pgAttrdefRowIter) Next(ctx *sql.Context) (sql.Row, error) {
	if iter.idx >= len(iter.cols) {
		return nil, io.EOF
	}
	iter.idx++
	col := iter.cols[iter.idx-1]
	tableOid := iter.tableOIDs[iter.idx-1]

	// TODO: Implement adbin when pg_node_tree exists
	return sql.Row{
		col.OID.AsId(),                  // oid
		tableOid,                        // adrelid
		int16(col.Item.ColumnIndex + 1), // adnum
		nil,                             // adbin
	}, nil
}

// Close implements the interface sql.RowIter.
func (iter *pgAttrdefRowIter) Close(ctx *sql.Context) error {
	return nil
}
