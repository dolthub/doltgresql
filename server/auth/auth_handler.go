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
	"github.com/dolthub/go-mysql-server/sql/plan"
	vitess "github.com/dolthub/vitess/go/vt/sqlparser"

	"github.com/dolthub/doltgresql/core"
	"github.com/dolthub/doltgresql/core/id"
	"github.com/dolthub/doltgresql/postgres/parser/pgcode"
	"github.com/dolthub/doltgresql/postgres/parser/pgerror"
)

// AuthorizationQueryState contains any cached state for a query.
type AuthorizationQueryState struct {
	role    Role
	public  Role
	err     error
	roleErr error // deferred until a statement actually needs authorization
}

var _ sql.AuthorizationQueryState = AuthorizationQueryState{}

// Error implements the sql.AuthorizationQueryState interface.
func (state AuthorizationQueryState) Error() error {
	return state.err
}

func (state AuthorizationQueryState) authorizationError() error {
	if state.err != nil {
		return state.err
	}
	return state.roleErr
}

// AuthorizationQueryStateImpl implements the sql.AuthorizationQueryState interface.
func (state AuthorizationQueryState) AuthorizationQueryStateImpl() {}

// AuthorizationHandlerFactory is the factory for Doltgres.
type AuthorizationHandlerFactory struct{}

var _ sql.AuthorizationHandlerFactory = AuthorizationHandlerFactory{}

// CreateHandler implements the sql.AuthorizationHandlerFactory interface.
func (h AuthorizationHandlerFactory) CreateHandler(cat sql.Catalog) sql.AuthorizationHandler {
	return &AuthorizationHandler{
		cat: cat,
	}
}

// AuthorizationHandler handles vitess.AuthInformation for Doltgres.
type AuthorizationHandler struct {
	cat sql.Catalog
}

var _ sql.AuthorizationHandler = (*AuthorizationHandler)(nil)
var _ sql.ResolvedTableAuthorizationHandler = (*AuthorizationHandler)(nil)

// NewQueryState implements the sql.AuthorizationHandler interface.
func (h *AuthorizationHandler) NewQueryState(ctx *sql.Context) sql.AuthorizationQueryState {
	state := AuthorizationQueryState{}
	LockRead(func() {
		state.role, state.roleErr = CurrentRoleLocked(ctx)
		if state.roleErr != nil {
			return
		}
		state.public = GetRole("public")
		if !state.public.IsValid() {
			state.err = errors.Errorf(`role "%s" does not exist`, state.public.Name)
			return
		}
	})
	return state
}

