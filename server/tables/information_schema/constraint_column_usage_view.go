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
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/information_schema"
)

// ConstraintColumnUsageViewName is the name of the CONSTRAINT_COLUMN_USAGE view.
const ConstraintColumnUsageViewName = "constraint_column_usage"

// newConstraintColumnUsageView creates a new information_schema.CONSTRAINT_COLUMN_USAGE view.
func newConstraintColumnUsageView() *information_schema.InformationSchemaTable {
	return &information_schema.InformationSchemaTable{
		TableName:   ConstraintColumnUsageViewName,
		TableSchema: constraintColumnUsageSchema,
		Reader:      constraintColumnUsageRowIter,
	}
}

// constraintColumnUsage is the schema for the information_schema.CONSTRAINT_COLUMN_USAGE view.
var constraintColumnUsageSchema = sql.Schema{
	{Name: "table_catalog", Type: sql_identifier, Default: nil, Nullable: true, Source: ConstraintColumnUsageViewName},
	{Name: "table_schema", Type: sql_identifier, Default: nil, Nullable: true, Source: ConstraintColumnUsageViewName},
	{Name: "table_name", Type: sql_identifier, Default: nil, Nullable: true, Source: ConstraintColumnUsageViewName},
	{Name: "column_name", Type: sql_identifier, Default: nil, Nullable: true, Source: ConstraintColumnUsageViewName},
	{Name: "constraint_catalog", Type: sql_identifier, Default: nil, Nullable: true, Source: ConstraintColumnUsageViewName},
	{Name: "constraint_schema", Type: sql_identifier, Default: nil, Nullable: true, Source: ConstraintColumnUsageViewName},
	{Name: "constraint_name", Type: sql_identifier, Default: nil, Nullable: true, Source: ConstraintColumnUsageViewName},
}

// constraintColumnUsageRowIter implements the sql.RowIter for the information_schema.CONSTRAINT_COLUMN_USAGE view. As in
// Postgres, it has a row for each column that a constraint uses: the constrained columns of primary keys and unique
// constraints, the referenced columns of foreign keys (in the referenced table), and the columns that check
// constraints' expressions use. NOT NULL columns are not shown, as in Postgres 15.
func constraintColumnUsageRowIter(ctx *sql.Context, _ sql.Catalog) (sql.RowIter, error) {
	tc, err := collectTableConstraints(ctx)
	if err != nil {
		return nil, err
	}
	var rows []sql.Row
	for _, c := range tc.constraints {
		tableSchema, tableName, columns := c.schema, c.table, c.columns
		switch c.kind {
		case constraintKindForeignKey:
			tableSchema, tableName = c.referencedTable()
			columns = c.foreignKey.ParentColumns
		case constraintKindCheck:
			if c.notNullColumn != "" {
				// Postgres 15 does not show NOT NULL columns in this view
				continue
			}
			columns, err = c.checkColumns(ctx)
			if err != nil {
				// A check whose expression no longer resolves still shows in the other views, so skip only its columns
				continue
			}
		}
		seen := make(map[string]struct{}, len(columns))
		for _, colName := range columns {
			if _, ok := seen[colName]; ok {
				continue
			}
			seen[colName] = struct{}{}
			rows = append(rows, sql.Row{
				c.catalog,   // table_catalog
				tableSchema, // table_schema
				tableName,   // table_name
				colName,     // column_name
				c.catalog,   // constraint_catalog
				c.schema,    // constraint_schema
				c.name,      // constraint_name
			})
		}
	}
	return sql.RowsToRowIter(rows...), nil
}
