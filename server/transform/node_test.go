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

package pgtransform

import (
	"testing"

	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/expression"
	"github.com/dolthub/go-mysql-server/sql/plan"
	gmstransform "github.com/dolthub/go-mysql-server/sql/transform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pgtypes "github.com/dolthub/doltgresql/server/types"
)

func TestInspectWithOpaqueAndExpressions(t *testing.T) {
	ctx := sql.NewEmptyContext()
	bv1 := expression.NewBindVar("v1")
	bv1.Typ = pgtypes.Int32
	bv2 := expression.NewBindVar("v2")
	bv2.Typ = pgtypes.Text
	bv3 := expression.NewBindVar("v3")
	bv3.Typ = pgtypes.Int64

	sourceProject := plan.NewProject(ctx, []sql.Expression{bv1}, plan.NewResolvedDualTable())
	onDupProject := plan.NewProject(ctx, []sql.Expression{bv2}, plan.NewResolvedDualTable())
	insertNode := plan.NewInsertInto(nil, plan.NewResolvedDualTable(), sourceProject, false, nil, nil, false)
	insertNode.OnDup = onDupProject

	t.Run("DescribeQuery wrapping InsertInto disjointed children", func(t *testing.T) {
		describe := plan.NewDescribeQuery(ctx, sql.DescribeOptions{Plan: true}, insertNode)

		var found []string
		InspectExpressionsWithNodeWithOpaque(ctx, describe, func(ctx *sql.Context, n sql.Node, e sql.Expression) bool {
			if bv, ok := e.(*expression.BindVar); ok {
				found = append(found, bv.Name)
			}

			return true
		})

		assert.Equal(t, []string{"v1", "v2"}, found)
	})

	t.Run("PrepareQuery wrapping TableCopier", func(t *testing.T) {
		copier := plan.NewTableCopier(nil, plan.NewResolvedDualTable(), sourceProject, plan.CopierProps{})
		prep := plan.NewPrepareQuery("p", copier, nil)

		var found []string
		InspectExpressionsWithNodeWithOpaque(ctx, prep, func(ctx *sql.Context, n sql.Node, e sql.Expression) bool {
			if bv, ok := e.(*expression.BindVar); ok {
				found = append(found, bv.Name)
			}

			return true
		})

		assert.Equal(t, []string{"v1"}, found)
	})

	t.Run("Subquery expression inside opaque SubqueryAlias", func(t *testing.T) {
		subqueryExpr := plan.NewSubquery(plan.NewProject(ctx, []sql.Expression{bv1}, plan.NewResolvedDualTable()), "sq")
		outer := plan.NewSubqueryAlias("s", "", plan.NewProject(ctx, []sql.Expression{subqueryExpr}, plan.NewResolvedDualTable()))

		var found []string
		InspectExpressionsWithNodeWithOpaque(ctx, outer, func(ctx *sql.Context, n sql.Node, e sql.Expression) bool {
			if bv, ok := e.(*expression.BindVar); ok {
				found = append(found, bv.Name)
			}

			return true
		})

		assert.Equal(t, []string{"v1"}, found)
	})

	t.Run("NamedWindows with frame bounds", func(t *testing.T) {
		frame := plan.NewRowsNPrecedingToNFollowingFrame(bv1, bv3)
		winDef := sql.NewWindowDefinition(
			[]sql.Expression{bv2},
			nil,
			frame,
			"",
			"w",
		)
		named := plan.NewNamedWindows(map[string]*sql.WindowDefinition{"w": winDef}, plan.NewResolvedDualTable())

		var found []string
		InspectExpressionsWithNodeWithOpaque(ctx, named, func(ctx *sql.Context, n sql.Node, e sql.Expression) bool {
			if bv, ok := e.(*expression.BindVar); ok {
				found = append(found, bv.Name)
			}

			return true
		})

		assert.Equal(t, []string{"v2", "v1", "v3"}, found)
	})

	t.Run("NodeExprsWithOpaque descends into DescribeQuery", func(t *testing.T) {
		describe := plan.NewDescribeQuery(ctx, sql.DescribeOptions{Plan: true}, sourceProject)
		transformed, same, err := NodeExprsWithOpaque(ctx, describe, func(ctx *sql.Context, e sql.Expression) (sql.Expression, gmstransform.TreeIdentity, error) {
			if bv, ok := e.(*expression.BindVar); ok && bv.Name == "v1" {
				replaced := expression.NewBindVar("v9")
				return replaced, gmstransform.NewTree, nil
			}

			return e, gmstransform.SameTree, nil
		})
		require.NoError(t, err)
		assert.Equal(t, gmstransform.NewTree, same)

		var found []string
		InspectExpressionsWithNodeWithOpaque(ctx, transformed, func(ctx *sql.Context, n sql.Node, e sql.Expression) bool {
			if bv, ok := e.(*expression.BindVar); ok {
				found = append(found, bv.Name)
			}

			return true
		})

		assert.Equal(t, []string{"v9"}, found)
	})
}
