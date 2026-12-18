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
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"strings"

	"github.com/cockroachdb/errors"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/vitess/go/vt/sqlparser"
	"github.com/jackc/pgx/v5/pgproto3"

	"github.com/dolthub/doltgresql/core"
	psql "github.com/dolthub/doltgresql/postgres/parser/parser/sql"
	"github.com/dolthub/doltgresql/postgres/parser/pgcode"
	"github.com/dolthub/doltgresql/server/auth"
	"github.com/dolthub/doltgresql/server/backends"
	"github.com/dolthub/doltgresql/server/settings"
)

// These are the protocol version numbers carried by SSLRequest and GSSEncRequest, which Postgres reports in the error
// for an encryption request that it does not accept.
const (
	sslRequestCode    = 1234<<16 | 5679
	gssEncRequestCode = 1234<<16 | 5680
)

// receiveStartupMessage negotiates SSL and GSS encryption, and returns the first startup message that is not a request
// for encryption. Returns nil if the client closed the connection. Matching Postgres, each request may be made at most
// once, and once either one establishes encryption, neither may follow. A rejected request marks only its own kind as
// done, since clients may negotiate in either order. Once set, neither flag is cleared, so a client cannot keep
// negotiating indefinitely before authenticating.
func (h *ConnectionHandler) receiveStartupMessage() (pgproto3.FrontendMessage, error) {
	sslDone, gssDone := false, false
	for {
		startupMessage, err := h.backend.ReceiveStartupMessage()
		if err == io.EOF {
			return nil, nil
		} else if err != nil {
			return nil, errors.Errorf("error receiving startup message: %w", err)
		}
		switch startupMessage.(type) {
		case *pgproto3.SSLRequest:
			if sslDone {
				return nil, h.rejectEncryptionRequest(sslRequestCode)
			}
			performSSL := []byte("N")
			if h.tlsConfig != nil {
				performSSL = []byte("S")
			}
			if _, err = h.Conn().Write(performSSL); err != nil {
				return nil, errors.Errorf("error sending SSL request: %w", err)
			}
			if h.tlsConfig != nil {
				h.setConn(tls.Server(h.Conn(), h.tlsConfig))
				h.tlsActive = true
			}
			// An SSLRequest may not follow, and once TLS is established neither may a GSSEncRequest.
			sslDone, gssDone = true, gssDone || h.tlsConfig != nil
		case *pgproto3.GSSEncRequest:
			if gssDone {
				return nil, h.rejectEncryptionRequest(gssEncRequestCode)
			}
			if _, err = h.Conn().Write([]byte("N")); err != nil {
				return nil, errors.Errorf("error sending response to GSS Enc Request: %w", err)
			}
			// GSS encryption is never accepted, so an SSLRequest may follow unless one was already made.
			gssDone = true
		default:
			return startupMessage, nil
		}
	}
}

// handleStartup handles the startup routine that follows encryption negotiation, including authentication. Returns
// false if the connection has been terminated, or if we should not proceed with the message loop.
func (h *ConnectionHandler) handleStartup(startupMessage pgproto3.FrontendMessage) (bool, error) {
	var err error
	switch sm := startupMessage.(type) {
	case *pgproto3.StartupMessage:
		if h.requireSecureTransport && !h.tlsActive && h.Conn().RemoteAddr().Network() != "unix" {
			return false, h.rejectInsecureStartup(sm)
		}
		if err = h.handleAuthentication(sm); err != nil {
			return false, err
		}
		// The first SQL can run during startup parameter selection. Install the
		// authenticated identity before that path creates or executes a plan.
		if err = h.doltgresHandler.sm.NewSession(context.Background(), h.mysqlConn); err != nil {
			return false, err
		}
		if err = h.beginCommand(); err != nil {
			return false, err
		}
		defer h.endCommand()
		if err = auth.InitializeSessionIdentity(h.doltgresHandler.sm.GetSession(h.mysqlConn), h.mysqlConn.User); err != nil {
			return false, err
		}
		// The process list shows "unauthenticated user" until the connection is marked ready.
		if err = h.doltgresHandler.sm.ConnReady(context.Background(), h.mysqlConn); err != nil {
			return false, err
		}
		if err = h.sendClientStartupMessages(); err != nil {
			return false, err
		}
		if err = h.chooseInitialParameters(sm); err != nil {
			// Report invalid startup parameters explicitly; otherwise the client sees only an
			// unexpected EOF when the connection closes.
			_ = h.send(&pgproto3.ErrorResponse{
				Severity: string(ErrorResponseSeverity_Fatal),
				Code:     "22023", // invalid_parameter_value
				Message:  err.Error(),
				Routine:  "InitPostgres",
			})
			return false, err
		}
		return true, h.send(&pgproto3.ReadyForQuery{TxStatus: byte(ReadyForQueryTransactionIndicator_Idle)})
	default:
		return false, errors.Errorf("terminating connection: unexpected start message: %#v", startupMessage)
	}
}

