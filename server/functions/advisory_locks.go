// Copyright 2025 Dolthub, Inc.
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
	"context"
	"fmt"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/dolthub/dolt/go/libraries/doltcore/sqlserver"
	"github.com/dolthub/go-mysql-server/sql"

	"github.com/dolthub/doltgresql/core"
	"github.com/dolthub/doltgresql/server/functions/framework"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// initAdvisoryLockFunctions registers the advisory lock functions to the catalog.
func initAdvisoryLockFunctions() {
	framework.RegisterFunction(pg_advisory_lock_bigint)
	framework.RegisterFunction(pg_advisory_unlock_bigint)
	framework.RegisterFunction(pg_try_advisory_lock_bigint)
	framework.RegisterFunction(pg_advisory_xact_lock_bigint)
	framework.RegisterFunction(pg_try_advisory_xact_lock_bigint)
}

// pg_advisory_xact_lock_bigint obtains an exclusive advisory lock that is
// automatically released when the current transaction ends.
var pg_advisory_xact_lock_bigint = framework.Function1{
	Name:               "pg_advisory_xact_lock",
	Return:             pgtypes.Void,
	Parameters:         [1]*pgtypes.DoltgresType{pgtypes.Int64},
	IsNonDeterministic: true,
	Strict:             true,
	Callable:           pg_advisory_xact_lock_bigint_callable,
}

func pg_advisory_xact_lock_bigint_callable(ctx *sql.Context, _ [2]*pgtypes.DoltgresType, val1 any) (any, error) {
	_, err := acquireTransactionAdvisoryLock(ctx, fmt.Sprintf("%v", val1.(int64)), false)
	return nil, err
}

// pg_try_advisory_xact_lock_bigint attempts to obtain an exclusive,
// transaction-scoped advisory lock without waiting.
var pg_try_advisory_xact_lock_bigint = framework.Function1{
	Name:               "pg_try_advisory_xact_lock",
	Return:             pgtypes.Bool,
	Parameters:         [1]*pgtypes.DoltgresType{pgtypes.Int64},
	IsNonDeterministic: true,
	Strict:             true,
	Callable:           pg_try_advisory_xact_lock_bigint_callable,
}

func pg_try_advisory_xact_lock_bigint_callable(ctx *sql.Context, _ [2]*pgtypes.DoltgresType, val1 any) (any, error) {
	return acquireTransactionAdvisoryLock(ctx, fmt.Sprintf("%v", val1.(int64)), true)
}

func acquireTransactionAdvisoryLock(ctx *sql.Context, lockName string, try bool) (bool, error) {
	lockSubsystem := getLockSubsystem()
	if lockSubsystem == nil {
		return false, errors.Errorf("lock subsystem not available")
	}
	if ctx.GetTransaction() == nil {
		return false, errors.Errorf("transaction-scoped advisory lock requires an active transaction")
	}

	acquired := true
	var err error
	if try {
		acquired, err = lockSubsystem.TryLock(ctx, lockName)
	} else {
		err = waitForAdvisoryLock(ctx, lockSubsystem, lockName)
	}
	if err != nil || !acquired {
		return acquired, err
	}

	// GMS locks are reentrant, so register one matching unlock for every
	// successful acquisition. Transaction callbacks run on both commit and
	// rollback and leave independently acquired session locks untouched.
	err = core.AddTransactionEndCallback(ctx, func() {
		_ = lockSubsystem.Unlock(ctx, lockName)
	})
	if err != nil {
		_ = lockSubsystem.Unlock(ctx, lockName)
		return false, err
	}
	return true, nil
}

// pg_advisory_lock_bigint represents the pg_advisory_lock(bigint) function.
// https://www.postgresql.org/docs/9.1/functions-admin.html#FUNCTIONS-ADVISORY-LOCKS
var pg_advisory_lock_bigint = framework.Function1{
	Name:               "pg_advisory_lock",
	Return:             pgtypes.Bool,
	Parameters:         [1]*pgtypes.DoltgresType{pgtypes.Int64},
	IsNonDeterministic: true,
	Strict:             true,
	Callable: func(ctx *sql.Context, _ [2]*pgtypes.DoltgresType, val1 any) (any, error) {
		return acquireSessionAdvisoryLock(ctx, fmt.Sprintf("%v", val1.(int64)), false)
	},
}