// HandleAuth implements the sql.AuthorizationHandler interface.
func (h *AuthorizationHandler) HandleAuth(ctx *sql.Context, aqs sql.AuthorizationQueryState, auth vitess.AuthInformation) error {
	// TODO: eventually we'll want all conversion paths to provide both the AuthType and TargetType, but this lets us iterate faster for now
	if len(auth.AuthType) == 0 && len(auth.TargetType) == 0 {
		return nil
	}
	if auth.AuthType == AuthType_IGNORE {
		return nil
	}
	if aqs == nil {
		aqs = h.NewQueryState(ctx)
	}
	state := aqs.(AuthorizationQueryState)
	if err := state.authorizationError(); err != nil {
		return err
	}
	globalLock.RLock()
	defer globalLock.RUnlock()

	checkSchemaForUsage := false
	var privileges []Privilege
	switch auth.AuthType {
	case AuthType_CONNECT:
		privileges = []Privilege{Privilege_CONNECT}
	case AuthType_CREATE:
		privileges = []Privilege{Privilege_CREATE}
	case AuthType_CREATEDATABASE:
		// CREATEDB is a role attribute, not the CREATE privilege on an existing database.
		if !state.role.IsSuperUser && !state.role.CanCreateDB {
			return pgerror.New(pgcode.InsufficientPrivilege, "permission denied to create database")
		}
		return nil
	case AuthType_DELETE:
		privileges = []Privilege{Privilege_DELETE}
	case AuthType_DROPDATABASE:
		for _, database := range auth.TargetNames {
			// Leave missing databases to normal resolution, including DROP DATABASE IF EXISTS.
			if !h.cat.HasDatabase(ctx, database) {
				continue
			}
			// Doltgres does not support per-role ownership; only superusers may drop databases.
			// CREATEDB and database privileges do not authorize dropping databases.
			if !state.role.IsSuperUser {
				return pgerror.Newf(pgcode.InsufficientPrivilege, "must be owner of database %s", database)
			}
		}
		return nil
	case AuthType_DROPTABLE:
		privileges = []Privilege{Privilege_DROP}
	case AuthType_EXECUTE:
		privileges = []Privilege{Privilege_EXECUTE}
	case AuthType_FILE:
		// Reading or writing files on the server host. Postgres also admits pg_read_server_files and
		// pg_write_server_files, which Doltgres does not implement.
		if !state.role.IsSuperUser {
			return pgerror.New(pgcode.InsufficientPrivilege, "permission denied to read or write server files")
		}
		return nil
	case AuthType_INSERT:
		privileges = []Privilege{Privilege_INSERT}
	case AuthType_SELECT:
		privileges = []Privilege{Privilege_SELECT}
	case AuthType_SUPER:
		if !state.role.IsSuperUser {
			return pgerror.New(pgcode.InsufficientPrivilege, "permission denied to set parameter")
		}
		return nil
	case AuthType_TRUNCATE:
		privileges = []Privilege{Privilege_TRUNCATE}
	case AuthType_USAGE:
		checkSchemaForUsage = true
		privileges = []Privilege{Privilege_USAGE}
	case AuthType_UPDATE:
		privileges = []Privilege{Privilege_UPDATE}
	default:
		if len(auth.AuthType) == 0 {
			return errors.New("AuthType is empty")
		} else {
			return errors.Errorf("AuthType not handled: `%s`", auth.AuthType)
		}
	}

	// TODO: implement the rest of these
	switch auth.TargetType {
	case AuthTargetType_Ignore:
		// This means that the AuthType did not need a TargetType, so we can safely ignore it
	case AuthTargetType_DatabaseIdentifiers:
		for _, database := range auth.TargetNames {
			database = h.dbName(ctx, database)
			roleDatabaseKey := DatabasePrivilegeKey{
				Role: state.role.ID(),
				Name: database,
			}
			publicDatabaseKey := DatabasePrivilegeKey{
				Role: state.public.ID(),
				Name: database,
			}
			for _, privilege := range privileges {
				if !HasDatabasePrivilege(roleDatabaseKey, privilege) && !HasDatabasePrivilege(publicDatabaseKey, privilege) {
					if privilege == Privilege_CONNECT {
						return errConnectDenied(database)
					}
					return pgerror.Newf(pgcode.InsufficientPrivilege, "permission denied for database %s", database)
				}
			}
		}
	case AuthTargetType_SchemaIdentifiers:
		if len(auth.TargetNames)%2 != 0 {
			return errors.Errorf("schema identifiers has an unsupported count: %d", len(auth.TargetNames))
		}
		for i := 0; i < len(auth.TargetNames); i += 2 {
			dbName := h.dbName(ctx, auth.TargetNames[i])
			if err := checkCrossDatabaseConnect(ctx, state, dbName); err != nil {
				return err
			}
			schemaName, err := core.GetSchemaName(ctx, nil, auth.TargetNames[i+1])
			if err != nil {
				// If this fails, then there's an issue with the search path.
				// This will error later in the process, so we'll pass auth for now.
				return nil
			}
			err = checkPrivilegeOnSchema(state, dbName, schemaName, privileges)
			if err != nil {
				return err
			}
		}
	case AuthTargetType_TableIdentifiers, AuthTargetType_ViewIdentifiers:
		if len(auth.TargetNames)%3 != 0 {
			return errors.Errorf("table identifiers has an unsupported count: %d", len(auth.TargetNames))
		}
		relationKind := "table"
		if auth.TargetType == AuthTargetType_ViewIdentifiers {
			relationKind = "view"
		}
		for i := 0; i < len(auth.TargetNames); i += 3 {
			dbName := h.dbName(ctx, auth.TargetNames[i])
			if err := checkCrossDatabaseConnect(ctx, state, dbName); err != nil {
				return err
			}
			schemaName := auth.TargetNames[i+1]
			var err error
			if schemaName == "" {
				// An unqualified table can be in a later search-path schema.
				// The first existing schema is not necessarily the table's schema.
				schemaName, err = tableSchemaOnSearchPath(ctx, auth.TargetNames[i], auth.TargetNames[i+2])
			}
			if err != nil {
				// If this fails, then there's an issue with the search path.
				// This will error later in the process, so we'll pass auth for now.
				return nil
			}
			if schemaName == "" {
				// Leave missing relations to the normal table resolver.
				return nil
			}
			err = checkPrivilegeOnTable(state, relationKind, dbName, schemaName, auth.TargetNames[i+2], privileges)
			if err != nil {
				return err
			}
		}
	case AuthTargetType_FunctionIdentifiers:
		if len(auth.TargetNames)%2 != 0 {
			return errors.Errorf("function identifiers has an unsupported count: %d", len(auth.TargetNames))
		}
		for i := 0; i < len(auth.TargetNames); i += 2 {
			err := checkPrivilegeOnRoutine(ctx, state, auth.TargetNames[i], auth.TargetNames[i+1], privileges)
			if err != nil {
				return err
			}
		}
	case AuthTargetType_SequenceIdentifiers:
		if len(auth.TargetNames)%2 != 0 {
			return errors.Errorf("function identifiers has an unsupported count: %d", len(auth.TargetNames))
		}
		// Sequence references are not database-qualified, so they are always in the current database
		dbName := h.dbName(ctx, "")
		for i := 0; i < len(auth.TargetNames); i += 2 {
			schemaName := auth.TargetNames[i]
			var err error
			if schemaName == "" {
				// An unqualified sequence can be in a later search-path schema.
				// The first existing schema is not necessarily the sequence's schema.
				schemaName, err = sequenceSchemaOnSearchPath(ctx, auth.TargetNames[i+1])
			}
			if err != nil {
				// If this fails, then there's an issue with the search path.
				// This will error later in the process, so we'll pass auth for now.
				return nil
			}
			if schemaName == "" {
				// Leave missing sequences to the normal sequence resolver.
				return nil
			}
			err = checkPrivilegeOnSequence(state, dbName, schemaName, auth.TargetNames[i+1], privileges)
			if err != nil {
				if !checkSchemaForUsage {
					return err
				}
				// there can be schema USAGE privilege for the user/role.
				if checkPrivilegeOnSchema(state, dbName, schemaName, privileges) != nil {
					return err
				}
			}
		}
	case AuthTargetType_TODO:
		// This is similar to IGNORE, except we're meant to replace this at some point
	case AuthTargetType_AlterDefaultPrivilegesIdentifiers:
		if state.role.IsSuperUser {
			return nil
		}
		// An empty list targets the current role, otherwise every target role must be the current role
		for _, targetName := range auth.TargetNames {
			if state.role.Name != targetName {
				return errors.Errorf("permission denied for %s", targetName)
			}
		}
	default:
		if len(auth.TargetType) == 0 {
			return errors.New("TargetType is unexpectedly empty")
		} else {
			return errors.Errorf("TargetType not handled: `%s`", auth.TargetType)
		}
	}
	return nil
}