// rejectInsecureStartup sends the error that Postgres sends when no pg_hba.conf entry allows a connection without
// encryption, and returns an error so that the connection is closed. This happens before authentication, so the
// client is never sent an authentication request over the unencrypted connection.
func (h *ConnectionHandler) rejectInsecureStartup(startupMessage *pgproto3.StartupMessage) error {
	host, _, _ := net.SplitHostPort(h.Conn().RemoteAddr().String())
	user := startupMessage.Parameters["user"]
	db := startupMessage.Parameters["database"]
	if len(db) == 0 {
		db = user
	}
	_ = h.send(&pgproto3.ErrorResponse{
		Severity: string(ErrorResponseSeverity_Fatal),
		Code:     "28000", // invalid_authorization_specification
		Message:  fmt.Sprintf(`no pg_hba.conf entry for host "%s", user "%s", database "%s", no encryption`, host, user, db),
		Routine:  "ClientAuthentication",
	})
	return errors.Errorf("rejected connection from %s without TLS: listener.require_secure_transport is enabled", host)
}

// rejectEncryptionRequest sends the error that Postgres returns for an encryption request that it does not accept.
// Postgres does not treat such a request specially, and instead rejects it as a startup message whose protocol version
// is unsupported. Returns the error that terminates the connection.
func (h *ConnectionHandler) rejectEncryptionRequest(code uint32) error {
	_ = h.send(&pgproto3.ErrorResponse{
		Severity: string(ErrorResponseSeverity_Fatal),
		Code:     "0A000", // feature_not_supported
		Message:  fmt.Sprintf("unsupported frontend protocol %d.%d: server supports 3.0 to 3.0", code>>16, code&0xFFFF),
		Routine:  "ProcessStartupPacket",
	})
	return errors.Errorf("terminating connection: received an encryption request (protocol %d.%d) that cannot be accepted", code>>16, code&0xFFFF)
}

// sendClientStartupMessages sends introductory messages to the client and returns any error.
func (h *ConnectionHandler) sendClientStartupMessages() error {
	for _, status := range []*pgproto3.ParameterStatus{
		{Name: "server_version", Value: "15.17"},
		{Name: "client_encoding", Value: "UTF8"},
		{Name: "standard_conforming_strings", Value: "on"},
		{Name: "in_hot_standby", Value: "off"},
	} {
		if err := h.send(status); err != nil {
			return err
		}
	}
	// The process ID is the connection ID, which matches pg_backend_pid() and pg_stat_activity, so that the key data
	// identifies this connection for CancelRequest.
	identity, err := core.IdentityFromSession(h.doltgresHandler.sm.GetSession(h.mysqlConn))
	if err != nil {
		return err
	}
	pgBackend, err := backends.Register(h.mysqlConn.ConnectionID, identity.AuthenticatedRole(), h.Conn())
	if err != nil {
		return err
	}
	h.pgBackend = pgBackend
	return h.send(&pgproto3.BackendKeyData{
		ProcessID: pgBackend.ID(),
		SecretKey: pgBackend.SecretKey(),
	})
}

// chooseInitialParameters attempts to choose the initial parameter settings for the connection.
func (h *ConnectionHandler) chooseInitialParameters(startupMessage *pgproto3.StartupMessage) error {
	postgresParser := psql.PostgresParser{}
	parse := func(query string) (sqlparser.Statement, error) {
		ctx := sql.NewContextWithVariables(context.Background(), h.doltgresHandler.e.Variables())
		stmt, _, _, err := postgresParser.Parse(ctx, query, false)
		return stmt, err
	}
	db, ok := startupMessage.Parameters["database"]
	if !ok || len(db) == 0 {
		db = h.mysqlConn.User
	}
	useStmt := fmt.Sprintf("SET database TO '%s';", db)
	parsed, err := parse(useStmt)
	if err != nil {
		return err
	}
	if err = h.doltgresHandler.ComQuery(context.Background(), h.mysqlConn, useStmt, parsed, func(_ *sql.Context, _ *Result) error { return nil }); err != nil {
		if pgErr := castSQLError(err); pgErr != nil && pgErr.Code == pgcode.InsufficientPrivilege.String() {
			_ = h.send(&pgproto3.ErrorResponse{
				Severity: string(ErrorResponseSeverity_Fatal),
				Code:     pgcode.InsufficientPrivilege.String(),
				Message:  fmt.Sprintf(`permission denied for database "%s"`, db),
				Detail:   "User does not have CONNECT privilege.",
				Routine:  "CheckMyDatabase",
			})
			return err
		}
		_ = h.send(&pgproto3.ErrorResponse{
			Severity: string(ErrorResponseSeverity_Fatal),
			Code:     "3D000",
			Message:  fmt.Sprintf(`database "%s" does not exist`, db),
			Routine:  "InitPostgres",
		})
		return err
	}
	// Settings from ALTER ROLE and ALTER DATABASE are applied before the client's parameters, so that the client's
	// parameters take precedence, which matches Postgres. Applying them requires the database to have been chosen.
	// statement_timeout is applied last of all, so that the statements that apply the other settings don't run under it.
	applied, roleTimeout, err := h.applyRoleSettings(db)
	if err != nil {
		return err
	}
	// As in Postgres, settings in the options parameter come first, so that the client's other parameters override them.
	parameters := startupOptionSettings(startupMessage.Parameters["options"])
	for name, value := range startupMessage.Parameters {
		parameters = append(parameters, [2]string{name, value})
	}
	var clientTimeout *string
	for _, parameter := range parameters {
		name, value := parameter[0], parameter[1]
		switch strings.ToLower(name) {
		case "datestyle", "timezone":
			if err = h.setParameter(name, value); err != nil {
				return err
			}
			applied = append(applied, name)
		case "statement_timeout":
			clientTimeout = &value
		}
	}
	if clientTimeout != nil {
		if err = h.setParameter("statement_timeout", *clientTimeout); err != nil {
			return err
		}
		applied = append(applied, "statement_timeout")
	} else if roleTimeout != nil {
		ok, err := h.applyRoleSetting("statement_timeout", *roleTimeout)
		if err != nil {
			return err
		}
		if ok {
			applied = append(applied, "statement_timeout")
		}
	}
	// RESET restores the values that were applied when the connection started, rather than the parameters' defaults
	sqlCtx, err := h.doltgresHandler.NewContext(context.Background(), h.mysqlConn, "")
	if err != nil {
		return err
	}
	for _, name := range applied {
		if err = settings.InitResetValue(sqlCtx, name); err != nil {
			return err
		}
	}
	return nil
}

