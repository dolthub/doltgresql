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

package tree

var _ Statement = &Call{}

// Call represents a CALL statement.
type Call struct {
	Procedure *FuncExpr
	// Outputs is set when the caller assigns the procedure's output parameters to variables, which is how PL/pgSQL
	// handles CALL. Nil when the output parameters are only returned as a row.
	Outputs *CallOutputs
}

// CallOutputs describes which arguments of a CALL receive the values of the procedure's output parameters.
type CallOutputs struct {
	// Writable holds whether each argument is a variable that may be assigned to. This is set by the caller.
	Writable []bool
	// ArgIdxs holds the index of the argument that receives each output parameter, in the order that the output
	// parameters were declared. This is set once the procedure has been resolved.
	ArgIdxs []int
}

// StatementType implements the interface Statement.
func (c *Call) StatementType() StatementType {
	return Rows
}

// StatementTag implements the interface Statement.
func (c *Call) StatementTag() string {
	return "CALL"
}

// Format implements the interface Statement.
func (c *Call) Format(ctx *FmtCtx) {
	ctx.WriteString("CALL ")
	ctx.FormatNode(c.Procedure)
}

// String implements the interface Statement.
func (c *Call) String() string {
	return AsString(c)
}
