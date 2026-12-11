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

package node

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/cockroachdb/errors"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/expression"
	"github.com/dolthub/go-mysql-server/sql/plan"
	"github.com/dolthub/go-mysql-server/sql/transform"
	vitess "github.com/dolthub/vitess/go/vt/sqlparser"

	"github.com/dolthub/doltgresql/postgres/parser/lex"
	"github.com/dolthub/doltgresql/postgres/parser/sem/tree"
	pgexprs "github.com/dolthub/doltgresql/server/expression"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// Explain represents an EXPLAIN statement handled by the connection handler, such as EXPLAIN EXECUTE
// or EXPLAIN with FORMAT JSON.
type Explain struct {
	Options   tree.ExplainOptions
	Statement vitess.Statement
	Execute   *Execute
	// Bindings holds parameter values supplied via extended-protocol Bind when Statement has placeholders.
	Bindings map[string]vitess.Expr
}

var _ sql.ExecSourceRel = (*Explain)(nil)
var _ sql.DebugStringer = (*Explain)(nil)
var _ vitess.Injectable = (*Explain)(nil)

// Children implements the interface sql.ExecSourceRel.
func (e *Explain) Children() []sql.Node {
	return nil
}

// DebugString implements the interface sql.DebugStringer.
func (e *Explain) DebugString(ctx *sql.Context) string {
	pr := sql.NewTreePrinter()
	_ = pr.WriteNode("EXPLAIN(format=%s, verbose=%t, analyze=%t)",
		e.Options.OutputFormat.String(),
		e.Options.Flags[tree.ExplainFlagVerbose],
		e.Options.Flags[tree.ExplainFlagAnalyze],
	)
	if e.Execute != nil {
		_ = pr.WriteChildren(e.Execute.DebugString(ctx))
	} else if e.Statement != nil {
		_ = pr.WriteChildren(vitess.String(e.Statement))
	}

	return pr.String()
}

// IsReadOnly implements the interface sql.ExecSourceRel.
func (e *Explain) IsReadOnly() bool {
	return !e.Options.Flags[tree.ExplainFlagAnalyze]
}

// Resolved implements the interface sql.ExecSourceRel.
func (e *Explain) Resolved() bool {
	return true
}

// RowIter implements the interface sql.ExecSourceRel.
func (e *Explain) RowIter(ctx *sql.Context, r sql.Row) (sql.RowIter, error) {
	return nil, errors.Errorf("EXPLAIN must be handled by the connection handler")
}

// Schema implements the interface sql.ExecSourceRel.
func (e *Explain) Schema(ctx *sql.Context) sql.Schema {
	if e.Options.OutputFormat == tree.ExplainFormatJSON {
		return sql.Schema{
			{Name: "QUERY PLAN", Type: pgtypes.Json},
		}
	}

	return sql.Schema{
		{Name: "QUERY PLAN", Type: pgtypes.Text},
	}
}

// String implements the interface sql.ExecSourceRel.
func (e *Explain) String() string {
	return "EXPLAIN"
}

// WithChildren implements the interface sql.ExecSourceRel.
func (e *Explain) WithChildren(ctx *sql.Context, children ...sql.Node) (sql.Node, error) {
	return plan.NillaryWithChildren(e, children...)
}

// WithResolvedChildren implements the interface vitess.Injectable.
func (e *Explain) WithResolvedChildren(ctx context.Context, children []any) (any, error) {
	if len(children) != 0 {
		return nil, ErrVitessChildCount.New(0, len(children))
	}

	return e, nil
}

// FormatRows formats an analyzed target plan (or utility statement) into result rows according to
// this Explain node's options.
func (e *Explain) FormatRows(ctx *sql.Context, targetPlan sql.Node, isUtility bool) ([]sql.Row, error) {
	if e.Options.OutputFormat == tree.ExplainFormatJSON {
		if isUtility || targetPlan == nil {
			return []sql.Row{{"[\n  \"Utility Statement\"\n]"}}, nil
		}

		jsonStr, err := formatPlanAsJSON(ctx, targetPlan, e.Options.Flags[tree.ExplainFlagVerbose])
		if err != nil {
			return nil, err
		}

		return []sql.Row{{jsonStr}}, nil
	}

	if isUtility || targetPlan == nil {
		return []sql.Row{{"Utility statements have no plan structure"}}, nil
	}

	describeOpts := sql.DescribeOptions{
		Analyze: e.Options.Flags[tree.ExplainFlagAnalyze],
		Plan:    true,
	}
	formatString := strings.ReplaceAll(sql.Describe(ctx, targetPlan, describeOpts), "\r", "")
	var rows []sql.Row
	for _, line := range strings.Split(formatString, "\n") {
		if strings.TrimSpace(line) != "" {
			rows = append(rows, sql.NewRow(line))
		}
	}

	return rows, nil
}

