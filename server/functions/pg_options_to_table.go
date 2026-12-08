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

package functions

import (
	"io"
	"strings"

	"github.com/dolthub/go-mysql-server/sql"

	"github.com/dolthub/doltgresql/server/functions/framework"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// initPgOptionsToTable registers the functions to the catalog.
func initPgOptionsToTable() {
	framework.RegisterFunction(pg_options_to_table_text_array)
}

// pgOptionsToTableName is the name of the pg_options_to_table function.
const pgOptionsToTableName = "pg_options_to_table"

// pg_options_to_table_text_array represents the PostgreSQL function of the same name. It splits each "name=value"
// entry of an options array, such as pg_class.reloptions, into a row. As in PostgreSQL, an entry is split at its first
// "=", and an entry without one has a NULL value.
var pg_options_to_table_text_array = framework.Function1{
	Name:       pgOptionsToTableName,
	Return:     pgtypes.Record, // SETOF record
	Parameters: [1]*pgtypes.DoltgresType{pgtypes.TextArray},
	Strict:     true,
	SRF:        true,
	Callable: func(ctx *sql.Context, _ [2]*pgtypes.DoltgresType, val any) (any, error) {
		options := val.([]any)
		i := 0
		return pgtypes.NewSetReturningFunctionRowIter(func(ctx *sql.Context) (sql.Row, error) {
			for i < len(options) {
				option := options[i]
				i++
				if option == nil {
					continue
				}
				name, value, found := strings.Cut(option.(string), "=")
				if !found {
					return sql.Row{name, nil}, nil
				}
				return sql.Row{name, value}, nil
			}
			return nil, io.EOF
		}), nil
	},
	OutParams: sql.Schema{
		{Name: "option_name", Type: pgtypes.Text, Default: nil, Nullable: false, Source: pgOptionsToTableName},
		{Name: "option_value", Type: pgtypes.Text, Default: nil, Nullable: true, Source: pgOptionsToTableName},
	},
}
