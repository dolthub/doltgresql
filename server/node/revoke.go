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

	"github.com/cockroachdb/errors"
	"github.com/dolthub/dolt/go/libraries/doltcore/doltdb"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/plan"
	vitess "github.com/dolthub/vitess/go/vt/sqlparser"

	"github.com/dolthub/doltgresql/server/auth"
)

// Revoke handles all of the REVOKE statements.
type Revoke struct {
	RevokeTable    *RevokeTable
	RevokeSchema   *RevokeSchema
	RevokeDatabase *RevokeDatabase
	RevokeSequence *RevokeSequence
	RevokeRoutine  *RevokeRoutine
	RevokeRole     *RevokeRole
	FromRoles      []string
	GrantedBy      string
	GrantOptionFor bool // This is "ADMIN OPTION FOR" for RevokeRole only
	Cascade        bool // When false, represents RESTRICT
}

// RevokeTable specifically handles the REVOKE ... ON TABLE statement.
type RevokeTable struct {
	Privileges []auth.Privilege
	Tables     []PrivilegeTarget
}

// RevokeSchema specifically handles the REVOKE ... ON SCHEMA statement.
type RevokeSchema struct {
	Privileges []auth.Privilege
	Schemas    []string
}

// RevokeDatabase specifically handles the REVOKE ... ON DATABASE statement.
type RevokeDatabase struct {
	Privileges []auth.Privilege
	Databases  []string
}

// RevokeSequence specifically handles the REVOKE ... ON SEQUENCE statement.
type RevokeSequence struct {
	Privileges []auth.Privilege
	Sequences  []PrivilegeTarget
}

// RevokeRoutine specifically handles the REVOKE ... ON FUNCTION/PROCEDURE/ROUTINE statement.
type RevokeRoutine struct {
	Privileges []auth.Privilege
	Routines   []PrivilegeTarget
	Kind       RoutineKind
}

// RevokeRole specifically handles the REVOKE <roles> FROM <roles> statement.
type RevokeRole struct {
	Groups []string
}

var _ sql.ExecSourceRel = (*Revoke)(nil)
var _ vitess.Injectable = (*Revoke)(nil)

// Children implements the interface sql.ExecSourceRel.
func (r *Revoke) Children() []sql.Node {
	return nil
}

// IsReadOnly implements the interface sql.ExecSourceRel.
func (r *Revoke) IsReadOnly() bool {
	return false
}

// Resolved implements the interface sql.ExecSourceRel.
func (r *Revoke) Resolved() bool {
	return true
}

