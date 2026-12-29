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

package analyzer

import (
	"strconv"
	"strings"
	"time"

	"github.com/cockroachdb/apd/v3"
	"github.com/cockroachdb/errors"
	"github.com/dolthub/dolt/go/libraries/doltcore/doltdb"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/analyzer"
	"github.com/dolthub/go-mysql-server/sql/expression"
	"github.com/dolthub/go-mysql-server/sql/plan"
	"github.com/dolthub/go-mysql-server/sql/transform"
	"github.com/dolthub/go-mysql-server/sql/types"
	"github.com/dolthub/vitess/go/vt/proto/query"

	pgexprs "github.com/dolthub/doltgresql/server/expression"
	"github.com/dolthub/doltgresql/server/functions/framework"
	pgtransform "github.com/dolthub/doltgresql/server/transform"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// TypeSanitizer converts all GMS types into Doltgres types. Some places, such as parameter binding, will always default
// to GMS types, so by taking care of all conversions here, we can ensure that Doltgres only needs to worry about its
// own types. *plan.ExistsSubquery is deliberately NOT handled here (see TypeSanitizeExistsSubquery).
func TypeSanitizer(ctx *sql.Context, a *analyzer.Analyzer, node sql.Node, scope *plan.Scope, selector analyzer.RuleSelector, qFlags *sql.QueryFlags) (sql.Node, transform.TreeIdentity, error) {
	// TODO: this probably should not be opaque, we should let the analyzer dig into subqueries and analyze them when
	//  it chooses. Doing all type transformations upfront like this masks bugs where certain tyupe conversion errors
	//  only manifest in a subquery
	return pgtransform.NodeWithOpaque(ctx, node, func(ctx *sql.Context, n sql.Node) (sql.Node, transform.TreeIdentity, error) {
		return sanitizeNodeExprs(ctx, n, scope)
	})
}

// sanitizeNodeExprs converts every GMS-typed expression held by a single node into its Doltgres equivalent. It's the
// per-node callback driving TypeSanitizer's single tree walk: sanitizeExtraNodeExprs handles the handful of node
// types whose Expressions()/WithExpressions() implementation doesn't expose everything they hold, and
// transform.OneNodeExprsWithNode then handles the node's ordinary Expressions().
func sanitizeNodeExprs(ctx *sql.Context, n sql.Node, scope *plan.Scope) (sql.Node, transform.TreeIdentity, error) {
	n, sameExtra, err := sanitizeExtraNodeExprs(ctx, n, scope)
	if err != nil {
		return nil, transform.SameTree, err
	}
	n, sameOrdinary, err := transform.OneNodeExprsWithNode(ctx, n, func(ctx *sql.Context, n sql.Node, expr sql.Expression) (sql.Expression, transform.TreeIdentity, error) {
		return sanitizeExprType(ctx, n, scope, expr)
	})
	if err != nil {
		return nil, transform.SameTree, err
	}
	return n, sameExtra && sameOrdinary, nil
}

// sanitizeExtraNodeExprs applies sanitizeExprType to expressions that a node holds outside of its ordinary
// Expressions()/WithExpressions() implementation. This is where to add a case for any future node type with
// the same shape of problem.
func sanitizeExtraNodeExprs(ctx *sql.Context, n sql.Node, scope *plan.Scope) (sql.Node, transform.TreeIdentity, error) {
	switch n := n.(type) {
	case *plan.AlterIndex:
		if len(n.Columns) == 0 {
			return n, transform.SameTree, nil
		}
		newColumns := append([]sql.IndexColumn(nil), n.Columns...)
		sameTree := transform.SameTree
		for i, col := range n.Columns {
			if col.Expression == nil {
				continue
			}
			newExpr, same, err := transform.ExprWithNode(ctx, n, col.Expression, func(ctx *sql.Context, n sql.Node, expr sql.Expression) (sql.Expression, transform.TreeIdentity, error) {
				return sanitizeExprType(ctx, n, scope, expr)
			})
			if err != nil {
				return nil, transform.SameTree, err
			}
			if same {
				continue
			}
			sameTree = transform.NewTree
			newColumns[i].Expression = newExpr
		}
		if sameTree == transform.SameTree {
			return n, transform.SameTree, nil
		}
		newNode, err := n.WithColumns(newColumns)
		return newNode, transform.NewTree, err
	default:
		return n, transform.SameTree, nil
	}
}

// sanitizeExprType is the per-expression conversion applied by TypeSanitizer.
func sanitizeExprType(ctx *sql.Context, n sql.Node, scope *plan.Scope, expr sql.Expression) (sql.Expression, transform.TreeIdentity, error) {
	// This can be updated if we find more expressions that return GMS types.
	// These should eventually be replaced with Doltgres-equivalents over time, rendering this function unnecessary.
	switch expr := expr.(type) {
	case *expression.GetField:
		if _, ok := expr.Type(ctx).(*pgtypes.DoltgresType); ok {
			return expr, transform.SameTree, nil
		}
		// Refresh GetFields whose child/outer schema was already sanitized from a GMS type to a DoltgresType
		// (e.g., subquery or CTE columns projecting AND/OR/NOT/LIKE or GMS functions).
		if dt := sanitizedFieldType(ctx, n, scope, expr); dt != nil {
			return expr.WithType(dt), transform.NewTree, nil
		}
		switch n := n.(type) {
		case *plan.Project, *plan.Filter, *plan.GroupBy:
			// Dolt system tables and table functions do not have doltgres types for their columns, so we
			// convert them here.
			if getFieldSourceIsSystemTable(n.Children()[0], expr) {
				return pgexprs.NewGMSCast(expr), transform.NewTree, nil
			}
		case *plan.JoinNode:
			// Dolt system tables and table functions do not have doltgres types for their columns.
			// When joining them against a Doltgres-typed relation (e.g. a regular table or a sanitized CTE
			// such as dolt_blame_*), HashLookup requires both join keys to be ExtendedTypes. Wrapping the
			// join key in GMSCast hides the bare GetField from GMS's join planner (getEquivs/isInjectiveLookup),
			// losing LookupJoins on indexed columns such as dolt_log.commit_hash. For GMS types whose
			// runtime Go value already matches Doltgres, retype the GetField in place to keep it bare;
			// otherwise wrap in GMSCast to convert values at eval time.
			for _, child := range n.Children() {
				if getFieldSourceIsSystemTable(child, expr) {
					if dt := directJoinDoltgresType(expr.Type(ctx)); dt != nil {
						return expr.WithType(dt), transform.NewTree, nil
					}
					return pgexprs.NewGMSCast(expr), transform.NewTree, nil
				}
			}
		}
		return expr, transform.SameTree, nil
	case *expression.BindVar:
		// Parameters take the type of their destination column, which is a GMS type for Dolt system tables. Bound values
		// arrive as Doltgres values, since their OIDs come from the same type conversion, so only the type is replaced.
		if expr.Typ == nil {
			return expr, transform.SameTree, nil
		}

		if _, ok := expr.Typ.(*pgtypes.DoltgresType); ok {
			return expr, transform.SameTree, nil
		}

		if _, ok := expr.Typ.(sql.DeferredType); ok {
			return expr, transform.SameTree, nil
		}

		newBindVar := *expr
		newBindVar.Typ = pgtypes.FromGmsType(expr.Typ)
		return &newBindVar, transform.NewTree, nil
	case *expression.Literal:
		// We want to leave limit literals alone, as they are expected to be GMS types when they appear in certain
		// parts of the query (subqueries in particular)
		// TODO: fix the limit and offset validation analysis to handle doltgres types
		if _, isLimit := n.(*plan.Limit); isLimit {
			break
		}
		if _, isOffset := n.(*plan.Offset); isOffset {
			break
		}
		return typeSanitizerLiterals(ctx, expr)
	case *expression.Not, *expression.And, *expression.Or, *expression.Like:
		return pgexprs.NewGMSCast(expr), transform.NewTree, nil
	case sql.FunctionExpression:
		// Compiled functions are Doltgres functions. We're only concerned with GMS functions.
		if _, ok := expr.(framework.Function); !ok {
			// Aggregation/window-only expressions (Sum, Avg, Count, BitAnd, Rank, ...) can't be
			// Eval()'d directly - only via NewBuffer/NewWindowFunction - so wrapping one in
			// GMSCast (which evaluates its child directly) breaks it.
			// sql.WindowAdaptableExpression is the common parent interface for both sql.Aggregation
			// and sql.WindowAggregation, so checking it covers every current and future case in one
			// shot. Only the *outer* reference to an aggregate's result (a GetField, handled
			// elsewhere in this function) still needs its declared type corrected.
			if _, ok := expr.(sql.WindowAdaptableExpression); ok {
				return expr, transform.SameTree, nil
			}
			switch expr.FunctionName() {
			case "coalesce":
				// Replace GMS Coalesce with a Doltgres-native implementation that uses
				// Postgres type-resolution rules (FindCommonType) to infer the result type.
				// GMS's Coalesce.Type() falls back to LongText when its arguments are
				// DoltgresTypes because they don't satisfy GMS's IsNumber/IsText checks.
				if _, isPgCoalesce := expr.(*pgexprs.PgCoalesce); !isPgCoalesce {
					children := expr.Children()
					allDoltgresTypes := true
					for _, child := range children {
						if _, ok := child.Type(ctx).(*pgtypes.DoltgresType); !ok {
							// An untyped bind variable (e.g. `coalesce($1, x)`) doesn't have a concrete type yet, but
							// PgCoalesce.WithChildren resolves it from the other, already-typed arguments' common
							// type, so it doesn't block the conversion the way any other unresolved type would.
							if pgexprs.UnwrapBindVar(child) != nil {
								continue
							}
							allDoltgresTypes = false
							break
						}
					}
					if allDoltgresTypes {
						pgCoalesce, err := pgexprs.NewPgCoalesce(ctx, children...)
						if err != nil {
							return nil, transform.NewTree, err
						}
						return pgCoalesce, transform.NewTree, nil
					}
				}
				// Fall through to GMSCast if children aren't DoltgresTypes yet.
				if _, ok := expr.Type(ctx).(*pgtypes.DoltgresType); !ok {
					return pgexprs.NewGMSCast(expr), transform.NewTree, nil
				}
			default:
				// Some GMS functions wrap Doltgres parameters, so we'll only handle those that return GMS types
				if _, ok := expr.Type(ctx).(*pgtypes.DoltgresType); !ok {
					return pgexprs.NewGMSCast(expr), transform.NewTree, nil
				}
			}
		}
	case *sql.ColumnDefaultValue:
		// Due to how interfaces work, we sometimes pass (*ColumnDefaultValue)(nil), so we have to check for it
		if expr != nil && expr.Expr != nil {
			defaultExpr := expr.Expr
			if _, ok := defaultExpr.Type(ctx).(*pgtypes.DoltgresType); !ok {
				defaultExpr = pgexprs.NewGMSCast(defaultExpr)
			}
			defaultExprType := defaultExpr.Type(ctx).(*pgtypes.DoltgresType)
			outType, ok := expr.OutType.(*pgtypes.DoltgresType)
			if !ok {
				return nil, transform.NewTree, errors.Errorf("default values must have a non-GMS OutType: `%s`", expr.OutType.String())
			}
			if !outType.Equals(defaultExprType) {
				defaultExpr = pgexprs.NewAssignmentCast(defaultExpr, defaultExprType, outType)
			}
			newDefault, err := sql.NewColumnDefaultValue(defaultExpr, outType, expr.Literal, expr.Parenthesized, expr.ReturnNil)
			return newDefault, transform.NewTree, err
		}
	}
	return expr, transform.SameTree, nil
}

// sanitizedFieldType returns the unambiguous *pgtypes.DoltgresType for |gf| from |n|'s children (or from outer |scope|
// when |gf| is a correlated outer reference), or nil if the column still has a GMS type or is ambiguous.
func sanitizedFieldType(ctx *sql.Context, n sql.Node, scope *plan.Scope, gf *expression.GetField) *pgtypes.DoltgresType {
	if scope.Correlated().Contains(gf.Id()) {
		return sanitizedScopeFieldType(ctx, scope, gf)
	}

	children := n.Children()
	childSchemas := make([]sql.Schema, 0, len(children))
	for _, child := range children {
		childSchemas = append(childSchemas, child.Schema(ctx))
	}
	return matchSanitizedSchema(gf, childSchemas...)
}

// sanitizedScopeFieldType resolves the sanitized *pgtypes.DoltgresType for a correlated outer-scope GetField |gf|.
// It prefers exact ColumnId resolution via TableIdNodes in |scope| and falls back to schema matching on |scope|
// for outer computed expressions (such as outer Project or GroupBy outputs).
func sanitizedScopeFieldType(ctx *sql.Context, scope *plan.Scope, gf *expression.GetField) *pgtypes.DoltgresType {
	if scope == nil {
		return nil
	}
	for _, scopeNode := range scope.InnerToOuter() {
		for _, child := range scopeNode.Children() {
			if dt, found := sanitizedTypeByColId(ctx, child, gf.Id()); found {
				return dt
			}
		}
	}
	if scope.InJoin() {
		for _, sibling := range scope.JoinSiblings() {
			if dt, found := sanitizedTypeByColId(ctx, sibling, gf.Id()); found {
				return dt
			}
		}
	}
	return matchSanitizedSchema(gf, scope.Schema(ctx))
}

// sanitizedTypeByColId searches TableIdNodes reachable from |node| without crossing a projecting node for |colId|.
// It returns (dt, true) when the owning TableIdNode is found (with dt nil if that column still has a GMS type), or
// (nil, false) otherwise.
func sanitizedTypeByColId(ctx *sql.Context, node sql.Node, colId sql.ColumnId) (*pgtypes.DoltgresType, bool) {
	if node == nil || colId == 0 {
		return nil, false
	}
	if tid, ok := node.(plan.TableIdNode); ok {
		if tid.Columns().Contains(colId) {
			if !tid.Resolved() {
				return nil, true
			}
			sch := tid.Schema(ctx)
			if tid.Columns().Len() != len(sch) {
				return nil, false
			}
			offset, ok := tid.Columns().Ordinal(colId)
			if !ok || offset < 0 || offset >= len(sch) {
				return nil, false
			}
			dt, _ := sch[offset].Type.(*pgtypes.DoltgresType)
			return dt, true
		}
		if sql.IsOpaque(node) {
			return nil, false
		}
	}
	switch node.(type) {
	case *plan.Project, *plan.GroupBy, *plan.Window:
		return nil, false
	}
	for _, child := range node.Children() {
		if dt, found := sanitizedTypeByColId(ctx, child, colId); found {
			return dt, true
		}
	}
	return nil, false
}

// matchSanitizedSchema finds the unambiguous *pgtypes.DoltgresType matching |gf| across |schemas|.
func matchSanitizedSchema(gf *expression.GetField, schemas ...sql.Schema) *pgtypes.DoltgresType {
	var dt *pgtypes.DoltgresType
	for _, sch := range schemas {
		for _, col := range sch {
			if !strings.EqualFold(col.Name, gf.Name()) {
				continue
			}
			if gf.Table() != "" && !strings.EqualFold(col.Source, gf.Table()) {
				continue
			}
			colType, ok := col.Type.(*pgtypes.DoltgresType)
			if !ok {
				return nil
			}
			if dt != nil && !dt.Equals(colType) {
				return nil
			}
			dt = colType
		}
	}
	return dt
}

// directJoinDoltgresType returns the corresponding *pgtypes.DoltgresType when |typ|'s GMS runtime Go value
// already matches the representation expected by Doltgres (so a JoinNode GetField can be retyped in place
// without needing a GMSCast wrapper), or nil when runtime value conversion via GMSCast is required.
func directJoinDoltgresType(typ sql.Type) *pgtypes.DoltgresType {
	switch typ.Type() {
	case query.Type_CHAR, query.Type_VARCHAR, query.Type_TEXT,
		query.Type_INT32, query.Type_INT64,
		query.Type_FLOAT32, query.Type_FLOAT64,
		query.Type_DATE, query.Type_DATETIME, query.Type_TIMESTAMP:
		return pgtypes.FromGmsType(typ)
	default:
		return nil
	}
}

// getFieldSourceIsSystemTable reports whether the given GetField refers to a column supplied by a Dolt
// system table or system table function somewhere beneath |node|.
func getFieldSourceIsSystemTable(node sql.Node, gf *expression.GetField) bool {
	// An empty table name cannot disambiguate between sources, so we treat it as matching any relation.
	nameMatches := func(name string) bool {
		return gf.Table() == "" || strings.EqualFold(name, gf.Table())
	}
	switch node := node.(type) {
	case *plan.TableAlias:
		// An alias hides the underlying relation's name, so only the alias name can match the field's table
		if !nameMatches(node.Name()) {
			return false
		}
		switch child := node.Child.(type) {
		case *plan.ResolvedTable:
			return resolvedTableIsSystemTable(child)
		case sql.TableFunction:
			return doltdb.IsSystemTable(doltdb.TableName{Name: child.Name()})
		}
		return false
	case *plan.ResolvedTable:
		return nameMatches(node.Name()) && resolvedTableIsSystemTable(node)
	case *plan.SubqueryAlias:
		// Subquery aliases are opaque: their output columns come from the subquery's own projection,
		// which is sanitized independently.
		return false
	case sql.TableFunction:
		return nameMatches(node.Name()) && doltdb.IsSystemTable(doltdb.TableName{Name: node.Name()})
	default:
		for _, child := range node.Children() {
			if getFieldSourceIsSystemTable(child, gf) {
				return true
			}
		}
		return false
	}
}

// resolvedTableIsSystemTable returns whether the given resolved table is a Dolt system table.
func resolvedTableIsSystemTable(rt *plan.ResolvedTable) bool {
	schemaName := ""
	if dbSchema, ok := rt.Database().(sql.DatabaseSchema); ok {
		schemaName = dbSchema.SchemaName()
	}
	return doltdb.IsSystemTable(doltdb.TableName{Name: rt.Name(), Schema: schemaName})
}

// TypeSanitizeExistsSubquery casts any *plan.ExistsSubquery node still present in the tree into
// Doltgres's boolean type. It must run after the unnestExistsSubqueries rule, so that it only ever
// sees the [NOT] EXISTS subqueries that couldn't be decorrelated into a semi/anti join.
// See TypeSanitizer's doc comment for why this must not run any earlier.
func TypeSanitizeExistsSubquery(ctx *sql.Context, _ *analyzer.Analyzer, node sql.Node, _ *plan.Scope, _ analyzer.RuleSelector, _ *sql.QueryFlags) (sql.Node, transform.TreeIdentity, error) {
	return pgtransform.NodeExprsWithNodeWithOpaque(ctx, node, func(ctx *sql.Context, n sql.Node, expr sql.Expression) (sql.Expression, transform.TreeIdentity, error) {
		if esq, ok := expr.(*plan.ExistsSubquery); ok {
			return pgexprs.NewExplicitCast(pgexprs.NewGMSCast(esq), pgtypes.Bool), transform.NewTree, nil
		}
		return expr, transform.SameTree, nil
	})
}

// typeSanitizerLiterals handles literal expressions for TypeSanitizer.
func typeSanitizerLiterals(ctx *sql.Context, gmsLiteral *expression.Literal) (sql.Expression, transform.TreeIdentity, error) {
	// GMS may resolve Doltgres literals and then stick them in GMS literals, so we have to account for that here
	if doltgresType, ok := gmsLiteral.Type(ctx).(*pgtypes.DoltgresType); ok {
		return pgexprs.NewUnsafeLiteral(gmsLiteral.Value(), doltgresType), transform.NewTree, nil
	}
	// GMS has no distinct boolean type: types.Boolean is an INT8, so only the value tells the two apart.
	if boolVal, ok := gmsLiteral.Value().(bool); ok {
		return pgexprs.NewRawLiteralBool(boolVal), transform.NewTree, nil
	}
	switch gmsLiteral.Type(ctx).Type() {
	case query.Type_INT8, query.Type_INT16, query.Type_YEAR, query.Type_INT24, query.Type_INT32:
		newVal, _, err := types.Int32.Convert(ctx, gmsLiteral.Value())
		if err != nil {
			return nil, transform.NewTree, err
		}
		if newVal == nil {
			return pgexprs.NewNullLiteral(), transform.NewTree, nil
		}
		return pgexprs.NewRawLiteralInt32(newVal.(int32)), transform.NewTree, nil
	case query.Type_INT64, query.Type_ENUM:
		newVal, _, err := types.Int64.Convert(ctx, gmsLiteral.Value())
		if err != nil {
			return nil, transform.NewTree, err
		}
		if newVal == nil {
			return pgexprs.NewNullLiteral(), transform.NewTree, nil
		}
		return pgexprs.NewRawLiteralInt64(newVal.(int64)), transform.NewTree, nil
	case query.Type_UINT8, query.Type_UINT16, query.Type_UINT24, query.Type_UINT32:
		newVal, _, err := types.Uint32.Convert(ctx, gmsLiteral.Value())
		if err != nil {
			return nil, transform.NewTree, err
		}
		if newVal == nil {
			return pgexprs.NewNullLiteral(), transform.NewTree, nil
		}
		return pgexprs.NewRawLiteralInt64(int64(newVal.(uint32))), transform.NewTree, nil
	case query.Type_UINT64, query.Type_SET:
		newVal, _, err := types.Uint64.Convert(ctx, gmsLiteral.Value())
		if err != nil {
			return nil, transform.NewTree, err
		}
		if newVal == nil {
			return pgexprs.NewNullLiteral(), transform.NewTree, nil
		}
		newLiteral, err := pgexprs.NewNumericLiteral(strconv.FormatUint(newVal.(uint64), 10))
		return newLiteral, transform.NewTree, err
	case query.Type_FLOAT32:
		newVal, _, err := types.Float32.Convert(ctx, gmsLiteral.Value())
		if err != nil {
			return nil, transform.NewTree, err
		}
		if newVal == nil {
			return pgexprs.NewNullLiteral(), transform.NewTree, nil
		}
		return pgexprs.NewRawLiteralFloat32(newVal.(float32)), transform.NewTree, nil
	case query.Type_FLOAT64:
		newVal, _, err := types.Float64.Convert(ctx, gmsLiteral.Value())
		if err != nil {
			return nil, transform.NewTree, err
		}
		if newVal == nil {
			return pgexprs.NewNullLiteral(), transform.NewTree, nil
		}
		return pgexprs.NewRawLiteralFloat64(newVal.(float64)), transform.NewTree, nil
	case query.Type_DECIMAL:
		dec, ok := gmsLiteral.Value().(*apd.Decimal)
		if !ok {
			return nil, transform.NewTree, errors.Errorf("SANITIZER: expected decimal type: %T", gmsLiteral.Value())
		}
		return pgexprs.NewRawLiteralNumeric(dec), transform.NewTree, nil
	case query.Type_DATE, query.Type_DATETIME, query.Type_TIMESTAMP:
		newVal, _, err := types.Datetime.Convert(ctx, gmsLiteral.Value())
		if err != nil {
			return nil, transform.NewTree, err
		}
		if newVal == nil {
			return pgexprs.NewNullLiteral(), transform.NewTree, nil
		}
		return pgexprs.NewRawLiteralTimestamp(newVal.(time.Time)), transform.NewTree, nil
	case query.Type_CHAR, query.Type_VARCHAR, query.Type_TEXT:
		str, ok := gmsLiteral.Value().(string)
		if !ok {
			return nil, transform.NewTree, errors.Errorf("SANITIZER: expected string type: %T", gmsLiteral.Value())
		}
		return pgexprs.NewUnknownLiteral(str), transform.NewTree, nil
	case query.Type_BINARY, query.Type_VARBINARY, query.Type_BLOB:
		newVal := gmsLiteral.Value()
		if newVal == nil {
			return pgexprs.NewNullLiteral(), transform.NewTree, nil
		} else if str, ok := newVal.(string); ok {
			return pgexprs.NewUnknownLiteral(str), transform.NewTree, nil
		} else if b, ok := newVal.([]byte); ok {
			return pgexprs.NewUnknownLiteral(string(b)), transform.NewTree, nil
		}
		return nil, transform.NewTree, errors.Errorf("SANITIZER: invalid binary type: %T", gmsLiteral.Value())
	case query.Type_JSON:
		newVal := gmsLiteral.Value()
		if newVal == nil {
			return pgexprs.NewNullLiteral(), transform.NewTree, nil
		}
		str, ok := newVal.(string)
		if !ok {
			return nil, transform.NewTree, errors.Errorf("SANITIZER: expected string type: %T", gmsLiteral.Value())
		}
		return pgexprs.NewUnknownLiteral(str), transform.NewTree, nil
	case query.Type_NULL_TYPE:
		return pgexprs.NewNullLiteral(), transform.NewTree, nil
	default:
		return nil, transform.NewTree, errors.Errorf("SANITIZER: encountered a GMS type that cannot be handled: %s", gmsLiteral.Type(ctx).String())
	}
}
