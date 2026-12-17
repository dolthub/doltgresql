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

package auth

import (
	"slices"
	"strings"

	"github.com/dolthub/dolt/go/libraries/doltcore/doltdb"

	"github.com/dolthub/doltgresql/utils"
)

// DatabasePrivileges contains the privileges given to a role on a database.
type DatabasePrivileges struct {
	Data map[DatabasePrivilegeKey]DatabasePrivilegeValue
	// ExplicitACLs contains the databases whose privileges have been changed by GRANT or REVOKE. Until then, a database
	// has the default privileges, under which PUBLIC holds CONNECT and TEMPORARY. This matches Postgres, where a NULL
	// datacl means the default privileges, and the first GRANT or REVOKE replaces it with an explicit list.
	ExplicitACLs map[string]struct{}
}

// DatabasePrivilegeKey points to a specific database object.
type DatabasePrivilegeKey struct {
	Role RoleID
	Name string
}

// DatabasePrivilegeValue is the value associated with the DatabasePrivilegeKey.
type DatabasePrivilegeValue struct {
	Key        DatabasePrivilegeKey
	Privileges map[Privilege]map[GrantedPrivilege]bool
}

// NewDatabasePrivileges returns a new *DatabasePrivileges.
func NewDatabasePrivileges() *DatabasePrivileges {
	return &DatabasePrivileges{
		Data:         make(map[DatabasePrivilegeKey]DatabasePrivilegeValue),
		ExplicitACLs: make(map[string]struct{}),
	}
}

// NormalizeDatabaseName returns the name under which privileges on the given database are stored. Privileges belong to
// a database rather than to one of its revisions, so any revision is removed. Database names are case-insensitive, so
// the name is also lowercased.
func NormalizeDatabaseName(name string) string {
	baseName, _ := doltdb.SplitRevisionDbName(name)
	return strings.ToLower(baseName)
}

// InitializeDatabaseACL replaces the default privileges of the given database with an explicit list, which holds the
// privileges that PUBLIC has by default, granted by |grantor|. This must be called before GRANT or REVOKE changes the
// privileges of a database, so that revoking a default privilege (such as CONNECT from PUBLIC) takes effect. This is a
// no-op if the database's privileges are already explicit.
func InitializeDatabaseACL(database string, grantor RoleID) {
	database = NormalizeDatabaseName(database)
	if _, ok := globalDatabase.databasePrivileges.ExplicitACLs[database]; ok {
		return
	}
	globalDatabase.databasePrivileges.ExplicitACLs[database] = struct{}{}
	public := GetRole("public")
	if !public.IsValid() {
		return
	}
	for _, privilege := range PrivilegeObject_DATABASE.DefaultPublicPrivileges() {
		AddDatabasePrivilege(DatabasePrivilegeKey{
			Role: public.ID(),
			Name: database,
		}, GrantedPrivilege{
			Privilege: privilege,
			GrantedBy: grantor,
		}, false)
	}
}

// hasDefaultDatabasePrivilege returns whether the role holds the privilege on the database through the default
// privileges, which apply until GRANT or REVOKE first changes the database's privileges.
func hasDefaultDatabasePrivilege(key DatabasePrivilegeKey, privilege Privilege) bool {
	if _, ok := globalDatabase.databasePrivileges.ExplicitACLs[key.Name]; ok {
		return false
	}
	if public := GetRole("public"); !public.IsValid() || key.Role != public.ID() {
		return false
	}
	return slices.Contains(PrivilegeObject_DATABASE.DefaultPublicPrivileges(), privilege)
}

// AddDatabasePrivilege adds the given database privilege to the global database.
func AddDatabasePrivilege(key DatabasePrivilegeKey, privilege GrantedPrivilege, withGrantOption bool) {
	key.Name = NormalizeDatabaseName(key.Name)
	databasePrivilegeValue, ok := globalDatabase.databasePrivileges.Data[key]
	if !ok {
		databasePrivilegeValue = DatabasePrivilegeValue{
			Key:        key,
			Privileges: make(map[Privilege]map[GrantedPrivilege]bool),
		}
		globalDatabase.databasePrivileges.Data[key] = databasePrivilegeValue
	}
	privilegeMap, ok := databasePrivilegeValue.Privileges[privilege.Privilege]
	if !ok {
		privilegeMap = make(map[GrantedPrivilege]bool)
		databasePrivilegeValue.Privileges[privilege.Privilege] = privilegeMap
	}
	// A grant without the grant option does not remove an existing grant option
	privilegeMap[privilege] = privilegeMap[privilege] || withGrantOption
}

