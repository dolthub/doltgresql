// Copyright 2024 Dolthub, Inc.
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
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime/trace"
	"strings"
	"sync"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/dolthub/dolt/go/libraries/doltcore/sqle/dsess"
	sqle "github.com/dolthub/go-mysql-server"
	"github.com/dolthub/go-mysql-server/server"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/analyzer"
	"github.com/dolthub/go-mysql-server/sql/expression"
	"github.com/dolthub/go-mysql-server/sql/plan"
	"github.com/dolthub/go-mysql-server/sql/types"
	"github.com/dolthub/vitess/go/mysql"
	"github.com/dolthub/vitess/go/vt/sqlparser"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sirupsen/logrus"

	"github.com/dolthub/doltgresql/core"
	"github.com/dolthub/doltgresql/core/id"
	"github.com/dolthub/doltgresql/core/typecollection"
	"github.com/dolthub/doltgresql/server/ast"
	"github.com/dolthub/doltgresql/server/auth"
	"github.com/dolthub/doltgresql/server/backends"
	pgexprs "github.com/dolthub/doltgresql/server/expression"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

var (
	printErrorStackTraces = false
	ForceTextWireFormat   = false
)

const (
	PrintErrorStackTracesEnvKey = "DOLTGRES_PRINT_ERROR_STACK_TRACES"
	ForceTextWireFormatEnvKey   = "DOLTGRES_FORCE_TEXT_WIRE_FORMAT"
)

func init() {
	if _, ok := os.LookupEnv(PrintErrorStackTracesEnvKey); ok {
		printErrorStackTraces = true
	}
	if _, ok := os.LookupEnv(ForceTextWireFormatEnvKey); ok {
		ForceTextWireFormat = true
	}
}

// BindVariables represents arrays of types, format codes and parameters
// used to convert given parameters to binding variables map.
type BindVariables struct {
	varTypes    []uint32
	formatCodes []int16
	parameters  [][]byte
}

// Result represents a query result.
type Result struct {
	Fields       []pgproto3.FieldDescription `json:"fields"`
	Rows         []Row                       `json:"rows"`
	RowsAffected uint64                      `json:"rows_affected"`
	// notices are the notices the session queued before the result's rows were produced. They are taken from the
	// session on the goroutine that uses it, since the result may be sent from another goroutine.
	notices []any
}

// rowValueArena hands out isolated column metadata for result rows. It carves rows from geometrically grown chunks
// and caps speculative capacity for wide rows. It starts over every rowsBatch rows, so a chunk only holds rows of one
// batch.
type rowValueArena struct {
	// rows is the number of rows handed out since the arena last started over.
	rows int
	// cells is the unused tail of the current chunk.
	cells [][]byte
}

// next returns column metadata for the next row.
func (a *rowValueArena) next(columnCount int) [][]byte {
	if columnCount <= 0 {
		return nil
	}
	if a.rows >= rowsBatch {
		*a = rowValueArena{}
	}
	if len(a.cells) < columnCount {
		remainingRows := rowsBatch - a.rows
		// Match the next chunk to the rows already covered, doubling total capacity.
		chunkRows := a.rows + 1
		// Consume the remainder when another geometric chunk would leave a small tail.
		if chunkRows*2 > remainingRows {
			chunkRows = remainingRows
		}
		// Always fit one row, even when its metadata exceeds the chunk budget.
		maxChunkRows := maxRowValueChunkCells / columnCount
		if maxChunkRows < 1 {
			maxChunkRows = 1
		}
		if chunkRows > maxChunkRows {
			chunkRows = maxChunkRows
		}
		a.cells = make([][]byte, chunkRows*columnCount)
	}
	// Clamp capacity so appending cannot overwrite the following row's metadata.
	rowValues := a.cells[:columnCount:columnCount]
	a.cells = a.cells[columnCount:]
	a.rows++
	return rowValues
}

// Row represents a single row value in bytes format.
// |val| represents array of a single row elements,
// which each element value is in byte array format.
type Row struct {
	val [][]byte
}

const (
	rowsBatch = 128
	// maxRowValueChunkCells caps one arena allocation at about 96 KiB on 64-bit platforms.
	maxRowValueChunkCells = 4096
)

// DoltgresHandler is a handler uses SQLe engine directly
// running Doltgres specific queries.
type DoltgresHandler struct {
	e                 *sqle.Engine
	sm                *server.SessionManager
	readTimeout       time.Duration
	encodeLoggedQuery bool
	pgTypeMap         *pgtype.Map
	sel               server.ServerEventListener
}

var _ Handler = &DoltgresHandler{}

// ComBind implements the Handler interface.
func (h *DoltgresHandler) ComBind(ctx context.Context, c *mysql.Conn, query string, parsedQuery mysql.ParsedQuery, bindVars BindVariables, formatCodes []int16) (mysql.BoundQuery, []pgproto3.FieldDescription, error) {
	sqlCtx, err := h.NewContext(ctx, c, query)
	if err != nil {
		return nil, nil, err
	}

	stmt, ok := parsedQuery.(sqlparser.Statement)
	if !ok {
		return nil, nil, errors.Errorf("parsedQuery must be a sqlparser.Statement, but got %T", parsedQuery)
	}

	bvs, err := h.convertBindParameters(sqlCtx, bindVars.varTypes, bindVars.formatCodes, bindVars.parameters)
	if err != nil {
		if printErrorStackTraces {
			fmt.Printf("unable to convert bind params: %+v\n", err)
		}
		return nil, nil, err
	}

	queryPlan, err := h.e.BoundQueryPlan(sqlCtx, query, stmt, bvs)
	if err != nil {
		if printErrorStackTraces {
			fmt.Printf("unable to bind query plan: %+v\n", err)
		}
		return nil, nil, err
	}
	fields, err := schemaToFieldDescriptions(sqlCtx, queryPlan.Schema(sqlCtx), formatCodes)
	return queryPlan, fields, err
}