// startupOptionSettings returns the settings, as name and value, that the startup packet's options parameter makes with
// "-c name=value" or "--name=value". Arguments are separated by whitespace, and a backslash makes the next character
// part of the argument. Other command-line switches are ignored.
func startupOptionSettings(options string) [][2]string {
	var args []string
	var arg strings.Builder
	inArg, escaped := false, false
	for _, r := range options {
		switch {
		case escaped:
			arg.WriteRune(r)
			escaped = false
		case r == '\\':
			inArg, escaped = true, true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' || r == '\v':
			if inArg {
				args = append(args, arg.String())
				arg.Reset()
				inArg = false
			}
		default:
			arg.WriteRune(r)
			inArg = true
		}
	}
	if inArg {
		args = append(args, arg.String())
	}

	var settings [][2]string
	for i := 0; i < len(args); i++ {
		var setting string
		switch {
		case args[i] == "-c" && i+1 < len(args):
			i++
			setting = args[i]
		case strings.HasPrefix(args[i], "-c"):
			setting = args[i][2:]
		case strings.HasPrefix(args[i], "--"):
			setting = args[i][2:]
		default:
			continue
		}
		if name, value, ok := strings.Cut(setting, "="); ok {
			settings = append(settings, [2]string{strings.ReplaceAll(name, "-", "_"), value})
		}
	}
	return settings
}

// applyRoleSettings applies the settings from ALTER ROLE ... SET and ALTER DATABASE ... SET that target the session's
// user and database, returning the names of the settings that were applied. statement_timeout is not applied, so
// that it can be applied after the startup's other settings; its value is returned instead, if one is set.
func (h *ConnectionHandler) applyRoleSettings(db string) (applied []string, statementTimeout *string, err error) {
	for _, setting := range auth.SessionRoleSettings(h.mysqlConn.User, db) {
		if strings.EqualFold(setting.Name, "statement_timeout") {
			// The settings are in order of precedence, so a later value overrides an earlier one
			value := setting.Value
			statementTimeout = &value
			continue
		}
		ok, err := h.applyRoleSetting(setting.Name, setting.Value)
		if err != nil {
			return nil, nil, err
		}
		if ok {
			applied = append(applied, setting.Name)
		}
	}
	return applied, statementTimeout, nil
}

// applyRoleSetting applies a setting from ALTER ROLE ... SET or ALTER DATABASE ... SET, returning whether it was
// applied. As in Postgres, a setting that cannot be applied results in a warning rather than a failure to connect,
// since otherwise a bad setting could prevent the role from ever connecting to fix it.
func (h *ConnectionHandler) applyRoleSetting(name, value string) (bool, error) {
	if err := h.setParameter(name, value); err != nil {
		return false, h.send(&pgproto3.NoticeResponse{
			Severity: string(ErrorResponseSeverity_Warning),
			Message:  fmt.Sprintf(`could not apply setting "%s": %s`, name, err.Error()),
		})
	}
	return true, nil
}

// setParameter sets the session's value of the parameter, in the same way as set_config.
func (h *ConnectionHandler) setParameter(name, value string) error {
	setStmt := fmt.Sprintf("SELECT set_config('%s', '%s', false);",
		strings.ReplaceAll(name, "'", "''"), strings.ReplaceAll(value, "'", "''"))
	postgresParser := psql.PostgresParser{}
	parsed, err := postgresParser.ParseSimple(setStmt)
	if err != nil {
		return err
	}
	return h.doltgresHandler.ComQuery(context.Background(), h.mysqlConn, setStmt, parsed, func(_ *sql.Context, _ *Result) error { return nil })
}