// HasDatabasePrivilege checks whether the user has the given privilege on the associated database.
func HasDatabasePrivilege(key DatabasePrivilegeKey, privilege Privilege) bool {
	key.Name = NormalizeDatabaseName(key.Name)
	return hasDatabasePrivilege(key, privilege, true)
}

func hasDatabasePrivilege(key DatabasePrivilegeKey, privilege Privilege, allowSuperuser bool) bool {
	if allowSuperuser && IsSuperUser(key.Role) {
		return true
	}
	if databasePrivilegeValue, ok := globalDatabase.databasePrivileges.Data[key]; ok {
		if privilegeMap, ok := databasePrivilegeValue.Privileges[privilege]; ok && len(privilegeMap) > 0 {
			return true
		}
	}
	if hasDefaultDatabasePrivilege(key, privilege) {
		return true
	}
	for _, group := range GetAllGroupsWithMember(key.Role, true) {
		if hasDatabasePrivilege(DatabasePrivilegeKey{
			Role: group,
			Name: key.Name,
		}, privilege, false) {
			return true
		}
	}
	return false
}

// HasDatabasePrivilegeGrantOption checks whether the user has WITH GRANT OPTION for the given privilege on the associated
// database. Returns the role that has WITH GRANT OPTION, or an invalid role if WITH GRANT OPTION is not available.
func HasDatabasePrivilegeGrantOption(key DatabasePrivilegeKey, privilege Privilege) RoleID {
	key.Name = NormalizeDatabaseName(key.Name)
	return hasDatabasePrivilegeGrantOption(key, privilege, true)
}

func hasDatabasePrivilegeGrantOption(key DatabasePrivilegeKey, privilege Privilege, allowSuperuser bool) RoleID {
	if allowSuperuser && IsSuperUser(key.Role) {
		return key.Role
	}
	if databasePrivilegeValue, ok := globalDatabase.databasePrivileges.Data[key]; ok {
		if privilegeMap, ok := databasePrivilegeValue.Privileges[privilege]; ok {
			for _, withGrantOption := range privilegeMap {
				if withGrantOption {
					return key.Role
				}
			}
		}
	}
	for _, group := range GetAllGroupsWithMember(key.Role, true) {
		if returnedID := hasDatabasePrivilegeGrantOption(DatabasePrivilegeKey{
			Role: group,
			Name: key.Name,
		}, privilege, false); returnedID.IsValid() {
			return returnedID
		}
	}
	return 0
}

// RemoveDatabasePrivilege removes the privilege from the global database. If `grantOptionOnly` is true, then only the WITH
// GRANT OPTION portion is revoked. If `grantOptionOnly` is false, then the full privilege is removed. If the GrantedBy
// field contains a valid RoleID, then only the privilege associated with that granter is removed. Otherwise, the
// privilege is completely removed for the grantee.
func RemoveDatabasePrivilege(key DatabasePrivilegeKey, privilege GrantedPrivilege, grantOptionOnly bool) {
	key.Name = NormalizeDatabaseName(key.Name)
	if databasePrivilegeValue, ok := globalDatabase.databasePrivileges.Data[key]; ok {
		if privilegeMap, ok := databasePrivilegeValue.Privileges[privilege.Privilege]; ok {
			if grantOptionOnly {
				// This is provided when we only want to revoke the WITH GRANT OPTION, and not the privilege itself.
				// If a role is provided in GRANTED BY, then we specifically delete the option associated with that role.
				// If no role was given, then we'll remove WITH GRANT OPTION from all of the associated roles.
				if privilege.GrantedBy.IsValid() {
					if _, ok = privilegeMap[privilege]; ok {
						privilegeMap[privilege] = false
					}
				} else {
					for privilegeMapKey := range privilegeMap {
						privilegeMap[privilegeMapKey] = false
					}
				}
			} else {
				// If a role is provided in GRANTED BY, then we specifically delete the privilege associated with that role.
				// If no role was given, then we'll delete the privileges granted by all roles.
				if privilege.GrantedBy.IsValid() {
					delete(privilegeMap, privilege)
				} else {
					privilegeMap = nil
				}
				if len(privilegeMap) == 0 {
					delete(databasePrivilegeValue.Privileges, privilege.Privilege)
				}
			}
		}
		if len(databasePrivilegeValue.Privileges) == 0 {
			delete(globalDatabase.databasePrivileges.Data, key)
		}
	}
}

