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

package auth

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestBuiltInRoleNameCollision verifies that loading an auth database written before pg_signal_backend was a built-in
// role, containing an ordinary role of that name, does not let that role's members acquire the built-in role's
// privileges.
func TestBuiltInRoleNameCollision(t *testing.T) {
	originalDatabase := globalDatabase
	t.Cleanup(func() {
		globalDatabase = originalDatabase
		publishRoleNames()
	})
	globalDatabase = newEmptyDatabase()

	impostor := Role{Name: PgSignalBackendRoleName, InheritPrivileges: true, id: 1}
	member := Role{Name: "member", InheritPrivileges: true, CanLogin: true, id: 2}
	taken := Role{Name: "renamed_" + PgSignalBackendRoleName, InheritPrivileges: true, id: 3}
	SetRole(impostor)
	SetRole(member)
	SetRole(taken)
	AddMemberToGroup(member.ID(), impostor.ID(), false, member.ID())

	loaded := newEmptyDatabase()
	require.NoError(t, loaded.deserialize(globalDatabase.serialize()))
	require.True(t, loaded.ensureBuiltInRoles())
	globalDatabase = loaded

	builtIn, ok := LookupRole(PgSignalBackendRoleName)
	require.True(t, ok)
	require.Equal(t, PgSignalBackendRoleID, builtIn.ID())
	require.False(t, builtIn.CanLogin)
	require.False(t, InheritsPrivileges(member.ID(), PgSignalBackendRoleID))

	// The colliding role keeps its ID and memberships under a name that is not otherwise in use
	renamed, ok := LookupRoleByID(impostor.ID())
	require.True(t, ok)
	require.Equal(t, "renamed_"+PgSignalBackendRoleName+"_1", renamed.Name)
	require.True(t, InheritsPrivileges(member.ID(), impostor.ID()))
	require.Equal(t, taken.Name, GetRoleName(taken.ID()))

	// Once the built-in role exists, loading is stable
	reloaded := newEmptyDatabase()
	require.NoError(t, reloaded.deserialize(loaded.serialize()))
	require.False(t, reloaded.ensureBuiltInRoles())
	require.Equal(t, PgSignalBackendRoleID, reloaded.rolesByName[PgSignalBackendRoleName])
	require.Equal(t, renamed.Name, reloaded.rolesByID[impostor.ID()].Name)

	// Built-in role IDs do not advance the counter for ordinary role IDs
	require.Less(t, userIDCounter.Load(), uint64(builtInRoleIDBase))
}

// TestBuiltInRolesInNewDatabase verifies that a new auth database contains the built-in roles.
func TestBuiltInRolesInNewDatabase(t *testing.T) {
	originalDatabase := globalDatabase
	t.Cleanup(func() {
		globalDatabase = originalDatabase
		publishRoleNames()
	})
	globalDatabase = newEmptyDatabase()
	dbInitDefault()
	require.Equal(t, PgSignalBackendRoleID, globalDatabase.rolesByName[PgSignalBackendRoleName])
	require.False(t, globalDatabase.ensureBuiltInRoles())
}