// ComExecuteBound implements the Handler interface.
func (h *DoltgresHandler) ComExecuteBound(ctx context.Context, conn *mysql.Conn, query string, boundQuery mysql.BoundQuery, formatCodes []int16, callback func(*sql.Context, *Result) error) error {
	analyzedPlan, ok := boundQuery.(sql.Node)
	if !ok {
		return errors.Errorf("boundQuery must be a sql.Node, but got %T", boundQuery)
	}

	// TODO: This technically isn't query start and underestimates query execution time
	start := time.Now()
	if h.sel != nil {
		h.sel.QueryStarted()
	}

	err := h.doQuery(ctx, conn, query, nil, analyzedPlan, h.executeBoundPlan, callback, formatCodes)
	if h.sel != nil {
		h.sel.QueryCompleted(err == nil, time.Since(start))
	}
	if err != nil {
		raisePanicError(err)
		err = castSQLError(err)
	}

	return err
}

// ComPrepareParsed implements the Handler interface. A nil ParsedQuery with a nil error means planning was deferred
// until Bind, so neither the result fields nor the parameter types are known yet.
func (h *DoltgresHandler) ComPrepareParsed(ctx context.Context, c *mysql.Conn, query string, parsed sqlparser.Statement) (mysql.ParsedQuery, []pgproto3.FieldDescription, error) {
	sqlCtx, ok := ctx.(*sql.Context)
	if !ok {
		var err error
		sqlCtx, err = h.NewContext(ctx, c, query)
		if err != nil {
			return nil, nil, err
		}
	}
	if err := installPrivilegeSet(sqlCtx); err != nil {
		return nil, nil, err
	}

	node, err := h.e.PrepareParsedQuery(sqlCtx, query, query, parsed)
	if err != nil {
		// Table functions such as dolt_diff() derive their schema from their argument values, so they cannot be
		// planned before parameters are bound. Planning is deferred to Bind, which plans with the bound values.
		if isUnboundTableFunctionParameterError(err) && hasTableFunctionParameter(parsed) {
			logrus.WithField("query", query).Debugf("deferring prepare until bind: %s", err.Error())
			return nil, nil, nil
		}
		if printErrorStackTraces {
			fmt.Printf("unable to prepare query: %+v\n", err)
		}
		logrus.WithField("query", query).Errorf("unable to prepare query: %s", err.Error())
		return nil, nil, castSQLError(err)
	}
	// Always attempt analysis to get correct column names for Describe(statement) responses.
	// When bind variables are present the analyzer may fail or produce an inaccurate schema;
	// in that case we fall back to the unanalyzed node rather than propagating the error —
	// the real analysis with bound values happens later during Bind/Execute.
	//
	// Importantly, we return the pre-analysis node regardless of whether analysis succeeded.
	// The analyzed plan is used only for schema/column-name determination; the unanalyzed node
	// must be returned so that the caller can still find BindVar expressions via
	// extractBindVarTypes (the analyzer replaces them with typed expressions).
	analyzed := node
	if attemptedAnalysis, analyzeErr := h.e.Analyzer.Analyze(sqlCtx, node, nil, nil); analyzeErr == nil {
		analyzed = attemptedAnalysis
	}

	var fields []pgproto3.FieldDescription
	// The query is not a SELECT statement if it corresponds to an OK result.
	if nodeReturnsOkResultSchema(sqlCtx, analyzed) {
		fields = []pgproto3.FieldDescription{
			{
				Name:         []byte("Rows"),
				DataTypeOID:  id.Cache().ToOID(pgtypes.Int32.ID.AsId()),
				DataTypeSize: int16(pgtypes.Int32.MaxTextResponseByteLength(nil)),
			},
		}
	} else {
		fields, err = schemaToFieldDescriptions(sqlCtx, analyzed.Schema(sqlCtx), nil)
		if err != nil {
			return nil, nil, err
		}
	}
	// Return the pre-analysis node so callers can still find BindVar expressions.
	// The analyzed plan was only needed to determine column names for the fields above.
	return node, fields, nil
}

// ComQuery implements the Handler interface.
func (h *DoltgresHandler) ComQuery(ctx context.Context, c *mysql.Conn, query string, parsed sqlparser.Statement, callback func(*sql.Context, *Result) error) error {
	// TODO: This technically isn't query start and underestimates query execution time
	start := time.Now()
	if h.sel != nil {
		h.sel.QueryStarted()
	}

	err := h.doQuery(ctx, c, query, parsed, nil, h.executeQuery, callback, nil)
	if h.sel != nil {
		h.sel.QueryCompleted(err == nil, time.Since(start))
	}
	if err != nil {
		raisePanicError(err)
		err = castSQLError(err)
	}

	return err
}

