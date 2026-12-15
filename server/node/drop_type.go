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

package node

import (
	"context"
	"fmt"
	"strings"

	"github.com/cockroachdb/errors"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/plan"
	vitess "github.com/dolthub/vitess/go/vt/sqlparser"

	"github.com/dolthub/doltgresql/core"
	"github.com/dolthub/doltgresql/core/id"
	"github.com/dolthub/doltgresql/core/typecollection"
	"github.com/dolthub/doltgresql/server/auth"
	"github.com/dolthub/doltgresql/server/types"
)

// DropType handles the DROP TYPE statement.
type DropType struct {
	database string
	schName  string
	typName  string
	ifExists bool
	cascade  bool
}

var _ sql.ExecSourceRel = (*DropType)(nil)
var _ vitess.Injectable = (*DropType)(nil)

// NewDropType returns a new *DropType.
func NewDropType(ifExists bool, db, sch, typ string, cascade bool) *DropType {
	return &DropType{
		database: db,
		schName:  sch,
		typName:  typ,
		ifExists: ifExists,
		cascade:  cascade,
	}
}

// Children implements the interface sql.ExecSourceRel.
func (c *DropType) Children() []sql.Node {
	return nil
}

// IsReadOnly implements the interface sql.ExecSourceRel.
func (c *DropType) IsReadOnly() bool {
	return false
}

// Resolved implements the interface sql.ExecSourceRel.
func (c *DropType) Resolved() bool {
	return true
}

// RowIter implements the interface sql.ExecSourceRel.
func (c *DropType) RowIter(ctx *sql.Context, r sql.Row) (sql.RowIter, error) {
	if err := core.CheckBranchWriteAccess(ctx, ""); err != nil {
		return nil, err
	}
	var roleErr error
	auth.LockRead(func() {
		_, roleErr = auth.CurrentRoleLocked(ctx)
	})
	if roleErr != nil {
		return nil, roleErr
	}

	currentDb := ctx.GetCurrentDatabase()
	if len(c.database) > 0 && c.database != currentDb {
		return nil, errors.Errorf("DROP TYPE is currently only supported for the current database")
	}
	schema, err := core.GetSchemaName(ctx, nil, c.schName)
	if err != nil {
		return nil, err
	}
	collection, err := core.GetTypesCollectionFromContext(ctx, "")
	if err != nil {
		return nil, err
	}
	typeID := id.NewType(schema, c.typName)
	typ, err := collection.GetType(ctx, typeID)
	if err != nil {
		return nil, err
	}
	if typ == nil {
		if c.ifExists {
			// TODO: issue a notice
			return sql.RowsToRowIter(), nil
		} else {
			return nil, types.ErrTypeDoesNotExist.New(c.typName)
		}
	}
	if c.cascade {
		// TODO: handle cascade
		return nil, errors.Errorf(`cascading type drops are not yet supported`)
	}

	if _, ok := types.IDToBuiltInDoltgresType[typ.ID]; ok {
		return nil, types.ErrCannotDropSystemType.New(typ.String())
	}

	// TODO: use .IsArrayType() when we support OIDs, so Elem OID isn't 0
	if typ.TypCategory == types.TypeCategory_ArrayTypes {
		// TODO: get the base type name
		//  add HINT:  You can drop type ___ instead. (base type)
		arrTypeName := typ.String()
		return nil, types.ErrCannotDropArrayType.New(arrTypeName, strings.TrimSuffix(arrTypeName, "[]"))
	}

	// iterate on all table columns to check if this type is currently used.
	db, err := core.GetSqlDatabaseFromContext(ctx, "")
	if err != nil {
		return nil, err
	}
	tableNames, err := db.GetTableNames(ctx)
	if err != nil {
		return nil, err
	}
	for _, tableName := range tableNames {
		t, ok, err := db.GetTableInsensitive(ctx, tableName)
		if err != nil {
			return nil, err
		}
		if ok {
			for _, col := range t.Schema(ctx) {
				if dt, isDoltgresType := col.Type.(*types.DoltgresType); isDoltgresType {
					if dt.Name() == typ.Name() {
						// TODO: issue a detail (list of all columns and tables that uses this type)
						//  and a hint (when we support CASCADE)
						return nil, errors.Errorf(`cannot drop type %s because other objects depend on it - column %s of table %s depends on type %s'`, c.typName, col.Name, t.Name(), c.typName)
					}
				}
			}
		}
	}

	if err = checkTypeDependents(ctx, collection, typ.ID); err != nil {
		return nil, err
	}

	if err = collection.DropType(ctx, typeID); err != nil {
		return nil, err
	}

	// undefined/shell type doesn't create array type.
	if typ.IsDefined {
		arrayTypeName := fmt.Sprintf(`_%s`, c.typName)
		arrayID := id.NewType(schema, arrayTypeName)
		if err = collection.DropType(ctx, arrayID); err != nil {
			return nil, err
		}
	}

	return sql.RowsToRowIter(), nil
}

// Schema implements the interface sql.ExecSourceRel.
func (c *DropType) Schema(ctx *sql.Context) sql.Schema {
	return nil
}

// String implements the interface sql.ExecSourceRel.
func (c *DropType) String() string {
	return "DROP TYPE"
}

// WithChildren implements the interface sql.ExecSourceRel.
func (c *DropType) WithChildren(ctx *sql.Context, children ...sql.Node) (sql.Node, error) {
	return plan.NillaryWithChildren(c, children...)
}

// WithResolvedChildren implements the interface vitess.Injectable.
func (c *DropType) WithResolvedChildren(ctx context.Context, children []any) (any, error) {
	if len(children) != 0 {
		return nil, ErrVitessChildCount.New(0, len(children))
	}
	return c, nil
}

// checkTypeDependents returns an error if any other type in the collection depends on the type with the given ID. A type
// depends on the target if it is a domain over the target (or over the target's array type), or a composite type with
// an attribute of the target type (or its array type). The target's own array type is not considered a dependent, as it
// is dropped alongside the target.
func checkTypeDependents(ctx *sql.Context, collection *typecollection.TypeCollection, target id.Type) error {
	refersToTarget := func(t *types.DoltgresType) bool {
		if t == nil {
			return false
		}
		return t.ID == target || (t.Elem != nil && t.Elem.ID == target)
	}
	var dependent *types.DoltgresType
	err := collection.IterateTypes(ctx, func(t *types.DoltgresType) (stop bool, err error) {
		if t.ID == target {
			return false, nil
		}
		if t.TypType == types.TypeType_Domain && refersToTarget(t.BaseTypeType) {
			dependent = t
			return true, nil
		}
		for _, attr := range t.CompositeAttrs {
			if refersToTarget(attr.Type) {
				dependent = t
				return true, nil
			}
		}
		return false, nil
	})
	if err != nil {
		return err
	}
	if dependent != nil {
		// TODO: list all dependent objects in a DETAIL, and add a HINT once CASCADE is supported
		return errors.Errorf(`cannot drop type %s because other objects depend on it - type %s depends on type %s`,
			target.TypeName(), dependent.ID.TypeName(), target.TypeName())
	}
	return nil
}
