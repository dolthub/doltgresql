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
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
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
	state      *string
	query      *string
}

// activity returns the pg_stat_activity row that |viewer| sees for |pid|.
func activity(t *testing.T, ctx context.Context, viewer *pgx.Conn, pid uint32) activityRow {
	t.Helper()
	var row activityRow
	err := viewer.QueryRow(ctx, "SELECT usename, client_addr, state, query FROM pg_stat_activity WHERE pid = $1", int32(pid)).
		Scan(&row.usename, &row.clientAddr, &row.state, &row.query)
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
	require.Nil(t, row.state)
	require.Equal(t, "<insufficient privilege>", *row.query)
	// alice sees her own backends in full
	row = activity(t, ctx, alice, alice2.PgConn().PID())
	require.Equal(t, "alice", *row.usename)
	require.NotNil(t, row.clientAddr)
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

func TestPgCancelBackend(t *testing.T) {
	ctx, admin, connect := signalTestServer(t)
	alice, bob, carol := connect("alice"), connect("bob"), connect("carol")

	cancel := func(caller *pgx.Conn, pid uint32) (bool, error) {
		var canceled bool
		err := caller.QueryRow(ctx, "SELECT pg_cancel_backend($1::int4)", int32(pid)).Scan(&canceled)
		return canceled, err
	}

	t.Run("without the target role's privileges", func(t *testing.T) {
		done := startQuery(t, ctx, admin, bob, "SELECT pg_sleep(60)")
		_, err := cancel(alice, bob.PgConn().PID())
		requireQueryError(t, err, "42501", "must be a member of the role whose query is being canceled or member of pg_signal_backend")
		// bob's query is still running
		require.Equal(t, "active", *activity(t, ctx, admin, bob.PgConn().PID()).state)
		canceled, err := cancel(carol, bob.PgConn().PID())
		require.NoError(t, err)
		require.True(t, canceled)
		requireCanceled(t, done, userCancelMessage)
	})

	t.Run("own backend", func(t *testing.T) {
		alice2 := connect("alice")
		done := startQuery(t, ctx, admin, alice2, "SELECT pg_sleep(60)")
		canceled, err := cancel(alice, alice2.PgConn().PID())
		require.NoError(t, err)
		require.True(t, canceled)
		requireCanceled(t, done, userCancelMessage)
	})

	t.Run("superuser backend", func(t *testing.T) {
		_, err := cancel(carol, admin.PgConn().PID())
		requireQueryError(t, err, "42501", "must be a superuser to cancel superuser query")
		var terminated bool
		err = carol.QueryRow(ctx, "SELECT pg_terminate_backend($1::int4)", int32(admin.PgConn().PID())).Scan(&terminated)
		requireQueryError(t, err, "42501", "must be a superuser to terminate superuser process")
	})

	t.Run("superuser", func(t *testing.T) {
		done := startQuery(t, ctx, admin, alice, "SELECT pg_sleep(60)")
		canceled, err := cancel(admin, alice.PgConn().PID())
		require.NoError(t, err)
		require.True(t, canceled)
		requireCanceled(t, done, userCancelMessage)
	})

	t.Run("idle backend", func(t *testing.T) {
		canceled, err := cancel(admin, bob.PgConn().PID())
		require.NoError(t, err)
		require.True(t, canceled)
		var one int32
		require.NoError(t, bob.QueryRow(ctx, "SELECT 1").Scan(&one))
	})

	t.Run("unknown pid", func(t *testing.T) {
		conn, notices := connectWithNotices(t, ctx, admin)
		canceled, err := cancel(conn, 999999)
		require.NoError(t, err)
		require.False(t, canceled)
		require.Equal(t, []string{"WARNING: PID 999999 is not a PostgreSQL backend process"}, notices())
	})
}

func TestPgTerminateBackend(t *testing.T) {
	ctx, admin, connect := signalTestServer(t)

	requireTerminated := func(t *testing.T, err error, conn *pgx.Conn) {
		t.Helper()
		var pgErr *pgconn.PgError
		require.ErrorAs(t, err, &pgErr)
		require.Equal(t, "57P01", pgErr.Code)
		require.Equal(t, "FATAL", pgErr.Severity)
		require.Equal(t, "terminating connection due to administrator command", pgErr.Message)
		pid := int32(conn.PgConn().PID())
		require.Eventually(t, func() bool {
			var count int64
			err := admin.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE pid = $1", pid).Scan(&count)
			return err == nil && count == 0
		}, 10*time.Second, 10*time.Millisecond)
	}

	t.Run("running query", func(t *testing.T) {
		bob, carol := connect("bob"), connect("carol")
		done := startQuery(t, ctx, admin, bob, "SELECT pg_sleep(60)")
		var terminated bool
		require.NoError(t, carol.QueryRow(ctx, "SELECT pg_terminate_backend($1::int4)", int32(bob.PgConn().PID())).Scan(&terminated))
		require.True(t, terminated)
		select {
		case err := <-done:
			requireTerminated(t, err, bob)
		case <-time.After(10 * time.Second):
			t.Fatal("query was not terminated")
		}
	})

	t.Run("idle connection", func(t *testing.T) {
		bob := connect("bob")
		var terminated bool
		require.NoError(t, admin.QueryRow(ctx, "SELECT pg_terminate_backend($1::int4, 5000)", int32(bob.PgConn().PID())).Scan(&terminated))
		require.True(t, terminated)
		// The connection is gone by the time pg_terminate_backend returns
		var count int64
		require.NoError(t, admin.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE pid = $1", int32(bob.PgConn().PID())).Scan(&count))
		require.Zero(t, count)
		// Read the FATAL without writing first: on Windows, a write to the already-closed socket draws a RST, which
		// discards the unread ErrorResponse.
		err := bob.PgConn().WaitForNotification(ctx)
		requireTerminated(t, err, bob)
	})

	t.Run("open transaction is rolled back", func(t *testing.T) {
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
	})

	t.Run("without the target role's privileges", func(t *testing.T) {
		bob, alice := connect("bob"), connect("alice")
		var terminated bool
		err := alice.QueryRow(ctx, "SELECT pg_terminate_backend($1::int4)", int32(bob.PgConn().PID())).Scan(&terminated)
		requireQueryError(t, err, "42501", "must be a member of the role whose process is being terminated or member of pg_signal_backend")
		var one int32
		require.NoError(t, bob.QueryRow(ctx, "SELECT 1").Scan(&one))
	})

	t.Run("negative timeout", func(t *testing.T) {
		bob := connect("bob")
		var terminated bool
		err := admin.QueryRow(ctx, "SELECT pg_terminate_backend($1::int4, -1)", int32(bob.PgConn().PID())).Scan(&terminated)
		requireQueryError(t, err, "22023", `"timeout" must not be negative`)
	})

	t.Run("unknown pid", func(t *testing.T) {
		conn, notices := connectWithNotices(t, ctx, admin)
		var terminated bool
		require.NoError(t, conn.QueryRow(ctx, "SELECT pg_terminate_backend(999999)").Scan(&terminated))
		require.False(t, terminated)
		require.Equal(t, []string{"WARNING: PID 999999 is not a PostgreSQL backend process"}, notices())
	})
}

// connectWithNotices opens another connection like |conn| that records the notices it receives.
func connectWithNotices(t *testing.T, ctx context.Context, conn *pgx.Conn) (*pgx.Conn, func() []string) {
	var mu sync.Mutex
	var notices []string
	cfg := conn.Config().Copy()
	cfg.OnNotice = func(_ *pgconn.PgConn, notice *pgconn.Notice) {
		mu.Lock()
		defer mu.Unlock()
		notices = append(notices, notice.Severity+": "+notice.Message)
	}
	c, err := pgx.ConnectConfig(ctx, cfg)
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	return c, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), notices...)
	}
}