// tableSchemaOnSearchPath mirrors table lookup for authorization. It must
// inspect each schema, since search_path's first schema may lack the table.
func tableSchemaOnSearchPath(ctx *sql.Context, databaseName, tableName string) (string, error) {
	if doltdb.HasDoltPrefix(tableName) {
		// Dolt system tables retain their existing SQL privilege namespace;
		// branch-control permissions are checked by their own table handlers.
		return core.GetSchemaName(ctx, nil, "")
	}
	db, err := core.GetSqlDatabaseFromContext(ctx, databaseName)
	if err != nil || db == nil {
		return "", err
	}
	schemaDB, ok := db.(sql.SchemaDatabase)
	if !ok {
		return core.GetSchemaName(ctx, nil, "")
	}
	path, err := core.SearchPath(ctx)
	if err != nil {
		return "", err
	}
	for _, candidate := range path {
		schema, exists, err := schemaDB.GetSchema(ctx, candidate)
		if err != nil {
			return "", err
		}
		if !exists {
			continue
		}
		_, found, err := schema.GetTableInsensitive(ctx, tableName)
		if err != nil {
			return "", err
		}
		if found {
			return schema.SchemaName(), nil
		}
		// Views are stored separately from tables. An unqualified view still
		// needs its privilege check before the statement reaches the executor.
		if viewDB, ok := schema.(sql.ViewDatabase); ok {
			_, found, err = viewDB.GetViewDefinition(ctx, tableName)
			if err != nil {
				return "", err
			}
			if found {
				return schema.SchemaName(), nil
			}
		}
	}
	return "", nil
}

