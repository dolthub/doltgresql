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

package core

import (
	"maps"
	"slices"
	"sync"

	"github.com/cockroachdb/errors"
	"github.com/dolthub/dolt/go/libraries/doltcore/branch_control"
	"github.com/dolthub/dolt/go/libraries/doltcore/doltdb"
	"github.com/dolthub/dolt/go/libraries/doltcore/sqle/dsess"
	"github.com/dolthub/dolt/go/libraries/doltcore/sqle/resolve"
	"github.com/dolthub/dolt/go/store/prolly/tree"
	"github.com/dolthub/dolt/go/store/types"
	"github.com/dolthub/go-mysql-server/sql"

	"github.com/dolthub/doltgresql/core/aggregates"
	"github.com/dolthub/doltgresql/core/casts"
	"github.com/dolthub/doltgresql/core/extensions"
	"github.com/dolthub/doltgresql/core/functions"
	"github.com/dolthub/doltgresql/core/operators"
	"github.com/dolthub/doltgresql/core/procedures"
	"github.com/dolthub/doltgresql/core/rootobject"
	"github.com/dolthub/doltgresql/core/rootobject/objinterface"
	"github.com/dolthub/doltgresql/core/sequences"
	"github.com/dolthub/doltgresql/core/sessionstate"
	"github.com/dolthub/doltgresql/core/triggers"
	"github.com/dolthub/doltgresql/core/typecollection"
)

// contextValues is the single DoltgreSQL payload attached to a Dolt session.
// identity and resource bookkeeping survive root/cache invalidation; the
// collection, catalog, runner, and formatting fields are disposable caches.
type contextValues struct {
	identity           sessionstate.Journal[sessionstate.Identity]
	settings           map[string]*sessionSetting
	settingsSavepoints []string
	settingsRestoreErr error
	settingResetVals   map[string]any
	session            sql.Session
	colls              map[string]*databaseCollections

	pgCatalogCache any
	runner         sql.StatementRunner

	// cache the dateOutputFormat, this is refreshed on SET
	dateOutputFormat string

	transactionEndCallbacks   []func()
	sessionAdvisoryLockCounts map[string]int
	cursors                   map[string]*Cursor
}

// InitializeIdentityOnSession installs the authenticated principal once on a
// new session. The caller must resolve the role under the auth lock first.
func InitializeIdentityOnSession(sess sql.Session, id sessionstate.RoleID, superuser bool) error {
	if id == 0 {
		return errors.New("cannot initialize identity with an invalid role ID")
	}
	cv, err := getSessionValues(sess)
	if err != nil {
		return err
	}
	if cv.identity.Current().Initialized() {
		return errors.New("session identity is already initialized")
	}
	cv.identity = sessionstate.NewJournal(sessionstate.NewIdentity(id, superuser))
	return nil
}

// IdentityFromSession returns durable typed state. A missing initialization is
// an error: access never adopts sql.Client.User implicitly.
func IdentityFromSession(sess sql.Session) (sessionstate.IdentitySnapshot, error) {
	cv, err := getSessionValues(sess)
	if err != nil {
		return sessionstate.IdentitySnapshot{}, err
	}
	if !cv.identity.Current().Initialized() {
		return sessionstate.IdentitySnapshot{}, errors.New("session identity is not initialized")
	}
	return cv.identity.Current().Snapshot(), nil
}

// InitializeIdentity is a context convenience wrapper for SQL entry points.
func InitializeIdentity(ctx *sql.Context, id sessionstate.RoleID, superuser bool) error {
	if ctx == nil {
		return errors.New("context is nil")
	}
	return InitializeIdentityOnSession(ctx.Session, id, superuser)
}

// Identity is a context convenience wrapper for SQL expressions.
func Identity(ctx *sql.Context) (sessionstate.IdentitySnapshot, error) {
	if ctx == nil {
		return sessionstate.IdentitySnapshot{}, errors.New("context is nil")
	}
	return IdentityFromSession(ctx.Session)
}

