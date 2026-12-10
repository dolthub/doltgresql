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
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"

	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/plan"
	"github.com/dolthub/go-mysql-server/sql/planbuilder"
	"github.com/dolthub/vitess/go/vt/sqlparser"
	"github.com/jackc/pgx/v5/pgproto3"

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

// executePreparedStatement implements SQL EXECUTE for a prepared statement owned by this connection.
func (h *ConnectionHandler) executePreparedStatement(exec *node.Execute, formatCodes []int16, isExecute bool) error {
	preparedData, ok := h.state.extendedQueryObjects.preparedStatements[exec.Name]
	if !ok {
		return pgerror.Newf(pgcode.InvalidSQLStatementName, "prepared statement %q does not exist", exec.Name)
	}

	if preparedData.Query.AST == nil {
		return h.send(&pgproto3.EmptyQueryResponse{})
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

	if declare, ok := asDeclareCursor(preparedData.Query); ok {
		boundDeclare := *declare
		boundDeclare.Bindings = bvs
		return h.declareCursor(&boundDeclare, preparedData.Query, nil)
	}

	boundPlan, err := h.doltgresHandler.e.BoundQueryPlan(sqlCtx, preparedData.Query.String, preparedData.Query.AST, bvs)
	if err != nil {
		return castSQLError(err)
	}

	rowsAffected := int32(0)
	callback := h.spoolRowsCallback(preparedData.Query, &rowsAffected, isExecute)
	err = h.doltgresHandler.ComExecuteBound(context.Background(), h.mysqlConn, preparedData.Query.String, boundPlan, formatCodes, callback)
	if err != nil {
		return err
	}

	return h.send(makeCommandComplete(preparedData.Query.StatementTag, rowsAffected))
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
		boundPlan, err := h.doltgresHandler.e.BoundQueryPlan(sqlCtx, query.String, explain.Statement, nil)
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
	var rows []sql.Row

	if explain.Options.OutputFormat == tree.ExplainFormatJSON {
		var jsonStr string
		if isUtility || targetPlan == nil {
			jsonStr = "[\n  \"Utility Statement\"\n]"
		} else {
			jsonStr, err = formatPlanAsJSON(sqlCtx, targetPlan, explain.Options.Flags[tree.ExplainFlagVerbose])
			if err != nil {
				return err
			}
		}

		rows = []sql.Row{{jsonStr}}
	} else {
		if isUtility || targetPlan == nil {
			rows = []sql.Row{{"Utility statements have no plan structure"}}
		} else {
			describeOpts := sql.DescribeOptions{
				Analyze: explain.Options.Flags[tree.ExplainFlagAnalyze],
				Plan:    true,
			}
			formatString := strings.ReplaceAll(sql.Describe(sqlCtx, targetPlan, describeOpts), "\r", "")
			for _, line := range strings.Split(formatString, "\n") {
				if strings.TrimSpace(line) != "" {
					rows = append(rows, sql.NewRow(line))
				}
			}
		}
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

// explainJSONEnvelope matches PostgreSQL's top-level EXPLAIN (FORMAT JSON) object structure.
type explainJSONEnvelope struct {
	Plan *explainJSONPlan `json:"Plan"`
}

// explainJSONPlan matches PostgreSQL's EXPLAIN (FORMAT JSON) plan node structure.
type explainJSONPlan struct {
	NodeType           string             `json:"Node Type"`
	JoinType           string             `json:"Join Type,omitempty"`
	ParentRelationship string             `json:"Parent Relationship,omitempty"`
	RelationName       string             `json:"Relation Name,omitempty"`
	Alias              string             `json:"Alias,omitempty"`
	Output             []string           `json:"Output,omitempty"`
	Plans              []*explainJSONPlan `json:"Plans,omitempty"`
}

// formatPlanAsJSON serializes a GMS query plan tree into PostgreSQL-compatible EXPLAIN (FORMAT JSON) output.
func formatPlanAsJSON(ctx *sql.Context, root sql.Node, verbose bool) (string, error) {
	planNode := buildExplainJSONPlan(ctx, root, "", verbose)
	payload := []explainJSONEnvelope{{Plan: planNode}}
	encoded, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return "", err
	}

	return string(encoded), nil
}

// buildExplainJSONPlan recursively translates a GMS sql.Node into a PostgreSQL-style EXPLAIN JSON node.
func buildExplainJSONPlan(ctx *sql.Context, n sql.Node, parentRel string, verbose bool) *explainJSONPlan {
	if n == nil {
		return &explainJSONPlan{
			NodeType:           "Result",
			ParentRelationship: parentRel,
		}
	}

	// Unwrap internal Doltgres wrapper nodes.
	if crf, ok := n.(*node.ContextRootFinalizer); ok {
		return buildExplainJSONPlan(ctx, crf.Child(), parentRel, verbose)
	}

	// Unwrap pure Project nodes onto their child (matching Postgres where every plan node carries its own Output).
	if proj, ok := n.(*plan.Project); ok {
		child := proj.Child
		if child == nil || isEmptyOrDualTable(child) {
			res := &explainJSONPlan{
				NodeType:           "Result",
				ParentRelationship: parentRel,
			}
			if verbose {
				res.Output = explainSchemaOutputs(ctx, proj.Schema(ctx))
			}

			return res
		}

		res := buildExplainJSONPlan(ctx, child, parentRel, verbose)
		if verbose {
			res.Output = explainSchemaOutputs(ctx, proj.Schema(ctx))
		}

		return res
	}

	res := &explainJSONPlan{
		NodeType:           explainNodeTypeName(n),
		ParentRelationship: parentRel,
	}
	if verbose {
		res.Output = explainSchemaOutputs(ctx, n.Schema(ctx))
	}

	switch typed := n.(type) {
	case *plan.JoinNode:
		var leftRel, rightRel string
		switch {
		case typed.Op.IsLeftOuter() || typed.Op == plan.JoinTypeLateralLeft || typed.Op == plan.JoinTypeUsingLeft:
			res.JoinType = "Left"
			leftRel = "Outer"
			rightRel = "Inner"
		case typed.Op.IsRightOuter() || typed.Op == plan.JoinTypeLateralRight || typed.Op == plan.JoinTypeUsingRight:
			res.JoinType = "Right"
			leftRel = "Inner"
			rightRel = "Outer"
		case typed.Op.IsFullOuter():
			res.JoinType = "Full"
			leftRel = "Outer"
			rightRel = "Inner"
		case typed.Op.IsSemi():
			res.JoinType = "Semi"
			leftRel = "Outer"
			rightRel = "Inner"
		case typed.Op.IsAnti():
			res.JoinType = "Anti"
			leftRel = "Outer"
			rightRel = "Inner"
		default:
			res.JoinType = "Inner"
			leftRel = "Outer"
			rightRel = "Inner"
		}

		res.Plans = []*explainJSONPlan{
			buildExplainJSONPlan(ctx, typed.Left(), leftRel, verbose),
			buildExplainJSONPlan(ctx, typed.Right(), rightRel, verbose),
		}
		return res
	case *plan.TableAlias:
		res.Alias = typed.Name()
		if child := typed.Child; child != nil {
			if rt, ok := child.(*plan.ResolvedTable); ok {
				res.NodeType = "Seq Scan"
				res.RelationName = rt.Name()
				return res
			}

			if ita, ok := child.(*plan.IndexedTableAccess); ok {
				res.NodeType = "Index Scan"
				res.RelationName = ita.Name()
				return res
			}
		}
	case *plan.ResolvedTable:
		res.NodeType = "Seq Scan"
		res.RelationName = typed.Name()
		res.Alias = typed.Name()
		return res
	case *plan.IndexedTableAccess:
		res.NodeType = "Index Scan"
		res.RelationName = typed.Name()
		res.Alias = typed.Name()
		return res
	}

	children := n.Children()
	if len(children) > 0 {
		res.Plans = make([]*explainJSONPlan, 0, len(children))
		for _, child := range children {
			res.Plans = append(res.Plans, buildExplainJSONPlan(ctx, child, "Outer", verbose))
		}
	}

	return res
}

// isEmptyOrDualTable reports whether a GMS node represents a synthetic 1-row dual or empty table.
func isEmptyOrDualTable(n sql.Node) bool {
	if rt, ok := n.(*plan.ResolvedTable); ok {
		return rt.Name() == "" || rt.Name() == "dual"
	}

	return false
}

// explainNodeTypeName returns a PostgreSQL-friendly node type name for a GMS plan node.
func explainNodeTypeName(n sql.Node) string {
	switch typed := n.(type) {
	case *plan.JoinNode:
		if typed.Op.IsHash() {
			return "Hash Join"
		}

		if typed.Op.IsMerge() {
			return "Merge Join"
		}

		return "Nested Loop"
	case *plan.ResolvedTable:
		if typed.Name() == "" || typed.Name() == "dual" {
			return "Result"
		}

		return "Seq Scan"
	case *plan.IndexedTableAccess:
		return "Index Scan"
	case *plan.Sort, *plan.TopN:
		return "Sort"
	case *plan.Limit, *plan.Offset:
		return "Limit"
	case *plan.GroupBy:
		return "Aggregate"
	case *plan.Distinct, *plan.OrderedDistinct:
		return "Unique"
	case *plan.SetOp:
		return "Append"
	case *plan.InsertInto, *plan.Update, *plan.DeleteFrom:
		return "ModifyTable"
	case *plan.Values:
		return "Values Scan"
	default:
		t := reflect.TypeOf(n)
		if t.Kind() == reflect.Ptr {
			t = t.Elem()
		}

		return t.Name()
	}
}

// explainSchemaOutputs formats a node's schema columns into PostgreSQL EXPLAIN VERBOSE Output names.
func explainSchemaOutputs(ctx *sql.Context, schema sql.Schema) []string {
	if len(schema) == 0 {
		return nil
	}

	outputs := make([]string, len(schema))
	for i, col := range schema {
		if col.Source != "" {
			outputs[i] = col.Source + "." + col.Name
		} else {
			outputs[i] = col.Name
		}
	}

	return outputs
}