// sequenceSchemaOnSearchPath returns the schema of the first search-path schema containing the given sequence, matching
// how nextval resolves an unqualified sequence. Returns an empty string if no schema on the search path contains it.
func sequenceSchemaOnSearchPath(ctx *sql.Context, seqName string) (string, error) {
	collection, err := core.GetSequencesCollectionFromContext(ctx, "")
	if err != nil {
		return "", err
	}
	path, err := core.SearchPath(ctx)
	if err != nil {
		return "", err
	}
	for _, candidate := range path {
		if collection.HasSequence(ctx, id.NewSequence(candidate, seqName)) {
			return candidate, nil
		}
	}
	return "", nil
}

// routineSchemaOnSearchPath returns the schema of the first search-path schema containing a user-defined function or
// procedure with the given name, matching how an unqualified routine resolves. Returns an empty string if no schema on
// the search path contains one.
func routineSchemaOnSearchPath(ctx *sql.Context, routineName string) (string, error) {
	path, err := core.SearchPath(ctx)
	if err != nil {
		return "", err
	}
	for _, candidate := range path {
		userDefined, err := isUserDefinedRoutine(ctx, candidate, routineName)
		if err != nil {
			return "", err
		}
		if userDefined {
			return candidate, nil
		}
	}
	return "", nil
}

// HandleAuthNode implements the sql.AuthorizationHandler interface.
func (h *AuthorizationHandler) HandleAuthNode(ctx *sql.Context, aqs sql.AuthorizationQueryState, node sql.AuthorizationCheckerNode) error {
	if aqs == nil {
		aqs = h.NewQueryState(ctx)
	}
	state := aqs.(AuthorizationQueryState)
	if err := state.authorizationError(); err != nil {
		return err
	}
	globalLock.RLock()
	defer globalLock.RUnlock()
	// Nodes such as Dolt's table functions describe the privileges that they need as MySQL privileged operations, which
	// the checker answers using Doltgres privileges.
	checker := &privilegedOperationChecker{state: state}
	if !node.CheckAuth(ctx, checker) {
		if checker.err != nil {
			return checker.err
		}
		return errPermissionDenied()
	}
	return checker.checkAllTablesRead(ctx, node)
}

// errPermissionDenied returns the error for an authorization failure that is not specific to a single object.
func errPermissionDenied() error {
	return pgerror.New(pgcode.InsufficientPrivilege, "permission denied")
}

// CheckDatabase implements the sql.AuthorizationHandler interface.
func (h *AuthorizationHandler) CheckDatabase(ctx *sql.Context, aqs sql.AuthorizationQueryState, dbName string) error {
	if aqs == nil {
		aqs = h.NewQueryState(ctx)
	}
	state := aqs.(AuthorizationQueryState)
	if err := state.authorizationError(); err != nil {
		return err
	}
	// TODO: implement this
	return nil
}

// CheckSchema implements the sql.AuthorizationHandler interface.
func (h *AuthorizationHandler) CheckSchema(ctx *sql.Context, aqs sql.AuthorizationQueryState, dbName string, schemaName string) error {
	if aqs == nil {
		aqs = h.NewQueryState(ctx)
	}
	state := aqs.(AuthorizationQueryState)
	if err := state.authorizationError(); err != nil {
		return err
	}
	// TODO: implement this
	return nil
}

// CheckTable implements the sql.AuthorizationHandler interface.
func (h *AuthorizationHandler) CheckTable(ctx *sql.Context, aqs sql.AuthorizationQueryState, dbName string, schemaName string, tableName string) error {
	if aqs == nil {
		aqs = h.NewQueryState(ctx)
	}
	state := aqs.(AuthorizationQueryState)
	if err := state.authorizationError(); err != nil {
		return err
	}
	// TODO: implement this
	return nil
}