// ApplyAuthorizedIdentityChange journals a transition after its caller has
// resolved roles and checked authorization. SQL entry points must not pass
// user input directly to this function without those checks.
func ApplyAuthorizedIdentityChange(ctx *sql.Context, local bool, change func(*sessionstate.Identity) error) error {
	cv, err := getContextValues(ctx)
	if err != nil {
		return err
	}
	if !cv.identity.Current().Initialized() {
		return errors.New("session identity is not initialized")
	}
	next := *cv.identity.Current()
	if err := change(&next); err != nil {
		return err
	}
	if next.SessionRole() == 0 || next.CurrentRole() == 0 {
		return errors.New("identity transition produced an invalid role ID")
	}
	if local {
		cv.identity.SetLocal(next)
	} else {
		cv.identity.SetSession(next)
	}
	return nil
}

var _ dsess.DoltgresSessionLifecycle = (*contextValues)(nil)
var _ dsess.DoltgresTransactionLifecycle = (*contextValues)(nil)

func (cv *contextValues) DoltgresTransactionStarted() {
	if cv.identity.InTransaction() {
		return
	}
	cv.identity.Begin()
	for _, setting := range cv.settings {
		setting.journal.Begin()
	}
	cv.settingsSavepoints = nil
}
func (cv *contextValues) DoltgresTransactionCommitted() {
	cv.identity.Commit()
	for _, setting := range cv.settings {
		setting.journal.Commit()
	}
	cv.settingsSavepoints = nil
	cv.restoreSettings()
}
func (cv *contextValues) DoltgresTransactionRolledBack() {
	cv.identity.Rollback()
	for _, setting := range cv.settings {
		setting.journal.Rollback()
	}
	cv.settingsSavepoints = nil
	cv.restoreSettings()
}
func (cv *contextValues) DoltgresSavepointCreated(name string) {
	cv.identity.Savepoint(name)
	for _, setting := range cv.settings {
		setting.journal.Savepoint(name)
	}
	cv.settingsSavepoints = append(cv.settingsSavepoints, name)
}
func (cv *contextValues) DoltgresSavepointRolledBack(name string) {
	cv.identity.RollbackTo(name)
	for _, setting := range cv.settings {
		setting.journal.RollbackTo(name)
	}
	cv.trimSettingsSavepoints(name, false)
	cv.restoreSettings()
}
func (cv *contextValues) DoltgresSavepointReleased(name string) {
	cv.identity.Release(name)
	for _, setting := range cv.settings {
		setting.journal.Release(name)
	}
	cv.trimSettingsSavepoints(name, true)
}

// DoltgresSessionCacheClear clears branch-dependent cached state while
// preserving transaction-end callbacks and session advisory lock counts.
func (cv *contextValues) DoltgresSessionCacheClear() {
	cv.colls = nil
	cv.pgCatalogCache = nil
	cv.runner = nil
	cv.dateOutputFormat = ""
}

// DoltgresTransactionEnd releases resources whose lifetime is the current
// transaction. DoltSession calls it from the audited semantic transaction-end
// paths, including explicit, implicit, and procedural commit and rollback.
func (cv *contextValues) DoltgresTransactionEnd() {
	callbacks := cv.transactionEndCallbacks
	cv.transactionEndCallbacks = nil
	for _, callback := range callbacks {
		callback()
	}
}

// AddTransactionEndCallback registers work to run when the current transaction
// commits or rolls back.
func AddTransactionEndCallback(ctx *sql.Context, callback func()) error {
	cv, err := getContextValues(ctx)
	if err != nil {
		return err
	}
	cv.transactionEndCallbacks = append(cv.transactionEndCallbacks, callback)
	return nil
}

