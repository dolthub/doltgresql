// Copyright 2024 Dolthub, Inc.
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
	"errors"
	"slices"

	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/plan"
	gmstransform "github.com/dolthub/go-mysql-server/sql/transform"
)

// InspectWithOpaque performs a pre-order traversal of the sql.Node tree, including children of sql.OpaqueNodes,
// plan.DisjointedChildrenNodes, and wrapper nodes such as *plan.DescribeQuery and *plan.PrepareQuery whose Children()
// method omits their child query.
func InspectWithOpaque(ctx *sql.Context, node sql.Node, f func(*sql.Context, sql.Node) bool) bool {
	if node == nil {
		return true
	}

	if !f(ctx, node) {
		return false
	}

	switch n := node.(type) {
	case plan.DisjointedChildrenNode:
		for _, childGroup := range n.DisjointedChildren() {
			for _, child := range childGroup {
				InspectWithOpaque(ctx, child, f)
			}
		}
	case *plan.DescribeQuery:
		InspectWithOpaque(ctx, n.Query(), f)
	case *plan.PrepareQuery:
		InspectWithOpaque(ctx, n.Child, f)
	case sql.UnaryNode:
		InspectWithOpaque(ctx, n.Child(), f)
	case sql.BinaryNode:
		InspectWithOpaque(ctx, n.Left(), f)
		InspectWithOpaque(ctx, n.Right(), f)
	default:
		for _, child := range n.Children() {
			InspectWithOpaque(ctx, child, f)
		}
	}

	return true
}

// InspectExpressionsWithNodeWithOpaque traverses every node through InspectWithOpaque (descending into opaque nodes,
// disjointed children, *plan.DescribeQuery, *plan.PrepareQuery, *plan.Subquery expressions, *plan.NamedWindows, and
// window frame bounds) and calls f on every expression in pre-order.
func InspectExpressionsWithNodeWithOpaque(ctx *sql.Context, node sql.Node, f func(*sql.Context, sql.Node, sql.Expression) bool) {
	visitor := exprWithNodeInspector{f: f}
	InspectWithOpaque(ctx, node, func(ctx *sql.Context, n sql.Node) bool {
		if expressioner, ok := n.(sql.Expressioner); ok {
			for _, e := range expressioner.Expressions() {
				sql.WalkWithNode(ctx, visitor, n, e)
			}
		}

		if namedWindows, ok := n.(*plan.NamedWindows); ok {
			names := make([]string, 0, len(namedWindows.WindowDefs))
			for name := range namedWindows.WindowDefs {
				names = append(names, name)
			}

			slices.Sort(names)
			for _, name := range names {
				walkWindowDefExprs(ctx, visitor, n, namedWindows.WindowDefs[name])
			}
		}

		return true
	})
}

type exprWithNodeInspector struct {
	f func(*sql.Context, sql.Node, sql.Expression) bool
}

func (v exprWithNodeInspector) Visit(ctx *sql.Context, n sql.Node, e sql.Expression) sql.NodeVisitor {
	if !v.f(ctx, n, e) {
		return nil
	}

	if sq, ok := e.(*plan.Subquery); ok && sq.Query != nil {
		InspectExpressionsWithNodeWithOpaque(ctx, sq.Query, v.f)
	}

	if winExpr, ok := e.(sql.WindowAdaptableExpression); ok {
		walkWindowFrameExprs(ctx, v, n, winExpr.Window())
	}

	return v
}

// walkWindowDefExprs walks all expressions held by a sql.WindowDefinition, including its frame bounds.
func walkWindowDefExprs(ctx *sql.Context, v sql.NodeVisitor, n sql.Node, def *sql.WindowDefinition) {
	if def == nil {
		return
	}

	for _, e := range def.ToExpressions() {
		sql.WalkWithNode(ctx, v, n, e)
	}

	walkWindowFrameExprs(ctx, v, n, def)
}

// walkWindowFrameExprs walks any bound expressions held by a window definition's frame.
func walkWindowFrameExprs(ctx *sql.Context, v sql.NodeVisitor, n sql.Node, def *sql.WindowDefinition) {
	if def == nil || def.Frame == nil {
		return
	}

	for _, boundExpr := range []sql.Expression{
		def.Frame.StartNPreceding(),
		def.Frame.StartNFollowing(),
		def.Frame.EndNPreceding(),
		def.Frame.EndNFollowing(),
	} {
		if boundExpr != nil {
			sql.WalkWithNode(ctx, v, n, boundExpr)
		}
	}
}

