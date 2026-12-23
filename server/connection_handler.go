// Copyright 2023 Dolthub, Inc.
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
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
	"sync/atomic"

	"github.com/cockroachdb/errors"
	"github.com/dolthub/dolt/go/libraries/doltcore/sqlserver"
	"github.com/dolthub/go-mysql-server/server"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/vitess/go/mysql"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/mitchellh/go-ps"
	"github.com/sirupsen/logrus"

	psql "github.com/dolthub/doltgresql/postgres/parser/parser/sql"
	"github.com/dolthub/doltgresql/postgres/parser/pgcode"
	"github.com/dolthub/doltgresql/server/ast"
	"github.com/dolthub/doltgresql/server/backends"
)

// ConnectionHandler is responsible for the entire lifecycle of a user connection: receiving messages they send,
// executing queries, sending the correct messages in return, and terminating the connection when appropriate.
type ConnectionHandler struct {
	mysqlConn       *mysql.Conn
	doltgresHandler *DoltgresHandler
	backend         *pgproto3.Backend
	state           connectionState
	convertOptions  ast.ConvertOptions
	// commandSession is the session on which this connection has a command open, or nil. See beginCommand.
	commandSession sql.Session
	// requireSecureTransport rejects the connection at startup unless it has negotiated TLS or is a Unix socket.
	requireSecureTransport bool
	// tlsActive is set once the connection has been upgraded to TLS through an SSLRequest.
	tlsActive bool
	// tlsConfig is used to upgrade the connection if the client sends an SSLRequest. If nil, SSL is refused.
	tlsConfig *tls.Config
	// pgBackend tracks this connection for cancellation and termination. It is nil until startup has completed.
	pgBackend *backends.Backend
	// sentTermination is whether the client has been sent the error that reports the connection's termination.
	sentTermination bool
	// admit, if set, adds the connection to the session manager by calling its argument, unless the server has begun
	// shutting down. It returns whether the connection was added.
	admit func(addConn func()) bool
}

// messageAction describes the connection-loop action after handling one frontend message.
type messageAction byte

const (
	continueMessages messageAction = iota
	sendReadyForQuery
	closeConnection
)

// messageResult tells the connection loop how to proceed after handling one frontend message.
type messageResult struct {
	action messageAction
	err    error
}

// continueResult returns a successful result that keeps reading frontend messages.
func continueResult() messageResult {
	return messageResult{action: continueMessages}
}

// readyResult returns a result that completes the current frontend operation.
func readyResult(err error) messageResult {
	return messageResult{action: sendReadyForQuery, err: err}
}

// closeResult returns a result that closes the connection.
func closeResult() messageResult {
	return messageResult{action: closeConnection}
}

// Set this env var to disable panic handling in the connection, which is useful when debugging a panic
const disablePanicHandlingEnvVar = "DOLT_PGSQL_PANIC"

// HandlePanics determines whether panics should be handled in the connection handler. See |disablePanicHandlingEnvVar|.
var HandlePanics = true

func init() {
	if _, ok := os.LookupEnv(disablePanicHandlingEnvVar); ok {
		HandlePanics = false
	} else if hasDebuggerAncestor(os.Getppid(), ps.FindProcess) {
		// Panics are not caught automatically when a Go debugger is attached.
		HandlePanics = false
	}
}

// hasDebuggerAncestor returns whether the process |pid|, or any of its ancestors, is the Go debugger.
func hasDebuggerAncestor(pid int, findProcess func(pid int) (ps.Process, error)) bool {
	// Windows reuses pids without updating the parent pid of orphaned processes, so the ancestry can contain a cycle.
	visited := make(map[int]struct{})
	for pid != 0 {
		if _, ok := visited[pid]; ok {
			return false
		}
		visited[pid] = struct{}{}

		p, err := findProcess(pid)
		if err != nil || p == nil {
			return false
		}
		if strings.HasPrefix(p.Executable(), "dlv") {
			return true
		}
		pid = p.PPid()
	}
	return false
}

// NewConnectionHandler returns a new ConnectionHandler for the connection provided
func NewConnectionHandler(conn net.Conn, handler mysql.Handler, sel server.ServerEventListener, tlsConfig *tls.Config) *ConnectionHandler {
	mysqlConn := &mysql.Conn{
		Conn:        conn,
		PrepareData: make(map[uint32]*mysql.PrepareData),
	}
	mysqlConn.ConnectionID = atomic.AddUint32(&connectionIDCounter, 1)

	// TODO: possibly should define engine and session manager ourselves
	//  instead of depending on the GetRunningServer method.
	server := sqlserver.GetRunningServer()
	convertOptions := ast.ConvertOptions{}
	if postgresParser, ok := server.Engine.Parser.(*psql.PostgresParser); ok {
		convertOptions = postgresParser.ConvertOptions()
	}
	convertOptions.SystemVariables = server.Engine.Variables().System
	doltgresHandler := &DoltgresHandler{
		e:                 server.Engine,
		sm:                server.SessionManager(),
		readTimeout:       0,     // cfg.ConnReadTimeout,
		encodeLoggedQuery: false, // cfg.EncodeLoggedQuery,
		pgTypeMap:         pgtype.NewMap(),
	}
	if sel != nil {
		doltgresHandler.sel = sel
	}

	return &ConnectionHandler{
		mysqlConn:       mysqlConn,
		doltgresHandler: doltgresHandler,
		backend:         pgproto3.NewBackend(conn, conn),
		state:           newConnectionState(),
		convertOptions:  convertOptions,
		tlsConfig:       tlsConfig,
	}
}