// AddSessionAdvisoryLock records a successful session-scoped advisory lock
// acquisition so that transaction-scoped acquisitions cannot be manually
// released by pg_advisory_unlock.
func AddSessionAdvisoryLock(ctx *sql.Context, lockName string) error {
	cv, err := getContextValues(ctx)
	if err != nil {
		return err
	}
	if cv.sessionAdvisoryLockCounts == nil {
		cv.sessionAdvisoryLockCounts = make(map[string]int)
	}
	cv.sessionAdvisoryLockCounts[lockName]++
	return nil
}

// HasSessionAdvisoryLock returns whether the session has a session-scoped
// acquisition for the named advisory lock.
func HasSessionAdvisoryLock(ctx *sql.Context, lockName string) (bool, error) {
	cv, err := getContextValues(ctx)
	if err != nil {
		return false, err
	}
	return cv.sessionAdvisoryLockCounts[lockName] > 0, nil
}

// RemoveSessionAdvisoryLock records the release of one session-scoped advisory
// lock acquisition.
func RemoveSessionAdvisoryLock(ctx *sql.Context, lockName string) error {
	cv, err := getContextValues(ctx)
	if err != nil {
		return err
	}
	count := cv.sessionAdvisoryLockCounts[lockName]
	if count <= 1 {
		delete(cv.sessionAdvisoryLockCounts, lockName)
	} else {
		cv.sessionAdvisoryLockCounts[lockName] = count - 1
	}
	return nil
}

// databaseCollections holds the root object collections cached for a single database, indexed by RootObjectID. A cached
// collection survives statement boundaries, and is only reloaded once another writer has moved the root beneath it.
type databaseCollections [objinterface.RootObjectID_Count]objinterface.Collection

// getContextValues accesses the contextValues in the given context. If the context does not have a contextValues, then
// it creates one and adds it to the context.
func getContextValues(ctx *sql.Context) (*contextValues, error) {
	if ctx == nil {
		return nil, errors.New("context is nil")
	}
	return getSessionValues(ctx.Session)
}

func getSessionValues(session sql.Session) (*contextValues, error) {
	sess, ok := session.(*dsess.DoltSession)
	if !ok {
		return nil, errors.Errorf("expected a Dolt session, got %T", session)
	}
	if sess.DoltgresSessObj == nil {
		cv := &contextValues{session: sess}
		sess.DoltgresSessObj = cv
		return cv, nil
	}
	cv, ok := sess.DoltgresSessObj.(*contextValues)
	if !ok {
		return nil, errors.Errorf("context contains an unknown values struct of type: %T", sess.DoltgresSessObj)
	}
	if cv.settingsRestoreErr != nil {
		return nil, cv.settingsRestoreErr
	}
	return cv, nil
}

// GetRootFromContext returns the working session's root from the context, along with the session.
func GetRootFromContext(ctx *sql.Context) (*dsess.DoltSession, *RootValue, error) {
	return getRootFromContextForDatabase(ctx, "")
}

// getRootFromContextForDatabase returns the working session's root from the context for a specific database, along with the session.
func getRootFromContextForDatabase(ctx *sql.Context, database string) (*dsess.DoltSession, *RootValue, error) {
	session := dsess.DSessFromSess(ctx.Session)

	if len(database) == 0 {
		database = ctx.GetCurrentDatabase()
	}
	state, ok, err := session.LookupDbState(ctx, database)
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return nil, nil, sql.ErrDatabaseNotFound.New(database)
	}
	// Some databases (e.g. Dolt's synthetic dolt_cluster system database) aren't backed by a Doltgres *RootValue
	// and never accumulate Doltgres-specific root object state (sequences, types, etc.), so there's nothing to
	// return here.
	workingRoot, err := state.WorkingRoot(ctx)
	if err != nil {
		return nil, nil, err
	}
	root, ok := workingRoot.(*RootValue)
	if !ok {
		return session, nil, nil
	}
	return session, root, nil
}

var (
	syntheticRootOnce sync.Once
	syntheticRoot     *RootValue
	syntheticRootErr  error
)

