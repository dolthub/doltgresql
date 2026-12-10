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

package tree

import (
	"context"

	"github.com/dolthub/doltgresql/postgres/parser/pgcode"
	"github.com/dolthub/doltgresql/postgres/parser/pgerror"
	"github.com/dolthub/doltgresql/postgres/parser/types"
)

// NamedArgExpr represents an argument given to a function or procedure call using named notation, such as
// `name => value` or `name := value`.
type NamedArgExpr struct {
	Name Name
	Expr Expr
}

var _ Expr = (*NamedArgExpr)(nil)

// Format implements the NodeFormatter interface.
func (node *NamedArgExpr) Format(ctx *FmtCtx) {
	ctx.FormatNode(&node.Name)
	ctx.WriteString(" => ")
	ctx.FormatNode(node.Expr)
}

// String implements the fmt.Stringer interface.
func (node *NamedArgExpr) String() string { return AsString(node) }

// Walk implements the Expr interface.
func (node *NamedArgExpr) Walk(v Visitor) Expr {
	e, changed := WalkExpr(v, node.Expr)
	if changed {
		exprCopy := *node
		exprCopy.Expr = e
		return &exprCopy
	}
	return node
}

// TypeCheck implements the Expr interface.
func (node *NamedArgExpr) TypeCheck(_ context.Context, _ *SemaContext, _ *types.T) (TypedExpr, error) {
	return nil, pgerror.New(pgcode.FeatureNotSupported, "named arguments are not supported in this context")
}
