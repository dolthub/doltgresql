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
	"sync"
	"testing"

	"github.com/dolthub/dolt/go/libraries/doltcore/doltdb"
	"github.com/stretchr/testify/require"

	"github.com/dolthub/doltgresql/utils"
)

// useEmptyDatabase replaces the global database with an empty one for the duration of the test.
func useEmptyDatabase(t *testing.T) {
	originalDatabase := globalDatabase
	originalLister := databaseLister
	originalLock := globalLock
	t.Cleanup(func() {
		globalDatabase = originalDatabase
		databaseLister = originalLister
		globalLock = originalLock
		publishRoleNames()
	})
	if globalLock == nil {
		globalLock = &sync.RWMutex{}
	}
	globalDatabase = newEmptyDatabase()
	databaseLister = nil
}

// writeV3PrivilegeMap writes a privilege map in the layout shared by every privilege collection in format 3.
func writeV3PrivilegeMap(writer *utils.Writer, privilege Privilege, grantedBy RoleID) {
	writer.Uint64(1)
	writer.String(string(privilege))
	writer.Uint32(1)
	writer.Uint64(uint64(grantedBy))
	writer.Bool(false)
}

// TestLegacyPrivilegesMigrateToEveryDatabase verifies that privileges read from a format 3 auth database, which had no
// database, grant nothing until they're migrated, after which they apply to every database that existed at the time.
func TestLegacyPrivilegesMigrateToEveryDatabase(t *testing.T) {
	useEmptyDatabase(t)
	admin := Role{Name: "admin", IsSuperUser: true, InheritPrivileges: true, id: 1}
	public := Role{Name: "public", InheritPrivileges: true, id: 2}
	user := Role{Name: "user", InheritPrivileges: true, CanLogin: true, id: 3}

	// Construct the format 3 layout independently of the current serializer
	writer := utils.NewWriter(1024)
	writer.Uint32(3)
	writer.Uint32(3)
	for _, role := range []Role{admin, public, user} {
		role.serialize(writer)
	}
	// Database privileges, with a name that differs from the database's by case and revision
	writer.Uint64(1)
	writer.Uint64(uint64(user.ID()))
	writer.String("Alpha/main")
	writeV3PrivilegeMap(writer, Privilege_CONNECT, admin.ID())
	// Schema privileges
	writer.Uint64(1)
	writer.Uint64(uint64(user.ID()))
	writer.String("public")
	writeV3PrivilegeMap(writer, Privilege_USAGE, admin.ID())
	// Table privileges
	writer.Uint64(1)
	writer.Uint64(uint64(user.ID()))
	writer.String("events")
	writer.String("public")
	writeV3PrivilegeMap(writer, Privilege_SELECT, admin.ID())
	// Sequence privileges
	writer.Uint64(1)
	writer.Uint64(uint64(user.ID()))
	writer.String("public")
	writer.String("seq")
	writeV3PrivilegeMap(writer, Privilege_USAGE, admin.ID())
	// Routine privileges
	writer.Uint64(1)
	writer.Uint64(uint64(user.ID()))
	writer.String("public")
	writer.String("fn")
	writer.String("")
	writeV3PrivilegeMap(writer, Privilege_EXECUTE, admin.ID())
	// Role membership
	writer.Uint64(0)
	// Default privileges
	writer.Uint64(1)
	writer.Uint64(uint64(admin.ID()))
	writer.String("")
	writer.Uint8(uint8(PrivilegeObject_TABLE))
	writer.Uint64(1)
	writer.Uint64(uint64(user.ID()))
	writeV3PrivilegeMap(writer, Privilege_SELECT, admin.ID())
	// Role settings
	writer.Uint64(0)

	require.NoError(t, globalDatabase.deserialize(writer.Data()))
	publishRoleNames()

	tableKey := func(database string) TablePrivilegeKey {
		return TablePrivilegeKey{Role: user.ID(), Database: database, Table: doltdb.TableName{Name: "events", Schema: "public"}}
	}
	schemaKey := func(database string) SchemaPrivilegeKey {
		return SchemaPrivilegeKey{Role: user.ID(), Database: database, Schema: "public"}
	}
	sequenceKey := func(database string) SequencePrivilegeKey {
		return SequencePrivilegeKey{Role: user.ID(), Database: database, Schema: "public", Name: "seq"}
	}
	routineKey := func(database string) RoutinePrivilegeKey {
		return RoutinePrivilegeKey{Role: user.ID(), Database: database, Schema: "public", Name: "fn"}
	}
	// The database privilege is normalized on load, so it no longer depends on the case or revision it was granted with
	require.True(t, HasDatabasePrivilege(DatabasePrivilegeKey{Role: user.ID(), Name: "alpha"}, Privilege_CONNECT))
	require.True(t, HasDatabasePrivilege(DatabasePrivilegeKey{Role: user.ID(), Name: "ALPHA/other"}, Privilege_CONNECT))
	// Legacy privileges grant nothing until they're migrated, including for lookups without a database
	for _, database := range []string{"alpha", "beta", ""} {
		require.False(t, HasTablePrivilege(tableKey(database), Privilege_SELECT), database)
		require.False(t, HasSchemaPrivilege(schemaKey(database), Privilege_USAGE), database)
		require.False(t, HasSequencePrivilege(sequenceKey(database), Privilege_USAGE), database)
		require.False(t, HasRoutinePrivilege(routineKey(database), Privilege_EXECUTE), database)
	}
	require.False(t, ApplyDefaultPrivilegesForNewTable(admin.ID(), "alpha", "public", "new_table"))

	// Legacy privileges are kept as they are when written in the current format, so that a later migration finds them
	loaded := newEmptyDatabase()
	require.NoError(t, loaded.deserialize(globalDatabase.serialize()))
	globalDatabase = loaded

	databaseLister = func() ([]string, error) {
		return []string{"alpha", "Beta"}, nil
	}
	migrated, err := MigrateLegacyPrivileges()
	require.NoError(t, err)
	require.Equal(t, 5, migrated)
	// Migration is idempotent
	migrated, err = MigrateLegacyPrivileges()
	require.NoError(t, err)
	require.Equal(t, 0, migrated)

	// Migrated privileges survive a round trip through the current format
	loaded = newEmptyDatabase()
	require.NoError(t, loaded.deserialize(globalDatabase.serialize()))
	globalDatabase = loaded

	for _, database := range []string{"alpha", "beta", "BETA/main"} {
		require.True(t, HasTablePrivilege(tableKey(database), Privilege_SELECT), database)
		require.True(t, HasSchemaPrivilege(schemaKey(database), Privilege_USAGE), database)
		require.True(t, HasSequencePrivilege(sequenceKey(database), Privilege_USAGE), database)
		require.True(t, HasRoutinePrivilege(routineKey(database), Privilege_EXECUTE), database)
	}
	// Databases that did not exist when the privileges were migrated do not receive them
	require.False(t, HasTablePrivilege(tableKey("gamma"), Privilege_SELECT))
	require.False(t, HasSchemaPrivilege(schemaKey("gamma"), Privilege_USAGE))
	require.False(t, HasSequencePrivilege(sequenceKey("gamma"), Privilege_USAGE))
	require.False(t, HasRoutinePrivilege(routineKey("gamma"), Privilege_EXECUTE))

	require.True(t, ApplyDefaultPrivilegesForNewTable(admin.ID(), "beta", "public", "new_table"))
	require.True(t, HasTablePrivilege(TablePrivilegeKey{Role: user.ID(), Database: "beta", Table: doltdb.TableName{Name: "new_table", Schema: "public"}}, Privilege_SELECT))
	require.False(t, HasTablePrivilege(TablePrivilegeKey{Role: user.ID(), Database: "alpha", Table: doltdb.TableName{Name: "new_table", Schema: "public"}}, Privilege_SELECT))
	require.False(t, ApplyDefaultPrivilegesForNewTable(admin.ID(), "gamma", "public", "new_table"))
}

