// Copyright 2024 Dolthub, Inc.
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

package pgcatalog

import (
	"io"
	"net"
	"sort"
	"strconv"

	"github.com/dolthub/go-mysql-server/sql"

	"github.com/dolthub/doltgresql/core/id"
	"github.com/dolthub/doltgresql/server/auth"
	"github.com/dolthub/doltgresql/server/backends"
	"github.com/dolthub/doltgresql/server/tables"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// PgStatActivityName is a constant to the pg_stat_activity name.
const PgStatActivityName = "pg_stat_activity"

// InitPgStatActivity handles registration of the pg_stat_activity handler.
func InitPgStatActivity() {
	tables.AddHandler(PgCatalogName, PgStatActivityName, PgStatActivityHandler{})
}

// PgStatActivityHandler is the handler for the pg_stat_activity table.
type PgStatActivityHandler struct{}

var _ tables.Handler = PgStatActivityHandler{}

// Name implements the interface tables.Handler.
func (p PgStatActivityHandler) Name() string {
	return PgStatActivityName
}

// RowIter implements the interface tables.Handler.
func (p PgStatActivityHandler) RowIter(ctx *sql.Context, partition sql.Partition) (sql.RowIter, error) {
	// One row per client connection, from the engine's process list. Sessions between queries show as 'idle',
	// matching Postgres.
	if ctx.ProcessList == nil {
		return emptyRowIter()
	}
	processes := ctx.ProcessList.Processes()
	sort.Slice(processes, func(i, j int) bool {
		return processes[i].Connection < processes[j].Connection
	})
	// As in Postgres, a backend's details are shown only to roles that have the privileges of the backend's role, and
	// to superusers. Others see that the backend exists and whose it is.
	// TODO: also show everything to members of pg_read_all_stats.
	users := make([]string, len(processes))
	addrs := make([]net.Addr, len(processes))
	visible := make([]bool, len(processes))
	var err error
	auth.LockRead(func() {
		var viewer auth.Role
		viewer, err = auth.CurrentRoleLocked(ctx)
		if err != nil {
			return
		}
		for i, process := range processes {
			if b, ok := backends.Get(process.Connection); ok {
				// The role's current name, which may have changed since the backend authenticated
				roleID := auth.RoleID(b.RoleID())
				users[i] = auth.GetRoleName(roleID)
				addrs[i] = b.RemoteAddr()
				visible[i] = auth.HasPrivsOfRole(viewer, roleID)
			} else {
				visible[i] = viewer.IsSuperUser
			}
		}
	})
	if err != nil {
		return nil, err
	}
	return &pgStatActivityRowIter{
		processes: processes,
		users:     users,
		addrs:     addrs,
		visible:   visible,
		idx:       0,
	}, nil
}

// PkSchema implements the interface tables.Handler.
func (p PgStatActivityHandler) PkSchema() sql.PrimaryKeySchema {
	return sql.PrimaryKeySchema{
		Schema:     pgStatActivitySchema,
		PkOrdinals: nil,
	}
}

// pgStatActivitySchema is the schema for pg_stat_activity.
var pgStatActivitySchema = sql.Schema{
	{Name: "datid", Type: pgtypes.Oid, Default: nil, Nullable: true, Source: PgStatActivityName},
	{Name: "datname", Type: pgtypes.Name, Default: nil, Nullable: true, Source: PgStatActivityName},
	{Name: "pid", Type: pgtypes.Int32, Default: nil, Nullable: true, Source: PgStatActivityName},
	{Name: "leader_pid", Type: pgtypes.Int32, Default: nil, Nullable: true, Source: PgStatActivityName},
	{Name: "usesysid", Type: pgtypes.Oid, Default: nil, Nullable: true, Source: PgStatActivityName},
	{Name: "usename", Type: pgtypes.Name, Default: nil, Nullable: true, Source: PgStatActivityName},
	{Name: "application_name", Type: pgtypes.Text, Default: nil, Nullable: true, Source: PgStatActivityName},
	{Name: "client_addr", Type: pgtypes.Text, Default: nil, Nullable: true, Source: PgStatActivityName}, // TODO: inet type
	{Name: "client_hostname", Type: pgtypes.Text, Default: nil, Nullable: true, Source: PgStatActivityName},
	{Name: "client_port", Type: pgtypes.Int32, Default: nil, Nullable: true, Source: PgStatActivityName},
	{Name: "backend_start", Type: pgtypes.TimestampTZ, Default: nil, Nullable: true, Source: PgStatActivityName},
	{Name: "xact_start", Type: pgtypes.TimestampTZ, Default: nil, Nullable: true, Source: PgStatActivityName},
	{Name: "query_start", Type: pgtypes.TimestampTZ, Default: nil, Nullable: true, Source: PgStatActivityName},
	{Name: "state_change", Type: pgtypes.TimestampTZ, Default: nil, Nullable: true, Source: PgStatActivityName},
	{Name: "wait_event_type", Type: pgtypes.Text, Default: nil, Nullable: true, Source: PgStatActivityName},
	{Name: "wait_event", Type: pgtypes.Text, Default: nil, Nullable: true, Source: PgStatActivityName},
	{Name: "state", Type: pgtypes.Text, Default: nil, Nullable: true, Source: PgStatActivityName},
	{Name: "backend_xid", Type: pgtypes.Xid, Default: nil, Nullable: true, Source: PgStatActivityName},
	{Name: "backend_xmin", Type: pgtypes.Xid, Default: nil, Nullable: true, Source: PgStatActivityName},
	{Name: "query_id", Type: pgtypes.Int64, Default: nil, Nullable: true, Source: PgStatActivityName},
	{Name: "query", Type: pgtypes.Text, Default: nil, Nullable: true, Source: PgStatActivityName},
	{Name: "backend_type", Type: pgtypes.Text, Default: nil, Nullable: true, Source: PgStatActivityName},
}

// pgStatActivityRowIter is the sql.RowIter for the pg_stat_activity table.
type pgStatActivityRowIter struct {
	processes []sql.Process
	// users holds each process's authenticated role name, or "" if it has not authenticated.
	users []string
	// addrs holds each process's client address, or nil if it has not authenticated. The process list has only the
	// client's host once the connection has authenticated, so the address comes from the connection.
	addrs []net.Addr
	// visible holds whether the viewer may see each process's details.
	visible []bool
	idx     int
}

var _ sql.RowIter = (*pgStatActivityRowIter)(nil)

// Next implements the interface sql.RowIter.
func (iter *pgStatActivityRowIter) Next(ctx *sql.Context) (sql.Row, error) {
	if iter.idx >= len(iter.processes) {
		return nil, io.EOF
	}
	iter.idx++
	process := iter.processes[iter.idx-1]
	user := iter.users[iter.idx-1]

	var datid any
	var datname any
	if process.Database != "" {
		datid = id.NewDatabase(process.Database).AsId()
		datname = process.Database
	}
	var usesysid any
	var usename any
	if user != "" {
		usesysid = roleOid(user)
		usename = user
	}
	if !iter.visible[iter.idx-1] {
		return sql.Row{
			datid,                      // datid
			datname,                    // datname
			int32(process.Connection),  // pid
			nil,                        // leader_pid
			usesysid,                   // usesysid
			usename,                    // usename
			"",                         // application_name (TODO: not tracked)
			nil,                        // client_addr
			nil,                        // client_hostname
			nil,                        // client_port
			nil,                        // backend_start
			nil,                        // xact_start
			nil,                        // query_start
			nil,                        // state_change
			nil,                        // wait_event_type
			nil,                        // wait_event
			nil,                        // state
			nil,                        // backend_xid
			nil,                        // backend_xmin
			nil,                        // query_id
			"<insufficient privilege>", // query
			nil,                        // backend_type
		}, nil
	}
	// The host is usually in address:port form, but may be a bare address
	var clientAddr any
	var clientPort any
	hostPort := process.Host
	if addr := iter.addrs[iter.idx-1]; addr != nil {
		hostPort = addr.String()
		if addr.Network() == "unix" {
			// As in Postgres, a connection over a Unix socket has no client address, and its port is -1
			hostPort = ""
			clientPort = int32(-1)
		}
	}
	if host, port, err := net.SplitHostPort(hostPort); err == nil {
		clientAddr = host
		if portNum, err := strconv.Atoi(port); err == nil {
			clientPort = int32(portNum)
		}
	} else if hostPort != "" {
		clientAddr = hostPort
	}
	state := "idle"
	query := process.Query
	var queryStart any
	if process.Command == sql.ProcessCommandQuery {
		state = "active"
		queryStart = process.StartedAt
	}

	return sql.Row{
		datid,                     // datid
		datname,                   // datname
		int32(process.Connection), // pid
		nil,                       // leader_pid
		usesysid,                  // usesysid
		usename,                   // usename
		"",                        // application_name (TODO: not tracked)
		clientAddr,                // client_addr
		nil,                       // client_hostname
		clientPort,                // client_port
		nil,                       // backend_start (TODO: connection start time is not tracked)
		nil,                       // xact_start (TODO: transaction start time is not tracked)
		queryStart,                // query_start
		nil,                       // state_change (TODO: not tracked)
		nil,                       // wait_event_type
		nil,                       // wait_event
		state,                     // state
		nil,                       // backend_xid
		nil,                       // backend_xmin
		nil,                       // query_id
		query,                     // query
		"client backend",          // backend_type
	}, nil
}

// Close implements the interface sql.RowIter.
func (iter *pgStatActivityRowIter) Close(ctx *sql.Context) error {
	return nil
}
