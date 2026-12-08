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

package server

import (
	"testing"

	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/expression"
	"github.com/dolthub/go-mysql-server/sql/plan"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dolthub/doltgresql/postgres/parser/pgcode"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// TestCastSQLErrorIntegerOutOfRange verifies shared-engine integer overflow uses PostgreSQL's data-exception code.
func TestCastSQLErrorIntegerOutOfRange(t *testing.T) {
	err := sql.ErrIntegerOutOfRange.New("BIGINT", "(value + 1)")
	pgErr := castSQLError(err)
	require.Equal(t, pgcode.NumericValueOutOfRange.String(), pgErr.Code)
}

func TestExtractBindVarTypesThroughOpaqueAndWrapperNodes(t *testing.T) {
	ctx := sql.NewEmptyContext()
	bv1 := expression.NewBindVar("v1")
	bv1.Typ = pgtypes.Int32
	bv2 := expression.NewBindVar("v2")
	bv2.Typ = pgtypes.Text

	t.Run("TableCopier disjointed source", func(t *testing.T) {
		source := plan.NewProject(ctx, []sql.Expression{bv1, bv2}, plan.NewResolvedDualTable())
		copier := plan.NewTableCopier(nil, plan.NewResolvedDualTable(), source, plan.CopierProps{})

		oids, err := extractBindVarTypes(ctx, copier)
		require.NoError(t, err)
		assert.Equal(t, []uint32{pgtype.Int4OID, pgtype.TextOID}, oids)
	})

	t.Run("PrepareQuery wrapper", func(t *testing.T) {
		source := plan.NewProject(ctx, []sql.Expression{bv1}, plan.NewResolvedDualTable())
		prep := plan.NewPrepareQuery("stmt", source, nil)

		oids, err := extractBindVarTypes(ctx, prep)
		require.NoError(t, err)
		assert.Equal(t, []uint32{pgtype.Int4OID}, oids)
	})

	t.Run("DescribeQuery wrapping InsertInto with OnDup", func(t *testing.T) {
		source := plan.NewProject(ctx, []sql.Expression{bv1}, plan.NewResolvedDualTable())
		onDup := plan.NewProject(ctx, []sql.Expression{bv2}, plan.NewResolvedDualTable())
		insertNode := plan.NewInsertInto(nil, plan.NewResolvedDualTable(), source, false, nil, nil, false)
		insertNode.OnDup = onDup
		describe := plan.NewDescribeQuery(ctx, sql.DescribeOptions{Plan: true}, insertNode)

		oids, err := extractBindVarTypes(ctx, describe)
		require.NoError(t, err)
		assert.Equal(t, []uint32{pgtype.Int4OID, pgtype.TextOID}, oids)
	})

	t.Run("NamedWindows with ROWS and RANGE frame bounds", func(t *testing.T) {
		deferred1 := expression.NewBindVar("v1")
		deferred2 := expression.NewBindVar("v2")
		frame := plan.NewRowsNPrecedingToNFollowingFrame(deferred1, deferred2)
		named := plan.NewNamedWindows(map[string]*sql.WindowDefinition{
			"w": sql.NewWindowDefinition(nil, nil, frame, "", "w"),
		}, plan.NewResolvedDualTable())

		oids, err := extractBindVarTypes(ctx, named)
		require.NoError(t, err)
		assert.Equal(t, []uint32{pgtype.Int8OID, pgtype.Int8OID}, oids)

		rangeFrame := plan.NewRangeNPrecedingToNFollowingFrame(deferred1, deferred2)
		orderCol := expression.NewGetField(0, pgtypes.Timestamp, "ts", false)
		rangeNamed := plan.NewNamedWindows(map[string]*sql.WindowDefinition{
			"w": sql.NewWindowDefinition(nil, sql.SortConditions{{Expr: orderCol}}, rangeFrame, "", "w"),
		}, plan.NewResolvedDualTable())

		oids, err = extractBindVarTypes(ctx, rangeNamed)
		require.NoError(t, err)
		assert.Equal(t, []uint32{pgtype.IntervalOID, pgtype.IntervalOID}, oids)
	})
}
