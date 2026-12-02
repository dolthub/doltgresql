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

// newTableConstraintsView returns an InformationSchemaTable for the information_schema.table_constraints view.
func newTableConstraintsView() *information_schema.InformationSchemaTable {
	return &information_schema.InformationSchemaTable{
		TableName:   information_schema.TableConstraintsTableName,
		TableSchema: tableConstraintsSchema,
		Reader:      tableConstraintsRowIter,
	}
}

// tableConstraintsSchema is the schema for the information_schema.table_constraints view.
var tableConstraintsSchema = sql.Schema{
	{Name: "constraint_catalog", Type: sql_identifier, Default: nil, Nullable: true, Source: information_schema.TableConstraintsTableName},
	{Name: "constraint_schema", Type: sql_identifier, Default: nil, Nullable: true, Source: information_schema.TableConstraintsTableName},
	{Name: "constraint_name", Type: sql_identifier, Default: nil, Nullable: true, Source: information_schema.TableConstraintsTableName},
	{Name: "table_catalog", Type: sql_identifier, Default: nil, Nullable: true, Source: information_schema.TableConstraintsTableName},
	{Name: "table_schema", Type: sql_identifier, Default: nil, Nullable: true, Source: information_schema.TableConstraintsTableName},
	{Name: "table_name", Type: sql_identifier, Default: nil, Nullable: true, Source: information_schema.TableConstraintsTableName},
	{Name: "constraint_type", Type: character_data, Default: nil, Nullable: true, Source: information_schema.TableConstraintsTableName},
	{Name: "is_deferrable", Type: yes_or_no, Default: nil, Nullable: true, Source: information_schema.TableConstraintsTableName},
	{Name: "initially_deferred", Type: yes_or_no, Default: nil, Nullable: true, Source: information_schema.TableConstraintsTableName},
	{Name: "enforced", Type: yes_or_no, Default: nil, Nullable: true, Source: information_schema.TableConstraintsTableName},
	{Name: "nulls_distinct", Type: yes_or_no, Default: nil, Nullable: true, Source: information_schema.TableConstraintsTableName},
}

// tableConstraintsRowIter implements the sql.RowIter for the information_schema.table_constraints view.
func tableConstraintsRowIter(ctx *sql.Context, _ sql.Catalog) (sql.RowIter, error) {
	tc, err := collectTableConstraints(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]sql.Row, 0, len(tc.constraints))
	for _, c := range tc.constraints {
		// Postgres only shows nulls_distinct for unique constraints
		var nullsDistinct any
		if c.kind == constraintKindUnique {
			nullsDistinct = "YES"
		}
		rows = append(rows, sql.Row{
			c.catalog,           // constraint_catalog
			c.schema,            // constraint_schema
			c.name,              // constraint_name
			c.catalog,           // table_catalog
			c.schema,            // table_schema
			c.table,             // table_name
			string(c.kind),      // constraint_type
			"NO",                // is_deferrable
			"NO",                // initially_deferred
			yesOrNo(c.enforced), // enforced
			nullsDistinct,       // nulls_distinct
		})
	}
	return sql.RowsToRowIter(rows...), nil
}
