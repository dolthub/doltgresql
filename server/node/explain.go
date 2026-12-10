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
	"reflect"
	"strings"

	"github.com/cockroachdb/errors"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/plan"
	"github.com/dolthub/go-mysql-server/sql/transform"
	vitess "github.com/dolthub/vitess/go/vt/sqlparser"

	"github.com/dolthub/doltgresql/postgres/parser/sem/tree"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// Explain represents an EXPLAIN statement handled by the connection handler, such as EXPLAIN EXECUTE
// or EXPLAIN with FORMAT JSON.
type Explain struct {
	Options   tree.ExplainOptions
	Statement vitess.Statement
	Execute   *Execute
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
	ctx     *sql.Context
	verbose bool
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

		if b.verbose {
			res.Output = explainSchemaOutputs(b.ctx, proj.Schema(b.ctx))
		}

		// When GMS stacks Project(Project(child)), the inner Project may have already attached the
		// same scalar subquery SubPlans to res. Only attach SubPlans from the outer Project if
		// none were already attached by an unwrapped child Project.
		if _, childIsProject := child.(*plan.Project); !childIsProject || !hasSubPlan(res) {
			b.appendExpressionSubPlans(res, proj.Projections)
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
	for _, p := range res.Plans {
		if p.ParentRelationship == "SubPlan" {
			return true
		}
	}

	return false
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
				res.Plans = append(res.Plans, b.build(sq.Query, "SubPlan"))
			}

			return false
		})
	}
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
		if col.Source != "" {
			outputs[i] = col.Source + "." + col.Name
		} else {
			outputs[i] = col.Name
		}
	}

	return outputs
}
