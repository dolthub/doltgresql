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

package expression

import (
	"fmt"

	"github.com/dolthub/go-mysql-server/sql"
)

// ProjectSetField reads a value appended to the row by a node.ProjectSet. The value is located by its offset from the
// end of the row rather than by an absolute index, since rows inside subqueries are prepended with the outer scope's
// row, and the length of that prefix is not known when the plan is rewritten.
type ProjectSetField struct {
	offsetFromEnd int
	typ           sql.Type
	name          string
}

var _ sql.Expression = (*ProjectSetField)(nil)

// NewProjectSetField returns a new *ProjectSetField, where an offset of 1 is the last value in the row.
func NewProjectSetField(offsetFromEnd int, typ sql.Type, name string) *ProjectSetField {
	return &ProjectSetField{
		offsetFromEnd: offsetFromEnd,
		typ:           typ,
		name:          name,
	}
}

// Children implements the interface sql.Expression.
func (p *ProjectSetField) Children() []sql.Expression {
	return nil
}

// Eval implements the interface sql.Expression.
func (p *ProjectSetField) Eval(ctx *sql.Context, row sql.Row) (any, error) {
	idx := len(row) - p.offsetFromEnd
	if idx < 0 || idx >= len(row) {
		return nil, fmt.Errorf("set-returning function value %s is out of bounds for a row of length %d", p.name, len(row))
	}
	return row[idx], nil
}

// IsNullable implements the interface sql.Expression.
func (p *ProjectSetField) IsNullable(ctx *sql.Context) bool {
	return true
}

// Resolved implements the interface sql.Expression.
func (p *ProjectSetField) Resolved() bool {
	return true
}

// String implements the interface sql.Expression.
func (p *ProjectSetField) String() string {
	return p.name
}

// Type implements the interface sql.Expression.
func (p *ProjectSetField) Type(ctx *sql.Context) sql.Type {
	return p.typ
}

// WithChildren implements the interface sql.Expression.
func (p *ProjectSetField) WithChildren(ctx *sql.Context, children ...sql.Expression) (sql.Expression, error) {
	if len(children) != 0 {
		return nil, sql.ErrInvalidChildrenNumber.New(p, len(children), 0)
	}
	return p, nil
}
