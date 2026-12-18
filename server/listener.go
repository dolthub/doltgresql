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
	"fmt"
	"net"
	"sync"

	"github.com/dolthub/go-mysql-server/server"
	"github.com/dolthub/vitess/go/mysql"
	"github.com/dolthub/vitess/go/netutil"
)

var (
	connectionIDCounter uint32
)

// Listener listens for connections to process PostgreSQL requests into Dolt requests.
type Listener struct {
	listener net.Listener
	cfg      mysql.ListenerConfig
	sel      server.ServerEventListener
	// requireSecureTransport rejects TCP connections that do not negotiate TLS before sending their StartupMessage.
	requireSecureTransport bool
	// tlsConfig is used to upgrade connections that send an SSLRequest. If nil, SSL is refused.
	tlsConfig *tls.Config
	// mu guards closed and starting.
	mu     sync.Mutex
	closed bool
	// starting holds the accepted connections that have not yet been added to the session manager, which happens once
	// their startup message arrives. Shutdown waits only for connections in the session manager, so Close closes these.
	starting map[net.Conn]struct{}
}

var _ server.ProtocolListener = (*Listener)(nil)

// NewListener creates a new Listener.
func NewListener(cfg server.Config, listenerCfg mysql.ListenerConfig, sel server.ServerEventListener) (server.ProtocolListener, error) {
	return &Listener{
		listener:               listenerCfg.Listener,
		cfg:                    listenerCfg,
		sel:                    sel,
		tlsConfig:              cfg.TLSConfig,
		requireSecureTransport: cfg.RequireSecureTransport,
		starting:               make(map[net.Conn]struct{}),
	}, nil
}

// Accept handles incoming connections.
func (l *Listener) Accept() {
	for {
		conn, err := l.listener.Accept()
		if err != nil {
			if err.Error() == "use of closed network connection" {
				break
			}
			fmt.Printf("Unable to accept connection:\n%v\n", err)
			continue
		}

		// Configure read timeouts on this connection
		// TODO: use timeouts from the live server values
		if l.cfg.ConnReadTimeout != 0 || l.cfg.ConnWriteTimeout != 0 {
			conn = netutil.NewConnWithTimeouts(conn, l.cfg.ConnReadTimeout, l.cfg.ConnWriteTimeout)
		}

		if !l.track(conn) {
			_ = conn.Close()
			break
		}
		connectionHandler := NewConnectionHandler(conn, l.cfg.Handler, l.sel, l.tlsConfig)
		connectionHandler.requireSecureTransport = l.requireSecureTransport
		connectionHandler.admit = func(addConn func()) bool {
			return l.admit(conn, addConn)
		}
		go func() {
			defer l.untrack(conn)
			connectionHandler.HandleConnection()
		}()
	}
}

// Close stops the handling of incoming connections, and closes the connections that have not yet been added to the
// session manager.
func (l *Listener) Close() {
	l.mu.Lock()
	l.closed = true
	for conn := range l.starting {
		_ = conn.Close()
	}
	clear(l.starting)
	l.mu.Unlock()
	_ = l.listener.Close()
}

// track records a newly accepted connection as starting. Returns false if the listener has been closed.
func (l *Listener) track(conn net.Conn) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return false
	}
	l.starting[conn] = struct{}{}
	return true
}

// admit calls |addConn| to add a starting connection to the session manager, unless the listener has been closed.
// Holding the lock while adding it ensures that shutdown, which follows Close, either waits for the connection or
// never sees it. Returns whether the connection was added.
func (l *Listener) admit(conn net.Conn, addConn func()) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return false
	}
	delete(l.starting, conn)
	addConn()
	return true
}

// untrack forgets a connection that closed while it was still starting.
func (l *Listener) untrack(conn net.Conn) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.starting, conn)
}

// Addr returns the address that the listener is listening on.
func (l *Listener) Addr() net.Addr {
	return l.listener.Addr()
}
