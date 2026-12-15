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
	"crypto/rand"
	"encoding/hex"
	goerrors "errors"
	"fmt"
	"runtime/debug"

	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/sirupsen/logrus"

	"github.com/dolthub/doltgresql/postgres/parser/pgcode"
)

// recoveredPanic is a panic recovered on one of a query's goroutines and returned as an error. Its message has no
// stack trace; PanicStack returns the stack for the server log.
type recoveredPanic struct {
	value any
	stack []byte
}

// newRecoveredPanic returns a recoveredPanic for |value|. Call it from the deferred function that recovered |value|,
// so that the stack includes the panic site.
func newRecoveredPanic(value any) *recoveredPanic {
	if p, ok := value.(*recoveredPanic); ok {
		return p
	}
	return &recoveredPanic{value: value, stack: panicStack(value)}
}

func (p *recoveredPanic) Error() string {
	return fmt.Sprintf("panic recovered: %v", p.value)
}

// PanicStack implements panicError.
func (p *recoveredPanic) PanicStack() []byte {
	return p.stack
}

// panicError is a panic recovered on another goroutine and carried as an error, such as recoveredPanic or
// go-mysql-server's errguard.PanicError. PanicStack returns the stack of the original panic.
type panicError interface {
	error
	PanicStack() []byte
}

// panicStack returns the stack of the panic |x|. Call it from the deferred function that recovered |x|, while the
// panicking frames are still on the stack.
func panicStack(x any) []byte {
	if p, ok := x.(panicError); ok {
		return p.PanicStack()
	}
	return debug.Stack()
}

// raisePanicError panics with the panicError in |err|'s chain, if there is one. Errors are reported on the
// connection's goroutine, so a panic recovered on one of a query's goroutines ends the connection like a panic that
// escaped there.
func raisePanicError(err error) {
	var p panicError
	if goerrors.As(err, &p) {
		panic(p)
	}
}

// handlePanic logs |x|, a panic that escaped while serving this connection, with its stack under a new reference id.
// If |sendError| is set, it sends the client a FATAL error that names the reference; the panic message and stack go
// only to the server log. The caller closes the connection, since the session's state can't be trusted after a panic.
func (h *ConnectionHandler) handlePanic(x any, sendError bool) {
	ref := newPanicReference()
	logrus.Errorf("connection %d: recovered panic (ref %s): %v\n%s", h.mysqlConn.ConnectionID, ref, x, panicStack(x))
	if !sendError {
		return
	}
	// The connection may be broken, which is often why it panicked.
	defer func() {
		if y := recover(); y != nil {
			logrus.Errorf("connection %d: could not send the error for panic ref %s: %v", h.mysqlConn.ConnectionID, ref, y)
		}
	}()
	if err := h.send(&pgproto3.ErrorResponse{
		Severity: string(ErrorResponseSeverity_Fatal),
		Code:     pgcode.Internal.String(),
		Message:  fmt.Sprintf("internal error, see the server log (ref %s)", ref),
	}); err != nil {
		logrus.Errorf("connection %d: could not send the error for panic ref %s: %v", h.mysqlConn.ConnectionID, ref, err)
	}
}

// newPanicReference returns a random id that ties the error a client gets for a panic to the panic's entry in the
// server log.
func newPanicReference() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "unavailable"
	}
	return hex.EncodeToString(b[:])
}
