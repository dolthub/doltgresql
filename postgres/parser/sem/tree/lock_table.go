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

package tree

// LockMode is the lock mode of a LOCK statement, written as it appears in the statement (e.g. "ACCESS SHARE").
type LockMode string

// The lock modes of a LOCK statement.
const (
	LockModeAccessShare          LockMode = "ACCESS SHARE"
	LockModeRowShare             LockMode = "ROW SHARE"
	LockModeRowExclusive         LockMode = "ROW EXCLUSIVE"
	LockModeShareUpdateExclusive LockMode = "SHARE UPDATE EXCLUSIVE"
	LockModeShare                LockMode = "SHARE"
	LockModeShareRowExclusive    LockMode = "SHARE ROW EXCLUSIVE"
	LockModeExclusive            LockMode = "EXCLUSIVE"
	LockModeAccessExclusive      LockMode = "ACCESS EXCLUSIVE"
)

var _ Statement = &LockTable{}

// LockTable represents a LOCK [TABLE] statement.
type LockTable struct {
	Tables TableNames
	Mode   LockMode
	NoWait bool
}

// Format implements the NodeFormatter interface.
func (node *LockTable) Format(ctx *FmtCtx) {
	ctx.WriteString("LOCK TABLE ")
	ctx.FormatNode(&node.Tables)
	ctx.WriteString(" IN ")
	ctx.WriteString(string(node.Mode))
	ctx.WriteString(" MODE")
	if node.NoWait {
		ctx.WriteString(" NOWAIT")
	}
}

// StatementType implements the Statement interface.
func (*LockTable) StatementType() StatementType { return Ack }

// StatementTag returns a short string identifying the type of statement.
func (*LockTable) StatementTag() string { return "LOCK TABLE" }

// String implements the Statement interface.
func (n *LockTable) String() string { return AsString(n) }
