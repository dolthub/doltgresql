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
	"fmt"
	"strings"

	"github.com/sirupsen/logrus"
)

// builtInRoleIDBase is the start of the RoleID range reserved for built-in roles. IDs for ordinary roles are assigned
// sequentially from 1, so they never reach this range, and built-in roles therefore have the same ID in every auth
// database. Privilege checks that depend on a built-in role must use its ID, since its name is not unique over time.
const builtInRoleIDBase RoleID = 1 << 62

// PgSignalBackendRoleID is the ID of the built-in pg_signal_backend role, whose members may cancel queries and
// terminate the backends of other non-superuser roles. The offset matches the role's OID in Postgres.
const PgSignalBackendRoleID = builtInRoleIDBase + 4200

// PgSignalBackendRoleName is the name of the built-in pg_signal_backend role.
const PgSignalBackendRoleName = "pg_signal_backend"

// builtInRoles contains the predefined roles that exist in every auth database.
var builtInRoles = []struct {
	id   RoleID
	name string
}{
	{PgSignalBackendRoleID, PgSignalBackendRoleName},
}

// IsBuiltInRoleID returns whether the given ID belongs to a built-in role.
func IsBuiltInRoleID(id RoleID) bool {
	return id >= builtInRoleIDBase
}

// IsReservedRoleName returns whether the given name is reserved for built-in roles, and so may not be used for new
// roles. As in Postgres, this is every name that begins with "pg_".
func IsReservedRoleName(name string) bool {
	return strings.HasPrefix(name, "pg_")
}

// ensureBuiltInRoles adds any built-in role that is missing from the database. An auth database created before a
// built-in role existed may contain an ordinary role with the same name. Such a role is never treated as the built-in
// role, since its memberships may have been granted by anyone able to create roles. Instead, it is renamed, keeping its
// ID, attributes, privileges, and memberships, and a warning is logged. Changes are made in memory only, and are
// persisted along with the next change to the database. As this is deterministic, every load before then makes the same
// changes. Returns whether the database was modified.
func (db *Database) ensureBuiltInRoles() bool {
	modified := false
	for _, builtIn := range builtInRoles {
		if existing, ok := db.rolesByID[builtIn.id]; ok && existing.Name == builtIn.name {
			continue
		}
		if collidingID, ok := db.rolesByName[builtIn.name]; ok && collidingID != builtIn.id {
			newName := db.unusedRoleName("renamed_" + builtIn.name)
			colliding := db.rolesByID[collidingID]
			colliding.Name = newName
			delete(db.rolesByName, builtIn.name)
			db.rolesByName[newName] = collidingID
			db.rolesByID[collidingID] = colliding
			logrus.Warnf(`role "%s" conflicts with the built-in role of the same name and has been renamed to "%s"`,
				builtIn.name, newName)
		}
		if existing, ok := db.rolesByID[builtIn.id]; ok {
			// This should be impossible, as no other role may be assigned an ID in the built-in range
			delete(db.rolesByName, existing.Name)
		}
		role := createDefaultRoleWithoutID(builtIn.name)
		role.id = builtIn.id
		db.rolesByName[role.Name] = role.id
		db.rolesByID[role.id] = role
		modified = true
	}
	return modified
}

// unusedRoleName returns the given name if no role has it, and otherwise the name with the smallest numeric suffix that
// no role has.
func (db *Database) unusedRoleName(name string) string {
	if _, ok := db.rolesByName[name]; !ok {
		return name
	}
	for i := 1; ; i++ {
		candidate := fmt.Sprintf("%s_%d", name, i)
		if _, ok := db.rolesByName[candidate]; !ok {
			return candidate
		}
	}
}
