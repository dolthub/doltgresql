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

// databaseLister returns the names of the databases on the server. It is set once the engine exists, and is used to
// assign legacy privileges to databases (see MigrateLegacyPrivileges).
var databaseLister func() ([]string, error)

// SetDatabaseLister sets the function that returns the names of the databases on the server.
func SetDatabaseLister(lister func() ([]string, error)) {
	databaseLister = lister
}

// MigrateLegacyPrivileges assigns legacy privileges to every database on the server, and persists the result. Legacy
// privileges are those read from an auth database written before privileges on schemas, tables, sequences, routines,
// and default privileges were scoped to a database (format 3 and earlier). They applied to every database containing
// an object with a matching name, so assigning them to every existing database preserves what they granted, while new
// GRANT and REVOKE statements apply only to the current database. Until they are migrated, legacy privileges grant
// nothing. Returns the number of legacy privilege entries that were migrated.
//
// This must be called once the database lister is set and before the server accepts connections. The result is only
// written locally: in a cluster, every server migrates its own auth database when it starts, and the primary's next
// change to the auth database replicates its full state.
func MigrateLegacyPrivileges() (int, error) {
	if databaseLister == nil {
		return 0, nil
	}
	databases, err := databaseLister()
	if err != nil {
		return 0, err
	}
	var migrated int
	LockWrite(func() {
		migrated = globalDatabase.migrateLegacyPrivileges(databases)
		if migrated > 0 {
			err = WriteSerializedDatabase(globalDatabase.serialize())
		}
	})
	return migrated, err
}

// migrateLegacyPrivileges assigns each legacy privilege entry (one without a database) to every given database,
// returning the number of legacy entries.
func (db *Database) migrateLegacyPrivileges(databases []string) int {
	names := make([]string, 0, len(databases))
	seen := make(map[string]struct{}, len(databases))
	for _, database := range databases {
		name := NormalizeDatabaseName(database)
		if _, ok := seen[name]; ok || len(name) == 0 {
			continue
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	migrated := 0
	for key, value := range db.schemaPrivileges.Data {
		if len(key.Database) > 0 {
			continue
		}
		migrated++
		delete(db.schemaPrivileges.Data, key)
		for _, name := range names {
			newKey := key
			newKey.Database = name
			newValue, ok := db.schemaPrivileges.Data[newKey]
			if !ok {
				newValue = SchemaPrivilegeValue{Key: newKey, Privileges: make(map[Privilege]map[GrantedPrivilege]bool)}
			}
			mergePrivilegeMaps(newValue.Privileges, value.Privileges)
			db.schemaPrivileges.Data[newKey] = newValue
		}
	}
	for key, value := range db.tablePrivileges.Data {
		if len(key.Database) > 0 {
			continue
		}
		migrated++
		delete(db.tablePrivileges.Data, key)
		for _, name := range names {
			newKey := key
			newKey.Database = name
			newValue, ok := db.tablePrivileges.Data[newKey]
			if !ok {
				newValue = TablePrivilegeValue{Key: newKey, Privileges: make(map[Privilege]map[GrantedPrivilege]bool)}
			}
			mergePrivilegeMaps(newValue.Privileges, value.Privileges)
			db.tablePrivileges.Data[newKey] = newValue
		}
	}
	for key, value := range db.sequencePrivileges.Data {
		if len(key.Database) > 0 {
			continue
		}
		migrated++
		delete(db.sequencePrivileges.Data, key)
		for _, name := range names {
			newKey := key
			newKey.Database = name
			newValue, ok := db.sequencePrivileges.Data[newKey]
			if !ok {
				newValue = SequencePrivilegeValue{Key: newKey, Privileges: make(map[Privilege]map[GrantedPrivilege]bool)}
			}
			mergePrivilegeMaps(newValue.Privileges, value.Privileges)
			db.sequencePrivileges.Data[newKey] = newValue
		}
	}
	for key, value := range db.routinePrivileges.Data {
		if len(key.Database) > 0 {
			continue
		}
		migrated++
		delete(db.routinePrivileges.Data, key)
		for _, name := range names {
			newKey := key
			newKey.Database = name
			newValue, ok := db.routinePrivileges.Data[newKey]
			if !ok {
				newValue = RoutinePrivilegeValue{Key: newKey, Privileges: make(map[Privilege]map[GrantedPrivilege]bool)}
			}
			mergePrivilegeMaps(newValue.Privileges, value.Privileges)
			db.routinePrivileges.Data[newKey] = newValue
		}
	}
	for key, value := range db.defaultPrivileges.Data {
		if len(key.Database) > 0 {
			continue
		}
		migrated++
		delete(db.defaultPrivileges.Data, key)
		for _, name := range names {
			newKey := key
			newKey.Database = name
			newValue, ok := db.defaultPrivileges.Data[newKey]
			if !ok {
				newValue = DefaultPrivilegeValue{Key: newKey, Grantees: make(map[RoleID]DefaultPrivilegeGranteeValue)}
			}
			for grantee, granteeValue := range value.Grantees {
				newGranteeValue, ok := newValue.Grantees[grantee]
				if !ok {
					newGranteeValue = DefaultPrivilegeGranteeValue{
						Grantee:    grantee,
						Privileges: make(map[Privilege]map[GrantedPrivilege]bool),
					}
				}
				mergePrivilegeMaps(newGranteeValue.Privileges, granteeValue.Privileges)
				newValue.Grantees[grantee] = newGranteeValue
			}
			db.defaultPrivileges.Data[newKey] = newValue
		}
	}
	return migrated
}

// RemoveDatabasePrivileges removes every privilege on the given database and the objects within it, which is used when
// the database is dropped, so that the privileges do not apply to a new database with the same name. Callers must hold
// the write lock.
func RemoveDatabasePrivileges(database string) {
	database = NormalizeDatabaseName(database)
	db := &globalDatabase
	delete(db.databasePrivileges.ExplicitACLs, database)
	for key := range db.databasePrivileges.Data {
		if key.Name == database {
			delete(db.databasePrivileges.Data, key)
		}
	}
	for key := range db.schemaPrivileges.Data {
		if key.Database == database {
			delete(db.schemaPrivileges.Data, key)
		}
	}
	for key := range db.tablePrivileges.Data {
		if key.Database == database {
			delete(db.tablePrivileges.Data, key)
		}
	}
	for key := range db.sequencePrivileges.Data {
		if key.Database == database {
			delete(db.sequencePrivileges.Data, key)
		}
	}
	for key := range db.routinePrivileges.Data {
		if key.Database == database {
			delete(db.routinePrivileges.Data, key)
		}
	}
	for key := range db.defaultPrivileges.Data {
		if key.Database == database {
			delete(db.defaultPrivileges.Data, key)
		}
	}
}
