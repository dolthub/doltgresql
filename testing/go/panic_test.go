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
	"fmt"
	"testing"
	"time"

	"github.com/dolthub/go-mysql-server/sql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/dolthub/doltgresql/server/functions/framework"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

func init() {
	// doltgres_test_panic panics when it is evaluated. In a projection that happens on a goroutine that reads the
	// query's rows; as a primary key lookup value, on the connection's goroutine while the lookup is built.
	framework.RegisterFunction(framework.Function0{
		Name:               "doltgres_test_panic",
		Return:             pgtypes.Int32,
		IsNonDeterministic: true,
		Callable: func(ctx *sql.Context) (any, error) {
			panic("test panic in doltgres_test_panic")
		},
	})
}

// TestEscapedPanicClosesConnection checks that a panic while serving a query sends the client a FATAL internal error
// with a reference id and no panic details, closes the connection, and that closing the session releases its advisory
// locks and drops its open transaction.
func TestEscapedPanicClosesConnection(t *testing.T) {
	port, err := sql.GetEmptyPort()
	require.NoError(t, err)
	ctx, connection, controller := CreateServerWithPort(t, "postgres", port)
	defer func() {
		connection.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()
	_, err = connection.Exec(ctx, "CREATE TABLE t (a INT PRIMARY KEY);")
	require.NoError(t, err)
	_, err = connection.Exec(ctx, "INSERT INTO t VALUES (1);")
	require.NoError(t, err)
	other := connection.Default

	connect := func(t *testing.T, mode pgx.QueryExecMode) *pgx.Conn {
		config, err := pgx.ParseConfig(fmt.Sprintf("postgres://postgres:password@%s:%d/postgres", serverHost, port))
		require.NoError(t, err)
		config.DefaultQueryExecMode = mode
		conn, err := pgx.ConnectConfig(ctx, config)
		require.NoError(t, err)
		return conn
	}
	countRows := func(t *testing.T) int64 {
		var n int64
		require.NoError(t, other.QueryRow(ctx, "SELECT count(*) FROM t;").Scan(&n))
		return n
	}

	for _, mode := range []pgx.QueryExecMode{pgx.QueryExecModeSimpleProtocol, pgx.QueryExecModeDescribeExec} {
		for _, query := range []string{
			"SELECT doltgres_test_panic();",
			"SELECT doltgres_test_panic() FROM t;",
			"SELECT * FROM t WHERE a = doltgres_test_panic();",
		} {
			t.Run(fmt.Sprintf("%s %s", mode, query), func(t *testing.T) {
				conn := connect(t, mode)
				defer conn.Close(ctx)

				var locked bool
				require.NoError(t, conn.QueryRow(ctx, "SELECT pg_try_advisory_lock(42);").Scan(&locked))
				require.True(t, locked)
				_, err := conn.Exec(ctx, "BEGIN;")
				require.NoError(t, err)
				_, err = conn.Exec(ctx, "INSERT INTO t VALUES (2);")
				require.NoError(t, err)
				require.Equal(t, int64(1), countRows(t), "the transaction's write should not be visible yet")

				rows, err := conn.Query(ctx, query)
				if err == nil {
					for rows.Next() {
					}
					rows.Close()
					err = rows.Err()
				}
				var pgErr *pgconn.PgError
				require.ErrorAs(t, err, &pgErr)
				require.Equal(t, "FATAL", pgErr.Severity, "error: %v", err)
				require.Equal(t, "XX000", pgErr.Code)
				require.Regexp(t, `^internal error, see the server log \(ref [0-9a-f]{16}\)$`, pgErr.Message)
				require.Empty(t, pgErr.Detail)

				_, err = conn.Exec(ctx, "SELECT 1;")
				require.Error(t, err, "the connection should be closed")

				require.Eventually(t, func() bool {
					var free bool
					require.NoError(t, other.QueryRow(ctx, "SELECT pg_try_advisory_lock(42);").Scan(&free))
					if free {
						_, err := other.Exec(ctx, "SELECT pg_advisory_unlock(42);")
						require.NoError(t, err)
					}
					return free
				}, 5*time.Second, 10*time.Millisecond, "the advisory lock should be released")
				require.Equal(t, int64(1), countRows(t), "the open transaction should not be committed")
			})
		}
	}
}
