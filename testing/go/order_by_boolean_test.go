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

// TestOrderByBooleanLiterals verifies that boolean literals are rejected in ORDER BY
// instead of being coerced into positional column indices.
func TestOrderByBooleanLiterals(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "boolean literals in ORDER BY",
			SetUpScript: []string{
				"CREATE TABLE order_bool (a int PRIMARY KEY, b boolean);",
				"INSERT INTO order_bool VALUES (2, true), (1, false), (3, true);",
			},
			Assertions: []ScriptTestAssertion{
				{Query: "SELECT a, b FROM (VALUES (2, 10), (1, 20), (3, 30)) AS t(a, b) ORDER BY TRUE DESC;", ExpectedErr: "non-integer constant in ORDER BY", ExpectedErrCode: "42601"},
				{Query: "SELECT a, b FROM (VALUES (2, 10), (1, 20), (3, 30)) AS t(a, b) ORDER BY FALSE ASC;", ExpectedErr: "non-integer constant in ORDER BY", ExpectedErrCode: "42601"},
				{Query: "SELECT a FROM order_bool ORDER BY b, true;", ExpectedErr: "non-integer constant in ORDER BY", ExpectedErrCode: "42601"},
				{Query: "SELECT a FROM order_bool UNION SELECT a FROM order_bool ORDER BY false;", ExpectedErr: "non-integer constant in ORDER BY", ExpectedErrCode: "42601"},
				{Query: "SELECT a FROM order_bool ORDER BY 1;", Expected: []sql.Row{{1}, {2}, {3}}},
				{Query: "SELECT a FROM order_bool ORDER BY 1 DESC;", Expected: []sql.Row{{3}, {2}, {1}}},
				{Query: "SELECT a FROM order_bool ORDER BY b, a;", Expected: []sql.Row{{1}, {2}, {3}}},
				{Query: "SELECT a FROM order_bool ORDER BY a = 1, a;", Expected: []sql.Row{{2}, {3}, {1}}},
			},
		},
	})
}
