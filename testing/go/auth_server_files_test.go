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
	"fmt"
	"path/filepath"
	"testing"

	"github.com/dolthub/go-mysql-server/sql"
	"github.com/stretchr/testify/require"
)

// TestAuthServerFiles checks that only superusers may read files on the server host, as Postgres limits this to
// superusers and members of pg_read_server_files, which Doltgres does not implement.
func TestAuthServerFiles(t *testing.T) {
	absTestDataDir, err := filepath.Abs("testdata")
	require.NoError(t, err)
	csvFile := filepath.Join(absTestDataDir, "csv-load-basic-cases.sql")
	tinyFile := filepath.Join(absTestDataDir, "tinyFile")

	RunScripts(t, []ScriptTest{
		{
			Name: "LOAD_FILE requires superuser",
			SetUpScript: []string{
				`CREATE USER lowpriv PASSWORD 'pw';`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       fmt.Sprintf(`SELECT load_file('%s') IS NULL;`, tinyFile),
					Username:    `lowpriv`,
					Password:    `pw`,
					ExpectedErr: `permission denied`,
					// TODO: unskip with the go-mysql-server bump that checks the FILE privilege for LOAD_FILE.
					Skip: true,
				},
				{
					Query:    fmt.Sprintf(`SELECT load_file('%s') IS NULL;`, tinyFile),
					Expected: []sql.Row{{"f"}},
				},
			},
		},
		{
			Name: "COPY FROM a server file requires superuser",
			SetUpScript: []string{
				`CREATE TABLE tbl1 (pk int primary key, c1 varchar(100), c2 varchar(250));`,
				`CREATE USER lowpriv PASSWORD 'pw';`,
				`GRANT USAGE ON SCHEMA public TO lowpriv;`,
				`GRANT SELECT, INSERT ON tbl1 TO lowpriv;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:       fmt.Sprintf(`COPY tbl1 FROM '%s' (FORMAT CSV);`, csvFile),
					Username:    `lowpriv`,
					Password:    `pw`,
					ExpectedErr: `permission denied`,
				},
				{
					// A missing file must not be distinguishable from a forbidden one.
					Query:       fmt.Sprintf(`COPY tbl1 FROM '%s' (FORMAT CSV);`, filepath.Join(absTestDataDir, "file-not-found.sql")),
					Username:    `lowpriv`,
					Password:    `pw`,
					ExpectedErr: `permission denied`,
				},
				{
					Query:    `SELECT count(*) FROM tbl1;`,
					Expected: []sql.Row{{0}},
				},
				{
					Query:            fmt.Sprintf(`COPY tbl1 FROM '%s' (FORMAT CSV);`, csvFile),
					SkipResultsCheck: true,
				},
				{
					Query:    `SELECT count(*) > 0 FROM tbl1;`,
					Expected: []sql.Row{{"t"}},
				},
			},
		},
		{
			Name: "COPY FROM requires INSERT on the table",
			SetUpScript: []string{
				`CREATE TABLE tbl1 (pk int primary key, c1 varchar(100), c2 varchar(250));`,
				`CREATE USER lowpriv PASSWORD 'pw';`,
				`GRANT USAGE ON SCHEMA public TO lowpriv;`,
				`GRANT SELECT ON tbl1 TO lowpriv;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:             `COPY tbl1 FROM STDIN (FORMAT CSV);`,
					Username:          `lowpriv`,
					Password:          `pw`,
					CopyFromStdInFile: "csv-load-basic-cases.sql",
					ExpectedErr:       `permission denied`,
				},
				{
					Query:    `SELECT count(*) FROM tbl1;`,
					Expected: []sql.Row{{0}},
				},
				{
					Query:    `GRANT INSERT ON tbl1 TO lowpriv;`,
					Expected: []sql.Row{},
				},
				{
					Query:             `COPY tbl1 FROM STDIN (FORMAT CSV);`,
					Username:          `lowpriv`,
					Password:          `pw`,
					CopyFromStdInFile: "csv-load-basic-cases.sql",
				},
				{
					Query:    `SELECT count(*) > 0 FROM tbl1;`,
					Expected: []sql.Row{{"t"}},
				},
			},
		},
	})
}
