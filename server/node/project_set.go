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
	"fmt"
	"strings"

	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/expression"
	"github.com/dolthub/go-mysql-server/sql/plan"
	"github.com/dolthub/go-mysql-server/sql/rowexec"
	"github.com/dolthub/go-mysql-server/sql/transform"
)

// ProjectSet evaluates one level of nested set-returning functions, mirroring the ProjectSet node in Postgres. Each
// output row is the child row with the function values appended, which are read by expression.ProjectSetField.
// ProjectSet intentionally does not implement sql.Projector: rows inside subqueries are prepended with the outer
// scope's row, and that prefix must pass through this node unchanged rather than being prepended a second time.
type ProjectSet struct {
	plan.UnaryNode
	srfs []sql.Expression
}

var _ sql.ExecBuilderNode = (*ProjectSet)(nil)
var _ sql.Expressioner = (*ProjectSet)(nil)
var _ sql.DebugStringer = (*ProjectSet)(nil)

// NewProjectSet returns a new *ProjectSet.
func NewProjectSet(child sql.Node, srfs []sql.Expression) *ProjectSet {
	return &ProjectSet{
		UnaryNode: plan.UnaryNode{Child: child},
		srfs:      srfs,
	}
}

// BuildRowIter implements the interface sql.ExecBuilderNode.
func (p *ProjectSet) BuildRowIter(ctx *sql.Context, b sql.NodeExecBuilder, r sql.Row) (sql.RowIter, error) {
	childIter, err := b.Build(ctx, p.Child, r)
	if err != nil {
		return nil, err
	}
	if childIter == nil {
		childIter = sql.RowsToRowIter()
	}
	source := &currentRowIter{child: childIter}
	return &projectSetIter{
		source:  source,
		srfIter: rowexec.NewProjectIter(ctx, p.srfs, source, false, true),
	}, nil
}

// DebugString implements the interface sql.DebugStringer.
func (p *ProjectSet) DebugString(ctx *sql.Context) string {
	exprs := make([]string, len(p.srfs))
	for i, srf := range p.srfs {
		exprs[i] = sql.DebugString(ctx, srf)
	}
	return p.describe(exprs, sql.DebugString(ctx, p.Child))
}

// Expressions implements the interface sql.Expressioner.
func (p *ProjectSet) Expressions() []sql.Expression {
	return p.srfs
}

// IsReadOnly implements the interface sql.Node.
func (p *ProjectSet) IsReadOnly() bool {
	return p.Child.IsReadOnly()
}

// Resolved implements the interface sql.Node.
func (p *ProjectSet) Resolved() bool {
	return p.Child.Resolved() && expression.ExpressionsResolved(p.srfs...)
}

// Schema implements the interface sql.Node.
func (p *ProjectSet) Schema(ctx *sql.Context) sql.Schema {
	childSch := p.Child.Schema(ctx)
	sch := make(sql.Schema, len(childSch), len(childSch)+len(p.srfs))
	copy(sch, childSch)
	for _, srf := range p.srfs {
		sch = append(sch, transform.ExpressionToColumn(ctx, srf, srf.String()))
	}
	return sch
}

// String implements the interface sql.Node.
func (p *ProjectSet) String() string {
	exprs := make([]string, len(p.srfs))
	for i, srf := range p.srfs {
		exprs[i] = srf.String()
	}
	return p.describe(exprs, p.Child.String())
}

// WithChildren implements the interface sql.Node.
func (p *ProjectSet) WithChildren(ctx *sql.Context, children ...sql.Node) (sql.Node, error) {
	if len(children) != 1 {
		return nil, sql.ErrInvalidChildrenNumber.New(p, len(children), 1)
	}
	return NewProjectSet(children[0], p.srfs), nil
}

// WithExpressions implements the interface sql.Expressioner.
func (p *ProjectSet) WithExpressions(ctx *sql.Context, exprs ...sql.Expression) (sql.Node, error) {
	if len(exprs) != len(p.srfs) {
		return nil, sql.ErrInvalidChildrenNumber.New(p, len(exprs), len(p.srfs))
	}
	return NewProjectSet(p.Child, exprs), nil
}

// describe returns the tree representation of this node, given its expressions and child as strings.
func (p *ProjectSet) describe(exprs []string, child string) string {
	pr := sql.NewTreePrinter()
	_ = pr.WriteNode("ProjectSet")
	_ = pr.WriteChildren(fmt.Sprintf("columns: [%s]", strings.Join(exprs, ", ")), child)
	return pr.String()
}

// projectSetIter is the iterator for *ProjectSet.
type projectSetIter struct {
	source  *currentRowIter
	srfIter sql.RowIter
}

var _ sql.RowIter = (*projectSetIter)(nil)

// Next implements the interface sql.RowIter.
func (p *projectSetIter) Next(ctx *sql.Context) (sql.Row, error) {
	values, err := p.srfIter.Next(ctx)
	if err != nil {
		return nil, err
	}
	// srfIter only fetches the next child row once every function has finished for the current one
	outRow := make(sql.Row, len(p.source.current), len(p.source.current)+len(values))
	copy(outRow, p.source.current)
	return append(outRow, values...), nil
}

// Close implements the interface sql.RowIter.
func (p *projectSetIter) Close(ctx *sql.Context) error {
	return p.srfIter.Close(ctx)
}

// currentRowIter wraps a child iterator, remembering the most recent row it returned.
type currentRowIter struct {
	child   sql.RowIter
	current sql.Row
}

var _ sql.RowIter = (*currentRowIter)(nil)

// Next implements the interface sql.RowIter.
func (c *currentRowIter) Next(ctx *sql.Context) (sql.Row, error) {
	row, err := c.child.Next(ctx)
	if err != nil {
		return nil, err
	}
	c.current = row
	return row, nil
}

// Close implements the interface sql.RowIter.
func (c *currentRowIter) Close(ctx *sql.Context) error {
	return c.child.Close(ctx)
}
