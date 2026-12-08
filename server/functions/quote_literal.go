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
	"github.com/dolthub/go-mysql-server/sql"

	"github.com/dolthub/doltgresql/server/functions/framework"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// initQuoteLiteral registers the functions to the catalog.
func initQuoteLiteral() {
	framework.RegisterFunction(quote_literal_text)
	framework.RegisterFunction(quote_literal_anyelement)
	framework.RegisterFunction(quote_nullable_text)
	framework.RegisterFunction(quote_nullable_anyelement)
}

// quote_literal_text represents the PostgreSQL function of the same name, taking the same parameters. The quoting is
// done by quoteLiteral, which is shared with format's %L.
var quote_literal_text = framework.Function1{
	Name:       "quote_literal",
	Return:     pgtypes.Text,
	Parameters: [1]*pgtypes.DoltgresType{pgtypes.Text},
	Strict:     true,
	Callable: func(ctx *sql.Context, _ [2]*pgtypes.DoltgresType, val any) (any, error) {
		str, err := framework.UnwrapString(ctx, val)
		if err != nil {
			return nil, err
		}
		return quoteLiteral(str), nil
	},
}

// quote_literal_anyelement represents the PostgreSQL function of the same name, taking the same parameters. The value
// is converted to its text form before being quoted.
var quote_literal_anyelement = framework.Function1{
	Name:       "quote_literal",
	Return:     pgtypes.Text,
	Parameters: [1]*pgtypes.DoltgresType{pgtypes.AnyElement},
	Strict:     true,
	Callable: func(ctx *sql.Context, paramsAndReturn [2]*pgtypes.DoltgresType, val any) (any, error) {
		str, err := paramsAndReturn[0].IoOutput(ctx, val)
		if err != nil {
			return nil, err
		}
		return quoteLiteral(str), nil
	},
}

// quote_nullable_text represents the PostgreSQL function of the same name, taking the same parameters. Unlike
// quote_literal, a NULL value returns the unquoted string NULL.
var quote_nullable_text = framework.Function1{
	Name:       "quote_nullable",
	Return:     pgtypes.Text,
	Parameters: [1]*pgtypes.DoltgresType{pgtypes.Text},
	Strict:     false,
	Callable: func(ctx *sql.Context, _ [2]*pgtypes.DoltgresType, val any) (any, error) {
		if val == nil {
			return "NULL", nil
		}
		str, err := framework.UnwrapString(ctx, val)
		if err != nil {
			return nil, err
		}
		return quoteLiteral(str), nil
	},
}

// quote_nullable_anyelement represents the PostgreSQL function of the same name, taking the same parameters.
var quote_nullable_anyelement = framework.Function1{
	Name:       "quote_nullable",
	Return:     pgtypes.Text,
	Parameters: [1]*pgtypes.DoltgresType{pgtypes.AnyElement},
	Strict:     false,
	Callable: func(ctx *sql.Context, paramsAndReturn [2]*pgtypes.DoltgresType, val any) (any, error) {
		if val == nil {
			return "NULL", nil
		}
		str, err := paramsAndReturn[0].IoOutput(ctx, val)
		if err != nil {
			return nil, err
		}
		return quoteLiteral(str), nil
	},
}
