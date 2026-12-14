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
	"testing"
)

// TestResultSpoolingSessionSettings checks that encoding result rows doesn't race with the row iterator, which can
// change session settings that the encoding reads while earlier rows are still being encoded.
func TestResultSpoolingSessionSettings(t *testing.T) {
	RunScripts(t, []ScriptTest{{
		Name: "set_config in a projection while dates are encoded",
		Assertions: []ScriptTestAssertion{{
			Query: `SELECT set_config('datestyle', CASE WHEN g % 2 = 0 THEN 'ISO, MDY' ELSE 'SQL, DMY' END, false),
				DATE '2020-01-01' + g
				FROM generate_series(1, 5000) g`,
			SkipResultsCheck: true,
		}},
	}})
}
