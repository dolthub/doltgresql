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
	"github.com/dolthub/doltgresql/utils"
)

// SchemaPrivileges contains the privileges given to a role on a schema.
type SchemaPrivileges struct {
	Data map[SchemaPrivilegeKey]SchemaPrivilegeValue
}

// SchemaPrivilegeKey points to a specific schema object.
type SchemaPrivilegeKey struct {
	Role RoleID
	// Database is the database containing the schema, as returned by NormalizeDatabaseName. An empty Database only
	// exists for privileges read from an auth database written before privileges were scoped to a database, which never
	// match any schema until MigrateLegacyPrivileges assigns them to databases.
	Database string
	Schema   string
}

// SchemaPrivilegeValue is the value associated with the SchemaPrivilegeKey.
type SchemaPrivilegeValue struct {
	Key        SchemaPrivilegeKey
	Privileges map[Privilege]map[GrantedPrivilege]bool
}

// NewSchemaPrivileges returns a new *SchemaPrivileges.
func NewSchemaPrivileges() *SchemaPrivileges {
	return &SchemaPrivileges{make(map[SchemaPrivilegeKey]SchemaPrivilegeValue)}
}

// AddSchemaPrivilege adds the given schema privilege to the global database.
func AddSchemaPrivilege(key SchemaPrivilegeKey, privilege GrantedPrivilege, withGrantOption bool) {
	key.Database = NormalizeDatabaseName(key.Database)
	schemaPrivilegeValue, ok := globalDatabase.schemaPrivileges.Data[key]
	if !ok {
		schemaPrivilegeValue = SchemaPrivilegeValue{
			Key:        key,
			Privileges: make(map[Privilege]map[GrantedPrivilege]bool),
		}
		globalDatabase.schemaPrivileges.Data[key] = schemaPrivilegeValue
	}
	privilegeMap, ok := schemaPrivilegeValue.Privileges[privilege.Privilege]
	if !ok {
		privilegeMap = make(map[GrantedPrivilege]bool)
		schemaPrivilegeValue.Privileges[privilege.Privilege] = privilegeMap
	}
	// A grant without the grant option does not remove an existing grant option
	privilegeMap[privilege] = privilegeMap[privilege] || withGrantOption
}

// HasSchemaPrivilege checks whether the user has the given privilege on the associated schema.
func HasSchemaPrivilege(key SchemaPrivilegeKey, privilege Privilege) bool {
	key.Database = NormalizeDatabaseName(key.Database)
	return hasSchemaPrivilege(key, privilege, true)
}

func hasSchemaPrivilege(key SchemaPrivilegeKey, privilege Privilege, allowSuperuser bool) bool {
	if allowSuperuser && IsSuperUser(key.Role) {
		return true
	}
	if len(key.Database) == 0 {
		// Legacy privileges, which have no database, grant nothing until they're migrated
		return false
	}
	if schemaPrivilegeValue, ok := globalDatabase.schemaPrivileges.Data[key]; ok {
		if privilegeMap, ok := schemaPrivilegeValue.Privileges[privilege]; ok && len(privilegeMap) > 0 {
			return true
		}
	}
	for _, group := range GetAllGroupsWithMember(key.Role, true) {
		if hasSchemaPrivilege(SchemaPrivilegeKey{
			Role:     group,
			Database: key.Database,
			Schema:   key.Schema,
		}, privilege, false) {
			return true
		}
	}
	return false
}

// HasSchemaPrivilegeGrantOption checks whether the user has WITH GRANT OPTION for the given privilege on the associated
// schema. Returns the role that has WITH GRANT OPTION, or an invalid role if WITH GRANT OPTION is not available.
func HasSchemaPrivilegeGrantOption(key SchemaPrivilegeKey, privilege Privilege) RoleID {
	key.Database = NormalizeDatabaseName(key.Database)
	return hasSchemaPrivilegeGrantOption(key, privilege, true)
}

func hasSchemaPrivilegeGrantOption(key SchemaPrivilegeKey, privilege Privilege, allowSuperuser bool) RoleID {
	if allowSuperuser && IsSuperUser(key.Role) {
		return key.Role
	}
	if len(key.Database) == 0 {
		// Legacy privileges, which have no database, grant nothing until they're migrated
		return 0
	}
	if schemaPrivilegeValue, ok := globalDatabase.schemaPrivileges.Data[key]; ok {
		if privilegeMap, ok := schemaPrivilegeValue.Privileges[privilege]; ok {
			for _, withGrantOption := range privilegeMap {
				if withGrantOption {
					return key.Role
				}
			}
		}
	}
	for _, group := range GetAllGroupsWithMember(key.Role, true) {
		if returnedID := hasSchemaPrivilegeGrantOption(SchemaPrivilegeKey{
			Role:     group,
			Database: key.Database,
			Schema:   key.Schema,
		}, privilege, false); returnedID.IsValid() {
			return returnedID
		}
	}
	return 0
}

// RemoveSchemaPrivilege removes the privilege from the global database. If `grantOptionOnly` is true, then only the WITH
// GRANT OPTION portion is revoked. If `grantOptionOnly` is false, then the full privilege is removed. If the GrantedBy
// field contains a valid RoleID, then only the privilege associated with that granter is removed. Otherwise, the
// privilege is completely removed for the grantee.
func RemoveSchemaPrivilege(key SchemaPrivilegeKey, privilege GrantedPrivilege, grantOptionOnly bool) {
	key.Database = NormalizeDatabaseName(key.Database)
	if schemaPrivilegeValue, ok := globalDatabase.schemaPrivileges.Data[key]; ok {
		if privilegeMap, ok := schemaPrivilegeValue.Privileges[privilege.Privilege]; ok {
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
					delete(schemaPrivilegeValue.Privileges, privilege.Privilege)
				}
			}
		}
		if len(schemaPrivilegeValue.Privileges) == 0 {
			delete(globalDatabase.schemaPrivileges.Data, key)
		}
	}
}

// serialize writes the SchemaPrivileges to the given writer.
func (sp *SchemaPrivileges) serialize(writer *utils.Writer) {
	// Version 0
	// Write the total number of values
	writer.Uint64(uint64(len(sp.Data)))
	for _, value := range sp.Data {
		// Write the key
		writer.Uint64(uint64(value.Key.Role))
		writer.String(value.Key.Schema)
		// Version 4
		writer.String(value.Key.Database)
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
}

// deserialize reads the SchemaPrivileges from the given reader.
func (sp *SchemaPrivileges) deserialize(version uint32, reader *utils.Reader) {
	sp.Data = make(map[SchemaPrivilegeKey]SchemaPrivilegeValue)
	switch version {
	case 0, 1, 2, 3, 4:
		// Read the total number of values
		dataCount := reader.Uint64()
		for dataIdx := uint64(0); dataIdx < dataCount; dataIdx++ {
			// Read the key
			spv := SchemaPrivilegeValue{Privileges: make(map[Privilege]map[GrantedPrivilege]bool)}
			spv.Key.Role = RoleID(reader.Uint64())
			spv.Key.Schema = reader.String()
			if version >= 4 {
				spv.Key.Database = reader.String()
			}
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
			sp.Data[spv.Key] = spv
		}
	default:
		panic("unexpected version in SchemaPrivileges")
	}
}