// TestPrivilegesAreScopedToTheirDatabase verifies that granting and revoking privileges on an object in one database
// does not affect an object with the same name in another database.
func TestPrivilegesAreScopedToTheirDatabase(t *testing.T) {
	useEmptyDatabase(t)
	admin := Role{Name: "admin", IsSuperUser: true, InheritPrivileges: true, id: 1}
	user := Role{Name: "user", InheritPrivileges: true, id: 2}
	SetRole(admin)
	SetRole(user)
	grant := GrantedPrivilege{Privilege: Privilege_SELECT, GrantedBy: admin.ID()}
	table := doltdb.TableName{Name: "events", Schema: "public"}

	AddTablePrivilege(TablePrivilegeKey{Role: user.ID(), Database: "alpha", Table: table}, grant, false)
	require.True(t, HasTablePrivilege(TablePrivilegeKey{Role: user.ID(), Database: "alpha", Table: table}, Privilege_SELECT))
	require.True(t, HasTablePrivilege(TablePrivilegeKey{Role: user.ID(), Database: "Alpha/feature", Table: table}, Privilege_SELECT))
	require.False(t, HasTablePrivilege(TablePrivilegeKey{Role: user.ID(), Database: "beta", Table: table}, Privilege_SELECT))

	// Privileges on all tables in a schema are also scoped to the database
	AddTablePrivilege(TablePrivilegeKey{Role: user.ID(), Database: "alpha", Table: doltdb.TableName{Schema: "data"}}, grant, false)
	require.True(t, HasTablePrivilege(TablePrivilegeKey{Role: user.ID(), Database: "alpha", Table: doltdb.TableName{Name: "t", Schema: "data"}}, Privilege_SELECT))
	require.False(t, HasTablePrivilege(TablePrivilegeKey{Role: user.ID(), Database: "beta", Table: doltdb.TableName{Name: "t", Schema: "data"}}, Privilege_SELECT))

	// Revoking in another database leaves the privilege in place
	AddTablePrivilege(TablePrivilegeKey{Role: user.ID(), Database: "beta", Table: table}, grant, false)
	RemoveTablePrivilege(TablePrivilegeKey{Role: user.ID(), Database: "beta", Table: table}, grant, false)
	require.True(t, HasTablePrivilege(TablePrivilegeKey{Role: user.ID(), Database: "alpha", Table: table}, Privilege_SELECT))
	require.False(t, HasTablePrivilege(TablePrivilegeKey{Role: user.ID(), Database: "beta", Table: table}, Privilege_SELECT))

	// Dropping a database removes the privileges on its objects, but not on those of other databases
	AddSchemaPrivilege(SchemaPrivilegeKey{Role: user.ID(), Database: "alpha", Schema: "public"}, GrantedPrivilege{Privilege: Privilege_USAGE, GrantedBy: admin.ID()}, false)
	AddTablePrivilege(TablePrivilegeKey{Role: user.ID(), Database: "beta", Table: table}, grant, false)
	RemoveDatabasePrivileges("ALPHA")
	require.False(t, HasTablePrivilege(TablePrivilegeKey{Role: user.ID(), Database: "alpha", Table: table}, Privilege_SELECT))
	require.False(t, HasSchemaPrivilege(SchemaPrivilegeKey{Role: user.ID(), Database: "alpha", Schema: "public"}, Privilege_USAGE))
	require.True(t, HasTablePrivilege(TablePrivilegeKey{Role: user.ID(), Database: "beta", Table: table}, Privilege_SELECT))
}

