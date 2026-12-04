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

// newReferentialConstraintsView returns an InformationSchemaTable for the information_schema.referential_constraints
// view.
func newReferentialConstraintsView() *information_schema.InformationSchemaTable {
	return &information_schema.InformationSchemaTable{
		TableName:   information_schema.ReferentialConstraintsTableName,
		TableSchema: referentialConstraintsSchema,
		Reader:      referentialConstraintsRowIter,
	}
}

// referentialConstraintsSchema is the schema for the information_schema.referential_constraints view.
var referentialConstraintsSchema = sql.Schema{
	{Name: "constraint_catalog", Type: sql_identifier, Default: nil, Nullable: true, Source: information_schema.ReferentialConstraintsTableName},
	{Name: "constraint_schema", Type: sql_identifier, Default: nil, Nullable: true, Source: information_schema.ReferentialConstraintsTableName},
	{Name: "constraint_name", Type: sql_identifier, Default: nil, Nullable: true, Source: information_schema.ReferentialConstraintsTableName},
	{Name: "unique_constraint_catalog", Type: sql_identifier, Default: nil, Nullable: true, Source: information_schema.ReferentialConstraintsTableName},
	{Name: "unique_constraint_schema", Type: sql_identifier, Default: nil, Nullable: true, Source: information_schema.ReferentialConstraintsTableName},
	{Name: "unique_constraint_name", Type: sql_identifier, Default: nil, Nullable: true, Source: information_schema.ReferentialConstraintsTableName},
	{Name: "match_option", Type: character_data, Default: nil, Nullable: true, Source: information_schema.ReferentialConstraintsTableName},
	{Name: "update_rule", Type: character_data, Default: nil, Nullable: true, Source: information_schema.ReferentialConstraintsTableName},
	{Name: "delete_rule", Type: character_data, Default: nil, Nullable: true, Source: information_schema.ReferentialConstraintsTableName},
}

// referentialConstraintsRowIter implements the sql.RowIter for the information_schema.referential_constraints view.
func referentialConstraintsRowIter(ctx *sql.Context, _ sql.Catalog) (sql.RowIter, error) {
	tc, err := collectTableConstraints(ctx)
	if err != nil {
		return nil, err
	}
	var rows []sql.Row
	for _, c := range tc.constraints {
		if c.kind != constraintKindForeignKey {
			continue
		}
		var uniqueCatalog, uniqueSchema, uniqueName any
		if referenced := tc.referencedConstraint(c); referenced != nil {
			uniqueCatalog = referenced.catalog
			uniqueSchema = referenced.schema
			uniqueName = referenced.name
		}
		matchOption := "NONE"
		switch c.foreignKey.MatchType {
		case sql.ForeignKeyMatchType_Full:
			matchOption = "FULL"
		case sql.ForeignKeyMatchType_Partial:
			matchOption = "PARTIAL"
		}
		rows = append(rows, sql.Row{
			c.catalog,                                // constraint_catalog
			c.schema,                                 // constraint_schema
			c.name,                                   // constraint_name
			uniqueCatalog,                            // unique_constraint_catalog
			uniqueSchema,                             // unique_constraint_schema
			uniqueName,                               // unique_constraint_name
			matchOption,                              // match_option
			referentialAction(c.foreignKey.OnUpdate), // update_rule
			referentialAction(c.foreignKey.OnDelete), // delete_rule
		})
	}
	return sql.RowsToRowIter(rows...), nil
}

// referentialAction converts a foreign key action to the value that the update_rule and delete_rule columns display.
func referentialAction(action sql.ForeignKeyReferentialAction) string {
	if action == sql.ForeignKeyReferentialAction_DefaultAction {
		return string(sql.ForeignKeyReferentialAction_NoAction)
	}
	return string(action)
}