// ComResetConnection implements the Handler interface. It replaces the connection's session, so it must be called
// while the session has no command open.
func (h *DoltgresHandler) ComResetConnection(c *mysql.Conn) error {
	logrus.WithField("connectionId", c.ConnectionID).Debug("COM_RESET_CONNECTION command received")
	oldIdentity, err := core.IdentityFromSession(h.sm.GetSession(c))
	if err != nil {
		return err
	}
	principal := oldIdentity.AuthenticatedRole()
	principalSuperuser := oldIdentity.AuthenticatedSuperuser()

	// Grab the currently selected database name
	db := h.sm.GetCurrentDB(c)

	// Dispose of the connection's current session
	h.releaseSessionLocks(c)
	h.e.CloseSession(c.ConnectionID)

	ctx := context.Background()

	// Create a new session and set the current database
	err = h.sm.NewSession(ctx, c)
	if err != nil {
		return err
	}
	if err = core.InitializeIdentityOnSession(h.sm.GetSession(c), principal, principalSuperuser); err != nil {
		return err
	}
	auth.InstallDoltPrincipalProvider(h.sm.GetSession(c))
	return h.sm.SetDB(ctx, c, db)
}

// ConnectionClosed implements the Handler interface.
func (h *DoltgresHandler) ConnectionClosed(c *mysql.Conn) {
	defer func() {
		if h.sel != nil {
			h.sel.ClientDisconnected()
		}
	}()

	defer h.sm.RemoveConn(c)
	defer h.e.CloseSession(c.ConnectionID)

	h.releaseSessionLocks(c)

	logrus.WithField(sql.ConnectionIdLogField, c.ConnectionID).Infof("ConnectionClosed")
}

// NewConnection implements the Handler interface.
func (h *DoltgresHandler) NewConnection(c *mysql.Conn) {
	if h.sel != nil {
		h.sel.ClientConnected()
	}

	h.sm.AddConn(c)
	h.e.Variables().Status.IncrementGlobal("Connections", 1)

	c.DisableClientMultiStatements = true // TODO: h.disableMultiStmts
	logrus.WithField(sql.ConnectionIdLogField, c.ConnectionID).WithField("DisableClientMultiStatements", c.DisableClientMultiStatements).Infof("NewConnection")
}

// NewContext implements the Handler interface.
func (h *DoltgresHandler) NewContext(ctx context.Context, c *mysql.Conn, query string) (*sql.Context, error) {
	sqlCtx, err := h.sm.NewContextWithQuery(ctx, c, query)
	if err != nil {
		return nil, err
	}
	if err = installPrivilegeSet(sqlCtx); err != nil {
		return nil, err
	}
	return sqlCtx, nil
}

func installPrivilegeSet(ctx *sql.Context) error {
	privilegeSet, err := auth.NewPrivilegeSetLayer(ctx)
	if err != nil {
		return err
	}
	ctx.SetPrivilegeSet(privilegeSet, 1)
	return nil
}

// convertBindParameters handles the conversion from bind parameters to variable values.
func (h *DoltgresHandler) convertBindParameters(ctx *sql.Context, types []uint32, formatCodes []int16, values [][]byte) (map[string]sqlparser.Expr, error) {
	bindings := make(map[string]sqlparser.Expr, len(values))
	// It's valid to send just one format code that should be used by all values, so we extend the slice in that case
	formatCodes, err := extendFormatCodes(len(values), formatCodes)
	if err != nil {
		return nil, err
	}
	// The types collection is loaded lazily: fetching it requires the current database to be backed by a Doltgres
	// root, which isn't the case for Dolt's synthetic databases (e.g. dolt_cluster), and statements without bind
	// parameters never need it.
	var typeColl *typecollection.TypeCollection
	if len(values) > 0 {
		typeColl, err = core.GetTypesCollectionFromContext(ctx, "")
		if err != nil {
			return nil, err
		}
	}
	// Each bound value needs a type, so a statement whose parameters were not all found cannot be bound.
	if len(types) < len(values) {
		return nil, errors.Errorf("bind message supplies %d parameters, but the prepared statement has %d", len(values), len(types))
	}
	for i := range values {
		formatCode := formatCodes[i]
		dgType, err := typeColl.GetType(ctx, id.Type(id.Cache().ToInternal(types[i])))
		if err != nil {
			return nil, err
		}
		if values[i] != nil {
			if formatCode == 0 {
				v, err := dgType.IoInput(ctx, string(values[i]))
				if err != nil {
					return nil, err
				}
				bindings[fmt.Sprintf("v%d", i+1)] = sqlparser.InjectedExpr{Expression: pgexprs.NewUnsafeLiteral(v, dgType)}
			} else {
				v, err := dgType.CallReceive(ctx, values[i])
				if err != nil {
					return nil, err
				}
				bindings[fmt.Sprintf("v%d", i+1)] = sqlparser.InjectedExpr{Expression: pgexprs.NewUnsafeLiteral(v, dgType)}
			}
		} else {
			bindings[fmt.Sprintf("v%d", i+1)] = sqlparser.InjectedExpr{Expression: pgexprs.NewUnsafeLiteral(nil, dgType)}
		}
	}
	return bindings, nil
}

var queryLoggingRegex = regexp.MustCompile(`[\r\n\t ]+`)

