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

package core

import (
	"github.com/dolthub/dolt/go/libraries/doltcore/branch_control"
	"github.com/dolthub/dolt/go/libraries/doltcore/sqle/dsess"
	"github.com/dolthub/go-mysql-server/sql"
)

// CheckBranchWriteAccess returns an error unless the session's user has branch-control write permission on the branch
// that the named database resolves to, defaulting to the context's current database. Doltgres writes its own root
// objects (sequences, types, functions, etc.) directly to the working root rather than through the Dolt table editors
// that enforce branch control, so every such write must call this first. As with Dolt's own checks, databases that are
// not on a branch (such as a tag or commit) pass, as do sessions that are not Dolt sessions.
func CheckBranchWriteAccess(ctx *sql.Context, database string) error {
	sess, ok := ctx.Session.(*dsess.DoltSession)
	if !ok {
		return nil
	}
	if len(database) == 0 {
		database = ctx.GetCurrentDatabase()
	}
	db, err := sess.Provider().Database(ctx, database)
	if err != nil {
		return err
	}
	sqlDb, ok := db.(dsess.SqlDatabase)
	if !ok {
		return nil
	}
	return dsess.CheckAccessForDb(ctx, sqlDb, branch_control.Permissions_Write)
}
