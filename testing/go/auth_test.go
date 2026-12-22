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

package _go

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dolthub/dolt/go/libraries/doltcore/doltdb"
	"github.com/dolthub/dolt/go/libraries/doltcore/env"
	"github.com/dolthub/dolt/go/libraries/utils/filesys"
	"github.com/dolthub/go-mysql-server/sql"

	"github.com/dolthub/doltgresql/server"
	"github.com/dolthub/doltgresql/server/auth"
	"github.com/dolthub/doltgresql/server/functions"
)

const (
	authTestSuperUser = "auth_test_super"
	authTestSuperPass = "auth_test_spass"
	authTestBasicUser = "auth_test_basic"
	authTestBasicPass = "auth_test_bpass"
)

var (
	authTestCreateSuperUser = fmt.Sprintf("create user if not exists '%s' with superuser password '%s';", authTestSuperUser, authTestSuperPass)
	authTestCreateBasicUser = fmt.Sprintf("create user if not exists '%s' with password '%s'", authTestBasicUser, authTestBasicPass)
)

func TestAuthTests(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: `Simple CREATE USER and DROP USER`,
			Assertions: []ScriptTestAssertion{
				{
					Query:       `SELECT 1;`,
					Username:    `user1`,
					Password:    `hello`,
					ExpectedErr: `authentication failed`,
				},
				{
					Query:    `CREATE USER user1 PASSWORD 'hello';`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT 2;`,
					Username: `user1`,
					Password: `hello`,
					Expected: []sql.Row{{2}},
				},
				{
					Query:    `DROP USER user1;`,
					Expected: []sql.Row{},
				},
				{
					Query:       `SELECT 3;`,
					Username:    `user1`,
					Password:    `hello`,
					ExpectedErr: `authentication failed`,
				},
			},
		},
		{
			Name: `ALTER PASSWORD`,
			Assertions: []ScriptTestAssertion{
				{
					Query:    `CREATE USER user1 PASSWORD 'something';`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT 1;`,
					Username: `user1`,
					Password: `something`,
					Expected: []sql.Row{{1}},
				},
				{
					Query:    `ALTER USER user1 PASSWORD 'another_thing';`,
					Expected: []sql.Row{},
				},
				{
					Query:       `SELECT 2;`,
					Username:    `user1`,
					Password:    `something`,
					ExpectedErr: `authentication failed`,
				},
				{
					Query:    `SELECT 3;`,
					Username: `user1`,
					Password: `another_thing`,
					Expected: []sql.Row{{3}},
				},
				{ // No password will work, the user is effectively unable to be accessed with password-based auth
					Query:    `ALTER USER user1 WITH PASSWORD NULL;`,
					Expected: []sql.Row{},
				},
				{
					Query:       `SELECT 4;`,
					Username:    `user1`,
					Password:    `something`,
					ExpectedErr: `authentication failed`,
				},
				{
					Query:       `SELECT 5;`,
					Username:    `user1`,
					Password:    `another_thing`,
					ExpectedErr: `authentication failed`,
				},
				{
					Query:       `SELECT 6;`,
					Username:    `user1`,
					Password:    ``, // Even the empty password won't work
					ExpectedErr: `authentication failed`,
				},
				{
					Query:    `ALTER USER user1 PASSWORD 'different484';`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT 7;`,
					Username: `user1`,
					Password: `different484`,
					Expected: []sql.Row{{7}},
				},
			},
		},
		{
			Name: `ALTER LOGIN`,
			Assertions: []ScriptTestAssertion{
				{ // By default, roles cannot be logged into
					Query:    `CREATE ROLE user1 PASSWORD 'pass1';`,
					Expected: []sql.Row{},
				},
				{ // Users can be logged into by default, this is the only difference between roles and users
					Query:    `CREATE USER user2 PASSWORD 'pass2';`,
					Expected: []sql.Row{},
				},
				{ // A role with LOGIN defined is exactly equivalent to a default user
					Query:    `CREATE ROLE user3 PASSWORD 'pass3' LOGIN;`,
					Expected: []sql.Row{},
				},
				{ // A user with NOLOGIN defined is exactly equivalent to a default role
					Query:    `CREATE USER user4 PASSWORD 'pass4' NOLOGIN;`,
					Expected: []sql.Row{},
				},
				{
					Query:       `SELECT 1;`,
					Username:    `user1`,
					Password:    `pass1`,
					ExpectedErr: `authentication failed`,
				},
				{
					Query:    `SELECT 2;`,
					Username: `user2`,
					Password: `pass2`,
					Expected: []sql.Row{{2}},
				},
				{
					Query:    `SELECT 3;`,
					Username: `user3`,
					Password: `pass3`,
					Expected: []sql.Row{{3}},
				},
				{
					Query:       `SELECT 4;`,
					Username:    `user4`,
					Password:    `pass4`,
					ExpectedErr: `authentication failed`,
				},
				{ // We'll flip LOGIN/NOLOGIN statuses
					Query:    `ALTER USER user1 WITH LOGIN;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `ALTER USER user2 WITH NOLOGIN;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT 5;`,
					Username: `user1`,
					Password: `pass1`,
					Expected: []sql.Row{{5}},
				},
				{
					Query:       `SELECT 6;`,
					Username:    `user2`,
					Password:    `pass2`,
					ExpectedErr: `authentication failed`,
				},
			},
		},
		{
			Name: `CREATE USER IF NOT EXISTS`,
			Assertions: []ScriptTestAssertion{
				{
					Query:       `SELECT 1;`,
					Username:    `user1`,
					Password:    `hello`,
					ExpectedErr: `authentication failed`,
				},
				{
					Query:    `CREATE USER user1 PASSWORD 'hello1';`,
					Expected: []sql.Row{},
				},
				{
					Query:       `CREATE USER user1 PASSWORD 'hello2';`,
					ExpectedErr: `already exists`,
				},
				{
					Query:    `CREATE USER IF NOT EXISTS user1 PASSWORD 'hello3';`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT 2;`,
					Username: `user1`,
					Password: `hello1`,
					Expected: []sql.Row{{2}},
				},
				{
					Query:    `CREATE ROLE IF NOT EXISTS user2 PASSWORD 'hi1' LOGIN;`,
					Expected: []sql.Row{},
				},
				{
					Query:       `CREATE ROLE user2 PASSWORD 'hi2' LOGIN;`,
					ExpectedErr: `already exists`,
				},
				{
					Query:    `CREATE ROLE IF NOT EXISTS user2 PASSWORD 'hi3' LOGIN;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT 3;`,
					Username: `user2`,
					Password: `hi1`,
					Expected: []sql.Row{{3}},
				},
			},
		},
		{
			Name: `DROP USER IF EXISTS`,
			Assertions: []ScriptTestAssertion{
				{
					Query:    `CREATE USER user1 PASSWORD 'hello1';`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CREATE USER user2 PASSWORD 'hello2';`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT 1;`,
					Username: `user1`,
					Password: `hello1`,
					Expected: []sql.Row{{1}},
				},
				{
					Query:    `SELECT 2;`,
					Username: `user2`,
					Password: `hello2`,
					Expected: []sql.Row{{2}},
				},
				{
					Query:    `DROP USER user1;`,
					Expected: []sql.Row{},
				},
				{
					Query:       `DROP USER user1;`,
					ExpectedErr: `does not exist`,
				},
				{
					Query:    `DROP USER IF EXISTS user1;`,
					Expected: []sql.Row{},
				},
				{
					Query:       `SELECT 3;`,
					Username:    `user1`,
					Password:    `hello1`,
					ExpectedErr: `authentication failed`,
				},
				{
					Query:    `DROP ROLE IF EXISTS user2;`,
					Expected: []sql.Row{},
				},
				{
					Query:       `DROP ROLE user2;`,
					ExpectedErr: `does not exist`,
				},
				{
					Query:    `DROP ROLE IF EXISTS user2;`,
					Expected: []sql.Row{},
				},
				{
					Query:       `SELECT 4;`,
					Username:    `user2`,
					Password:    `hello2`,
					ExpectedErr: `authentication failed`,
				},
			},
		},
		{
			Name: `DROP USER with multiple users`,
			Assertions: []ScriptTestAssertion{
				{
					Query:    `CREATE USER user1 PASSWORD 'hello1';`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CREATE USER user2 PASSWORD 'hello2';`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CREATE USER user3 PASSWORD 'hello3';`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT 1;`,
					Username: `user1`,
					Password: `hello1`,
					Expected: []sql.Row{{1}},
				},
				{
					Query:    `SELECT 2;`,
					Username: `user2`,
					Password: `hello2`,
					Expected: []sql.Row{{2}},
				},
				{
					Query:    `SELECT 3;`,
					Username: `user3`,
					Password: `hello3`,
					Expected: []sql.Row{{3}},
				},
				{
					Query:    `DROP USER user1, user3;`,
					Expected: []sql.Row{},
				},
				{
					Query:       `SELECT 4;`,
					Username:    `user1`,
					Password:    `hello1`,
					ExpectedErr: `authentication failed`,
				},
				{
					Query:    `SELECT 5;`,
					Username: `user2`,
					Password: `hello2`,
					Expected: []sql.Row{{5}},
				},
				{
					Query:       `SELECT 6;`,
					Username:    `user3`,
					Password:    `hello3`,
					ExpectedErr: `authentication failed`,
				},
			},
		},
		{
			Name: `DROP ROLE removes all inherited privileges`,
			SetUpScript: []string{
				`CREATE TABLE drop_role_table (v integer);`,
				`INSERT INTO drop_role_table VALUES (1);`,
				`CREATE SEQUENCE drop_role_sequence;`,
				// EXECUTE on functions is granted to PUBLIC by default, so it must be revoked for this test
				`ALTER DEFAULT PRIVILEGES REVOKE EXECUTE ON FUNCTIONS FROM PUBLIC;`,
				`CREATE FUNCTION drop_role_routine() RETURNS integer AS $$ BEGIN RETURN 1; END; $$ LANGUAGE plpgsql;`,
				`CREATE ROLE dropped_group;`,
				`CREATE USER surviving_member PASSWORD 'password';`,
				`GRANT CREATE ON DATABASE postgres TO dropped_group;`,
				`GRANT CREATE ON SCHEMA public TO dropped_group;`,
				`GRANT SELECT ON drop_role_table TO dropped_group;`,
				`GRANT USAGE ON SEQUENCE drop_role_sequence TO dropped_group;`,
				`GRANT EXECUTE ON FUNCTION drop_role_routine() TO dropped_group;`,
				`GRANT dropped_group TO surviving_member;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `CREATE TABLE drop_role_schema_table (v integer);`,
					Username: `surviving_member`,
					Password: `password`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT * FROM drop_role_table;`,
					Username: `surviving_member`,
					Password: `password`,
					Expected: []sql.Row{{1}},
				},
				{
					Query:    `SELECT nextval('drop_role_sequence');`,
					Username: `surviving_member`,
					Password: `password`,
					Expected: []sql.Row{{int64(1)}},
				},
				{
					Query:    `SELECT drop_role_routine();`,
					Username: `surviving_member`,
					Password: `password`,
					Expected: []sql.Row{{1}},
				},
				{
					Query:    `DROP ROLE dropped_group;`,
					Expected: []sql.Row{},
				},
				{
					Query:       `CREATE TABLE drop_role_denied_schema_table (v integer);`,
					Username:    `surviving_member`,
					Password:    `password`,
					ExpectedErr: `permission denied for schema`,
				},
				{
					Query:       `SELECT * FROM drop_role_table;`,
					Username:    `surviving_member`,
					Password:    `password`,
					ExpectedErr: `permission denied for table`,
				},
				{
					Query:       `SELECT nextval('drop_role_sequence');`,
					Username:    `surviving_member`,
					Password:    `password`,
					ExpectedErr: `permission denied`,
				},
				{
					Query:       `SELECT drop_role_routine();`,
					Username:    `surviving_member`,
					Password:    `password`,
					ExpectedErr: `permission denied`,
				},
			},
		},
		{
			Name: `CREATE DATABASE authorization`,
			SetUpScript: []string{
				`CREATE ROLE demo LOGIN PASSWORD 'password';`,
				`GRANT ALL PRIVILEGES ON DATABASE postgres TO demo;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT rolsuper, rolcreatedb, rolcreaterole FROM pg_roles WHERE rolname = 'demo';`,
					Expected: []sql.Row{{"f", "f", "f"}},
				},
				{
					Query:           `CREATE DATABASE made_by_demo;`,
					Username:        `demo`,
					Password:        `password`,
					ExpectedErr:     `permission denied to create database`,
					ExpectedErrCode: "42501",
				},
				{
					Query:    `SELECT datname FROM pg_database WHERE datname = 'made_by_demo';`,
					Expected: []sql.Row{},
				},
				{Query: `ALTER ROLE demo CREATEDB;`},
				{
					Query:    `CREATE DATABASE made_by_demo;`,
					Username: `demo`,
					Password: `password`,
				},
				{Query: `ALTER ROLE demo NOCREATEDB;`},
				{
					Query:           `CREATE DATABASE denied_after_revoke;`,
					Username:        `demo`,
					Password:        `password`,
					ExpectedErr:     `permission denied to create database`,
					ExpectedErrCode: "42501",
				},
				{Query: `DROP DATABASE made_by_demo;`},
				{Query: `ALTER ROLE demo SUPERUSER;`},
				{
					Query:    `CREATE DATABASE made_by_super;`,
					Username: `demo`,
					Password: `password`,
				},
				{Query: `DROP DATABASE made_by_super;`},
			},
		},
		{
			Name: `DROP DATABASE authorization`,
			SetUpScript: []string{
				`CREATE DATABASE victim;`,
				`CREATE ROLE demo LOGIN PASSWORD 'password';`,
				`GRANT ALL PRIVILEGES ON DATABASE victim TO demo;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:           `DROP DATABASE victim;`,
					Username:        `demo`,
					Password:        `password`,
					ExpectedErr:     `must be owner of database victim`,
					ExpectedErrCode: "42501",
				},
				{
					Query:           `DROP DATABASE IF EXISTS victim;`,
					Username:        `demo`,
					Password:        `password`,
					ExpectedErr:     `must be owner of database victim`,
					ExpectedErrCode: "42501",
				},
				{
					Query:    `DROP DATABASE IF EXISTS missing_database;`,
					Username: `demo`,
					Password: `password`,
				},
				{
					Query:       `DROP DATABASE missing_database;`,
					Username:    `demo`,
					Password:    `password`,
					ExpectedErr: `database not found: missing_database`,
				},
				{Query: `ALTER ROLE demo CREATEDB;`},
				{
					Query:           `DROP DATABASE victim;`,
					Username:        `demo`,
					Password:        `password`,
					ExpectedErr:     `must be owner of database victim`,
					ExpectedErrCode: "42501",
				},
				{
					Query:    `SELECT datname FROM pg_database WHERE datname = 'victim';`,
					Expected: []sql.Row{{"victim"}},
				},
				{Query: `ALTER ROLE demo SUPERUSER;`},
				{
					Query:    `DROP DATABASE victim;`,
					Username: `demo`,
					Password: `password`,
				},
				{
					Query:    `SELECT datname FROM pg_database WHERE datname = 'victim';`,
					Expected: []sql.Row{},
				},
			},
		},
		{
			Name: `GRANT/REVOKE SELECT Privilege`,
			SetUpScript: []string{
				`CREATE USER user1 PASSWORD 'a';`,
				`CREATE USER user2 PASSWORD 'b';`,
				`GRANT ALL PRIVILEGES ON SCHEMA public TO user1;`,
				`GRANT ALL PRIVILEGES ON SCHEMA public TO user2;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `CREATE TABLE test (pk INT4 PRIMARY KEY);`,
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{},
				},
				{
					Query:    `GRANT ALL PRIVILEGES ON test TO user1 WITH GRANT OPTION;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `INSERT INTO test VALUES (1), (5), (6);`,
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT * FROM test ORDER BY pk`,
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{{1}, {5}, {6}},
				},
				{
					Query:       `SELECT * FROM test ORDER BY pk`,
					Username:    `user2`,
					Password:    `b`,
					ExpectedErr: `denied`,
				},
				{
					Query:    `GRANT SELECT ON test TO user2;`,
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT * FROM test ORDER BY pk`,
					Username: `user2`,
					Password: `b`,
					Expected: []sql.Row{{1}, {5}, {6}},
				},
				{
					Query:    `REVOKE SELECT ON test FROM user2;`,
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{},
				},
				{
					Query:       `SELECT * FROM test ORDER BY pk`,
					Username:    `user2`,
					Password:    `b`,
					ExpectedErr: `denied`,
				},
				{
					Query:    `GRANT SELECT ON test TO PUBLIC;`,
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT * FROM test ORDER BY pk`,
					Username: `user2`,
					Password: `b`,
					Expected: []sql.Row{{1}, {5}, {6}},
				},
			},
		},
		{
			Name: `INSERT, UPDATE, DELETE Privileges`,
			SetUpScript: []string{
				`CREATE TABLE test (pk INT4 PRIMARY KEY);`,
				`INSERT INTO test VALUES (1), (6), (7);`,
				`CREATE USER user1 PASSWORD 'a';`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       `SELECT * FROM test ORDER BY pk;`,
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
				{
					Query:       `WITH cte AS (SELECT * FROM test ORDER BY pk) SELECT * FROM cte;`,
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
				{
					Query:       `INSERT INTO test VALUES (10);`,
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
				{
					Query:       `UPDATE test SET pk=pk+20;`,
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
				{
					Query:       `DELETE FROM test WHERE pk > 3;`,
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
				{
					Query:    `GRANT SELECT, INSERT, UPDATE, DELETE ON test TO user1;`,
					Username: `postgres`,
					Password: `password`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT * FROM test ORDER BY pk;`,
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{{1}, {6}, {7}},
				},
				{
					Skip:     true, // CTEs are seen as different tables
					Query:    `WITH cte AS (SELECT * FROM test ORDER BY pk) SELECT * FROM cte;`,
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{{1}, {6}, {7}},
				},
				{
					Query:    `INSERT INTO test VALUES (10);`,
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{},
				},
				{
					Query:    `UPDATE test SET pk=pk+20;`,
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{},
				},
				{
					Query:    `DELETE FROM test WHERE pk = 21;`,
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT * FROM test ORDER BY pk;`,
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{{26}, {27}, {30}},
				},
				{
					Query:    `REVOKE SELECT, INSERT, UPDATE, DELETE ON test FROM user1;`,
					Username: `postgres`,
					Password: `password`,
					Expected: []sql.Row{},
				},
				{
					Query:       `SELECT * FROM test ORDER BY pk;`,
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
				{
					Query:       `INSERT INTO test VALUES (100);`,
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
				{
					Query:       `UPDATE test SET pk=pk+200;`,
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
				{
					Query:       `DELETE FROM test WHERE pk > 3;`,
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
			},
		},
		{
			Name: `CREATE privilege ON SEQUENCE and ROUTINE`,
			SetUpScript: []string{
				authTestCreateSuperUser,
				`CREATE USER user1 PASSWORD 'a';`,
				`CREATE USER user2 PASSWORD 'b';`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       "CREATE FUNCTION testfunc3() RETURNS int AS $$ BEGIN RETURN 3; END; $$ LANGUAGE plpgsql",
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
				{
					Query:       `CREATE PROCEDURE interpreted_example_3(input TEXT) AS $$ BEGIN INSERT INTO test VALUES ('3' || input); END; $$ LANGUAGE plpgsql;`,
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
				{
					Query:       "CREATE SEQUENCE genre_id_seq_by_3 AS integer START WITH 1 INCREMENT BY 2 NO MINVALUE NO MAXVALUE CACHE 1;",
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
				{
					Query:    `GRANT CREATE ON SCHEMA public TO user1;`,
					Username: authTestSuperUser,
					Password: authTestSuperPass,
					Expected: []sql.Row{},
				},
				{
					Query:    "CREATE FUNCTION testfunc3() RETURNS int AS $$ BEGIN RETURN 3; END; $$ LANGUAGE plpgsql",
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{},
				},
				{
					Query:    `CREATE PROCEDURE interpreted_example_3(input TEXT) AS $$ BEGIN INSERT INTO test VALUES ('3' || input); END; $$ LANGUAGE plpgsql;`,
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{},
				},
				{
					Query:    "CREATE SEQUENCE genre_id_seq_by_3 AS integer START WITH 1 INCREMENT BY 2 NO MINVALUE NO MAXVALUE CACHE 1;",
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{},
				},
				{
					Skip:     true, // user1 is owner of this sequence, so it should have all privileges to it.
					Query:    "SELECT nextval('genre_id_seq_by_3');",
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{{1}},
				},
				{
					Query:    `REVOKE USAGE ON SEQUENCE genre_id_seq_by_3 FROM user1;`,
					Username: authTestSuperUser,
					Password: authTestSuperPass,
					Expected: []sql.Row{},
				},
				{
					Skip: true, // user1 is owner of this sequence, so it should have all privileges to it.
					// user1 is the owner of the sequence, so the revoke is ignored.
					Query:    "SELECT nextval('genre_id_seq_by_3');",
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{{3}},
				},
				{
					Skip:     true, // not supported yet
					Query:    `ALTER SEQUENCE genre_id_seq_by_3 OWNER TO auth_test_user;`,
					Username: authTestSuperUser,
					Password: authTestSuperPass,
					Expected: []sql.Row{},
				},
				{
					Skip:        true, // depends on ALTER SEQUENCE ... OWNER TO
					Query:       "SELECT nextval('genre_id_seq_by_3');",
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
			},
		},
		{
			Skip: true,
			Name: `owner of a relation has all privileges granted by default and cannot be revoked unless ownership is altered`,
			SetUpScript: []string{
				authTestCreateSuperUser,
				`CREATE USER user1 PASSWORD 'a';`,
				`CREATE USER user2 PASSWORD 'b';`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       "CREATE TABLE mytable (pk int);",
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
				{
					Query:    `GRANT CREATE ON SCHEMA public TO user1;`,
					Username: authTestSuperUser,
					Password: authTestSuperPass,
					Expected: []sql.Row{},
				},
				{
					Query:    "CREATE TABLE mytable (pk int);",
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{},
				},
				{
					Query:    "SELECT * from mytable;",
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{},
				},
			},
		},
		{
			Name: `GRANT/REVOKE USAGE ON SCHEMA`,
			SetUpScript: []string{
				authTestCreateSuperUser,
				`CREATE USER user1 PASSWORD 'a';`,
				`CREATE SEQUENCE genre_id_seq_by_3 AS integer START WITH 1 INCREMENT BY 2 NO MINVALUE NO MAXVALUE CACHE 1;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       "SELECT nextval('genre_id_seq_by_3');",
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
				{
					Query:    `GRANT USAGE ON SCHEMA public TO user1;`,
					Username: authTestSuperUser,
					Password: authTestSuperPass,
					Expected: []sql.Row{},
				},
				{
					Query:    "SELECT nextval('genre_id_seq_by_3');",
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{{1}},
				},
				{
					Query:    `REVOKE USAGE ON SCHEMA public FROM user1;`,
					Username: authTestSuperUser,
					Password: authTestSuperPass,
					Expected: []sql.Row{},
				},
				{
					Query:       "SELECT nextval('genre_id_seq_by_3');",
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
			},
		},
		{
			Name: `privileges ON FUNCTION`,
			SetUpScript: []string{
				authTestCreateSuperUser,
				`CREATE USER user1 PASSWORD 'a';`,
				// EXECUTE on functions is granted to PUBLIC by default, so it must be revoked for this test
				`ALTER DEFAULT PRIVILEGES REVOKE EXECUTE ON FUNCTIONS FROM PUBLIC;`,
				"CREATE FUNCTION testfunc1() RETURNS int AS $$ BEGIN RETURN 1; END; $$ LANGUAGE plpgsql",
				"CREATE FUNCTION testfunc2() RETURNS int AS $$ BEGIN RETURN 2; END; $$ LANGUAGE plpgsql",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       "SELECT testfunc1();",
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
				{
					Query:    `GRANT ALL ON FUNCTION public.testfunc1() TO user1;`,
					Username: authTestSuperUser,
					Password: authTestSuperPass,
					Expected: []sql.Row{},
				},
				{
					Query:    "SELECT testfunc1();",
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{{1}},
				},
				{
					Query:       "SELECT testfunc2();",
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
				{
					Query:    `REVOKE ALL ON FUNCTION testfunc1() FROM user1;`,
					Username: authTestSuperUser,
					Password: authTestSuperPass,
					Expected: []sql.Row{},
				},
				{
					Query:       "SELECT testfunc1();",
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
				{
					// full privileges are granted for PUBLIC on system functions by default for now.
					Query:    "SELECT UPPER('hello');",
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{{"HELLO"}},
				},
				{
					// check dolt system functions work
					Query:    "SELECT DOLT_CHECKOUT('main');",
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{{[]any{int64(0), "Already on branch 'main'"}}},
				},
			},
		},
		{
			Name: `privileges ON PROCEDURE`,
			SetUpScript: []string{
				authTestCreateSuperUser,
				`CREATE USER user1 PASSWORD 'a';`,
				`CREATE TABLE test (v1 TEXT);`,
				// EXECUTE on functions is granted to PUBLIC by default, so it must be revoked for this test
				`ALTER DEFAULT PRIVILEGES REVOKE EXECUTE ON FUNCTIONS FROM PUBLIC;`,
				`CREATE PROCEDURE public.interpreted_example_1(input TEXT) AS $$ BEGIN INSERT INTO test VALUES ('1' || input); END; $$ LANGUAGE plpgsql;`,
				`CREATE PROCEDURE interpreted_example_3(input TEXT) AS $$ BEGIN INSERT INTO test VALUES ('3' || input); END; $$ LANGUAGE plpgsql;`,
				`GRANT ALL PRIVILEGES ON test TO user1 WITH GRANT OPTION;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       "CALL interpreted_example_1('12');",
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
				{
					Query:    `GRANT ALL ON PROCEDURE public.interpreted_example_1(input TEXT) TO user1;`,
					Username: authTestSuperUser,
					Password: authTestSuperPass,
					Expected: []sql.Row{},
				},
				{
					Query:    "CALL interpreted_example_1('22');",
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{},
				},
				{
					Query:    "SELECT * FROM test;",
					Username: authTestSuperUser,
					Password: authTestSuperPass,
					Expected: []sql.Row{
						{"122"},
					},
				},
				{
					Query:       "CALL interpreted_example_3('32');",
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
				{
					Query:    "SELECT * FROM test;",
					Username: authTestSuperUser,
					Password: authTestSuperPass,
					Expected: []sql.Row{
						{"122"},
					},
				},
				{
					Query:    `REVOKE ALL ON PROCEDURE public.interpreted_example_1(input TEXT) FROM user1;`,
					Username: authTestSuperUser,
					Password: authTestSuperPass,
					Expected: []sql.Row{},
				},
				{
					Query:       "CALL interpreted_example_1('42');",
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
				{
					Query:    "SELECT * FROM test;",
					Username: authTestSuperUser,
					Password: authTestSuperPass,
					Expected: []sql.Row{
						{"122"},
					},
				},
			},
		},
		{
			Name: `SELECT/USAGE privileges ON SEQUENCE`,
			SetUpScript: []string{
				authTestCreateSuperUser,
				`CREATE USER user1 PASSWORD 'a';`,
				`CREATE USER user2 PASSWORD 'b';`,
				`CREATE SEQUENCE genre_id_seq_by_2 AS integer START WITH 1 INCREMENT BY 2 NO MINVALUE NO MAXVALUE CACHE 1;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       "SELECT nextval('genre_id_seq_by_2');",
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
				{
					Query:    `GRANT USAGE ON SEQUENCE public.genre_id_seq_by_2 TO user1;`,
					Username: authTestSuperUser,
					Password: authTestSuperPass,
					Expected: []sql.Row{},
				},
				{
					Query:    "SELECT nextval('genre_id_seq_by_2');",
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{{1}},
				},
				{
					Query:    `GRANT SELECT ON SEQUENCE public.genre_id_seq_by_2 TO user2;`,
					Username: authTestSuperUser,
					Password: authTestSuperPass,
					Expected: []sql.Row{},
				},
				{
					Query:       "SELECT nextval('genre_id_seq_by_2');",
					Username:    `user2`,
					Password:    `b`,
					ExpectedErr: `denied`,
				},
				{
					Skip:     true, // TODO: support sequence metadata flag 'is_called'
					Query:    "SELECT is_called FROM genre_id_seq_by_2;",
					Username: `user2`,
					Password: `b`,
					Expected: []sql.Row{{true}},
				},
			},
		},
		{
			Name: `user can create table with sequence that they don't have privileges for but they cannot use it'`,
			SetUpScript: []string{
				authTestCreateSuperUser,
				`CREATE USER user1 PASSWORD 'a';`,
				`CREATE SEQUENCE genre_id_seq_by_2 AS integer START WITH 1 INCREMENT BY 2 NO MINVALUE NO MAXVALUE CACHE 1;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       "SELECT nextval('genre_id_seq_by_2');",
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
				{
					Query:    `GRANT CREATE ON SCHEMA public TO user1;`,
					Username: authTestSuperUser,
					Password: authTestSuperPass,
					Expected: []sql.Row{},
				},
				{
					Query:    "create table test_by_user1 (pk int, v1 INTEGER DEFAULT nextval('genre_id_seq_by_2'));",
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{},
				},
				{
					// TODO: remove this once we support ownership privileges.
					//  test_by_user1 table is owned by user1, so it should have all privileges
					Query:    `GRANT ALL PRIVILEGES ON ALL TABLES IN SCHEMA public TO user1;`,
					Username: authTestSuperUser,
					Password: authTestSuperPass,
					Expected: []sql.Row{},
				},
				{
					Query:       "insert into test_by_user1(pk) values (3);",
					Username:    `user1`,
					Password:    `a`,
					ExpectedErr: `denied`,
				},
				{
					Query:    "SELECT * FROM test_by_user1;",
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{},
				},
				{
					Query:    `GRANT USAGE ON SEQUENCE public.genre_id_seq_by_2 TO user1;`,
					Username: authTestSuperUser,
					Password: authTestSuperPass,
					Expected: []sql.Row{},
				},
				{
					Query:    "insert into test_by_user1(pk) values (3);",
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{},
				},
				{
					Query:    "SELECT * FROM test_by_user1;",
					Username: `user1`,
					Password: `a`,
					Expected: []sql.Row{{3, 1}},
				},
			},
		},
		{
			Name: "Branch Control: Namespace entries block",
			SetUpScript: []string{
				"DELETE FROM dolt_branch_control WHERE user = '%';",
				"INSERT INTO dolt_branch_control VALUES ('%', '%', 'postgres', '%', 'admin');",
				`CREATE USER testuser PASSWORD 'a';`,
				"GRANT ALL PRIVILEGES ON SCHEMA public TO testuser;",
			},
			Assertions: []ScriptTestAssertion{
				{ // Empty table, all branches are allowed
					Username: "testuser",
					Password: "a",
					Query:    "SELECT DOLT_BRANCH('otherbranch1');",
					Expected: []sql.Row{{int64(0)}},
				},
				{ // Prefix "other" is now locked by postgres
					Username: "postgres",
					Password: "password",
					Query:    "INSERT INTO dolt_branch_namespace_control VALUES ('%', 'other%', 'postgres', '%');",
					Expected: []sql.Row{},
				},
				{
					Username:    "testuser",
					Password:    "a",
					Query:       "SELECT DOLT_BRANCH('otherbranch2');",
					ExpectedErr: "cannot create a branch named",
				},
				{ // Allow testuser to use the "other" prefix
					Username: "postgres",
					Password: "password",
					Query:    "INSERT INTO dolt_branch_namespace_control VALUES ('%', 'other%', 'testuser', '%');",
					Expected: []sql.Row{},
				},
				{
					Username: "testuser",
					Password: "a",
					Query:    "SELECT DOLT_BRANCH('otherbranch2');",
					Expected: []sql.Row{{int64(0)}},
				},
				{ // Create a longer match, which takes precedence over shorter matches
					Username: "postgres",
					Password: "password",
					Query:    "INSERT INTO dolt_branch_namespace_control VALUES ('%', 'otherbranch%', 'postgres', '%');",
					Expected: []sql.Row{},
				},
				{ // Matches both "other%" and "otherbranch%", but "otherbranch%" wins by being the longer match
					Username:    "testuser",
					Password:    "a",
					Query:       "SELECT DOLT_BRANCH('otherbranch3');",
					ExpectedErr: "cannot create a branch named",
				},
				{ // This doesn't match the longer rule, so testuser has access the namespace
					Username: "testuser",
					Password: "a",
					Query:    "SELECT DOLT_BRANCH('other3');",
					Expected: []sql.Row{{int64(0)}},
				},
				{
					Username: "postgres",
					Password: "password",
					Query:    "INSERT INTO dolt_branch_namespace_control VALUES ('%', 'otherbranch%', 'testuser', '%');",
					Expected: []sql.Row{},
				},
				{
					Username: "testuser",
					Password: "a",
					Query:    "SELECT DOLT_BRANCH('otherbranch3');",
					Expected: []sql.Row{{int64(0)}},
				},
			},
		},
		{
			Name: "Require admin to modify tables",
			SetUpScript: []string{
				`DELETE FROM dolt_branch_control WHERE "user" = '%';`,
				"INSERT INTO dolt_branch_control VALUES ('%', '%', 'postgres', '%', 'admin');",
				`CREATE USER a PASSWORD 'a';`,
				`CREATE USER b PASSWORD 'b';`,
				"GRANT ALL PRIVILEGES ON SCHEMA public TO a;",
				"GRANT ALL PRIVILEGES ON SCHEMA public TO b;",
				"GRANT ALL PRIVILEGES ON ALL TABLES IN SCHEMA public TO a;",
				"GRANT ALL PRIVILEGES ON ALL TABLES IN SCHEMA public TO b;",
				"INSERT INTO dolt_branch_control VALUES ('%', 'other', 'a', '%', 'write'), ('%', 'prefix%', 'a', '%', 'admin')",
			},
			Assertions: []ScriptTestAssertion{
				{
					Username:    "a",
					Password:    "a",
					Query:       `DELETE FROM dolt_branch_control WHERE "branch" = 'other';`,
					ExpectedErr: `cannot delete the row`,
				},
				{
					Username:    "b",
					Password:    "b",
					Query:       `DELETE FROM dolt_branch_control WHERE "branch" = 'other';`,
					ExpectedErr: `cannot delete the row`,
				},
				{
					Username:    "b",
					Password:    "b",
					Query:       `DELETE FROM dolt_branch_control WHERE "branch" = 'prefix%';`,
					ExpectedErr: `cannot delete the row`,
				},
				{
					Username: "a",
					Password: "a",
					Query:    "INSERT INTO dolt_branch_control VALUES ('%', 'prefix1%', 'b', '%', 'write');",
					Expected: []sql.Row{},
				},
				{
					Username:    "b",
					Password:    "b",
					Query:       `DELETE FROM dolt_branch_control WHERE "branch" = 'prefix1%';`,
					ExpectedErr: `cannot delete the row`,
				},
				{ // Must have permission on the new name as well
					Username:    "a",
					Password:    "a",
					Query:       `UPDATE dolt_branch_control SET "branch" = 'other1' WHERE "user" = 'b' AND "branch" = 'prefix1%';`,
					ExpectedErr: `cannot update the row`,
				},
				{
					Username:    "b",
					Password:    "b",
					Query:       `UPDATE dolt_branch_control SET "permissions" = 'admin' WHERE "user" = 'b' AND "branch" = 'prefix1%';`,
					ExpectedErr: `cannot update the row`,
				},
				{
					Username: "a",
					Password: "a",
					Query:    `UPDATE dolt_branch_control SET "permissions" = 'admin' WHERE "user" = 'b' AND "branch" = 'prefix1%';`,
					Expected: []sql.Row{},
				},
				{
					Username: "b",
					Password: "b",
					Query:    `DELETE FROM dolt_branch_control WHERE "branch" = 'prefix1%';`,
					Expected: []sql.Row{},
				},
				{
					Username:    "b",
					Password:    "b",
					Query:       "INSERT INTO dolt_branch_control VALUES ('%', 'prefix1%', 'b', '%', 'admin');",
					ExpectedErr: `cannot add the row`,
				},
				{ // Since "a" has admin on "prefix%", they can also insert into the namespace table
					Username: "a",
					Password: "a",
					Query:    "INSERT INTO dolt_branch_namespace_control VALUES ('%', 'prefix___', 'a', '%');",
					Expected: []sql.Row{},
				},
				{
					Username:    "b",
					Password:    "b",
					Query:       "INSERT INTO dolt_branch_namespace_control VALUES ('%', 'prefix', 'b', '%');",
					ExpectedErr: `cannot add the row`,
				},
				{
					Username: "a",
					Password: "a",
					Query:    `UPDATE dolt_branch_namespace_control SET "branch" = 'prefix%';`,
					Expected: []sql.Row{},
				},
				{
					Username:    "a",
					Password:    "a",
					Query:       `UPDATE dolt_branch_namespace_control SET "branch" = 'other';`,
					ExpectedErr: `cannot update the row`,
				},
				{
					Username:    "b",
					Password:    "b",
					Query:       `DELETE FROM dolt_branch_namespace_control WHERE "branch" = 'prefix%';`,
					ExpectedErr: `cannot delete the row`,
				},
				{
					Username:    "b",
					Password:    "b",
					Query:       `UPDATE dolt_branch_namespace_control SET "branch" = 'anything';`,
					ExpectedErr: `cannot update the row`,
				},
			},
		},
		{
			Name: "Built-in routines are executable without an explicit grant",
			SetUpScript: []string{
				"CREATE TABLE t3327 (x INT);",
				"INSERT INTO t3327 VALUES (1), (2), (3);",
				"CREATE ROLE reader LOGIN PASSWORD 'password';",
				"GRANT SELECT ON t3327 TO reader;",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "SELECT COUNT(*) FROM t3327;",
					Username: "reader",
					Password: "password",
					Expected: []sql.Row{{3}},
				},
				{
					Query:    "SELECT COUNT(*), SUM(x), MAX(x) FROM t3327;",
					Username: "reader",
					Password: "password",
					Expected: []sql.Row{{3, 6, 3}},
				},
				{
					Query:    "SELECT x, ROW_NUMBER() OVER (ORDER BY x) FROM t3327 ORDER BY x;",
					Username: "reader",
					Password: "password",
					Expected: []sql.Row{{1, 1}, {2, 2}, {3, 3}},
				},
				{
					Query:    "SELECT pg_catalog.lower('A'), lower('A');",
					Username: "reader",
					Password: "password",
					Expected: []sql.Row{{"a", "a"}},
				},
			},
		},
		{
			Name: "CTE names are not checked as tables",
			SetUpScript: []string{
				"CREATE TABLE edges (src TEXT, dst TEXT, project_id TEXT);",
				"INSERT INTO edges VALUES ('a', 'b', 'p'), ('b', 'c', 'p');",
				"CREATE TABLE secret (x INT);",
				"INSERT INTO secret VALUES (1);",
				"CREATE TABLE target (src TEXT, dst TEXT);",
				"CREATE ROLE reader LOGIN PASSWORD 'password';",
				"GRANT SELECT ON edges TO reader;",
				"GRANT SELECT, INSERT, UPDATE, DELETE ON target TO reader;",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "WITH traversal AS (SELECT src, dst FROM edges) SELECT * FROM traversal ORDER BY src;",
					Username: "reader",
					Password: "password",
					Expected: []sql.Row{{"a", "b"}, {"b", "c"}},
				},
				{
					Query:    "WITH RECURSIVE r(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM r WHERE n < 3) SELECT * FROM r;",
					Username: "reader",
					Password: "password",
					Expected: []sql.Row{{1}, {2}, {3}},
				},
				{
					Query:    "WITH RECURSIVE walk(node) AS (SELECT 'a'::TEXT UNION SELECT e.dst FROM edges e JOIN walk w ON e.src = w.node) SELECT * FROM walk ORDER BY node;",
					Username: "reader",
					Password: "password",
					Expected: []sql.Row{{"a"}, {"b"}, {"c"}},
				},
				{
					Query:           "WITH s AS (SELECT * FROM secret) SELECT * FROM s;",
					Username:        "reader",
					Password:        "password",
					ExpectedErr:     "permission denied for table secret",
					ExpectedErrCode: "42501",
				},
				{
					Query:    "WITH secret AS (SELECT 5 AS x) SELECT * FROM secret;",
					Username: "reader",
					Password: "password",
					Expected: []sql.Row{{5}},
				},
				{
					Query:    "WITH t AS (SELECT src FROM edges) SELECT * FROM edges WHERE src IN (SELECT src FROM t) ORDER BY src;",
					Username: "reader",
					Password: "password",
					Expected: []sql.Row{{"a", "b", "p"}, {"b", "c", "p"}},
				},
				{
					Query:    "WITH t AS (SELECT src, dst FROM edges) SELECT a.src FROM t a JOIN t b ON a.dst = b.src;",
					Username: "reader",
					Password: "password",
					Expected: []sql.Row{{"a"}},
				},
				{
					Query:    "WITH a AS (SELECT src FROM edges), b AS (SELECT * FROM a) SELECT COUNT(*) FROM b;",
					Username: "reader",
					Password: "password",
					Expected: []sql.Row{{2}},
				},
				{
					Query:    "WITH t AS (SELECT src, dst FROM edges) INSERT INTO target SELECT * FROM t;",
					Username: "reader",
					Password: "password",
					Expected: []sql.Row{},
				},
				{
					Query:    "INSERT INTO target WITH t AS (SELECT src, dst FROM edges) SELECT * FROM t;",
					Username: "reader",
					Password: "password",
					Expected: []sql.Row{},
				},
				{
					Query:    "WITH t AS (SELECT src FROM edges) UPDATE target SET dst = 'z' WHERE src IN (SELECT src FROM t);",
					Username: "reader",
					Password: "password",
					Expected: []sql.Row{},
				},
				{
					Query:    "SELECT * FROM target ORDER BY src;",
					Username: "reader",
					Password: "password",
					Expected: []sql.Row{{"a", "z"}, {"a", "z"}, {"b", "z"}, {"b", "z"}},
				},
				{
					Query:    "WITH t AS (SELECT src FROM edges) DELETE FROM target WHERE src IN (SELECT src FROM t);",
					Username: "reader",
					Password: "password",
					Expected: []sql.Row{},
				},
				{
					Query:    "SELECT COUNT(*) FROM target;",
					Username: "reader",
					Password: "password",
					Expected: []sql.Row{{0}},
				},
			},
		},
		{
			Name: "Reading as a role with only table privileges",
			SetUpScript: []string{
				"CREATE TABLE edges (src TEXT, dst TEXT);",
				"INSERT INTO edges VALUES ('a', 'b');",
				"CREATE TABLE secret (x INT);",
				"INSERT INTO secret VALUES (1);",
				"CREATE VIEW v_edges AS SELECT src, dst FROM edges;",
				"CREATE VIEW v_secret AS SELECT x FROM secret;",
				"CREATE ROLE reader LOGIN PASSWORD 'password';",
				"GRANT SELECT ON edges TO reader;",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "SELECT COUNT(*) > 0 FROM pg_catalog.pg_class;",
					Username: "reader",
					Password: "password",
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    "SELECT COUNT(*) > 0 FROM information_schema.tables;",
					Username: "reader",
					Password: "password",
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:    "SELECT COUNT(*) > 0 FROM pg_tables;",
					Username: "reader",
					Password: "password",
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:           "SELECT * FROM v_edges;",
					Username:        "reader",
					Password:        "password",
					ExpectedErr:     "permission denied for view v_edges",
					ExpectedErrCode: "42501",
				},
				{
					Query:           "SELECT * FROM missing_table;",
					Username:        "reader",
					Password:        "password",
					ExpectedErr:     "table not found: missing_table",
					ExpectedErrCode: "42P01",
				},
				{
					Query:           "SELECT rolname FROM pg_authid;",
					Username:        "reader",
					Password:        "password",
					ExpectedErr:     "permission denied for table pg_authid",
					ExpectedErrCode: "42501",
				},
				{
					Query:    "SELECT COUNT(*) > 0 FROM pg_roles;",
					Username: "reader",
					Password: "password",
					Expected: []sql.Row{{"t"}},
				},
				{
					Query:           "UPDATE secret SET x = 2;",
					Username:        "reader",
					Password:        "password",
					ExpectedErr:     "permission denied for table secret",
					ExpectedErrCode: "42501",
				},
				{
					Query:           "DELETE FROM secret;",
					Username:        "reader",
					Password:        "password",
					ExpectedErr:     "permission denied for table secret",
					ExpectedErrCode: "42501",
				},
				{
					Query:           "SELECT * FROM public.secret;",
					Username:        "reader",
					Password:        "password",
					ExpectedErr:     "permission denied for table secret",
					ExpectedErrCode: "42501",
				},
				{
					Query:    "GRANT SELECT ON v_edges, v_secret TO reader;",
					Expected: []sql.Row{},
				},
				{
					Query:    "SELECT * FROM v_edges;",
					Username: "reader",
					Password: "password",
					Expected: []sql.Row{{"a", "b"}},
				},
				{
					Query:    "SELECT * FROM v_secret;",
					Username: "reader",
					Password: "password",
					Expected: []sql.Row{{1}},
					Skip:     true,
				},
				{
					Query:           "INSERT INTO missing_table VALUES (1);",
					Username:        "reader",
					Password:        "password",
					ExpectedErr:     "table not found: missing_table",
					ExpectedErrCode: "42P01",
				},
				{
					Query:           "INSERT INTO v_edges VALUES ('x', 'y');",
					Username:        "reader",
					Password:        "password",
					ExpectedErr:     "permission denied for view v_edges",
					ExpectedErrCode: "42501",
				},
				{
					Query:           "TRUNCATE missing_table;",
					Username:        "reader",
					Password:        "password",
					ExpectedErr:     "table not found: missing_table",
					ExpectedErrCode: "42P01",
				},
				{
					Query:           "TRUNCATE secret;",
					Username:        "reader",
					Password:        "password",
					ExpectedErr:     "permission denied for table secret",
					ExpectedErrCode: "42501",
				},
				{
					Query:           "DROP TABLE missing_table;",
					Username:        "reader",
					Password:        "password",
					ExpectedErr:     "table \"missing_table\" does not exist",
					ExpectedErrCode: "42P01",
					Skip:            true,
				},
				{
					Query:           "DROP TABLE secret;",
					Username:        "reader",
					Password:        "password",
					ExpectedErr:     "must be owner of table secret",
					ExpectedErrCode: "42501",
					Skip:            true,
				},
			},
		},
		{
			Name: "Schema creator owns the schema",
			SetUpScript: []string{
				"CREATE ROLE schema_creator LOGIN PASSWORD 'password';",
				"GRANT ALL PRIVILEGES ON DATABASE postgres TO schema_creator;",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "CREATE SCHEMA creator_schema;",
					Username: "schema_creator",
					Password: "password",
					Expected: []sql.Row{},
				},
				{
					Query:    "SELECT r.rolname FROM pg_catalog.pg_namespace n JOIN pg_catalog.pg_roles r ON n.nspowner = r.oid WHERE n.nspname = 'creator_schema';",
					Expected: []sql.Row{{"schema_creator"}},
					Skip:     true,
				},
				{
					Query:    "CREATE TABLE creator_schema.t (v INT);",
					Username: "schema_creator",
					Password: "password",
					Expected: []sql.Row{},
					Skip:     true, // permission denied for schema creator_schema
				},
				{
					Query:    "INSERT INTO creator_schema.t VALUES (1);",
					Username: "schema_creator",
					Password: "password",
					Expected: []sql.Row{},
					Skip:     true,
				},
				{
					Query:    "SELECT v FROM creator_schema.t;",
					Username: "schema_creator",
					Password: "password",
					Expected: []sql.Row{{1}},
					Skip:     true,
				},
			},
		},
		{
			Name: "Views are read with the privileges of their owner",
			SetUpScript: []string{
				"CREATE SCHEMA reporting;",
				"CREATE TABLE reporting.orders (id INT);",
				"INSERT INTO reporting.orders VALUES (1);",
				"CREATE VIEW reporting.order_view AS SELECT id FROM reporting.orders;",
				"CREATE TABLE items (id INT);",
				"INSERT INTO items VALUES (1);",
				"CREATE VIEW items_view AS SELECT id FROM items;",
				"CREATE ROLE analyst LOGIN PASSWORD 'password';",
				"GRANT USAGE ON SCHEMA reporting TO analyst;",
				"GRANT SELECT ON reporting.order_view TO analyst;",
				"CREATE ROLE analyst2 LOGIN PASSWORD 'password';",
				"GRANT USAGE ON SCHEMA reporting TO analyst2;",
				"GRANT SELECT ON reporting.order_view, reporting.orders TO analyst2;",
				"CREATE ROLE writer LOGIN PASSWORD 'password';",
				"GRANT SELECT ON items_view TO writer;",
				"CREATE ROLE writer2 LOGIN PASSWORD 'password';",
				"GRANT SELECT ON items_view, items TO writer2;",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    "SELECT * FROM reporting.order_view;",
					Username: "analyst",
					Password: "password",
					Expected: []sql.Row{{1}},
					Skip:     true,
				},
				{
					Query:    "SELECT * FROM reporting.order_view;",
					Username: "analyst2",
					Password: "password",
					Expected: []sql.Row{{1}},
				},
				{
					Query:    "SELECT * FROM items_view;",
					Username: "writer",
					Password: "password",
					Expected: []sql.Row{{1}},
					Skip:     true,
				},
				{
					Query:           "INSERT INTO items_view VALUES (2);",
					Username:        "writer",
					Password:        "password",
					ExpectedErr:     "permission denied for view items_view",
					ExpectedErrCode: "42501",
					Skip:            true,
				},
				{
					Query:           "UPDATE items_view SET id = 3;",
					Username:        "writer",
					Password:        "password",
					ExpectedErr:     "permission denied for view items_view",
					ExpectedErrCode: "42501",
					Skip:            true,
				},
				{
					Query:           "DELETE FROM items_view WHERE id = 1;",
					Username:        "writer",
					Password:        "password",
					ExpectedErr:     "permission denied for view items_view",
					ExpectedErrCode: "42501",
					Skip:            true,
				},
				{
					Query:           "INSERT INTO items_view VALUES (2);",
					Username:        "writer2",
					Password:        "password",
					ExpectedErr:     "permission denied for view items_view",
					ExpectedErrCode: "42501",
				},
				{
					Query:           "UPDATE items_view SET id = 3;",
					Username:        "writer2",
					Password:        "password",
					ExpectedErr:     "permission denied for view items_view",
					ExpectedErrCode: "42501",
				},
				{
					Query:           "DELETE FROM items_view WHERE id = 1;",
					Username:        "writer2",
					Password:        "password",
					ExpectedErr:     "permission denied for view items_view",
					ExpectedErrCode: "42501",
				},
			},
		},
		{
			Name: "Upserts check INSERT and UPDATE on the resolved table",
			SetUpScript: []string{
				"CREATE TABLE counts (id INT PRIMARY KEY, n INT);",
				"INSERT INTO counts VALUES (1, 1);",
				"CREATE ROLE inserter LOGIN PASSWORD 'password';",
				"GRANT SELECT, INSERT ON counts TO inserter;",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:           "INSERT INTO counts VALUES (1, 2) ON CONFLICT (id) DO UPDATE SET n = excluded.n;",
					Username:        "inserter",
					Password:        "password",
					ExpectedErr:     "permission denied for table counts",
					ExpectedErrCode: "42501",
				},
				{
					Query:           "INSERT INTO missing_table VALUES (1) ON CONFLICT (id) DO UPDATE SET id = 1;",
					Username:        "inserter",
					Password:        "password",
					ExpectedErr:     "table not found: missing_table",
					ExpectedErrCode: "42P01",
				},
				{
					Query:    "GRANT UPDATE ON counts TO inserter;",
					Expected: []sql.Row{},
				},
				{
					Query:    "INSERT INTO counts VALUES (1, 2) ON CONFLICT (id) DO UPDATE SET n = excluded.n;",
					Username: "inserter",
					Password: "password",
					Expected: []sql.Row{},
				},
				{
					Query:    "SELECT * FROM counts;",
					Username: "inserter",
					Password: "password",
					Expected: []sql.Row{{1, 2}},
				},
			},
		},
		{
			Name: "Branch Control: Statements that change no rows still require write permission",
			SetUpScript: []string{
				`DELETE FROM dolt_branch_control WHERE "user" = '%';`,
				"INSERT INTO dolt_branch_control VALUES ('%', '%', 'postgres', '%', 'admin');",
				"INSERT INTO dolt_branch_control VALUES ('%', 'main', 'writer', '%', 'write');",
				"CREATE USER contributor PASSWORD 'c';",
				"CREATE USER writer PASSWORD 'w';",
				"CREATE TABLE salary (id INT PRIMARY KEY, amount INT);",
				"INSERT INTO salary VALUES (1, 12500);",
				"GRANT ALL PRIVILEGES ON SCHEMA public TO contributor, writer;",
				"GRANT ALL PRIVILEGES ON ALL TABLES IN SCHEMA public TO contributor, writer;",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       "UPDATE salary SET amount = amount WHERE id = 1;",
					Username:    "contributor",
					Password:    "c",
					ExpectedErr: "does not have the correct permissions on branch `main`",
				},
				{
					Query:       "UPDATE salary SET amount = 12500 WHERE id = 1;",
					Username:    "contributor",
					Password:    "c",
					ExpectedErr: "does not have the correct permissions on branch `main`",
				},
				{
					Query:       "UPDATE salary SET amount = 777 WHERE id = 1;",
					Username:    "contributor",
					Password:    "c",
					ExpectedErr: "does not have the correct permissions on branch `main`",
				},
				{
					Query:       "DELETE FROM salary WHERE 1 = 0;",
					Username:    "contributor",
					Password:    "c",
					ExpectedErr: "does not have the correct permissions on branch `main`",
				},
				{
					Query:       "INSERT INTO salary VALUES (1, 9000) ON CONFLICT (id) DO NOTHING;",
					Username:    "contributor",
					Password:    "c",
					ExpectedErr: "does not have the correct permissions on branch `main`",
				},
				{
					Query:    "UPDATE salary SET amount = amount WHERE id = 1;",
					Username: "writer",
					Password: "w",
					Expected: []sql.Row{},
				},
				{
					Query:    "DELETE FROM salary WHERE 1 = 0;",
					Username: "writer",
					Password: "w",
					Expected: []sql.Row{},
				},
				{
					Query:    "SELECT * FROM salary;",
					Username: "contributor",
					Password: "c",
					Expected: []sql.Row{{1, 12500}},
				},
			},
		},
	})
}

// TestDropRoleCleansPersistedAuthorizationReferences verifies that no reference to a dropped role survives reload.
func TestDropRoleCleansPersistedAuthorizationReferences(t *testing.T) {
	// Keep the directory alive after the test because auth retains its file system globally and later tests may persist
	// changes through it.
	tempDir, err := os.MkdirTemp(os.TempDir(), t.Name())
	if err != nil {
		t.Fatal(err)
	}
	fileSystem, err := filesys.LocalFilesysWithWorkingDir(tempDir)
	if err != nil {
		t.Fatal(err)
	}
	doltEnv := env.Load(context.Background(), env.GetCurrentUserHomeDir, fileSystem, doltdb.LocalDirDoltDB, server.Version)
	auth.Init(doltEnv, nil)

	survivor := auth.CreateDefaultRole("survivor")
	auth.SetRole(survivor)
	otherGroup := auth.CreateDefaultRole("other_group")
	auth.SetRole(otherGroup)
	dropped := auth.CreateDefaultRole("dropped")
	auth.SetRole(dropped)

	droppedGrant := auth.GrantedPrivilege{Privilege: auth.Privilege_SELECT, GrantedBy: dropped.ID()}
	postgres := auth.GetRole("postgres")
	postgresGrant := auth.GrantedPrivilege{Privilege: auth.Privilege_SELECT, GrantedBy: postgres.ID()}
	databaseKey := auth.DatabasePrivilegeKey{Role: dropped.ID(), Name: "database"}
	schemaKey := auth.SchemaPrivilegeKey{Role: dropped.ID(), Database: "db", Schema: "schema"}
	tableKey := auth.TablePrivilegeKey{Role: dropped.ID(), Database: "db", Table: doltdb.TableName{Schema: "schema", Name: "table"}}
	sequenceKey := auth.SequencePrivilegeKey{Role: dropped.ID(), Database: "db", Schema: "schema", Name: "sequence"}
	routineKey := auth.RoutinePrivilegeKey{Role: dropped.ID(), Database: "db", Schema: "schema", Name: "routine"}
	auth.AddDatabasePrivilege(databaseKey, postgresGrant, false)
	auth.AddSchemaPrivilege(schemaKey, postgresGrant, false)
	auth.AddTablePrivilege(tableKey, postgresGrant, false)
	auth.AddSequencePrivilege(sequenceKey, postgresGrant, false)
	auth.AddRoutinePrivilege(routineKey, postgresGrant, false)

	survivorDatabaseKey := auth.DatabasePrivilegeKey{Role: survivor.ID(), Name: "granted_database"}
	survivorSchemaKey := auth.SchemaPrivilegeKey{Role: survivor.ID(), Database: "db", Schema: "granted_schema"}
	survivorTableKey := auth.TablePrivilegeKey{Role: survivor.ID(), Database: "db", Table: doltdb.TableName{Schema: "schema", Name: "granted_table"}}
	survivorSequenceKey := auth.SequencePrivilegeKey{Role: survivor.ID(), Database: "db", Schema: "schema", Name: "granted_sequence"}
	survivorRoutineKey := auth.RoutinePrivilegeKey{Role: survivor.ID(), Database: "db", Schema: "schema", Name: "granted_routine"}
	mixedDatabaseKey := auth.DatabasePrivilegeKey{Role: survivor.ID(), Name: "mixed_database"}
	auth.AddDatabasePrivilege(survivorDatabaseKey, droppedGrant, false)
	auth.AddSchemaPrivilege(survivorSchemaKey, droppedGrant, false)
	auth.AddTablePrivilege(survivorTableKey, droppedGrant, false)
	auth.AddSequencePrivilege(survivorSequenceKey, droppedGrant, false)
	auth.AddRoutinePrivilege(survivorRoutineKey, droppedGrant, false)
	auth.AddDatabasePrivilege(mixedDatabaseKey, droppedGrant, false)
	auth.AddDatabasePrivilege(mixedDatabaseKey, postgresGrant, false)

	auth.AddMemberToGroup(dropped.ID(), otherGroup.ID(), false, survivor.ID())
	auth.AddMemberToGroup(survivor.ID(), dropped.ID(), false, survivor.ID())
	auth.AddMemberToGroup(survivor.ID(), otherGroup.ID(), false, dropped.ID())
	auth.DropRole(dropped.Name)
	if err = auth.PersistChanges(nil, nil); err != nil {
		t.Fatal(err)
	}
	auth.Init(doltEnv, nil)

	assertNoPrivilege := func(name string, hasPrivilege bool) {
		t.Helper()
		if hasPrivilege {
			t.Errorf("dropped role reference retained %s privilege", name)
		}
	}
	assertNoPrivilege("database grantee", auth.HasDatabasePrivilege(databaseKey, auth.Privilege_SELECT))
	assertNoPrivilege("schema grantee", auth.HasSchemaPrivilege(schemaKey, auth.Privilege_SELECT))
	assertNoPrivilege("table grantee", auth.HasTablePrivilege(tableKey, auth.Privilege_SELECT))
	assertNoPrivilege("sequence grantee", auth.HasSequencePrivilege(sequenceKey, auth.Privilege_SELECT))
	assertNoPrivilege("routine grantee", auth.HasRoutinePrivilege(routineKey, auth.Privilege_SELECT))
	assertNoPrivilege("database grantor", auth.HasDatabasePrivilege(survivorDatabaseKey, auth.Privilege_SELECT))
	assertNoPrivilege("schema grantor", auth.HasSchemaPrivilege(survivorSchemaKey, auth.Privilege_SELECT))
	assertNoPrivilege("table grantor", auth.HasTablePrivilege(survivorTableKey, auth.Privilege_SELECT))
	assertNoPrivilege("sequence grantor", auth.HasSequencePrivilege(survivorSequenceKey, auth.Privilege_SELECT))
	assertNoPrivilege("routine grantor", auth.HasRoutinePrivilege(survivorRoutineKey, auth.Privilege_SELECT))
	if !auth.HasDatabasePrivilege(mixedDatabaseKey, auth.Privilege_SELECT) {
		t.Error("dropping one grantor removed the surviving grant")
	}
	if auth.HasRoleMembership(dropped.ID(), otherGroup.ID()) {
		t.Error("dropped role retained membership as member")
	}
	if auth.HasRoleMembership(survivor.ID(), dropped.ID()) {
		t.Error("dropped role retained membership as group")
	}
	if auth.HasRoleMembership(survivor.ID(), otherGroup.ID()) {
		t.Error("dropped role retained membership as grantor")
	}
}

// TestAuthDoltProcedures tests that Dolt procedure functions apply permission checks for SUPERUSERs and basic users in
// SELECT statements. We test both CALL and SELECT to avoid regressions in [node.Call], where previous Doltgres'
// versions fell back to the node runner (on CALL an error is returned to use SELECT now). Some procedures also use [os]
// package calls like [os.TempDir] which can crash [filesys.InMemFS], so we use the local file system.
//
// Each time a new Dolt procedure is introduced in a ScriptTest, it's grouped into a set of related procedures. Each set
// is separated by a new line.
func TestAuthDoltProcedures(t *testing.T) {
	tempDir, err := os.MkdirTemp("", t.Name())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(tempDir) })
	authTestFireUrl := func(path string) string {
		return "file://" + filepath.ToSlash(filepath.Join(tempDir, path))
	}
	RunScripts(t, []ScriptTest{
		{
			UseLocalFileSystem: true,
			Name:               "SUPERUSER authorization for CALL executing Dolt stored procedures",
			SetUpScript: []string{
				authTestCreateSuperUser,
				"create table test_table (v int);",
				"insert into test_table values (1);",
				"select dolt_add('test_table');",
				"select dolt_commit('-m', 'add test table');",
			},
			Assertions: []ScriptTestAssertion{
				authTestAssertAsSuper(fmt.Sprintf("call dolt_backup('sync-url', '%s');", authTestFireUrl("bak1")), nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsSuper(fmt.Sprintf("call dolt_backup('add', 'bak1', '%s');", authTestFireUrl("bak1")), nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsSuper("call dolt_checkout('-b', 'test');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsSuper("call dolt_branch('new_branch');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsSuper("insert into test_table values (2);", []sql.Row{}, ""),
				authTestAssertAsSuper("call dolt_add('.');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsSuper("call dolt_commit('-m', 'amend test table');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsSuper("call dolt_checkout('main');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsSuper("call dolt_cherry_pick('test');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsSuper("call dolt_clean('--dry-run');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsSuper(fmt.Sprintf("call dolt_clone('%s', 'cloned_bak1');", authTestFireUrl("bak1")), nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsSuper("set authtest.hash = ''", []sql.Row{}, ""),
				authTestAssertAsSuper("call dolt_commit_hash_out('authtest.hash', '-am', 'add val 3 to test table')", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsSuper("call dolt_checkout('-b', 'conflict');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsSuper("update test_table set v = -1 where v = 1;", []sql.Row{}, ""),
				authTestAssertAsSuper("call dolt_commit('-am', 'amend 1 to -1');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsSuper("call dolt_checkout('main');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsSuper("update test_table set v = -2 where v = 1;", []sql.Row{}, ""),
				authTestAssertAsSuper("call dolt_commit('-am', 'amend 2 to -2');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsSuper("set dolt_allow_commit_conflicts to 1;", []sql.Row{}, ""),
				authTestAssertAsSuper("call dolt_merge('conflict');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsSuper("call dolt_conflicts_resolve('--theirs', 'test_table');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsSuper("call dolt_count_commits('--from=main', '--to=test');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsSuper("call dolt_backup('remove', 'bak1');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsSuper(fmt.Sprintf("call dolt_remote('add', 'origin', '%s');", authTestFireUrl("bak1")), nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsSuper("call dolt_fetch('origin', 'main');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsSuper("call dolt_undrop('cloned_bak1');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsSuper("call dolt_commit('-am', 'resolve conflicts');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsSuper("call dolt_update_column_tag('test_table', 'v', '123');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				// TODO(elianddb): "procedure aggregation is not yet supported" error blocks no-parameter CALLs
				authTestSkipAsSuper("call dolt_purge_dropped_databases();", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsSuper("call dolt_checkout('test');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsSuper("call dolt_rebase('-i', 'main');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsSuper("call dolt_rebase('--abort');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsSuper("create table to_rm (v int);", []sql.Row{}, ""),
				authTestAssertAsSuper("call dolt_add('to_rm');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsSuper("call dolt_commit('-m', 'clean state to_rm');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsSuper("call dolt_rm('to_rm');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsSuper("call dolt_gc('--shallow');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				// TODO(elianddb): "procedure aggregation is not yet supported" error blocks no-parameter CALLs
				authTestSkipAsSuper("call dolt_thread_dump();", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsSuper("call dolt_commit('-m', 'rm to_rm');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsSuper("call dolt_push('origin', 'test');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsSuper("call dolt_pull('origin', 'test');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsSuper("call dolt_reset('--soft', 'HEAD~1');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsSuper("call dolt_stash('push', 'to_rm');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsSuper("call dolt_tag('-m', 'dolt_rm procedure', 'to_rm', 'HEAD');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsSuper("call dolt_verify_constraints('--all');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsSuper("call dolt_stats_info('--short');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				// TODO(elianddb): "procedure aggregation is not yet supported" error blocks no-parameter CALLs
				authTestSkipAsSuper("call dolt_stats_wait();", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestSkipAsSuper("call dolt_stats_flush();", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestSkipAsSuper("call dolt_stats_gc();", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestSkipAsSuper("call dolt_stats_purge();", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestSkipAsSuper("call dolt_stats_restart();", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestSkipAsSuper("call dolt_stats_once();", nil, functions.ErrDoltProcedureSelectOnly.Error()),
			},
		},
		{
			UseLocalFileSystem: true,
			Name:               "Basic user authentication for CALL executing Dolt stored procedures",
			SetUpScript: []string{
				authTestCreateBasicUser,
				fmt.Sprintf("alter user %s createdb;", authTestBasicUser),
				authTestCreateSuperUser,
				"create table test_table (v int);",
				"insert into test_table values (1);",
				"select dolt_add('test_table');",
				"select dolt_commit('-m', 'add test table');",
			},
			Assertions: []ScriptTestAssertion{
				authTestAssertAsBasic(fmt.Sprintf("call dolt_backup('sync-url', '%s');", authTestFireUrl("bak1")), nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsBasic(fmt.Sprintf("call dolt_backup('add', 'bak1', '%s');", authTestFireUrl("bak1")), nil, functions.ErrDoltProcedureSelectOnly.Error()),

				// Grant user access to test_table before checkout to avoid merge conflict in later cherry-pick.
				authTestGrantBasic("schema public", "all"),
				authTestGrantBasic("test_table", "select", "insert", "delete", "update"),
				authTestAssertAsBasic("call dolt_checkout('-b', 'test');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsBasic("call dolt_branch('new_branch');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsBasic("insert into test_table values (2);", []sql.Row{}, ""),
				authTestAssertAsBasic("call dolt_add('.');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsBasic("call dolt_commit('-m', 'amend test table');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsBasic("call dolt_checkout('main');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsBasic("call dolt_cherry_pick('test');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsBasic("call dolt_clean('--dry-run');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsBasic(fmt.Sprintf("call dolt_clone('%s', 'cloned_bak1');", authTestFireUrl("bak1")), nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsBasic("create database cloned_bak1;", []sql.Row{}, ""),

				authTestAssertAsSuper("set authtest.hash = '';", []sql.Row{}, ""),
				authTestAssertAsSuper("call dolt_commit_hash_out('authtest.hash', '-am', 'add val 3 to test table');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsBasic("call dolt_checkout('-b', 'conflict');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsBasic("update test_table set v = -1 where v = 1;", []sql.Row{}, ""),
				authTestAssertAsBasic("call dolt_commit('-am', 'amend 1 to -1');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsBasic("call dolt_checkout('main');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsBasic("update test_table set v = -2 where v = 1;", []sql.Row{}, ""),
				authTestAssertAsBasic("call dolt_commit('-am', 'amend 2 to -2');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsBasic("set dolt_allow_commit_conflicts to 1;", []sql.Row{}, ""),
				authTestAssertAsBasic("call dolt_merge('conflict');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsBasic("call dolt_conflicts_resolve('--theirs', 'test_table');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsBasic("call dolt_count_commits('--from=main', '--to=test');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsBasic("call dolt_backup('remove', 'bak1');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsBasic(fmt.Sprintf("call dolt_remote('add', 'origin', '%s');", authTestFireUrl("bak1")), nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsBasic("call dolt_fetch('origin', 'main');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsBasic("call dolt_undrop('cloned_bak1');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsBasic("call dolt_commit('-am', 'resolve conflicts');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsBasic("call dolt_update_column_tag('test_table', 'v', '123');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsBasic("drop database cloned_bak1;", nil, "must be owner of database cloned_bak1"),
				authTestAssertAsSuper("drop database cloned_bak1;", []sql.Row{}, ""),
				// TODO(elianddb): "procedure aggregation is not yet supported" error blocks no-parameter CALLs
				authTestSkipAssertAsBasic("call dolt_purge_dropped_databases();", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsBasic("call dolt_checkout('test');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsBasic("call dolt_rebase('-i', 'main');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsBasic("call dolt_rebase('--abort');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsBasic("create table to_rm (v int);", []sql.Row{}, ""),
				authTestAssertAsBasic("call dolt_add('to_rm');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsBasic("call dolt_commit('-m', 'clean state to_rm');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsBasic("call dolt_rm('to_rm');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsBasic("call dolt_gc('--shallow');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				// TODO(elianddb): "procedure aggregation is not yet supported" error blocks no-parameter CALLs
				authTestSkipAssertAsBasic("call dolt_thread_dump();", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsBasic("call dolt_commit('-m', 'rm to_rm');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsBasic("call dolt_push('origin', 'test');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsBasic("call dolt_pull('origin', 'test');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsBasic("call dolt_reset('--soft', 'HEAD~1');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsBasic("call dolt_stash('push', 'to_rm');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsBasic("call dolt_tag('-m', 'dolt_rm procedure', 'to_rm', 'HEAD');", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestAssertAsBasic("call dolt_verify_constraints('--all');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				authTestAssertAsBasic("call dolt_stats_info('--short');", nil, functions.ErrDoltProcedureSelectOnly.Error()),

				// TODO(elianddb): "procedure aggregation is not yet supported" error blocks no-parameter CALLs
				authTestSkipAssertAsBasic("call dolt_stats_wait();", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestSkipAssertAsBasic("call dolt_stats_flush();", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestSkipAssertAsBasic("call dolt_stats_gc();", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestSkipAssertAsBasic("call dolt_stats_purge();", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestSkipAssertAsBasic("call dolt_stats_restart();", nil, functions.ErrDoltProcedureSelectOnly.Error()),
				authTestSkipAssertAsBasic("call dolt_stats_once();", nil, functions.ErrDoltProcedureSelectOnly.Error()),
			},
		},
		{
			UseLocalFileSystem: true,
			Name:               "SUPERUSER authorization for SELECT executing Dolt stored procedures",
			SetUpScript: []string{
				authTestCreateSuperUser,
				"create table test_table (v int);",
				"insert into test_table values (1);",
				"select dolt_add('test_table');",
				"select dolt_commit('-m', 'add test table');",
			},
			Assertions: []ScriptTestAssertion{
				authTestAssertAsSuper(fmt.Sprintf("select dolt_backup('sync-url', '%s');", authTestFireUrl("bak1")), []sql.Row{{int64(0)}}, ""),
				authTestAssertAsSuper(fmt.Sprintf("select dolt_backup('add', 'bak1', '%s');", authTestFireUrl("bak1")), []sql.Row{{int64(0)}}, ""),

				authTestAssertAsSuper("select dolt_checkout('-b', 'test');", []sql.Row{{[]any{int64(0), "Switched to branch 'test'"}}}, ""),

				authTestAssertAsSuper("select dolt_branch('new_branch');", []sql.Row{{int64(0)}}, ""),

				authTestAssertAsSuper("insert into test_table values (2);", []sql.Row{}, ""),
				authTestAssertAsSuper("select dolt_add('.');", []sql.Row{{int64(0)}}, ""),
				authTestAssertAsSuper("select length(dolt_commit('-m', 'amend test table')::text) = 32;", []sql.Row{{"t"}}, ""),

				authTestAssertAsSuper("select dolt_checkout('main');", []sql.Row{{[]any{int64(0), "Switched to branch 'main'"}}}, ""),
				authTestAssertAsSuper("select length(dolt_cherry_pick('test')::text);", []sql.Row{{40}}, ""),

				authTestAssertAsSuper("select dolt_clean('--dry-run');", []sql.Row{{int64(0)}}, ""),

				authTestAssertAsSuper(fmt.Sprintf("select dolt_clone('%s', 'cloned_bak1');", authTestFireUrl("bak1")), []sql.Row{{int64(0)}}, ""),

				authTestAssertAsSuper("set authtest.hash = '';", []sql.Row{}, ""),
				// TODO(elianddb): variadic parameter support for Dolt stored procedures functions
				authTestSkipAsSuper("select dolt_commit_hash_out('authtest.hash', '-am', 'add val 3 to test table');", []sql.Row{{int64(0)}}, ""),

				authTestAssertAsSuper("select dolt_checkout('-b', 'conflict');", []sql.Row{{[]any{int64(0), "Switched to branch 'conflict'"}}}, ""),
				authTestAssertAsSuper("update test_table set v = -1 where v = 1;", []sql.Row{}, ""),
				authTestAssertAsSuper("select length(dolt_commit('-am', 'amend 1 to -1')::text) = 32;", []sql.Row{{"t"}}, ""),
				authTestAssertAsSuper("select dolt_checkout('main');", []sql.Row{{[]any{int64(0), "Switched to branch 'main'"}}}, ""),
				authTestAssertAsSuper("update test_table set v = -2 where v = 1;", []sql.Row{}, ""),
				authTestAssertAsSuper("select length(dolt_commit('-am', 'amend 2 to -2')::text) = 32;", []sql.Row{{"t"}}, ""),
				authTestAssertAsSuper("set dolt_allow_commit_conflicts to 1;", []sql.Row{}, ""),
				authTestAssertAsSuper("select dolt_merge('conflict');", []sql.Row{{[]any{"", int64(0), int64(1), "conflicts found"}}}, ""),

				authTestAssertAsSuper("select dolt_conflicts_resolve('--theirs', 'test_table');", []sql.Row{{int64(0)}}, ""),

				// TODO(elianddb): unsupported type uint64
				authTestSkipAsSuper("select dolt_count_commits('--from=main', '--to=test');", []sql.Row{{int64(0)}}, ""),

				authTestAssertAsSuper("select dolt_backup('remove', 'bak1');", []sql.Row{{int64(0)}}, ""),
				authTestAssertAsSuper(fmt.Sprintf("select dolt_backup('add', 'bak2', '%s');", authTestFireUrl("bak2")), []sql.Row{{int64(0)}}, ""),
				authTestAssertAsSuper("select dolt_backup('sync', 'bak2');", []sql.Row{{int64(0)}}, ""),
				authTestAssertAsSuper(fmt.Sprintf("select dolt_backup('restore', '%s', 'restored_db');", authTestFireUrl("bak2")), []sql.Row{{int64(0)}}, ""),
				authTestAssertAsSuper("drop database restored_db;", []sql.Row{}, ""),
				authTestAssertAsSuper("select dolt_backup('remove', 'bak2');", []sql.Row{{int64(0)}}, ""),
				authTestAssertAsSuper(fmt.Sprintf("select dolt_remote('add', 'origin', '%s');", authTestFireUrl("bak1")), []sql.Row{{int64(0)}}, ""),

				authTestAssertAsSuper("select dolt_fetch('origin', 'main');", []sql.Row{{int64(0)}}, ""),

				authTestAssertAsSuper("drop database cloned_bak1", []sql.Row{}, ""),
				authTestAssertAsSuper("select dolt_undrop('cloned_bak1');", []sql.Row{{int64(0)}}, ""),

				authTestAssertAsSuper("select length(dolt_commit('-am', 'resolve conflicts')::text) = 32;", []sql.Row{{"t"}}, ""),
				// TODO(elianddb): table test_table does not exist (also tried with public.test_table)
				authTestSkipAsSuper("select dolt_update_column_tag('test_table', 'v', '123');", []sql.Row{{int64(0)}}, ""),

				authTestAssertAsSuper("drop database cloned_bak1", []sql.Row{}, ""),
				authTestAssertAsSuper("select dolt_purge_dropped_databases();", []sql.Row{{int64(0)}}, ""),

				authTestAssertAsSuper("select dolt_checkout('test');", []sql.Row{{[]any{int64(0), "Switched to branch 'test'"}}}, ""),
				authTestAssertAsSuper(
					"select dolt_rebase('-i', 'main');",
					[]sql.Row{{[]any{int64(0), "interactive rebase started on branch dolt_rebase_test; adjust the rebase plan in the dolt_rebase table, then continue rebasing by calling dolt_rebase('--continue')"}}},
					""),
				authTestAssertAsSuper("select dolt_rebase('--abort');", []sql.Row{{[]any{int64(0), "Interactive rebase aborted"}}}, ""),

				authTestAssertAsSuper("create table to_rm (v int);", []sql.Row{}, ""),
				authTestAssertAsSuper("select dolt_add('to_rm');", []sql.Row{{int64(0)}}, ""),
				authTestAssertAsSuper("select length(dolt_commit('-m', 'clean state to_rm')::text) = 32;", []sql.Row{{"t"}}, ""),
				authTestAssertAsSuper("select dolt_rm('to_rm');", []sql.Row{{int64(0)}}, ""),

				authTestAssertAsSuper("select dolt_gc('--shallow');", []sql.Row{{int64(0)}}, ""),

				// The paths for files, memory addresses, and number of goroutines can be different per OS.
				authTestAssertAsSuper("select instr(dolt_thread_dump()::text, 'goroutine') > 0;", []sql.Row{{"t"}}, ""),

				authTestAssertAsSuper("select length(dolt_commit('-m', 'rm to_rm')::text) = 32;", []sql.Row{{"t"}}, ""),
				authTestAssertAsSuper(
					"select dolt_push('origin', 'test');",
					[]sql.Row{{[]any{int64(0), fmt.Sprintf("To %s\n * [new branch]          test -> test", authTestFireUrl("bak1"))}}},
					""),
				authTestAssertAsSuper("select dolt_pull('origin', 'test');", []sql.Row{{[]any{int64(0), int64(0), "Everything up-to-date"}}}, ""),

				authTestAssertAsSuper("select dolt_reset('--soft', 'HEAD~1');", []sql.Row{{int64(0)}}, ""),
				// TODO(elianddb): unsupported type int
				authTestSkipAsSuper("select dolt_stash('push', 'to_rm');", []sql.Row{{int64(0)}}, ""),

				authTestAssertAsSuper("select dolt_tag('-m', 'dolt_rm procedure', 'to_rm', 'HEAD');", []sql.Row{{int64(0)}}, ""),
				authTestAssertAsSuper("select dolt_verify_constraints('--all');", []sql.Row{{int64(0)}}, ""),

				// TODO(elianddb): provider does not implement ExtendedStatsProvider
				authTestSkipAsSuper("select dolt_stats_info('--short');", []sql.Row{{int64(0)}}, ""),
				authTestSkipAsSuper("select dolt_stats_wait();", []sql.Row{{int64(0)}}, ""),
				authTestSkipAsSuper("select dolt_stats_flush();", []sql.Row{{int64(0)}}, ""),
				authTestSkipAsSuper("select dolt_stats_gc();", []sql.Row{{int64(0)}}, ""),
				authTestSkipAsSuper("select dolt_stats_purge();", []sql.Row{{int64(0)}}, ""),
				authTestSkipAsSuper("select dolt_stats_restart();", []sql.Row{{int64(0)}}, ""),
				authTestSkipAsSuper("select dolt_stats_once();", []sql.Row{{int64(0)}}, ""),
			},
		},
		{
			UseLocalFileSystem: true,
			Name:               "Basic user authorization for SELECT executing Dolt stored procedures",
			SetUpScript: []string{
				authTestCreateBasicUser,
				fmt.Sprintf("alter user %s createdb;", authTestBasicUser),
				authTestCreateSuperUser,
				"create table test_table (v int);",
				"insert into test_table values (1);",
				"select dolt_add('test_table');",
				"select dolt_commit('-m', 'add test table');",
			},
			Assertions: []ScriptTestAssertion{
				authTestAssertAsBasic(fmt.Sprintf("select dolt_backup('sync-url', '%s');", authTestFireUrl("bak1")), nil, functions.ErrDoltProcedurePermissionDenied.Error()),
				authTestAssertAsBasic(fmt.Sprintf("select dolt_backup('add', 'bak1', '%s');", authTestFireUrl("bak1")), nil, functions.ErrDoltProcedurePermissionDenied.Error()),

				// Grant user access to test_table before checkout to avoid merge conflict in later cherry-pick.
				authTestGrantBasic("schema public", "all"),
				authTestGrantBasic("test_table", "select", "insert", "delete", "update"),
				authTestAssertAsBasic("select dolt_checkout('-b', 'test');", []sql.Row{{[]any{int64(0), "Switched to branch 'test'"}}}, ""),

				authTestAssertAsBasic("select dolt_branch('new_branch');", []sql.Row{{int64(0)}}, ""),

				authTestAssertAsBasic("insert into test_table values (2);", []sql.Row{}, ""),
				authTestAssertAsBasic("select dolt_add('.');", []sql.Row{{int64(0)}}, ""),
				authTestAssertAsBasic("select length(dolt_commit('-m', 'amend test table')::text) = 32;", []sql.Row{{"t"}}, ""),

				authTestAssertAsBasic("select dolt_checkout('main');", []sql.Row{{[]any{int64(0), "Switched to branch 'main'"}}}, ""),
				authTestAssertAsBasic("select length(dolt_cherry_pick('test')::text);", []sql.Row{{40}}, ""),

				authTestAssertAsBasic("select dolt_clean('--dry-run');", []sql.Row{{int64(0)}}, ""),

				authTestAssertAsBasic(fmt.Sprintf("select dolt_clone('%s', 'cloned_bak1');", authTestFireUrl("bak1")), nil, functions.ErrDoltProcedurePermissionDenied.Error()),
				authTestAssertAsBasic("create database cloned_bak1;", []sql.Row{}, ""),

				authTestAssertAsBasic("set authtest.hash = '';", []sql.Row{}, ""),
				// TODO(elianddb): variadic parameter support for Dolt stored procedures
				authTestSkipAssertAsBasic("select dolt_commit_hash_out('authtest.hash', '-am', 'add val 3 to test table');", []sql.Row{{int64(0)}}, ""),

				authTestAssertAsBasic("select dolt_checkout('-b', 'conflict');", []sql.Row{{[]any{int64(0), "Switched to branch 'conflict'"}}}, ""),
				authTestAssertAsBasic("update test_table set v = -1 where v = 1;", []sql.Row{}, ""),
				authTestAssertAsBasic("select length(dolt_commit('-am', 'amend 1 to -1')::text) = 32;", []sql.Row{{"t"}}, ""),
				authTestAssertAsBasic("select dolt_checkout('main');", []sql.Row{{[]any{int64(0), "Switched to branch 'main'"}}}, ""),
				authTestAssertAsBasic("update test_table set v = -2 where v = 1;", []sql.Row{}, ""),
				authTestAssertAsBasic("select length(dolt_commit('-am', 'amend 2 to -2')::text) = 32;", []sql.Row{{"t"}}, ""),
				authTestAssertAsBasic("set dolt_allow_commit_conflicts to 1;", []sql.Row{}, ""),
				authTestAssertAsBasic("select dolt_merge('conflict');", []sql.Row{{[]any{"", int64(0), int64(1), "conflicts found"}}}, ""),

				authTestAssertAsBasic("select dolt_conflicts_resolve('--theirs', 'test_table');", []sql.Row{{int64(0)}}, ""),

				// TODO(elianddb): unsupported type uint64
				authTestSkipAssertAsBasic("select dolt_count_commits('--from=main', '--to=test');", []sql.Row{{int64(0)}}, ""),

				authTestAssertAsBasic("select dolt_backup('remove', 'bak1');", nil, functions.ErrDoltProcedurePermissionDenied.Error()),
				authTestAssertAsBasic("select dolt_backup('sync', 'bak1');", nil, functions.ErrDoltProcedurePermissionDenied.Error()),
				authTestAssertAsBasic(fmt.Sprintf("select dolt_backup('restore', '%s', 'restored_db');", authTestFireUrl("bak1")), nil, functions.ErrDoltProcedurePermissionDenied.Error()),
				authTestAssertAsBasic(fmt.Sprintf("select dolt_remote('add', 'origin', '%s');", authTestFireUrl("bak1")), nil, functions.ErrDoltProcedurePermissionDenied.Error()),

				authTestAssertAsBasic("select dolt_fetch('origin', 'main');", nil, functions.ErrDoltProcedurePermissionDenied.Error()),

				authTestAssertAsBasic("drop database cloned_bak1", nil, "must be owner of database cloned_bak1"),
				authTestAssertAsSuper("drop database cloned_bak1", []sql.Row{}, ""),
				authTestAssertAsBasic("select dolt_undrop('cloned_bak1');", nil, functions.ErrDoltProcedurePermissionDenied.Error()),

				authTestAssertAsBasic("select length(dolt_commit('-am', 'resolve conflicts')::text) = 32;", []sql.Row{{"t"}}, ""),
				// TODO(elianddb): table test_table does not exist (also tried with public.test_table)
				authTestSkipAssertAsBasic("select dolt_update_column_tag('test_table', 'v', '123');", []sql.Row{{int64(0)}}, ""),

				authTestAssertAsBasic("select dolt_purge_dropped_databases();", nil, functions.ErrDoltProcedurePermissionDenied.Error()),

				authTestAssertAsBasic("select dolt_checkout('test');", []sql.Row{{[]any{int64(0), "Switched to branch 'test'"}}}, ""),
				authTestAssertAsBasic(
					"select dolt_rebase('-i', 'main');",
					[]sql.Row{{[]any{int64(0), "interactive rebase started on branch dolt_rebase_test; adjust the rebase plan in the dolt_rebase table, then continue rebasing by calling dolt_rebase('--continue')"}}},
					""),
				authTestAssertAsBasic("select dolt_rebase('--abort');", []sql.Row{{[]any{int64(0), "Interactive rebase aborted"}}}, ""),

				authTestAssertAsBasic("create table to_rm (v int);", []sql.Row{}, ""),
				authTestAssertAsBasic("select dolt_add('to_rm');", []sql.Row{{int64(0)}}, ""),
				authTestAssertAsBasic("select length(dolt_commit('-m', 'clean state to_rm')::text) = 32;", []sql.Row{{"t"}}, ""),
				authTestAssertAsBasic("select dolt_rm('to_rm');", []sql.Row{{int64(0)}}, ""),

				authTestAssertAsBasic("select dolt_gc('--shallow');", nil, functions.ErrDoltProcedurePermissionDenied.Error()),

				authTestAssertAsBasic("select dolt_thread_dump();", nil, functions.ErrDoltProcedurePermissionDenied.Error()),

				authTestAssertAsBasic("select length(dolt_commit('-m', 'rm to_rm')::text) = 32;", []sql.Row{{"t"}}, ""),
				authTestAssertAsBasic("select dolt_push('origin', 'test');", nil, functions.ErrDoltProcedurePermissionDenied.Error()),
				authTestAssertAsBasic("select dolt_pull('origin', 'test');", nil, functions.ErrDoltProcedurePermissionDenied.Error()),

				authTestAssertAsBasic("select dolt_reset('--soft', 'HEAD~1');", []sql.Row{{int64(0)}}, ""),
				// TODO(elianddb): unsupported type int
				authTestSkipAssertAsBasic("select dolt_stash('push', 'to_rm');", []sql.Row{{int64(0)}}, ""),

				authTestAssertAsBasic("select dolt_tag('-m', 'dolt_rm procedure', 'to_rm', 'HEAD');", nil, functions.ErrDoltProcedurePermissionDenied.Error()),
				authTestAssertAsBasic("select dolt_verify_constraints('--all');", []sql.Row{{int64(0)}}, ""),

				// TODO(elianddb): provider does not implement ExtendedStatsProvider
				authTestSkipAssertAsBasic("select dolt_stats_info('--short');", []sql.Row{{int64(0)}}, ""),
				authTestSkipAssertAsBasic("select dolt_stats_wait();", []sql.Row{{int64(0)}}, ""),
				authTestSkipAssertAsBasic("select dolt_stats_flush();", []sql.Row{{int64(0)}}, ""),
				authTestSkipAssertAsBasic("select dolt_stats_gc();", []sql.Row{{int64(0)}}, ""),
				authTestSkipAssertAsBasic("select dolt_stats_purge();", []sql.Row{{int64(0)}}, ""),
				authTestSkipAssertAsBasic("select dolt_stats_restart();", []sql.Row{{int64(0)}}, ""),
				authTestSkipAssertAsBasic("select dolt_stats_once();", []sql.Row{{int64(0)}}, ""),
			},
		},
	})
}

// authTestAssertAsSuper returns a ScriptTestAssertion for the given |query|, |expectedResultSet|, and/or |expectedErr| using
// authTestSuperUser.
func authTestAssertAsSuper(query string, expectedResultSet []sql.Row, expectedErr string) ScriptTestAssertion {
	return ScriptTestAssertion{
		Username:    authTestSuperUser,
		Password:    authTestSuperPass,
		Query:       query,
		Expected:    expectedResultSet,
		ExpectedErr: expectedErr,
	}
}

// authTestSkipAsSuper skips the returned assertion from authTestAssertAsSuper.
func authTestSkipAsSuper(query string, expectedResultSet []sql.Row, expectedErr string) ScriptTestAssertion {
	assertion := authTestAssertAsSuper(query, expectedResultSet, expectedErr)
	assertion.Skip = true
	return assertion
}

// authTestAssertAsBasic returns a ScriptTestAssertion for the given |query|, |expectedResultSet|, and/or |expectedErr| using
// authTestBasicUser.
func authTestAssertAsBasic(query string, expected []sql.Row, expectedErr string) ScriptTestAssertion {
	return ScriptTestAssertion{
		Username:    authTestBasicUser,
		Password:    authTestBasicPass,
		Query:       query,
		Expected:    expected,
		ExpectedErr: expectedErr,
	}
}

// authTestSkipAssertAsBasic skips the returned assertion from authTestAssertAsBasic.
func authTestSkipAssertAsBasic(query string, expected []sql.Row, expectedErr string) ScriptTestAssertion {
	assertion := authTestAssertAsBasic(query, expected, expectedErr)
	assertion.Skip = true
	return assertion
}

// authTestGrantBasic grants |privileges| to authTestBasicUser on given |object| (include the object type in |object| if
// applicable).
func authTestGrantBasic(object string, privileges ...string) ScriptTestAssertion {
	return ScriptTestAssertion{
		Username: "postgres",
		Password: "password",
		Query:    fmt.Sprintf("GRANT %s ON %s TO %s", strings.Join(privileges, ","), object, authTestBasicUser),
		Expected: []sql.Row{},
	}
}

func TestPgHasRole(t *testing.T) {
	RunScripts(t, []ScriptTest{{
		Name: "pg_has_role",
		SetUpScript: []string{
			`CREATE ROLE inquiry_target`,
			`CREATE ROLE inquiry_middle`,
			`CREATE ROLE inquiry_member`,
			`CREATE ROLE inquiry_noinherit NOINHERIT`,
			`CREATE ROLE inquiry_outsider`,
			`CREATE ROLE "InquiryMixed"`,
			`GRANT inquiry_target TO inquiry_middle WITH ADMIN OPTION`,
			`GRANT inquiry_middle TO inquiry_member, inquiry_noinherit`,
		},
		Assertions: []ScriptTestAssertion{
			{Query: `SELECT pg_has_role(current_user, 'USAGE'), pg_has_role(current_user, 'MEMBER');`, Expected: []sql.Row{{"t", "t"}}},
			{Query: `SELECT pg_has_role(nspowner, 'USAGE') FROM pg_namespace WHERE nspname = 'public';`, Expected: []sql.Row{{"t"}}},
			{Query: `SELECT pg_has_role('inquiry_member', 'inquiry_target', 'MEMBER'), pg_has_role('inquiry_member', 'inquiry_target', 'USAGE');`, Expected: []sql.Row{{"t", "t"}}},
			{Query: `SELECT pg_has_role('inquiry_noinherit', 'inquiry_target', 'MEMBER'), pg_has_role('inquiry_noinherit', 'inquiry_target', 'USAGE');`, Expected: []sql.Row{{"t", "f"}}},
			{Query: `SELECT pg_has_role('inquiry_outsider', 'inquiry_target', 'MEMBER, USAGE');`, Expected: []sql.Row{{"f"}}},
			{Query: `SELECT pg_has_role('inquiry_noinherit', 'inquiry_target', ' usage , member ');`, Expected: []sql.Row{{"t"}}},
			{Query: `SELECT pg_has_role('inquiry_member', 'inquiry_target', 'MEMBER WITH ADMIN OPTION'), pg_has_role('inquiry_noinherit', 'inquiry_target', 'MEMBER WITH ADMIN OPTION');`, Expected: []sql.Row{{"t", "t"}}},
			{Query: `SELECT pg_has_role('inquiry_member', 'inquiry_target', 'MEMBER WITH GRANT OPTION'), pg_has_role('inquiry_noinherit', 'inquiry_target', 'MEMBER WITH GRANT OPTION');`, Expected: []sql.Row{{"t", "t"}}},
			{Query: `SELECT pg_has_role('inquiry_member', 'inquiry_target', 'USAGE WITH ADMIN OPTION'), pg_has_role('inquiry_noinherit', 'inquiry_target', 'USAGE WITH ADMIN OPTION');`, Expected: []sql.Row{{"t", "t"}}},
			{Query: `SELECT pg_has_role('inquiry_member', 'inquiry_target', 'USAGE WITH GRANT OPTION'), pg_has_role('inquiry_noinherit', 'inquiry_target', 'USAGE WITH GRANT OPTION');`, Expected: []sql.Row{{"t", "t"}}},
			{Query: `SELECT pg_has_role('inquiry_member', 'inquiry_middle', 'MEMBER WITH ADMIN OPTION'), pg_has_role('inquiry_outsider', 'inquiry_target', 'MEMBER WITH ADMIN OPTION');`, Expected: []sql.Row{{"f", "f"}}},
			{Query: `SELECT pg_has_role('inquiry_member', 'inquiry_member', 'USAGE'), pg_has_role('inquiry_member', 'inquiry_member', 'MEMBER WITH ADMIN OPTION');`, Expected: []sql.Row{{"t", "f"}}},
			{Query: `SELECT pg_has_role('inquiry_noinherit', 'inquiry_noinherit', 'USAGE');`, Expected: []sql.Row{{"t"}}},
			{Query: `SELECT pg_has_role('InquiryMixed', 'InquiryMixed', 'USAGE');`, Expected: []sql.Row{{"t"}}},
			{Query: `SELECT pg_has_role('inquiry_target', 'USAGE'), pg_has_role('inquiry_target', 'MEMBER WITH ADMIN OPTION');`, Expected: []sql.Row{{"t", "t"}}},
			{Query: `SELECT pg_has_role(oid, 'USAGE') FROM pg_roles WHERE rolname = 'inquiry_target';`, Expected: []sql.Row{{"t"}}},
			{Query: `SELECT pg_has_role('inquiry_member'::name, oid, 'USAGE') FROM pg_roles WHERE rolname = 'inquiry_target';`, Expected: []sql.Row{{"t"}}},
			{Query: `SELECT pg_has_role(oid, 'inquiry_target'::name, 'USAGE') FROM pg_roles WHERE rolname = 'inquiry_member';`, Expected: []sql.Row{{"t"}}},
			{Query: `SELECT pg_has_role(u.oid, r.oid, 'USAGE') FROM pg_roles u CROSS JOIN pg_roles r WHERE u.rolname = 'inquiry_member' AND r.rolname = 'inquiry_target';`, Expected: []sql.Row{{"t"}}},
			{Query: `SELECT pg_has_role(0::oid, 0::oid, 'USAGE'), pg_has_role(0::oid, 0::oid, 'MEMBER WITH ADMIN OPTION'), pg_has_role(0::oid, 'USAGE');`, Expected: []sql.Row{{"t", "f", "t"}}},
			{Query: `SELECT pg_has_role(0::oid, 'inquiry_target', 'MEMBER'), pg_has_role('inquiry_member', 0::oid, 'USAGE');`, Expected: []sql.Row{{"f", "f"}}},
			{Query: `SELECT pg_has_role(NULL::name, 'USAGE'), pg_has_role(NULL::oid, 'USAGE'), pg_has_role('inquiry_member', NULL::text), pg_has_role(NULL::name, 'inquiry_target', 'USAGE'), pg_has_role('inquiry_member', NULL::oid, 'USAGE');`, Expected: []sql.Row{{nil, nil, nil, nil, nil}}},
			{Query: `SELECT pg_has_role('inquiry_member', 'inquiry_target', '');`, ExpectedErr: "unrecognized privilege type", ExpectedErrCode: "22023"},
			{Query: `SELECT pg_has_role('inquiry_member', 'inquiry_target', 'SET');`, ExpectedErr: "unrecognized privilege type", ExpectedErrCode: "22023"},
			{Query: `SELECT pg_has_role('inquiry_member', 'inquiry_target', 'member,invalid');`, ExpectedErr: "unrecognized privilege type", ExpectedErrCode: "22023"},
			{Query: `SELECT pg_has_role('inquiry_member', 'inquiry_target', 'MEMBER WITH  ADMIN OPTION');`, ExpectedErr: "unrecognized privilege type", ExpectedErrCode: "22023"},
			{Query: `SELECT pg_has_role('inquiry_member', 'inquiry_target', 'MEMBER,');`, ExpectedErr: "unrecognized privilege type", ExpectedErrCode: "22023"},
			{Query: `SELECT pg_has_role('inquiry_missing', 'USAGE');`, ExpectedErr: "does not exist", ExpectedErrCode: "42704"},
			{Query: `SELECT pg_has_role('inquiry_missing', 'inquiry_target', 'USAGE');`, ExpectedErr: "does not exist", ExpectedErrCode: "42704"},
			{Query: `SELECT pg_has_role('public', 'inquiry_target', 'USAGE');`, ExpectedErr: "does not exist", ExpectedErrCode: "42704"},
			{Query: `SELECT pg_has_role('inquiry_member', 'public', 'USAGE');`, ExpectedErr: "does not exist", ExpectedErrCode: "42704"},
			{Query: `SET ROLE inquiry_noinherit;`},
			{Query: `SELECT pg_has_role('inquiry_target', 'MEMBER'), pg_has_role('inquiry_target', 'USAGE'), pg_has_role('inquiry_outsider', 'USAGE');`, Expected: []sql.Row{{"t", "f", "f"}}},
			{Query: `RESET ROLE;`},
			{Query: `REVOKE ADMIN OPTION FOR inquiry_target FROM inquiry_middle;`},
			{Query: `SELECT pg_has_role('inquiry_member', 'inquiry_target', 'MEMBER WITH ADMIN OPTION'), pg_has_role('inquiry_member', 'inquiry_target', 'USAGE');`, Expected: []sql.Row{{"f", "t"}}},
			{Query: `REVOKE inquiry_middle FROM inquiry_member;`},
			{Query: `SELECT pg_has_role('inquiry_member', 'inquiry_target', 'MEMBER');`, Expected: []sql.Row{{"f"}}},
		},
	}})
}

func TestHasFunctionPrivilege(t *testing.T) {
	RunScripts(t, []ScriptTest{{
		Name: "has_function_privilege",
		SetUpScript: []string{
			`CREATE ROLE function_reader`,
			`CREATE ROLE function_member`,
			`CREATE ROLE function_noinherit NOINHERIT`,
			`CREATE ROLE function_outsider`,
			`GRANT function_reader TO function_member, function_noinherit`,
			`CREATE FUNCTION public.privilege_test(integer) RETURNS integer LANGUAGE SQL AS 'SELECT $1'`,
		},
		Assertions: []ScriptTestAssertion{
			{Query: `SELECT has_function_privilege('pg_catalog.version()', 'EXECUTE')`, Expected: []sql.Row{{"t"}}},
			{Query: `SELECT has_function_privilege('version()'::regprocedure::oid, 'execute')`, Expected: []sql.Row{{"t"}}},
			{Query: `SELECT has_function_privilege('function_outsider', 'version()', 'execute'), has_function_privilege('function_outsider', 'version()', 'EXECUTE WITH GRANT OPTION')`, Expected: []sql.Row{{"t", "f"}}},
			{Query: `SELECT has_function_privilege('public', 'privilege_test(integer)', 'execute'), has_function_privilege(0::oid, 'privilege_test(integer)', 'execute')`, Expected: []sql.Row{{"t", "t"}}},
			{Query: `REVOKE EXECUTE ON FUNCTION public.privilege_test(integer) FROM PUBLIC`},
			{Query: `SELECT has_function_privilege('function_outsider', 'privilege_test(integer)', 'execute'), has_function_privilege('privilege_test(integer)', 'execute with grant option')`, Expected: []sql.Row{{"f", "t"}}},
			{Query: `GRANT EXECUTE ON FUNCTION public.privilege_test(integer) TO function_reader WITH GRANT OPTION`},
			{Query: `SELECT has_function_privilege('function_member', 'privilege_test(integer)', ' execute , EXECUTE WITH GRANT OPTION '), has_function_privilege('function_noinherit', 'privilege_test(integer)', 'execute')`, Expected: []sql.Row{{"t", "f"}}},
			{Query: `SELECT has_function_privilege('function_reader'::name, oid, 'execute') FROM pg_proc WHERE proname='privilege_test'`, Expected: []sql.Row{{"t"}}},
			{Query: `SELECT has_function_privilege(oid, 'privilege_test(integer)'::text, 'execute') FROM pg_roles WHERE rolname='function_reader'`, Expected: []sql.Row{{"t"}}},
			{Query: `SELECT has_function_privilege(r.oid, p.oid, 'execute') FROM pg_roles r CROSS JOIN pg_proc p WHERE r.rolname='function_reader' AND p.proname='privilege_test'`, Expected: []sql.Row{{"t"}}},
			{Query: `SELECT has_function_privilege(0::oid, 'execute'), has_function_privilege('function_reader', 0::oid, 'execute'), has_function_privilege(0::oid, 0::oid, 'execute')`, Expected: []sql.Row{{nil, nil, nil}}},
			{Query: `SELECT has_function_privilege(NULL::text, 'execute'), has_function_privilege(NULL::oid, 'execute'), has_function_privilege('version()', NULL::text), has_function_privilege(NULL::name, 'version()', 'execute')`, Expected: []sql.Row{{nil, nil, nil, nil}}},
			{Query: `CREATE PROCEDURE privilege_procedure() LANGUAGE SQL AS 'SELECT 1';`},
			{Query: `SELECT has_function_privilege('public', 'privilege_procedure()', 'execute');`, Expected: []sql.Row{{"t"}}},
			{Query: `SELECT has_function_privilege(oid, 'execute') FROM pg_proc WHERE proname='privilege_procedure';`, Expected: []sql.Row{{"t"}}},
			{Query: `SET ROLE function_member`},
			{Query: `SELECT has_function_privilege(oid, 'execute') FROM pg_proc WHERE proname='privilege_test';`, Expected: []sql.Row{{"t"}}},
			{Query: `SELECT has_function_privilege('privilege_test(integer)', 'execute'), has_function_privilege('privilege_test(integer)', 'execute with grant option')`, Expected: []sql.Row{{"t", "t"}}},
			{Query: `RESET ROLE`},
			{Query: `REVOKE GRANT OPTION FOR EXECUTE ON FUNCTION public.privilege_test(integer) FROM function_reader`},
			{Query: `SELECT has_function_privilege('function_member', 'privilege_test(integer)', 'execute with grant option'), has_function_privilege('function_member', 'privilege_test(integer)', 'execute with grant option, execute')`, Expected: []sql.Row{{"f", "t"}}},
			{Query: `REVOKE EXECUTE ON FUNCTION public.privilege_test(integer) FROM function_reader`},
			{Query: `SELECT has_function_privilege('function_member', 'privilege_test(integer)', 'execute')`, Expected: []sql.Row{{"f"}}},
			{Query: `SELECT has_function_privilege('0', 'execute');`, ExpectedErr: "does not exist", ExpectedErrCode: "42883"},
			{Query: `SELECT has_function_privilege('99999999', 'execute');`, Expected: []sql.Row{{"t"}}},
			{Query: `SELECT has_function_privilege('public', '99999999', 'execute');`, ExpectedErr: "does not exist", ExpectedErrCode: "42883"},
			{Query: `CREATE SCHEMA privilege_schema;`},
			{Query: `CREATE FUNCTION privilege_schema."MixedFunction"(text) RETURNS text LANGUAGE SQL AS 'SELECT $1';`},
			{Query: `SET search_path TO privilege_schema, public;`},
			{Query: `SELECT has_function_privilege('public', '"MixedFunction"(text)', 'execute');`, Expected: []sql.Row{{"t"}}},
			{Query: `RESET search_path;`},
			{Query: `SELECT has_function_privilege('public', 'privilege_schema."MixedFunction"(text)', 'execute');`, Expected: []sql.Row{{"t"}}},
			{Query: `SELECT has_function_privilege('privilege_schema."MixedFunction"(integer)', 'execute');`, ExpectedErr: "does not exist", ExpectedErrCode: "42883"},
			{Query: `CREATE TABLE saved_function_oid AS SELECT oid FROM pg_proc WHERE proname = 'MixedFunction';`},
			{Query: `DROP FUNCTION privilege_schema."MixedFunction"(text);`},
			{Query: `SELECT has_function_privilege(oid, 'execute') FROM saved_function_oid;`, Expected: []sql.Row{{nil}}},
			{Query: `ALTER DEFAULT PRIVILEGES REVOKE EXECUTE ON FUNCTIONS FROM PUBLIC;`},
			{Query: `CREATE FUNCTION privilege_private() RETURNS integer LANGUAGE SQL AS 'SELECT 1';`},
			{Query: `SELECT has_function_privilege('public', 'privilege_private()', 'execute');`, Expected: []sql.Row{{"f"}}},
			{Query: `ALTER DEFAULT PRIVILEGES GRANT EXECUTE ON FUNCTIONS TO PUBLIC;`},
			{Query: `SELECT has_function_privilege('missing_function()', 'execute')`, ExpectedErr: "does not exist", ExpectedErrCode: "42883"},
			{Query: `SELECT has_function_privilege('missing_role', 'version()', 'execute')`, ExpectedErr: "does not exist", ExpectedErrCode: "42704"},
			{Query: `SELECT has_function_privilege('version()', '')`, ExpectedErr: "unrecognized privilege type", ExpectedErrCode: "22023"},
			{Query: `SELECT has_function_privilege('version()', 'USAGE')`, ExpectedErr: "unrecognized privilege type", ExpectedErrCode: "22023"},
			{Query: `SELECT has_function_privilege('version()', 'execute,invalid')`, ExpectedErr: "unrecognized privilege type", ExpectedErrCode: "22023"},
			{Query: `SELECT has_function_privilege('version()', 'execute,')`, ExpectedErr: "unrecognized privilege type", ExpectedErrCode: "22023"},
			{Query: `SELECT has_function_privilege('version()', 'EXECUTE WITH  GRANT OPTION')`, ExpectedErr: "unrecognized privilege type", ExpectedErrCode: "22023"},
			{Query: `SELECT has_function_privilege('function_outsider', 'sum(integer)', 'execute'), has_function_privilege('function_outsider', 'sum(integer)'::regprocedure::oid, 'execute')`, Expected: []sql.Row{{"t", "t"}}},
			{Query: `SELECT has_function_privilege('function_outsider', 'row_number()', 'execute'), has_function_privilege('function_outsider', 'row_number()'::regprocedure::oid, 'execute with grant option')`, Expected: []sql.Row{{"t", "f"}}},
			{Query: `SELECT has_function_privilege('function_outsider', '0', 'execute')`, ExpectedErr: "does not exist", ExpectedErrCode: "42883"},
			{Query: `SELECT has_function_privilege('0', 'invalid')`, ExpectedErr: "does not exist", ExpectedErrCode: "42883"},
			{Query: `SELECT has_function_privilege(0::oid, 'invalid')`, ExpectedErr: "unrecognized privilege type", ExpectedErrCode: "22023"},
		},
	}})
}

// Routine ownership is not yet stored by the function/procedure collections.
// ACL grants cannot represent the owner's irrevocable grant option.
func TestHasFunctionPrivilegeOwner(t *testing.T) {
	t.Skip("requires persistent routine ownership and owner-aware ACL checks")
	RunScripts(t, []ScriptTest{{
		Name: "non-superuser routine owner privileges",
		SetUpScript: []string{
			`CREATE ROLE function_owner`,
			`CREATE SCHEMA function_owner AUTHORIZATION function_owner`,
			`SET ROLE function_owner`,
			`CREATE FUNCTION function_owner.f() RETURNS integer LANGUAGE SQL AS 'SELECT 1'`,
			`REVOKE EXECUTE ON FUNCTION function_owner.f() FROM PUBLIC`,
		},
		Assertions: []ScriptTestAssertion{
			{Query: `SELECT has_function_privilege('function_owner.f()', 'execute'), has_function_privilege('function_owner.f()', 'execute with grant option')`, Expected: []sql.Row{{"t", "t"}}},
			{Query: `REVOKE EXECUTE ON FUNCTION function_owner.f() FROM function_owner`},
			{Query: `SELECT has_function_privilege('function_owner.f()', 'execute'), has_function_privilege('function_owner.f()', 'execute with grant option')`, Expected: []sql.Row{{"f", "t"}}},
		},
	}})
}

func TestHasTablePrivilege(t *testing.T) {
	RunScripts(t, []ScriptTest{{
		Name: "has_table_privilege",
		SetUpScript: []string{
			`CREATE TABLE priv_tbl (pk INT PRIMARY KEY, v INT)`,
			`CREATE TABLE other_tbl (pk INT PRIMARY KEY)`,
			`CREATE VIEW priv_view AS SELECT pk FROM priv_tbl`,
			`CREATE SEQUENCE priv_seq`,
			`CREATE SCHEMA priv_schema`,
			`CREATE TABLE priv_schema.schema_tbl (pk INT PRIMARY KEY)`,
			`CREATE ROLE tbl_reader`,
			`CREATE ROLE tbl_member`,
			`CREATE ROLE tbl_noinherit NOINHERIT`,
			`CREATE ROLE tbl_outsider`,
			`GRANT tbl_reader TO tbl_member, tbl_noinherit`,
			`CREATE USER tbl_user PASSWORD 'pw'`,
			`GRANT SELECT ON priv_tbl TO tbl_reader`,
			`GRANT INSERT ON priv_tbl TO tbl_reader WITH GRANT OPTION`,
			`GRANT SELECT ON priv_view TO tbl_reader`,
			`GRANT DELETE ON other_tbl TO PUBLIC`,
			`GRANT USAGE ON SCHEMA priv_schema TO tbl_reader`,
			`GRANT SELECT ON ALL TABLES IN SCHEMA priv_schema TO tbl_reader`,
			`GRANT UPDATE ON SEQUENCE priv_seq TO tbl_reader`,
			`GRANT SELECT ON priv_tbl TO tbl_user`,
		},
		Assertions: []ScriptTestAssertion{
			{Query: `SELECT has_table_privilege('priv_tbl', 'SELECT'), has_table_privilege('priv_tbl', 'DELETE WITH GRANT OPTION')`, Expected: []sql.Row{{"t", "t"}}},
			{Query: `SELECT has_table_privilege('tbl_reader', 'priv_tbl', 'SELECT'), has_table_privilege('tbl_reader', 'priv_tbl', 'DELETE'), has_table_privilege('tbl_outsider', 'priv_tbl', 'select')`, Expected: []sql.Row{{"t", "f", "f"}}},
			{Query: `SELECT has_table_privilege('tbl_member', 'priv_tbl', 'SELECT'), has_table_privilege('tbl_noinherit', 'priv_tbl', 'SELECT')`, Expected: []sql.Row{{"t", "f"}}},
			{Query: `SELECT has_table_privilege('tbl_reader', 'priv_tbl', 'INSERT WITH GRANT OPTION'), has_table_privilege('tbl_reader', 'priv_tbl', 'select with grant option'), has_table_privilege('tbl_member', 'priv_tbl', 'INSERT WITH GRANT OPTION')`, Expected: []sql.Row{{"t", "f", "t"}}},
			{Query: `SELECT has_table_privilege('tbl_outsider', 'priv_tbl', ' UPDATE , select '), has_table_privilege('tbl_reader', 'priv_tbl', 'UPDATE, select')`, Expected: []sql.Row{{"f", "t"}}},
			{Query: `SELECT has_table_privilege('tbl_outsider', 'other_tbl', 'DELETE'), has_table_privilege('public', 'other_tbl', 'DELETE'), has_table_privilege('public', 'priv_tbl', 'SELECT'), has_table_privilege(0::oid, 'other_tbl', 'DELETE')`, Expected: []sql.Row{{"t", "t", "f", "t"}}},
			{Query: `SELECT has_table_privilege('tbl_reader', 'priv_view', 'SELECT'), has_table_privilege('tbl_outsider', 'priv_view', 'SELECT')`, Expected: []sql.Row{{"t", "f"}}},
			{Query: `SELECT has_table_privilege('tbl_reader', 'priv_schema.schema_tbl', 'SELECT'), has_table_privilege('tbl_reader', 'priv_schema.schema_tbl', 'INSERT')`, Expected: []sql.Row{{"t", "f"}}},
			{Query: `SELECT has_table_privilege('tbl_reader', 'priv_seq', 'UPDATE'), has_table_privilege('tbl_reader', 'priv_seq', 'SELECT'), has_table_privilege('tbl_reader', 'priv_seq', 'INSERT'), has_table_privilege('priv_seq', 'INSERT')`, Expected: []sql.Row{{"t", "f", "f", "t"}}},
			{Query: `SELECT has_table_privilege('tbl_outsider', 'pg_catalog.pg_class', 'SELECT'), has_table_privilege('tbl_outsider', 'pg_class', 'INSERT')`, Expected: []sql.Row{{"t", "f"}}},
			{Query: `SELECT has_table_privilege('tbl_reader', 'priv_tbl_pkey', 'SELECT'), has_table_privilege('priv_tbl_pkey', 'SELECT')`, Expected: []sql.Row{{"f", "t"}}},
			{Query: `SELECT has_table_privilege('tbl_reader'::name, 'priv_tbl'::regclass::oid, 'SELECT'), has_table_privilege(oid, 'priv_tbl', 'SELECT') FROM pg_roles WHERE rolname = 'tbl_reader'`, Expected: []sql.Row{{"t", "t"}}},
			{Query: `SELECT has_table_privilege(r.oid, c.oid, 'SELECT'), has_table_privilege(r.oid, c.oid, 'UPDATE') FROM pg_roles r CROSS JOIN pg_class c WHERE r.rolname = 'tbl_reader' AND c.relname = 'priv_tbl'`, Expected: []sql.Row{{"t", "f"}}},
			{Query: `SELECT has_table_privilege('priv_tbl'::regclass::oid, 'SELECT')`, Expected: []sql.Row{{"t"}}},
			{Query: `SELECT has_table_privilege(99999::oid, 'SELECT'), has_table_privilege('tbl_reader', 99999::oid, 'SELECT'), has_table_privilege(99999::oid, 'priv_tbl', 'SELECT'), has_table_privilege(99999::oid, 'other_tbl', 'DELETE')`, Expected: []sql.Row{{nil, nil, "f", "t"}}},
			{Query: `SELECT has_table_privilege(NULL::text, 'SELECT'), has_table_privilege('priv_tbl', NULL), has_table_privilege(NULL::name, 'priv_tbl', 'SELECT')`, Expected: []sql.Row{{nil, nil, nil}}},
			{Query: `SELECT has_table_privilege('missing_tbl', 'SELECT')`, ExpectedErr: "does not exist", ExpectedErrCode: "42P01"},
			{Query: `SELECT has_table_privilege('99999', 'SELECT')`, ExpectedErr: "does not exist", ExpectedErrCode: "42P01"},
			{Query: `SELECT has_table_privilege('missing_role', 'priv_tbl', 'SELECT')`, ExpectedErr: "does not exist", ExpectedErrCode: "42704"},
			{Query: `SELECT has_table_privilege('priv_tbl', 'USAGE')`, ExpectedErr: "unrecognized privilege type", ExpectedErrCode: "22023"},
			{Query: `SELECT has_table_privilege('priv_tbl', 'SELECT,')`, ExpectedErr: "unrecognized privilege type", ExpectedErrCode: "22023"},
			{Query: `SELECT has_table_privilege('priv_tbl', 'SELECT WITH  GRANT OPTION')`, ExpectedErr: "unrecognized privilege type", ExpectedErrCode: "22023"},
			{Query: `SELECT has_table_privilege('priv_tbl', 'SELECT'), has_table_privilege('priv_tbl', 'INSERT')`, Username: `tbl_user`, Password: `pw`, Expected: []sql.Row{{"t", "f"}}},
			{Query: `SELECT has_table_privilege(current_user, 'priv_tbl', 'SELECT'), has_table_privilege(current_user, 'other_tbl', 'SELECT')`, Username: `tbl_user`, Password: `pw`, Expected: []sql.Row{{"t", "f"}}},
			{Query: `CREATE TABLE dropped_tbl (pk INT PRIMARY KEY)`},
			{Query: `CREATE TABLE saved_oid AS SELECT 'dropped_tbl'::regclass::oid AS oid`},
			{Query: `DROP TABLE dropped_tbl`},
			{Query: `SELECT has_table_privilege(oid, 'SELECT') FROM saved_oid`, Expected: []sql.Row{{nil}}},
			{Query: `REVOKE SELECT ON priv_tbl FROM tbl_reader`},
			{Query: `SELECT has_table_privilege('tbl_member', 'priv_tbl', 'SELECT'), has_table_privilege('tbl_member', 'priv_tbl', 'INSERT')`, Expected: []sql.Row{{"f", "t"}}},
			{Query: `SET ROLE tbl_member`},
			{Query: `SELECT has_table_privilege('priv_tbl', 'INSERT'), has_table_privilege('priv_tbl', 'SELECT')`, Expected: []sql.Row{{"t", "f"}}},
			{Query: `RESET ROLE`},
		},
	}, {
		// GRANT ... ON <sequence> without the SEQUENCE keyword is recorded as a table privilege, which the sequence
		// privilege checks do not consult. PostgreSQL keeps a single ACL per relation, so both syntaxes grant the same
		// privilege on a sequence.
		Name: "has_table_privilege on a sequence granted with table syntax",
		SetUpScript: []string{
			`CREATE SEQUENCE acl_seq`,
			`CREATE ROLE seq_reader`,
			`GRANT SELECT ON acl_seq TO seq_reader`,
		},
		Assertions: []ScriptTestAssertion{
			{
				Query:    `SELECT has_table_privilege('seq_reader', 'acl_seq', 'SELECT'), has_any_column_privilege('seq_reader', 'acl_seq', 'SELECT'), has_table_privilege('seq_reader', 'acl_seq', 'UPDATE')`,
				Expected: []sql.Row{{"t", "t", "f"}},
				Skip:     true, // GRANT ON TABLE does not record sequence privileges
			},
			{Query: `GRANT SELECT ON SEQUENCE acl_seq TO seq_reader`},
			{Query: `SELECT has_table_privilege('seq_reader', 'acl_seq', 'SELECT'), has_any_column_privilege('seq_reader', 'acl_seq', 'SELECT'), has_table_privilege('seq_reader', 'acl_seq', 'UPDATE')`, Expected: []sql.Row{{"t", "t", "f"}}},
		},
	}, {
		// Temporary tables cannot yet be resolved as relations by name (regclass), and do not appear in pg_class.
		Name: "has_table_privilege on a temporary table",
		SetUpScript: []string{
			`CREATE ROLE temp_reader`,
			`CREATE TEMP TABLE tmp_tbl (pk INT PRIMARY KEY)`,
		},
		Assertions: []ScriptTestAssertion{
			{
				Query:    `SELECT has_table_privilege('tmp_tbl', 'SELECT'), has_table_privilege('temp_reader', 'tmp_tbl', 'SELECT')`,
				Expected: []sql.Row{{"t", "f"}},
				Skip:     true, // temporary tables cannot be resolved by regclass
			},
			{Query: `GRANT SELECT ON tmp_tbl TO temp_reader`},
			{
				Query:    `SELECT has_table_privilege('temp_reader', 'tmp_tbl', 'SELECT'), has_any_column_privilege('temp_reader', 'tmp_tbl', 'INSERT')`,
				Expected: []sql.Row{{"t", "f"}},
				Skip:     true, // temporary tables cannot be resolved by regclass
			},
		},
	}})
}

func TestHasAnyColumnPrivilege(t *testing.T) {
	RunScripts(t, []ScriptTest{{
		Name: "has_any_column_privilege",
		SetUpScript: []string{
			`CREATE TABLE priv_tbl (pk INT PRIMARY KEY, v INT)`,
			`CREATE TABLE other_tbl (pk INT PRIMARY KEY)`,
			`CREATE VIEW priv_view AS SELECT pk FROM priv_tbl`,
			`CREATE ROLE col_reader`,
			`CREATE ROLE col_member`,
			`CREATE ROLE col_noinherit NOINHERIT`,
			`CREATE ROLE col_outsider`,
			`GRANT col_reader TO col_member, col_noinherit`,
			`CREATE USER col_user PASSWORD 'pw'`,
			`GRANT SELECT ON priv_tbl TO col_reader`,
			`GRANT INSERT ON priv_tbl TO col_reader WITH GRANT OPTION`,
			`GRANT SELECT ON priv_view TO col_reader`,
			`GRANT UPDATE ON other_tbl TO PUBLIC`,
			`GRANT SELECT ON priv_tbl TO col_user`,
		},
		Assertions: []ScriptTestAssertion{
			{Query: `SELECT has_any_column_privilege('priv_tbl', 'SELECT'), has_any_column_privilege('priv_tbl', 'REFERENCES WITH GRANT OPTION')`, Expected: []sql.Row{{"t", "t"}}},
			{Query: `SELECT has_any_column_privilege('col_reader', 'priv_tbl', 'SELECT'), has_any_column_privilege('col_reader', 'priv_tbl', 'UPDATE'), has_any_column_privilege('col_outsider', 'priv_tbl', 'SELECT')`, Expected: []sql.Row{{"t", "f", "f"}}},
			{Query: `SELECT has_any_column_privilege('col_member', 'priv_tbl', 'insert with grant option'), has_any_column_privilege('col_reader', 'priv_tbl', 'select with grant option'), has_any_column_privilege('col_noinherit', 'priv_tbl', 'SELECT')`, Expected: []sql.Row{{"t", "f", "f"}}},
			{Query: `SELECT has_any_column_privilege('public', 'priv_tbl', 'SELECT'), has_any_column_privilege('col_outsider', 'other_tbl', 'UPDATE'), has_any_column_privilege('col_outsider', 'other_tbl', 'SELECT')`, Expected: []sql.Row{{"f", "t", "f"}}},
			{Query: `SELECT has_any_column_privilege('col_reader', 'priv_view', 'SELECT'), has_any_column_privilege('col_outsider', 'priv_view', 'SELECT'), has_any_column_privilege('col_reader', 'priv_tbl', 'update, insert')`, Expected: []sql.Row{{"t", "f", "t"}}},
			{Query: `SELECT has_any_column_privilege('col_reader'::name, 'priv_tbl'::regclass::oid, 'SELECT'), has_any_column_privilege(oid, 'priv_tbl', 'UPDATE') FROM pg_roles WHERE rolname = 'col_reader'`, Expected: []sql.Row{{"t", "f"}}},
			{Query: `SELECT has_any_column_privilege(r.oid, c.oid, 'SELECT') FROM pg_roles r CROSS JOIN pg_class c WHERE r.rolname = 'col_reader' AND c.relname = 'priv_tbl'`, Expected: []sql.Row{{"t"}}},
			{Query: `SELECT has_any_column_privilege('priv_tbl'::regclass::oid, 'SELECT')`, Expected: []sql.Row{{"t"}}},
			{Query: `SELECT has_any_column_privilege(99999::oid, 'SELECT'), has_any_column_privilege(NULL::text, 'SELECT'), has_any_column_privilege(NULL::name, 'priv_tbl', 'SELECT')`, Expected: []sql.Row{{nil, nil, nil}}},
			{Query: `SELECT has_any_column_privilege('missing_tbl', 'SELECT')`, ExpectedErr: "does not exist", ExpectedErrCode: "42P01"},
			{Query: `SELECT has_any_column_privilege('missing_role', 'priv_tbl', 'SELECT')`, ExpectedErr: "does not exist", ExpectedErrCode: "42704"},
			{Query: `SELECT has_any_column_privilege('priv_tbl', 'DELETE')`, ExpectedErr: "unrecognized privilege type", ExpectedErrCode: "22023"},
			{Query: `SELECT has_any_column_privilege('priv_tbl', 'TRUNCATE')`, ExpectedErr: "unrecognized privilege type", ExpectedErrCode: "22023"},
			{Query: `SELECT has_any_column_privilege('priv_tbl', 'SELECT'), has_any_column_privilege('priv_tbl', 'UPDATE')`, Username: `col_user`, Password: `pw`, Expected: []sql.Row{{"t", "f"}}},
			{
				// The privilege query that Metabase issues during its schema sync
				Query: `SELECT t.tablename,
       pg_catalog.has_any_column_privilege(current_user, '"' || t.schemaname || '"."' || t.tablename || '"', 'update') AS update,
       pg_catalog.has_any_column_privilege(current_user, '"' || t.schemaname || '"."' || t.tablename || '"', 'select') AS select,
       pg_catalog.has_any_column_privilege(current_user, '"' || t.schemaname || '"."' || t.tablename || '"', 'insert') AS insert,
       pg_catalog.has_table_privilege(current_user, '"' || t.schemaname || '"."' || t.tablename || '"', 'delete') AS delete
FROM pg_catalog.pg_tables t WHERE t.schemaname = 'public' ORDER BY t.tablename`,
				Username: `col_user`,
				Password: `pw`,
				Expected: []sql.Row{
					{"other_tbl", "t", "f", "f", "f"},
					{"priv_tbl", "f", "t", "f", "f"},
				},
			},
			{Query: `REVOKE SELECT ON priv_tbl FROM col_reader`},
			{Query: `SELECT has_any_column_privilege('col_member', 'priv_tbl', 'SELECT'), has_any_column_privilege('col_member', 'priv_tbl', 'INSERT')`, Expected: []sql.Row{{"f", "t"}}},
			{Query: `SET ROLE col_member`},
			{Query: `SELECT has_any_column_privilege('priv_tbl', 'INSERT'), has_any_column_privilege('priv_tbl', 'SELECT')`, Expected: []sql.Row{{"t", "f"}}},
			{Query: `RESET ROLE`},
		},
	}})
}

// branchControlRootObjectSetUp creates one of each kind of object that Doltgres stores on its own root, rather than in
// a Dolt table, along with users whose only branch-control entries are 'read' (ro), 'write' (rw), and 'write' on main
// only (mixed). Every user is a superuser, so that branch control is the only check being exercised.
var branchControlRootObjectSetUp = []string{
	`DELETE FROM dolt_branch_control WHERE "user" = '%';`,
	"INSERT INTO dolt_branch_control VALUES ('%', '%', 'postgres', '%', 'admin');",
	"INSERT INTO dolt_branch_control VALUES ('%', '%', 'ro', '%', 'read');",
	"INSERT INTO dolt_branch_control VALUES ('%', '%', 'rw', '%', 'write');",
	"INSERT INTO dolt_branch_control VALUES ('%', 'main', 'mixed', '%', 'write');",
	"CREATE USER ro SUPERUSER PASSWORD 'ro';",
	"CREATE USER rw SUPERUSER PASSWORD 'rw';",
	"CREATE USER mixed SUPERUSER PASSWORD 'mixed';",
	"CREATE TABLE t (id INT4 PRIMARY KEY, v INT4);",
	"INSERT INTO t VALUES (1, 10), (2, 20);",
	"CREATE TABLE ser (id SERIAL PRIMARY KEY, v INT4);",
	"CREATE SEQUENCE seq1;",
	"SELECT nextval('seq1');",
	"CREATE SEQUENCE seq_owned;",
	"CREATE TYPE mood AS ENUM ('happy', 'sad');",
	"CREATE DOMAIN posint AS INT4 CHECK (VALUE > 0);",
	"CREATE FUNCTION f1() RETURNS INT4 AS $$ SELECT 1 $$ LANGUAGE sql;",
	"CREATE PROCEDURE p1() AS $$ BEGIN PERFORM 1; END; $$ LANGUAGE plpgsql;",
	"CREATE FUNCTION trigfn() RETURNS TRIGGER AS $$ BEGIN RETURN NEW; END; $$ LANGUAGE plpgsql;",
	"CREATE TRIGGER trg1 BEFORE INSERT ON t FOR EACH ROW EXECUTE FUNCTION trigfn();",
	`CREATE EXTENSION "uuid-ossp";`,
	"CREATE FUNCTION op_dist(a INT4, b INT4) RETURNS INT4 AS $$ SELECT abs(a - b) $$ LANGUAGE sql;",
	"CREATE OPERATOR <-> (LEFTARG = INT4, RIGHTARG = INT4, FUNCTION = op_dist);",
	"CREATE FUNCTION agg_step(state INT4, val INT4) RETURNS INT4 AS $$ SELECT state + val $$ LANGUAGE sql;",
	"CREATE AGGREGATE agg_sum (INT4) (SFUNC = agg_step, STYPE = INT4, INITCOND = '0');",
	"CREATE TABLE cast_src (v TEXT);",
	"CREATE TABLE cast_dst (v TEXT, tag TEXT);",
	"CREATE TABLE cast_dst2 (v TEXT, tag TEXT);",
	"CREATE FUNCTION cast_fn(src cast_src) RETURNS cast_dst AS $$ SELECT ROW((src).v, 'x')::cast_dst $$ LANGUAGE sql;",
	"CREATE FUNCTION cast_fn2(src cast_src) RETURNS cast_dst2 AS $$ SELECT ROW((src).v, 'y')::cast_dst2 $$ LANGUAGE sql;",
	"CREATE CAST (cast_src AS cast_dst) WITH FUNCTION cast_fn(cast_src);",
	"SELECT dolt_commit('-Am', 'init');",
	"SELECT dolt_branch('probe');",
}

// branchControlRootObjectWrites are statements that each change an object stored on the Doltgres root. Each one is
// valid against the objects created by branchControlRootObjectSetUp, and does not depend on any other statement in the
// list having run, except that they are ordered so that a user with write permission can run them in sequence.
var branchControlRootObjectWrites = []string{
	"SELECT nextval('seq1');",
	"SELECT setval('seq1', 10);",
	"SELECT setval('seq1', 10, false);",
	"CREATE SEQUENCE seq2;",
	"CREATE SEQUENCE IF NOT EXISTS seq1;",
	"ALTER SEQUENCE seq_owned OWNED BY t.id;",
	"INSERT INTO ser (v) VALUES (1);",
	"CREATE TYPE mood2 AS ENUM ('x');",
	"CREATE TYPE comp AS (a INT4, b TEXT);",
	"ALTER TYPE mood ADD VALUE 'meh';",
	"CREATE DOMAIN posint2 AS INT4;",
	"CREATE FUNCTION f2() RETURNS INT4 AS $$ SELECT 2 $$ LANGUAGE sql;",
	"CREATE OR REPLACE FUNCTION f1() RETURNS INT4 AS $$ SELECT 42 $$ LANGUAGE sql;",
	"CREATE PROCEDURE p2() AS $$ BEGIN PERFORM 2; END; $$ LANGUAGE plpgsql;",
	"CREATE OR REPLACE PROCEDURE p1() AS $$ BEGIN PERFORM 42; END; $$ LANGUAGE plpgsql;",
	"CREATE TRIGGER trg2 BEFORE UPDATE ON t FOR EACH ROW EXECUTE FUNCTION trigfn();",
	"CREATE EXTENSION vector;",
	`ALTER EXTENSION "uuid-ossp" UPDATE;`,
	"CREATE OPERATOR <#> (LEFTARG = INT4, RIGHTARG = INT4, FUNCTION = op_dist);",
	"CREATE AGGREGATE agg_sum2 (INT4) (SFUNC = agg_step, STYPE = INT4, INITCOND = '0');",
	"CREATE CAST (cast_src AS cast_dst2) WITH FUNCTION cast_fn2(cast_src);",
	"DROP CAST (cast_src AS cast_dst);",
	"DROP AGGREGATE agg_sum(INT4);",
	"DROP OPERATOR <-> (INT4, INT4);",
	`DROP EXTENSION "uuid-ossp";`,
	"DROP TRIGGER trg1 ON t;",
	"DROP PROCEDURE p1();",
	"DROP FUNCTION f1();",
	"DROP DOMAIN posint;",
	"DROP TYPE mood;",
	"DROP SEQUENCE seq1;",
	"DROP SEQUENCE IF EXISTS no_such_seq;",
}

// branchControlRootObjectReads are statements that only read objects stored on the Doltgres root, which must keep
// working for a user with only read permission.
var branchControlRootObjectReads = []ScriptTestAssertion{
	{Query: "SELECT f1();", Expected: []sql.Row{{1}}},
	{Query: "CALL p1();", Expected: []sql.Row{}},
	{Query: "DO $$ BEGIN PERFORM f1(); END $$;", Expected: []sql.Row{}},
	{Query: "SELECT 'happy'::mood;", Expected: []sql.Row{{"happy"}}},
	{Query: "SELECT 5::posint;", Expected: []sql.Row{{5}}},
	{Query: "SELECT 3 <-> 10;", Expected: []sql.Row{{7}}},
	{Query: "SELECT agg_sum(v) FROM t;", Expected: []sql.Row{{30}}},
	{Query: "SELECT length(uuid_generate_v4()::text);", Expected: []sql.Row{{36}}},
	{Query: "SELECT (ROW('a')::cast_src)::cast_dst;", Expected: []sql.Row{{"(a,x)"}}},
	{Query: "SELECT last_value FROM pg_sequences WHERE sequencename = 'seq1';", Expected: []sql.Row{{1}}},
	{Query: "SELECT typname FROM pg_type WHERE typname IN ('mood', 'posint') ORDER BY typname;", Expected: []sql.Row{{"mood"}, {"posint"}}},
	{Query: "SELECT proname FROM pg_proc WHERE proname IN ('f1', 'p1', 'agg_sum') ORDER BY proname;", Expected: []sql.Row{{"agg_sum"}, {"f1"}, {"p1"}}},
	{Query: "SELECT tgname FROM pg_trigger WHERE tgname LIKE 'trg%';", Expected: []sql.Row{{"trg1"}}},
	{Query: "SELECT extname FROM pg_extension ORDER BY extname;", Expected: []sql.Row{{"uuid-ossp"}}},
	{Query: "SELECT * FROM t ORDER BY id;", Expected: []sql.Row{{1, 10}, {2, 20}}},
	{Query: "SELECT count(*) FROM dolt_status;", Expected: []sql.Row{{0}}},
}

// TestBranchControlRootObjects verifies that branch control guards the objects that Doltgres stores on its own root
// (sequences, types, domains, functions, procedures, triggers, extensions, operators, aggregates, and casts), which are
// written without going through a Dolt table editor.
func TestBranchControlRootObjects(t *testing.T) {
	// as returns the assertion run by the given user, whose password matches their name
	as := func(user string, assertion ScriptTestAssertion) ScriptTestAssertion {
		assertion.Username = user
		assertion.Password = user
		return assertion
	}
	refusedOn := func(user string, branch string, queries ...string) []ScriptTestAssertion {
		var assertions []ScriptTestAssertion
		for _, query := range queries {
			assertions = append(assertions, as(user, ScriptTestAssertion{
				Query:       query,
				ExpectedErr: fmt.Sprintf("does not have the correct permissions on branch `%s`", branch),
			}))
		}
		return assertions
	}
	readsAs := func(user string) []ScriptTestAssertion {
		var assertions []ScriptTestAssertion
		for _, read := range branchControlRootObjectReads {
			assertions = append(assertions, as(user, read))
		}
		return assertions
	}

	refused := refusedOn("ro", "main", branchControlRootObjectWrites...)
	refused = append(refused,
		// A refused statement within a transaction leaves nothing behind for the commit
		as("ro", ScriptTestAssertion{Query: "BEGIN;", Expected: []sql.Row{}}),
		as("ro", ScriptTestAssertion{Query: "SELECT f1();", Expected: []sql.Row{{1}}}),
		as("ro", ScriptTestAssertion{Query: "CREATE SEQUENCE seq3;", ExpectedErr: "does not have the correct permissions on branch `main`"}),
		as("ro", ScriptTestAssertion{Query: "COMMIT;", Expected: []sql.Row{}}),
		// Temporary tables are local to the session, so they may still be created and written. A SERIAL column would
		// create a permanent sequence on the branch, since Doltgres does not yet support temporary sequences.
		as("ro", ScriptTestAssertion{Query: "CREATE TEMPORARY TABLE tmp (id INT4 PRIMARY KEY);", Expected: []sql.Row{}}),
		as("ro", ScriptTestAssertion{Query: "INSERT INTO tmp VALUES (1);", Expected: []sql.Row{}}),
		as("ro", ScriptTestAssertion{Query: "SELECT * FROM tmp;", Expected: []sql.Row{{1}}}),
		as("ro", ScriptTestAssertion{Query: "CREATE TEMPORARY TABLE tmp_serial (id SERIAL PRIMARY KEY);", ExpectedErr: "does not have the correct permissions on branch `main`"}),
	)
	refused = append(refused, readsAs("ro")...)
	// Nothing that was refused may have reached the working set that other sessions see
	refused = append(refused, branchControlRootObjectReads...)

	// Root objects named with another branch's revision database must not change either branch. Doltgres currently
	// applies most of these to the current branch, so the branch named in the error is not asserted.
	refusedOnProbe := []ScriptTestAssertion{}
	for _, query := range []string{
		`CREATE FUNCTION "postgres/probe".public.f3() RETURNS INT4 AS $$ SELECT 3 $$ LANGUAGE sql;`,
		`DROP FUNCTION "postgres/probe".public.f1();`,
		`CREATE TYPE "postgres/probe".public.mood3 AS ENUM ('x');`,
		`CREATE DOMAIN "postgres/probe".public.posint3 AS INT4;`,
		`CREATE TRIGGER trg3 BEFORE UPDATE ON "postgres/probe".public.t FOR EACH ROW EXECUTE FUNCTION trigfn();`,
		`DROP TRIGGER trg1 ON "postgres/probe".public.t;`,
		`CREATE TABLE "postgres/probe".public.ser3 (id SERIAL PRIMARY KEY);`,
		`INSERT INTO "postgres/probe".public.ser (v) VALUES (1);`,
		`SELECT nextval('"postgres/probe".public.seq1');`,
	} {
		refusedOnProbe = append(refusedOnProbe, as("ro", ScriptTestAssertion{
			Query:       query,
			ExpectedErr: "does not have the correct permissions on branch",
		}))
	}
	refusedOnProbe = append(refusedOnProbe, readsAs("ro")...)
	for _, user := range []string{"ro", "mixed"} {
		refusedOnProbe = append(refusedOnProbe, as(user, ScriptTestAssertion{
			Query:            "SELECT dolt_checkout('probe');",
			SkipResultsCheck: true,
		}))
		refusedOnProbe = append(refusedOnProbe, refusedOn(user, "probe", branchControlRootObjectWrites...)...)
		refusedOnProbe = append(refusedOnProbe, readsAs(user)...)
	}
	refusedOnProbe = append(refusedOnProbe, branchControlRootObjectReads...)

	allowed := func(user string) []ScriptTestAssertion {
		var assertions []ScriptTestAssertion
		for _, query := range branchControlRootObjectWrites {
			assertions = append(assertions, as(user, ScriptTestAssertion{
				Query:            query,
				SkipResultsCheck: true,
			}))
		}
		return append(assertions,
			ScriptTestAssertion{
				Query:    "SELECT last_value FROM pg_sequences WHERE sequencename IN ('seq2', 'ser_id_seq') ORDER BY sequencename;",
				Expected: []sql.Row{{nil}, {1}},
			},
			ScriptTestAssertion{
				Query:    "SELECT typname FROM pg_type WHERE typname IN ('mood', 'mood2', 'comp', 'posint', 'posint2') ORDER BY typname;",
				Expected: []sql.Row{{"comp"}, {"mood2"}, {"posint2"}},
			},
			ScriptTestAssertion{
				Query:    "SELECT f2();",
				Expected: []sql.Row{{2}},
			},
			ScriptTestAssertion{
				Query:    "SELECT tgname FROM pg_trigger WHERE tgname LIKE 'trg%';",
				Expected: []sql.Row{{"trg2"}},
			},
			ScriptTestAssertion{
				Query:    "SELECT extname FROM pg_extension ORDER BY extname;",
				Expected: []sql.Row{{"vector"}},
			},
			ScriptTestAssertion{
				Query:    "SELECT count(*) > 0 FROM dolt_status;",
				Expected: []sql.Row{{"t"}},
			},
			as(user, ScriptTestAssertion{
				Query:            "SELECT dolt_commit('-Am', 'root objects');",
				SkipResultsCheck: true,
			}),
			ScriptTestAssertion{
				Query:    "SELECT count(*) FROM dolt_status;",
				Expected: []sql.Row{{0}},
			},
		)
	}

	RunScripts(t, []ScriptTest{
		{
			Name:        "Branch Control: Read permission does not allow writing root objects",
			SetUpScript: branchControlRootObjectSetUp,
			Assertions:  refused,
		},
		{
			Name:        "Branch Control: Read permission does not allow writing root objects on another branch",
			SetUpScript: branchControlRootObjectSetUp,
			Assertions:  refusedOnProbe,
		},
		{
			Name:        "Branch Control: Write permission allows writing root objects",
			SetUpScript: branchControlRootObjectSetUp,
			Assertions:  allowed("rw"),
		},
		{
			Name:        "Branch Control: Write permission on one branch allows writing root objects on that branch",
			SetUpScript: branchControlRootObjectSetUp,
			Assertions:  allowed("mixed"),
		},
		{
			// Merging root objects replaces the working root without writing through the session's cached collections,
			// so a user with only merge permission may still merge them in, but not write them afterward.
			Name: "Branch Control: Merge permission allows merging root objects",
			SetUpScript: append(append([]string{}, branchControlRootObjectSetUp...),
				"INSERT INTO dolt_branch_control VALUES ('%', 'main', 'merger', '%', 'merge');",
				"CREATE USER merger SUPERUSER PASSWORD 'merger';",
				"SELECT dolt_checkout('-b', 'feature');",
				"CREATE SEQUENCE feature_seq;",
				"CREATE FUNCTION feature_fn() RETURNS INT4 AS $$ SELECT 7 $$ LANGUAGE sql;",
				"CREATE TYPE feature_type AS ENUM ('f');",
				"SELECT dolt_commit('-Am', 'feature');",
				"SELECT dolt_checkout('main');",
				"CREATE FUNCTION main_fn() RETURNS INT4 AS $$ SELECT 8 $$ LANGUAGE sql;",
				"SELECT dolt_commit('-Am', 'main');",
			),
			Assertions: []ScriptTestAssertion{
				as("merger", ScriptTestAssertion{Query: "SELECT f1(), main_fn();", Expected: []sql.Row{{1, 8}}}),
				as("merger", ScriptTestAssertion{Query: "SELECT dolt_merge('feature');", SkipResultsCheck: true}),
				as("merger", ScriptTestAssertion{Query: "SELECT feature_fn(), 'f'::feature_type;", Expected: []sql.Row{{7, "f"}}}),
				as("merger", ScriptTestAssertion{Query: "SELECT nextval('feature_seq');", ExpectedErr: "does not have the correct permissions on branch `main`"}),
				as("merger", ScriptTestAssertion{Query: "CREATE FUNCTION f3() RETURNS INT4 AS $$ SELECT 3 $$ LANGUAGE sql;", ExpectedErr: "does not have the correct permissions on branch `main`"}),
				as("merger", ScriptTestAssertion{Query: "SELECT count(*) FROM dolt_status;", Expected: []sql.Row{{0}}}),
				{Query: "SELECT feature_fn(), main_fn();", Expected: []sql.Row{{7, 8}}},
				{Query: "SELECT nextval('feature_seq');", Expected: []sql.Row{{1}}},
			},
		},
	})
}
