// Copyright 2023 Dolthub, Inc.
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

package server

import (
	"context"
	"fmt"
	_ "net/http/pprof"
	"os"
	"path/filepath"
	"strings"

	"github.com/cockroachdb/errors"
	"github.com/dolthub/dolt/go/cmd/dolt/cli"
	"github.com/dolthub/dolt/go/cmd/dolt/commands/engine"
	"github.com/dolthub/dolt/go/cmd/dolt/commands/sqlserver"
	"github.com/dolthub/dolt/go/libraries/doltcore/doltdb"
	"github.com/dolthub/dolt/go/libraries/doltcore/env"
	doltservercfg "github.com/dolthub/dolt/go/libraries/doltcore/servercfg"
	"github.com/dolthub/dolt/go/libraries/doltcore/sqle/dfunctions"
	"github.com/dolthub/dolt/go/libraries/doltcore/sqle/dsess"
	"github.com/dolthub/dolt/go/libraries/doltcore/sqle/resolve"
	"github.com/dolthub/dolt/go/libraries/utils/argparser"
	"github.com/dolthub/dolt/go/libraries/utils/config"
	"github.com/dolthub/dolt/go/libraries/utils/filesys"
	"github.com/dolthub/dolt/go/libraries/utils/svcs"
	"github.com/dolthub/dolt/go/store/util/tempfiles"
	"github.com/dolthub/go-mysql-server/server"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/sirupsen/logrus"

	"github.com/dolthub/doltgresql/server/auth"
	"github.com/dolthub/doltgresql/server/initialization"
	"github.com/dolthub/doltgresql/server/logrepl"
	"github.com/dolthub/doltgresql/servercfg"
)

// Version should have a new line that follows, else the formatter will fail the PR created by the release GH action

const (
	Version = "1.5.5"

	DefUserName         = "postres"
	DefUserEmail        = "postgres@somewhere.com"
	DefUserEmailFmt     = "%s@somewhere.com"
	DefaultDbNameEnvVar = "DOLTGRES_DB"
)

func init() {
	sqlserver.ExternalDisableUsers = true
	dfunctions.VersionString = Version
	resolve.UseSearchPath = true
}

// RunOnDisk starts the server based on the given args, while also using the local disk as the backing store.
// The returned WaitGroup may be used to wait for the server to close.
func RunOnDisk(ctx context.Context, cfg *servercfg.DoltgresConfig, dEnv *env.DoltEnv) (*svcs.Controller, error) {
	return runServer(ctx, cfg, dEnv, NewListener)
}

// RunInMemory starts the server based on the given args, while also using RAM as the backing store.
// The returned WaitGroup may be used to wait for the server to close.
func RunInMemory(cfg *servercfg.DoltgresConfig, protocolListenerFactory server.ProtocolListenerFunc) (*svcs.Controller, error) {
	ctx := context.Background()
	fs := filesys.EmptyInMemFS("")
	dEnv := env.Load(ctx, env.GetCurrentUserHomeDir, fs, doltdb.InMemDoltDB, Version)
	globalConfig, _ := dEnv.Config.GetConfig(env.GlobalConfig)
	if globalConfig.GetStringOrDefault(config.UserNameKey, "") == "" {
		globalConfig.SetStrings(map[string]string{
			config.UserNameKey:  DefUserName,
			config.UserEmailKey: DefUserEmail,
		})
	}

	return runServer(ctx, cfg, dEnv, protocolListenerFactory)
}

