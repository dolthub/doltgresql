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

package _go

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/dolthub/go-mysql-server/server"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/vitess/go/mysql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/madflojo/testcerts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	dserver "github.com/dolthub/doltgresql/server"
	"github.com/dolthub/doltgresql/servercfg"
	"github.com/dolthub/doltgresql/servercfg/cfgdetails"
)

type SSLListener struct {
	*dserver.Listener
}

func NewSslListener(cfg server.Config, listenerCfg mysql.ListenerConfig, sel server.ServerEventListener) (server.ProtocolListener, error) {
	// Since this is intended for testing, we'll configure a test certificate so that we can test for SSL support
	cert, key, err := testcerts.GenerateCerts()
	if err != nil {
		panic(err)
	}

	certificate, err := tls.X509KeyPair(cert, key)
	if err != nil {
		panic(err)
	}

	cfg.TLSConfig = &tls.Config{Certificates: []tls.Certificate{certificate}}
	listener, err := dserver.NewListener(cfg, listenerCfg, sel)
	if err != nil {
		return nil, err
	}

	return &SSLListener{
		listener.(*dserver.Listener),
	}, nil
}

// NewNoSslListener returns a listener without a TLS config, so that SSL requests are rejected.
func NewNoSslListener(cfg server.Config, listenerCfg mysql.ListenerConfig, sel server.ServerEventListener) (server.ProtocolListener, error) {
	cfg.TLSConfig = nil
	return dserver.NewListener(cfg, listenerCfg, sel)
}

// runSSLServer starts an in-memory server that supports SSL, returning its port. The server is stopped when the test
// finishes.
func runSSLServer(t *testing.T) int {
	return runServerWithListener(t, NewSslListener)
}

// runServerWithListener starts an in-memory server using the given listener, returning its port. The server is stopped
// when the test finishes.
func runServerWithListener(t *testing.T, listenerFunc server.ProtocolListenerFunc) int {
	port, err := sql.GetEmptyPort()
	require.NoError(t, err)
	controller, err := dserver.RunInMemory(&servercfg.DoltgresConfig{
		DoltgresConfig: cfgdetails.DoltgresConfig{
			LogLevelStr: &testServerLogLevel,
			ListenerConfig: &cfgdetails.DoltgresListenerConfig{
				PortNumber: &port,
				HostStr:    ptr("127.0.0.1"),
			},
		},
	}, listenerFunc)
	require.NoError(t, err)
	t.Cleanup(func() {
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	})
	return port
}

func TestSSL(t *testing.T) {
	port := runSSLServer(t)
	ctx := context.Background()
	err := func() error {
		// The connection attempt may be made before the server has grabbed the port, so we'll retry the first
		// connection a few times.
		var conn *pgx.Conn
		var err error
		for i := 0; i < 3; i++ {
			conn, err = pgx.Connect(ctx, fmt.Sprintf("postgres://postgres:password@127.0.0.1:%d/?sslmode=require", port))
			if err == nil {
				break
			} else {
				time.Sleep(time.Second)
			}
		}
		if err != nil {
			return err
		}
		return conn.Close(ctx)
	}()
	require.NoError(t, err)

	conn, err := pgx.Connect(ctx, fmt.Sprintf("postgres://postgres:password@127.0.0.1:%d/postgres?sslmode=require", port))
	require.NoError(t, err)
	defer conn.Close(ctx)

	_, err = conn.Exec(ctx, "CREATE TABLE test (pk INT8 PRIMARY KEY, v1 int4);")
	require.NoError(t, err)
	_, err = conn.Exec(ctx, "INSERT INTO test VALUES (3645, 37643);")
	require.NoError(t, err)
	rows, err := conn.Query(ctx, "SELECT * FROM test;")
	require.NoError(t, err)
	readRows, _, err := ReadRows(rows, true)
	require.NoError(t, err)
	assert.Equal(t, NormalizeExpectedRow(rows.FieldDescriptions(), []sql.Row{{3645, 37643}}), readRows)
}