// getRootForCollections returns the working root for the given database, for use in loading the Doltgres
// collections (sequences, types, functions, etc.). Databases that aren't backed by a Doltgres *RootValue
// (e.g. Dolt's synthetic dolt_cluster system database) can't store any of these objects, so they get a shared,
// empty, in-memory root: collections loaded from it are empty, meaning only built-in objects resolve there.
func getRootForCollections(ctx *sql.Context, database string) (*RootValue, error) {
	_, root, err := getRootFromContextForDatabase(ctx, database)
	if err != nil {
		return nil, err
	}
	if root != nil {
		return root, nil
	}
	syntheticRootOnce.Do(func() {
		rv, err := emptyRootValue(ctx, types.NewMemoryValueStore(), tree.NewTestNodeStore())
		if err != nil {
			syntheticRootErr = err
			return
		}
		syntheticRoot = rv.(*RootValue)
	})
	return syntheticRoot, syntheticRootErr
}

// IsContextValid returns whether the context is valid for use with any of the functions in the package. If this is not
// false, then there's a high likelihood that the context is being used in a temporary scenario (such as setting up the
// database, etc.).
func IsContextValid(ctx *sql.Context) bool {
	if ctx == nil {
		return false
	}
	_, ok := ctx.Session.(*dsess.DoltSession)
	return ok
}

// GetPgCatalogCache returns a cache of data for pg_catalog tables. This function should only be used by
// pg_catalog table handlers. The catalog cache instance stores generated pg_catalog table data so that
// it only has to generated table data once per query.
//
// TODO: The return type here is currently any, to avoid a package import cycle. This could be cleaned up by
// introducing a new interface type, in a package that does not depend on core or pgcatalog packages.
func GetPgCatalogCache(ctx *sql.Context) (any, error) {
	cv, err := getContextValues(ctx)
	if err != nil {
		return nil, err
	}
	return cv.pgCatalogCache, nil
}

// SetPgCatalogCache sets |pgCatalogCache| as the catalog cache instance for this session.
//
// TODO: The input type here is currently any, to avoid a package import cycle. This could be cleaned up by
// introducing a new interface type, in a package that does not depend on core or pgcatalog packages.
func SetPgCatalogCache(ctx *sql.Context, pgCatalogCache any) error {
	cv, err := getContextValues(ctx)
	if err != nil {
		return err
	}
	cv.pgCatalogCache = pgCatalogCache
	return nil
}

// SetRunnerOnContext sets the given runner within the context values.
func SetRunnerOnContext(ctx *sql.Context, runner sql.StatementRunner) error {
	if runner == nil {
		return nil
	}
	cv, err := getContextValues(ctx)
	if err != nil {
		return err
	}
	cv.runner = runner
	return nil
}

// GetRunnerFromContext returns the sql.StatementRunner from within the context.
func GetRunnerFromContext(ctx *sql.Context) (sql.StatementRunner, error) {
	cv, err := getContextValues(ctx)
	if err != nil {
		return nil, err
	}
	return cv.runner, nil
}

// GetDoltTableFromContext returns the Dolt table from the context. Returns nil if no table was found.
func GetDoltTableFromContext(ctx *sql.Context, tableName doltdb.TableName) (*doltdb.Table, error) {
	_, root, err := GetRootFromContext(ctx)
	if err != nil {
		return nil, err
	}

	var table *doltdb.Table
	if tableName.Schema == "" {
		_, table, _, err = resolve.Table(ctx, root, tableName.Name)
		if err != nil {
			return nil, err
		}
	} else {
		table, _, err = root.GetTable(ctx, tableName)
	}

	if err != nil {
		return nil, err
	}

	return table, nil
}

// GetSqlDatabaseFromContext returns the database from the context. Uses the context's current database if an empty
// string is provided. Returns nil if the database was not found.
func GetSqlDatabaseFromContext(ctx *sql.Context, database string) (sql.Database, error) {
	session := dsess.DSessFromSess(ctx.Session)
	if len(database) == 0 {
		database = ctx.GetCurrentDatabase()
	}
	db, err := session.Provider().Database(ctx, database)
	if err != nil {
		if sql.ErrDatabaseNotFound.Is(err) {
			return nil, nil
		}
		return nil, err
	}
	return db, nil
}