// runServer starts the server based on the given args, using the provided file system as the backing store.
// The returned WaitGroup may be used to wait for the server to close.
func runServer(ctx context.Context, cfg *servercfg.DoltgresConfig, dEnv *env.DoltEnv, protocolListenerFactory server.ProtocolListenerFunc) (*svcs.Controller, error) {
	engineVars, err := initialization.NewPostgresEngineVariables(dEnv, cfg)
	if err != nil {
		return nil, err
	}

	if dEnv.HasDoltDataDir() {
		cwd, _ := dEnv.FS.Abs(".")
		return nil, errors.Errorf("Cannot start a server within a directory containing a Dolt or Doltgres database. "+
			"To use the current directory (%s) as a database, start the server from the parent directory.", cwd)
	}

	defer tempfiles.MovableTempFileProvider.Clean()

	if err := engineVars.System.SetGlobal(sql.NewContextWithVariables(ctx, engineVars), dsess.DoltStatsEnabled, true); err != nil {
		return nil, err
	}

	err = dsess.InitPersistedSystemVarsWithRegistry(engineVars.System, dEnv)
	if err != nil {
		return nil, errors.Errorf("failed to load persisted system variables: %w", err)
	}

	ssCfg := cfg.ToSqlServerConfig()
	// Configuration is applied before engine construction using its eventual variable owner.
	err = doltservercfg.ApplySystemVariables(sql.NewContextWithVariables(ctx, engineVars), ssCfg, engineVars.System)
	if err != nil {
		return nil, err
	}

	// We need a username and password for many SQL commands, so set defaults if they don't exist
	user, _ := auth.GetSuperUserAndPassword()
	dEnv.Config.SetFailsafes(map[string]string{
		config.UserNameKey:  user,
		config.UserEmailKey: fmt.Sprintf(DefUserEmailFmt, user),
	})

	// Reload the dolt environment with the correct data dir that was specified in the configuration.
	// This initial dEnv instance is loaded for the current working directory.
	dataDirFs, err := dEnv.FS.WithWorkingDir(ssCfg.DataDir())
	if err != nil {
		return nil, err
	}
	dEnv = env.Load(ctx, dEnv.GetUserHomeDir, dataDirFs, doltdb.LocalDirDoltDB, dEnv.Version)

	// Determine whether we need to initialize the default database
	initializeDefaultDatabase := true
	mrEnv, err := env.MultiEnvForDirectory(ctx, dataDirFs, dEnv)
	if err != nil {
		return nil, err
	}
	mrEnv.Iter(func(_ string, _ *env.DoltEnv) (stop bool, err error) {
		initializeDefaultDatabase = false
		return true, nil
	})

	if !cfg.SkipStartupIntegrityCheck() {
		if err = runStartupIntegrityCheck(ctx, mrEnv); err != nil {
			return nil, err
		}
	}

	// Doltgres-specific engine initialization runs after the engine is constructed but before the server accepts
	// any connections: hooking auth (auth.db) into cluster replication, and creating the default database on a
	// first run. The latter must happen before connections are accepted because `CREATE DATABASE` is
	// non-transactional and non-atomic, so other clients could connect to a partially-created database otherwise.
	// This problem exists in Dolt as well, but Dolt doesn't auto-create a database on init.
	engineInitializer := doltgresEngineInitializer{
		createDefaultDatabase: initializeDefaultDatabase,
	}

	controller := svcs.NewController()
	newCtx, cancelF := context.WithCancel(ctx)
	go func() {
		// Here we only forward along the SIGINT if the server starts
		// up successfully.  If the service does not start up
		// successfully, or if WaitForStart() blocks indefinitely, then
		// startServer() should have returned an error and we do not
		// need to Stop the running server or deal with our canceled
		// parent context.
		if controller.WaitForStart() == nil {
			<-ctx.Done()
			controller.Stop()
			cancelF()
		}
	}()

	sqlserver.ConfigureServices(&sqlserver.Config{
		Version:                 Version,
		ServerConfig:            ssCfg,
		Controller:              controller,
		DoltEnv:                 dEnv,
		ProtocolListenerFactory: protocolListenerFactory,
		ProviderFactory:         DoltgresProviderFactory{},
		EngineInitializer:       engineInitializer,
		EngineVariables:         engineVars,
	})
	go controller.Start(newCtx)

	err = controller.WaitForStart()
	if err != nil {
		return nil, err
	}

	// TODO: shutdown replication cleanly when we stop the server
	_, err = startReplication(cfg, ssCfg)
	if err != nil {
		controller.Stop()
		return nil, err
	}

	return controller, nil
}

// doltgresEngineInitializer performs Doltgres-specific engine initialization. It runs via
// sqlserver.Config.EngineInitializer, after the engine has been constructed but before the server accepts any
// connections. It hooks the Doltgres auth database into cluster replication when cluster replication is
// configured, and creates the default database on a first run against an empty data dir (so that no client can
// observe, or interfere with, a partially created default database).
type doltgresEngineInitializer struct {
	createDefaultDatabase bool
}

var _ sqlserver.EngineInitializer = doltgresEngineInitializer{}

// InitializeEngine implements sqlserver.EngineInitializer.
func (i doltgresEngineInitializer) InitializeEngine(ctx context.Context, se *engine.SqlEngine) error {
	if err := configureAuthReplication(ctx, se.ClusterController()); err != nil {
		return err
	}
	if err := migrateLegacyPrivileges(ctx, se); err != nil {
		return err
	}
	if i.createDefaultDatabase {
		return initializeDefaultDatabase(ctx, se)
	}
	return nil
}

// migrateLegacyPrivileges assigns privileges from an auth database written before privileges were scoped to a database
// to every database on the server. This must happen before the server accepts connections, as such privileges grant
// nothing until they are migrated. See auth.MigrateLegacyPrivileges.
func migrateLegacyPrivileges(ctx context.Context, se *engine.SqlEngine) error {
	auth.SetDatabaseLister(func() ([]string, error) {
		sqlCtx, err := se.NewDefaultContext(ctx)
		if err != nil {
			return nil, err
		}
		defer sql.SessionEnd(sqlCtx.Session)
		var names []string
		for _, db := range se.GetUnderlyingEngine().Analyzer.Catalog.AllDatabases(sqlCtx) {
			name := db.Name()
			if strings.EqualFold(name, sql.InformationSchemaDatabaseName) {
				continue
			}
			names = append(names, name)
		}
		return names, nil
	})
	migrated, err := auth.MigrateLegacyPrivileges()
	if err != nil {
		return err
	}
	if migrated > 0 {
		logrus.Infof("Assigned %d privilege entries from an earlier version of the auth database to every database", migrated)
	}
	return nil
}

