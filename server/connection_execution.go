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
	"context"
	goerrors "errors"
	"fmt"
	"strings"

	"github.com/cockroachdb/errors"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/planbuilder"
	"github.com/dolthub/vitess/go/vt/sqlparser"
	"github.com/jackc/pgx/v5/pgproto3"

	"github.com/dolthub/doltgresql/postgres/parser/parser"
	"github.com/dolthub/doltgresql/postgres/parser/pgcode"
	"github.com/dolthub/doltgresql/postgres/parser/pgerror"
	"github.com/dolthub/doltgresql/postgres/parser/sem/tree"
	"github.com/dolthub/doltgresql/server/ast"
	"github.com/dolthub/doltgresql/server/node"
)

// ConvertedQuery represents PostgreSQL text converted into the engine's statement representation.
type ConvertedQuery struct {
	String       string
	AST          sqlparser.Statement
	StatementTag string
	// NoTransactionBlock names the statement when Postgres refuses to run it inside a transaction block.
	NoTransactionBlock string
	// NumPlaceholders is the highest parameter position (the x in "$x") referenced by the statement.
	NumPlaceholders int
}

// handleQueryOutsideEngine handles statements owned by the connection layer instead of the query engine.
func (h *ConnectionHandler) handleQueryOutsideEngine(query ConvertedQuery, simpleQuery *simpleQueryExecution, formatCodes []int16) (handled bool, endOfMessages bool, err error) {
	if handled, err := h.handleTransactionStatement(query); handled || err != nil {
		return handled, true, err
	}
	if query.NoTransactionBlock != "" && h.isInTransactionBlock(simpleQuery) {
		return true, true, pgerror.Newf(pgcode.ActiveSQLTransaction, "%s cannot run inside a transaction block", query.NoTransactionBlock)
	}

	switch stmt := query.AST.(type) {
	case *sqlparser.Deallocate:
		return true, true, h.deallocatePreparedStatement(stmt.Name, query)
	case sqlparser.InjectedStatement:
		switch injectedStmt := stmt.Statement.(type) {
		case node.DiscardStatement:
			return true, true, h.discardAll(simpleQuery)
		case *node.SetConstraints:
			if err := h.warnOutsideTransactionBlock(query, simpleQuery); err != nil {
				return true, true, err
			}
		case *node.DeclareCursor:
			return true, true, h.declareCursor(injectedStmt, query, simpleQuery)
		case *node.CopyFrom:
			if injectedStmt.Stdin {
				return true, false, h.handleCopyFromStdinQuery(injectedStmt, simpleQuery)
			}
			return true, true, h.handleCopyFromFileQuery(injectedStmt)
		case *node.CopyTo:
			return true, true, h.handleCopyTo(injectedStmt)
		case *node.Execute:
			return true, true, h.executePreparedStatement(injectedStmt, simpleQuery, formatCodes)
		case *node.Explain:
			return true, true, h.explainStatement(injectedStmt, query, formatCodes, simpleQuery == nil)
		}
	}
	return false, true, nil
}

// query runs one converted query and sends its CommandComplete response.
func (h *ConnectionHandler) query(query ConvertedQuery) error {
	rowsAffected := int32(0)
	callback := h.spoolRowsCallback(query, &rowsAffected, false)
	err := h.doltgresHandler.ComQuery(context.Background(), h.mysqlConn, query.String, query.AST, callback)
	if err != nil {
		if strings.HasPrefix(err.Error(), "syntax error at position") {
			return errors.Errorf("This statement is not yet supported")
		}
		return err
	}
	return h.send(makeCommandComplete(query.StatementTag, rowsAffected))
}

// isInTransactionBlock reports whether a transaction block is active as Postgres defines one: an explicit block opened by
// BEGIN, including a failed one, or the implicit block of a simple query with several statements. The implicit
// transaction of an extended-protocol batch is not a transaction block.
func (h *ConnectionHandler) isInTransactionBlock(simpleQuery *simpleQueryExecution) bool {
	return h.state.txState.inExplicitTransactionBlock() || (simpleQuery != nil && h.state.txState == implicitTransactionState)
}