func (h *DoltgresHandler) doQuery(ctx context.Context, c *mysql.Conn, query string, parsed sqlparser.Statement, analyzedPlan sql.Node, queryExec QueryExecutor, callback func(*sql.Context, *Result) error, formatCodes []int16) (err error) {
	sqlCtx, err := h.NewContext(ctx, c, query)
	if err != nil {
		return err
	}
	// The root span for the query covers everything until doQuery returns.
	span, sqlCtx := sqlCtx.Span("query")
	defer span.End()

	start := time.Now()
	var queryStrToLog string
	if h.encodeLoggedQuery {
		queryStrToLog = base64.StdEncoding.EncodeToString([]byte(query))
	} else if logrus.IsLevelEnabled(logrus.DebugLevel) {
		// this is expensive, so skip this unless we're logging at DEBUG level
		queryStrToLog = string(queryLoggingRegex.ReplaceAll([]byte(query), []byte(" ")))
	}

	if queryStrToLog != "" {
		sqlCtx.SetLogger(sqlCtx.GetLogger().WithField("query", queryStrToLog))
	}
	sqlCtx.GetLogger().Debugf("Starting query")
	sqlCtx.GetLogger().Tracef("beginning execution")

	// TODO: it would be nice to put this logic in the engine, not the handler, but we don't want the process to be
	//  marked done until we're done spooling rows over the wire
	lgr := sqlCtx.GetLogger()
	sqlCtx, err = sqlCtx.ProcessList.BeginQuery(sqlCtx, query)
	if err != nil {
		lgr.WithError(err).Warn("error running query; could not open process list context")
		return err
	}
	defer sqlCtx.ProcessList.EndQuery(sqlCtx)

	// The statement may be canceled by the client, by another session, or by statement_timeout. In those cases, the
	// statement's error is replaced with the reason for its cancellation.
	timeout, err := statementTimeout(sqlCtx)
	if err != nil {
		return err
	}
	backend, _ := backends.Get(c.ConnectionID)
	stmtCtx, endStatement := backend.BeginStatement(sqlCtx, timeout)
	defer endStatement()
	sqlCtx = sqlCtx.WithContext(stmtCtx)
	defer func() {
		err = backends.StatementError(stmtCtx, err)
	}()

	schema, rowIter, qFlags, err := queryExec(sqlCtx, query, parsed, analyzedPlan)
	if err != nil {
		if printErrorStackTraces {
			fmt.Printf("error running query: %+v\n", err)
		}
		sqlCtx.GetLogger().WithError(err).Warn("error running query")
		return err
	}

	// create result before goroutines to avoid |ctx| racing
	var r *Result
	var processedAtLeastOneBatch bool

	// zero/single return schema use spooling shortcut
	if types.IsOkResultSchema(schema) {
		r, err = resultForOkIter(sqlCtx, rowIter)
		if err != nil {
			return err
		}
	} else if schema == nil {
		r, err = resultForEmptyIter(sqlCtx, rowIter)
		if err != nil {
			return err
		}
	} else {
		// Normalize wire format codes into one canonical per-column slice for result encoding.
		formatCodes, err = extendFormatCodes(len(schema), formatCodes)
		if err != nil {
			closeResultIter(sqlCtx, rowIter, &err)
			return err
		}
		resultFields, err := schemaToFieldDescriptions(sqlCtx, schema, formatCodes)
		if err != nil {
			closeResultIter(sqlCtx, rowIter, &err)
			return err
		}
		if analyzer.FlagIsSet(qFlags, sql.QFlagMax1Row) {
			r, err = resultForMax1RowIter(sqlCtx, schema, rowIter, resultFields, formatCodes)
		} else {
			r, processedAtLeastOneBatch, err = h.resultForDefaultIter(sqlCtx, schema, rowIter, callback, resultFields, formatCodes)
		}
		if err != nil {
			return err
		}
	}

	sqlCtx.GetLogger().Debugf("Query finished in %d ms", time.Since(start).Milliseconds())

	// processedAtLeastOneBatch means we already called callback() at least
	// once, so no need to call it if RowsAffected == 0.
	if r != nil && (r.RowsAffected == 0 && processedAtLeastOneBatch) {
		return nil
	}

	if r != nil {
		r.notices = append(r.notices, takeNotices(sqlCtx)...)
	}
	return callback(sqlCtx, r)
}

// statementTimeout returns the session's statement_timeout, where zero means that there is no timeout.
func statementTimeout(ctx *sql.Context) (time.Duration, error) {
	val, err := ctx.GetSessionVariable(ctx, "statement_timeout")
	if err != nil {
		return 0, err
	}
	var ms int64
	switch val := val.(type) {
	case int64:
		ms = val
	case int32:
		ms = int64(val)
	case int:
		ms = int64(val)
	case int8:
		ms = int64(val)
	case int16:
		ms = int64(val)
	case uint64:
		ms = int64(val)
	case uint32:
		ms = int64(val)
	default:
		return 0, errors.Errorf("unexpected type for statement_timeout: %T", val)
	}
	return time.Duration(ms) * time.Millisecond, nil
}

// QueryExecutor is a function that executes a query and returns the result as a schema and iterator. Either of
// |parsed| or |analyzed| can be nil depending on the use case
type QueryExecutor func(ctx *sql.Context, query string, parsed sqlparser.Statement, analyzed sql.Node) (sql.Schema, sql.RowIter, *sql.QueryFlags, error)