// InspectNode functions similarly to GMS' InspectUp function, except it also walks through opaque and disjointed nodes.
func InspectNode(ctx *sql.Context, node sql.Node, nodeFunc func(*sql.Context, sql.Node) bool) bool {
	// This implementation is based on the one in GMS, except that we use our functions instead to handle disjointed
	stop := errors.New("stop")
	_, _, err := NodeWithOpaque(ctx, node, func(ctx *sql.Context, node sql.Node) (sql.Node, gmstransform.TreeIdentity, error) {
		ok := nodeFunc(ctx, node)
		if ok {
			return nil, gmstransform.NewTree, stop
		}
		return node, gmstransform.SameTree, nil
	})
	return errors.Is(err, stop)
}

// InspectNodeExprs functions similarly to GMS' InspectUp function, except that it traverses expressions (there is no
// InspectUp derivative for expressions in GMS), and it also walks through opaque and disjointed nodes.
func InspectNodeExprs(ctx *sql.Context, node sql.Node, exprFunc func(ctx *sql.Context, expr sql.Expression) bool) bool {
	// This implementation is based on the one in GMS, except that we use our functions instead to handle disjointed
	stop := errors.New("stop")
	_, _, err := NodeExprsWithOpaque(ctx, node, func(ctx *sql.Context, expr sql.Expression) (sql.Expression, gmstransform.TreeIdentity, error) {
		ok := exprFunc(ctx, expr)
		if ok {
			return nil, gmstransform.NewTree, stop
		}
		return expr, gmstransform.SameTree, nil
	})
	return errors.Is(err, stop)
}

// NodeWithOpaque functions similarly to GMS' NodeWithOpaque function, except it also walks through disjointed nodes
// and wrapper nodes such as *plan.DescribeQuery and *plan.PrepareQuery.
func NodeWithOpaque(ctx *sql.Context, node sql.Node, nodeFunc gmstransform.NodeFunc) (sql.Node, gmstransform.TreeIdentity, error) {
	return gmstransform.NodeWithOpaque(ctx, node, func(ctx *sql.Context, node sql.Node) (sql.Node, gmstransform.TreeIdentity, error) {
		treeIdentity := gmstransform.SameTree
		switch n := node.(type) {
		case plan.DisjointedChildrenNode:
			var err error
			node, treeIdentity, err = handleDisjointedNodes(n, func(node sql.Node) (sql.Node, gmstransform.TreeIdentity, error) {
				return NodeWithOpaque(ctx, node, nodeFunc)
			})
			if err != nil {
				return nil, gmstransform.NewTree, err
			}
		case *plan.DescribeQuery:
			if n.Query() != nil {
				newQuery, newTree, err := NodeWithOpaque(ctx, n.Query(), nodeFunc)
				if err != nil {
					return nil, gmstransform.NewTree, err
				}

				if newTree == gmstransform.NewTree {
					node = n.WithQuery(newQuery)
					treeIdentity = gmstransform.NewTree
				}
			}
		case *plan.PrepareQuery:
			if n.Child != nil {
				newChild, newTree, err := NodeWithOpaque(ctx, n.Child, nodeFunc)
				if err != nil {
					return nil, gmstransform.NewTree, err
				}

				if newTree == gmstransform.NewTree {
					np := *n
					np.Child = newChild
					node = &np
					treeIdentity = gmstransform.NewTree
				}
			}
		}

		node, newTreeIdentity, err := nodeFunc(ctx, node)
		if err != nil {
			return nil, gmstransform.NewTree, err
		}

		return node, treeIdentity && newTreeIdentity, nil
	})
}