// HandleConnection handles a connection's session, reading messages, executing queries, and sending responses.
// Expected to run in a goroutine per connection.
func (h *ConnectionHandler) HandleConnection() {
	var returnErr error
	// The backend is unregistered last, as unregistering signals that the connection is gone, so every other part of
	// the teardown (including the session cleanup and closing the socket) must have already finished. Deferred
	// functions run in reverse order, so this must be deferred first.
	defer func() {
		if h.pgBackend != nil {
			h.pgBackend.Unregister()
		}
	}()
	defer func() {
		if err := h.Conn().Close(); err != nil {
			fmt.Printf("Failed to properly close connection:\n%v\n", err)
		}
	}()
	// A panic here comes from connection setup or teardown; one from startup or a message is recovered below. Both
	// run before the connection is closed, so the client can be sent its error.
	panicked := false
	if HandlePanics {
		defer func() {
			if r := recover(); r != nil {
				h.handlePanic(r, !panicked)
			}
			if returnErr != nil {
				fmt.Println(returnErr.Error())
			}
		}()
	}
	startupMessage, err := h.receiveStartupMessage()
	if err != nil || startupMessage == nil {
		returnErr = err
		return
	}
	if cancelRequest, ok := startupMessage.(*pgproto3.CancelRequest); ok {
		// A CancelRequest arrives on a connection of its own, which is closed without a reply. It is not a client
		// connection, so it is never added to the session manager.
		backends.HandleCancelRequest(cancelRequest.ProcessID, cancelRequest.SecretKey)
		return
	}

	if !h.newConnection() {
		_ = h.send(&pgproto3.ErrorResponse{
			Severity: string(ErrorResponseSeverity_Fatal),
			Code:     pgcode.CannotConnectNow.String(),
			Message:  "the database system is shutting down",
		})
		return
	}
	defer func() {
		h.doltgresHandler.ConnectionClosed(h.mysqlConn)
	}()
	if HandlePanics {
		defer func() {
			if r := recover(); r != nil {
				panicked = true
				h.handlePanic(r, true)
			}
		}()
	}

	if proceed, err := h.handleStartup(startupMessage); err != nil || !proceed {
		returnErr = err
		return
	}

	// Main session loop: read messages one at a time off the connection until we receive a |Terminate| message, in
	// which case we hang up, or the connection is closed by the client, which generates an io.EOF from the connection.
	for {
		stop, err := h.receiveMessage()
		if err != nil {
			returnErr = err
			break
		}

		if stop {
			break
		}
	}
}

// newConnection adds the connection to the session manager, unless the server has begun shutting down. Returns whether
// the connection was added.
func (h *ConnectionHandler) newConnection() bool {
	addConn := func() {
		h.doltgresHandler.NewConnection(h.mysqlConn)
	}
	if h.admit == nil {
		addConn()
		return true
	}
	return h.admit(addConn)
}

// Conn returns the underlying net.Conn for this connection.
func (h *ConnectionHandler) Conn() net.Conn {
	return h.mysqlConn.Conn
}

// receiveMessage reads a single message off the connection and processes it, returning an error if no message could be
// received from the connection. Otherwise, (a message is received successfully), the message is processed and any
// error is handled appropriately. The return value indicates whether the connection should be closed.
func (h *ConnectionHandler) receiveMessage() (stop bool, err error) {
	result := continueResult()
	// The message's command begins once the message is received. It is deferred first so that it ends only after the
	// panic handler below, whose error handling may access the session, has finished.
	defer h.endCommand()
	// A panic that escapes a message ends the connection: the session's state can't be trusted afterwards.
	if HandlePanics {
		defer func() {
			if r := recover(); r != nil {
				h.handlePanic(r, true)
				stop, err = true, nil
			}
		}()
	}

	msg, err := h.backend.Receive()
	if err != nil {
		if h.terminated() {
			h.sendTermination()
			return true, nil
		}
		return false, errors.Errorf("error receiving message: %w", err)
	}

	if m, ok := msg.(json.Marshaler); ok && logrus.IsLevelEnabled(logrus.DebugLevel) {
		msgInfo, err := m.MarshalJSON()
		if err != nil {
			return false, err
		}
		logrus.Debugf("Received message: %s", string(msgInfo))
	} else {
		logrus.Debugf("Received message: %t", msg)
	}

	if err = h.beginCommand(); err != nil {
		return false, err
	}
	result = h.handleMessage(msg)
	if result.err != nil {
		h.handleMessageError(result.err)
	} else if result.action == sendReadyForQuery {
		h.endOfMessages(nil)
	}
	if h.terminated() {
		h.sendTermination()
		return true, nil
	}

	return result.action == closeConnection, nil
}

