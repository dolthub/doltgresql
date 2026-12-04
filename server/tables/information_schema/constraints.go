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

package information_schema

import (
	"fmt"
	"sort"

	"github.com/dolthub/dolt/go/libraries/doltcore/doltdb"
	"github.com/dolthub/dolt/go/libraries/doltcore/sqle/expranalysis"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/expression"
	"github.com/dolthub/go-mysql-server/sql/plan"
	"github.com/dolthub/go-mysql-server/sql/transform"

	"github.com/dolthub/doltgresql/core/id"
	"github.com/dolthub/doltgresql/server/functions"
	"github.com/dolthub/doltgresql/server/tables/pgcatalog"
)

// constraintKind is the kind of table constraint, as information_schema.table_constraints displays it.
type constraintKind string

const (
	constraintKindCheck      constraintKind = "CHECK"
	constraintKindForeignKey constraintKind = "FOREIGN KEY"
	constraintKindPrimaryKey constraintKind = "PRIMARY KEY"
	constraintKindUnique     constraintKind = "UNIQUE"
)

// tableConstraint is a constraint on a table, as the information_schema constraint views display it.
type tableConstraint struct {
	kind     constraintKind
	catalog  string
	schema   string
	table    string
	name     string
	enforced bool
	// columns holds the constrained columns of primary keys, unique constraints and foreign keys.
	columns []string
	// foreignKey is set for foreign keys only.
	foreignKey *sql.ForeignKeyConstraint
	// checkExpression is set for check constraints only.
	checkExpression string
	// notNullColumn is set for the check constraints that Postgres 15 shows for NOT NULL columns, which have no
	// checkExpression. These are not shown in constraint_column_usage.
	notNullColumn string
}

// tableConstraints holds every table constraint of the current database, in iteration order.
type tableConstraints struct {
	constraints []*tableConstraint
}

// collectTableConstraints gathers the primary keys, unique constraints, foreign keys and check constraints of every
// table in the current database. As in Postgres 15, each NOT NULL column is also a check constraint, named after the OIDs
// of its schema and table and its column number.
func collectTableConstraints(ctx *sql.Context) (*tableConstraints, error) {
	tc := &tableConstraints{}
	err := functions.IterateCurrentDatabase(ctx, functions.Callbacks{
		Check: func(ctx *sql.Context, schema functions.ItemSchema, table functions.ItemTable, check functions.ItemCheck) (cont bool, err error) {
			tc.constraints = append(tc.constraints, &tableConstraint{
				kind:     constraintKindCheck,
				catalog:  schema.Item.Name(),
				schema:   schema.Item.SchemaName(),
				table:    table.Item.Name(),
				name:     check.Item.Name,
				enforced: check.Item.Enforced,

				checkExpression: check.Item.CheckExpression,
			})
			return true, nil
		},
		ForeignKey: func(ctx *sql.Context, schema functions.ItemSchema, table functions.ItemTable, foreignKey functions.ItemForeignKey) (cont bool, err error) {
			fk := foreignKey.Item
			tc.constraints = append(tc.constraints, &tableConstraint{
				kind:       constraintKindForeignKey,
				catalog:    schema.Item.Name(),
				schema:     schema.Item.SchemaName(),
				table:      table.Item.Name(),
				name:       fk.Name,
				enforced:   true,
				columns:    fk.Columns,
				foreignKey: &fk,
			})
			return true, nil
		},
		Index: func(ctx *sql.Context, schema functions.ItemSchema, table functions.ItemTable, index functions.ItemIndex) (cont bool, err error) {
			kind := constraintKindPrimaryKey
			if index.Item.ID() != "PRIMARY" {
				if !index.Item.IsUnique() {
					// Non-unique indexes are not constraints
					return true, nil
				}
				kind = constraintKindUnique
			}
			var columns []string
			for _, expr := range index.Item.Expressions() {
				if col := plan.GetColumnFromIndexExpr(ctx, expr, table.Item); col != nil {
					columns = append(columns, col.Name)
				}
			}
			tc.constraints = append(tc.constraints, &tableConstraint{
				kind:     kind,
				catalog:  schema.Item.Name(),
				schema:   schema.Item.SchemaName(),
				table:    table.Item.Name(),
				name:     pgcatalog.FormatIndexName(index.Item),
				enforced: true,
				columns:  columns,
			})
			return true, nil
		},
		Table: func(ctx *sql.Context, schema functions.ItemSchema, table functions.ItemTable) (cont bool, err error) {
			if schema.IsSystemSchema() {
				return true, nil
			}
			schemaOID := id.Cache().ToOID(schema.OID.AsId())
			tableOID := id.Cache().ToOID(table.OID.AsId())
			for i, col := range table.Item.Schema(ctx) {
				if col.Nullable {
					continue
				}
				tc.constraints = append(tc.constraints, &tableConstraint{
					kind:          constraintKindCheck,
					catalog:       schema.Item.Name(),
					schema:        schema.Item.SchemaName(),
					table:         table.Item.Name(),
					name:          fmt.Sprintf("%d_%d_%d_not_null", schemaOID, tableOID, i+1),
					enforced:      true,
					notNullColumn: col.Name,
				})
			}
			return true, nil
		},
	})
	if err != nil {
		return nil, err
	}
	return tc, nil
}