// NodeExprsWithOpaque functions similarly to GMS' NodeExprsWithOpaque function, except it also walks through disjointed
// nodes and wrapper nodes such as *plan.DescribeQuery and *plan.PrepareQuery.
func NodeExprsWithOpaque(ctx *sql.Context, node sql.Node, exprFunc gmstransform.ExprFunc) (sql.Node, gmstransform.TreeIdentity, error) {
	node, disjointCheck, err := gmstransform.NodeWithOpaque(ctx, node, func(ctx *sql.Context, node sql.Node) (sql.Node, gmstransform.TreeIdentity, error) {
		switch n := node.(type) {
		case plan.DisjointedChildrenNode:
			return handleDisjointedNodes(n, func(node sql.Node) (sql.Node, gmstransform.TreeIdentity, error) {
				return NodeExprsWithOpaque(ctx, node, exprFunc)
			})
		case *plan.DescribeQuery:
			if n.Query() != nil {
				newQuery, newTree, err := NodeExprsWithOpaque(ctx, n.Query(), exprFunc)
				if err != nil {
					return nil, gmstransform.NewTree, err
				}

				if newTree == gmstransform.NewTree {
					return n.WithQuery(newQuery), gmstransform.NewTree, nil
				}
			}
		case *plan.PrepareQuery:
			if n.Child != nil {
				newChild, newTree, err := NodeExprsWithOpaque(ctx, n.Child, exprFunc)
				if err != nil {
					return nil, gmstransform.NewTree, err
				}

				if newTree == gmstransform.NewTree {
					np := *n
					np.Child = newChild
					return &np, gmstransform.NewTree, nil
				}
			}
		}

		return node, gmstransform.SameTree, nil
	})
	if err != nil {
		return nil, gmstransform.NewTree, err
	}

	node, exprCheck, err := gmstransform.NodeExprsWithOpaque(ctx, node, exprFunc)
	if err != nil {
		return nil, gmstransform.NewTree, err
	}

	return node, disjointCheck && exprCheck, nil
}

// NodeExprsWithNodeWithOpaque functions similarly to GMS' NodeExprsWithNodeWithOpaque function, except it also walks
// through disjointed nodes and wrapper nodes such as *plan.DescribeQuery and *plan.PrepareQuery.
func NodeExprsWithNodeWithOpaque(ctx *sql.Context, node sql.Node, exprFunc gmstransform.ExprWithNodeFunc) (sql.Node, gmstransform.TreeIdentity, error) {
	node, disjointCheck, err := gmstransform.NodeWithOpaque(ctx, node, func(ctx *sql.Context, node sql.Node) (sql.Node, gmstransform.TreeIdentity, error) {
		switch n := node.(type) {
		case plan.DisjointedChildrenNode:
			return handleDisjointedNodes(n, func(node sql.Node) (sql.Node, gmstransform.TreeIdentity, error) {
				return NodeExprsWithNodeWithOpaque(ctx, node, exprFunc)
			})
		case *plan.DescribeQuery:
			if n.Query() != nil {
				newQuery, newTree, err := NodeExprsWithNodeWithOpaque(ctx, n.Query(), exprFunc)
				if err != nil {
					return nil, gmstransform.NewTree, err
				}

				if newTree == gmstransform.NewTree {
					return n.WithQuery(newQuery), gmstransform.NewTree, nil
				}
			}
		case *plan.PrepareQuery:
			if n.Child != nil {
				newChild, newTree, err := NodeExprsWithNodeWithOpaque(ctx, n.Child, exprFunc)
				if err != nil {
					return nil, gmstransform.NewTree, err
				}

				if newTree == gmstransform.NewTree {
					np := *n
					np.Child = newChild
					return &np, gmstransform.NewTree, nil
				}
			}
		}

		return node, gmstransform.SameTree, nil
	})
	if err != nil {
		return nil, gmstransform.NewTree, err
	}

	node, exprCheck, err := gmstransform.NodeExprsWithNodeWithOpaque(ctx, node, exprFunc)
	if err != nil {
		return nil, gmstransform.NewTree, err
	}

	return node, disjointCheck && exprCheck, nil
}

// handleDisjointedNodes handles disjointed nodes for the typical transform functions. This also includes the call on
// the given disjointed node, so the caller should avoid making the call themselves.
func handleDisjointedNodes(node plan.DisjointedChildrenNode, f func(sql.Node) (sql.Node, gmstransform.TreeIdentity, error)) (sql.Node, gmstransform.TreeIdentity, error) {
	disjointedChildren := node.DisjointedChildren()
	tree := gmstransform.SameTree
	newChildren := make([][]sql.Node, len(disjointedChildren))
	for firstIndex := range disjointedChildren {
		newSubChildren := make([]sql.Node, len(disjointedChildren[firstIndex]))
		for secondIndex := range disjointedChildren[firstIndex] {
			newSubChild, newTree, err := f(disjointedChildren[firstIndex][secondIndex])
			if err != nil {
				return nil, gmstransform.NewTree, err
			}
			tree = tree && newTree
			newSubChildren[secondIndex] = newSubChild
		}
		newChildren[firstIndex] = newSubChildren
	}
	if tree == gmstransform.SameTree {
		return node, gmstransform.SameTree, nil
	}
	newNode, err := node.WithDisjointedChildren(newChildren)
	return newNode, gmstransform.NewTree, err
}
