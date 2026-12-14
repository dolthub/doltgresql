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
	"os"

	"github.com/dolthub/go-mysql-server/server"
	"github.com/dolthub/vitess/go/mysql"
	"github.com/dolthub/vitess/go/netutil"
)

var (
	connectionIDCounter uint32
	processID           = uint32(os.Getpid())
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

		connectionHandler := NewConnectionHandler(conn, l.cfg.Handler, l.sel, l.tlsConfig)
		connectionHandler.requireSecureTransport = l.requireSecureTransport
		go connectionHandler.HandleConnection()
	}
}

// Close stops the handling of incoming connections.
func (l *Listener) Close() {
	_ = l.listener.Close()
}

// Addr returns the address that the listener is listening on.
func (l *Listener) Addr() net.Addr {
	return l.listener.Addr()
}
