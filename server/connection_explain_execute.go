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

package server

import (
	"context"
	"fmt"
	"io"

	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/planbuilder"
	"github.com/dolthub/vitess/go/vt/sqlparser"

	"github.com/dolthub/doltgresql/core"
	"github.com/dolthub/doltgresql/core/id"
	"github.com/dolthub/doltgresql/core/typecollection"
	"github.com/dolthub/doltgresql/postgres/parser/pgcode"
	"github.com/dolthub/doltgresql/postgres/parser/pgerror"
	"github.com/dolthub/doltgresql/postgres/parser/sem/tree"
	pgexprs "github.com/dolthub/doltgresql/server/expression"
	"github.com/dolthub/doltgresql/server/node"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// asExecute returns the EXECUTE statement that the query holds, if it holds one.
func asExecute(query ConvertedQuery) (*node.Execute, bool) {
	injected, ok := query.AST.(sqlparser.InjectedStatement)
	if !ok {
		return nil, false
	}

	exec, ok := injected.Statement.(*node.Execute)
	return exec, ok
}

// asExplain returns the EXPLAIN statement that the query holds, if it holds one.
func asExplain(query ConvertedQuery) (*node.Explain, bool) {
	injected, ok := query.AST.(sqlparser.InjectedStatement)
	if !ok {
		return nil, false
	}

	explain, ok := injected.Statement.(*node.Explain)
	return explain, ok
}

// executePreparedStatement implements SQL EXECUTE for a prepared statement owned by this connection.
func (h *ConnectionHandler) executePreparedStatement(exec *node.Execute, simpleQuery *simpleQueryExecution, formatCodes []int16) error {
	preparedData, ok := h.state.extendedQueryObjects.preparedStatements[exec.Name]
	if !ok {
		return pgerror.Newf(pgcode.InvalidSQLStatementName, "prepared statement %q does not exist", exec.Name)
	}

	if err := h.rejectStatementIfTransactionFailed(preparedData.Query); err != nil {
		return err
	}

	sqlCtx, err := h.doltgresHandler.NewContext(context.Background(), h.mysqlConn, preparedData.Query.String)
	if err != nil {
		return err
	}

	bvs, err := h.bindExecuteParams(sqlCtx, exec.Name, preparedData, exec.Params)
	if err != nil {
		return err
	}

	portal, err := h.bindPreparedStatement(sqlCtx, preparedData, bvs, formatCodes)
	if err != nil {
		return castSQLError(err)
	}

	return h.executePortal(portal, simpleQuery)
}

// explainStatement implements connection-handled EXPLAIN statements, including EXPLAIN EXECUTE
// and EXPLAIN with PostgreSQL output formats such as FORMAT JSON.
func (h *ConnectionHandler) explainStatement(explain *node.Explain, query ConvertedQuery, formatCodes []int16, isExecute bool) error {
	sqlCtx, err := h.doltgresHandler.NewContext(context.Background(), h.mysqlConn, query.String)
	if err != nil {
		return err
	}

	var targetPlan sql.Node
	var targetQueryStr string
	var isUtility bool

	if explain.Execute != nil {
		preparedData, ok := h.state.extendedQueryObjects.preparedStatements[explain.Execute.Name]
		if !ok {
			return pgerror.Newf(pgcode.InvalidSQLStatementName, "prepared statement %q does not exist", explain.Execute.Name)
		}

		targetQueryStr = preparedData.Query.String
		if preparedData.Query.AST == nil {
			isUtility = true
		} else {
			bvs, err := h.bindExecuteParams(sqlCtx, explain.Execute.Name, preparedData, explain.Execute.Params)
			if err != nil {
				return err
			}

			if isExplainUtilityTag(preparedData.Query.StatementTag) {
				isUtility = true
			} else {
				stmtToPlan := preparedData.Query.AST
				if declare, ok := asDeclareCursor(preparedData.Query); ok {
					stmtToPlan = declare.Select
				}

				boundPlan, err := h.doltgresHandler.e.BoundQueryPlan(sqlCtx, preparedData.Query.String, stmtToPlan, bvs)
				if err != nil {
					return castSQLError(err)
				}

				targetPlan = boundPlan
			}
		}
	} else if explain.Statement != nil {
		targetQueryStr = query.String
		boundPlan, err := h.doltgresHandler.e.BoundQueryPlan(sqlCtx, query.String, explain.Statement, explain.Bindings)
		if err != nil {
			return castSQLError(err)
		}

		targetPlan = boundPlan
	} else {
		isUtility = true
	}

	if explain.Options.Flags[tree.ExplainFlagAnalyze] && targetPlan != nil && !isUtility {
		_, iter, _, err := h.doltgresHandler.e.PrepQueryPlanForExecution(sqlCtx, targetQueryStr, targetPlan, nil)
		if err != nil {
			return castSQLError(err)
		}

		for {
			_, err = iter.Next(sqlCtx)
			if err == io.EOF {
				break
			}

			if err != nil {
				_ = iter.Close(sqlCtx)
				return castSQLError(err)
			}
		}

		if err = iter.Close(sqlCtx); err != nil {
			return castSQLError(err)
		}
	}

	schema := explain.Schema(sqlCtx)
	rows, err := explain.FormatRows(sqlCtx, targetPlan, isUtility)
	if err != nil {
		return err
	}

	rowsAffected := int32(0)
	callback := h.spoolRowsCallback(query, &rowsAffected, isExecute)
	exec := func(_ *sql.Context, _ string, _ sqlparser.Statement, _ sql.Node) (sql.Schema, sql.RowIter, *sql.QueryFlags, error) {
		return schema, sql.RowsToRowIter(rows...), nil, nil
	}
	if err := h.doltgresHandler.doQuery(context.Background(), h.mysqlConn, query.String, nil, nil, exec, callback, formatCodes); err != nil {
		return err
	}

	return h.send(makeCommandComplete(query.StatementTag, rowsAffected))
}

// isExplainUtilityTag reports whether a statement tag corresponds to a utility statement that has
// no query plan structure in PostgreSQL EXPLAIN output.
func isExplainUtilityTag(tag string) bool {
	switch tag {
	case "SELECT", "INSERT", "UPDATE", "DELETE", "MERGE", "VALUES", "CREATE TABLE AS", "REFRESH MATERIALIZED VIEW", "DECLARE CURSOR":
		return false
	default:
		return true
	}
}

// bindExecuteParams evaluates the parameter expressions of an EXECUTE statement and produces the
// bind-variable map expected by BoundQueryPlan.
func (h *ConnectionHandler) bindExecuteParams(
	sqlCtx *sql.Context,
	stmtName string,
	preparedData preparedStatementData,
	params []sqlparser.Expr,
) (map[string]sqlparser.Expr, error) {
	expectedCount := len(preparedData.BindVarTypes)
	if preparedData.Query.NumPlaceholders > expectedCount {
		expectedCount = preparedData.Query.NumPlaceholders
	}

	if expectedCount == 0 {
		return nil, nil
	}

	if len(params) != expectedCount {
		return nil, pgerror.Newf(pgcode.Syntax, "wrong number of parameters for prepared statement %q", stmtName)
	}

	var typeColl *typecollection.TypeCollection
	var err error
	if len(preparedData.BindVarTypes) > 0 {
		typeColl, err = core.GetTypesCollectionFromContext(sqlCtx, "")
		if err != nil {
			return nil, err
		}
	}

	bindings := make(map[string]sqlparser.Expr, len(params))
	for i, paramExpr := range params {
		key := fmt.Sprintf("v%d", i+1)

		var targetType *pgtypes.DoltgresType
		if typeColl != nil && i < len(preparedData.BindVarTypes) && preparedData.BindVarTypes[i] != 0 {
			targetType, err = typeColl.GetType(sqlCtx, id.Type(id.Cache().ToInternal(preparedData.BindVarTypes[i])))
			if err != nil {
				return nil, err
			}
		}

		if _, isNull := paramExpr.(*sqlparser.NullVal); isNull {
			if targetType != nil && targetType.ID != pgtypes.Unknown.ID {
				bindings[key] = sqlparser.InjectedExpr{Expression: pgexprs.NewUnsafeLiteral(nil, targetType)}
			} else {
				bindings[key] = paramExpr
			}

			continue
		}

		val, exprType, err := h.evalExecuteParam(sqlCtx, paramExpr)
		if err != nil {
			return nil, err
		}

		if val == nil {
			if targetType != nil && targetType.ID != pgtypes.Unknown.ID {
				bindings[key] = sqlparser.InjectedExpr{Expression: pgexprs.NewUnsafeLiteral(nil, targetType)}
			} else if dgType, ok := exprType.(*pgtypes.DoltgresType); ok && dgType.ID != pgtypes.Unknown.ID {
				bindings[key] = sqlparser.InjectedExpr{Expression: pgexprs.NewUnsafeLiteral(nil, dgType)}
			} else {
				bindings[key] = &sqlparser.NullVal{}
			}

			continue
		}

		dgExprType, ok := exprType.(*pgtypes.DoltgresType)
		if !ok {
			dgExprType, err = pgtypes.FromGmsTypeToDoltgresType(exprType)
			if err != nil {
				return nil, err
			}
		}

		if targetType == nil || targetType.ID == pgtypes.Unknown.ID || dgExprType.Equals(targetType) {
			bindings[key] = sqlparser.InjectedExpr{Expression: pgexprs.NewUnsafeLiteral(val, dgExprType)}
			continue
		}

		if dgExprType.ID == pgtypes.Unknown.ID {
			strVal, ok := val.(string)
			if !ok {
				return nil, pgerror.Newf(pgcode.DatatypeMismatch, "parameter $%d is of type %s but expression is of type %s", i+1, targetType.String(), dgExprType.String())
			}

			converted, err := targetType.IoInput(sqlCtx, strVal)
			if err != nil {
				return nil, err
			}

			bindings[key] = sqlparser.InjectedExpr{Expression: pgexprs.NewUnsafeLiteral(converted, targetType)}
			continue
		}

		castsColl, err := core.GetCastsCollectionFromContext(sqlCtx, "")
		if err != nil {
			return nil, err
		}

		cast, err := castsColl.GetAssignmentCast(sqlCtx, dgExprType, targetType)
		if err != nil {
			return nil, err
		}

		if !cast.ID.IsValid() {
			return nil, pgerror.Newf(pgcode.DatatypeMismatch, "parameter $%d is of type %s but expression is of type %s", i+1, targetType.String(), dgExprType.String())
		}

		converted, err := cast.Eval(sqlCtx, val, dgExprType, targetType)
		if err != nil {
			return nil, err
		}

		bindings[key] = sqlparser.InjectedExpr{Expression: pgexprs.NewUnsafeLiteral(converted, targetType)}
	}

	return bindings, nil
}

// evalExecuteParam evaluates a single scalar expression supplied as an EXECUTE argument.
func (h *ConnectionHandler) evalExecuteParam(sqlCtx *sql.Context, expr sqlparser.Expr) (any, sql.Type, error) {
	selectStmt := &sqlparser.Select{
		SelectExprs: sqlparser.SelectExprs{
			&sqlparser.AliasedExpr{Expr: expr},
		},
	}

	builder := planbuilder.New(sqlCtx, h.doltgresHandler.e.Analyzer.Catalog, nil)
	builder.SetSubqueryEvaluator(h.doltgresHandler.e.Analyzer.EvalSubquery)
	boundNode, flags, err := builder.BindOnly(selectStmt, "", nil)
	if err != nil {
		return nil, nil, castSQLError(err)
	}

	analyzedNode, err := h.doltgresHandler.e.Analyzer.Analyze(sqlCtx, boundNode, nil, flags)
	if err != nil {
		return nil, nil, castSQLError(err)
	}

	schema, iter, _, err := h.doltgresHandler.e.PrepQueryPlanForExecution(sqlCtx, "", analyzedNode, flags)
	if err != nil {
		return nil, nil, castSQLError(err)
	}

	rows, err := sql.RowIterToRows(sqlCtx, iter)
	if err != nil {
		return nil, nil, castSQLError(err)
	}

	if len(rows) != 1 || len(rows[0]) != 1 || len(schema) != 1 {
		return nil, nil, pgerror.New(pgcode.CardinalityViolation, "EXECUTE parameter expression must return a single scalar value")
	}

	return rows[0][0], schema[0].Type, nil
}
