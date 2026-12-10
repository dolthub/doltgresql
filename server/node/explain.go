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

	"github.com/cockroachdb/errors"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/plan"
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
