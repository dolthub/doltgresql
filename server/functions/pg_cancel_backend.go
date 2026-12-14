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

package functions

import (
	"fmt"
	"time"

	"github.com/dolthub/dolt/go/libraries/doltcore/sqle/dsess"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/jackc/pgx/v5/pgproto3"

	"github.com/dolthub/doltgresql/postgres/parser/pgcode"
	"github.com/dolthub/doltgresql/postgres/parser/pgerror"
	"github.com/dolthub/doltgresql/server/auth"
	"github.com/dolthub/doltgresql/server/backends"
	"github.com/dolthub/doltgresql/server/functions/framework"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// initPgCancelBackend registers the functions to the catalog.
func initPgCancelBackend() {
	framework.RegisterFunction(pg_cancel_backend_int32)
	framework.RegisterFunction(pg_terminate_backend_int32)
	framework.RegisterFunction(pg_terminate_backend_int32_int64)
}

// pg_cancel_backend_int32 represents the PostgreSQL function of the same name, taking the same parameters.
var pg_cancel_backend_int32 = framework.Function1{
	Name:               "pg_cancel_backend",
	Return:             pgtypes.Bool,
	Parameters:         [1]*pgtypes.DoltgresType{pgtypes.Int32},
	IsNonDeterministic: true,
	Strict:             true,
	Callable: func(ctx *sql.Context, _ [2]*pgtypes.DoltgresType, val any) (any, error) {
		b, err := signalableBackend(ctx, val.(int32), "cancel superuser query",
			"must be a member of the role whose query is being canceled or member of pg_signal_backend")
		if err != nil || b == nil {
			return false, err
		}
		b.Cancel()
		return true, nil
	},
}

// pg_terminate_backend_int32 represents the PostgreSQL function of the same name, taking the same parameters.
var pg_terminate_backend_int32 = framework.Function1{
	Name:               "pg_terminate_backend",
	Return:             pgtypes.Bool,
	Parameters:         [1]*pgtypes.DoltgresType{pgtypes.Int32},
	IsNonDeterministic: true,
	Strict:             true,
	Callable: func(ctx *sql.Context, _ [2]*pgtypes.DoltgresType, val any) (any, error) {
		return terminateBackend(ctx, val.(int32), 0)
	},
}

// pg_terminate_backend_int32_int64 represents the PostgreSQL function of the same name, taking the same parameters.
var pg_terminate_backend_int32_int64 = framework.Function2{
	Name:               "pg_terminate_backend",
	Return:             pgtypes.Bool,
	Parameters:         [2]*pgtypes.DoltgresType{pgtypes.Int32, pgtypes.Int64},
	IsNonDeterministic: true,
	Strict:             true,
	Callable: func(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, val1, val2 any) (any, error) {
		return terminateBackend(ctx, val1.(int32), val2.(int64))
	},
}

// terminateBackend implements pg_terminate_backend. With a positive |timeoutMillis|, it waits that long for the
// backend's connection to close, and returns false with a warning if it doesn't.
func terminateBackend(ctx *sql.Context, pid int32, timeoutMillis int64) (any, error) {
	if timeoutMillis < 0 {
		return nil, pgerror.New(pgcode.InvalidParameterValue, `"timeout" must not be negative`)
	}
	b, err := signalableBackend(ctx, pid, "terminate superuser process",
		"must be a member of the role whose process is being terminated or member of pg_signal_backend")
	if err != nil || b == nil {
		return false, err
	}
	b.Terminate()
	if timeoutMillis == 0 {
		return true, nil
	}
	timeout := time.NewTimer(time.Duration(timeoutMillis) * time.Millisecond)
	defer timeout.Stop()
	poll := time.NewTicker(5 * time.Millisecond)
	defer poll.Stop()
	for {
		if _, ok := backends.Lookup(uint32(pid)); !ok {
			return true, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timeout.C:
			sendWarning(ctx, pgcode.Warning, fmt.Sprintf("backend with PID %d did not terminate within %d milliseconds", pid, timeoutMillis))
			return false, nil
		case <-poll.C:
		}
	}
}

// signalableBackend returns the backend with the given |pid| if the current role may signal it, following Postgres:
// a superuser may signal any backend, and anyone else may signal backends of roles whose privileges they have, except
// superusers' backends. Returns a nil backend, with a warning, if there is no such backend.
// TODO: also allow members of pg_signal_backend once predefined roles exist.
func signalableBackend(ctx *sql.Context, pid int32, superuserAction string, memberMessage string) (*backends.Backend, error) {
	b, ok := backends.Lookup(uint32(pid))
	if !ok {
		sendWarning(ctx, pgcode.Warning, fmt.Sprintf("PID %d is not a PostgreSQL backend process", pid))
		return nil, nil
	}
	var err error
	auth.LockRead(func() {
		var role auth.Role
		role, err = auth.CurrentRoleLocked(ctx)
		if err != nil {
			return
		}
		if auth.IsSuperUser(b.Role()) && !role.IsSuperUser {
			err = pgerror.Newf(pgcode.InsufficientPrivilege, "must be a superuser to %s", superuserAction)
		} else if !auth.HasPrivsOfRole(role, b.Role()) {
			err = pgerror.New(pgcode.InsufficientPrivilege, memberMessage)
		}
	})
	if err != nil {
		return nil, err
	}
	return b, nil
}

// sendWarning sends a WARNING notice to the client.
func sendWarning(ctx *sql.Context, code pgcode.Code, message string) {
	dsess.DSessFromSess(ctx.Session).Notice(&pgproto3.NoticeResponse{
		Severity: "WARNING",
		Code:     code.String(),
		Message:  message,
	})
}
