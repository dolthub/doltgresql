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
	"github.com/cockroachdb/errors"
	"github.com/dolthub/dolt/go/libraries/doltcore/doltdb"
	"github.com/dolthub/go-mysql-server/sql"

	"github.com/dolthub/doltgresql/utils"
)

// PersistChanges will save the state of the global database to disk (assuming we are not using the pure in-memory
// implementation). When cluster replication is enabled, the new state is also offered to the standby replicas, and
// the replication-ack waiters are appended to |rsc|. Callers must hold the write lock, and should pass |rsc| to
// WaitForReplication once the lock is released.
func PersistChanges(ctx *sql.Context, rsc *doltdb.ReplicationStatusController) error {
	if clusterReplicator != nil {
		return clusterReplicator.SendToReplicas(ctx, globalDatabase.serialize(), rsc)
	}
	if fileSystem != nil {
		return fileSystem.WriteFile(authFileName, globalDatabase.serialize(), 0644)
	}
	return nil
}

// serialize returns the Database as a byte slice.
func (db *Database) serialize() []byte {
	writer := utils.NewWriter(16384)
	// Write the version
	writer.Uint32(4)
	// Write the roles
	writer.Uint32(uint32(len(db.rolesByID)))
	for _, role := range db.rolesByID {
		role.serialize(writer)
	}
	// Write the database privileges
	db.databasePrivileges.serialize(writer)
	// Write the schema privileges
	db.schemaPrivileges.serialize(writer)
	// Write the table privileges
	db.tablePrivileges.serialize(writer)
	// Write the sequence privileges
	db.sequencePrivileges.serialize(writer)
	// Write the routine privileges
	db.routinePrivileges.serialize(writer)
	// Write the role chain
	db.roleMembership.serialize(writer)
	// Write the default privileges
	db.defaultPrivileges.serialize(writer)
	// Write the role settings
	db.roleSettings.serialize(writer)
	return writer.Data()
}

// deserialize creates a Database from a byte slice.
func (db *Database) deserialize(data []byte) error {
	if len(data) < 4 {
		return errors.New("invalid auth database format")
	}
	reader := utils.NewReader(data)
	version := reader.Uint32()
	var err error
	switch version {
	case 0:
		err = db.deserializeV0(reader)
	case 1:
		err = db.deserializeV1(reader)
	case 2:
		err = db.deserializeV2(reader)
	case 3:
		err = db.deserializeV3(reader)
	case 4:
		err = db.deserializeV4(reader)
	default:
		return errors.Errorf("Authorization database format %d is not supported, please upgrade Doltgres", version)
	}
	if err != nil {
		return err
	}
	db.removeInvalidRoleReferences()
	// Advance the role ID counter past every persisted ordinary role. Without this, IDs minted after loading serialized
	// state collide with existing roles, which SetRole then silently replaces.
	var maxID uint64
	for id := range db.rolesByID {
		if !IsBuiltInRoleID(id) && uint64(id) > maxID {
			maxID = uint64(id)
		}
	}
	for {
		current := userIDCounter.Load()
		if current >= maxID || userIDCounter.CompareAndSwap(current, maxID) {
			break
		}
	}
	return nil
}

