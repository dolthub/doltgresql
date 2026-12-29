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

func TestTableCreatorPrivileges(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "table creator can INSERT, SELECT, UPDATE, DELETE, GRANT, and DROP own table without explicit superuser grant",
			SetUpScript: []string{
				`CREATE USER supabase_storage_admin NOINHERIT CREATEROLE LOGIN NOREPLICATION PASSWORD 'repro-only';`,
				`CREATE USER other_user LOGIN PASSWORD 'repro-only';`,
				`CREATE SCHEMA storage;`,
				`GRANT ALL ON SCHEMA storage TO supabase_storage_admin WITH GRANT OPTION;`,
				`GRANT USAGE, CREATE ON SCHEMA storage TO other_user;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `CREATE TABLE storage.migrations (id integer PRIMARY KEY, name text);`,
					Username: `supabase_storage_admin`,
					Password: `repro-only`,
					Expected: []sql.Row{},
				},
				{
					Query:    `INSERT INTO storage.migrations (id, name) VALUES (0, 'create-migrations-table');`,
					Username: `supabase_storage_admin`,
					Password: `repro-only`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT id, name FROM storage.migrations;`,
					Username: `supabase_storage_admin`,
					Password: `repro-only`,
					Expected: []sql.Row{{0, "create-migrations-table"}},
				},
				{
					Query:    `UPDATE storage.migrations SET name = 'updated' WHERE id = 0;`,
					Username: `supabase_storage_admin`,
					Password: `repro-only`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT id, name FROM storage.migrations;`,
					Username: `supabase_storage_admin`,
					Password: `repro-only`,
					Expected: []sql.Row{{0, "updated"}},
				},
				{
					Query:       `SELECT id FROM storage.migrations;`,
					Username:    `other_user`,
					Password:    `repro-only`,
					ExpectedErr: `permission denied for table migrations`,
				},
				{
					// CREATE TABLE IF NOT EXISTS by another role must not grant privileges on an existing table.
					Query:    `CREATE TABLE IF NOT EXISTS storage.migrations (id integer PRIMARY KEY, name text);`,
					Username: `other_user`,
					Password: `repro-only`,
					Expected: []sql.Row{},
				},
				{
					Query:       `SELECT id FROM storage.migrations;`,
					Username:    `other_user`,
					Password:    `repro-only`,
					ExpectedErr: `permission denied for table migrations`,
				},
				{
					// Creator holds grant option and can grant SELECT to another user.
					Query:    `GRANT SELECT ON storage.migrations TO other_user;`,
					Username: `supabase_storage_admin`,
					Password: `repro-only`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT id, name FROM storage.migrations;`,
					Username: `other_user`,
					Password: `repro-only`,
					Expected: []sql.Row{{0, "updated"}},
				},
				{
					Query:    `DELETE FROM storage.migrations WHERE id = 0;`,
					Username: `supabase_storage_admin`,
					Password: `repro-only`,
					Expected: []sql.Row{},
				},
				{
					Query:    `DROP TABLE storage.migrations;`,
					Username: `supabase_storage_admin`,
					Password: `repro-only`,
					Expected: []sql.Row{},
				},
			},
		},
	})
}
