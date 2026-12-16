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
	"context"
	"fmt"
	"net"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

// signalTestServer starts a server with the roles alice and bob, and carol, who is a member of bob. It returns a
// function that connects as one of them, and a connection as the superuser postgres.
func signalTestServer(t *testing.T) (context.Context, *pgx.Conn, func(user string) *pgx.Conn) {
	ctx, conn, controller := CreateServer(t, "postgres")
	t.Cleanup(func() {
		conn.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	})
	port := conn.Default.Config().Port
	for _, statement := range []string{
		"CREATE ROLE alice LOGIN PASSWORD 'pw'",
		"CREATE ROLE bob LOGIN PASSWORD 'pw'",
		"CREATE ROLE carol LOGIN PASSWORD 'pw'",
		"GRANT bob TO carol",
	} {
		_, err := conn.Exec(ctx, statement)
		require.NoError(t, err)
	}
	connect := func(user string) *pgx.Conn {
		password := "pw"
		if user == "postgres" {
			password = "password"
		}
		c, err := pgx.Connect(ctx, fmt.Sprintf("postgres://%s:%s@127.0.0.1:%d/postgres", user, password, port))
		require.NoError(t, err)
		t.Cleanup(func() { _ = c.Close(context.Background()) })
		return c
	}
	return ctx, connect("postgres"), connect
}

// activityRow is a row of pg_stat_activity, with NULLs as nil.
type activityRow struct {
	usename    *string
	clientAddr *string
	clientPort *int32
	state      *string
	query      *string
}

// activity returns the pg_stat_activity row that |viewer| sees for |pid|.
func activity(t *testing.T, ctx context.Context, viewer *pgx.Conn, pid uint32) activityRow {
	t.Helper()
	var row activityRow
	err := viewer.QueryRow(ctx, "SELECT usename, client_addr, client_port, state, query FROM pg_stat_activity WHERE pid = $1", int32(pid)).
		Scan(&row.usename, &row.clientAddr, &row.clientPort, &row.state, &row.query)
	require.NoError(t, err)
	return row
}

func TestPgStatActivityVisibility(t *testing.T) {
	ctx, admin, connect := signalTestServer(t)
	alice, alice2, bob, bob2, carol := connect("alice"), connect("alice"), connect("bob"), connect("bob"), connect("carol")
	done := startQuery(t, ctx, admin, bob, "SELECT pg_sleep(60), 'secret-token-123'")
	defer func() {
		require.NoError(t, bob.PgConn().CancelRequest(ctx))
		<-done
	}()
	const bobQuery = "SELECT pg_sleep(60), 'secret-token-123'"

	// alice sees that bob has a backend, but not what it is doing
	row := activity(t, ctx, alice, bob.PgConn().PID())
	require.Equal(t, "bob", *row.usename)
	require.Nil(t, row.clientAddr)
	require.Nil(t, row.clientPort)
	require.Nil(t, row.state)
	require.Equal(t, "<insufficient privilege>", *row.query)
	// alice sees her own backends in full
	row = activity(t, ctx, alice, alice2.PgConn().PID())
	require.Equal(t, "alice", *row.usename)
	require.Equal(t, "127.0.0.1", *row.clientAddr)
	require.NotNil(t, row.clientPort)
	require.EqualValues(t, alice2.PgConn().Conn().LocalAddr().(*net.TCPAddr).Port, *row.clientPort)
	require.Equal(t, "idle", *row.state)
	// carol has bob's privileges, and the superuser has everyone's
	for _, viewer := range []*pgx.Conn{carol, admin} {
		row = activity(t, ctx, viewer, bob.PgConn().PID())
		require.Equal(t, "bob", *row.usename)
		require.Equal(t, "active", *row.state)
		require.Equal(t, bobQuery, *row.query)
	}
	// bob doesn't have carol's privileges
	row = activity(t, ctx, bob2, carol.PgConn().PID())
	require.Equal(t, "<insufficient privilege>", *row.query)

	// usename is the authenticated role, which SET ROLE doesn't change
	_, err := carol.Exec(ctx, "SET ROLE bob")
	require.NoError(t, err)
	row = activity(t, ctx, admin, carol.PgConn().PID())
	require.Equal(t, "carol", *row.usename)
}

// TestPgTerminateBackendRollsBack verifies that terminating a backend rolls back its open transaction.
func TestPgTerminateBackendRollsBack(t *testing.T) {
	ctx, admin, connect := signalTestServer(t)
	_, err := admin.Exec(ctx, "CREATE TABLE terminate_t (v INT)")
	require.NoError(t, err)
	_, err = admin.Exec(ctx, "GRANT ALL ON terminate_t TO bob")
	require.NoError(t, err)
	bob := connect("bob")
	_, err = bob.Exec(ctx, "BEGIN")
	require.NoError(t, err)
	_, err = bob.Exec(ctx, "INSERT INTO terminate_t VALUES (1)")
	require.NoError(t, err)
	var terminated bool
	require.NoError(t, admin.QueryRow(ctx, "SELECT pg_terminate_backend($1::int4, 5000)", int32(bob.PgConn().PID())).Scan(&terminated))
	require.True(t, terminated)
	var count int64
	require.NoError(t, admin.QueryRow(ctx, "SELECT count(*) FROM terminate_t").Scan(&count))
	require.Zero(t, count)
}
