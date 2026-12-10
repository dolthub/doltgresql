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

package node

import (
	"testing"

	"github.com/dolthub/go-mysql-server/sql"
	vitess "github.com/dolthub/vitess/go/vt/sqlparser"
	"github.com/stretchr/testify/require"

	"github.com/dolthub/doltgresql/postgres/parser/sem/tree"
)

func TestExplainAndExecuteDebugString(t *testing.T) {
	ctx := sql.NewEmptyContext()

	execNoParams := &Execute{Name: "repro"}
	require.Equal(t, "EXECUTE repro", execNoParams.DebugString(ctx))

	execWithParams := &Execute{
		Name: "sel",
		Params: []vitess.Expr{
			&vitess.NullVal{},
			vitess.NewIntVal([]byte("42")),
		},
	}
	require.Equal(t, "EXECUTE sel(null, 42)", execWithParams.DebugString(ctx))

	var opts tree.ExplainOptions
	opts.OutputFormat = tree.ExplainFormatJSON
	opts.Flags[tree.ExplainFlagVerbose] = true
	explainExec := &Explain{
		Options: opts,
		Execute: execWithParams,
	}
	require.Equal(t,
		`EXPLAIN(format=JSON, verbose=true, analyze=false)
 └─ EXECUTE sel(null, 42)
`,
		explainExec.DebugString(ctx),
	)
}