// TestRequireSecureTransport checks that listener.require_secure_transport rejects TCP connections that do not
// negotiate TLS, before authentication and with the same error as Postgres, and that Unix socket connections are
// exempt.
func TestRequireSecureTransport(t *testing.T) {
	certFile := filepath.Join(t.TempDir(), "server.crt")
	keyFile := filepath.Join(t.TempDir(), "server.key")
	require.NoError(t, testcerts.GenerateCertsToFile(certFile, keyFile))
	ctx := context.Background()

	// startServer starts a server with a TLS certificate and returns its port and socket directory. The socket
	// directory is empty on Windows, where there is no Unix socket.
	startServer := func(t *testing.T, requireSecureTransport bool) (int, string) {
		port, err := sql.GetEmptyPort()
		require.NoError(t, err)
		listenerCfg := &cfgdetails.DoltgresListenerConfig{
			PortNumber:             &port,
			HostStr:                ptr("127.0.0.1"),
			TLSCert:                &certFile,
			TLSKey:                 &keyFile,
			RequireSecureTransport: &requireSecureTransport,
		}
		var socketDir string
		if runtime.GOOS != "windows" {
			// t.TempDir() can exceed the maximum length of a Unix socket path on macOS
			socketDir, err = os.MkdirTemp("", "dgsock")
			require.NoError(t, err)
			t.Cleanup(func() { _ = os.RemoveAll(socketDir) })
			listenerCfg.Socket = ptr(filepath.Join(socketDir, fmt.Sprintf(".s.PGSQL.%d", port)))
		}
		controller, err := dserver.RunInMemory(&servercfg.DoltgresConfig{
			DoltgresConfig: cfgdetails.DoltgresConfig{
				LogLevelStr:    &testServerLogLevel,
				ListenerConfig: listenerCfg,
			},
		}, dserver.NewListener)
		require.NoError(t, err)
		t.Cleanup(func() {
			controller.Stop()
			require.NoError(t, controller.WaitForStop())
		})

		// The connection attempt may be made before the server has grabbed the port, so we retry the first
		// connection a few times. This connection must succeed in every configuration.
		for i := 0; i < 3; i++ {
			var conn *pgx.Conn
			conn, err = pgx.Connect(ctx, fmt.Sprintf("postgres://postgres:password@127.0.0.1:%d/postgres?sslmode=require", port))
			if err == nil {
				require.NoError(t, conn.Close(ctx))
				break
			}
			time.Sleep(time.Second)
		}
		require.NoError(t, err)
		return port, socketDir
	}

	// connect opens a connection, checks that it can run a query, and returns whether it uses TLS.
	connect := func(t *testing.T, connString string) bool {
		conn, err := pgx.Connect(ctx, connString)
		require.NoError(t, err)
		defer conn.Close(ctx)
		var one int
		require.NoError(t, conn.QueryRow(ctx, "SELECT 1;").Scan(&one))
		require.Equal(t, 1, one)
		_, isTLS := conn.PgConn().Conn().(*tls.Conn)
		return isTLS
	}

	// requireRejected checks that the error is the one Postgres sends for a connection without encryption that no
	// pg_hba.conf entry allows.
	requireRejected := func(t *testing.T, err error, user string, database string) {
		var pgErr *pgconn.PgError
		require.True(t, errors.As(err, &pgErr), "expected a PgError, got: %v", err)
		assert.Equal(t, "FATAL", pgErr.Severity)
		assert.Equal(t, "28000", pgErr.Code)
		assert.Equal(t, fmt.Sprintf(`no pg_hba.conf entry for host "127.0.0.1", user "%s", database "%s", no encryption`, user, database), pgErr.Message)
		assert.Equal(t, "ClientAuthentication", pgErr.Routine)
	}

	t.Run("required", func(t *testing.T) {
		port, socketDir := startServer(t, true)

		t.Run("sslmode=require connects with TLS", func(t *testing.T) {
			require.True(t, connect(t, fmt.Sprintf("postgres://postgres:password@127.0.0.1:%d/postgres?sslmode=require", port)))
		})
		t.Run("sslmode=prefer connects with TLS", func(t *testing.T) {
			require.True(t, connect(t, fmt.Sprintf("postgres://postgres:password@127.0.0.1:%d/postgres?sslmode=prefer", port)))
		})
		t.Run("sslmode=disable is rejected", func(t *testing.T) {
			_, err := pgx.Connect(ctx, fmt.Sprintf("postgres://postgres:password@127.0.0.1:%d/postgres?sslmode=disable", port))
			requireRejected(t, err, "postgres", "postgres")
		})
		t.Run("rejected before authentication", func(t *testing.T) {
			// An unknown user with a wrong password gets the same error rather than an authentication failure (28P01),
			// and the database defaults to the user name as in Postgres.
			_, err := pgx.Connect(ctx, fmt.Sprintf("postgres://nobody:wrong@127.0.0.1:%d/?sslmode=disable", port))
			requireRejected(t, err, "nobody", "nobody")
		})
		t.Run("GSSEncRequest then plaintext is rejected", func(t *testing.T) {
			conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
			require.NoError(t, err)
			defer conn.Close()
			require.NoError(t, conn.SetDeadline(time.Now().Add(10*time.Second)))
			frontend := pgproto3.NewFrontend(conn, conn)
			frontend.Send(&pgproto3.GSSEncRequest{})
			require.NoError(t, frontend.Flush())
			response := make([]byte, 1)
			_, err = conn.Read(response)
			require.NoError(t, err)
			require.Equal(t, "N", string(response))
			frontend.Send(&pgproto3.StartupMessage{
				ProtocolVersion: pgproto3.ProtocolVersionNumber,
				Parameters:      map[string]string{"user": "postgres", "database": "postgres"},
			})
			require.NoError(t, frontend.Flush())
			// The first message must be the error, not an authentication request
			msg, err := frontend.Receive()
			require.NoError(t, err)
			errResponse, ok := msg.(*pgproto3.ErrorResponse)
			require.True(t, ok, "expected an ErrorResponse, got: %#v", msg)
			requireRejected(t, pgconn.ErrorResponseToPgError(errResponse), "postgres", "postgres")
		})
		t.Run("Unix socket is exempt", func(t *testing.T) {
			if socketDir == "" {
				t.Skip("Unix sockets are not supported on Windows")
			}
			require.False(t, connect(t, fmt.Sprintf("host=%s port=%d user=postgres password=password dbname=postgres sslmode=disable", socketDir, port)))
		})
	})

	t.Run("not required", func(t *testing.T) {
		port, _ := startServer(t, false)
		require.False(t, connect(t, fmt.Sprintf("postgres://postgres:password@127.0.0.1:%d/postgres?sslmode=disable", port)))
		require.True(t, connect(t, fmt.Sprintf("postgres://postgres:password@127.0.0.1:%d/postgres?sslmode=require", port)))
	})
}