// removeInvalidRoleReferences removes authorization records that refer to roles absent from the database.
func (db *Database) removeInvalidRoleReferences() {
	for key, value := range db.databasePrivileges.Data {
		if _, ok := db.rolesByID[key.Role]; !ok || removeInvalidPrivilegeGrants(db.rolesByID, value.Privileges) {
			delete(db.databasePrivileges.Data, key)
		}
	}
	for key, value := range db.schemaPrivileges.Data {
		if _, ok := db.rolesByID[key.Role]; !ok || removeInvalidPrivilegeGrants(db.rolesByID, value.Privileges) {
			delete(db.schemaPrivileges.Data, key)
		}
	}
	for key, value := range db.tablePrivileges.Data {
		if _, ok := db.rolesByID[key.Role]; !ok || removeInvalidPrivilegeGrants(db.rolesByID, value.Privileges) {
			delete(db.tablePrivileges.Data, key)
		}
	}
	for key, value := range db.sequencePrivileges.Data {
		if _, ok := db.rolesByID[key.Role]; !ok || removeInvalidPrivilegeGrants(db.rolesByID, value.Privileges) {
			delete(db.sequencePrivileges.Data, key)
		}
	}
	for key, value := range db.routinePrivileges.Data {
		if _, ok := db.rolesByID[key.Role]; !ok || removeInvalidPrivilegeGrants(db.rolesByID, value.Privileges) {
			delete(db.routinePrivileges.Data, key)
		}
	}
	db.defaultPrivileges.removeRoles(func(id RoleID) bool {
		_, ok := db.rolesByID[id]
		return !ok
	})
	for member, groups := range db.roleMembership.Data {
		if _, ok := db.rolesByID[member]; !ok {
			delete(db.roleMembership.Data, member)
			continue
		}
		for group, membership := range groups {
			_, groupExists := db.rolesByID[group]
			_, grantorExists := db.rolesByID[membership.GrantedBy]
			if !groupExists || !grantorExists {
				delete(groups, group)
			}
		}
		if len(groups) == 0 {
			delete(db.roleMembership.Data, member)
		}
	}
	for key := range db.roleSettings.Data {
		if _, ok := db.rolesByID[key.Role]; key.Role.IsValid() && !ok {
			delete(db.roleSettings.Data, key)
		}
	}
}

// removeInvalidPrivilegeGrants removes grants made by nonexistent roles and reports whether the map is empty.
func removeInvalidPrivilegeGrants(roles map[RoleID]Role, privileges map[Privilege]map[GrantedPrivilege]bool) bool {
	for privilege, grants := range privileges {
		for grant := range grants {
			if _, ok := roles[grant.GrantedBy]; !ok {
				delete(grants, grant)
			}
		}
		if len(grants) == 0 {
			delete(privileges, privilege)
		}
	}
	return len(privileges) == 0
}

// deserializeV0 creates a Database from a byte slice. Expects a reader that has already read the version.
func (db *Database) deserializeV0(reader *utils.Reader) error {
	// Read the roles
	clear(db.rolesByName)
	clear(db.rolesByID)
	roleCount := reader.Uint32()
	for i := uint32(0); i < roleCount; i++ {
		r := Role{}
		r.deserialize(0, reader)
		db.rolesByName[r.Name] = r.id
		db.rolesByID[r.id] = r
	}
	// Read the database privileges
	db.databasePrivileges.deserialize(0, reader)
	// Read the schema privileges
	db.schemaPrivileges.deserialize(0, reader)
	// Read the table privileges
	db.tablePrivileges.deserialize(0, reader)
	// Read the sequence privileges
	db.sequencePrivileges.deserialize(0, reader)
	// Read the routine privileges
	db.routinePrivileges.deserialize(0, reader)
	// Read the role membership
	db.roleMembership.deserialize(0, reader)
	// Read the default privileges
	db.defaultPrivileges.deserialize(0, reader)
	// Role settings did not exist in this version
	db.roleSettings.deserialize(0, reader)
	return nil
}

// deserializeV1 creates a Database from a byte slice. Expects a reader that has already read the version.
func (db *Database) deserializeV1(reader *utils.Reader) error {
	// Read the roles
	clear(db.rolesByName)
	clear(db.rolesByID)
	roleCount := reader.Uint32()
	for i := uint32(0); i < roleCount; i++ {
		r := Role{}
		r.deserialize(1, reader)
		db.rolesByName[r.Name] = r.id
		db.rolesByID[r.id] = r
	}
	// Read the database privileges
	db.databasePrivileges.deserialize(1, reader)
	// Read the schema privileges
	db.schemaPrivileges.deserialize(1, reader)
	// Read the table privileges
	db.tablePrivileges.deserialize(1, reader)
	// Read the sequence privileges
	db.sequencePrivileges.deserialize(1, reader)
	// Read the routine privileges
	db.routinePrivileges.deserialize(1, reader)
	// Read the role membership
	db.roleMembership.deserialize(1, reader)
	// Read the default privileges
	db.defaultPrivileges.deserialize(1, reader)
	// Read the role settings
	db.roleSettings.deserialize(1, reader)
	return nil
}