// executeQuery is a QueryExecutor that calls QueryWithBindings on the given engine using the given query and parsed
// statement, which may be nil.
func (h *DoltgresHandler) executeQuery(ctx *sql.Context, query string, parsed sqlparser.Statement, _ sql.Node) (sql.Schema, sql.RowIter, *sql.QueryFlags, error) {
	return h.e.QueryWithBindings(ctx, query, parsed, nil, nil)
}

// executeBoundPlan is a QueryExecutor that calls QueryWithBindings on the given engine using the given query and parsed
// statement, which may be nil.
func (h *DoltgresHandler) executeBoundPlan(ctx *sql.Context, query string, _ sqlparser.Statement, plan sql.Node) (sql.Schema, sql.RowIter, *sql.QueryFlags, error) {
	return h.e.PrepQueryPlanForExecution(ctx, query, plan, nil)
}

// releaseSessionLocks releases the locks held by the connection's session before the session ends, in a command of
// its own. It must be called while the session has no command open. A connection that closes before authentication
// has no session, and so holds no locks.
func (h *DoltgresHandler) releaseSessionLocks(c *mysql.Conn) {
	session := h.sm.GetSession(c)
	if session == nil {
		return
	}
	if err := sql.SessionCommandBegin(session); err != nil {
		logrus.Errorf("unable to release all locks on session close: %s", err)
		return
	}
	defer sql.SessionCommandEnd(session)
	h.maybeReleaseAllLocks(c)
}

// maybeReleaseAllLocks makes a best effort attempt to release all locks on the given connection. If the attempt fails,
// an error is logged but not returned.
func (h *DoltgresHandler) maybeReleaseAllLocks(c *mysql.Conn) {
	if ctx, err := h.sm.NewContextWithQuery(context.Background(), c, ""); err != nil {
		logrus.Errorf("unable to release all locks on session close: %s", err)
		logrus.Errorf("unable to unlock tables on session close: %s", err)
	} else {
		_, err = h.e.LS.ReleaseAll(ctx)
		if err != nil {
			logrus.Errorf("unable to release all locks on session close: %s", err)
		}
		if err = h.e.Analyzer.Catalog.UnlockTables(ctx, c.ConnectionID); err != nil {
			logrus.Errorf("unable to unlock tables on session close: %s", err)
		}
	}
}

// nodeReturnsOkResultSchema returns whether the node returns OK result or the schema is OK result schema.
// These nodes will eventually return an OK result, but their intermediate forms here return a different schema
// than they will at execution time.
func nodeReturnsOkResultSchema(ctx *sql.Context, node sql.Node) bool {
	switch n := node.(type) {
	case *plan.InsertInto:
		return len(n.Returning) == 0
	case *plan.Update:
		return len(n.Returning) == 0
	case *plan.DeleteFrom, *plan.UpdateJoin:
		return true
	}
	return types.IsOkResultSchema(node.Schema(ctx))
}

// extendFormatCodes ensures that the given format codes match the expected field length by extending the short-form
// variant (or returning the full-form as-is).
func extendFormatCodes(fieldLength int, formatCodes []int16) ([]int16, error) {
	if !ForceTextWireFormat && len(formatCodes) > 0 {
		// It's valid to send just one format code that should be used by all values, so we extend the slice in that case
		if len(formatCodes) < fieldLength {
			if len(formatCodes) > 1 {
				return nil, errors.Errorf(`format codes have length "%d" but fields have length "%d"`, len(formatCodes), fieldLength)
			}
			newFormatCodes := make([]int16, fieldLength)
			for i := range newFormatCodes {
				newFormatCodes[i] = formatCodes[0]
			}
			return newFormatCodes, nil
		} else {
			return formatCodes, nil
		}
	} else {
		// This defaults to zero, which means all format codes represent the "text" option
		return make([]int16, fieldLength), nil
	}
}

func schemaToFieldDescriptions(ctx *sql.Context, s sql.Schema, formatCodes []int16) ([]pgproto3.FieldDescription, error) {
	var err error
	formatCodes, err = extendFormatCodes(len(s), formatCodes)
	if err != nil {
		return nil, err
	}

	fields := make([]pgproto3.FieldDescription, len(s))
	for i, c := range s {
		var oid uint32
		var typmod = int32(-1)

		var err error
		colName := c.Name
		// Translate the internal sentinel aliases set by nodeSelectExprs for unaliased string
		// literals back to Postgres's ?column? placeholder.
		if strings.HasPrefix(colName, ast.UnknownColSentinelPrefix) {
			colName = "?column?"
		}
		dataTypeSize := int16(c.Type.MaxTextResponseByteLength(ctx))
		tableAttributeNumber := uint16(i + 1) // TODO: this should be based on the actual table field index, not the return schema
		if doltgresType, ok := c.Type.(*pgtypes.DoltgresType); ok {
			if doltgresType.ID == pgtypes.Unknown.ID {
				// The `unknown` type is always converted to `text` on output since they're binary coercible.
				// No function or column returns `unknown`, so this is always a raw string literal from the query.
				// Column naming (alias vs ?column?) is handled in nodeSelectExprs; preserve whatever name
				// was set there.
				doltgresType = pgtypes.Text
				dataTypeSize = int16(doltgresType.MaxTextResponseByteLength(ctx))
				tableAttributeNumber = 0
			}
			if doltgresType.TypType == pgtypes.TypeType_Domain {
				oid = id.Cache().ToOID(doltgresType.BaseTypeType.ID.AsId())
			} else {
				oid = id.Cache().ToOID(doltgresType.ID.AsId())
			}
			typmod = doltgresType.GetAttTypMod() // pg_attribute.atttypmod
		} else {
			oid, err = VitessTypeToObjectID(c.Type)
			if err != nil {
				panic(err)
			}
		}

		fields[i] = pgproto3.FieldDescription{
			Name:                 []byte(colName),
			TableOID:             uint32(0),
			TableAttributeNumber: tableAttributeNumber,
			DataTypeOID:          oid,
			DataTypeSize:         dataTypeSize,
			TypeModifier:         typmod,
			Format:               formatCodes[i],
		}
	}

	return fields, nil
}

