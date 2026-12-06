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
	"github.com/dolthub/doltgresql/server/tables"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// PgTsTemplateName is a constant to the pg_ts_template name.
const PgTsTemplateName = "pg_ts_template"

// InitPgTsTemplate handles registration of the pg_ts_template handler.
func InitPgTsTemplate() {
	tables.AddHandler(PgCatalogName, PgTsTemplateName, PgTsTemplateHandler{})
}

// PgTsTemplateHandler is the handler for the pg_ts_template table.
type PgTsTemplateHandler struct{}

var _ tables.Handler = PgTsTemplateHandler{}
var _ tables.IndexedTableHandler = PgTsTemplateHandler{}

// Name implements the interface tables.Handler.
func (p PgTsTemplateHandler) Name() string {
	return PgTsTemplateName
}

// RowIter implements the interface tables.Handler.
func (p PgTsTemplateHandler) RowIter(ctx *sql.Context, partition sql.Partition) (sql.RowIter, error) {
	if idxPart, ok := partition.(inMemIndexPartition); ok {
		return oidIndexScanIter(ctx, p, idxPart)
	}
	// TODO: this only includes the "simple" template, since the other built-in templates (ispell, snowball,
	//  synonym, thesaurus) rely on dictionary support that Doltgres does not yet have
	return &pgTsTemplateRowIter{
		templates: defaultPostgresTsTemplates,
		idx:       0,
	}, nil
}

// Indexes implements the interface tables.IndexedTableHandler.
func (p PgTsTemplateHandler) Indexes() ([]sql.Index, error) {
	return []sql.Index{newOidIndex(PgTsTemplateName)}, nil
}

// LookupPartitions implements the interface tables.IndexedTableHandler.
func (p PgTsTemplateHandler) LookupPartitions(ctx *sql.Context, lookup sql.IndexLookup) (sql.PartitionIter, error) {
	return lookupOidIndexPartitions(lookup)
}

// PkSchema implements the interface tables.Handler.
func (p PgTsTemplateHandler) PkSchema() sql.PrimaryKeySchema {
	return sql.PrimaryKeySchema{
		Schema:     pgTsTemplateSchema,
		PkOrdinals: nil,
	}
}

// pgTsTemplateSchema is the schema for pg_ts_template.
var pgTsTemplateSchema = sql.Schema{
	{Name: "oid", Type: pgtypes.Oid, Default: nil, Nullable: false, Source: PgTsTemplateName},
	{Name: "tmplname", Type: pgtypes.Name, Default: nil, Nullable: false, Source: PgTsTemplateName},
	{Name: "tmplnamespace", Type: pgtypes.Oid, Default: nil, Nullable: false, Source: PgTsTemplateName},
	{Name: "tmplinit", Type: pgtypes.Regproc, Default: nil, Nullable: false, Source: PgTsTemplateName},
	{Name: "tmpllexize", Type: pgtypes.Regproc, Default: nil, Nullable: false, Source: PgTsTemplateName},
}

// pgTsTemplateRowIter is the sql.RowIter for the pg_ts_template table.
type pgTsTemplateRowIter struct {
	templates []tsTemplate
	idx       int
}

var _ sql.RowIter = (*pgTsTemplateRowIter)(nil)

// Next implements the interface sql.RowIter.
func (iter *pgTsTemplateRowIter) Next(ctx *sql.Context) (sql.Row, error) {
	if iter.idx >= len(iter.templates) {
		return nil, io.EOF
	}
	iter.idx++
	template := iter.templates[iter.idx-1]

	return sql.Row{
		template.oid,       // oid
		template.name,      // tmplname
		template.namespace, // tmplnamespace
		template.init,      // tmplinit
		template.lexize,    // tmpllexize
	}, nil
}

// Close implements the interface sql.RowIter.
func (iter *pgTsTemplateRowIter) Close(ctx *sql.Context) error {
	return nil
}

// tsTemplate represents a row in the pg_ts_template table.
type tsTemplate struct {
	oid       id.Id
	name      string
	namespace id.Id
	init      id.Id
	lexize    id.Id
}

// defaultPostgresTsTemplates is the list of built-in text search templates available in Postgres.
var defaultPostgresTsTemplates = []tsTemplate{
	{
		oid:       id.NewId(id.Section_TextSearchTemplate, "pg_catalog", "simple"),
		name:      "simple",
		namespace: id.NewNamespace("pg_catalog").AsId(),
		init:      id.NewFunction("pg_catalog", "dsimple_init", pgtypes.Internal.ID).AsId(),
		lexize:    id.NewFunction("pg_catalog", "dsimple_lexize", pgtypes.Internal.ID).AsId(),
	},
}