// explainJSONEnvelope matches PostgreSQL's top-level EXPLAIN (FORMAT JSON) object structure.
type explainJSONEnvelope struct {
	Plan *explainJSONPlan `json:"Plan"`
}

// explainJSONPlan matches PostgreSQL's EXPLAIN (FORMAT JSON) plan node structure.
type explainJSONPlan struct {
	NodeType           string             `json:"Node Type"`
	Operation          string             `json:"Operation,omitempty"`
	JoinType           string             `json:"Join Type,omitempty"`
	ParentRelationship string             `json:"Parent Relationship,omitempty"`
	IndexName          string             `json:"Index Name,omitempty"`
	RelationName       string             `json:"Relation Name,omitempty"`
	Alias              string             `json:"Alias,omitempty"`
	Output             []string           `json:"Output,omitempty"`
	Filter             string             `json:"Filter,omitempty"`
	Plans              []*explainJSONPlan `json:"Plans,omitempty"`
}

// formatPlanAsJSON serializes a GMS query plan tree into PostgreSQL-compatible EXPLAIN (FORMAT JSON) output.
func formatPlanAsJSON(ctx *sql.Context, root sql.Node, verbose bool) (string, error) {
	b := explainJSONBuilder{
		ctx:     ctx,
		verbose: verbose,
	}
	planNode := b.build(root, "")
	payload := []explainJSONEnvelope{{Plan: planNode}}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(payload); err != nil {
		return "", err
	}

	return strings.TrimSuffix(buf.String(), "\n"), nil
}

// explainJSONBuilder translates a GMS sql.Node tree into PostgreSQL-style EXPLAIN JSON nodes.
type explainJSONBuilder struct {
	ctx          *sql.Context
	verbose      bool
	subPlanCount int
}