// resultForOkIter reads a maximum of one result row from a result iterator.
func resultForOkIter(ctx *sql.Context, iter sql.RowIter) (_ *Result, err error) {
	defer trace.StartRegion(ctx, "DoltgresHandler.resultForOkIter").End()
	defer closeResultIter(ctx, iter, &err)

	row, err := iter.Next(ctx)
	if err != nil {
		if printErrorStackTraces {
			fmt.Printf("row: %+v\n", err)
		}
		return nil, err
	}
	_, err = iter.Next(ctx)
	if err != io.EOF {
		return nil, errors.Errorf("result schema iterator returned more than one row")
	}

	return &Result{
		RowsAffected: row[0].(types.OkResult).RowsAffected,
	}, nil
}

// resultForEmptyIter ensures that an expected empty iterator returns no rows.
func resultForEmptyIter(ctx *sql.Context, iter sql.RowIter) (_ *Result, err error) {
	defer trace.StartRegion(ctx, "DoltgresHandler.resultForEmptyIter").End()
	defer closeResultIter(ctx, iter, &err)
	if _, err := iter.Next(ctx); err != io.EOF {
		return nil, errors.Errorf("result schema iterator returned more than zero rows")
	}
	return &Result{Fields: nil}, nil
}

// resultForMax1RowIter ensures that an empty iterator returns at most one row
func resultForMax1RowIter(ctx *sql.Context, schema sql.Schema, iter sql.RowIter, resultFields []pgproto3.FieldDescription, formatCodes []int16) (*Result, error) {
	defer trace.StartRegion(ctx, "DoltgresHandler.resultForMax1RowIter").End()
	row, ok, err := readMax1Row(ctx, iter)
	if err != nil {
		return nil, err
	}
	if !ok {
		return &Result{Fields: resultFields}, nil
	}

	outputRow, err := rowToBytes(ctx, schema, row, formatCodes)
	if err != nil {
		return nil, err
	}

	ctx.GetLogger().Tracef("spooling result row %s", outputRow)

	return &Result{Fields: resultFields, Rows: []Row{{outputRow}}, RowsAffected: 1}, nil
}

// readMax1Row reads the row of |iter|, which returns at most one, and closes |iter|. It returns false if there is no
// row.
func readMax1Row(ctx *sql.Context, iter sql.RowIter) (_ sql.Row, _ bool, err error) {
	defer closeResultIter(ctx, iter, &err)
	row, err := iter.Next(ctx)
	if err == io.EOF {
		return nil, false, nil
	} else if err != nil {
		return nil, false, err
	}
	if _, err = iter.Next(ctx); err != io.EOF {
		return nil, false, errors.Errorf("result max1Row iterator returned more than one row")
	}
	return row, true, nil
}

// closeResultIter closes |iter|, setting |err| to the error from Close if it holds none. Closing the iterator ends
// the statement and its autocommit transaction, so it has to happen whether or not the results were read.
func closeResultIter(ctx *sql.Context, iter sql.RowIter, err *error) {
	if closeErr := iter.Close(ctx); closeErr != nil && *err == nil {
		*err = closeErr
	}
}

