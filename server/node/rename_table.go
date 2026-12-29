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
	"io"

	"github.com/dolthub/dolt/go/libraries/doltcore/doltdb"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/plan"

	"github.com/dolthub/doltgresql/core"
	"github.com/dolthub/doltgresql/server/auth"
)

// RenameTable wraps plan.RenameTable so table-scoped privileges migrate with the renamed table.
type RenameTable struct {
	gmsRenameTable *plan.RenameTable
}

var _ sql.ExecBuilderNode = (*RenameTable)(nil)

// NewRenameTable returns a new *RenameTable.
func NewRenameTable(renameTable *plan.RenameTable) *RenameTable {
	return &RenameTable{
		gmsRenameTable: renameTable,
	}
}

// Children implements the interface sql.ExecBuilderNode.
func (r *RenameTable) Children() []sql.Node {
	return r.gmsRenameTable.Children()
}

// IsReadOnly implements the interface sql.ExecBuilderNode.
func (r *RenameTable) IsReadOnly() bool {
	return false
}

// Resolved implements the interface sql.ExecBuilderNode.
func (r *RenameTable) Resolved() bool {
	return r.gmsRenameTable != nil && r.gmsRenameTable.Resolved()
}

// BuildRowIter implements the interface sql.ExecBuilderNode.
func (r *RenameTable) BuildRowIter(ctx *sql.Context, b sql.NodeExecBuilder, row sql.Row) (sql.RowIter, error) {
	inner, err := b.Build(ctx, r.gmsRenameTable, row)
	if err != nil {
		return nil, err
	}
	schemaName, err := core.GetSchemaName(ctx, r.gmsRenameTable.Database(), "")
	if err != nil {
		_ = inner.Close(ctx)
		return nil, err
	}
	return &renameTablePrivsIter{
		inner:      inner,
		database:   r.gmsRenameTable.Database().Name(),
		schemaName: schemaName,
		oldNames:   r.gmsRenameTable.OldNames,
		newNames:   r.gmsRenameTable.NewNames,
	}, nil
}

type renameTablePrivsIter struct {
	inner      sql.RowIter
	database   string
	schemaName string
	oldNames   []string
	newNames   []string
	migrated   bool
}

func (i *renameTablePrivsIter) Next(ctx *sql.Context) (sql.Row, error) {
	row, err := i.inner.Next(ctx)
	if err == io.EOF && !i.migrated {
		i.migrated = true
		var persistErr error
		var rsc doltdb.ReplicationStatusController
		auth.LockWrite(func() {
			changed := false
			for idx := 0; idx < len(i.oldNames) && idx < len(i.newNames); idx++ {
				if auth.RenameTablePrivileges(i.database, i.schemaName, i.oldNames[idx], i.schemaName, i.newNames[idx]) {
					changed = true
				}
			}
			if changed {
				persistErr = auth.PersistChanges(ctx, &rsc)
			}
		})
		if persistErr != nil {
			return nil, persistErr
		}
		auth.WaitForReplication(ctx, rsc)
	}
	return row, err
}

func (i *renameTablePrivsIter) Close(ctx *sql.Context) error {
	return i.inner.Close(ctx)
}

// Schema implements the interface sql.ExecBuilderNode.
func (r *RenameTable) Schema(ctx *sql.Context) sql.Schema {
	return r.gmsRenameTable.Schema(ctx)
}

// String implements the interface sql.ExecBuilderNode.
func (r *RenameTable) String() string {
	return r.gmsRenameTable.String()
}

// WithChildren implements the interface sql.ExecBuilderNode.
func (r *RenameTable) WithChildren(ctx *sql.Context, children ...sql.Node) (sql.Node, error) {
	gmsRenameTable, err := r.gmsRenameTable.WithChildren(ctx, children...)
	if err != nil {
		return nil, err
	}
	return &RenameTable{
		gmsRenameTable: gmsRenameTable.(*plan.RenameTable),
	}, nil
}