// initializeDefaultDatabase creates the default database on a first run against an empty data dir.
func initializeDefaultDatabase(ctx context.Context, se *engine.SqlEngine) error {
	user, _ := auth.GetSuperUserAndPassword()
	dbName := getDefaultDatabaseName(user)

	sqlCtx, err := se.NewDefaultContext(ctx)
	if err != nil {
		return err
	}
	// The session must run as the doltgres superuser: unlike Dolt, doltgres has
	// no "root" user, so NewLocalContext's default client would be rejected.
	sqlCtx.Session.SetClient(sql.Client{User: user, Address: "localhost", Capabilities: 0})
	if err := auth.InitializeSessionIdentity(sqlCtx.Session, user); err != nil {
		return err
	}
	defer sql.SessionEnd(sqlCtx.Session)
	sql.SessionCommandBegin(sqlCtx.Session)
	defer sql.SessionCommandEnd(sqlCtx.Session)

	_, iter, _, err := se.Query(sqlCtx, fmt.Sprintf("CREATE DATABASE %s;", dbName))
	if err != nil {
		// Ignore CREATE DATABASE errors if the server is read-only. This happens while bootstrapping a read replica.
		if sql.ErrReadOnly.Is(err) {
			return nil
		}
		return err
	}
	_, err = sql.RowIterToRows(sqlCtx, iter)
	return err
}

// getDefaultDatabaseName returns the name of the default database to create on first server start.
// If the environment variable DOLTGRES_DB is set, that value is used. Otherwise, the username is used.
// The username is in turn configured with the environment variable DOLTGRES_USER, defaulting to "postgres".
func getDefaultDatabaseName(userName string) string {
	defaultDbName := os.Getenv(DefaultDbNameEnvVar)
	if defaultDbName != "" {
		return defaultDbName
	}
	return userName
}

// startReplication begins the background thread that replicates from Postgres, if one is configured.
func startReplication(cfg *servercfg.DoltgresConfig, ssCfg doltservercfg.ServerConfig) (*logrepl.LogicalReplicator, error) {
	if cfg.PostgresReplicationConfig == nil {
		return nil, nil
	} else if cfg.PostgresReplicationConfig.PostgresDatabase == nil || *cfg.PostgresReplicationConfig.PostgresDatabase == "" {
		return nil, errors.Errorf("postgres replication database must be specified and not empty for replication")
	} else if cfg.PostgresReplicationConfig.PostgresUser == nil || *cfg.PostgresReplicationConfig.PostgresUser == "" {
		return nil, errors.Errorf("postgres replication user must be specified and not empty for replication")
	} else if cfg.PostgresReplicationConfig.PostgresPassword == nil || *cfg.PostgresReplicationConfig.PostgresPassword == "" {
		return nil, errors.Errorf("postgres replication password must be specified and not empty for replication")
	} else if cfg.PostgresReplicationConfig.PostgresPort == nil || *cfg.PostgresReplicationConfig.PostgresPort == 0 {
		return nil, errors.Errorf("postgres replication port must be specified and non-zero for replication")
	} else if cfg.PostgresReplicationConfig.SlotName == nil || *cfg.PostgresReplicationConfig.SlotName == "" {
		return nil, errors.Errorf("postgres replication slot name must be specified and not empty for replication")
	}

	walFilePath := filepath.Join(ssCfg.CfgDir(), "pg_wal_location")
	primaryDns := fmt.Sprintf(
		"postgres://%s:%s@%s:%d/%s",
		*cfg.PostgresReplicationConfig.PostgresUser,
		*cfg.PostgresReplicationConfig.PostgresPassword,
		*cfg.PostgresReplicationConfig.PostgresServerAddress,
		*cfg.PostgresReplicationConfig.PostgresPort,
		*cfg.PostgresReplicationConfig.PostgresDatabase,
	)

	replicationDns := fmt.Sprintf(
		"postgres://%s:%s@localhost:%d/%s",
		ssCfg.User(),
		ssCfg.Password(),
		ssCfg.Port(),
		"postgres", // TODO: this needs to come from config
	)

	replicator, err := logrepl.NewLogicalReplicator(walFilePath, primaryDns, replicationDns)
	if err != nil {
		return nil, err
	}

	cli.Println("Starting replication")
	go replicator.StartReplication(*cfg.PostgresReplicationConfig.SlotName)
	return replicator, nil
}

// configCliContext is a minimal implementation of CliContext that only supports Config()
type configCliContext struct {
	dEnv *env.DoltEnv
}

func (c configCliContext) Config() *env.DoltCliConfig {
	return c.dEnv.Config
}

func (c configCliContext) GlobalArgs() *argparser.ArgParseResults {
	panic("ConfigCliContext does not support GlobalArgs()")
}

func (c configCliContext) QueryEngine(ctx context.Context, _ ...cli.LateBindQueryistOption) (cli.QueryEngineResult, error) {
	return cli.QueryEngineResult{}, errors.Errorf("ConfigCliContext does not support QueryEngine()")
}

func (c configCliContext) WorkingDir() filesys.Filesys {
	panic("runtime error:ConfigCliContext does not support WorkingDir() in this context")
}

func (c configCliContext) Close() {}

var _ cli.CliContext = configCliContext{}