// warnOutsideTransactionBlock warns that a transaction-block-only command ran outside a transaction block.
func (h *ConnectionHandler) warnOutsideTransactionBlock(query ConvertedQuery, simpleQuery *simpleQueryExecution) error {
	if h.isInTransactionBlock(simpleQuery) {
		return nil
	}
	return h.send(&pgproto3.NoticeResponse{
		Severity: string(ErrorResponseSeverity_Warning),
		Code:     pgcode.NoActiveSQLTransaction.String(),
		Message:  fmt.Sprintf("%s can only be used in transaction blocks", query.StatementTag),
	})
}

// discardAll resets all session-local resources and reports completion.
func (h *ConnectionHandler) discardAll(simpleQuery *simpleQueryExecution) error {
	// A multi-statement simple Query message is itself an implicit transaction
	// block, even when DISCARD ALL is its first statement.
	if h.state.txState != idleTransactionState || (simpleQuery != nil && len(simpleQuery.statements) > 1) {
		return pgerror.New(pgcode.ActiveSQLTransaction, "DISCARD ALL cannot run inside a transaction block")
	}
	// The old session cannot end with a command open, so the message's command moves to the new session.
	h.endCommand()
	resetErr := h.doltgresHandler.ComResetConnection(h.mysqlConn)
	if err := h.beginCommand(); err != nil {
		return goerrors.Join(resetErr, err)
	}
	if resetErr != nil {
		return resetErr
	}
	h.state.resetExtendedQueryObjects()
	return h.send(&pgproto3.CommandComplete{CommandTag: []byte("DISCARD ALL")})
}

// warnSetLocalOutsideTransaction reports the PostgreSQL warning for a SET LOCAL
// command that has no surrounding transaction block. The command still runs so
// its usual parameter validation and completion semantics are preserved.
func (h *ConnectionHandler) warnSetLocalOutsideTransaction(query ConvertedQuery, inTransactionBlock bool) error {
	if inTransactionBlock || !isSetLocal(query) {
		return nil
	}
	return h.send(&pgproto3.NoticeResponse{
		Severity: "WARNING",
		Code:     pgcode.NoActiveSQLTransaction.String(),
		Message:  "SET LOCAL can only be used in transaction blocks",
	})
}

func isSetLocal(query ConvertedQuery) bool {
	switch stmt := query.AST.(type) {
	case *sqlparser.Set:
		return len(stmt.Exprs) == 1 && stmt.Exprs[0].Scope == planbuilder.SetScope_TransactionLocal
	case sqlparser.InjectedStatement:
		set, ok := stmt.Statement.(*node.SetSetting)
		return ok && set.Local
	}
	return false
}

// spoolRowsCallback returns an engine callback that writes a statement's result messages.
func (h *ConnectionHandler) spoolRowsCallback(query ConvertedQuery, rows *int32, isExecute bool) func(ctx *sql.Context, res *Result) error {
	reportsRowsAffected := query.StatementTag == "INSERT" || query.StatementTag == "UPDATE" || query.StatementTag == "DELETE" || query.StatementTag == "MOVE"
	hasSentRowDescription := false
	return func(ctx *sql.Context, res *Result) error {
		// This may run on a goroutine other than the session's, so it doesn't use the session: the notices queued while
		// the result's rows were produced come with the result.
		for _, notice := range res.notices {
			backendMsg, ok := notice.(pgproto3.BackendMessage)
			if !ok {
				return fmt.Errorf("unexpected notice message type: %T", notice)
			}
			if err := h.send(backendMsg); err != nil {
				return err
			}
		}

		callWithRowReturned := query.StatementTag == "CALL" && res.RowsAffected != 0
		if returnsRow(query) || callWithRowReturned {
			if (!isExecute && !hasSentRowDescription) || callWithRowReturned {
				hasSentRowDescription = true
				h.backend.Send(&pgproto3.RowDescription{Fields: res.Fields})
			}
			for _, row := range res.Rows {
				h.backend.Send(&pgproto3.DataRow{Values: row.val})
			}
			if err := h.backend.Flush(); err != nil {
				return err
			}
		}

		if reportsRowsAffected {
			*rows = int32(res.RowsAffected)
		} else {
			*rows += int32(len(res.Rows))
		}
		return nil
	}
}