// HandleResolvedTableAuth implements the sql.ResolvedTableAuthorizationHandler interface.
func (h *AuthorizationHandler) HandleResolvedTableAuth(ctx *sql.Context, aqs sql.AuthorizationQueryState, auth vitess.AuthInformation, node sql.Node) error {
	if auth.TargetType == AuthTargetType_TableIdentifiers {
		switch node := node.(type) {
		case *plan.ResolvedTable:
			schemaName := auth.TargetNames[1]
			if schemaTable, ok := node.UnderlyingTable().(sql.DatabaseSchemaTable); ok {
				schemaName = schemaTable.DatabaseSchema().SchemaName()
			} else if node.Database().Name() == sql.InformationSchemaDatabaseName {
				schemaName = sql.InformationSchemaDatabaseName
			}
			auth.TargetNames = []string{auth.TargetNames[0], schemaName, auth.TargetNames[2]}
		case *plan.SubqueryAlias:
			// This case will always resolve to a view
			auth.TargetType = AuthTargetType_ViewIdentifiers
		}
	}
	return h.HandleAuth(ctx, aqs, auth)
}

// dbName uses the current database from the context if a database is not specified, otherwise it returns the given
// database name. The name is normalized with NormalizeDatabaseName, so that it matches the database of privileges.
func (h *AuthorizationHandler) dbName(ctx *sql.Context, dbName string) string {
	if len(dbName) == 0 {
		dbName = ctx.GetCurrentDatabase()
	}
	return NormalizeDatabaseName(dbName)
}

// errConnectDenied returns the error for a role that lacks CONNECT on the given database, matching Postgres.
func errConnectDenied(database string) error {
	return pgerror.Newf(pgcode.InsufficientPrivilege, `permission denied for database "%s"`, database)
}

// checkConnect returns an error if the role cannot connect to the given database, which must be normalized with
// NormalizeDatabaseName.
func checkConnect(state AuthorizationQueryState, database string) error {
	if HasDatabasePrivilege(DatabasePrivilegeKey{Role: state.role.ID(), Name: database}, Privilege_CONNECT) ||
		HasDatabasePrivilege(DatabasePrivilegeKey{Role: state.public.ID(), Name: database}, Privilege_CONNECT) {
		return nil
	}
	return errConnectDenied(database)
}

// checkCrossDatabaseConnect returns an error if the given database, which must be normalized with
// NormalizeDatabaseName, is not the session's current database and the role cannot connect to it. Postgres has no
// cross-database references, so a role can only reach a database's objects after connecting to it. Doltgres allows
// references to other databases (and their revisions), so the role must be able to connect to the referenced database
// in addition to holding privileges on the object. As in Postgres, the current database is not checked again, since
// revoking CONNECT does not affect existing sessions.
func checkCrossDatabaseConnect(ctx *sql.Context, state AuthorizationQueryState, database string) error {
	if database == NormalizeDatabaseName(ctx.GetCurrentDatabase()) {
		return nil
	}
	return checkConnect(state, database)
}

// checkPrivilegeOnSchema checks privileges for given schema in the given database.
func checkPrivilegeOnSchema(state AuthorizationQueryState, database, schemaName string, privileges []Privilege) error {
	roleSchemaKey := SchemaPrivilegeKey{
		Role:     state.role.ID(),
		Database: database,
		Schema:   schemaName,
	}
	publicSchemaKey := SchemaPrivilegeKey{
		Role:     state.public.ID(),
		Database: database,
		Schema:   schemaName,
	}
	for _, privilege := range privileges {
		if !HasSchemaPrivilege(roleSchemaKey, privilege) && !HasSchemaPrivilege(publicSchemaKey, privilege) {
			return pgerror.Newf(pgcode.InsufficientPrivilege, "permission denied for schema %s", schemaName)
		}
	}
	return nil
}