// pg_try_advisory_lock_bigint represents the pg_try_advisory_lock(bigint) function.
// https://www.postgresql.org/docs/9.1/functions-admin.html#FUNCTIONS-ADVISORY-LOCKS
var pg_try_advisory_lock_bigint = framework.Function1{
	Name:               "pg_try_advisory_lock",
	Return:             pgtypes.Bool,
	Parameters:         [1]*pgtypes.DoltgresType{pgtypes.Int64},
	IsNonDeterministic: true,
	Strict:             true,
	Callable: func(ctx *sql.Context, _ [2]*pgtypes.DoltgresType, val1 any) (any, error) {
		return acquireSessionAdvisoryLock(ctx, fmt.Sprintf("%v", val1.(int64)), true)
	},
}

func acquireSessionAdvisoryLock(ctx *sql.Context, lockName string, try bool) (bool, error) {
	lockSubsystem := getLockSubsystem()
	if lockSubsystem == nil {
		return false, errors.Errorf("lock subsystem not available")
	}

	acquired := true
	var err error
	if try {
		acquired, err = lockSubsystem.TryLock(ctx, lockName)
	} else {
		err = waitForAdvisoryLock(ctx, lockSubsystem, lockName)
	}
	if err != nil || !acquired {
		return acquired, err
	}

	if err = core.AddSessionAdvisoryLock(ctx, lockName); err != nil {
		_ = lockSubsystem.Unlock(ctx, lockName)
		return false, err
	}
	return true, nil
}

// advisoryLockPollInterval is how long a blocking advisory lock acquisition waits between attempts.
const advisoryLockPollInterval = time.Millisecond

// waitForAdvisoryLock blocks until the named lock is acquired or the statement's context is done (canceled by the
// client, by another session, or by statement_timeout). Unlike LockSubsystem.Lock, it never acquires the lock after the
// context is done, so a statement that reports cancellation does not leave behind a lock acquired by that call.
func waitForAdvisoryLock(ctx *sql.Context, lockSubsystem *sql.LockSubsystem, lockName string) error {
	var timer *time.Timer
	for {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		acquired, err := lockSubsystem.TryLock(ctx, lockName)
		if err != nil {
			return err
		}
		if acquired {
			// The context may have been canceled while acquiring the lock, in which case the statement is going to
			// report the cancellation, so the lock must not remain held by this call.
			if ctx.Err() != nil {
				_ = lockSubsystem.Unlock(ctx, lockName)
				return context.Cause(ctx)
			}
			return nil
		}
		if timer == nil {
			timer = time.NewTimer(advisoryLockPollInterval)
			defer timer.Stop()
		} else {
			timer.Reset(advisoryLockPollInterval)
		}
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-timer.C:
		}
	}
}

// pg_advisory_unlock_bigint represents the pg_advisory_unlock(bigint) function.
// https://www.postgresql.org/docs/9.1/functions-admin.html#FUNCTIONS-ADVISORY-LOCKS
var pg_advisory_unlock_bigint = framework.Function1{
	Name:               "pg_advisory_unlock",
	Return:             pgtypes.Bool,
	Parameters:         [1]*pgtypes.DoltgresType{pgtypes.Int64},
	IsNonDeterministic: true,
	Strict:             true,
	Callable: func(ctx *sql.Context, _ [2]*pgtypes.DoltgresType, val1 any) (any, error) {
		lockNumericId := val1.(int64)
		lockName := fmt.Sprintf("%v", lockNumericId)

		lockSubsystem := getLockSubsystem()
		if lockSubsystem == nil {
			return false, errors.Errorf("lock subsystem not available")
		}

		hasSessionLock, err := core.HasSessionAdvisoryLock(ctx, lockName)
		if err != nil || !hasSessionLock {
			return false, err
		}

		err = lockSubsystem.Unlock(ctx, lockName)
		if sql.ErrLockDoesNotExist.Is(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if err = core.RemoveSessionAdvisoryLock(ctx, lockName); err != nil {
			return false, err
		}
		return true, nil
	},
}

// getLockSubsystem returns the active lock system for the SQL engine.
func getLockSubsystem() *sql.LockSubsystem {
	engine := sqlserver.GetRunningServer().Engine
	// This should be impossible if the server was initialized correctly, but for some test harnesses we
	// take shortcuts that might invalidate that assumption
	if engine == nil {
		return nil
	}
	return engine.LS
}
