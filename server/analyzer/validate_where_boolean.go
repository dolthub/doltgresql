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

package analyzer

import (
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/analyzer"
	"github.com/dolthub/go-mysql-server/sql/plan"
	"github.com/dolthub/go-mysql-server/sql/transform"

	"github.com/dolthub/doltgresql/postgres/parser/pgcode"
	"github.com/dolthub/doltgresql/postgres/parser/pgerror"
	"github.com/dolthub/doltgresql/server/functions"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// ValidateWhereBoolean returns an error when a WHERE clause's condition is not of type boolean, matching Postgres's
// "argument of WHERE must be type boolean, not type X" error. Only Doltgres types are checked; expressions that still
// carry GMS types are left alone. This must run before GMS's simplifyFilters rule, which removes constant filters such
// as WHERE 1.
func ValidateWhereBoolean(ctx *sql.Context, a *analyzer.Analyzer, node sql.Node, scope *plan.Scope, selector analyzer.RuleSelector, qFlags *sql.QueryFlags) (sql.Node, transform.TreeIdentity, error) {
	if err := validateWhereBoolean(ctx, node); err != nil {
		return nil, transform.SameTree, err
	}
	return node, transform.SameTree, nil
}

// validateWhereBoolean walks the given node, including any subqueries held by its expressions, and returns an error
// for the first Filter whose condition cannot be coerced to boolean.
func validateWhereBoolean(ctx *sql.Context, node sql.Node) error {
	var err error
	transform.InspectWithOpaque(ctx, node, func(ctx *sql.Context, n sql.Node) bool {
		if filter, ok := n.(*plan.Filter); ok {
			if typ, ok := filter.Expression.Type(ctx).(*pgtypes.DoltgresType); ok && !isBooleanCoercible(typ) {
				typName, fmtErr := functions.FormatType(ctx, typ.ID.AsId(), nil)
				if fmtErr != nil {
					err = fmtErr
				} else {
					err = pgerror.Newf(pgcode.DatatypeMismatch, "argument of WHERE must be type boolean, not type %s", typName)
				}
				return false
			}
		}
		if exprs, ok := n.(sql.Expressioner); ok {
			for _, expr := range exprs.Expressions() {
				transform.InspectExpr(ctx, expr, func(ctx *sql.Context, e sql.Expression) bool {
					if sq, ok := e.(*plan.Subquery); ok && sq.Query != nil {
						err = validateWhereBoolean(ctx, sq.Query)
					}
					return err != nil
				})
				if err != nil {
					return false
				}
			}
		}
		return true
	})
	return err
}

// isBooleanCoercible returns whether Postgres would accept an expression of the given type as a boolean condition:
// boolean itself, an unknown-typed literal (such as NULL or 'true'), or a domain over boolean.
func isBooleanCoercible(typ *pgtypes.DoltgresType) bool {
	if typ.TypType == pgtypes.TypeType_Domain {
		typ = typ.DomainUnderlyingBaseType()
	}
	return typ.ID == pgtypes.Bool.ID || typ.ID == pgtypes.Unknown.ID
}