// checkPrivilegeOnTable checks privileges for given table or view provided with database and schema name.
func checkPrivilegeOnTable(state AuthorizationQueryState, relationKind, database, schemaName, tableName string, privileges []Privilege) error {
	for _, privilege := range privileges {
		if !roleHasTablePrivilege(state.role.ID(), state.public.ID(), database, schemaName, tableName, privilege) {
			return pgerror.Newf(pgcode.InsufficientPrivilege, "permission denied for %s %s", relationKind, tableName)
		}
	}
	return nil
}

// RoleHasTablePrivilege returns whether the role holds the given privilege on the table or view, either directly,
// through an inherited role, or through PUBLIC. This applies the same rules as query execution. The caller must hold
// the auth lock.
func RoleHasTablePrivilege(role RoleID, database, schemaName, tableName string, privilege Privilege) bool {
	public := GetRole("public")
	return roleHasTablePrivilege(role, public.ID(), database, schemaName, tableName, privilege)
}

func roleHasTablePrivilege(role RoleID, public RoleID, database, schemaName, tableName string, privilege Privilege) bool {
	table := doltdb.TableName{Name: tableName, Schema: schemaName}
	if HasTablePrivilege(TablePrivilegeKey{Role: role, Database: database, Table: table}, privilege) ||
		HasTablePrivilege(TablePrivilegeKey{Role: public, Database: database, Table: table}, privilege) {
		return true
	}

	//TODO: catalogs are granted to PUBLIC by default, so deny them once REVOKE ... FROM PUBLIC is supported
	return privilege == Privilege_SELECT && isPublicCatalogTable(schemaName, tableName)
}

// RoleHasTablePrivilegeGrantOption returns whether the role holds WITH GRANT OPTION for the given privilege on the table
// or view, either directly, through an inherited role, or through PUBLIC. The caller must hold the auth lock.
func RoleHasTablePrivilegeGrantOption(role RoleID, database, schemaName, tableName string, privilege Privilege) bool {
	public := GetRole("public")
	table := doltdb.TableName{Name: tableName, Schema: schemaName}
	return HasTablePrivilegeGrantOption(TablePrivilegeKey{Role: role, Database: database, Table: table}, privilege).IsValid() ||
		HasTablePrivilegeGrantOption(TablePrivilegeKey{Role: public.ID(), Database: database, Table: table}, privilege).IsValid()
}

// restrictedCatalogTables are the pg_catalog relations that Postgres does not grant SELECT on to PUBLIC.
var restrictedCatalogTables = map[string]struct{}{
	"pg_authid":                    {},
	"pg_backend_memory_contexts":   {},
	"pg_config":                    {},
	"pg_file_settings":             {},
	"pg_hba_file_rules":            {},
	"pg_ident_file_mappings":       {},
	"pg_largeobject":               {},
	"pg_replication_origin_status": {},
	"pg_shadow":                    {},
	"pg_shmem_allocations":         {},
	"pg_statistic":                 {},
	"pg_statistic_ext_data":        {},
	"pg_subscription":              {},
	"pg_user_mapping":              {},
}

// isPublicCatalogTable returns whether the given relation is a system catalog that every role may read.
func isPublicCatalogTable(schemaName string, tableName string) bool {
	switch schemaName {
	case "pg_catalog":
		_, restricted := restrictedCatalogTables[tableName]
		return !restricted
	case "information_schema":
		return true
	default:
		return false
	}
}

// checkPrivilegeOnSequence checks privileges for given sequence provided with database and schema name.
func checkPrivilegeOnSequence(state AuthorizationQueryState, database, schemaName, seqName string, privileges []Privilege) error {
	for _, privilege := range privileges {
		if !roleHasSequencePrivilege(state.role.ID(), state.public.ID(), database, schemaName, seqName, privilege) {
			return pgerror.Newf(pgcode.InsufficientPrivilege, "permission denied for sequence %s", seqName)
		}
	}
	return nil
}

// RoleHasSequencePrivilege returns whether the role holds the given privilege on the sequence, either directly, through
// an inherited role, or through PUBLIC. This applies the same rules as query execution. The caller must hold the auth
// lock.
func RoleHasSequencePrivilege(role RoleID, database, schemaName, seqName string, privilege Privilege) bool {
	public := GetRole("public")
	return roleHasSequencePrivilege(role, public.ID(), database, schemaName, seqName, privilege)
}

