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

package tables

import (
	"strings"

	"github.com/dolthub/go-mysql-server/sql"

	"github.com/dolthub/doltgresql/core/id"
)

// firstNormalObjectId is the first OID that PostgreSQL assigns to user objects (FirstNormalObjectId). System catalog
// tables have fixed OIDs below it.
const firstNormalObjectId = 16384

// CatalogIndexes returns the indexes that the system catalogs (such as pg_index and pg_class) report for this table.
// This includes the indexes from GetIndexes, along with the unique index on the oid column that every PostgreSQL system
// catalog with an oid column has (named <table>_oid_index). Such an index is only reported if the handler does not
// already provide one, and it is never used for lookups, so it is not returned by GetIndexes.
func (tbl *VirtualTable) CatalogIndexes(ctx *sql.Context) ([]sql.Index, error) {
	indexes, err := tbl.GetIndexes(ctx)
	if err != nil {
		return nil, err
	}
	if tbl.schema == nil || tbl.schema.SchemaName() != "pg_catalog" {
		return indexes, nil
	}
	// Only system catalog tables have fixed OIDs, which excludes the catalog views (such as pg_roles)
	if oid := id.Cache().ToOID(id.NewTable("pg_catalog", tbl.Name()).AsId()); oid == 0 || oid >= firstNormalObjectId {
		return indexes, nil
	}
	if tbl.Schema(ctx).IndexOfColName("oid") < 0 {
		return indexes, nil
	}
	for _, index := range indexes {
		if exprs := index.Expressions(); index.IsUnique() && len(exprs) == 1 && strings.EqualFold(exprs[0], tbl.Name()+".oid") {
			return indexes, nil
		}
	}
	return append(indexes, catalogOidIndex{tblName: tbl.Name(), dbName: tbl.schema.Name()}), nil
}

// catalogOidIndex is the unique index on the oid column of a system catalog table. It exists only so that the system
// catalogs describe the table as PostgreSQL does, and it is never used to look up rows.
type catalogOidIndex struct {
	tblName string
	dbName  string
}

var _ sql.Index = catalogOidIndex{}

// ID implements the interface sql.Index.
func (c catalogOidIndex) ID() string {
	return c.tblName + "_oid_index"
}

// Database implements the interface sql.Index.
func (c catalogOidIndex) Database() string {
	return c.dbName
}

// Table implements the interface sql.Index.
func (c catalogOidIndex) Table() string {
	return c.tblName
}

// Expressions implements the interface sql.Index.
func (c catalogOidIndex) Expressions() []string {
	return []string{c.tblName + ".oid"}
}

// IsUnique implements the interface sql.Index.
func (c catalogOidIndex) IsUnique() bool {
	return true
}

// IsSpatial implements the interface sql.Index.
func (c catalogOidIndex) IsSpatial() bool {
	return false
}

// IsFullText implements the interface sql.Index.
func (c catalogOidIndex) IsFullText() bool {
	return false
}

// IsVector implements the interface sql.Index.
func (c catalogOidIndex) IsVector() bool {
	return false
}

// Comment implements the interface sql.Index.
func (c catalogOidIndex) Comment() string {
	return ""
}

// IndexType implements the interface sql.Index.
func (c catalogOidIndex) IndexType() string {
	return "BTREE"
}

// IsGenerated implements the interface sql.Index.
func (c catalogOidIndex) IsGenerated() bool {
	return false
}

// ColumnExpressionTypes implements the interface sql.Index.
func (c catalogOidIndex) ColumnExpressionTypes(ctx *sql.Context) []sql.ColumnExpressionType {
	return nil
}

// CanSupport implements the interface sql.Index.
func (c catalogOidIndex) CanSupport(ctx *sql.Context, r ...sql.Range) bool {
	return false
}

// CanSupportOrderBy implements the interface sql.Index.
func (c catalogOidIndex) CanSupportOrderBy(expr sql.Expression) bool {
	return false
}

// PrefixLengths implements the interface sql.Index.
func (c catalogOidIndex) PrefixLengths() []uint16 {
	return []uint16{0}
}

// CoversColumns implements the interface sql.Index.
func (c catalogOidIndex) CoversColumns([]string) bool {
	return false
}
