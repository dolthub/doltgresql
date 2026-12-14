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

// Package backends tracks the server's authenticated client connections, which Postgres calls backends, so that a
// connection's running query can be canceled from another connection: by a CancelRequest, which identifies the backend
// by the process ID and secret key sent in BackendKeyData, or by pg_cancel_backend and pg_terminate_backend. It also
// records each backend's authenticated role, which decides who may see and signal it.
package backends

import (
	"crypto/rand"
	"crypto/subtle"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dolthub/go-mysql-server/sql"

	"github.com/dolthub/doltgresql/server/auth"
)

// Backend is one authenticated client connection.
type Backend struct {
	pid         uint32
	secretKey   [4]byte
	role        auth.RoleID
	processList sql.ProcessList
	conn        net.Conn
	terminating atomic.Bool
}

// registry holds every registered Backend by process ID. Process IDs are connection IDs, which are unique for the
// life of the process.
var registry = struct {
	sync.RWMutex
	backends map[uint32]*Backend
}{backends: make(map[uint32]*Backend)}

// Register adds the connection with ID |pid|, authenticated as |role|, with a new random secret key. Canceling the
// backend kills its query in |processList|, and terminating it also interrupts reads from |conn|. The caller must
// Unregister the backend when the connection closes.
func Register(pid uint32, role auth.RoleID, processList sql.ProcessList, conn net.Conn) (*Backend, error) {
	b := &Backend{
		pid:         pid,
		role:        role,
		processList: processList,
		conn:        conn,
	}
	if _, err := rand.Read(b.secretKey[:]); err != nil {
		return nil, err
	}
	registry.Lock()
	defer registry.Unlock()
	registry.backends[pid] = b
	return b, nil
}

// Unregister removes the backend from the registry.
func (b *Backend) Unregister() {
	registry.Lock()
	defer registry.Unlock()
	if registry.backends[b.pid] == b {
		delete(registry.backends, b.pid)
	}
}

// Lookup returns the backend with the given process ID.
func Lookup(pid uint32) (*Backend, bool) {
	registry.RLock()
	defer registry.RUnlock()
	b, ok := registry.backends[pid]
	return b, ok
}

// HandleCancelRequest cancels the running query of the backend with the given process ID, if |secretKey| is that
// backend's secret key. As in Postgres, the sender learns nothing about whether the request matched a backend.
func HandleCancelRequest(pid uint32, secretKey []byte) {
	b, ok := Lookup(pid)
	if ok && subtle.ConstantTimeCompare(b.secretKey[:], secretKey) == 1 {
		b.Cancel()
	}
}

// PID returns the backend's process ID, which is its connection ID.
func (b *Backend) PID() uint32 {
	return b.pid
}

// SecretKey returns the key that a CancelRequest for this backend must present.
func (b *Backend) SecretKey() []byte {
	return b.secretKey[:]
}

// Cancel cancels the backend's running query, if it has one.
func (b *Backend) Cancel() {
	b.processList.Kill(b.pid)
}

// Role returns the role that the backend authenticated as. As in Postgres, SET ROLE and SET SESSION AUTHORIZATION do
// not change it.
func (b *Backend) Role() auth.RoleID {
	return b.role
}

// Terminate cancels the backend's running query and makes the connection close: a connection waiting for its next
// message stops waiting. The connection's own goroutine reports the termination to its client and closes it.
func (b *Backend) Terminate() {
	b.terminating.Store(true)
	b.processList.Kill(b.pid)
	_ = b.conn.SetReadDeadline(time.Now())
}

// Terminating returns whether Terminate has been called.
func (b *Backend) Terminating() bool {
	return b.terminating.Load()
}