// build recursively translates a GMS sql.Node into a PostgreSQL-style EXPLAIN JSON node.
func (b *explainJSONBuilder) build(n sql.Node, parentRel string) *explainJSONPlan {
	if n == nil {
		return &explainJSONPlan{
			NodeType:           "Result",
			ParentRelationship: parentRel,
		}
	}

	// Unwrap internal wrapper nodes.
	switch wrapper := n.(type) {
	case *ContextRootFinalizer:
		return b.build(wrapper.Child(), parentRel)
	case *plan.CachedResults:
		return b.build(wrapper.Child, parentRel)
	case *plan.UpdateSource:
		return b.build(wrapper.Child, parentRel)
	}

	// Unwrap pure Project nodes onto their child (matching Postgres where every plan node carries its own Output).
	if proj, ok := n.(*plan.Project); ok {
		child := proj.Child
		var res *explainJSONPlan
		if child == nil || isEmptyOrDualTable(child) {
			res = &explainJSONPlan{
				NodeType:           "Result",
				ParentRelationship: parentRel,
			}
		} else {
			res = b.build(child, parentRel)
		}

		// When GMS stacks Project(Project(child)), the inner Project may have already attached the
		// same scalar subquery SubPlans to res. Only attach SubPlans from the outer Project if
		// none were already attached by an unwrapped child Project.
		subPlanStart := b.subPlanCount
		if _, childIsProject := child.(*plan.Project); childIsProject && hasSubPlan(res) {
			subPlanStart = b.subPlanCount - countSubPlans(res)
		} else {
			b.appendExpressionSubPlans(res, proj.Projections)
		}

		if b.verbose {
			if sa := findFlattenedSubqueryAlias(child, res); sa != nil {
				res.Output = b.remapSubqueryOutputs(proj.Projections, sa.Schema(b.ctx), res.Output, subPlanStart)
			} else {
				res.Output = b.explainProjectionOutputs(proj.Projections, subPlanStart)
			}
		}

		return res
	}

	// Attach Filter and Having predicates onto their child plan node (matching Postgres where Filter is a node property).
	if filter, ok := n.(*plan.Filter); ok && filter.Child != nil {
		res := b.build(filter.Child, parentRel)
		appendExplainFilter(res, filter.Expression)
		b.appendExpressionSubPlans(res, []sql.Expression{filter.Expression})
		return res
	}

	if having, ok := n.(*plan.Having); ok && having.Child != nil {
		res := b.build(having.Child, parentRel)
		appendExplainFilter(res, having.Cond)
		b.appendExpressionSubPlans(res, []sql.Expression{having.Cond})
		return res
	}

	res := &explainJSONPlan{
		NodeType:           explainNodeTypeName(n),
		ParentRelationship: parentRel,
	}
	if b.verbose {
		res.Output = explainSchemaOutputs(b.ctx, n.Schema(b.ctx))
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
			b.build(typed.Left(), leftRel),
			b.build(typed.Right(), rightRel),
		}
		return res
	case *plan.HashLookup:
		res.NodeType = "Hash"
		if typed.Child != nil {
			res.Plans = []*explainJSONPlan{
				b.build(typed.Child, "Outer"),
			}
		}

		return res
	case *plan.SubqueryAlias:
		// Flatten top-level derived table / CTE wrappers that simply wrap a join so the
		// underlying join structure and output expressions remain visible (matching Postgres).
		if parentRel == "" && typed.Child != nil {
			if _, isRec := typed.Child.(*plan.RecursiveCte); !isRec {
				innerPlan := b.build(typed.Child, "")
				if innerPlan.JoinType != "" {
					return innerPlan
				}
			}
		}

		res.NodeType = "Subquery Scan"
		res.Alias = typed.Name()
		if typed.Child != nil {
			res.Plans = []*explainJSONPlan{
				b.build(typed.Child, "Subquery"),
			}
		}

		return res
	case *plan.RecursiveCte:
		res.NodeType = "Recursive Union"
		children := typed.Children()
		if len(children) == 2 {
			res.Plans = []*explainJSONPlan{
				b.build(children[0], "Outer"),
				b.build(children[1], "Inner"),
			}
		}

		return res
	case *plan.RecursiveTable:
		res.NodeType = "WorkTable Scan"
		res.Alias = typed.Name()
		return res
	case *plan.Limit, *plan.Offset:
		// Combine nested Limit/Offset nodes into a single Limit node, matching PostgreSQL.
		children := n.Children()
		if len(children) == 1 && children[0] != nil {
			childPlan := b.build(children[0], "Outer")
			if childPlan.NodeType == "Limit" {
				res.Plans = childPlan.Plans
				if childPlan.Filter != "" {
					if res.Filter == "" {
						res.Filter = childPlan.Filter
					} else {
						res.Filter = res.Filter + " AND " + childPlan.Filter
					}
				}
			} else {
				res.Plans = []*explainJSONPlan{childPlan}
			}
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
				if idx := ita.Index(); idx != nil {
					res.IndexName = idx.ID()
				}

				return res
			}
		}
	case *plan.ResolvedTable:
		if typed.Name() == "" || typed.Name() == "dual" {
			res.NodeType = "Result"
			return res
		}

		res.NodeType = "Seq Scan"
		res.RelationName = typed.Name()
		res.Alias = typed.Name()
		return res
	case *plan.IndexedTableAccess:
		res.NodeType = "Index Scan"
		res.RelationName = typed.Name()
		res.Alias = typed.Name()
		if idx := typed.Index(); idx != nil {
			res.IndexName = idx.ID()
		}

		return res
	case *plan.EmptyTable:
		res.NodeType = "Result"
		return res
	case *plan.InsertInto:
		res.Operation = "Insert"
		if destName := explainTargetTableName(typed.Destination); destName != "" {
			res.RelationName = destName
			res.Alias = destName
		}

		if typed.Source != nil {
			res.Plans = []*explainJSONPlan{
				b.build(typed.Source, "Outer"),
			}
		}

		return res
	case *plan.Update:
		res.Operation = "Update"
		if destName := explainTargetTableName(typed.Child); destName != "" {
			res.RelationName = destName
			res.Alias = destName
		}
	case *plan.DeleteFrom:
		res.Operation = "Delete"
		if destName := explainTargetTableName(typed.Child); destName != "" {
			res.RelationName = destName
			res.Alias = destName
		}
	}

	children := n.Children()
	if len(children) > 0 {
		res.Plans = make([]*explainJSONPlan, 0, len(children))
		for _, child := range children {
			res.Plans = append(res.Plans, b.build(child, "Outer"))
		}
	}

	return res
}