// GetSqlTableFromContext returns the table from the context. Uses the context's current database if an empty database
// name is provided. Returns nil if no table was found.
func GetSqlTableFromContext(ctx *sql.Context, databaseName string, tableName doltdb.TableName) (sql.Table, error) {
	db, err := GetSqlDatabaseFromContext(ctx, databaseName)
	if err != nil || db == nil {
		return nil, err
	}
	schemaDb, ok := db.(sql.SchemaDatabase)
	if !ok {
		// Fairly confident that Dolt only has database implementations that inherit sql.SchemaDatabase, so only GMS
		// databases may fail here (like information_schema). In this scenario, we expect that no schema will be passed,
		// so we'll special-case it here.
		if len(tableName.Schema) == 0 {
			tbl, ok, err := db.GetTableInsensitive(ctx, tableName.Name)
			if err != nil || !ok {
				return nil, err
			}
			return tbl, nil
		}
		return nil, nil
	}

	var searchPath []string
	if len(tableName.Schema) == 0 {
		// If a schema was not provided, then we'll use the search path
		searchPath, err = SearchPath(ctx)
		if err != nil {
			return nil, err
		}
	} else {
		// A specific schema is given, so we'll only use that one for the search path
		searchPath = []string{tableName.Schema}
	}

	for _, schema := range searchPath {
		db, ok, err = schemaDb.GetSchema(ctx, schema)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		tbl, ok, err := db.GetTableInsensitive(ctx, tableName.Name)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		return tbl, nil
	}
	return nil, nil
}

// SearchPath returns the effective schema search path for the current session
func SearchPath(ctx *sql.Context) ([]string, error) {
	path, err := resolve.SearchPath(ctx)
	if err != nil {
		return nil, err
	}

	// pg_catalog is *always* implicitly part of the search path as the first element, unless it's specifically
	// included later. This allows users to override built-in names with user-defined names, but they have to
	// opt in to that behavior.
	hasPgCatalog := false
	for _, schema := range path {
		if schema == "pg_catalog" {
			hasPgCatalog = true
			break
		}
	}

	if !hasPgCatalog {
		path = append([]string{"pg_catalog"}, path...)
	}
	return path, nil
}

// collectionFromContext returns the root object collection matching the given ID for the named database, defaulting to
// the context's current database. The cached collection is reused unless another writer has moved the root beneath it.
func collectionFromContext(ctx *sql.Context, database string, objID objinterface.RootObjectID) (objinterface.Collection, error) {
	cv, err := getContextValues(ctx)
	if err != nil {
		return nil, err
	}
	if len(database) == 0 {
		database = ctx.GetCurrentDatabase()
	}
	root, err := getRootForCollections(ctx, database)
	if err != nil {
		return nil, err
	}
	if cv.colls == nil {
		cv.colls = make(map[string]*databaseCollections)
	}
	dbColls, ok := cv.colls[database]
	if !ok {
		dbColls = &databaseCollections{}
		cv.colls[database] = dbColls
	}
	if coll := dbColls[objID]; coll != nil && !coll.IsStale(ctx, root) {
		return coll, nil
	}
	coll, err := rootobject.LoadCollection(ctx, root, objID)
	if err != nil {
		return nil, err
	}
	dbColls[objID] = coll
	return coll, nil
}

// GetCastsCollectionFromContext returns the given casts collection from the context.
// Will always return a collection if no error is returned.
func GetCastsCollectionFromContext(ctx *sql.Context, database string) (*casts.Collection, error) {
	coll, err := collectionFromContext(ctx, database, objinterface.RootObjectID_Casts)
	if err != nil {
		return nil, err
	}
	return coll.(*casts.Collection), nil
}