// resultForDefaultIter reads batches of rows from the iterator
// and writes results into the callback function.
func (h *DoltgresHandler) resultForDefaultIter(ctx *sql.Context, schema sql.Schema, iter sql.RowIter, callback func(*sql.Context, *Result) error, resultFields []pgproto3.FieldDescription, formatCodes []int16) (*Result, bool, error) {
	defer trace.StartRegion(ctx, "DoltgresHandler.resultForDefaultIter").End()

	// A recovered panic is reported to the client like an escaped panic; see raisePanicError.
	pan2err := func(err *error) {
		if HandlePanics {
			if r := recover(); r != nil {
				*err = newRecoveredPanic(r)
			}
		}
	}

	// The session isn't safe for concurrent use, so the goroutine that reads the row iterator is the only one here that
	// may use it. Rows are encoded on the batching goroutine when every column can be encoded without the session, and
	// on the iterator's goroutine otherwise. This is decided before any row is read.
	encodeOffSession := encodesWithoutSession(ctx, schema, formatCodes)

	wg := sync.WaitGroup{}
	wg.Add(3)
	eg, ctx := ctx.NewErrgroup()
	// The batching and sending goroutines get contexts whose sessions fail any use, rather than racing with the
	// iterator's goroutine.
	encodeSess := &sessionlessEncoding{logger: ctx.GetLogger()}
	encodeCtx := ctx.WithContext(ctx.Context)
	encodeCtx.Session = encodeSess
	sendCtx := ctx.WithContext(ctx.Context)
	sendCtx.Session = &sessionlessEncoding{logger: encodeSess.logger}

	// Read rows off the row iterator and send them to the row channel, encoded unless encodeOffSession is set.
	var rowChan = make(chan spooledRow, 512)
	eg.Go(func() (err error) {
		defer pan2err(&err)
		defer wg.Done()
		defer close(rowChan)
		var arena rowValueArena
		for {
			select {
			case <-ctx.Done():
				return context.Cause(ctx)
			default:
				row, iErr := iter.Next(ctx)
				if iErr == io.EOF {
					return nil
				}
				if iErr != nil {
					return iErr
				}
				r := spooledRow{notices: takeNotices(ctx)}
				if types.IsOkResult(row) {
					result := row[0].(types.OkResult)
					r.ok = &result
				} else if encodeOffSession {
					// Each row is encoded with the settings in effect when it was produced, as Postgres does, since
					// the row's own expressions may have changed them.
					if r.cfg, err = core.GetOutputConfig(ctx); err != nil {
						return err
					}
					r.row = row
				} else {
					r.encoded = arena.next(len(schema))
					if err = rowToBytesInto(ctx, schema, row, formatCodes, r.encoded); err != nil {
						return err
					}
					ctx.GetLogger().Tracef("spooling result row %s", r.encoded)
				}
				select {
				case rowChan <- r:
				case <-ctx.Done():
					return nil
				}
			}
		}
	})

	// Default waitTime is one minute if there is no timeout configured, in which case
	// it will loop to iterate again unless the socket died by the OS timeout or other problems.
	// If there is a timeout, it will be enforced to ensure that Vitess has a chance to
	// call DoltgresHandler.CloseConnection()
	waitTime := 1 * time.Minute
	if h.readTimeout > 0 {
		waitTime = h.readTimeout
	}
	timer := time.NewTimer(waitTime)
	defer timer.Stop()

	// Drain rows from rowChan, convert any that aren't yet to wire format, and send them to resChan
	var resChan = make(chan *Result, 4)
	var res *Result
	eg.Go(func() (err error) {
		defer pan2err(&err)
		defer wg.Done()
		defer close(resChan)
		var arena rowValueArena
		for {
			if res == nil {
				res = &Result{
					Fields: resultFields,
					Rows:   make([]Row, 0, rowsBatch),
				}
			}

			select {
			case <-encodeCtx.Done():
				return context.Cause(encodeCtx)

			case <-timer.C:
				if h.readTimeout != 0 {
					// Cancel and return so Vitess can call the CloseConnection callback
					encodeCtx.GetLogger().Tracef("connection timeout")
					return errors.Errorf("row read wait bigger than connection timeout")
				}

			case r, ok := <-rowChan:
				if !ok {
					return nil
				}

				res.notices = append(res.notices, r.notices...)
				if r.ok != nil {
					if res.RowsAffected > 0 {
						panic("Got OkResult mixed with RowResult")
					}
					res.Fields = nil
					res.Rows = nil
					res.RowsAffected = r.ok.RowsAffected
					continue
				}

				outputRow := r.encoded
				if r.cfg != nil {
					outputRow = arena.next(len(schema))
					encodeSess.cfg = r.cfg
					if rErr := rowToBytesInto(encodeCtx, schema, r.row, formatCodes, outputRow); rErr != nil {
						return rErr
					}
					encodeCtx.GetLogger().Tracef("spooling result row %s", outputRow)
				}
				res.Rows = append(res.Rows, Row{outputRow})
				res.RowsAffected++

				if res.RowsAffected == rowsBatch {
					select {
					case <-encodeCtx.Done():
						return context.Cause(encodeCtx)
					case resChan <- res:
						res = nil
					}
				}
			}
			timer.Reset(waitTime)
		}
	})

	// Drain Result from resChan and call callback
	var processedAtLeastOneBatch bool
	eg.Go(func() (err error) {
		defer pan2err(&err)
		defer wg.Done()
		for {
			select {
			case <-sendCtx.Done():
				return context.Cause(sendCtx)
			case r, ok := <-resChan:
				if !ok {
					return nil
				}
				processedAtLeastOneBatch = true
				cErr := callback(sendCtx, r)
				if cErr != nil {
					return cErr
				}
			}
		}
	})

	// Close() kills this PID in the process list,
	// wait until all rows have be sent over the wire
	eg.Go(func() (err error) {
		defer pan2err(&err)
		wg.Wait()
		return iter.Close(ctx)
	})

	err := eg.Wait()
	if err != nil {
		requeueUnsentNotices(ctx, resChan, res, rowChan)
		if printErrorStackTraces {
			fmt.Printf("error running query: %+v\n", err)
		}
		ctx.GetLogger().WithError(err).Warn("error running query")
		return nil, false, err
	}

	return res, processedAtLeastOneBatch, nil
}

// requeueUnsentNotices puts the notices of rows that were never sent back in the session, ahead of any queued since,
// as if they had never been taken. It must run on the goroutine that uses the session, once the spooling goroutines
// have closed |resChan| and |rowChan|.
func requeueUnsentNotices(ctx *sql.Context, resChan <-chan *Result, res *Result, rowChan <-chan spooledRow) {
	var notices []any
	for r := range resChan {
		notices = append(notices, r.notices...)
	}
	if res != nil {
		notices = append(notices, res.notices...)
	}
	for r := range rowChan {
		notices = append(notices, r.notices...)
	}
	sess, ok := ctx.Session.(*dsess.DoltSession)
	if !ok || len(notices) == 0 {
		return
	}
	notices = append(notices, sess.Notices()...)
	sess.ClearNotices()
	for _, notice := range notices {
		sess.Notice(notice)
	}
}

