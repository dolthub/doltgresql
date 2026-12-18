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
	"github.com/dolthub/dolt/go/libraries/doltcore/doltdb"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/plan"
	vitess "github.com/dolthub/vitess/go/vt/sqlparser"

	"github.com/dolthub/doltgresql/server/auth"
)

// AlterDefaultPrivileges handles the ALTER DEFAULT PRIVILEGES statement.
type AlterDefaultPrivileges struct {
	OwnerRoles  []string
	Schemas     []string
	ObjectType  auth.PrivilegeObject
	Privileges  []auth.Privilege
	Grantees    []string
	Grant       bool // false = REVOKE
	GrantOption bool
	Cascade     bool
}

var _ sql.ExecSourceRel = (*AlterDefaultPrivileges)(nil)
var _ vitess.Injectable = (*AlterDefaultPrivileges)(nil)

// Children implements the interface sql.ExecSourceRel.
func (n *AlterDefaultPrivileges) Children() []sql.Node {
	return nil
}

// IsReadOnly implements the interface sql.ExecSourceRel.
func (n *AlterDefaultPrivileges) IsReadOnly() bool {
	return false
}

// Resolved implements the interface sql.ExecSourceRel.
func (n *AlterDefaultPrivileges) Resolved() bool {
	return true
}

// RowIter implements the interface sql.ExecSourceRel.
func (n *AlterDefaultPrivileges) RowIter(ctx *sql.Context, _ sql.Row) (sql.RowIter, error) {
	if n.Cascade {
		return nil, errors.New("ALTER DEFAULT PRIVILEGES does not yet support CASCADE")
	}
	if err := checkSchemaTargets(ctx, n.Schemas); err != nil {
		return nil, err
	}
	var err error
	var rsc doltdb.ReplicationStatusController
	auth.LockWrite(func() {
		err = n.execute(ctx)
		if err != nil {
			return
		}
		err = auth.PersistChanges(ctx, &rsc)
	})
	if err != nil {
		return nil, err
	}
	auth.WaitForReplication(ctx, rsc)
	return sql.RowsToRowIter(), nil
}

// Schema implements the interface sql.ExecSourceRel.
func (n *AlterDefaultPrivileges) Schema(ctx *sql.Context) sql.Schema {
	return nil
}

// String implements the interface sql.ExecSourceRel.
func (n *AlterDefaultPrivileges) String() string {
	return "ALTER DEFAULT PRIVILEGES"
}

// WithChildren implements the interface sql.ExecSourceRel.
func (n *AlterDefaultPrivileges) WithChildren(ctx *sql.Context, children ...sql.Node) (sql.Node, error) {
	return plan.NillaryWithChildren(n, children...)
}

// WithResolvedChildren implements the interface vitess.Injectable.
func (n *AlterDefaultPrivileges) WithResolvedChildren(ctx context.Context, children []any) (any, error) {
	if len(children) != 0 {
		return nil, ErrVitessChildCount.New(0, len(children))
	}
	return n, nil
}

// execute performs the actual default privilege changes.
func (n *AlterDefaultPrivileges) execute(ctx *sql.Context) error {
	ownerRoles, err := n.resolveOwnerRoles(ctx)
	if err != nil {
		return err
	}

	granteeRoles := make([]auth.Role, len(n.Grantees))
	for i, name := range n.Grantees {
		role := auth.GetRole(name)
		if !role.IsValid() {
			return errors.Errorf(`role "%s" does not exist`, name)
		}
		granteeRoles[i] = role
	}

	schemas := n.Schemas
	// empty list means all schemas
	if len(schemas) == 0 {
		// TODO: get all schemas
		schemas = []string{""}
	}
	for _, ownerRole := range ownerRoles {
		for _, schema := range schemas {
			// As in Postgres, default privileges apply only to objects created in the current database
			key := auth.DefaultPrivilegeKey{
				OwnerRole:  ownerRole.ID(),
				Database:   ctx.GetCurrentDatabase(),
				Schema:     schema,
				ObjectType: n.ObjectType,
			}
			for _, granteeRole := range granteeRoles {
				for _, priv := range n.Privileges {
					grantedPrivilege := auth.GrantedPrivilege{
						Privilege: priv,
						GrantedBy: ownerRole.ID(),
					}
					if n.Grant {
						auth.AddDefaultPrivilege(key, granteeRole.ID(), grantedPrivilege, n.GrantOption)
					} else {
						auth.RemoveDefaultPrivilege(key, granteeRole.ID(), grantedPrivilege, n.GrantOption)
					}
				}
			}
		}
	}
	return nil
}

// resolveOwnerRoles returns the roles that own the default privileges being modified.
// When no roles are explicitly specified, the current session user is used.
func (n *AlterDefaultPrivileges) resolveOwnerRoles(ctx *sql.Context) ([]auth.Role, error) {
	// empty means current user
	if len(n.OwnerRoles) == 0 {
		role, err := auth.CurrentRoleLocked(ctx)
		if err != nil {
			return nil, err
		}
		return []auth.Role{role}, nil
	}
	roles := make([]auth.Role, len(n.OwnerRoles))
	for i, name := range n.OwnerRoles {
		role := auth.GetRole(name)
		if !role.IsValid() {
			return nil, errors.Errorf(`role "%s" does not exist`, name)
		}
		roles[i] = role
	}
	return roles, nil
}

// applyDefaultPrivilegesForNewObject applies the default privileges for an object that the current role just created,
// using |apply| to add the privileges for the given owner. The auth database is only persisted when |apply| reports
// that privileges were added, so that creating objects does not rewrite (and replicate) it unnecessarily.
func applyDefaultPrivilegesForNewObject(ctx *sql.Context, apply func(owner auth.RoleID) bool) error {
	var err error
	var rsc doltdb.ReplicationStatusController
	auth.LockWrite(func() {
		owner, roleErr := auth.CurrentRoleLocked(ctx)
		if roleErr != nil {
			// The object has already been created, and without a session role there is no owner whose default
			// privileges apply (such as for internal contexts), so there is nothing to do.
			return
		}
		if apply(owner.ID()) {
			err = auth.PersistChanges(ctx, &rsc)
		}
	})
	if err != nil {
		return err
	}
	auth.WaitForReplication(ctx, rsc)
	return nil
}