// GetAggregatesCollectionFromContext returns the given aggregates collection from the context.
// Will always return a collection if no error is returned.
func GetAggregatesCollectionFromContext(ctx *sql.Context, database string) (*aggregates.Collection, error) {
	coll, err := collectionFromContext(ctx, database, objinterface.RootObjectID_Aggregates)
	if err != nil {
		return nil, err
	}
	return coll.(*aggregates.Collection), nil
}

// GetOperatorsCollectionFromContext returns the given operators collection from the context.
// Will always return a collection if no error is returned.
func GetOperatorsCollectionFromContext(ctx *sql.Context, database string) (*operators.Collection, error) {
	coll, err := collectionFromContext(ctx, database, objinterface.RootObjectID_Operators)
	if err != nil {
		return nil, err
	}
	return coll.(*operators.Collection), nil
}

// GetExtensionsCollectionFromContext returns the extensions collection from the given context. Will always return a
// collection if no error is returned.
func GetExtensionsCollectionFromContext(ctx *sql.Context, database string) (*extensions.Collection, error) {
	coll, err := collectionFromContext(ctx, database, objinterface.RootObjectID_Extensions)
	if err != nil {
		return nil, err
	}
	return coll.(*extensions.Collection), nil
}

// GetFunctionsCollectionFromContext returns the functions collection from the given context. Will always return a
// collection if no error is returned.
func GetFunctionsCollectionFromContext(ctx *sql.Context, database string) (*functions.Collection, error) {
	coll, err := collectionFromContext(ctx, database, objinterface.RootObjectID_Functions)
	if err != nil {
		return nil, err
	}
	return coll.(*functions.Collection), nil
}

// GetProceduresCollectionFromContext returns the procedures collection from the given context. Will always return a
// collection if no error is returned.
func GetProceduresCollectionFromContext(ctx *sql.Context, database string) (*procedures.Collection, error) {
	coll, err := collectionFromContext(ctx, database, objinterface.RootObjectID_Procedures)
	if err != nil {
		return nil, err
	}
	return coll.(*procedures.Collection), nil
}

// GetSequencesCollectionFromContext returns the given sequence collection from the context for the database
// named. If no database is provided, the context's current database is used.
// Will always return a collection if no error is returned.
func GetSequencesCollectionFromContext(ctx *sql.Context, database string) (*sequences.Collection, error) {
	coll, err := collectionFromContext(ctx, database, objinterface.RootObjectID_Sequences)
	if err != nil {
		return nil, err
	}
	return coll.(*sequences.Collection), nil
}

// GetTriggersCollectionFromContext returns the triggers collection from the given context. Will always return a
// collection if no error is returned.
func GetTriggersCollectionFromContext(ctx *sql.Context, database string) (*triggers.Collection, error) {
	coll, err := collectionFromContext(ctx, database, objinterface.RootObjectID_Triggers)
	if err != nil {
		return nil, err
	}
	return coll.(*triggers.Collection), nil
}

// GetTypesCollectionFromContext returns the given type collection from the context.
// Will always return a collection if no error is returned.
func GetTypesCollectionFromContext(ctx *sql.Context, database string) (*typecollection.TypeCollection, error) {
	coll, err := collectionFromContext(ctx, database, objinterface.RootObjectID_Types)
	if err != nil {
		return nil, err
	}
	return coll.(*typecollection.TypeCollection), nil
}

// CloseContextRootFinalizer finalizes any changes persisted within the context by writing them to the working root.
// This should ONLY be called by the ContextRootFinalizer node.
func CloseContextRootFinalizer(ctx *sql.Context) error {
	sess := dsess.DSessFromSess(ctx.Session)
	if sess.DoltgresSessObj == nil {
		return nil
	}
	cv, ok := sess.DoltgresSessObj.(*contextValues)
	if !ok {
		return nil
	}

	// We need to update the root for all databases used by this context. This logic parallels what happens during
	// transaction commit in the dolt/sqle layer, where we check each branch state to see if it's dirty. Collections
	// cached for a database or branch that has since been dropped or deleted (possibly by another session) have nowhere
	// to be written, so we evict them.
	for _, db := range slices.Sorted(maps.Keys(cv.colls)) {
		if err := updateSessionRootForDatabase(ctx, db, cv.colls[db]); err != nil {
			if sql.ErrDatabaseNotFound.Is(err) || errors.Is(err, doltdb.ErrBranchNotFound) {
				delete(cv.colls, db)
				continue
			}
			return err
		}
	}
	return nil
}

