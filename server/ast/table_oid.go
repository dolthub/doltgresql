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

package ast

import (
	"maps"
	"strings"

	"golang.org/x/text/cases"

	vitess "github.com/dolthub/vitess/go/vt/sqlparser"

	"github.com/dolthub/doltgresql/core/id"
	"github.com/dolthub/doltgresql/postgres/parser/sem/tree"
	"github.com/dolthub/doltgresql/postgres/parser/types"
	pgexprs "github.com/dolthub/doltgresql/server/expression"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// tableOidSources records the tables that the tableoid system column may refer to within a SELECT. Table names are
// stored in the text form accepted by regclass.
type tableOidSources struct {
	// byAlias maps each table alias (or table name, when not aliased) in scope to its table. An alias for something
	// other than a table, such as a subquery, maps to the empty string.
	byAlias map[string]string
	// unqualified is the table that an unqualified tableoid refers to. It is only set when the innermost FROM clause
	// contains exactly one table.
	unqualified string
}

// tableOidSourcesForTables returns the tableoid sources for a FROM clause, layered on top of the sources of any
// enclosing query.
func tableOidSourcesForTables(parent tableOidSources, tables tree.TableExprs) tableOidSources {
	sources := tableOidSources{byAlias: maps.Clone(parent.byAlias)}
	if sources.byAlias == nil {
		sources.byAlias = make(map[string]string)
	}
	var found []string
	add := func(alias string, table *tree.TableName) {
		name := regclassTableName(table)
		sources.byAlias[foldAlias(alias)] = name
		found = append(found, name)
	}
	var visit func(tree.TableExpr)
	visit = func(expr tree.TableExpr) {
		switch expr := expr.(type) {
		case *tree.JoinTableExpr:
			visit(expr.Left)
			visit(expr.Right)
		case *tree.ParenTableExpr:
			visit(expr.Expr)
		case *tree.AliasedTableExpr:
			if table, ok := expr.Expr.(*tree.TableName); ok {
				alias := string(expr.As.Alias)
				if alias == "" {
					alias = table.Table()
				}
				add(alias, table)
			} else {
				if expr.As.Alias != "" {
					sources.byAlias[foldAlias(string(expr.As.Alias))] = ""
				}
				found = append(found, "")
			}
		case *tree.TableName:
			add(expr.Table(), expr)
		case *tree.UnresolvedObjectName:
			table := expr.ToTableName()
			add(table.Table(), &table)
		default:
			found = append(found, "")
		}
	}
	for _, table := range tables {
		visit(table)
	}
	if len(found) == 1 {
		sources.unqualified = found[0]
	}
	return sources
}

// foldAlias returns the Unicode case-folded form of the given alias, so that aliases which differ only by case map to
// the same key.
func foldAlias(alias string) string {
	return cases.Fold().String(alias)
}

// regclassTableName returns the table's name as regclass input, quoting each part so that it is used as written.
func regclassTableName(table *tree.TableName) string {
	quote := func(s string) string {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	if table.ExplicitSchema && table.Schema() != "" {
		return quote(table.Schema()) + "." + quote(table.Table())
	}
	return quote(table.Table())
}

// nodeTableOid returns the expression for the tableoid system column with the given qualifier, which is the OID of the
// table that the row comes from. If the table cannot be determined, such as when it refers to a subquery, a zero OID is
// returned.
func nodeTableOid(ctx *Context, qualifier string) (vitess.Expr, error) {
	var table string
	if qualifier == "" {
		table = ctx.tableOidSources.unqualified
	} else {
		table = ctx.tableOidSources.byAlias[foldAlias(qualifier)]
	}
	if table == "" {
		return vitess.InjectedExpr{Expression: pgexprs.NewUnsafeLiteral(id.Null, pgtypes.Oid)}, nil
	}
	return nodeExpr(ctx, &tree.CastExpr{
		Expr: &tree.CastExpr{
			Expr:       tree.NewStrVal(table),
			Type:       types.RegClass,
			SyntaxMode: tree.CastShort,
		},
		Type:       types.Oid,
		SyntaxMode: tree.CastShort,
	})
}
