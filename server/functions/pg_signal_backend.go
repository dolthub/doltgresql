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

// initPgSignalBackend registers the functions to the catalog.
func initPgSignalBackend() {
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
	Callable: func(ctx *sql.Context, _ [2]*pgtypes.DoltgresType, pid any) (any, error) {
		backend, err := signalableBackend(ctx, pid.(int32), false)
		if err != nil || backend == nil {
			return false, err
		}
		backend.Cancel(backends.ErrQueryCanceled)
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
	Callable: func(ctx *sql.Context, _ [2]*pgtypes.DoltgresType, pid any) (any, error) {
		return terminateBackend(ctx, pid.(int32), 0)
	},
}

// pg_terminate_backend_int32_int64 represents the PostgreSQL function of the same name, taking the same parameters.
var pg_terminate_backend_int32_int64 = framework.Function2{
	Name:               "pg_terminate_backend",
	Return:             pgtypes.Bool,
	Parameters:         [2]*pgtypes.DoltgresType{pgtypes.Int32, pgtypes.Int64},
	IsNonDeterministic: true,
	Strict:             true,
	Callable: func(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, pid any, timeout any) (any, error) {
		return terminateBackend(ctx, pid.(int32), timeout.(int64))
	},
}

// terminateBackend terminates the backend with the given process ID. If |timeoutMs| is positive, then this waits up
// to that many milliseconds for the backend to exit, returning false (with a warning) if it does not.
func terminateBackend(ctx *sql.Context, pid int32, timeoutMs int64) (any, error) {
	if timeoutMs < 0 {
		return nil, pgerror.New(pgcode.InvalidParameterValue, `"timeout" must not be negative`)
	}
	backend, err := signalableBackend(ctx, pid, true)
	if err != nil || backend == nil {
		return false, err
	}
	backend.Terminate()
	// A backend terminating itself cannot exit until this statement has finished, so there is nothing to wait for
	if timeoutMs == 0 || backend.ID() == ctx.Session.ID() {
		return true, nil
	}
	timer := time.NewTimer(time.Duration(timeoutMs) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-backend.Done():
		return true, nil
	case <-timer.C:
		warn(ctx, fmt.Sprintf("backend with PID %d did not terminate within %d milliseconds", pid, timeoutMs))
		return false, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// signalableBackend returns the backend with the given process ID, after verifying that the current role is allowed
// to cancel its statement or terminate it. If there is no such backend, then a warning is issued and nil is returned,
// matching Postgres.
func signalableBackend(ctx *sql.Context, pid int32, terminate bool) (*backends.Backend, error) {
	var backend *backends.Backend
	if pid > 0 {
		backend, _ = backends.Get(uint32(pid))
	}
	if backend == nil {
		warn(ctx, fmt.Sprintf("PID %d is not a PostgreSQL backend process", pid))
		return nil, nil
	}
	var err error
	auth.LockRead(func() {
		var actor auth.Role
		actor, err = auth.CurrentRoleLocked(ctx)
		if err != nil || actor.IsSuperUser {
			return
		}
		// The target is identified by the ID of the role that authenticated it, as its name may have since been reused.
		// As in Postgres, a role that has since been dropped is not a superuser, and no role inherits its privileges.
		targetID := auth.RoleID(backend.RoleID())
		if target, ok := auth.LookupRoleByID(targetID); ok && target.IsSuperUser {
			if terminate {
				err = pgerror.New(pgcode.InsufficientPrivilege, "must be a superuser to terminate superuser process")
			} else {
				err = pgerror.New(pgcode.InsufficientPrivilege, "must be a superuser to cancel superuser query")
			}
			return
		}
		if auth.InheritsPrivileges(actor.ID(), targetID) {
			return
		}
		// Membership is checked against the built-in role's ID, since a different role could have the same name
		if auth.InheritsPrivileges(actor.ID(), auth.PgSignalBackendRoleID) {
			return
		}
		if terminate {
			err = pgerror.New(pgcode.InsufficientPrivilege,
				"must be a member of the role whose process is being terminated or member of pg_signal_backend")
		} else {
			err = pgerror.New(pgcode.InsufficientPrivilege,
				"must be a member of the role whose query is being canceled or member of pg_signal_backend")
		}
	})
	if err != nil {
		return nil, err
	}
	return backend, nil
}

// warn sends a WARNING to the client.
func warn(ctx *sql.Context, message string) {
	dsess.DSessFromSess(ctx.Session).Notice(&pgproto3.NoticeResponse{
		Severity: "WARNING",
		Code:     pgcode.Warning.String(),
		Message:  message,
	})
}
