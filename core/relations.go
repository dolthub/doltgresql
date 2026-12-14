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

package core

import (
	"fmt"

	"github.com/cockroachdb/errors"
	"github.com/dolthub/dolt/go/libraries/doltcore/doltdb"
	"github.com/dolthub/dolt/go/libraries/doltcore/sqle/dsess"
	"github.com/dolthub/go-mysql-server/sql"

	"github.com/dolthub/doltgresql/core/id"
	"github.com/dolthub/doltgresql/core/sequences"
)

// RelationType states the type of the relation.
type RelationType byte

const (
	RelationType_DoesNotExist RelationType = iota
	RelationType_Table
	RelationType_Sequence
)

// GetRelationType returns whether the working root has the given relation, and what type of relation it is. According
// to the Postgres docs, a relation may be one of: table, sequence, index, view, materialized view, foreign table. This
// may also include composite types and partitions, but this hasn't been confirmed.
func GetRelationType(ctx *sql.Context, schema string, relation string) (RelationType, error) {
	// TODO: the schema isn't actually being used
	if len(schema) == 0 {
		var err error
		schema, err = GetCurrentSchema(ctx)
		if err != nil {
			return RelationType_DoesNotExist, err
		}
	}

	session := dsess.DSessFromSess(ctx.Session)
	state, ok, err := session.LookupDbState(ctx, ctx.GetCurrentDatabase())
	if err != nil {
		return RelationType_DoesNotExist, err
	}
	if !ok {
		return RelationType_DoesNotExist, errors.Errorf("GetRelationType cannot find the database")
	}

	// Verify relation against temporary tables created this session
	dbName := ctx.GetCurrentDatabase()
	if _, ok := session.GetTemporaryTable(ctx, dbName, relation); ok {
		return RelationType_Table, nil
	}

	// The current database may not be backed by a Doltgres *RootValue (e.g. Dolt's synthetic dolt_cluster system
	// database), in which case it has no Doltgres-tracked tables or sequences to find here.
	workingRoot, err := state.WorkingRoot(ctx)
	if err != nil {
		return RelationType_DoesNotExist, err
	}
	root, ok := workingRoot.(*RootValue)
	if !ok {
		return RelationType_DoesNotExist, nil
	}

	return GetRelationTypeFromRoot(ctx, schema, relation, root)
}

// GetRelationTypeFromRoot performs the same function as GetRelationType, except that it uses the given root rather than
// the working session's root.
func GetRelationTypeFromRoot(ctx *sql.Context, schema string, relation string, root *RootValue) (RelationType, error) {
	// Check tables first
	ok, err := root.HasTable(ctx, doltdb.TableName{Schema: schema, Name: relation})
	if err != nil {
		return RelationType_DoesNotExist, err
	}
	if ok {
		return RelationType_Table, nil
	}

	// Check sequences next
	collection, err := sequences.LoadSequences(ctx, root)
	if err != nil {
		return RelationType_DoesNotExist, err
	}
	if collection.HasSequence(ctx, id.NewSequence(schema, relation)) {
		return RelationType_Sequence, nil
	}
	// TODO: the rest of the relations
	return RelationType_DoesNotExist, nil
}

// maxSequenceAutoNames is the maximum number of otherwise-identical sequence names that can be generated before
// resulting in an error. Under normal operation, sequence names should be automatically cleaned up when their table
// gets dropped, so except in extremely unusual circumstances this limit should never be reached. If it is, it's
// probably an indicator of a bug in sequence cleanup (or an extremely large schema).
const maxSequenceAutoNames = 10_000

// GenerateSequenceName returns an unused name of the form `<table>_<column>_seq` for a sequence owned by the given
// column, such as for a SERIAL or identity column, adding a number suffix when the name is already taken.
func GenerateSequenceName(ctx *sql.Context, schema string, tableName string, columnName string) (string, error) {
	baseName := fmt.Sprintf("%s_%s_seq", tableName, columnName)
	for i := 0; i <= maxSequenceAutoNames; i++ {
		name := baseName
		if i > 0 {
			name = fmt.Sprintf("%s%d", baseName, i)
		}
		relationType, err := GetRelationType(ctx, schema, name)
		if err != nil {
			return "", err
		}
		if relationType == RelationType_DoesNotExist {
			return name, nil
		}
	}
	return "", errors.Errorf("sequence name for column \"%s\" of relation \"%s\" reached max iterations", columnName, tableName)
}