// deserializeV2 creates a Database from a byte slice. Expects a reader that has already read the version.
func (db *Database) deserializeV2(reader *utils.Reader) error {
	// Read the roles
	clear(db.rolesByName)
	clear(db.rolesByID)
	roleCount := reader.Uint32()
	for i := uint32(0); i < roleCount; i++ {
		r := Role{}
		r.deserialize(2, reader)
		db.rolesByName[r.Name] = r.id
		db.rolesByID[r.id] = r
	}
	// Read the database privileges
	db.databasePrivileges.deserialize(2, reader)
	// Read the schema privileges
	db.schemaPrivileges.deserialize(2, reader)
	// Read the table privileges
	db.tablePrivileges.deserialize(2, reader)
	// Read the sequence privileges
	db.sequencePrivileges.deserialize(2, reader)
	// Read the routine privileges
	db.routinePrivileges.deserialize(2, reader)
	// Read the role membership
	db.roleMembership.deserialize(2, reader)
	// Read the default privileges
	db.defaultPrivileges.deserialize(2, reader)
	// Role settings did not exist in this version
	db.roleSettings.deserialize(2, reader)
	return nil
}

// deserializeV3 creates a Database from a byte slice. Expects a reader that has already read the version.
func (db *Database) deserializeV3(reader *utils.Reader) error {
	// Read the roles
	clear(db.rolesByName)
	clear(db.rolesByID)
	roleCount := reader.Uint32()
	for i := uint32(0); i < roleCount; i++ {
		r := Role{}
		r.deserialize(3, reader)
		db.rolesByName[r.Name] = r.id
		db.rolesByID[r.id] = r
	}
	// Read the database privileges
	db.databasePrivileges.deserialize(3, reader)
	// Read the schema privileges
	db.schemaPrivileges.deserialize(3, reader)
	// Read the table privileges
	db.tablePrivileges.deserialize(3, reader)
	// Read the sequence privileges
	db.sequencePrivileges.deserialize(3, reader)
	// Read the routine privileges
	db.routinePrivileges.deserialize(3, reader)
	// Read the role membership
	db.roleMembership.deserialize(3, reader)
	// Read the default privileges
	db.defaultPrivileges.deserialize(3, reader)
	// Read the role settings
	db.roleSettings.deserialize(3, reader)
	return nil
}

// deserializeV4 creates a Database from a byte slice. Expects a reader that has already read the version.
func (db *Database) deserializeV4(reader *utils.Reader) error {
	// Read the roles
	clear(db.rolesByName)
	clear(db.rolesByID)
	roleCount := reader.Uint32()
	for i := uint32(0); i < roleCount; i++ {
		r := Role{}
		r.deserialize(4, reader)
		db.rolesByName[r.Name] = r.id
		db.rolesByID[r.id] = r
	}
	// Read the database privileges
	db.databasePrivileges.deserialize(4, reader)
	// Read the schema privileges
	db.schemaPrivileges.deserialize(4, reader)
	// Read the table privileges
	db.tablePrivileges.deserialize(4, reader)
	// Read the sequence privileges
	db.sequencePrivileges.deserialize(4, reader)
	// Read the routine privileges
	db.routinePrivileges.deserialize(4, reader)
	// Read the role membership
	db.roleMembership.deserialize(4, reader)
	// Read the default privileges
	db.defaultPrivileges.deserialize(4, reader)
	// Read the role settings
	db.roleSettings.deserialize(4, reader)
	return nil
}