// serialize writes the DatabasePrivileges to the given writer.
func (sp *DatabasePrivileges) serialize(writer *utils.Writer) {
	// Version 0
	// Write the total number of values
	writer.Uint64(uint64(len(sp.Data)))
	for _, value := range sp.Data {
		// Write the key
		writer.Uint64(uint64(value.Key.Role))
		writer.String(value.Key.Name)
		// Write the total number of privileges
		writer.Uint64(uint64(len(value.Privileges)))
		for privilege, privilegeMap := range value.Privileges {
			writer.String(string(privilege))
			// Write the number of granted privileges
			writer.Uint32(uint32(len(privilegeMap)))
			for grantedPrivilege, withGrantOption := range privilegeMap {
				writer.Uint64(uint64(grantedPrivilege.GrantedBy))
				writer.Bool(withGrantOption)
			}
		}
	}
	// Version 4
	// Write the databases with explicit privileges
	writer.Uint64(uint64(len(sp.ExplicitACLs)))
	for database := range sp.ExplicitACLs {
		writer.String(database)
	}
}

// deserialize reads the DatabasePrivileges from the given reader.
func (sp *DatabasePrivileges) deserialize(version uint32, reader *utils.Reader) {
	sp.Data = make(map[DatabasePrivilegeKey]DatabasePrivilegeValue)
	sp.ExplicitACLs = make(map[string]struct{})
	switch version {
	case 0, 1, 2, 3, 4:
		// Read the total number of values
		dataCount := reader.Uint64()
		for dataIdx := uint64(0); dataIdx < dataCount; dataIdx++ {
			// Read the key
			spv := DatabasePrivilegeValue{Privileges: make(map[Privilege]map[GrantedPrivilege]bool)}
			spv.Key.Role = RoleID(reader.Uint64())
			spv.Key.Name = reader.String()
			// Read the total number of privileges
			privilegeCount := reader.Uint64()
			for privilegeIdx := uint64(0); privilegeIdx < privilegeCount; privilegeIdx++ {
				privilege := Privilege(reader.String())
				// Read the number of granted privileges
				grantedCount := reader.Uint32()
				grantedMap := make(map[GrantedPrivilege]bool)
				for grantedIdx := uint32(0); grantedIdx < grantedCount; grantedIdx++ {
					grantedPrivilege := GrantedPrivilege{}
					grantedPrivilege.Privilege = privilege
					grantedPrivilege.GrantedBy = RoleID(reader.Uint64())
					grantedMap[grantedPrivilege] = reader.Bool()
				}
				spv.Privileges[privilege] = grantedMap
			}
			if version < 4 {
				// Earlier versions stored the name as written in GRANT, so names that differ only by case or revision
				// refer to the same database and are merged.
				spv.Key.Name = NormalizeDatabaseName(spv.Key.Name)
				if existing, ok := sp.Data[spv.Key]; ok {
					mergePrivilegeMaps(existing.Privileges, spv.Privileges)
					continue
				}
			}
			sp.Data[spv.Key] = spv
		}
		if version >= 4 {
			// Read the databases with explicit privileges
			explicitCount := reader.Uint64()
			for i := uint64(0); i < explicitCount; i++ {
				sp.ExplicitACLs[reader.String()] = struct{}{}
			}
		}
	default:
		panic("unexpected version in DatabasePrivileges")
	}
}

// mergePrivilegeMaps copies every granted privilege in |src| into |dst|. A privilege granted in both keeps its grant
// option if either has it.
func mergePrivilegeMaps(dst, src map[Privilege]map[GrantedPrivilege]bool) {
	for privilege, grants := range src {
		dstGrants, ok := dst[privilege]
		if !ok {
			dstGrants = make(map[GrantedPrivilege]bool, len(grants))
			dst[privilege] = dstGrants
		}
		for grant, withGrantOption := range grants {
			dstGrants[grant] = dstGrants[grant] || withGrantOption
		}
	}
}