// referencedConstraint returns the primary key or unique constraint that the given foreign key references, or nil if
// none is found. This is the constraint whose columns match the foreign key's referenced columns.
func (tc *tableConstraints) referencedConstraint(fkConstraint *tableConstraint) *tableConstraint {
	fk := fkConstraint.foreignKey
	parentSchema, _ := fkConstraint.referencedTable()
	var match *tableConstraint
	for _, c := range tc.constraints {
		if (c.kind != constraintKindPrimaryKey && c.kind != constraintKindUnique) ||
			c.schema != parentSchema || c.table != fk.ParentTable || !sameColumnSet(c.columns, fk.ParentColumns) {
			continue
		}
		// Prefer the primary key when a unique constraint covers the same columns
		if match == nil || c.kind == constraintKindPrimaryKey {
			match = c
		}
	}
	return match
}

// referencedTable returns the schema and table that the foreign key references.
func (c *tableConstraint) referencedTable() (schema string, table string) {
	schema = c.foreignKey.ParentSchema
	if schema == "" {
		schema = c.schema
	}
	return schema, c.foreignKey.ParentTable
}

// checkClause returns the check_clause that information_schema.check_constraints shows for a check constraint.
func (c *tableConstraint) checkClause(ctx *sql.Context) string {
	if c.notNullColumn != "" {
		return c.notNullColumn + " IS NOT NULL"
	}
	return functions.DisplayCheckExpression(ctx, doltdb.TableName{Schema: c.schema, Name: c.table}, c.checkExpression)
}

// checkColumns returns the columns that a check constraint's expression uses, in table column order. The expression is
// resolved against its table, so names inside string literals or function names are never mistaken for columns.
func (c *tableConstraint) checkColumns(ctx *sql.Context) ([]string, error) {
	expr, err := expranalysis.ResolveExpression(ctx, doltdb.TableName{Schema: c.schema, Name: c.table}, c.checkExpression)
	if err != nil {
		return nil, err
	}
	fieldsByIndex := make(map[int]string)
	transform.InspectExpr(ctx, expr, func(ctx *sql.Context, e sql.Expression) bool {
		if field, ok := e.(*expression.GetField); ok {
			fieldsByIndex[field.Index()] = field.Name()
		}
		return false
	})
	indexes := make([]int, 0, len(fieldsByIndex))
	for idx := range fieldsByIndex {
		indexes = append(indexes, idx)
	}
	sort.Ints(indexes)
	columns := make([]string, len(indexes))
	for i, idx := range indexes {
		columns[i] = fieldsByIndex[idx]
	}
	return columns, nil
}

// sameColumnSet returns whether both column lists contain the same columns, ignoring order.
func sameColumnSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	set := make(map[string]struct{}, len(a))
	for _, col := range a {
		set[col] = struct{}{}
	}
	for _, col := range b {
		if _, ok := set[col]; !ok {
			return false
		}
	}
	return true
}

// yesOrNo converts a boolean to the yes_or_no domain's values.
func yesOrNo(b bool) string {
	if b {
		return "YES"
	}
	return "NO"
}
