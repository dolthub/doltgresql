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

package functions

import (
	"strconv"
	"strings"

	"github.com/dolthub/go-mysql-server/sql"

	"github.com/dolthub/doltgresql/core/id"
	"github.com/dolthub/doltgresql/postgres/parser/pgcode"
	"github.com/dolthub/doltgresql/postgres/parser/pgerror"
	"github.com/dolthub/doltgresql/server/auth"
	"github.com/dolthub/doltgresql/server/functions/framework"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// initAclDefault registers the functions to the catalog.
func initAclDefault() {
	framework.RegisterFunction(acldefault_char_oid)
}

// aclDefaultPrivileges holds the default privileges of an object type's owner and of PUBLIC, written as aclitem
// privilege letters. These match PostgreSQL 15's acldefault.
var aclDefaultPrivileges = map[string]struct {
	owner  string
	public string
}{
	"c": {owner: "", public: ""},        // column
	"r": {owner: "arwdDxt", public: ""}, // relation
	"s": {owner: "rwU", public: ""},     // sequence
	"d": {owner: "CTc", public: "Tc"},   // database
	"f": {owner: "X", public: "X"},      // function
	"l": {owner: "U", public: "U"},      // language
	"L": {owner: "rw", public: ""},      // large object
	"n": {owner: "UC", public: ""},      // schema
	"t": {owner: "C", public: ""},       // tablespace
	"F": {owner: "U", public: ""},       // foreign-data wrapper
	"S": {owner: "U", public: ""},       // foreign server
	"T": {owner: "U", public: "U"},      // type
	"p": {owner: "sA", public: ""},      // parameter
}

// acldefault_char_oid represents the PostgreSQL function acldefault. PostgreSQL returns aclitem[], which is not yet
// supported, so the items are returned as text[] using aclitem's text format.
var acldefault_char_oid = framework.Function2{
	Name:               "acldefault",
	Return:             pgtypes.TextArray,
	Parameters:         [2]*pgtypes.DoltgresType{pgtypes.InternalChar, pgtypes.Oid},
	IsNonDeterministic: true,
	Strict:             true,
	Callable: func(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, val1 any, val2 any) (any, error) {
		objType := val1.(string)
		defaults, ok := aclDefaultPrivileges[objType]
		if !ok {
			return nil, pgerror.Newf(pgcode.Internal, "unrecognized objtype abbreviation: %s", objType)
		}
		ownerID := val2.(id.Id)
		owner := aclRoleName(ownerID)
		// An OID of zero is PUBLIC, which aclitem writes as an empty grantee.
		ownerGrantee := owner
		if id.Cache().ToOID(ownerID) == 0 {
			ownerGrantee = ""
		}
		items := make([]any, 0, 2)
		if defaults.public != "" {
			items = append(items, "="+defaults.public+"/"+owner)
		}
		if defaults.owner != "" {
			items = append(items, ownerGrantee+"="+defaults.owner+"/"+owner)
		}
		return items, nil
	},
}

// aclRoleName returns how the role with the given OID is written in an aclitem. As in PostgreSQL's aclitemout, a role
// that does not exist is written as its numeric OID.
func aclRoleName(roleID id.Id) string {
	if roleID.Section() == id.Section_User {
		name := roleID.Segment(0)
		var exists bool
		auth.LockRead(func() {
			exists = auth.RoleExists(name)
		})
		if exists {
			return aclQuoteName(name)
		}
	}
	return strconv.FormatUint(uint64(id.Cache().ToOID(roleID)), 10)
}

// aclQuoteName quotes a role name in an aclitem, matching PostgreSQL's putid. Names that contain anything other than
// letters, digits and underscores are double quoted.
func aclQuoteName(name string) string {
	needsQuotes := name == ""
	for _, r := range name {
		if !(r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			needsQuotes = true
			break
		}
	}
	if !needsQuotes {
		return name
	}
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