// TestEncryptionRequestNegotiation verifies that SSLRequest and GSSEncRequest are accepted or rejected in the same
// sequences as Postgres. Each request may be made at most once, a GSSEncRequest may not follow an established TLS
// connection, and a rejected GSSEncRequest permits a following SSLRequest. Rejected requests return the error that
// Postgres returns.
func TestEncryptionRequestNegotiation(t *testing.T) {
	const sslRejected = "unsupported frontend protocol 1234.5679: server supports 3.0 to 3.0"
	const gssRejected = "unsupported frontend protocol 1234.5680: server supports 3.0 to 3.0"
	ssl := &pgproto3.SSLRequest{}
	gss := &pgproto3.GSSEncRequest{}
	tests := []struct {
		name string
		// withCertificate determines whether the server accepts SSL requests
		withCertificate bool
		// requests are sent in order, and each must be answered with the matching response byte
		requests  []pgproto3.FrontendMessage
		responses string
		// rejected is the request sent after the others, which must be rejected with expectedMessage. When nil, the
		// startup must succeed instead.
		rejected        pgproto3.FrontendMessage
		expectedMessage string
	}{
		{
			name:            "SSLRequest after TLS is established",
			withCertificate: true,
			requests:        []pgproto3.FrontendMessage{ssl},
			responses:       "S",
			rejected:        ssl,
			expectedMessage: sslRejected,
		},
		{
			name:            "GSSEncRequest after TLS is established",
			withCertificate: true,
			requests:        []pgproto3.FrontendMessage{ssl},
			responses:       "S",
			rejected:        gss,
			expectedMessage: gssRejected,
		},
		{
			name:            "SSLRequest after SSLRequest is rejected",
			withCertificate: false,
			requests:        []pgproto3.FrontendMessage{ssl},
			responses:       "N",
			rejected:        ssl,
			expectedMessage: sslRejected,
		},
		{
			name:            "GSSEncRequest after GSSEncRequest is rejected",
			withCertificate: false,
			requests:        []pgproto3.FrontendMessage{gss},
			responses:       "N",
			rejected:        gss,
			expectedMessage: gssRejected,
		},
		{
			name:            "SSLRequest after SSLRequest and GSSEncRequest are rejected",
			withCertificate: false,
			requests:        []pgproto3.FrontendMessage{ssl, gss},
			responses:       "NN",
			rejected:        ssl,
			expectedMessage: sslRejected,
		},
		{
			name:            "GSSEncRequest after GSSEncRequest and SSLRequest are rejected",
			withCertificate: false,
			requests:        []pgproto3.FrontendMessage{gss, ssl},
			responses:       "NN",
			rejected:        gss,
			expectedMessage: gssRejected,
		},
		{
			name:            "GSSEncRequest after GSSEncRequest is rejected and TLS is established",
			withCertificate: true,
			requests:        []pgproto3.FrontendMessage{gss, ssl},
			responses:       "NS",
			rejected:        gss,
			expectedMessage: gssRejected,
		},
		{
			name:            "GSSEncRequest after SSLRequest is rejected",
			withCertificate: false,
			requests:        []pgproto3.FrontendMessage{ssl, gss},
			responses:       "NN",
		},
		{
			name:            "SSLRequest after GSSEncRequest is rejected",
			withCertificate: true,
			requests:        []pgproto3.FrontendMessage{gss, ssl},
			responses:       "NS",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			listenerFunc := NewNoSslListener
			if test.withCertificate {
				listenerFunc = NewSslListener
			}
			port := runServerWithListener(t, listenerFunc)

			// The connection attempt may be made before the server has grabbed the port, so we'll retry a few times.
			var conn net.Conn
			var err error
			for i := 0; i < 3; i++ {
				conn, err = net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
				if err == nil {
					break
				}
				time.Sleep(time.Second)
			}
			require.NoError(t, err)
			defer conn.Close()
			require.NoError(t, conn.SetDeadline(time.Now().Add(30*time.Second)))

			require.Len(t, test.responses, len(test.requests))
			for i, request := range test.requests {
				encoded, err := request.Encode(nil)
				require.NoError(t, err)
				_, err = conn.Write(encoded)
				require.NoError(t, err)
				response := make([]byte, 1)
				_, err = io.ReadFull(conn, response)
				require.NoError(t, err)
				require.Equal(t, string(test.responses[i]), string(response), "response to request %d", i)
				if response[0] == 'S' {
					tlsConn := tls.Client(conn, &tls.Config{InsecureSkipVerify: true})
					require.NoError(t, tlsConn.Handshake())
					conn = tlsConn
				}
			}

			frontend := pgproto3.NewFrontend(conn, conn)
			if test.rejected == nil {
				frontend.Send(&pgproto3.StartupMessage{
					ProtocolVersion: pgproto3.ProtocolVersionNumber,
					Parameters:      map[string]string{"user": "postgres", "database": "postgres"},
				})
				require.NoError(t, frontend.Flush())
				msg, err := frontend.Receive()
				require.NoError(t, err)
				_, isError := msg.(*pgproto3.ErrorResponse)
				require.Falsef(t, isError, "expected the startup to proceed, got %#v", msg)
				return
			}
			frontend.Send(test.rejected)
			require.NoError(t, frontend.Flush())
			msg, err := frontend.Receive()
			require.NoError(t, err)
			errResponse, ok := msg.(*pgproto3.ErrorResponse)
			require.Truef(t, ok, "expected ErrorResponse, got %T", msg)
			assert.Equal(t, "FATAL", errResponse.Severity)
			assert.Equal(t, "0A000", errResponse.Code)
			assert.Equal(t, test.expectedMessage, errResponse.Message)
		})
	}
}

