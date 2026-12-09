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
	"github.com/cockroachdb/errors"
	"github.com/dolthub/dolt/go/libraries/doltcore/doltdb"
	"github.com/dolthub/dolt/go/libraries/doltcore/sqle/resolve"
	"github.com/dolthub/go-mysql-server/sql"

	"github.com/dolthub/doltgresql/core"
	"github.com/dolthub/doltgresql/core/id"
	"github.com/dolthub/doltgresql/core/sequences"
	"github.com/dolthub/doltgresql/server/functions/framework"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// initNextVal registers the functions to the catalog.
func initNextVal() {
	framework.RegisterFunction(nextval_text)
	framework.RegisterFunction(nextval_regclass)
}

// nextval advances the sequence with the given name, which is resolved through the search path when it is unqualified.
func nextval(ctx *sql.Context, ait *sequences.SequenceTracker, relationName string) (int64, error) {
	db, err := getDb(ctx)
	if err != nil {
		return 0, err
	}
	root, err := db.GetRoot(ctx)
	if err != nil {
		return 0, err
	}
	var sequenceName doltdb.TableName
	schema, relationBaseName, err := ParseRelationName(ctx, relationName)
	if err != nil {
		return 0, err
	}
	if schema != "" {
		sequenceName = doltdb.TableName{Schema: schema, Name: relationBaseName}
	} else {
		var found bool
		sequenceName, _, found, err = resolve.Relation(ctx, root, relationBaseName, sequences.SequenceSource{})
		if err != nil {
			return 0, err
		}
		if !found {
			return 0, errors.Errorf(`sequence "%s" does not exist`, relationName)
		}
	}
	return nextvalOfSequence(ctx, ait, sequenceName)
}

// nextvalOfSequence advances the given sequence.
func nextvalOfSequence(ctx *sql.Context, ait *sequences.SequenceTracker, sequenceName doltdb.TableName) (int64, error) {
	// TODO: this needs a database name to support inserts into other databases (including inserts on other branches than the current one)
	collection, err := core.GetSequencesCollectionFromContext(ctx, ctx.GetCurrentDatabase())
	if err != nil {
		return 0, err
	}
	sequenceId := id.NewSequence(sequenceName.Schema, sequenceName.Name)

	next, err := ait.Next(ctx, sequenceName, nil)
	if err != nil {
		return 0, err
	}

	err = collection.SetVal(ctx, sequenceId, next, true, true)
	if err != nil {
		return 0, err
	}
	return next, err
}

// nextval_text represents the PostgreSQL function of the same name, taking the same parameters.
//
// TODO: Even though we can implicitly convert a text param to a regclass param, it's an expensive process
// to convert it to a regclass, then convert the regclass back into the relation name, so we provide an overload
// that takes a text param directly, in addition to the function form that takes a regclass. Once we can optimize
// the regclass to text conversion, we can potentially remove this overload.
var nextval_text = framework.Function1{
	Name:               "nextval",
	Return:             pgtypes.Int64,
	Parameters:         [1]*pgtypes.DoltgresType{pgtypes.Text},
	IsNonDeterministic: true,
	Strict:             true,
	Callable: func(ctx *sql.Context, _ [2]*pgtypes.DoltgresType, val any) (any, error) {
		ait, err := getWritableSequenceTracker(ctx)
		if err != nil {
			return 0, err
		}
		relationName, err := framework.UnwrapString(ctx, val)
		if err != nil {
			return 0, err
		}
		return nextval(ctx, ait, relationName)
	},
}

// nextval_regclass represents the PostgreSQL function of the same name, taking the same parameters.
var nextval_regclass = framework.Function1{
	Name:               "nextval",
	Return:             pgtypes.Int64,
	Parameters:         [1]*pgtypes.DoltgresType{pgtypes.Regclass},
	IsNonDeterministic: true,
	Strict:             true,
	Callable: func(ctx *sql.Context, _ [2]*pgtypes.DoltgresType, val any) (any, error) {
		ait, err := getWritableSequenceTracker(ctx)
		if err != nil {
			return 0, err
		}
		// A regclass already identifies its sequence, which its name may not under the current search path
		if relationID, ok := val.(id.Id); ok && relationID.Section() == id.Section_Sequence {
			sequenceID := id.Sequence(relationID)
			return nextvalOfSequence(ctx, ait, doltdb.TableName{Schema: sequenceID.SchemaName(), Name: sequenceID.SequenceName()})
		}
		relationName, err := pgtypes.Regclass.IoOutput(ctx, val)
		if err != nil {
			return nil, err
		}
		return nextval(ctx, ait, relationName)
	},
}
