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
	"testing"

	"github.com/dolthub/go-mysql-server/sql"
)

// TestCrossDatabasePrivileges verifies that privileges granted or revoked in one database do not apply to objects with
// the same names in other databases.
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
			Name: "dropping a database removes its privileges",
			SetUpScript: []string{
				"CREATE USER u PASSWORD 'pw';",
				"CREATE DATABASE beta;",
				"USE beta;",
				"CREATE TABLE t (v INT);",
				"GRANT SELECT ON t TO u;",
				"USE postgres;",
				"DROP DATABASE beta;",
				"CREATE DATABASE beta;",
				"USE beta;",
				"CREATE TABLE t (v INT);",
				"USE postgres;",
			},
			Assertions: []ScriptTestAssertion{
				{
					// The grant on the old table is gone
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
