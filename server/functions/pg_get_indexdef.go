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

package functions

import (
	"fmt"
	"strings"

	"github.com/dolthub/dolt/go/libraries/doltcore/schema"
	"github.com/dolthub/dolt/go/libraries/doltcore/sqle/dtables"
	doltindex "github.com/dolthub/dolt/go/libraries/doltcore/sqle/index"
	"github.com/dolthub/go-mysql-server/sql"

	"github.com/dolthub/doltgresql/core/id"
	"github.com/dolthub/doltgresql/postgres/parser/lex"
	"github.com/dolthub/doltgresql/server/extensions"
	"github.com/dolthub/doltgresql/server/functions/framework"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// initPgGetIndexDef registers the functions to the catalog.
func initPgGetIndexDef() {
	framework.RegisterFunction(pg_get_indexdef_oid)
	framework.RegisterFunction(pg_get_indexdef_oid_integer_bool)
}

// pg_get_indexdef_oid represents the PostgreSQL system catalog information function.
var pg_get_indexdef_oid = framework.Function1{
	Name:               "pg_get_indexdef",
	Return:             pgtypes.Text,
	Parameters:         [1]*pgtypes.DoltgresType{pgtypes.Oid},
	IsNonDeterministic: true,
	Strict:             true,
	Callable: func(ctx *sql.Context, _ [2]*pgtypes.DoltgresType, val any) (any, error) {
		oidVal := val.(id.Id)
		result := ""
		err := RunCallback(ctx, oidVal, Callbacks{
			Index: func(ctx *sql.Context, schema ItemSchema, table ItemTable, index ItemIndex) (cont bool, err error) {
				result = IndexDef(ctx, index.Item, schema.Item.SchemaName(), table.Item.Schema(ctx))
				return false, nil
			},
		})
		if err != nil {
			return "", err
		}
		return result, nil
	},
}

// IndexName returns the name under which the given index is displayed, matching pg_class.
func IndexName(idx sql.Index) string {
	if idx.ID() == "PRIMARY" {
		return fmt.Sprintf("%s_pkey", idx.Table())
	}
	switch idx.(type) {
	case *dtables.BranchNameIndex, *dtables.TagNameIndex, *doltindex.CommitIndex:
		return fmt.Sprintf("%s_%s_key", idx.Table(), idx.ID())
	}
	// TODO: Unnamed indexes should have the format `<table>_<columns>_key`
	return idx.ID()
}

// IndexDef generates the CREATE INDEX statement for the given index, as returned by pg_get_indexdef and
// pg_indexes.indexdef. |tableSchema| is the schema of the indexed table.
func IndexDef(ctx *sql.Context, index sql.Index, schemaName string, tableSchema sql.Schema) string {
	using := strings.ToLower(index.IndexType())
	unique := ""
	if index.IsUnique() {
		unique = " UNIQUE"
	}

	cols := make([]string, len(index.Expressions()))
	for i, expr := range index.Expressions() {
		col := indexExprColumn(expr, tableSchema)
		if exprText, ok := RenderHiddenIndexColumnExpr(col); ok {
			cols[i] = exprText
		} else {
			cols[i] = lex.QuoteIdentIfNeeded(indexExprColumnName(expr))
			if method, opclass, ok := VectorIndexRendering(index, col); ok {
				using = method
				cols[i] += " " + opclass
			}
		}
		cols[i] += IndexColumnSuffix(ctx, index, i)
	}

	def := fmt.Sprintf("CREATE%s INDEX %s ON %s.%s USING %s (%s)", unique,
		lex.QuoteIdentIfNeeded(IndexName(index)), lex.QuoteIdentIfNeeded(schemaName),
		lex.QuoteIdentIfNeeded(index.Table()), using, strings.Join(cols, ", "))
	if sql.IndexNullsNotDistinct(index) {
		def += " NULLS NOT DISTINCT"
	}
	if pi, ok := index.(sql.PartialIndex); ok && pi.Predicate() != "" {
		def += " WHERE (" + pi.Predicate() + ")"
	}
	return def
}

// indexColumnExprs returns the rendered text of each column of the given index, in index column order. Plain columns
// render as the column name, functional expressions as their original SQL text.
func indexColumnExprs(index sql.Index, tableSchema sql.Schema) []string {
	cols := make([]string, len(index.Expressions()))
	for i, expr := range index.Expressions() {
		if exprText, ok := RenderHiddenIndexColumnExpr(indexExprColumn(expr, tableSchema)); ok {
			cols[i] = exprText
		} else {
			cols[i] = lex.QuoteIdentIfNeeded(indexExprColumnName(expr))
		}
	}
	return cols
}

// indexExprColumnName returns the column name from an index expression, which has the form `<table>.<column>`. The
// table name may itself contain dots, so the column is taken as the text after the last dot.
// TODO: this breaks for column names that contain a `.`, but this is a problem that happens throughout index analysis
// in the engine.
func indexExprColumnName(expr string) string {
	return expr[strings.LastIndex(expr, ".")+1:]
}

// indexExprColumn returns the column of |tableSchema| referenced by the given index expression, or nil if none.
func indexExprColumn(expr string, tableSchema sql.Schema) *sql.Column {
	for _, col := range tableSchema {
		if col.Source+"."+col.Name == expr {
			return col
		}
	}
	if idx := tableSchema.IndexOfColName(indexExprColumnName(expr)); idx >= 0 {
		return tableSchema[idx]
	}
	return nil
}

// IndexOpClasses returns the operator class stored for each column in the index, or nil when no column has one.
func IndexOpClasses(index sql.Index) []string {
	if idx, ok := index.(sql.OpClassIndex); ok {
		return idx.OpClasses()
	}
	return nil
}

// IndexColumnOrder returns the sort order of column `i` of the index. A column without a stored order is ascending with
// NULLs first, except in a primary key, which never stores one and has no NULLs to place.
func IndexColumnOrder(ctx *sql.Context, index sql.Index, i int) sql.IndexColumnOrder {
	if orders := sql.IndexColumnOrders(ctx, index); i < len(orders) {
		return orders[i]
	}
	return sql.IndexColumnOrder{NullsLast: index.ID() == "PRIMARY"}
}

// IndexColumnSuffix returns the operator class and sort order rendered after column `i` of the index, omitting the
// Postgres defaults.
func IndexColumnSuffix(ctx *sql.Context, index sql.Index, i int) string {
	var suffix string
	if opClasses := IndexOpClasses(index); i < len(opClasses) && opClasses[i] != "" {
		suffix += " " + opClasses[i]
	}
	order := IndexColumnOrder(ctx, index, i)
	switch {
	case order.Descending && order.NullsLast:
		suffix += " DESC NULLS LAST"
	case order.Descending:
		suffix += " DESC"
	case !order.NullsLast:
		suffix += " NULLS FIRST"
	}
	return suffix
}

// VectorIndexRendering returns the access method and operator class rendered for the given vector index over the given
// column.
func VectorIndexRendering(index sql.Index, col *sql.Column) (method string, opclass string, ok bool) {
	if col == nil || !index.IsVector() {
		return "", "", false
	}
	vectorIndex, ok := index.(interface {
		VectorProperties() schema.VectorProperties
	})
	if !ok {
		return "", "", false
	}
	colType, ok := col.Type.(*pgtypes.DoltgresType)
	if !ok {
		return "", "", false
	}
	declared, ok := extensions.GetOperatorClassForIndex(colType.Name(), vectorIndex.VectorProperties().DistanceType)
	if !ok {
		return "", "", false
	}
	return "hnsw", declared.Name, true
}

// RenderHiddenIndexColumnExpr returns the original SQL text of the functional expression backing
// |col|, a hidden system column created for an indexed functional expression (e.g. `upper(name)`
// rather than that column's internal identifier, `!hidden!idx1!0!0`). ok is false if col is nil or
// isn't such a column (e.g. it's a plain, user-visible column), in which case expr is "".
func RenderHiddenIndexColumnExpr(col *sql.Column) (expr string, ok bool) {
	if col == nil || !col.HiddenSystem || col.Generated == nil {
		return "", false
	}
	if unresolved, isUnresolved := col.Generated.Expr.(*sql.UnresolvedColumnDefault); isUnresolved {
		return unresolved.String(), true
	}
	return col.Generated.String(), true
}

// pg_get_indexdef_oid_integer_bool represents the PostgreSQL system catalog information function.
var pg_get_indexdef_oid_integer_bool = framework.Function3{
	Name:               "pg_get_indexdef",
	Return:             pgtypes.Text,
	Parameters:         [3]*pgtypes.DoltgresType{pgtypes.Oid, pgtypes.Int32, pgtypes.Bool},
	IsNonDeterministic: true,
	Strict:             true,
	Callable: func(ctx *sql.Context, _ [4]*pgtypes.DoltgresType, val1, val2, val3 any) (any, error) {
		oidVal := val1.(id.Id)
		colNo := val2.(int32)
		// The pretty flag only affects the formatting of expressions, which we don't reproduce, so
		// we return the same text either way.
		result := ""
		err := RunCallback(ctx, oidVal, Callbacks{
			Index: func(ctx *sql.Context, schema ItemSchema, table ItemTable, index ItemIndex) (cont bool, err error) {
				if colNo == 0 {
					result = IndexDef(ctx, index.Item, schema.Item.SchemaName(), table.Item.Schema(ctx))
					return false, nil
				}
				// A non-zero column number selects just that column's definition, or an empty
				// string if the index has no such column.
				cols := indexColumnExprs(index.Item, table.Item.Schema(ctx))
				if colNo >= 1 && int(colNo) <= len(cols) {
					result = cols[colNo-1]
				}
				return false, nil
			},
		})
		if err != nil {
			return "", err
		}
		return result, nil
	},
}
