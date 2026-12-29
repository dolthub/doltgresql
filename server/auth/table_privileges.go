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
	"github.com/dolthub/dolt/go/libraries/doltcore/doltdb"

	"github.com/dolthub/doltgresql/utils"
)

// TablePrivileges contains the privileges given to a role on a table.
type TablePrivileges struct {
	Data map[TablePrivilegeKey]TablePrivilegeValue
}

// TablePrivilegeKey points to a specific table object. An empty Table.Name represents all tables in the schema.
type TablePrivilegeKey struct {
	Role RoleID
	// Database is the database containing the table, as returned by NormalizeDatabaseName. An empty Database only
	// exists for privileges read from an auth database written before privileges were scoped to a database, which never
	// match any table until MigrateLegacyPrivileges assigns them to databases.
	Database string
	Table    doltdb.TableName
}

// TablePrivilegeValue is the value associated with the TablePrivilegeKey.
type TablePrivilegeValue struct {
	Key        TablePrivilegeKey
	Privileges map[Privilege]map[GrantedPrivilege]bool
}

// NewTablePrivileges returns a new *TablePrivileges.
func NewTablePrivileges() *TablePrivileges {
	return &TablePrivileges{make(map[TablePrivilegeKey]TablePrivilegeValue)}
}

// AddTablePrivilege adds the given table privilege to the global database.
func AddTablePrivilege(key TablePrivilegeKey, privilege GrantedPrivilege, withGrantOption bool) {
	key.Database = NormalizeDatabaseName(key.Database)
	tablePrivilegeValue, ok := globalDatabase.tablePrivileges.Data[key]
	if !ok {
		tablePrivilegeValue = TablePrivilegeValue{
			Key:        key,
			Privileges: make(map[Privilege]map[GrantedPrivilege]bool),
		}
		globalDatabase.tablePrivileges.Data[key] = tablePrivilegeValue
	}
	privilegeMap, ok := tablePrivilegeValue.Privileges[privilege.Privilege]
	if !ok {
		privilegeMap = make(map[GrantedPrivilege]bool)
		tablePrivilegeValue.Privileges[privilege.Privilege] = privilegeMap
	}
	// A grant without the grant option does not remove an existing grant option
	privilegeMap[privilege] = privilegeMap[privilege] || withGrantOption
}

// GrantTableOwnerPrivileges grants all table privileges (with grant option) to a non-superuser
// role that created the table, matching PostgreSQL's implicit owner access. Superusers already
// hold all privileges implicitly, so no explicit entries are written for them.
// Returns true if any privileges were added. Must be called under LockWrite.
func GrantTableOwnerPrivileges(ownerRoleID RoleID, database, schemaName, tableName string) bool {
	database = NormalizeDatabaseName(database)
	if len(database) == 0 || !ownerRoleID.IsValid() || IsSuperUser(ownerRoleID) {
		return false
	}
	key := TablePrivilegeKey{
		Role:     ownerRoleID,
		Database: database,
		Table:    doltdb.TableName{Name: tableName, Schema: schemaName},
	}
	for _, priv := range PrivilegeObject_TABLE.AllPrivileges() {
		AddTablePrivilege(key, GrantedPrivilege{
			Privilege: priv,
			GrantedBy: ownerRoleID,
		}, true)
	}
	return true
}

// RemoveAllTablePrivileges removes every table-scoped privilege entry for the given table across
// all roles, leaving schema-wide (empty table name) privileges intact. Returns true if any entry
// was removed. Must be called under LockWrite.
func RemoveAllTablePrivileges(database, schemaName, tableName string) bool {
	database = NormalizeDatabaseName(database)
	if len(database) == 0 || len(tableName) == 0 {
		return false
	}
	target := doltdb.TableName{Name: tableName, Schema: schemaName}
	removed := false
	for key := range globalDatabase.tablePrivileges.Data {
		if key.Database == database && key.Table == target {
			delete(globalDatabase.tablePrivileges.Data, key)
			removed = true
		}
	}
	return removed
}

// RenameTablePrivileges migrates every table-scoped privilege entry from the old table name to
// the new table name across all roles, clearing any stale entries at the destination first.
// Returns true if any entry was modified. Must be called under LockWrite.
func RenameTablePrivileges(database, oldSchema, oldName, newSchema, newName string) bool {
	database = NormalizeDatabaseName(database)
	if len(database) == 0 || len(oldName) == 0 || len(newName) == 0 {
		return false
	}
	oldTable := doltdb.TableName{Name: oldName, Schema: oldSchema}
	newTable := doltdb.TableName{Name: newName, Schema: newSchema}
	if oldTable == newTable {
		return false
	}
	changed := RemoveAllTablePrivileges(database, newSchema, newName)
	var moved []TablePrivilegeValue
	for key, val := range globalDatabase.tablePrivileges.Data {
		if key.Database == database && key.Table == oldTable {
			delete(globalDatabase.tablePrivileges.Data, key)
			newKey := TablePrivilegeKey{
				Role:     key.Role,
				Database: key.Database,
				Table:    newTable,
			}
			val.Key = newKey
			moved = append(moved, val)
			changed = true
		}
	}
	for _, val := range moved {
		globalDatabase.tablePrivileges.Data[val.Key] = val
	}
	return changed
}

// HasTablePrivilege checks whether the user has the given privilege on the associated table.
func HasTablePrivilege(key TablePrivilegeKey, privilege Privilege) bool {
	key.Database = NormalizeDatabaseName(key.Database)
	return hasTablePrivilege(key, privilege, true)
}