// appendExplainFilter records a filter expression string onto an explainJSONPlan node.
func appendExplainFilter(res *explainJSONPlan, expr sql.Expression) {
	if expr == nil {
		return
	}

	exprStr := expr.String()
	if res.Filter == "" {
		res.Filter = exprStr
	} else {
		res.Filter = res.Filter + " AND " + exprStr
	}
}

// hasSubPlan reports whether res already has any SubPlan child attached.
func hasSubPlan(res *explainJSONPlan) bool {
	return countSubPlans(res) > 0
}

// countSubPlans returns the number of SubPlan children directly attached to res.
func countSubPlans(res *explainJSONPlan) int {
	count := 0
	for _, p := range res.Plans {
		if p.ParentRelationship == "SubPlan" {
			count++
		}
	}

	return count
}

// appendExpressionSubPlans inspects expressions for nested scalar subqueries and appends them to
// res.Plans with ParentRelationship "SubPlan".
func (b *explainJSONBuilder) appendExpressionSubPlans(res *explainJSONPlan, exprs []sql.Expression) {
	for _, expr := range exprs {
		if expr == nil {
			continue
		}

		transform.InspectExpr(b.ctx, expr, func(_ *sql.Context, e sql.Expression) bool {
			if sq, ok := e.(*plan.Subquery); ok && sq.Query != nil {
				b.subPlanCount++
				res.Plans = append(res.Plans, b.build(sq.Query, "SubPlan"))
			}

			return false
		})
	}
}

// findFlattenedSubqueryAlias returns the *plan.SubqueryAlias directly underneath a Project (possibly
// separated by transparent wrappers or Filter) when that SubqueryAlias was flattened into a join plan.
func findFlattenedSubqueryAlias(n sql.Node, built *explainJSONPlan) *plan.SubqueryAlias {
	if built == nil || built.NodeType == "Subquery Scan" || built.JoinType == "" {
		return nil
	}

	for n != nil {
		switch typed := n.(type) {
		case *ContextRootFinalizer:
			n = typed.Child()
		case *plan.CachedResults:
			n = typed.Child
		case *plan.Filter:
			n = typed.Child
		case *plan.SubqueryAlias:
			return typed
		default:
			return nil
		}
	}

	return nil
}

// remapSubqueryOutputs maps outer Project expressions referencing a flattened SubqueryAlias back
// to the underlying join's output expressions so outer-join nullability inference matches Postgres.
func (b *explainJSONBuilder) remapSubqueryOutputs(
	exprs []sql.Expression,
	subquerySchema sql.Schema,
	innerOutputs []string,
	subPlanStart int,
) []string {
	if len(exprs) == 0 {
		return nil
	}

	subPlanIdx := subPlanStart
	outputs := make([]string, len(exprs))
	for i, expr := range exprs {
		unwrapped := unwrapExplainOutputExpr(b.ctx, expr)
		if gf, ok := unwrapped.(*expression.GetField); ok {
			if idx := findSubqueryColumnIndex(gf, subquerySchema); idx >= 0 && idx < len(innerOutputs) {
				outputs[i] = innerOutputs[idx]
				continue
			}
		}

		outputs[i] = b.formatExplainExpr(expr, &subPlanIdx)
	}

	return outputs
}

// findSubqueryColumnIndex finds the position of a GetField within a SubqueryAlias's schema.
func findSubqueryColumnIndex(gf *expression.GetField, schema sql.Schema) int {
	if idx := gf.Index(); idx >= 0 && idx < len(schema) && strings.EqualFold(schema[idx].Name, gf.Name()) {
		return idx
	}

	for i, col := range schema {
		if strings.EqualFold(col.Name, gf.Name()) {
			return i
		}
	}

	return -1
}

