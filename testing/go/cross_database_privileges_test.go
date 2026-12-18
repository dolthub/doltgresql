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

package _go

import (
	"errors"
	"fmt"
	"testing"

	"github.com/dolthub/go-mysql-server/sql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
)

// TestCrossDatabasePrivileges verifies that privileges granted or revoked in one database do not apply to objects with
// the same names in other databases, and that referencing another database requires CONNECT on it.
func TestCrossDatabasePrivileges(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "table privileges apply only to the database they were granted in",
			SetUpScript: []string{
				"CREATE DATABASE beta;",
				"USE beta;",
				"CREATE TABLE events (id INT PRIMARY KEY, marker TEXT);",
				"INSERT INTO events VALUES (1, 'beta');",
				"CREATE SCHEMA data;",
				"CREATE TABLE data.events (id INT PRIMARY KEY);",
				"USE postgres;",
				"CREATE TABLE events (id INT PRIMARY KEY, marker TEXT);",
				"INSERT INTO events VALUES (1, 'postgres');",
				"CREATE SCHEMA data;",
				"CREATE TABLE data.events (id INT PRIMARY KEY);",
				"CREATE USER u PASSWORD 'pw';",
				"GRANT SELECT, INSERT, DELETE ON events TO u;",
				"GRANT SELECT ON ALL TABLES IN SCHEMA data TO u;",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "SELECT marker FROM events;",
					Username: "u",
					Password: "pw",
					Expected: []sql.Row{{"postgres"}},
				},
				{
					Query:    "SELECT * FROM data.events;",
					Username: "u",
					Password: "pw",
					Expected: []sql.Row{},
				},
				{
					Query:       "SELECT marker FROM beta.public.events;",
					Username:    "u",
					Password:    "pw",
					ExpectedErr: "permission denied for table events",
				},
				{
					Query:       "INSERT INTO beta.public.events VALUES (2, 'u');",
					Username:    "u",
					Password:    "pw",
					ExpectedErr: "permission denied for table events",
				},
				{
					Query:       "DELETE FROM beta.public.events;",
					Username:    "u",
					Password:    "pw",
					ExpectedErr: "permission denied for table events",
				},
				{
					Query:       "SELECT * FROM beta.data.events;",
					Username:    "u",
					Password:    "pw",
					ExpectedErr: "permission denied for table events",
				},
				{
					Query:    "SELECT has_table_privilege('u', 'events', 'SELECT');",
					Expected: []sql.Row{{"t"}},
				},
				{
					// A grant in beta applies only to beta
					Query: "USE beta;",
				},
				{
					Query:    "SELECT has_table_privilege('u', 'events', 'SELECT');",
					Expected: []sql.Row{{"f"}},
				},
				{
					Query: "GRANT SELECT ON events TO u;",
				},
				{
					Query:    "SELECT marker FROM beta.public.events;",
					Username: "u",
					Password: "pw",
					Expected: []sql.Row{{"beta"}},
				},
				{
					Query:       "INSERT INTO beta.public.events VALUES (2, 'u');",
					Username:    "u",
					Password:    "pw",
					ExpectedErr: "permission denied for table events",
				},
				{
					// A revocation in beta leaves the privilege in postgres
					Query: "REVOKE SELECT ON events FROM u;",
				},
				{
					Query:       "SELECT marker FROM beta.public.events;",
					Username:    "u",
					Password:    "pw",
					ExpectedErr: "permission denied for table events",
				},
				{
					Query:    "SELECT marker FROM events;",
					Username: "u",
					Password: "pw",
					Expected: []sql.Row{{"postgres"}},
				},
				{
					Query:    "SELECT marker FROM postgres.public.events;",
					Username: "u",
					Password: "pw",
					Expected: []sql.Row{{"postgres"}},
				},
				{
					Query: "USE postgres;",
				},
			},
		},
		{
			Name: "referencing another database requires CONNECT",
			SetUpScript: []string{
				"CREATE DATABASE beta;",
				"USE beta;",
				"CREATE TABLE t (v INT);",
				"INSERT INTO t VALUES (1);",
				"GRANT SELECT ON t TO PUBLIC;",
				"USE postgres;",
				"CREATE USER u PASSWORD 'pw';",
			},
			Assertions: []ScriptTestAssertion{
				{
					// PUBLIC has CONNECT on every database by default
					Query:    "SELECT * FROM beta.public.t;",
					Username: "u",
					Password: "pw",
					Expected: []sql.Row{{1}},
				},
				{
					Query: "REVOKE CONNECT ON DATABASE beta FROM PUBLIC;",
				},
				{
					Query:           "SELECT * FROM beta.public.t;",
					Username:        "u",
					Password:        "pw",
					ExpectedErr:     `permission denied for database "beta"`,
					ExpectedErrCode: "42501",
				},
				{
					Query:       `SELECT * FROM "beta/main".public.t;`,
					Username:    "u",
					Password:    "pw",
					ExpectedErr: `permission denied for database "beta"`,
				},
				{
					Query:       "USE beta;",
					Username:    "u",
					Password:    "pw",
					ExpectedErr: `permission denied for database "beta"`,
				},
				{
					Query:       "SET database TO 'beta';",
					Username:    "u",
					Password:    "pw",
					ExpectedErr: `permission denied for database "beta"`,
				},
				{
					// Superusers may always connect
					Query:    "SELECT * FROM beta.public.t;",
					Expected: []sql.Row{{1}},
				},
				{
					Query: "GRANT CONNECT ON DATABASE beta TO u;",
				},
				{
					Query:    "SELECT * FROM beta.public.t;",
					Username: "u",
					Password: "pw",
					Expected: []sql.Row{{1}},
				},
				{
					Query:    "USE beta;",
					Username: "u",
					Password: "pw",
				},
				{
					Query:    "SELECT * FROM t;",
					Username: "u",
					Password: "pw",
					Expected: []sql.Row{{1}},
				},
				{
					Query:    "USE postgres;",
					Username: "u",
					Password: "pw",
				},
				{
					Query: "REVOKE CONNECT ON DATABASE beta FROM u;",
				},
				{
					Query:       "SELECT * FROM beta.public.t;",
					Username:    "u",
					Password:    "pw",
					ExpectedErr: `permission denied for database "beta"`,
				},
			},
		},
		{
			Name: "dropping a database removes its privileges",
			SetUpScript: []string{
				"CREATE USER u PASSWORD 'pw';",
				"CREATE DATABASE beta;",
				"USE beta;",
				"CREATE TABLE t (v INT);",
				"GRANT SELECT ON t TO u;",
				"REVOKE CONNECT ON DATABASE beta FROM PUBLIC;",
				"GRANT CONNECT ON DATABASE beta TO u;",
				"USE postgres;",
				"DROP DATABASE beta;",
				"CREATE DATABASE beta;",
				"USE beta;",
				"CREATE TABLE t (v INT);",
				"USE postgres;",
			},
			Assertions: []ScriptTestAssertion{
				{
					// The new database has the default privileges, so PUBLIC may connect, but the grant on the old table
					// is gone
					Query:       "SELECT * FROM beta.public.t;",
					Username:    "u",
					Password:    "pw",
					ExpectedErr: "permission denied for table t",
				},
			},
		},
		{
			Name: "default privileges apply only to the database they were altered in",
			SetUpScript: []string{
				"CREATE USER u PASSWORD 'pw';",
				"CREATE DATABASE beta;",
				"ALTER DEFAULT PRIVILEGES GRANT SELECT ON TABLES TO u;",
				"CREATE TABLE t (v INT);",
				"USE beta;",
				"CREATE TABLE t (v INT);",
				"USE postgres;",
				"CREATE TABLE beta.public.t2 (v INT);",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "SELECT * FROM t;",
					Username: "u",
					Password: "pw",
					Expected: []sql.Row{},
				},
				{
					Query:       "SELECT * FROM beta.public.t;",
					Username:    "u",
					Password:    "pw",
					ExpectedErr: "permission denied for table t",
				},
				{
					// Tables created in another database receive that database's default privileges
					Query:       "SELECT * FROM beta.public.t2;",
					Username:    "u",
					Password:    "pw",
					ExpectedErr: "permission denied for table t2",
				},
			},
		},
	})
}

