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

func TestLockTable(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "LOCK TABLE is not yet supported",
			SetUpScript: []string{
				`CREATE SCHEMA s;`,
				`CREATE TABLE t (id INT PRIMARY KEY);`,
				`CREATE TABLE s.t2 (id INT PRIMARY KEY);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					// The statement pg_dump issues
					Query:       `LOCK TABLE public.t IN ACCESS SHARE MODE`,
					ExpectedErr: `LOCK TABLE is not yet supported`,
				},
				{
					Query:       `LOCK t`,
					ExpectedErr: `LOCK TABLE is not yet supported`,
				},
				{
					Query:       `LOCK TABLE ONLY t, s.t2 * IN ACCESS EXCLUSIVE MODE NOWAIT`,
					ExpectedErr: `LOCK TABLE is not yet supported`,
				},
				{
					Query:       `LOCK TABLE t IN ACCESS MODE`,
					ExpectedErr: `syntax error`,
				},
				{
					// LOCK, MODE and EXCLUSIVE are unreserved keywords
					Query:    `SELECT 1 AS lock, 2 AS mode, 3 AS exclusive`,
					Expected: []sql.Row{{1, 2, 3}},
				},
			},
		},
	})
}