// spooledRow is a result row read from the row iterator, along with the notices the session queued while it was
// produced. It is an OK result that replaces the current batch, a row in wire format, or a row to be encoded with the
// OutputConfig the session had when it was produced.
type spooledRow struct {
	ok      *types.OkResult
	encoded [][]byte
	row     sql.Row
	cfg     *core.OutputConfig
	notices []any
}

// encodesWithoutSession returns whether every column of a result can be encoded without the session, given the
// OutputConfig in effect when each row was produced. When it returns true, it has resolved each column's output or send
// function, which may use the session. It must be called on the goroutine that uses the session.
func encodesWithoutSession(ctx *sql.Context, schema sql.Schema, formatCodes []int16) bool {
	if len(schema) == 0 || len(formatCodes) != len(schema) {
		return false
	}
	for _, col := range schema {
		if !columnEncodesWithoutSession(col.Type) {
			return false
		}
	}
	for i, col := range schema {
		t, ok := col.Type.(*pgtypes.DoltgresType)
		if !ok {
			// A GMS number type is written as text without any function, and in binary with the send function of the
			// Doltgres type it is converted to.
			if formatCodes[i] != 1 {
				continue
			}
			t = pgtypes.FromGmsType(col.Type)
		}
		if formatCodes[i] == 1 {
			t.WarmSend(ctx)
		} else {
			t.WarmOutput(ctx)
		}
	}
	return true
}

// columnEncodesWithoutSession returns whether values of a result column's type can be encoded without the session.
// Besides the Doltgres types that allow it, GMS number types can: they read nothing from the session as text, and in
// binary they are converted to Doltgres number types. Other GMS types can't, since GMS string types read the session's
// character set.
func columnEncodesWithoutSession(typ sql.Type) bool {
	switch t := typ.(type) {
	case *pgtypes.DoltgresType:
		return t.EncodesWithoutSession()
	case types.NumberTypeImpl_, types.DecimalType_:
		return true
	default:
		return false
	}
}

// takeNotices removes and returns the notices queued in the session. It must run on the goroutine that uses the
// session.
func takeNotices(ctx *sql.Context) []any {
	sess, ok := ctx.Session.(*dsess.DoltSession)
	if !ok {
		return nil
	}
	notices := sess.Notices()
	if len(notices) > 0 {
		sess.ClearNotices()
	}
	return notices
}

// sessionlessEncoding is the session of the contexts that result rows are encoded and sent with on goroutines other
// than the session's. It answers only with its logger and with the OutputConfig of the row being encoded. Every other
// use panics, since the embedded Session is nil: using the real session there would race with the goroutine that
// does. Such a panic means encodesWithoutSession allowed a type it shouldn't have, and is handled like any other.
type sessionlessEncoding struct {
	sql.Session
	cfg    *core.OutputConfig
	logger *logrus.Entry
}

var _ core.OutputConfigSnapshot = (*sessionlessEncoding)(nil)

// OutputConfigSnapshot implements core.OutputConfigSnapshot.
func (s *sessionlessEncoding) OutputConfigSnapshot() *core.OutputConfig {
	return s.cfg
}

// GetLogger implements sql.Session.
func (s *sessionlessEncoding) GetLogger() *logrus.Entry {
	return s.logger
}

func rowToBytes(ctx *sql.Context, s sql.Schema, row sql.Row, formatCodes []int16) ([][]byte, error) {
	if len(row) == 0 {
		return nil, nil
	}
	if len(s) == 0 {
		// should not happen
		return nil, errors.Errorf("received empty schema")
	}
	formatCodes, err := extendFormatCodes(len(row), formatCodes)
	if err != nil {
		return nil, err
	}
	o := make([][]byte, len(row))
	if err = rowToBytesInto(ctx, s, row, formatCodes, o); err != nil {
		return nil, err
	}
	return o, nil
}

// rowToBytesInto encodes a row into caller-owned column metadata.
func rowToBytesInto(ctx *sql.Context, s sql.Schema, row sql.Row, formatCodes []int16, o [][]byte) error {
	if len(row) == 0 {
		return nil
	}
	if len(s) == 0 {
		return errors.Errorf("received empty schema")
	}
	if len(o) != len(row) {
		return errors.Errorf("received output row of length %d for input row of length %d", len(o), len(row))
	}
	if len(formatCodes) != len(row) {
		return errors.Errorf("received %d format codes for row of length %d", len(formatCodes), len(row))
	}
	var err error
	for i, v := range row {
		if v == nil {
			o[i] = nil
		} else if formatCodes[i] == 1 {
			switch d := s[i].Type.(type) {
			case *pgtypes.DoltgresType:
				o[i], err = d.CallSend(ctx, v)
				if err != nil {
					return err
				}
			default:
				cast := pgexprs.NewGMSCast(expression.NewLiteral(v, d))
				v, err = cast.Eval(ctx, nil)
				if err != nil {
					return err
				}
				o[i], err = cast.DoltgresType(ctx).CallSend(ctx, v)
				if err != nil {
					return err
				}
			}
		} else {
			val, err := s[i].Type.SQL(ctx, []byte{}, v) // We use []byte{} as there's a distinction between nil and empty
			if err != nil {
				return err
			}
			o[i] = val.ToBytes()
		}
	}
	return nil
}
