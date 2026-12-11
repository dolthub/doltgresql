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

package parser

import (
	"strings"
	"testing"

	"github.com/dolthub/doltgresql/postgres/parser/sem/tree"
)

func TestSessionUserRoundTrip(t *testing.T) {
	stmt, err := ParseOne("SELECT SESSION_USER")
	if err != nil {
		t.Fatal(err)
	}
	formatted := tree.AsString(stmt.AST)
	if !strings.Contains(formatted, "session_user") {
		t.Fatalf("SESSION_USER formatted as %q", formatted)
	}
	if strings.Contains(formatted, "current_user") {
		t.Fatalf("SESSION_USER became current_user: %q", formatted)
	}
	if _, err := ParseOne(formatted); err != nil {
		t.Fatalf("formatted expression cannot be parsed: %v", err)
	}
}

func TestSetRoleRoundTrip(t *testing.T) {
	for _, query := range []string{
		"SET ROLE reader", "SET SESSION ROLE reader", "SET LOCAL ROLE reader",
		"SET ROLE NONE", "SET ROLE DEFAULT", "SET LOCAL ROLE DEFAULT", "RESET ROLE",
		"SET ROLE TO reader", "SET ROLE = reader", "SET ROLE TO DEFAULT",
	} {
		t.Run(query, func(t *testing.T) {
			stmt, err := ParseOne(query)
			if err != nil {
				t.Fatal(err)
			}
			formatted := tree.AsString(stmt.AST)
			if _, err := ParseOne(formatted); err != nil {
				t.Fatalf("%q formatted as %q, which cannot be parsed: %v", query, formatted, err)
			}
		})
	}
}

func TestSessionAuthorizationRoundTrip(t *testing.T) {
	for _, query := range []string{
		"SET SESSION AUTHORIZATION reader", "SET SESSION SESSION AUTHORIZATION reader",
		"SET LOCAL SESSION AUTHORIZATION reader", "SET SESSION AUTHORIZATION DEFAULT",
		"SET LOCAL SESSION AUTHORIZATION DEFAULT", "RESET SESSION AUTHORIZATION",
		`SET SESSION AUTHORIZATION "Mixed Case"`,
	} {
		t.Run(query, func(t *testing.T) {
			stmt, err := ParseOne(query)
			if err != nil {
				t.Fatal(err)
			}
			formatted := tree.AsString(stmt.AST)
			if _, err := ParseOne(formatted); err != nil {
				t.Fatalf("%q formatted as %q, which cannot be parsed: %v", query, formatted, err)
			}
		})
	}
}

func TestNamedArgumentRoundTrip(t *testing.T) {
	for query, expected := range map[string]string{
		`CALL p(a => 1)`:               `CALL p(a => 1)`,
		`CALL p(a=>-1,b=>'x')`:         `CALL p(a => -1, b => 'x')`,
		`CALL p(a := 1, b := 2)`:       `CALL p(a => 1, b => 2)`,
		`CALL p(1, B => 2)`:            `CALL p(1, b => 2)`,
		`CALL p(type => 1, name => 2)`: `CALL p(type => 1, name => 2)`,
		`SELECT f(a => ARRAY[1, 2])`:   `SELECT f(a => ARRAY[1, 2])`,
		`SELECT 2>=1, 1<=>2, a::INT8`:  `SELECT 2 >= 1, 1 <=> 2, a::BIGINT`,
	} {
		t.Run(query, func(t *testing.T) {
			stmt, err := ParseOne(query)
			if err != nil {
				t.Fatal(err)
			}
			formatted := tree.AsString(stmt.AST)
			if formatted != expected {
				t.Fatalf("%q formatted as %q, expected %q", query, formatted, expected)
			}
			if _, err := ParseOne(formatted); err != nil {
				t.Fatalf("%q formatted as %q, which cannot be parsed: %v", query, formatted, err)
			}
		})
	}
}
