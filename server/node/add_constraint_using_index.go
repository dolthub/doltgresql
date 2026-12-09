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
)

// AddConstraintUsingIndex handles the ALTER TABLE ... ADD [CONSTRAINT name] UNIQUE USING INDEX index statement, which
// promotes an existing unique index to a unique constraint. Unique indexes are already reported as unique constraints,
// so this renames the index to the constraint name, as PostgreSQL does. The target table and index are resolved and
// validated at analysis time by the resolveTableForDDL analyzer rule.
type AddConstraintUsingIndex struct {
	IfExists       bool
	DbName         string
	SchemaName     string
	TableName      string
	ConstraintName string // empty when the constraint should keep the index name
	IndexName      string

	// table is the target table, assigned during analysis. It is nil when IfExists is set and the table does not
	// exist, in which case execution is a no-op.
	table sql.TableNode
	// indexID is the ID of the resolved index, assigned during analysis
	indexID string
	// resolved is set once analysis has resolved the target table (or determined there is none to resolve)
	resolved bool
}

var _ sql.ExecSourceRel = (*AddConstraintUsingIndex)(nil)
var _ vitess.Injectable = (*AddConstraintUsingIndex)(nil)

// NewAddConstraintUsingIndex returns a new *AddConstraintUsingIndex. An empty |constraintName| keeps the index name.
func NewAddConstraintUsingIndex(ifExists bool, dbName, schemaName, tableName, constraintName, indexName string) *AddConstraintUsingIndex {
	return &AddConstraintUsingIndex{
		IfExists:       ifExists,
		DbName:         dbName,
		SchemaName:     schemaName,
		TableName:      tableName,
		ConstraintName: constraintName,
		IndexName:      indexName,
	}
}

// WithResolvedTable returns a copy of this node with the target table and the ID of its validated index assigned. A
// nil table is only valid when IfExists is set, and makes execution a no-op.
func (a *AddConstraintUsingIndex) WithResolvedTable(table sql.TableNode, indexID string) *AddConstraintUsingIndex {
	na := *a
	na.table = table
	na.indexID = indexID
	na.resolved = true
	return &na
}

// Children implements sql.ExecSourceRel.
func (a *AddConstraintUsingIndex) Children() []sql.Node { return nil }

// IsReadOnly implements sql.ExecSourceRel.
func (a *AddConstraintUsingIndex) IsReadOnly() bool { return false }

// Resolved implements sql.ExecSourceRel.
func (a *AddConstraintUsingIndex) Resolved() bool {
	return a.resolved
}

// Schema implements sql.ExecSourceRel.
func (a *AddConstraintUsingIndex) Schema(ctx *sql.Context) sql.Schema { return nil }

// String implements sql.ExecSourceRel.
func (a *AddConstraintUsingIndex) String() string { return "ADD CONSTRAINT USING INDEX" }

// WithChildren implements sql.ExecSourceRel.
func (a *AddConstraintUsingIndex) WithChildren(ctx *sql.Context, children ...sql.Node) (sql.Node, error) {
	return plan.NillaryWithChildren(a, children...)
}

// WithResolvedChildren implements vitess.Injectable.
func (a *AddConstraintUsingIndex) WithResolvedChildren(ctx context.Context, children []any) (any, error) {
	if len(children) != 0 {
		return nil, ErrVitessChildCount.New(0, len(children))
	}
	return a, nil
}

// RowIter implements sql.ExecSourceRel.
func (a *AddConstraintUsingIndex) RowIter(ctx *sql.Context, r sql.Row) (sql.RowIter, error) {
	if a.table == nil {
		if a.IfExists {
			// TODO: send notice "relation ... does not exist, skipping"
			return sql.RowsToRowIter(), nil
		}
		return nil, sql.ErrTableNotFound.New(a.TableName)
	}
	// PostgreSQL renames the index to match the constraint name
	if a.ConstraintName == "" || a.ConstraintName == a.indexID {
		return sql.RowsToRowIter(), nil
	}
	alterable, ok := a.table.UnderlyingTable().(sql.IndexAlterableTable)
	if !ok {
		return nil, errors.Errorf(`table "%s" does not support renaming indexes`, a.table.Name())
	}
	if err := alterable.RenameIndex(ctx, a.indexID, a.ConstraintName); err != nil {
		return nil, err
	}
	return sql.RowsToRowIter(), nil
}
