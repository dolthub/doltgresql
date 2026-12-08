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
	"github.com/dolthub/doltgresql/server/extensions"
	"github.com/dolthub/doltgresql/server/tables"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// PgAmName is a constant to the pg_am name.
const PgAmName = "pg_am"

// InitPgAm handles registration of the pg_am handler.
func InitPgAm() {
	tables.AddHandler(PgCatalogName, PgAmName, PgAmHandler{})
}

// PgAmHandler is the handler for the pg_am table.
type PgAmHandler struct{}

var _ tables.Handler = PgAmHandler{}
var _ tables.IndexedTableHandler = PgAmHandler{}

// Name implements the interface tables.Handler.
func (p PgAmHandler) Name() string {
	return PgAmName
}

// RowIter implements the interface tables.Handler.
func (p PgAmHandler) RowIter(ctx *sql.Context, partition sql.Partition) (sql.RowIter, error) {
	if idxPart, ok := partition.(inMemIndexPartition); ok {
		return oidIndexScanIter(ctx, p, idxPart)
	}
	// Use cached data from this process if it exists
	pgCatalogCache, err := getPgCatalogCache(ctx)
	if err != nil {
		return nil, err
	}

	if pgCatalogCache.extensions == nil {
		err = cachePgExtensions(ctx, pgCatalogCache)
		if err != nil {
			return nil, err
		}
	}

	ams := defaultPostgresAms
	for _, ext := range pgCatalogCache.extensions {
		declaration, err := extensions.Get(ext.ExtName.Name())
		if err != nil {
			return nil, err
		}
		for _, am := range declaration.AccessMethods {
			ams = append(ams, accessMethod{
				oid:     id.NewAccessMethod(am.Name).AsId(),
				name:    am.Name,
				handler: id.NewFunction(ext.Namespace.SchemaName(), am.Handler, pgtypes.Internal.ID).AsId(),
				typ:     "i",
			})
		}
	}

	return &pgAmRowIter{
		ams: ams,
		idx: 0,
	}, nil
}

// Indexes implements the interface tables.IndexedTableHandler.
func (p PgAmHandler) Indexes() ([]sql.Index, error) {
	return []sql.Index{newOidIndex(PgAmName)}, nil
}

// LookupPartitions implements the interface tables.IndexedTableHandler.
func (p PgAmHandler) LookupPartitions(ctx *sql.Context, lookup sql.IndexLookup) (sql.PartitionIter, error) {
	return lookupOidIndexPartitions(lookup)
}

// PkSchema implements the interface tables.Handler.
func (p PgAmHandler) PkSchema() sql.PrimaryKeySchema {
	return sql.PrimaryKeySchema{
		Schema:     pgAmSchema,
		PkOrdinals: nil,
	}
}

// pgAmSchema is the schema for pg_am.
var pgAmSchema = sql.Schema{
	{Name: "oid", Type: pgtypes.Oid, Default: nil, Nullable: false, Source: PgAmName},
	{Name: "amname", Type: pgtypes.Name, Default: nil, Nullable: false, Source: PgAmName},
	{Name: "amhandler", Type: pgtypes.Regproc, Default: nil, Nullable: false, Source: PgAmName},
	{Name: "amtype", Type: pgtypes.InternalChar, Default: nil, Nullable: false, Source: PgAmName},
}

// pgAmRowIter is the sql.RowIter for the pg_am table.
type pgAmRowIter struct {
	ams []accessMethod
	idx int
}

var _ sql.RowIter = (*pgAmRowIter)(nil)

// Next implements the interface sql.RowIter.
func (iter *pgAmRowIter) Next(ctx *sql.Context) (sql.Row, error) {
	if iter.idx >= len(iter.ams) {
		return nil, io.EOF
	}
	iter.idx++
	am := iter.ams[iter.idx-1]

	return sql.Row{
		am.oid,     // oid
		am.name,    // amname
		am.handler, // amhandler
		am.typ,     // amtype
	}, nil
}

// Close implements the interface sql.RowIter.
func (iter *pgAmRowIter) Close(ctx *sql.Context) error {
	return nil
}

type accessMethod struct {
	oid     id.Id
	name    string
	handler id.Id
	typ     string
}

// defaultPostgresAms is the list of default access methods available in Postgres.
var defaultPostgresAms = []accessMethod{
	{oid: id.NewAccessMethod("heap").AsId(), name: "heap", handler: id.NewFunction("pg_catalog", "heap_tableam_handler", pgtypes.Internal.ID).AsId(), typ: "t"},
	{oid: id.NewAccessMethod("btree").AsId(), name: "btree", handler: id.NewFunction("pg_catalog", "bthandler", pgtypes.Internal.ID).AsId(), typ: "i"},
	{oid: id.NewAccessMethod("hash").AsId(), name: "hash", handler: id.NewFunction("pg_catalog", "hashhandler", pgtypes.Internal.ID).AsId(), typ: "i"},
	{oid: id.NewAccessMethod("gist").AsId(), name: "gist", handler: id.NewFunction("pg_catalog", "gisthandler", pgtypes.Internal.ID).AsId(), typ: "i"},
	{oid: id.NewAccessMethod("gin").AsId(), name: "gin", handler: id.NewFunction("pg_catalog", "ginhandler", pgtypes.Internal.ID).AsId(), typ: "i"},
	{oid: id.NewAccessMethod("spgist").AsId(), name: "spgist", handler: id.NewFunction("pg_catalog", "spghandler", pgtypes.Internal.ID).AsId(), typ: "i"},
	{oid: id.NewAccessMethod("brin").AsId(), name: "brin", handler: id.NewFunction("pg_catalog", "brinhandler", pgtypes.Internal.ID).AsId(), typ: "i"},
}