// convertQuery parses PostgreSQL text using this connection's parser options and converts it into engine statements.
func (h *ConnectionHandler) convertQuery(query string) ([]ConvertedQuery, error) {
	s, err := parser.Parse(query)
	if err != nil {
		return nil, err
	}
	if len(s) == 0 {
		return []ConvertedQuery{{String: query}}, nil
	}
	converted := make([]ConvertedQuery, len(s))
	for i := range s {
		vitessAST, err := ast.ConvertWithOptions(s[i], h.convertOptions)
		stmtTag := s[i].AST.StatementTag()
		if err != nil {
			return nil, err
		}
		if vitessAST == nil {
			converted[i] = ConvertedQuery{String: s[i].AST.String(), StatementTag: stmtTag}
		} else {
			converted[i] = ConvertedQuery{String: query, AST: vitessAST, StatementTag: stmtTag, NoTransactionBlock: noTransactionBlock(s[i].AST), NumPlaceholders: s[i].NumPlaceholders}
		}
	}
	return converted, nil
}

// noTransactionBlock returns the name of the statement if Postgres refuses to run it inside a transaction block, and
// an empty string otherwise.
func noTransactionBlock(stmt tree.Statement) string {
	switch stmt := stmt.(type) {
	case *tree.CreateIndex:
		if stmt.Concurrently {
			return "CREATE INDEX CONCURRENTLY"
		}
	case *tree.DropIndex:
		if stmt.Concurrently {
			return "DROP INDEX CONCURRENTLY"
		}
	}
	return ""
}

// makeCommandComplete constructs PostgreSQL's command tag for a completed statement.
func makeCommandComplete(tag string, rows int32) *pgproto3.CommandComplete {
	switch tag {
	case "INSERT":
		// PostgreSQL retains an object-ID field in INSERT tags for protocol compatibility,
		// but always reports zero.
		tag = fmt.Sprintf("INSERT 0 %d", rows)
	case "DELETE", "UPDATE", "MERGE", "SELECT", "CREATE TABLE AS", "MOVE", "FETCH", "COPY":
		tag = fmt.Sprintf("%s %d", tag, rows)
	}
	return &pgproto3.CommandComplete{CommandTag: []byte(tag)}
}

// returnsRow reports whether a statement produces a row set.
func returnsRow(query ConvertedQuery) bool {
	switch query.StatementTag {
	case "SELECT", "SHOW", "FETCH", "EXPLAIN", "SHOW TABLES", "SHOW CREATE", "SHOW INDEXES FROM TABLE", "SHOW DATABASES", "SHOW SCHEMAS":
		return true
	case "INSERT", "UPDATE", "DELETE":
		return hasReturningClause(query.AST)
	default:
		return false
	}
}

// hasReturningClause reports whether a data-modification statement contains RETURNING.
func hasReturningClause(statement sqlparser.Statement) bool {
	hasReturning := false
	sqlparser.Walk(func(node sqlparser.SQLNode) (kontinue bool, err error) {
		switch node := node.(type) {
		case *sqlparser.Update:
			hasReturning = len(node.Returning) > 0
			return !hasReturning, nil
		case *sqlparser.Insert:
			hasReturning = len(node.Returning) > 0
			return !hasReturning, nil
		case *sqlparser.Delete:
			hasReturning = len(node.Returning) > 0
		}
		return true, nil
	}, statement)
	return hasReturning
}
