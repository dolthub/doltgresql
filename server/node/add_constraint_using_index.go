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

	"github.com/dolthub/doltgresql/core"
)

// AddConstraintUsingIndex handles the ALTER TABLE ... ADD [CONSTRAINT name] UNIQUE USING INDEX index statement, which
// promotes an existing unique index to a unique constraint. Unique indexes are already reported as unique constraints,
// so this validates the index and renames it to the constraint name, as PostgreSQL does.
type AddConstraintUsingIndex struct {
	DbProvider     sql.DatabaseProvider
	schemaName     string
	tableName      string
	constraintName string
	indexName      string
}

var _ sql.ExecSourceRel = (*AddConstraintUsingIndex)(nil)
var _ sql.MultiDatabaser = (*AddConstraintUsingIndex)(nil)
var _ vitess.Injectable = (*AddConstraintUsingIndex)(nil)

// NewAddConstraintUsingIndex returns a new *AddConstraintUsingIndex. An empty |constraintName| keeps the index name.
func NewAddConstraintUsingIndex(schemaName, tableName, constraintName, indexName string) *AddConstraintUsingIndex {
	return &AddConstraintUsingIndex{
		schemaName:     schemaName,
		tableName:      tableName,
		constraintName: constraintName,
		indexName:      indexName,
	}
}

// Children implements sql.ExecSourceRel.
func (a *AddConstraintUsingIndex) Children() []sql.Node { return nil }

// IsReadOnly implements sql.ExecSourceRel.
func (a *AddConstraintUsingIndex) IsReadOnly() bool { return false }

// Resolved implements sql.ExecSourceRel.
func (a *AddConstraintUsingIndex) Resolved() bool {
	return a.DbProvider != nil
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

// DatabaseProvider implements sql.MultiDatabaser.
func (a *AddConstraintUsingIndex) DatabaseProvider() sql.DatabaseProvider { return a.DbProvider }

// WithDatabaseProvider implements sql.MultiDatabaser.
func (a *AddConstraintUsingIndex) WithDatabaseProvider(provider sql.DatabaseProvider) (sql.Node, error) {
	na := *a
	na.DbProvider = provider
	return &na, nil
}

// RowIter implements sql.ExecSourceRel.
func (a *AddConstraintUsingIndex) RowIter(ctx *sql.Context, r sql.Row) (sql.RowIter, error) {
	db, err := a.DbProvider.Database(ctx, ctx.GetCurrentDatabase())
	if err != nil {
		return nil, err
	}
	schemaName := a.schemaName
	if schemaName == "" {
		schemaName, err = core.GetCurrentSchema(ctx)
		if err != nil {
			return nil, err
		}
	}
	schemaDb, ok := db.(sql.SchemaDatabase)
	if !ok {
		return nil, errors.Errorf("database does not support schemas")
	}
	dbSchema, ok, err := schemaDb.GetSchema(ctx, schemaName)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.Errorf(`schema "%s" does not exist`, schemaName)
	}
	tbl, ok, err := dbSchema.GetTableInsensitive(ctx, a.tableName)
	if err != nil {
		return nil, err
	}
	if !ok || tbl == nil {
		return nil, errors.Errorf(`relation "%s" does not exist`, a.tableName)
	}

	var index sql.Index
	if indexed, ok := tbl.(sql.IndexAddressableTable); ok {
		indexes, err := indexed.GetIndexes(ctx)
		if err != nil {
			return nil, err
		}
		for _, idx := range indexes {
			if strings.EqualFold(idx.ID(), a.indexName) {
				index = idx
				break
			}
		}
	}
	if index == nil {
		return nil, errors.Errorf(`index "%s" does not exist`, a.indexName)
	}
	if strings.EqualFold(index.ID(), "PRIMARY") {
		return nil, errors.Errorf(`index "%s" is already associated with a constraint`, a.indexName)
	}
	if !index.IsUnique() {
		return nil, errors.Errorf(`"%s" is not a unique index`, a.indexName)
	}
	if partial, ok := index.(sql.PartialIndex); ok && partial.Predicate() != "" {
		return nil, errors.Errorf(`"%s" is a partial index`, a.indexName)
	}

	// PostgreSQL renames the index to match the constraint name
	if a.constraintName == "" || a.constraintName == index.ID() {
		return sql.RowsToRowIter(), nil
	}
	alterable, ok := tbl.(sql.IndexAlterableTable)
	if !ok {
		return nil, errors.Errorf(`table "%s" does not support renaming indexes`, a.tableName)
	}
	if err = alterable.RenameIndex(ctx, index.ID(), a.constraintName); err != nil {
		return nil, err
	}
	return sql.RowsToRowIter(), nil
}