// TestConnectPrivilegeOnStartup verifies that connecting to a database requires CONNECT on it, as in Postgres.
func TestConnectPrivilegeOnStartup(t *testing.T) {
	ctx, conn, controller := CreateServer(t, "postgres")
	defer func() {
		conn.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()
	port := conn.Default.Config().Port
	for _, statement := range []string{
		"CREATE DATABASE beta;",
		"CREATE USER u PASSWORD 'pw';",
	} {
		_, err := conn.Default.Exec(ctx, statement)
		require.NoError(t, err)
	}
	connect := func(database string) (*pgx.Conn, error) {
		return pgx.Connect(ctx, fmt.Sprintf("postgres://u:pw@127.0.0.1:%d/%s", port, database))
	}

	// PUBLIC has CONNECT by default
	c, err := connect("beta")
	require.NoError(t, err)
	require.NoError(t, c.Close(ctx))

	_, err = conn.Default.Exec(ctx, "REVOKE CONNECT ON DATABASE beta FROM PUBLIC;")
	require.NoError(t, err)
	_, err = connect("beta")
	require.Error(t, err)
	var pgErr *pgconn.PgError
	require.True(t, errors.As(err, &pgErr), "expected a PgError, got %T: %v", err, err)
	require.Equal(t, "FATAL", pgErr.Severity)
	require.Equal(t, "42501", pgErr.Code)
	require.Equal(t, `permission denied for database "beta"`, pgErr.Message)
	require.Equal(t, "User does not have CONNECT privilege.", pgErr.Detail)
	_, err = connect("beta/main")
	require.Error(t, err)

	// Other databases are unaffected
	c, err = connect("postgres")
	require.NoError(t, err)
	require.NoError(t, c.Close(ctx))

	_, err = conn.Default.Exec(ctx, "GRANT CONNECT ON DATABASE beta TO u;")
	require.NoError(t, err)
	c, err = connect("beta")
	require.NoError(t, err)
	require.NoError(t, c.Close(ctx))

	// A database that does not exist is still reported as such
	_, err = connect("missing")
	require.Error(t, err)
	require.True(t, errors.As(err, &pgErr))
	require.Equal(t, "3D000", pgErr.Code)
}
