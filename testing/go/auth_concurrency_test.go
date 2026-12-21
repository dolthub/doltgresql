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

package _go

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

// TestAuthenticationConcurrentWithRoleChanges checks that looking up the connecting role during authentication does not
// race with statements that modify roles. An unsynchronized lookup is a concurrent map read and write, which the Go
// runtime treats as a fatal error that ends the server process.
func TestAuthenticationConcurrentWithRoleChanges(t *testing.T) {
	ctx, conn, controller := CreateServer(t, "postgres")
	t.Cleanup(func() {
		conn.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	})
	port := conn.Default.Config().Port

	var stop atomic.Bool
	var logins atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for !stop.Load() {
				// The password is wrong, but the role is looked up before the password is checked.
				c, err := pgx.Connect(context.Background(), fmt.Sprintf("postgres://churn_role:wrong@127.0.0.1:%d/postgres?sslmode=disable", port))
				if err == nil {
					_ = c.Close(context.Background())
				}
				logins.Add(1)
			}
		}()
	}

	for i := 0; i < 50 || logins.Load() < 100; i++ {
		for _, statement := range []string{
			"CREATE ROLE churn_role LOGIN PASSWORD 'password'",
			"ALTER ROLE churn_role PASSWORD 'other'",
			"DROP ROLE churn_role",
		} {
			_, err := conn.Exec(ctx, statement)
			require.NoError(t, err)
		}
	}
	stop.Store(true)
	wg.Wait()

	_, err := conn.Exec(ctx, "SELECT 1")
	require.NoError(t, err)
}
