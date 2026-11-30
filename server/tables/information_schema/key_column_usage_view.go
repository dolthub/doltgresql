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

// newKeyColumnUsageView returns an InformationSchemaTable for the information_schema.key_column_usage view.
func newKeyColumnUsageView() *information_schema.InformationSchemaTable {
	return &information_schema.InformationSchemaTable{
		TableName:   information_schema.KeyColumnUsageTableName,
		TableSchema: keyColumnUsageSchema,
		Reader:      keyColumnUsageRowIter,
	}
}

// keyColumnUsageSchema is the schema for the information_schema.key_column_usage view.
var keyColumnUsageSchema = sql.Schema{
	{Name: "constraint_catalog", Type: sql_identifier, Default: nil, Nullable: true, Source: information_schema.KeyColumnUsageTableName},
	{Name: "constraint_schema", Type: sql_identifier, Default: nil, Nullable: true, Source: information_schema.KeyColumnUsageTableName},
	{Name: "constraint_name", Type: sql_identifier, Default: nil, Nullable: true, Source: information_schema.KeyColumnUsageTableName},
	{Name: "table_catalog", Type: sql_identifier, Default: nil, Nullable: true, Source: information_schema.KeyColumnUsageTableName},
	{Name: "table_schema", Type: sql_identifier, Default: nil, Nullable: true, Source: information_schema.KeyColumnUsageTableName},
	{Name: "table_name", Type: sql_identifier, Default: nil, Nullable: true, Source: information_schema.KeyColumnUsageTableName},
	{Name: "column_name", Type: sql_identifier, Default: nil, Nullable: true, Source: information_schema.KeyColumnUsageTableName},
	{Name: "ordinal_position", Type: cardinal_number, Default: nil, Nullable: true, Source: information_schema.KeyColumnUsageTableName},
	{Name: "position_in_unique_constraint", Type: cardinal_number, Default: nil, Nullable: true, Source: information_schema.KeyColumnUsageTableName},
}

// keyColumnUsageRowIter implements the sql.RowIter for the information_schema.key_column_usage view. It has a row for
// each column of every primary key, unique constraint and foreign key.
func keyColumnUsageRowIter(ctx *sql.Context, _ sql.Catalog) (sql.RowIter, error) {
	tc, err := collectTableConstraints(ctx)
	if err != nil {
		return nil, err
	}
	var rows []sql.Row
	for _, c := range tc.constraints {
		if c.kind == constraintKindCheck {
			continue
		}
		var referenced *tableConstraint
		if c.kind == constraintKindForeignKey {
			referenced = tc.referencedConstraint(c)
		}
		for i, colName := range c.columns {
			var positionInUnique any
			if referenced != nil && i < len(c.foreignKey.ParentColumns) {
				for j, refCol := range referenced.columns {
					if refCol == c.foreignKey.ParentColumns[i] {
						positionInUnique = int32(j + 1)
						break
					}
				}
			}
			rows = append(rows, sql.Row{
				c.catalog,        // constraint_catalog
				c.schema,         // constraint_schema
				c.name,           // constraint_name
				c.catalog,        // table_catalog
				c.schema,         // table_schema
				c.table,          // table_name
				colName,          // column_name
				int32(i + 1),     // ordinal_position
				positionInUnique, // position_in_unique_constraint
			})
		}
	}
	return sql.RowsToRowIter(rows...), nil
}
