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

	"github.com/dolthub/dolt/go/libraries/doltcore/sqle"
	"github.com/dolthub/dolt/go/libraries/utils/filesys"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/stretchr/testify/require"
)

func TestDoltgresDatabaseProviderFunction(t *testing.T) {
	doltPro, err := sqle.NewDoltDatabaseProvider("main", filesys.EmptyInMemFS(""), sql.EngineOverrides{})
	require.NoError(t, err)

	pgPro := &DoltgresDatabaseProvider{DoltDatabaseProvider: doltPro}
	ctx := sql.NewEmptyContext()

	fn, ok := pgPro.Function(ctx, "", "dolt_version")
	require.True(t, ok)
	require.NotNil(t, fn)

	fn, ok = pgPro.Function(ctx, "public", "dolt_version")
	require.False(t, ok)
	require.Nil(t, fn)

	fn, ok = pgPro.Function(ctx, "", "nonexistent_fn")
	require.False(t, ok)
	require.Nil(t, fn)
}