// TestDatabaseDefaultPrivileges verifies that PUBLIC holds CONNECT and TEMPORARY on a database until GRANT or REVOKE
// makes the database's privileges explicit, after which the default privileges may be revoked.
func TestDatabaseDefaultPrivileges(t *testing.T) {
	useEmptyDatabase(t)
	admin := Role{Name: "admin", IsSuperUser: true, InheritPrivileges: true, id: 1}
	public := Role{Name: "public", InheritPrivileges: true, id: 2}
	user := Role{Name: "user", InheritPrivileges: true, id: 3}
	SetRole(admin)
	SetRole(public)
	SetRole(user)

	for _, database := range []string{"alpha", "beta"} {
		require.True(t, HasDatabasePrivilege(DatabasePrivilegeKey{Role: public.ID(), Name: database}, Privilege_CONNECT))
		require.True(t, HasDatabasePrivilege(DatabasePrivilegeKey{Role: public.ID(), Name: database}, Privilege_TEMPORARY))
		require.False(t, HasDatabasePrivilege(DatabasePrivilegeKey{Role: public.ID(), Name: database}, Privilege_CREATE))
		// Only PUBLIC has the default privileges
		require.False(t, HasDatabasePrivilege(DatabasePrivilegeKey{Role: user.ID(), Name: database}, Privilege_CONNECT))
	}

	// REVOKE CONNECT ON DATABASE alpha FROM PUBLIC
	InitializeDatabaseACL("Alpha", admin.ID())
	RemoveDatabasePrivilege(DatabasePrivilegeKey{Role: public.ID(), Name: "alpha"}, GrantedPrivilege{Privilege: Privilege_CONNECT, GrantedBy: admin.ID()}, false)
	require.False(t, HasDatabasePrivilege(DatabasePrivilegeKey{Role: public.ID(), Name: "alpha"}, Privilege_CONNECT))
	require.False(t, HasDatabasePrivilege(DatabasePrivilegeKey{Role: public.ID(), Name: "alpha/main"}, Privilege_CONNECT))
	require.True(t, HasDatabasePrivilege(DatabasePrivilegeKey{Role: public.ID(), Name: "alpha"}, Privilege_TEMPORARY))
	require.True(t, HasDatabasePrivilege(DatabasePrivilegeKey{Role: public.ID(), Name: "beta"}, Privilege_CONNECT))

	// Initializing again keeps the revocation
	InitializeDatabaseACL("alpha", admin.ID())
	require.False(t, HasDatabasePrivilege(DatabasePrivilegeKey{Role: public.ID(), Name: "alpha"}, Privilege_CONNECT))

	// The explicit privileges survive a round trip
	loaded := newEmptyDatabase()
	require.NoError(t, loaded.deserialize(globalDatabase.serialize()))
	globalDatabase = loaded
	require.False(t, HasDatabasePrivilege(DatabasePrivilegeKey{Role: public.ID(), Name: "alpha"}, Privilege_CONNECT))
	require.True(t, HasDatabasePrivilege(DatabasePrivilegeKey{Role: public.ID(), Name: "alpha"}, Privilege_TEMPORARY))
	require.True(t, HasDatabasePrivilege(DatabasePrivilegeKey{Role: public.ID(), Name: "beta"}, Privilege_CONNECT))

	// Dropping the database restores the default privileges for a new database with the same name
	RemoveDatabasePrivileges("alpha")
	require.True(t, HasDatabasePrivilege(DatabasePrivilegeKey{Role: public.ID(), Name: "alpha"}, Privilege_CONNECT))
}