// RowIter implements the interface sql.ExecSourceRel.
func (r *Revoke) RowIter(ctx *sql.Context, _ sql.Row) (sql.RowIter, error) {
	if r.Cascade {
		return nil, errors.New("REVOKE does not yet support CASCADE")
	}

	// Targets are resolved before any roles, so that a missing object is reported before a missing role
	resolved, err := r.withResolvedTargets(ctx)
	if err != nil {
		return nil, err
	}
	var rsc doltdb.ReplicationStatusController
	auth.LockWrite(func() {
		switch {
		case resolved.RevokeTable != nil:
			if err = resolved.revokeTable(ctx); err != nil {
				return
			}
		case resolved.RevokeSchema != nil:
			if err = resolved.revokeSchema(ctx); err != nil {
				return
			}
		case resolved.RevokeDatabase != nil:
			if err = resolved.revokeDatabase(ctx); err != nil {
				return
			}
		case resolved.RevokeSequence != nil:
			if err = resolved.revokeSequence(ctx); err != nil {
				return
			}
		case resolved.RevokeRoutine != nil:
			if err = resolved.revokeRoutine(ctx); err != nil {
				return
			}
		case resolved.RevokeRole != nil:
			if err = resolved.revokeRole(ctx); err != nil {
				return
			}
		default:
			err = errors.Errorf("REVOKE statement is not yet supported")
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
func (r *Revoke) Schema(ctx *sql.Context) sql.Schema {
	return nil
}

// String implements the interface sql.ExecSourceRel.
func (r *Revoke) String() string {
	switch {
	case r.RevokeTable != nil:
		return "REVOKE TABLE"
	default:
		return "REVOKE"
	}
}

// WithChildren implements the interface sql.ExecSourceRel.
func (r *Revoke) WithChildren(ctx *sql.Context, children ...sql.Node) (sql.Node, error) {
	return plan.NillaryWithChildren(r, children...)
}

// WithResolvedChildren implements the interface vitess.Injectable.
func (r *Revoke) WithResolvedChildren(ctx context.Context, children []any) (any, error) {
	if len(children) != 0 {
		return nil, ErrVitessChildCount.New(0, len(children))
	}
	return r, nil
}

// withResolvedTargets returns a copy of this Revoke whose tables, sequences, and routines are resolved to the schemas
// they live in. Returns an error if any target does not exist, or if a target is in another database.
func (r *Revoke) withResolvedTargets(ctx *sql.Context) (*Revoke, error) {
	resolved := *r
	var err error
	switch {
	case r.RevokeTable != nil:
		revokeTable := *r.RevokeTable
		if revokeTable.Tables, err = resolveTableTargets(ctx, r.RevokeTable.Tables); err != nil {
			return nil, err
		}
		resolved.RevokeTable = &revokeTable
	case r.RevokeSchema != nil:
		if err = checkSchemaTargets(ctx, r.RevokeSchema.Schemas); err != nil {
			return nil, err
		}
	case r.RevokeDatabase != nil:
		if err = checkDatabaseTargets(ctx, r.RevokeDatabase.Databases); err != nil {
			return nil, err
		}
	case r.RevokeSequence != nil:
		revokeSequence := *r.RevokeSequence
		if revokeSequence.Sequences, err = resolveSequenceTargets(ctx, r.RevokeSequence.Sequences); err != nil {
			return nil, err
		}
		resolved.RevokeSequence = &revokeSequence
	case r.RevokeRoutine != nil:
		revokeRoutine := *r.RevokeRoutine
		if revokeRoutine.Routines, err = resolveRoutineTargets(ctx, r.RevokeRoutine.Kind, r.RevokeRoutine.Routines); err != nil {
			return nil, err
		}
		resolved.RevokeRoutine = &revokeRoutine
	}
	return &resolved, nil
}

// common handles the initial logic for each REVOKE statement. `roles` are the `FromRoles`. `userRole` is the role of
// the session's selected user. `grantedByID` is the `GrantedBy` user if specified (or `userRole` if not).
func (r *Revoke) common(ctx *sql.Context) (roles []auth.Role, userRole auth.Role, grantedByID auth.RoleID, err error) {
	roles = make([]auth.Role, len(r.FromRoles))
	// First we'll verify that all of the roles exist
	for i, roleName := range r.FromRoles {
		roles[i] = auth.GetRole(roleName)
		if !roles[i].IsValid() {
			return nil, auth.Role{}, 0, errors.Errorf(`role "%s" does not exist`, roleName)
		}
	}
	// Then we'll check that the role that is revoking the privileges exists
	userRole, err = auth.CurrentRoleLocked(ctx)
	if err != nil {
		return nil, auth.Role{}, 0, err
	}
	if len(r.GrantedBy) != 0 {
		grantedByRole := auth.GetRole(r.GrantedBy)
		if !grantedByRole.IsValid() {
			return nil, auth.Role{}, 0, errors.Errorf(`role "%s" does not exist`, r.GrantedBy)
		}
		if !auth.CanSetRole(userRole.ID(), grantedByRole.ID()) {
			// TODO: grab the actual error message
			return nil, auth.Role{}, 0, errors.Errorf(`role "%s" does not have permission to revoke this privilege`, userRole.Name)
		}
		grantedByID = grantedByRole.ID()
	} else {
		grantedByID = userRole.ID()
	}
	return roles, userRole, grantedByID, nil
}

// revokeTable handles *RevokeTable from within RowIter.
func (r *Revoke) revokeTable(ctx *sql.Context) error {
	roles, userRole, grantedByID, err := r.common(ctx)
	if err != nil {
		return err
	}
	// Targets are resolved in the current database, as cross-database targets are rejected
	database := ctx.GetCurrentDatabase()
	for _, role := range roles {
		for _, table := range r.RevokeTable.Tables {
			schemaName := table.Schema
			key := auth.TablePrivilegeKey{
				Role:     userRole.ID(),
				Database: database,
				Table:    doltdb.TableName{Name: table.Name, Schema: schemaName},
			}
			for _, privilege := range r.RevokeTable.Privileges {
				if id := auth.HasTablePrivilegeGrantOption(key, privilege); !id.IsValid() {
					// TODO: grab the actual error message
					return errors.Errorf(`role "%s" does not have permission to revoke this privilege`, userRole.Name)
				}
				auth.RemoveTablePrivilege(auth.TablePrivilegeKey{
					Role:     role.ID(),
					Database: database,
					Table:    doltdb.TableName{Name: table.Name, Schema: schemaName},
				}, auth.GrantedPrivilege{
					Privilege: privilege,
					GrantedBy: grantedByID,
				}, r.GrantOptionFor)
			}
		}
	}
	return nil
}

// revokeSchema handles *RevokeSchema from within RowIter.
func (r *Revoke) revokeSchema(ctx *sql.Context) error {
	roles, userRole, grantedByID, err := r.common(ctx)
	if err != nil {
		return err
	}
	// Targets are resolved in the current database, as cross-database targets are rejected
	database := ctx.GetCurrentDatabase()
	for _, role := range roles {
		for _, schema := range r.RevokeSchema.Schemas {
			key := auth.SchemaPrivilegeKey{
				Role:     userRole.ID(),
				Database: database,
				Schema:   schema,
			}
			for _, privilege := range r.RevokeSchema.Privileges {
				if id := auth.HasSchemaPrivilegeGrantOption(key, privilege); !id.IsValid() {
					// TODO: grab the actual error message
					return errors.Errorf(`role "%s" does not have permission to revoke this privilege`, userRole.Name)
				}
				auth.RemoveSchemaPrivilege(auth.SchemaPrivilegeKey{
					Role:     role.ID(),
					Database: database,
					Schema:   schema,
				}, auth.GrantedPrivilege{
					Privilege: privilege,
					GrantedBy: grantedByID,
				}, r.GrantOptionFor)
			}
		}
	}
	return nil
}

// revokeDatabase handles *RevokeDatabase from within RowIter.
func (r *Revoke) revokeDatabase(ctx *sql.Context) error {
	roles, userRole, grantedByID, err := r.common(ctx)
	if err != nil {
		return err
	}
	for _, role := range roles {
		for _, databases := range r.RevokeDatabase.Databases {
			key := auth.DatabasePrivilegeKey{
				Role: userRole.ID(),
				Name: databases,
			}
			for _, privilege := range r.RevokeDatabase.Privileges {
				if id := auth.HasDatabasePrivilegeGrantOption(key, privilege); !id.IsValid() {
					// TODO: grab the actual error message
					return errors.Errorf(`role "%s" does not have permission to revoke this privilege`, userRole.Name)
				}
				// The default privileges become explicit, so that a default privilege (such as CONNECT for PUBLIC)
				// may be revoked
				auth.InitializeDatabaseACL(databases, grantedByID)
				auth.RemoveDatabasePrivilege(auth.DatabasePrivilegeKey{
					Role: role.ID(),
					Name: databases,
				}, auth.GrantedPrivilege{
					Privilege: privilege,
					GrantedBy: grantedByID,
				}, r.GrantOptionFor)
			}
		}
	}
	return nil
}

// revokeSequence handles *RevokeSequence from within RowIter.
func (r *Revoke) revokeSequence(ctx *sql.Context) error {
	roles, userRole, grantedByID, err := r.common(ctx)
	if err != nil {
		return err
	}
	// Targets are resolved in the current database, as cross-database targets are rejected
	database := ctx.GetCurrentDatabase()
	for _, role := range roles {
		for _, seq := range r.RevokeSequence.Sequences {
			schemaName := seq.Schema
			key := auth.SequencePrivilegeKey{
				Role:     userRole.ID(),
				Database: database,
				Schema:   schemaName,
				Name:     seq.Name,
			}
			for _, privilege := range r.RevokeSequence.Privileges {
				if id := auth.HasSequencePrivilegeGrantOption(key, privilege); !id.IsValid() {
					// TODO: grab the actual error message
					return errors.Errorf(`role "%s" does not have permission to revoke this privilege`, userRole.Name)
				}
				auth.RemoveSequencePrivilege(auth.SequencePrivilegeKey{
					Role:     role.ID(),
					Database: database,
					Schema:   schemaName,
					Name:     seq.Name,
				}, auth.GrantedPrivilege{
					Privilege: privilege,
					GrantedBy: grantedByID,
				}, r.GrantOptionFor)
			}
		}
	}
	return nil
}

// revokeRoutine handles *RevokeRoutine from within RowIter.
func (r *Revoke) revokeRoutine(ctx *sql.Context) error {
	roles, userRole, grantedByID, err := r.common(ctx)
	if err != nil {
		return err
	}
	// Targets are resolved in the current database, as cross-database targets are rejected
	database := ctx.GetCurrentDatabase()
	for _, role := range roles {
		for _, routine := range r.RevokeRoutine.Routines {
			schemaName := routine.Schema
			key := auth.RoutinePrivilegeKey{
				Role:     userRole.ID(),
				Database: database,
				Schema:   schemaName,
				Name:     routine.Name,
				ArgTypes: routine.ArgTypes,
			}
			for _, privilege := range r.RevokeRoutine.Privileges {
				if id := auth.HasRoutinePrivilegeGrantOption(key, privilege); !id.IsValid() {
					// TODO: grab the actual error message
					return errors.Errorf(`role "%s" does not have permission to revoke this privilege`, userRole.Name)
				}
				auth.RemoveRoutinePrivilege(auth.RoutinePrivilegeKey{
					Role:     role.ID(),
					Database: database,
					Schema:   schemaName,
					Name:     routine.Name,
					ArgTypes: routine.ArgTypes,
				}, auth.GrantedPrivilege{
					Privilege: privilege,
					GrantedBy: grantedByID,
				}, r.GrantOptionFor)
			}
		}
	}
	return nil
}

// revokeRole handles *RevokeRole from within RowIter.
func (r *Revoke) revokeRole(ctx *sql.Context) error {
	members, userRole, _, err := r.common(ctx)
	if err != nil {
		return err
	}
	groups := make([]auth.Role, len(r.RevokeRole.Groups))
	for i, groupName := range r.RevokeRole.Groups {
		groups[i] = auth.GetRole(groupName)
		if !groups[i].IsValid() {
			return errors.Errorf(`role "%s" does not exist`, groupName)
		}
	}
	for _, member := range members {
		for _, group := range groups {
			if !auth.CanAdministerRole(userRole.ID(), group.ID()) {
				// TODO: grab the actual error message
				return errors.Errorf(`role "%s" does not have permission to revoke role "%s"`, userRole.Name, group.Name)
			}
			auth.RemoveMemberFromGroup(member.ID(), group.ID(), r.GrantOptionFor)
		}
	}
	return nil
}
