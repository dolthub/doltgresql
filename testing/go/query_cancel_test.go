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
	"sync/atomic"
	"testing"
	"time"

	"github.com/dolthub/go-mysql-server/sql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
)

// TestQueryCancellation covers the ways a running statement can be stopped: statement_timeout, the protocol's
// CancelRequest, pg_cancel_backend, and pg_terminate_backend.
func TestQueryCancellation(t *testing.T) {
	ctx, conn, controller := CreateServer(t, "postgres")
	defer func() {
		conn.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()
	connect := func(t *testing.T) *pgx.Conn {
		t.Helper()
		c, err := pgx.ConnectConfig(ctx, conn.Default.Config())
		require.NoError(t, err)
		t.Cleanup(func() { _ = c.Close(context.Background()) })
		return c
	}
	backendPid := func(t *testing.T, c *pgx.Conn) int32 {
		t.Helper()
		var pid int32
		require.NoError(t, c.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid))
		return pid
	}
	requireError := func(t *testing.T, err error, severity string, code string, message string) {
		t.Helper()
		var pgErr *pgconn.PgError
		require.ErrorAs(t, err, &pgErr)
		require.Equal(t, severity, pgErr.Severity)
		require.Equal(t, code, pgErr.Code)
		require.Equal(t, message, pgErr.Message)
	}
	// sleepInBackground runs pg_sleep on the connection, sending the resulting error to the returned channel.
	sleepInBackground := func(c *pgx.Conn) <-chan error {
		errCh := make(chan error, 1)
		go func() {
			_, err := c.Exec(ctx, "SELECT pg_sleep(30)")
			errCh <- err
		}()
		return errCh
	}
	// waitForActive waits until the backend with the given pid is running a statement.
	waitForActive := func(t *testing.T, observer *pgx.Conn, pid int32) {
		t.Helper()
		require.Eventually(t, func() bool {
			var state string
			err := observer.QueryRow(ctx, "SELECT state FROM pg_stat_activity WHERE pid = $1", pid).Scan(&state)
			return err == nil && state == "active"
		}, 10*time.Second, 10*time.Millisecond)
	}
	receive := func(t *testing.T, errCh <-chan error) error {
		t.Helper()
		select {
		case err := <-errCh:
			return err
		case <-time.After(10 * time.Second):
			require.FailNow(t, "statement was not stopped")
			return nil
		}
	}

	t.Run("statement_timeout", func(t *testing.T) {
		c := connect(t)
		_, err := c.Exec(ctx, "SET statement_timeout = '200ms'")
		require.NoError(t, err)
		start := time.Now()
		_, err = c.Exec(ctx, "SELECT pg_sleep(30)")
		requireError(t, err, "ERROR", "57014", "canceling statement due to statement timeout")
		require.Less(t, time.Since(start), 10*time.Second)
		// Statements that finish within the timeout are unaffected, and the connection remains usable
		var one int32
		require.NoError(t, c.QueryRow(ctx, "SELECT 1").Scan(&one))
		require.Equal(t, int32(1), one)
		_, err = c.Exec(ctx, "SET statement_timeout = 0")
		require.NoError(t, err)
		_, err = c.Exec(ctx, "SELECT pg_sleep(0.3)")
		require.NoError(t, err)
	})

	t.Run("statement_timeout in a transaction", func(t *testing.T) {
		c := connect(t)
		_, err := c.Exec(ctx, "BEGIN")
		require.NoError(t, err)
		_, err = c.Exec(ctx, "SET LOCAL statement_timeout = 100")
		require.NoError(t, err)
		_, err = c.Exec(ctx, "SELECT pg_sleep(30)")
		requireError(t, err, "ERROR", "57014", "canceling statement due to statement timeout")
		_, err = c.Exec(ctx, "SELECT 1")
		requireError(t, err, "ERROR", "25P02", "current transaction is aborted, commands ignored until end of transaction block")
		_, err = c.Exec(ctx, "ROLLBACK")
		require.NoError(t, err)
	})

	t.Run("statement_timeout while waiting for an advisory lock", func(t *testing.T) {
		holder := connect(t)
		waiter := connect(t)
		var ok bool
		require.NoError(t, holder.QueryRow(ctx, "SELECT pg_advisory_lock(723)").Scan(&ok))
		require.True(t, ok)
		_, err := waiter.Exec(ctx, "SET statement_timeout = 100")
		require.NoError(t, err)
		errCh := make(chan error, 1)
		go func() {
			_, err := waiter.Exec(ctx, "SELECT pg_advisory_lock(723)")
			errCh <- err
		}()
		// Release the lock after the waiter's statement has timed out. The waiter must not acquire it afterward.
		time.Sleep(450 * time.Millisecond)
		require.NoError(t, holder.QueryRow(ctx, "SELECT pg_advisory_unlock(723)").Scan(&ok))
		require.True(t, ok)
		requireError(t, receive(t, errCh), "ERROR", "57014", "canceling statement due to statement timeout")
		require.NoError(t, waiter.QueryRow(ctx, "SELECT pg_advisory_unlock(723)").Scan(&ok))
		require.False(t, ok)
		// The lock is free for other sessions
		require.NoError(t, holder.QueryRow(ctx, "SELECT pg_try_advisory_lock(723)").Scan(&ok))
		require.True(t, ok)
		require.NoError(t, holder.QueryRow(ctx, "SELECT pg_advisory_unlock(723)").Scan(&ok))
		require.True(t, ok)

		// The same applies to transaction-scoped locks
		require.NoError(t, holder.QueryRow(ctx, "SELECT pg_advisory_lock(724)").Scan(&ok))
		require.True(t, ok)
		_, err = waiter.Exec(ctx, "SELECT pg_advisory_xact_lock(724)")
		requireError(t, err, "ERROR", "57014", "canceling statement due to statement timeout")
		require.NoError(t, holder.QueryRow(ctx, "SELECT pg_advisory_unlock(724)").Scan(&ok))
		require.True(t, ok)
		require.NoError(t, holder.QueryRow(ctx, "SELECT pg_try_advisory_lock(724)").Scan(&ok))
		require.True(t, ok)
		require.NoError(t, holder.QueryRow(ctx, "SELECT pg_advisory_unlock(724)").Scan(&ok))
		require.True(t, ok)
	})

	t.Run("CancelRequest", func(t *testing.T) {
		c := connect(t)
		observer := connect(t)
		pid := backendPid(t, c)
		require.Equal(t, uint32(pid), c.PgConn().PID())
		errCh := sleepInBackground(c)
		waitForActive(t, observer, pid)
		require.NoError(t, c.PgConn().CancelRequest(ctx))
		requireError(t, receive(t, errCh), "ERROR", "57014", "canceling statement due to user request")
		var one int32
		require.NoError(t, c.QueryRow(ctx, "SELECT 1").Scan(&one))
	})

	t.Run("pg_cancel_backend", func(t *testing.T) {
		c := connect(t)
		observer := connect(t)
		pid := backendPid(t, c)
		errCh := sleepInBackground(c)
		waitForActive(t, observer, pid)
		var canceled bool
		require.NoError(t, observer.QueryRow(ctx, "SELECT pg_cancel_backend($1::int4)", pid).Scan(&canceled))
		require.True(t, canceled)
		requireError(t, receive(t, errCh), "ERROR", "57014", "canceling statement due to user request")
		var one int32
		require.NoError(t, c.QueryRow(ctx, "SELECT 1").Scan(&one))
		// An idle backend is unaffected
		require.NoError(t, observer.QueryRow(ctx, "SELECT pg_cancel_backend($1::int4)", pid).Scan(&canceled))
		require.True(t, canceled)
		require.NoError(t, c.QueryRow(ctx, "SELECT 1").Scan(&one))
		// A pid that is not a backend returns false
		require.NoError(t, observer.QueryRow(ctx, "SELECT pg_cancel_backend(999999)").Scan(&canceled))
		require.False(t, canceled)
		// A backend may cancel its own statement
		_, err := c.Exec(ctx, "SELECT pg_cancel_backend(pg_backend_pid()), pg_sleep(30)")
		requireError(t, err, "ERROR", "57014", "canceling statement due to user request")
	})

	t.Run("pg_terminate_backend running statement", func(t *testing.T) {
		c := connect(t)
		observer := connect(t)
		pid := backendPid(t, c)
		errCh := sleepInBackground(c)
		waitForActive(t, observer, pid)
		var terminated bool
		require.NoError(t, observer.QueryRow(ctx, "SELECT pg_terminate_backend($1::int4, 5000)", pid).Scan(&terminated))
		require.True(t, terminated)
		requireError(t, receive(t, errCh), "FATAL", "57P01", "terminating connection due to administrator command")
		var count int64
		require.NoError(t, observer.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE pid = $1", pid).Scan(&count))
		require.Equal(t, int64(0), count)
	})

	t.Run("pg_terminate_backend waits for session teardown", func(t *testing.T) {
		c := connect(t)
		observer := connect(t)
		pid := backendPid(t, c)
		// Delay the target's session cleanup, which pg_terminate_backend must wait for before reporting success
		hook := &connectionClosedDelayHook{connectionID: uint32(pid), delay: 300 * time.Millisecond}
		logger := logrus.StandardLogger()
		originalHooks := logger.ReplaceHooks(make(logrus.LevelHooks))
		originalLevel := logger.GetLevel()
		logger.AddHook(hook)
		logger.SetLevel(logrus.InfoLevel)
		t.Cleanup(func() {
			logger.SetLevel(originalLevel)
			logger.ReplaceHooks(originalHooks)
		})
		var terminated bool
		require.NoError(t, observer.QueryRow(ctx, "SELECT pg_terminate_backend($1::int4, 5000)", pid).Scan(&terminated))
		require.True(t, terminated)
		require.True(t, hook.fired.Load())
		var count int64
		require.NoError(t, observer.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE pid = $1", pid).Scan(&count))
		require.Equal(t, int64(0), count)
	})

	t.Run("pg_terminate_backend while blocked writing results", func(t *testing.T) {
		c := connect(t)
		observer := connect(t)
		pid := backendPid(t, c)
		var ok bool
		require.NoError(t, c.QueryRow(ctx, "SELECT pg_advisory_lock(725)").Scan(&ok))
		require.True(t, ok)
		// The client stops reading after the start of a large result, so the backend blocks writing the rest of it
		rows, err := c.Query(ctx, "SELECT repeat('x', 1000) FROM generate_series(1, 10000000)")
		require.NoError(t, err)
		t.Cleanup(func() { _ = c.PgConn().Conn().Close() })
		_ = rows
		waitForActive(t, observer, pid)
		time.Sleep(500 * time.Millisecond)
		var terminated bool
		require.NoError(t, observer.QueryRow(ctx, "SELECT pg_terminate_backend($1::int4, 5000)", pid).Scan(&terminated))
		require.True(t, terminated)
		var count int64
		require.NoError(t, observer.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE pid = $1", pid).Scan(&count))
		require.Equal(t, int64(0), count)
		// The terminated session's locks were released
		require.NoError(t, observer.QueryRow(ctx, "SELECT pg_try_advisory_lock(725)").Scan(&ok))
		require.True(t, ok)
		require.NoError(t, observer.QueryRow(ctx, "SELECT pg_advisory_unlock(725)").Scan(&ok))
		require.True(t, ok)
	})

	t.Run("pg_terminate_backend idle", func(t *testing.T) {
		c := connect(t)
		observer := connect(t)
		pid := backendPid(t, c)
		var terminated bool
		require.NoError(t, observer.QueryRow(ctx, "SELECT pg_terminate_backend($1::int4, 5000)", pid).Scan(&terminated))
		require.True(t, terminated)
		_, err := c.Exec(ctx, "SELECT 1")
		require.Error(t, err)
		require.True(t, c.IsClosed())
	})

	t.Run("application errors using the termination SQLSTATE", func(t *testing.T) {
		c := connect(t)
		// Only the backend's own termination is reported at most once, so every exception raised with the same
		// SQLSTATE is reported, and the connection remains usable
		for i := 0; i < 2; i++ {
			_, err := c.Exec(ctx, "DO $$ BEGIN RAISE EXCEPTION 'app error' USING ERRCODE = '57P01'; END; $$")
			requireError(t, err, "ERROR", "57P01", "app error")
		}
		var one int32
		require.NoError(t, c.QueryRow(ctx, "SELECT 1").Scan(&one))
		require.Equal(t, int32(1), one)
	})

	t.Run("pg_terminate_backend errors", func(t *testing.T) {
		observer := connect(t)
		var terminated bool
		require.NoError(t, observer.QueryRow(ctx, "SELECT pg_terminate_backend(999999)").Scan(&terminated))
		require.False(t, terminated)
		_, err := observer.Exec(ctx, "SELECT pg_terminate_backend(pg_backend_pid(), -1)")
		requireError(t, err, "ERROR", "22023", `"timeout" must not be negative`)
	})
}

// TestQueryCancellationPermissions verifies that roles may only signal backends that they are allowed to.
func TestQueryCancellationPermissions(t *testing.T) {
	ctx, conn, controller := CreateServer(t, "postgres")
	defer func() {
		conn.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()
	for _, stmt := range []string{
		"CREATE USER alice PASSWORD 'pw'",
		"CREATE USER bob PASSWORD 'pw'",
		"CREATE USER carol PASSWORD 'pw'",
		"GRANT bob TO carol",
	} {
		_, err := conn.Default.Exec(ctx, stmt)
		require.NoError(t, err, stmt)
	}
	connectAs := func(t *testing.T, user string) *pgx.Conn {
		t.Helper()
		config := conn.Default.Config()
		config.User = user
		config.Password = "pw"
		c, err := pgx.ConnectConfig(ctx, config)
		require.NoError(t, err)
		t.Cleanup(func() { _ = c.Close(context.Background()) })
		return c
	}
	pidOf := func(t *testing.T, c *pgx.Conn) int32 {
		t.Helper()
		var pid int32
		require.NoError(t, c.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid))
		return pid
	}
	alice := connectAs(t, "alice")
	bob := connectAs(t, "bob")
	carol := connectAs(t, "carol")
	alice2 := connectAs(t, "alice")
	superPid := pidOf(t, conn.Default)
	bobPid := pidOf(t, bob)
	alice2Pid := pidOf(t, alice2)

	var pgErr *pgconn.PgError
	var ok bool
	_, err := alice.Exec(ctx, "SELECT pg_cancel_backend($1::int4)", superPid)
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "42501", pgErr.Code)
	require.Equal(t, "must be a superuser to cancel superuser query", pgErr.Message)
	_, err = alice.Exec(ctx, "SELECT pg_terminate_backend($1::int4)", superPid)
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "must be a superuser to terminate superuser process", pgErr.Message)
	_, err = alice.Exec(ctx, "SELECT pg_cancel_backend($1::int4)", bobPid)
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "must be a member of the role whose query is being canceled or member of pg_signal_backend", pgErr.Message)
	// The same role, and roles that have the privileges of the backend's role, may signal the backend
	require.NoError(t, alice.QueryRow(ctx, "SELECT pg_cancel_backend($1::int4)", alice2Pid).Scan(&ok))
	require.True(t, ok)
	require.NoError(t, carol.QueryRow(ctx, "SELECT pg_cancel_backend($1::int4)", bobPid).Scan(&ok))
	require.True(t, ok)
	// pg_signal_backend is a built-in role, which may not be recreated or dropped
	_, err = conn.Default.Exec(ctx, "CREATE ROLE pg_signal_backend")
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "42939", pgErr.Code)
	require.Equal(t, `role name "pg_signal_backend" is reserved`, pgErr.Message)
	_, err = conn.Default.Exec(ctx, "CREATE ROLE pg_anything")
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "42939", pgErr.Code)
	_, err = conn.Default.Exec(ctx, "DROP ROLE pg_signal_backend")
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "2BP01", pgErr.Code)
	require.Equal(t, "cannot drop role pg_signal_backend because it is required by the database system", pgErr.Message)
	// A role that may create roles still may not alter a built-in role, such as to log in as it
	_, err = conn.Default.Exec(ctx, "CREATE USER role_admin PASSWORD 'pw' CREATEROLE")
	require.NoError(t, err)
	roleAdmin := connectAs(t, "role_admin")
	_, err = roleAdmin.Exec(ctx, "ALTER ROLE pg_signal_backend LOGIN PASSWORD 'pw'")
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "42501", pgErr.Code)
	require.Equal(t, `permission denied to alter role "pg_signal_backend"`, pgErr.Message)
	_, err = roleAdmin.Exec(ctx, "DROP ROLE pg_signal_backend")
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "2BP01", pgErr.Code)
	// Members of pg_signal_backend may signal any non-superuser backend
	_, err = conn.Default.Exec(ctx, "GRANT pg_signal_backend TO alice")
	require.NoError(t, err)
	require.NoError(t, alice.QueryRow(ctx, "SELECT pg_cancel_backend($1::int4)", bobPid).Scan(&ok))
	require.True(t, ok)
	_, err = alice.Exec(ctx, "SELECT pg_cancel_backend($1::int4)", superPid)
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "must be a superuser to cancel superuser query", pgErr.Message)
	_, err = conn.Default.Exec(ctx, "REVOKE pg_signal_backend FROM alice")
	require.NoError(t, err)
	_, err = alice.Exec(ctx, "SELECT pg_cancel_backend($1::int4)", bobPid)
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "42501", pgErr.Code)
	// A backend is identified by the role that authenticated it, even if another role later takes that role's name
	_, err = conn.Default.Exec(ctx, "CREATE USER reused PASSWORD 'pw'")
	require.NoError(t, err)
	reusedPid := pidOf(t, connectAs(t, "reused"))
	for _, stmt := range []string{"DROP ROLE reused", "CREATE ROLE reused", "GRANT reused TO alice"} {
		_, err = conn.Default.Exec(ctx, stmt)
		require.NoError(t, err, stmt)
	}
	_, err = alice.Exec(ctx, "SELECT pg_cancel_backend($1::int4)", reusedPid)
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "42501", pgErr.Code)
	require.Equal(t, "must be a member of the role whose query is being canceled or member of pg_signal_backend", pgErr.Message)
	_, err = alice.Exec(ctx, "SELECT pg_terminate_backend($1::int4)", reusedPid)
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "must be a member of the role whose process is being terminated or member of pg_signal_backend", pgErr.Message)
	require.NoError(t, conn.Default.QueryRow(ctx, "SELECT pg_cancel_backend($1::int4)", reusedPid).Scan(&ok))
	require.True(t, ok)
	// Superusers may signal any backend
	require.NoError(t, conn.Default.QueryRow(ctx, "SELECT pg_terminate_backend($1::int4, 5000)", bobPid).Scan(&ok))
	require.True(t, ok)
}

// connectionClosedDelayHook delays the logging of a connection's ConnectionClosed message, which occurs during the
// connection's session cleanup.
type connectionClosedDelayHook struct {
	connectionID uint32
	delay        time.Duration
	fired        atomic.Bool
}

var _ logrus.Hook = (*connectionClosedDelayHook)(nil)

// Levels implements the interface logrus.Hook.
func (h *connectionClosedDelayHook) Levels() []logrus.Level {
	return []logrus.Level{logrus.InfoLevel}
}

// Fire implements the interface logrus.Hook.
func (h *connectionClosedDelayHook) Fire(entry *logrus.Entry) error {
	if id, ok := entry.Data[sql.ConnectionIdLogField].(uint32); ok && id == h.connectionID && entry.Message == "ConnectionClosed" {
		h.fired.Store(true)
		time.Sleep(h.delay)
	}
	return nil
}