// terminated returns whether this connection has been terminated by pg_terminate_backend.
func (h *ConnectionHandler) terminated() bool {
	return h.pgBackend != nil && h.pgBackend.Terminated()
}

// sendTermination sends the error that reports the connection's termination, unless it has already been sent.
func (h *ConnectionHandler) sendTermination() {
	if h.sentTermination {
		return
	}
	h.sentTermination = true
	// The connection's write deadline may have already passed while sending the terminated statement's results, so
	// this message receives its own bounded write.
	backends.BoundWrites(h.Conn())
	_ = h.send(&pgproto3.ErrorResponse{
		Severity: backends.ErrAdminShutdown.Severity,
		Code:     backends.ErrAdminShutdown.Code,
		Message:  backends.ErrAdminShutdown.Message,
	})
}

// handleMessage routes a frontend message according to the exclusive mode that owns the connection.
func (h *ConnectionHandler) handleMessage(msg pgproto3.Message) messageResult {
	if _, ok := msg.(*pgproto3.Terminate); ok {
		return closeResult()
	}

	switch h.state.mode {
	case copyInConnectionMode:
		if h.state.activeCopyFrom == nil {
			h.state.beginCloseConnectionMode()
			return messageResult{action: closeConnection, err: errors.New("COPY mode has no active operation")}
		}
		return h.handleCopyInMessage(h.state.activeCopyFrom, msg)
	case closingConnectionMode:
		return closeResult()
	case discardUntilSyncConnectionMode:
		if _, ok := msg.(*pgproto3.Sync); ok {
			h.state.finishExtendedQueryMode()
			return readyResult(h.commitImplicitTransaction())
		}
		return continueResult()
	case readyConnectionMode, extendedQueryConnectionMode:
		return h.handleNormalMessage(msg)
	default:
		h.state.beginCloseConnectionMode()
		return messageResult{action: closeConnection, err: errors.New("invalid connection mode")}
	}
}

// handleNormalMessage handles messages outside COPY and extended-protocol error recovery.
func (h *ConnectionHandler) handleNormalMessage(msg pgproto3.Message) messageResult {
	switch message := msg.(type) {
	case *pgproto3.Sync:
		// Sync closes an implicit transaction block, committing it. An explicit transaction block (opened with
		// BEGIN) is not affected by Sync, and remains open.
		h.state.finishExtendedQueryMode()
		return readyResult(h.commitImplicitTransaction())
	case *pgproto3.Flush:
		// We don't buffer output, so Flush is a no-op
		return continueResult()
	case *pgproto3.Query:
		endOfMessages, err := h.handleQuery(message)
		return messageResultForCompletion(endOfMessages, err)
	case *pgproto3.Parse:
		h.state.beginExtendedQueryMode()
		return messageResult{err: h.handleParse(message)}
	case *pgproto3.Describe:
		h.state.beginExtendedQueryMode()
		return messageResult{err: h.handleDescribe(message)}
	case *pgproto3.Bind:
		h.state.beginExtendedQueryMode()
		return messageResult{err: h.handleBind(message)}
	case *pgproto3.Execute:
		h.state.beginExtendedQueryMode()
		return messageResult{err: h.handleExecute(message)}
	case *pgproto3.Close:
		h.state.beginExtendedQueryMode()
		return messageResult{err: h.handleClose(message)}
	case *pgproto3.CopyData:
		// PostgreSQL drops COPY messages that arrive after COPY has already failed and left copy-in mode.
		return continueResult()
	case *pgproto3.CopyDone:
		return continueResult()
	case *pgproto3.CopyFail:
		return continueResult()
	default:
		return readyResult(errors.Errorf(`unhandled message "%t"`, message))
	}
}

// messageResultForCompletion converts legacy statement completion into a connection-loop action.
func messageResultForCompletion(complete bool, err error) messageResult {
	if complete {
		return readyResult(err)
	}
	return messageResult{err: err}
}

// Send sends the given message over the connection.
func (h *ConnectionHandler) send(message pgproto3.BackendMessage) error {
	h.backend.Send(message)
	return h.backend.Flush()
}

// setConn replaces the underlying connection and rebuilds the protocol backend around it.
func (h *ConnectionHandler) setConn(conn net.Conn) {
	h.mysqlConn.Conn = conn
	h.backend = pgproto3.NewBackend(conn, conn)
}
