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

package analyzer

import (
	"github.com/cockroachdb/errors"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/analyzer"
	"github.com/dolthub/go-mysql-server/sql/plan"
	"github.com/dolthub/go-mysql-server/sql/transform"

	pgnodes "github.com/dolthub/doltgresql/server/node"

	"github.com/dolthub/doltgresql/core"
	"github.com/dolthub/doltgresql/core/id"
	pgexprs "github.com/dolthub/doltgresql/server/expression"
	pgtransform "github.com/dolthub/doltgresql/server/transform"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// ResolveType replaces types.ResolvableType to appropriate pgtypes.DoltgresType.
func ResolveType(ctx *sql.Context, a *analyzer.Analyzer, node sql.Node, scope *plan.Scope, selector analyzer.RuleSelector, qFlags *sql.QueryFlags) (sql.Node, transform.TreeIdentity, error) {
	n, sameExpr, err := ResolveTypeForExprs(ctx, a, node, scope, selector, qFlags)
	if err != nil {
		return nil, transform.NewTree, err
	}

	n, sameNode, err := ResolveTypeForNodes(ctx, a, n, scope, selector, qFlags)
	if err != nil {
		return nil, transform.NewTree, err
	}

	return n, sameExpr && sameNode, nil
}

// ResolveTypeForNodes replaces types.ResolvableType to appropriate pgtypes.DoltgresType.
func ResolveTypeForNodes(ctx *sql.Context, a *analyzer.Analyzer, node sql.Node, scope *plan.Scope, selector analyzer.RuleSelector, qFlags *sql.QueryFlags) (sql.Node, transform.TreeIdentity, error) {
	var db sql.Database
	if dbnode, ok := node.(sql.Databaser); ok {
		db = dbnode.Database()
	}
	return transform.Node(ctx, node, func(ctx *sql.Context, node sql.Node) (sql.Node, transform.TreeIdentity, error) {
		var same = transform.SameTree
		switch n := node.(type) {
		case *plan.AddColumn:
			col := n.Column()
			if rt, ok := col.Type.(*pgtypes.DoltgresType); ok && !rt.IsResolvedType() {
				dt, err := resolveType(ctx, db, rt)
				if err != nil {
					return nil, transform.NewTree, err
				}
				same = transform.NewTree
				col.Type = dt
			}
			// Inherit domain default so ADD COLUMN backfills existing rows, then drop it since it belongs to the domain.
			if dt, ok := col.Type.(*pgtypes.DoltgresType); ok && dt.TypType == pgtypes.TypeType_Domain &&
				dt.Default != "" && col.Default == nil && col.Generated == nil {
				def, err := getDomainDefault(ctx, a, dt.Default, dt, col.Nullable)
				if err != nil {
					return nil, transform.NewTree, err
				}
				col.Default = def
				if _, err = resolveDefaultColumnType(ctx, db, def); err != nil {
					return nil, transform.NewTree, err
				}
				dropDefault, err := plan.NewAlterDefaultDrop(n.Database(), n.Table, col.Name).WithTargetSchema(n.TargetSchema())
				if err != nil {
					return nil, transform.NewTree, err
				}
				return plan.NewBlock([]sql.Node{n, dropDefault}), transform.NewTree, nil
			}
			// Defaults retain their own output type, which must be resolved before validation.
			resolvedDefault, err := resolveDefaultColumnType(ctx, db, col.Default)
			if err != nil {
				return nil, transform.NewTree, err
			}
			if resolvedDefault {
				same = transform.NewTree
			}
			return node, same, nil
		case *pgnodes.CreateAggregate:
			if !n.SType.IsResolvedType() {
				sType, err := resolveType(ctx, db, n.SType)
				if err != nil {
					return nil, transform.NewTree, err
				}
				same = transform.NewTree
				n.SType = sType
			}
			for i, argType := range n.ArgTypes {
				if !argType.IsResolvedType() {
					dt, err := resolveType(ctx, db, argType)
					if err != nil {
						return nil, transform.NewTree, err
					}
					same = transform.NewTree
					n.ArgTypes[i] = dt
				}
			}
			return node, same, nil
		case *pgnodes.CreateCast:
			if !n.Source.IsResolvedType() {
				source, err := resolveType(ctx, db, n.Source)
				if err != nil {
					return nil, transform.NewTree, err
				}
				same = transform.NewTree
				n.Source = source
			}
			if !n.Target.IsResolvedType() {
				target, err := resolveType(ctx, db, n.Target)
				if err != nil {
					return nil, transform.NewTree, err
				}
				same = transform.NewTree
				n.Target = target
			}
			for i, param := range n.FuncParams {
				if !param.Type.IsResolvedType() {
					target, err := resolveType(ctx, db, param.Type)
					if err != nil {
						return nil, transform.NewTree, err
					}
					same = transform.NewTree
					n.FuncParams[i].Type = target
				}
			}
			return node, same, nil
		case *pgnodes.CreateFunction:
			if !n.ReturnType.IsResolvedType() {
				retType, err := resolveType(ctx, db, n.ReturnType)
				if err != nil {
					return nil, transform.NewTree, err
				}
				same = transform.NewTree
				n.ReturnType = retType
			}
			for i, param := range n.Parameters {
				if !param.Type.IsResolvedType() {
					paramType, err := resolveType(ctx, db, param.Type)
					if err != nil {
						return nil, transform.NewTree, err
					}
					same = transform.NewTree
					n.Parameters[i].Type = paramType
				}
			}
			return node, same, nil
		case *pgnodes.CreateOperator:
			if n.Left != nil && !n.Left.IsResolvedType() {
				left, err := resolveType(ctx, db, n.Left)
				if err != nil {
					return nil, transform.NewTree, err
				}
				same = transform.NewTree
				n.Left = left
			}
			if !n.Right.IsResolvedType() {
				right, err := resolveType(ctx, db, n.Right)
				if err != nil {
					return nil, transform.NewTree, err
				}
				same = transform.NewTree
				n.Right = right
			}
			return node, same, nil
		case *pgnodes.CreateProcedure:
			for i := range n.Parameters {
				var err error
				n.Parameters[i].Type, err = resolveType(ctx, db, n.Parameters[i].Type)
				if err != nil {
					return nil, transform.NewTree, err
				}
			}
			return node, transform.NewTree, nil
		case *pgnodes.CreateType:
			for i, attr := range n.AsTypes {
				if !attr.Typ.IsResolvedType() {
					attrType, err := resolveType(ctx, db, attr.Typ)
					if err != nil {
						return nil, transform.NewTree, err
					}
					same = transform.NewTree
					n.AsTypes[i].Typ = attrType
				}
			}
			return node, same, nil
		case *plan.CreateTable:
			for _, col := range n.TargetSchema() {
				if rt, ok := col.Type.(*pgtypes.DoltgresType); ok && !rt.IsResolvedType() {
					dt, err := resolveType(ctx, db, rt)
					if err != nil {
						return nil, transform.NewTree, err
					}
					same = transform.NewTree
					col.Type = dt
				}
				resolvedDefault, err := resolveDefaultColumnType(ctx, db, col.Default)
				if err != nil {
					return nil, transform.NewTree, err
				}
				resolvedGenerated, err := resolveDefaultColumnType(ctx, db, col.Generated)
				if err != nil {
					return nil, transform.NewTree, err
				}
				resolvedOnUpdate, err := resolveDefaultColumnType(ctx, db, col.OnUpdate)
				if err != nil {
					return nil, transform.NewTree, err
				}
				if resolvedDefault || resolvedGenerated || resolvedOnUpdate {
					same = transform.NewTree
				}
			}
			return node, same, nil
		case *pgnodes.DropAggregate:
			for _, agg := range n.Aggregates {
				for i, argType := range agg.ArgTypes {
					if !argType.IsResolvedType() {
						dt, err := resolveType(ctx, db, argType)
						if err != nil {
							return nil, transform.NewTree, err
						}
						same = transform.NewTree
						agg.ArgTypes[i] = dt
					}
				}
			}
			return node, same, nil
		case *pgnodes.DropCast:
			if !n.Source.IsResolvedType() {
				source, err := resolveType(ctx, db, n.Source)
				if err != nil {
					return nil, transform.NewTree, err
				}
				same = transform.NewTree
				n.Source = source
			}
			if !n.Target.IsResolvedType() {
				target, err := resolveType(ctx, db, n.Target)
				if err != nil {
					return nil, transform.NewTree, err
				}
				same = transform.NewTree
				n.Target = target
			}
			return node, same, nil
		case *pgnodes.DropFunction:
			for _, r := range n.RoutinesWithArgs {
				for j, arg := range r.Args {
					if !arg.Type.IsResolvedType() {
						dt, err := resolveType(ctx, db, arg.Type)
						if err != nil {
							// the type can be non-existing type
							continue
						}
						same = transform.NewTree
						r.Args[j].Type = dt
					}
				}
			}
			return node, same, nil
		case *pgnodes.DropOperator:
			for _, op := range n.Operators {
				if op.Left != nil && !op.Left.IsResolvedType() {
					left, err := resolveType(ctx, db, op.Left)
					if err != nil {
						return nil, transform.NewTree, err
					}
					same = transform.NewTree
					op.Left = left
				}
				if !op.Right.IsResolvedType() {
					right, err := resolveType(ctx, db, op.Right)
					if err != nil {
						return nil, transform.NewTree, err
					}
					same = transform.NewTree
					op.Right = right
				}
			}
			return node, same, nil
		case *pgnodes.DropProcedure:
			for _, r := range n.RoutinesWithArgs {
				for j, arg := range r.Args {
					if !arg.Type.IsResolvedType() {
						dt, err := resolveType(ctx, db, arg.Type)
						if err != nil {
							// the type can be non-existing type
							continue
						}
						same = transform.NewTree
						r.Args[j].Type = dt
					}
				}
			}
			return node, same, nil
		case *plan.ModifyColumn:
			col := n.NewColumn()
			if rt, ok := col.Type.(*pgtypes.DoltgresType); ok && !rt.IsResolvedType() {
				dt, err := resolveType(ctx, db, rt)
				if err != nil {
					return nil, transform.NewTree, err
				}
				same = transform.NewTree
				col.Type = dt
			}
			return node, same, nil
		case *pgnodes.AlterTableColumnTypeUsing:
			if !n.NewType.IsResolvedType() {
				dt, err := resolveType(ctx, db, n.NewType)
				if err != nil {
					return nil, transform.NewTree, err
				}
				same = transform.NewTree
				n.NewType = dt
			}
			return node, same, nil
		default:
			// TODO: add nodes that use unresolved types like domain
			return node, transform.SameTree, nil
		}
	})
}

// ResolveTypeForExprs replaces types.ResolvableType to appropriate pgtypes.DoltgresType.
func ResolveTypeForExprs(ctx *sql.Context, a *analyzer.Analyzer, node sql.Node, scope *plan.Scope, selector analyzer.RuleSelector, qFlags *sql.QueryFlags) (sql.Node, transform.TreeIdentity, error) {
	var db sql.Database
	if dbnode, ok := node.(sql.Databaser); ok {
		db = dbnode.Database()
	}
	return pgtransform.NodeExprsWithOpaque(ctx, node, func(ctx *sql.Context, e sql.Expression) (sql.Expression, transform.TreeIdentity, error) {
		switch expr := e.(type) {
		case *pgexprs.ColumnAccess:
			exprType, _ := expr.Type(ctx).(*pgtypes.DoltgresType)
			if exprType == nil {
				return nil, transform.NewTree, errors.New("column access is missing its child expression")
			} else if exprType.IsResolvedType() {
				// The type has already been resolved
				return expr, transform.SameTree, nil
			}
			newType, err := resolveType(ctx, db, exprType)
			if err != nil {
				return nil, transform.NewTree, err
			}
			return expr.WithType(newType), transform.NewTree, nil
		case *pgnodes.FunctionColumn:
			if expr.Typ.IsResolvedType() {
				// The type has already been resolved
				return expr, transform.SameTree, nil
			}
			newType, err := resolveType(ctx, db, expr.Typ)
			if err != nil {
				return nil, transform.NewTree, err
			}
			expr.Typ = newType
			return expr, transform.NewTree, nil
		case *pgexprs.XmlSerialize:
			if expr.TargetType.IsResolvedType() {
				return expr, transform.SameTree, nil
			}
			newType, err := resolveType(ctx, db, expr.TargetType)
			if err != nil {
				return nil, transform.NewTree, err
			}
			return expr.WithType(newType), transform.NewTree, nil
		default:
			// TODO: add expressions that use unresolved types like domain
			return expr, transform.SameTree, nil
		}
	})
}

// resolveType resolves any type that is unresolved yet. (e.g.: domain types, built-in types that schema specified, etc.)
func resolveType(ctx *sql.Context, db sql.Database, typ *pgtypes.DoltgresType) (*pgtypes.DoltgresType, error) {
	if typ.IsResolvedType() {
		return typ, nil
	}
	var dbname string
	if db != nil {
		dbname = db.Name()
	}
	typs, err := core.GetTypesCollectionFromContext(ctx, dbname)
	if err != nil {
		return nil, err
	}

	// An empty schema name resolves to the current schema here, and the loop below tries the rest of the search path
	schema, _ := core.GetSchemaName(ctx, db, typ.ID.SchemaName())
	resolvedType, err := typs.GetTypeWithTypmod(ctx, id.NewType(schema, typ.ID.TypeName()), typ.UnresolvedTypmods)
	if err != nil {
		return nil, err
	}
	if resolvedType == nil {
		if typ.ID.SchemaName() == "" {
			searchPath, err := core.SearchPath(ctx)
			if err != nil {
				return nil, err
			}
			for _, pathSchema := range searchPath {
				if pathSchema == schema {
					continue
				}
				resolvedType, err = typs.GetTypeWithTypmod(ctx, id.NewType(pathSchema, typ.ID.TypeName()), typ.UnresolvedTypmods)
				if err != nil {
					return nil, err
				}
				if resolvedType != nil && (typ.ID.TypeName() == "unknown" || resolvedType.ID != pgtypes.Unknown.ID) {
					return resolvedType, nil
				}
			}
		}
		return nil, pgtypes.ErrTypeDoesNotExist.New(typ.Name())
	}
	return resolvedType, nil
}

// resolveDefaultColumnType resolves the OutType of a *sql.ColumnDefaultValue if it's not nil (and not already resolved).
func resolveDefaultColumnType(ctx *sql.Context, db sql.Database, defaultVal *sql.ColumnDefaultValue) (bool, error) {
	if defaultVal == nil {
		return false, nil
	}
	if rt, ok := defaultVal.OutType.(*pgtypes.DoltgresType); ok && !rt.IsResolvedType() {
		dt, err := resolveType(ctx, db, rt)
		if err != nil {
			return false, err
		}
		defaultVal.OutType = dt
		return true, nil
	}
	return false, nil
}
