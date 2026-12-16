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
	gosql "database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// longQueries run far longer than any test waits for, unless they are canceled.
var longQueries = map[string]string{
	"pg_sleep":        "SELECT pg_sleep(60)",
	"table join":      "SELECT count(*) FROM cancel_t a, cancel_t b, cancel_t c",
	"generate_series": "SELECT count(*) FROM generate_series(1, 100000) a, generate_series(1, 100000) b",
}

const (
	userCancelMessage    = "canceling statement due to user request"
	timeoutCancelMessage = "canceling statement due to statement timeout"
)

// cancellationTestServer starts a server with the table that longQueries uses, and returns a function that opens a new
// connection to it as postgres, with |runtimeParams| sent in the startup packet.
func cancellationTestServer(t *testing.T) (context.Context, func(runtimeParams map[string]string) *pgx.Conn) {
	ctx, conn, controller := CreateServer(t, "postgres")
	t.Cleanup(func() {
		conn.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	})
	for _, statement := range []string{
		"CREATE TABLE cancel_t (v INT PRIMARY KEY)",
		"INSERT INTO cancel_t SELECT * FROM generate_series(1, 2000)",
	} {
		_, err := conn.Exec(ctx, statement)
		require.NoError(t, err)
	}
	port := conn.Default.Config().Port
	return ctx, func(runtimeParams map[string]string) *pgx.Conn {
		cfg, err := pgx.ParseConfig(fmt.Sprintf("postgres://postgres:password@127.0.0.1:%d/postgres", port))
		require.NoError(t, err)
		for name, value := range runtimeParams {
			cfg.RuntimeParams[name] = value
		}
		c, err := pgx.ConnectConfig(ctx, cfg)
		require.NoError(t, err)
		t.Cleanup(func() { _ = c.Close(context.Background()) })
		return c
	}
}

// startQuery runs |query| on |conn| in the background and waits until the server shows it running.
func startQuery(t *testing.T, ctx context.Context, admin, conn *pgx.Conn, query string) <-chan error {
	done := make(chan error, 1)
	go func() {
		_, err := conn.Exec(ctx, query)
		done <- err
	}()
	pid := conn.PgConn().PID()
	require.Eventually(t, func() bool {
		var active int64
		err := admin.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE pid = $1 AND state = 'active'", int32(pid)).Scan(&active)
		return err == nil && active == 1
	}, 10*time.Second, 10*time.Millisecond, "query never started")
	return done
}

// requireCanceled waits for a query started by startQuery to fail with query_canceled and |message|.
func requireCanceled(t *testing.T, done <-chan error, message string) {
	t.Helper()
	select {
	case err := <-done:
		var pgErr *pgconn.PgError
		require.ErrorAs(t, err, &pgErr)
		require.Equal(t, "57014", pgErr.Code)
		require.Equal(t, message, pgErr.Message)
	case <-time.After(10 * time.Second):
		t.Fatal("query was not canceled")
	}
}

// requireQueryError checks that |err| is a Postgres error with the given code and message.
func requireQueryError(t *testing.T, err error, code string, message string) {
	t.Helper()
	var pgErr *pgconn.PgError
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, code, pgErr.Code)
	require.Equal(t, message, pgErr.Message)
}

// sendCancelRequest sends a CancelRequest for |pid| with |secretKey| on a connection of its own.
func sendCancelRequest(t *testing.T, conn *pgx.Conn, pid uint32, secretKey []byte) {
	c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", conn.Config().Port))
	require.NoError(t, err)
	defer c.Close()
	packet := make([]byte, 12, 12+len(secretKey))
	binary.BigEndian.PutUint32(packet[0:4], uint32(12+len(secretKey)))
	binary.BigEndian.PutUint32(packet[4:8], 80877102)
	binary.BigEndian.PutUint32(packet[8:12], pid)
	_, err = c.Write(append(packet, secretKey...))
	require.NoError(t, err)
	// The server closes the connection without replying.
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	n, err := c.Read(make([]byte, 1))
	require.Zero(t, n)
	require.Error(t, err)
}

// TestShutdownClosesStartingConnections verifies that shutting down closes a connection that has not yet sent its
// startup message, since such a connection is not in the session manager, so shutdown does not wait for it.
func TestShutdownClosesStartingConnections(t *testing.T) {
	ctx, conn, controller := CreateServer(t, "postgres")
	c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", conn.Default.Config().Port))
	require.NoError(t, err)
	defer c.Close()
	conn.Close(ctx)
	controller.Stop()
	require.NoError(t, controller.WaitForStop())
	// The connection is closed (or reset, if the server never accepted it) rather than left waiting for a message.
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	n, err := c.Read(make([]byte, 1))
	require.Zero(t, n)
	require.Error(t, err)
	var netErr net.Error
	require.False(t, errors.As(err, &netErr) && netErr.Timeout(), "connection was left open: %v", err)
}

