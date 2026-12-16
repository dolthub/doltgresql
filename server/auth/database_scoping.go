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

// RemoveDatabasePrivileges removes every privilege on the given database and the objects within it, which is used when
// the database is dropped, so that the privileges do not apply to a new database with the same name. Callers must hold
// the write lock.
func RemoveDatabasePrivileges(database string) {
	database = NormalizeDatabaseName(database)
	db := &globalDatabase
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