func roleHasSequencePrivilege(role RoleID, public RoleID, database, schemaName, seqName string, privilege Privilege) bool {
	return HasSequencePrivilege(SequencePrivilegeKey{Role: role, Database: database, Schema: schemaName, Name: seqName}, privilege) ||
		HasSequencePrivilege(SequencePrivilegeKey{Role: public, Database: database, Schema: schemaName, Name: seqName}, privilege)
}

// RoleHasSequencePrivilegeGrantOption returns whether the role holds WITH GRANT OPTION for the given privilege on the
// sequence, either directly, through an inherited role, or through PUBLIC. The caller must hold the auth lock.
func RoleHasSequencePrivilegeGrantOption(role RoleID, database, schemaName, seqName string, privilege Privilege) bool {
	public := GetRole("public")
	return HasSequencePrivilegeGrantOption(SequencePrivilegeKey{Role: role, Database: database, Schema: schemaName, Name: seqName}, privilege).IsValid() ||
		HasSequencePrivilegeGrantOption(SequencePrivilegeKey{Role: public.ID(), Database: database, Schema: schemaName, Name: seqName}, privilege).IsValid()
}

// checkPrivilegeOnRoutine checks privileges for given function or procedure provided with schema name.
func checkPrivilegeOnRoutine(ctx *sql.Context, state AuthorizationQueryState, schemaName, routineName string, privileges []Privilege) error {
	// Routine references are not database-qualified, so they are always in the current database
	database := NormalizeDatabaseName(ctx.GetCurrentDatabase())
	schName := schemaName
	if schName == "" {
		// An unqualified routine can be in a later search-path schema.
		// The first existing schema is not necessarily the routine's schema.
		var err error
		schName, err = routineSchemaOnSearchPath(ctx, routineName)
		if err != nil {
			// If this fails, then there's an issue with the search path.
			// This will error later in the process, so we'll pass auth for now.
			return nil
		}
		if schName == "" {
			// No user-defined routine has this name, so it is either built-in or missing. Built-in routines are
			// granted to PUBLIC by default, and missing routines are left to the normal function resolver.
			//TODO: deny built-in routines once REVOKE ... FROM PUBLIC is supported for them
			return nil
		}
	}
	roleRoutineKey := RoutinePrivilegeKey{
		Role:     state.role.ID(),
		Database: database,
		Schema:   schName,
		Name:     routineName,
		//ArgTypes: auth.Extra.(string),
	}
	publicRoutineKey := RoutinePrivilegeKey{
		Role:     state.public.ID(),
		Database: database,
		Schema:   schName,
		Name:     routineName,
		//ArgTypes: auth.Extra.(string),
	}
	for _, privilege := range privileges {
		if !HasRoutinePrivilege(roleRoutineKey, privilege) && !HasRoutinePrivilege(publicRoutineKey, privilege) {
			userDefined, err := isUserDefinedRoutine(ctx, schName, routineName)
			if err != nil {
				return err
			}
			if !userDefined {
				//TODO: built-in routines are granted to PUBLIC by default, so deny them once REVOKE ... FROM PUBLIC is supported
				return nil
			}
			return pgerror.Newf(pgcode.InsufficientPrivilege, "permission denied for routine %s", routineName)
		}
	}
	return nil
}

// isUserDefinedRoutine returns whether a function or procedure with the given name exists in the given schema.
func isUserDefinedRoutine(ctx *sql.Context, schemaName string, routineName string) (bool, error) {
	funcCollection, err := core.GetFunctionsCollectionFromContext(ctx, "")
	if err != nil {
		return false, err
	}
	funcOverloads, err := funcCollection.GetFunctionOverloads(ctx, id.NewFunction(schemaName, routineName))
	if err != nil || len(funcOverloads) > 0 {
		return len(funcOverloads) > 0, err
	}
	procCollection, err := core.GetProceduresCollectionFromContext(ctx, "")
	if err != nil {
		return false, err
	}
	procOverloads, err := procCollection.GetProcedureOverloads(ctx, id.NewProcedure(schemaName, routineName))
	return len(procOverloads) > 0, err
}
