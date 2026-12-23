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

// Package backends tracks the server's client connections ("backends" in Postgres terms), so that a running statement
// can be canceled and a connection can be terminated from outside the goroutine that is serving it. This supports the
// protocol's CancelRequest, statement_timeout, pg_cancel_backend, and pg_terminate_backend.
package backends

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/dolthub/doltgresql/core/sessionstate"
)

var (
	// ErrQueryCanceled is the error for a statement canceled by a CancelRequest or by pg_cancel_backend.
	ErrQueryCanceled = &pgconn.PgError{Severity: "ERROR", Code: "57014", Message: "canceling statement due to user request"}
	// ErrStatementTimeout is the error for a statement that ran longer than statement_timeout.
	ErrStatementTimeout = &pgconn.PgError{Severity: "ERROR", Code: "57014", Message: "canceling statement due to statement timeout"}
	// ErrAdminShutdown is the error for a connection terminated by pg_terminate_backend.
	ErrAdminShutdown = &pgconn.PgError{Severity: "FATAL", Code: "57P01", Message: "terminating connection due to administrator command"}
)

// Backend is a single client connection.
type Backend struct {
	id         uint32
	secretKey  []byte
	roleID     sessionstate.RoleID
	conn       net.Conn
	mu         sync.Mutex
	cancel     context.CancelCauseFunc
	terminated atomic.Bool
	done       chan struct{}
	closeOnce  sync.Once
}

var (
	registryMu sync.RWMutex
	registry   = make(map[uint32]*Backend)
)

// Register adds a backend for the connection with the given ID, which is also its process ID as seen by clients, and
// the ID of the role that authenticated the connection. The returned backend must be unregistered once the connection
// closes.
func Register(id uint32, roleID sessionstate.RoleID, conn net.Conn) (*Backend, error) {
	secretKey := make([]byte, 4)
	if _, err := rand.Read(secretKey); err != nil {
		return nil, err
	}
	b := &Backend{
		id:        id,
		secretKey: secretKey,
		roleID:    roleID,
		conn:      conn,
		done:      make(chan struct{}),
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	registry[id] = b
	return b, nil
}

// Get returns the backend with the given process ID.
func Get(id uint32) (*Backend, bool) {
	registryMu.RLock()
	defer registryMu.RUnlock()
	b, ok := registry[id]
	return b, ok
}

// HandleCancelRequest cancels the running statement of the backend identified by the process ID and secret key from a
// CancelRequest message. As in Postgres, a request that does not match a backend is silently ignored.
func HandleCancelRequest(id uint32, secretKey []byte) {
	b, ok := Get(id)
	if !ok || subtle.ConstantTimeCompare(b.secretKey, secretKey) != 1 {
		return
	}
	b.Cancel(ErrQueryCanceled)
}

// Unregister removes the backend, which signals anyone waiting for it to terminate.
func (b *Backend) Unregister() {
	registryMu.Lock()
	if registry[b.id] == b {
		delete(registry, b.id)
	}
	registryMu.Unlock()
	b.closeOnce.Do(func() { close(b.done) })
}

// ID returns the backend's process ID.
func (b *Backend) ID() uint32 {
	return b.id
}

// RemoteAddr returns the address of the backend's client.
func (b *Backend) RemoteAddr() net.Addr {
	return b.conn.RemoteAddr()
}

// SecretKey returns the key that a client must supply in a CancelRequest for this backend.
func (b *Backend) SecretKey() []byte {
	return b.secretKey
}

// RoleID returns the ID of the role that authenticated the connection. Unlike the role's name, the ID always refers to
// that role, even if the role is renamed or dropped and its name is reused.
func (b *Backend) RoleID() sessionstate.RoleID {
	return b.roleID
}

// Done returns a channel that is closed once the backend has been unregistered.
func (b *Backend) Done() <-chan struct{} {
	return b.done
}

// Terminated returns whether the backend has been asked to terminate.
func (b *Backend) Terminated() bool {
	return b.terminated.Load()
}

// BeginStatement returns a context for a statement, which is canceled when the statement is canceled, the backend is
// terminated, or |timeout| elapses (if positive). The returned function must be called once the statement completes.
// The cause of the context's cancellation (see context.Cause) is one of the errors defined in this package. The
// backend may be nil, in which case only the timeout applies.
func (b *Backend) BeginStatement(ctx context.Context, timeout time.Duration) (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	end := func() { cancel(nil) }
	if timeout > 0 {
		var cancelTimeout context.CancelFunc
		ctx, cancelTimeout = context.WithTimeoutCause(ctx, timeout, ErrStatementTimeout)
		end = func() {
			cancelTimeout()
			cancel(nil)
		}
	}
	if b == nil {
		return ctx, end
	}
	b.mu.Lock()
	b.cancel = cancel
	b.mu.Unlock()
	if b.Terminated() {
		cancel(ErrAdminShutdown)
	}
	return ctx, func() {
		b.mu.Lock()
		b.cancel = nil
		b.mu.Unlock()
		end()
	}
}

// Cancel cancels the backend's running statement, if there is one, with the given cause.
func (b *Backend) Cancel(cause error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cancel != nil {
		b.cancel(cause)
	}
}

// Terminate cancels the backend's running statement and causes the backend to close its connection.
func (b *Backend) Terminate() {
	b.terminated.Store(true)
	b.Cancel(ErrAdminShutdown)
	// Interrupt an idle connection that is waiting for its next message, so that it notices the termination.
	_ = b.conn.SetReadDeadline(time.Now())
	// A statement's context does not interrupt a write to the client, so a backend whose client has stopped reading
	// could otherwise remain blocked while sending results, holding its session's locks. Writes are bounded rather
	// than interrupted immediately so that a client that is still reading receives the rest of the response along
	// with the reason for the termination.
	BoundWrites(b.conn)
}

// TerminationWriteTimeout is how long a write to the client of a terminated backend may take before it fails.
const TerminationWriteTimeout = time.Second

// BoundWrites causes writes to the given connection that do not complete within TerminationWriteTimeout to fail,
// including a write that is already in progress.
func BoundWrites(conn net.Conn) {
	_ = conn.SetWriteDeadline(time.Now().Add(TerminationWriteTimeout))
}

// StatementError returns the error that a statement should report given the error |err| that it failed with and its
// context. If the context was canceled by this package, then the cause of the cancellation is returned, as the
// statement's own error is generally just a generic context error.
func StatementError(ctx context.Context, err error) error {
	if err == nil || ctx.Err() == nil {
		return err
	}
	if pgErr, ok := context.Cause(ctx).(*pgconn.PgError); ok {
		return pgErr
	}
	return err
}
