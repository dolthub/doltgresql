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
	"testing"
	"time"

	"github.com/dolthub/go-mysql-server/sql"
	"github.com/mitchellh/go-ps"
	"github.com/stretchr/testify/require"

	"github.com/dolthub/doltgresql/postgres/parser/pgcode"
)

// TestCastSQLErrorIntegerOutOfRange verifies shared-engine integer overflow uses PostgreSQL's data-exception code.
func TestCastSQLErrorIntegerOutOfRange(t *testing.T) {
	err := sql.ErrIntegerOutOfRange.New("BIGINT", "(value + 1)")
	pgErr := castSQLError(err)
	require.Equal(t, pgcode.NumericValueOutOfRange.String(), pgErr.Code)
}

type fakeProcess struct {
	pid, ppid  int
	executable string
}

func (p fakeProcess) Pid() int           { return p.pid }
func (p fakeProcess) PPid() int          { return p.ppid }
func (p fakeProcess) Executable() string { return p.executable }

func TestHasDebuggerAncestor(t *testing.T) {
	tests := []struct {
		name      string
		processes []fakeProcess
		expected  bool
	}{
		{
			name:      "no debugger",
			processes: []fakeProcess{{10, 5, "go"}, {5, 0, "init"}},
		},
		{
			name:      "debugger is an ancestor",
			processes: []fakeProcess{{10, 5, "bash"}, {5, 1, "dlv.exe"}},
			expected:  true,
		},
		{
			name:      "parent has exited",
			processes: []fakeProcess{{10, 5, "go"}},
		},
		{
			name:      "reused pid makes the ancestry a cycle",
			processes: []fakeProcess{{10, 7, "go"}, {7, 5, "bash"}, {5, 7, "runner"}},
		},
		{
			name:      "process is its own parent",
			processes: []fakeProcess{{10, 10, "go"}},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			findProcess := func(pid int) (ps.Process, error) {
				for _, p := range test.processes {
					if p.pid == pid {
						return p, nil
					}
				}
				return nil, nil
			}
			result := make(chan bool, 1)
			go func() { result <- hasDebuggerAncestor(10, findProcess) }()
			select {
			case actual := <-result:
				require.Equal(t, test.expected, actual)
			case <-time.After(10 * time.Second):
				t.Fatal("did not terminate")
			}
		})
	}
}