// GetDateStyleOutputFormat returns the cached DateOutputFormat
func GetDateStyleOutputFormat(ctx *sql.Context) (string, error) {
	cv, err := getContextValues(ctx)
	if err != nil {
		return "", err
	}
	return cv.dateOutputFormat, nil
}

// SetDateStyleOutputFormat cached the provided dateOutputFormat
func SetDateStyleOutputFormat(ctx *sql.Context, dateOutputFormat string) error {
	cv, err := getContextValues(ctx)
	if err != nil {
		return err
	}
	cv.dateOutputFormat = dateOutputFormat
	return nil
}

// updateSessionRootForDatabase writes every change made to the given database's cached root object collections to the
// session's working root. Collections that another writer has changed on the root are evicted rather than written.
func updateSessionRootForDatabase(ctx *sql.Context, db string, dbColls *databaseCollections) error {
	session, root, err := getRootFromContextForDatabase(ctx, db)
	if err != nil {
		return err
	}

	// Databases that aren't backed by a Doltgres *RootValue (e.g. Dolt's synthetic dolt_cluster system database) can't
	// persist root object collections. Any collections cached for them are empty, synthetic ones, so there's nothing to
	// write and nothing that can go stale.
	if root == nil {
		return nil
	}

	newRoot := root
	for objID, coll := range dbColls {
		if coll == nil {
			continue
		}
		if coll.IsStale(ctx, newRoot) {
			dbColls[objID] = nil
			continue
		}
		differs, err := coll.DiffersFrom(ctx, newRoot)
		if err != nil {
			return err
		}
		if !differs {
			continue
		}
		retRoot, err := coll.UpdateRoot(ctx, newRoot)
		if err != nil {
			return err
		}
		newRoot = retRoot.(*RootValue)
	}

	// Setting the session working root doesn't do a check to see if anything actually changed or not before marking that
	// branch state dirty, and dolt only allows a single dirty working set per commit. So it's important here to only
	// update the session root if something actually changed for that db.
	rootChanged, err := rootValueChanged(newRoot, root)
	if err != nil || !rootChanged {
		return err
	}
	// Statements that write root objects check branch control up front, so a user without write permission only gets
	// here from a read: flushing a cached collection re-serializes the objects it loaded, which changes any stored in
	// an older format. That change must neither reach the working set nor fail the read, so it's discarded along with
	// the cached collections. Any write that skipped its up-front check is discarded the same way.
	if err = CheckBranchWriteAccess(ctx, db); err != nil {
		if !branch_control.ErrIncorrectPermissions.Is(err) {
			return err
		}
		*dbColls = databaseCollections{}
		ctx.GetLogger().Debugf("discarded root object changes to `%s` without branch write permission: %s", db, err.Error())
		return nil
	}
	if err = session.SetWorkingRoot(ctx, db, newRoot); err != nil {
		// TODO: We need a way to see if the session has a writeable working root
		// (new interface method on session probably), and avoid setting it if so
		if errors.Is(err, doltdb.ErrOperationNotSupportedInDetachedHead) {
			return nil
		}
		return err
	}
	return nil
}

// rootValueChanged returns whether the new root value is different from the old one
func rootValueChanged(newRoot *RootValue, root *RootValue) (bool, error) {
	if newRoot == root {
		return false, nil
	}

	newHash, err := newRoot.HashOf()
	if err != nil {
		return false, err
	}

	oldHash, err := root.HashOf()
	if err != nil {
		return false, err
	}

	return newHash != oldHash, nil
}