// explainProjectionOutputs formats a Project node's expressions into PostgreSQL EXPLAIN VERBOSE
// Output strings, unwrapping result aliases so underlying column expressions are preserved.
func (b *explainJSONBuilder) explainProjectionOutputs(exprs []sql.Expression, subPlanStart int) []string {
	if len(exprs) == 0 {
		return nil
	}

	subPlanIdx := subPlanStart
	outputs := make([]string, len(exprs))
	for i, expr := range exprs {
		outputs[i] = b.formatExplainExpr(expr, &subPlanIdx)
	}

	return outputs
}

// formatExplainExpr formats a single projection expression for EXPLAIN VERBOSE Output.
func (b *explainJSONBuilder) formatExplainExpr(expr sql.Expression, subPlanIdx *int) string {
	expr = unwrapExplainOutputExpr(b.ctx, expr)
	switch e := expr.(type) {
	case nil:
		return ""
	case *expression.GetField:
		return formatExplainColumn(e.Table(), e.Name())
	case *plan.Subquery:
		*subPlanIdx++
		return fmt.Sprintf("(SubPlan %d)", *subPlanIdx)
	default:
		return expr.String()
	}
}

// unwrapExplainOutputExpr strips result aliases and redundant literal casts from a projection expression.
func unwrapExplainOutputExpr(ctx *sql.Context, expr sql.Expression) sql.Expression {
	for {
		switch e := expr.(type) {
		case *expression.Alias:
			expr = e.Child
			continue
		case *pgexprs.ExplicitCast:
			if lit, ok := e.Child().(*expression.Literal); ok && lit.Value() != nil {
				if litType, ok := lit.Type(ctx).(*pgtypes.DoltgresType); ok {
					if castType, ok := e.Type(ctx).(*pgtypes.DoltgresType); ok && litType.Equals(castType) {
						expr = lit
						continue
					}
				}
			}
		}

		return expr
	}
}

// formatExplainColumn formats a source-qualified column name using PostgreSQL identifier quoting,
// or returns bare expression names unchanged.
func formatExplainColumn(source, name string) string {
	if source != "" {
		return lex.QuoteIdentIfNeeded(source) + "." + lex.QuoteIdentIfNeeded(name)
	}

	return name
}

// explainTargetTableName finds the underlying table name for a DML destination or source tree.
func explainTargetTableName(n sql.Node) string {
	for n != nil {
		switch typed := n.(type) {
		case *plan.ResolvedTable:
			return typed.Name()
		case *plan.IndexedTableAccess:
			return typed.Name()
		case *plan.TableAlias:
			if typed.Child != nil {
				n = typed.Child
				continue
			}

			return typed.Name()
		default:
			children := n.Children()
			if len(children) == 0 {
				return ""
			}

			n = children[0]
		}
	}

	return ""
}

// isEmptyOrDualTable reports whether a GMS node represents a synthetic 1-row dual or empty table.
func isEmptyOrDualTable(n sql.Node) bool {
	if rt, ok := n.(*plan.ResolvedTable); ok {
		return rt.Name() == "" || rt.Name() == "dual"
	}

	if _, ok := n.(*plan.EmptyTable); ok {
		return true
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
	case *plan.HashLookup:
		return "Hash"
	case *plan.SubqueryAlias:
		return "Subquery Scan"
	case *plan.RecursiveCte:
		return "Recursive Union"
	case *plan.RecursiveTable:
		return "WorkTable Scan"
	case *plan.ResolvedTable:
		if typed.Name() == "" || typed.Name() == "dual" {
			return "Result"
		}

		return "Seq Scan"
	case *plan.IndexedTableAccess:
		return "Index Scan"
	case *plan.EmptyTable:
		return "Result"
	case *plan.Sort, *plan.TopN:
		return "Sort"
	case *plan.Limit, *plan.Offset:
		return "Limit"
	case *plan.GroupBy:
		return "Aggregate"
	case *plan.Window:
		return "WindowAgg"
	case *plan.Distinct, *plan.OrderedDistinct:
		return "Unique"
	case *plan.SetOp:
		return "Append"
	case *plan.InsertInto, *plan.Update, *plan.DeleteFrom:
		return "ModifyTable"
	case *plan.Values, *plan.ValueDerivedTable:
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
		outputs[i] = formatExplainColumn(col.Source, col.Name)
	}

	return outputs
}