func TestCancelRequest(t *testing.T) {
	ctx, connect := cancellationTestServer(t)
	admin := connect(nil)

	t.Run("BackendKeyData identifies the connection", func(t *testing.T) {
		a, b := connect(nil), connect(nil)
		for _, c := range []*pgx.Conn{a, b} {
			var backendPid int32
			require.NoError(t, c.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&backendPid))
			require.Equal(t, uint32(backendPid), c.PgConn().PID())
			var rows int64
			require.NoError(t, admin.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE pid = $1", backendPid).Scan(&rows))
			require.EqualValues(t, 1, rows)
			require.Len(t, c.PgConn().SecretKey(), 4)
			require.NotEqual(t, []byte{0, 0, 0, 0}, c.PgConn().SecretKey())
		}
		require.NotEqual(t, a.PgConn().PID(), b.PgConn().PID())
		require.NotEqual(t, a.PgConn().SecretKey(), b.PgConn().SecretKey())
	})

	for name, query := range longQueries {
		t.Run("cancels "+name, func(t *testing.T) {
			conn := connect(nil)
			done := startQuery(t, ctx, admin, conn, query)
			start := time.Now()
			require.NoError(t, conn.PgConn().CancelRequest(ctx))
			requireCanceled(t, done, userCancelMessage)
			require.Less(t, time.Since(start), 5*time.Second)
			// The connection is still usable
			var one int32
			require.NoError(t, conn.QueryRow(ctx, "SELECT 1").Scan(&one))
			require.EqualValues(t, 1, one)
		})
	}

	t.Run("cancel aborts the transaction", func(t *testing.T) {
		conn := connect(nil)
		_, err := conn.Exec(ctx, "BEGIN")
		require.NoError(t, err)
		_, err = conn.Exec(ctx, "INSERT INTO cancel_t VALUES (-1)")
		require.NoError(t, err)
		done := startQuery(t, ctx, admin, conn, "SELECT pg_sleep(60)")
		require.NoError(t, conn.PgConn().CancelRequest(ctx))
		requireCanceled(t, done, userCancelMessage)
		_, err = conn.Exec(ctx, "SELECT 1")
		var pgErr *pgconn.PgError
		require.ErrorAs(t, err, &pgErr)
		require.Equal(t, "25P02", pgErr.Code)
		_, err = conn.Exec(ctx, "ROLLBACK")
		require.NoError(t, err)
		var count int64
		require.NoError(t, conn.QueryRow(ctx, "SELECT count(*) FROM cancel_t WHERE v = -1").Scan(&count))
		require.Zero(t, count)
	})

	t.Run("wrong secret key or process ID has no effect", func(t *testing.T) {
		conn := connect(nil)
		pid := conn.PgConn().PID()
		key := conn.PgConn().SecretKey()
		wrongKey := append([]byte{}, key...)
		wrongKey[0] ^= 0xff
		done := make(chan error, 1)
		go func() {
			_, err := conn.Exec(ctx, "SELECT pg_sleep(1.5)")
			done <- err
		}()
		require.Eventually(t, func() bool {
			var active int64
			err := admin.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE pid = $1 AND state = 'active'", int32(pid)).Scan(&active)
			return err == nil && active == 1
		}, 10*time.Second, 10*time.Millisecond)
		sendCancelRequest(t, conn, pid, wrongKey)
		sendCancelRequest(t, conn, pid+1000, key)
		sendCancelRequest(t, conn, pid, key[:2])
		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(10 * time.Second):
			t.Fatal("query did not finish")
		}
	})

	t.Run("cancel of an idle connection has no effect", func(t *testing.T) {
		conn := connect(nil)
		require.NoError(t, conn.PgConn().CancelRequest(ctx))
		var one int32
		require.NoError(t, conn.QueryRow(ctx, "SELECT 1").Scan(&one))
	})

	t.Run("cancel connections are not client connections", func(t *testing.T) {
		var before, after int64
		require.NoError(t, admin.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity").Scan(&before))
		conn := connect(nil)
		sendCancelRequest(t, conn, conn.PgConn().PID()+1000, []byte{1, 2, 3, 4})
		require.NoError(t, admin.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity").Scan(&after))
		require.Equal(t, before+1, after)
	})

	t.Run("lib/pq context deadline", func(t *testing.T) {
		db, err := gosql.Open("postgres", fmt.Sprintf("postgres://postgres:password@127.0.0.1:%d/postgres?sslmode=disable", admin.Config().Port))
		require.NoError(t, err)
		defer db.Close()
		qctx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
		defer cancel()
		start := time.Now()
		_, err = db.ExecContext(qctx, "SELECT pg_sleep(60)")
		require.Error(t, err)
		require.Less(t, time.Since(start), 5*time.Second)
	})
}

func TestStatementTimeout(t *testing.T) {
	ctx, connect := cancellationTestServer(t)
	admin := connect(nil)

	runWithTimeout := func(t *testing.T, conn *pgx.Conn, query string) {
		t.Helper()
		start := time.Now()
		_, err := conn.Exec(ctx, query)
		requireQueryError(t, err, "57014", timeoutCancelMessage)
		require.Less(t, time.Since(start), 5*time.Second)
	}

	for name, query := range longQueries {
		t.Run(name, func(t *testing.T) {
			conn := connect(nil)
			_, err := conn.Exec(ctx, "SET statement_timeout = '200ms'")
			require.NoError(t, err)
			runWithTimeout(t, conn, query)
			var one int32
			require.NoError(t, conn.QueryRow(ctx, "SELECT 1").Scan(&one))
		})
	}

	t.Run("SET LOCAL", func(t *testing.T) {
		conn := connect(nil)
		_, err := conn.Exec(ctx, "BEGIN")
		require.NoError(t, err)
		_, err = conn.Exec(ctx, "SET LOCAL statement_timeout = 200")
		require.NoError(t, err)
		runWithTimeout(t, conn, "SELECT pg_sleep(60)")
		_, err = conn.Exec(ctx, "ROLLBACK")
		require.NoError(t, err)
		// The setting ended with the transaction
		_, err = conn.Exec(ctx, "SELECT pg_sleep(0.3)")
		require.NoError(t, err)
	})

	t.Run("startup parameter", func(t *testing.T) {
		runWithTimeout(t, connect(map[string]string{"statement_timeout": "200"}), "SELECT pg_sleep(60)")
	})

	t.Run("startup options", func(t *testing.T) {
		conn := connect(map[string]string{"options": "-c statement_timeout=200ms"})
		var value string
		require.NoError(t, conn.QueryRow(ctx, "SHOW statement_timeout").Scan(&value))
		require.Equal(t, "200ms", value)
		runWithTimeout(t, conn, "SELECT pg_sleep(60)")
		conn = connect(map[string]string{"options": "--statement-timeout=200"})
		runWithTimeout(t, conn, "SELECT pg_sleep(60)")
	})

	t.Run("ALTER ROLE SET", func(t *testing.T) {
		for _, statement := range []string{
			"CREATE ROLE timeout_user LOGIN PASSWORD 'pw'",
			"GRANT USAGE ON SCHEMA public TO timeout_user",
			"ALTER ROLE timeout_user SET statement_timeout = '200ms'",
		} {
			_, err := admin.Exec(ctx, statement)
			require.NoError(t, err)
		}
		conn, err := pgx.Connect(ctx, fmt.Sprintf("postgres://timeout_user:pw@127.0.0.1:%d/postgres", admin.Config().Port))
		require.NoError(t, err)
		defer conn.Close(ctx)
		runWithTimeout(t, conn, "SELECT pg_sleep(60)")
	})
}

func TestStartupOptionSettings(t *testing.T) {
	ctx, connect := cancellationTestServer(t)
	for options, expected := range map[string]string{
		"-c statement_timeout=1234":                           "1234ms",
		"-cstatement_timeout=1235":                            "1235ms",
		"--statement_timeout=1236 -c other=x":                 "1236ms",
		`-c\ statement_timeout=1237`:                          "0",
		"-B 100 -c statement_timeout=1238 -c foo=bar":         "1238ms",
		"  -c   statement_timeout=1239  ":                     "1239ms",
		"-c statement_timeout=1240 -c statement_timeout=1241": "1241ms",
	} {
		t.Run(options, func(t *testing.T) {
			conn := connect(map[string]string{"options": options})
			var value string
			require.NoError(t, conn.QueryRow(ctx, "SHOW statement_timeout").Scan(&value))
			require.Equal(t, expected, value)
		})
	}
}
