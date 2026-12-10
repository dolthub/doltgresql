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
	"context"
	"strings"

	"github.com/cockroachdb/errors"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/plan"
	vitess "github.com/dolthub/vitess/go/vt/sqlparser"
)

// Execute represents an EXECUTE statement that executes a prepared statement owned by the connection.
// The connection handler resolves and executes the prepared statement, so the engine never executes this node.
type Execute struct {
	Name   string
	Params []vitess.Expr
}

var _ sql.ExecSourceRel = (*Execute)(nil)
var _ sql.DebugStringer = (*Execute)(nil)
var _ vitess.Injectable = (*Execute)(nil)

// Children implements the interface sql.ExecSourceRel.
func (e *Execute) Children() []sql.Node {
	return nil
}

// DebugString implements the interface sql.DebugStringer.
func (e *Execute) DebugString(ctx *sql.Context) string {
	if len(e.Params) == 0 {
		return "EXECUTE " + e.Name
	}

	params := make([]string, len(e.Params))
	for i, param := range e.Params {
		params[i] = vitess.String(param)
	}

	return "EXECUTE " + e.Name + "(" + strings.Join(params, ", ") + ")"
}

// IsReadOnly implements the interface sql.ExecSourceRel.
func (e *Execute) IsReadOnly() bool {
	return false
}

// Resolved implements the interface sql.ExecSourceRel.
func (e *Execute) Resolved() bool {
	return true
}

// RowIter implements the interface sql.ExecSourceRel.
func (e *Execute) RowIter(ctx *sql.Context, r sql.Row) (sql.RowIter, error) {
	return nil, errors.Errorf("EXECUTE must be handled by the connection handler")
}

// Schema implements the interface sql.ExecSourceRel.
func (e *Execute) Schema(ctx *sql.Context) sql.Schema {
	return nil
}

// String implements the interface sql.ExecSourceRel.
func (e *Execute) String() string {
	return "EXECUTE " + e.Name
}

// WithChildren implements the interface sql.ExecSourceRel.
func (e *Execute) WithChildren(ctx *sql.Context, children ...sql.Node) (sql.Node, error) {
	return plan.NillaryWithChildren(e, children...)
}

// WithResolvedChildren implements the interface vitess.Injectable.
func (e *Execute) WithResolvedChildren(ctx context.Context, children []any) (any, error) {
	if len(children) != 0 {
		return nil, ErrVitessChildCount.New(0, len(children))
	}

	return e, nil
}
