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
)

// useEmptyDatabase replaces the global database with an empty one for the duration of the test.
func useEmptyDatabase(t *testing.T) {
	originalDatabase := globalDatabase
	originalLock := globalLock
	t.Cleanup(func() {
		globalDatabase = originalDatabase
		globalLock = originalLock
		publishRoleNames()
	})
	if globalLock == nil {
		globalLock = &sync.RWMutex{}
	}
	globalDatabase = newEmptyDatabase()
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
