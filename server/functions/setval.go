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

package functions

import (
	"fmt"
	"strings"

	"github.com/cockroachdb/errors"
	"github.com/dolthub/dolt/go/libraries/doltcore/branch_control"
	"github.com/dolthub/dolt/go/libraries/doltcore/doltdb"
	"github.com/dolthub/dolt/go/libraries/doltcore/sqle"
	"github.com/dolthub/dolt/go/libraries/doltcore/sqle/dsess"
	"github.com/dolthub/dolt/go/libraries/doltcore/sqle/globalstate"
	"github.com/dolthub/dolt/go/libraries/doltcore/sqle/resolve"
	"github.com/dolthub/go-mysql-server/sql"

	"github.com/dolthub/doltgresql/core"
	"github.com/dolthub/doltgresql/core/id"
	"github.com/dolthub/doltgresql/core/sequences"
	"github.com/dolthub/doltgresql/postgres/parser/lex"
	"github.com/dolthub/doltgresql/server/functions/framework"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// initSetVal registers the functions to the catalog.
func initSetVal() {
	framework.RegisterFunction(setval_text_int64)
	framework.RegisterFunction(setval_text_int64_boolean)
}

// setval_text_int64 represents the PostgreSQL function of the same name, taking the same parameters.
var setval_text_int64 = framework.Function2{
	Name:               "setval",
	Return:             pgtypes.Int64,
	Parameters:         [2]*pgtypes.DoltgresType{pgtypes.Text, pgtypes.Int64},
	IsNonDeterministic: true,
	Strict:             true,
	Callable: func(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, val1 any, val2 any) (any, error) {
		var unusedTypes [4]*pgtypes.DoltgresType
		return setval_text_int64_boolean.Callable(ctx, unusedTypes, val1, val2, true)
	},
}

// setval_text_int64_boolean represents the PostgreSQL function of the same name, taking the same parameters.
var setval_text_int64_boolean = framework.Function3{
	Name:               "setval",
	Return:             pgtypes.Int64,
	Parameters:         [3]*pgtypes.DoltgresType{pgtypes.Text, pgtypes.Int64, pgtypes.Bool},
	IsNonDeterministic: true,
	Strict:             true,
	Callable: func(ctx *sql.Context, _ [4]*pgtypes.DoltgresType, val1 any, val2 any, val3 any) (any, error) {
		// TODO: this needs a database name to support inserts into other databases (including inserts on other branches than the current one)
		relationName, err := framework.UnwrapString(ctx, val1)
		if err != nil {
			return nil, err
		}
		newVal := val2.(int64)
		autoAdvance := val3.(bool)
		db, err := getDb(ctx)
		if err != nil {
			return nil, err
		}
		// setval changes the sequence in the branch's working set, as well as the sequence tracker that's shared with
		// other sessions, so it requires write permission on the branch before either is touched.
		if err = dsess.CheckAccessForDb(ctx, db, branch_control.Permissions_Write); err != nil {
			return nil, err
		}
		collection, err := core.GetSequencesCollectionFromContext(ctx, ctx.GetCurrentDatabase())
		if err != nil {
			return nil, err
		}
		root, err := db.GetRoot(ctx)
		if err != nil {
			return nil, err
		}
		var sequenceName doltdb.TableName
		var sequence *sequences.Sequence
		var seqId id.Sequence
		schema, relationBaseName, err := ParseRelationName(ctx, relationName)
		if err != nil {
			return nil, err
		}
		if schema != "" {
			sequenceName = doltdb.TableName{Schema: schema, Name: relationBaseName}
			seqId = id.NewSequence(sequenceName.Schema, sequenceName.Name)
			sequence, err = collection.GetSequence(ctx, seqId)
			if err != nil {
				return nil, err
			}
			if sequence == nil {
				return 0, errors.Errorf(`sequence "%s" does not exist`, relationName)
			}
		} else {
			var found bool
			sequenceName, sequence, found, err = resolve.Relation(ctx, root, relationBaseName, sequences.SequenceSource{})
			if err != nil {
				return 0, err
			}
			if !found {
				return 0, errors.Errorf(`sequence "%s" does not exist`, relationName)
			}
			seqId = id.NewSequence(sequenceName.Schema, sequenceName.Name)
		}

		sequenceTracker, err := dsess.GetSequenceTracker(ctx, db.GetGlobalState(), sequences.SequenceTrackerKey)
		if err != nil {
			return nil, err
		}

		ws, err := db.GetWorkingSet(ctx)
		if err != nil {
			return nil, err
		}

		nextState := sequence.SequenceState.WithValue(newVal)
		if autoAdvance {
			_, _, nextState, err = nextState.Next()
			if err != nil {
				return nil, err
			}
		}

		// Set the global state for the sequence.
		// This returns a new Sequence object, but we don't need it.
		_, err = sequenceTracker.Set(ctx, sequenceName, sequence, ws.Ref(), nextState)

		if err != nil {
			return nil, err
		}

		// Set the state on the local version of the sequence too.
		err = collection.SetVal(ctx, seqId, val2.(int64), false, val3.(bool))
		if err != nil {
			return nil, err
		}
		return newVal, nil
	},
}

// ParseRelationBaseName returns the relation name from a possibly qualified relation name string, without any
// identifier quotes. For example, passing in 'public."My.Table"' would return 'My.Table'.
func ParseRelationBaseName(ctx *sql.Context, name string) (string, error) {
	_, relation, err := ParseRelationName(ctx, name)
	return relation, err
}

// sequenceFunctionNames are the functions whose first argument names a sequence. Postgres declares that argument as a
// regclass.
var sequenceFunctionNames = map[string]struct{}{
	"currval": {},
	"nextval": {},
	"setval":  {},
}

// IsSequenceFunction returns whether the named function takes the name of a sequence as its first argument.
func IsSequenceFunction(name string) bool {
	_, ok := sequenceFunctionNames[strings.ToLower(name)]
	return ok
}

// ParseRelationName parses the schema and relation name from a relation name string, which may be qualified by a
// schema and database. Quoted parts may contain dots, and are returned without their quotes. If the schema is not
// specified, an empty string is returned. For example, passing in 'public."My.Table"' would return 'public' and
// 'My.Table'.
func ParseRelationName(ctx *sql.Context, name string) (schema string, relation string, err error) {
	parts, err := lex.SplitQualifiedIdent(name)
	if err != nil {
		return "", "", err
	}
	switch len(parts) {
	case 1:
		return "", parts[0], nil
	case 2:
		return parts[0], parts[1], nil
	case 3:
		// database is not used atm
		return parts[1], parts[2], nil
	default:
		return "", "", errors.Errorf(`cannot parse relation: %s`, name)
	}
}

// getWritableSequenceTracker returns the sequence tracker for the current database, after checking that the user has
// write permission on its branch. Advancing a sequence changes both the branch's working set and the tracker that's
// shared with other sessions, so the check must come before either is touched.
func getWritableSequenceTracker(ctx *sql.Context) (*sequences.SequenceTracker, error) {
	sess := dsess.DSessFromSess(ctx.Session)
	db, err := sess.Provider().Database(ctx, sess.GetCurrentDatabase())
	if err != nil {
		return nil, err
	}
	if sqlDb, ok := db.(dsess.SqlDatabase); ok {
		if err = dsess.CheckAccessForDb(ctx, sqlDb, branch_control.Permissions_Write); err != nil {
			return nil, err
		}
	}
	globalStateProvider, ok := db.(globalstate.GlobalStateProvider)
	if !ok {
		return nil, fmt.Errorf("database %s does not implement globalstate.GlobalStateProvider", db.Name())
	}
	return dsess.GetSequenceTracker(ctx, globalStateProvider.GetGlobalState(), sequences.SequenceTrackerKey)
}

func getDb(ctx *sql.Context) (sqle.Database, error) {
	sess := dsess.DSessFromSess(ctx.Session)
	db, err := sess.Provider().Database(ctx, sess.GetCurrentDatabase())
	if err != nil {
		return sqle.Database{}, err
	}
	return db.(sqle.Database), nil
}