func hasTablePrivilege(key TablePrivilegeKey, privilege Privilege, allowSuperuser bool) bool {
	if allowSuperuser && IsSuperUser(key.Role) {
		return true
	}
	if len(key.Database) == 0 {
		// Legacy privileges, which have no database, grant nothing until they're migrated
		return false
	}
	// If a table name was provided, then we also want to search for privileges provided to all tables in the schema
	// space. Since those are saved with an empty table name, we can easily do another search by removing the table.
	if len(key.Table.Name) > 0 {
		if ok := hasTablePrivilege(TablePrivilegeKey{
			Role:     key.Role,
			Database: key.Database,
			Table:    doltdb.TableName{Name: "", Schema: key.Table.Schema},
		}, privilege, allowSuperuser); ok {
			return true
		}
	}
	if tablePrivilegeValue, ok := globalDatabase.tablePrivileges.Data[key]; ok {
		if privilegeMap, ok := tablePrivilegeValue.Privileges[privilege]; ok && len(privilegeMap) > 0 {
			return true
		}
	}
	for _, group := range GetAllGroupsWithMember(key.Role, true) {
		if hasTablePrivilege(TablePrivilegeKey{
			Role:     group,
			Database: key.Database,
			Table:    key.Table,
		}, privilege, false) {
			return true
		}
	}
	return false
}

// HasTablePrivilegeGrantOption checks whether the user has WITH GRANT OPTION for the given privilege on the associated
// table. Returns the role that has WITH GRANT OPTION, or an invalid role if WITH GRANT OPTION is not available.
func HasTablePrivilegeGrantOption(key TablePrivilegeKey, privilege Privilege) RoleID {
	key.Database = NormalizeDatabaseName(key.Database)
	return hasTablePrivilegeGrantOption(key, privilege, true)
}

func hasTablePrivilegeGrantOption(key TablePrivilegeKey, privilege Privilege, allowSuperuser bool) RoleID {
	if allowSuperuser && IsSuperUser(key.Role) {
		return key.Role
	}
	if len(key.Database) == 0 {
		// Legacy privileges, which have no database, grant nothing until they're migrated
		return 0
	}
	// If a table name was provided, then we also want to search for privileges provided to all tables in the schema
	// space. Since those are saved with an empty table name, we can easily do another search by removing the table.
	if len(key.Table.Name) > 0 {
		if returnedID := hasTablePrivilegeGrantOption(TablePrivilegeKey{
			Role:     key.Role,
			Database: key.Database,
			Table:    doltdb.TableName{Name: "", Schema: key.Table.Schema},
		}, privilege, allowSuperuser); returnedID.IsValid() {
			return returnedID
		}
	}
	if tablePrivilegeValue, ok := globalDatabase.tablePrivileges.Data[key]; ok {
		if privilegeMap, ok := tablePrivilegeValue.Privileges[privilege]; ok {
			for _, withGrantOption := range privilegeMap {
				if withGrantOption {
					return key.Role
				}
			}
		}
	}
	for _, group := range GetAllGroupsWithMember(key.Role, true) {
		if returnedID := hasTablePrivilegeGrantOption(TablePrivilegeKey{
			Role:     group,
			Database: key.Database,
			Table:    key.Table,
		}, privilege, false); returnedID.IsValid() {
			return returnedID
		}
	}
	return 0
}

// RemoveTablePrivilege removes the privilege from the global database. If `grantOptionOnly` is true, then only the WITH
// GRANT OPTION portion is revoked. If `grantOptionOnly` is false, then the full privilege is removed. If the GrantedBy
// field contains a valid RoleID, then only the privilege associated with that granter is removed. Otherwise, the
// privilege is completely removed for the grantee.
func RemoveTablePrivilege(key TablePrivilegeKey, privilege GrantedPrivilege, grantOptionOnly bool) {
	key.Database = NormalizeDatabaseName(key.Database)
	if tablePrivilegeValue, ok := globalDatabase.tablePrivileges.Data[key]; ok {
		if privilegeMap, ok := tablePrivilegeValue.Privileges[privilege.Privilege]; ok {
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
					delete(tablePrivilegeValue.Privileges, privilege.Privilege)
				}
			}
		}
		if len(tablePrivilegeValue.Privileges) == 0 {
			delete(globalDatabase.tablePrivileges.Data, key)
		}
	}
}

// serialize writes the TablePrivileges to the given writer.
func (tp *TablePrivileges) serialize(writer *utils.Writer) {
	// Version 0
	// Write the total number of values
	writer.Uint64(uint64(len(tp.Data)))
	for _, value := range tp.Data {
		// Write the key
		writer.Uint64(uint64(value.Key.Role))
		writer.String(value.Key.Table.Name)
		writer.String(value.Key.Table.Schema)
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

// deserialize reads the TablePrivileges from the given reader.
func (tp *TablePrivileges) deserialize(version uint32, reader *utils.Reader) {
	tp.Data = make(map[TablePrivilegeKey]TablePrivilegeValue)
	switch version {
	case 0, 1, 2, 3, 4:
		// Read the total number of values
		dataCount := reader.Uint64()
		for dataIdx := uint64(0); dataIdx < dataCount; dataIdx++ {
			// Read the key
			tpv := TablePrivilegeValue{Privileges: make(map[Privilege]map[GrantedPrivilege]bool)}
			tpv.Key.Role = RoleID(reader.Uint64())
			tpv.Key.Table.Name = reader.String()
			tpv.Key.Table.Schema = reader.String()
			if version >= 4 {
				tpv.Key.Database = reader.String()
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
				tpv.Privileges[privilege] = grantedMap
			}
			tp.Data[tpv.Key] = tpv
		}
	default:
		panic("unexpected version in TablePrivileges")
	}
}