// TestSSLFromConfig checks that the listener uses the TLS config built from the listener's tls_key and tls_cert.
func TestSSLFromConfig(t *testing.T) {
	certFile, keyFile, err := testcerts.GenerateCertsToTempFile(t.TempDir())
	require.NoError(t, err)

	port, err := sql.GetEmptyPort()
	require.NoError(t, err)
	controller, err := dserver.RunInMemory(&servercfg.DoltgresConfig{
		DoltgresConfig: cfgdetails.DoltgresConfig{
			LogLevelStr: &testServerLogLevel,
			ListenerConfig: &cfgdetails.DoltgresListenerConfig{
				PortNumber: &port,
				HostStr:    ptr("127.0.0.1"),
				TLSCert:    &certFile,
				TLSKey:     &keyFile,
			},
		},
	}, dserver.NewListener)
	require.NoError(t, err)
	defer func() {
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()

	ctx := context.Background()
	var conn *pgx.Conn
	for i := 0; i < 3; i++ {
		conn, err = pgx.Connect(ctx, fmt.Sprintf("postgres://postgres:password@127.0.0.1:%d/postgres?sslmode=require", port))
		if err == nil {
			break
		}
		time.Sleep(time.Second)
	}
	require.NoError(t, err)
	defer conn.Close(ctx)

	_, isTLS := conn.PgConn().Conn().(*tls.Conn)
	assert.True(t, isTLS)
	_, err = conn.Exec(ctx, "SELECT 1;")
	require.NoError(t, err)
}
