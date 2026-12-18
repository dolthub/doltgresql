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
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/cockroachdb/errors"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/expression"
	"github.com/dolthub/go-mysql-server/sql/plan"
	"github.com/dolthub/vitess/go/vt/sqlparser"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/lib/pq/oid"
	"github.com/sirupsen/logrus"

	"github.com/dolthub/doltgresql/core/id"
	"github.com/dolthub/doltgresql/postgres/parser/pgcode"
	"github.com/dolthub/doltgresql/postgres/parser/pgerror"
	pgexprs "github.com/dolthub/doltgresql/server/expression"
	"github.com/dolthub/doltgresql/server/functions/framework"
	"github.com/dolthub/doltgresql/server/node"
	pgtransform "github.com/dolthub/doltgresql/server/transform"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// portalData records one bound portal belonging to a connection.
type portalData struct {
	Query        ConvertedQuery
	IsEmptyQuery bool
	Fields       []pgproto3.FieldDescription
	BoundPlan    sql.Node
	FormatCodes  []int16
}

// preparedStatementData records one parsed prepared statement belonging to a connection.
type preparedStatementData struct {
	Query        ConvertedQuery
	ReturnFields []pgproto3.FieldDescription
	BindVarTypes []uint32
	// DeferredPlanning is set when planning was deferred until Bind, so ReturnFields are not known yet.
	DeferredPlanning bool
}

// extendedQueryObjects owns the prepared statements and portals belonging to one connection.
type extendedQueryObjects struct {
	preparedStatements map[string]preparedStatementData
	portals            map[string]portalData
}

// newExtendedQueryObjects returns empty extended-query objects for a new connection.
func newExtendedQueryObjects() extendedQueryObjects {
	return extendedQueryObjects{
		preparedStatements: make(map[string]preparedStatementData),
		portals:            make(map[string]portalData),
	}
}

// clearUnnamed removes the unnamed statement and portal replaced by a simple Query message.
func (s *extendedQueryObjects) clearUnnamed() {
	delete(s.preparedStatements, "")
	delete(s.portals, "")
}

// close removes the named statement or portal identified by a Close message.
func (s *extendedQueryObjects) close(objectType byte, name string) {
	if objectType == 'S' {
		delete(s.preparedStatements, name)
	} else {
		delete(s.portals, name)
	}
}

// deallocate removes one prepared statement, or all prepared statements when name is empty.
func (s *extendedQueryObjects) deallocate(name string) error {
	if name == "" {
		clear(s.preparedStatements)
		return nil
	}
	if _, ok := s.preparedStatements[name]; !ok {
		return pgerror.Newf(pgcode.InvalidSQLStatementName, "prepared statement %q does not exist", name)
	}
	delete(s.preparedStatements, name)
	return nil
}

// handleParse handles a Parse message.
func (h *ConnectionHandler) handleParse(message *pgproto3.Parse) error {
	if message.Name != "" {
		if _, ok := h.state.extendedQueryObjects.preparedStatements[message.Name]; ok {
			return pgerror.Newf(pgcode.DuplicatePreparedStatement,
				"prepared statement %q already exists", message.Name)
		}
	}
	queries, err := h.convertQuery(message.Query)
	if err != nil {
		if printErrorStackTraces {
			fmt.Printf("Error parsing query: %+v\n", err)
		}
		return err
	}
	if len(queries) != 1 {
		return errors.Errorf("cannot insert multiple commands into a prepared statement")
	}
	query := queries[0]

	if err = h.rejectStatementIfTransactionFailed(query); err != nil {
		return err
	}

	if query.AST == nil {
		h.state.extendedQueryObjects.preparedStatements[message.Name] = preparedStatementData{Query: query}
		return nil
	}

	if exec, ok := asExecute(query); ok {
		return h.parseExecute(message.Name, query, exec)
	}

	ctx, err := h.doltgresHandler.NewContext(context.Background(), h.mysqlConn, query.String)
	if err != nil {
		return err
	}
	parsed := query.AST
	explain, isExplainStmt := asExplain(query)
	if declare, ok := asDeclareCursor(query); ok {
		parsed = declare.Select
	} else if isExplainStmt && explain.Statement != nil {
		parsed = explain.Statement
	}
	parsedQuery, fields, err := h.doltgresHandler.ComPrepareParsed(ctx, h.mysqlConn, query.String, parsed)
	if err != nil {
		return err
	}
	if isExplainStmt && explain.Statement != nil {
		fields, err = schemaToFieldDescriptions(ctx, explain.Schema(ctx), nil)
		if err != nil {
			return err
		}
	}
	if parsedQuery == nil {
		// Planning was deferred until Bind, so parameters without a client-specified type are treated as text.
		bindVarTypes := make([]uint32, max(query.NumPlaceholders, len(message.ParameterOIDs)))
		for i := range bindVarTypes {
			if i < len(message.ParameterOIDs) && message.ParameterOIDs[i] != 0 {
				bindVarTypes[i] = message.ParameterOIDs[i]
			} else {
				bindVarTypes[i] = id.Cache().ToOID(pgtypes.Text.ID.AsId())
			}
		}
		h.state.extendedQueryObjects.preparedStatements[message.Name] = preparedStatementData{
			Query:            query,
			ReturnFields:     fields,
			BindVarTypes:     bindVarTypes,
			DeferredPlanning: !isExplainStmt,
		}
		return h.send(&pgproto3.ParseComplete{})
	}

	analyzedPlan, ok := parsedQuery.(sql.Node)
	if !ok {
		return errors.Errorf("expected a sql.Node, got %T", parsedQuery)
	}

	// Clients may omit parameter OIDs or use zero to request inference. Explicit non-zero OIDs must be preserved.
	inferredTypes, err := extractBindVarTypes(ctx, analyzedPlan)
	if err != nil {
		return err
	}
	bindVarTypes := make([]uint32, len(inferredTypes))
	copy(bindVarTypes, inferredTypes)
	for i, oid := range message.ParameterOIDs {
		if oid != 0 && i < len(bindVarTypes) {
			bindVarTypes[i] = oid
		}
	}

	h.state.extendedQueryObjects.preparedStatements[message.Name] = preparedStatementData{
		Query:        query,
		ReturnFields: fields,
		BindVarTypes: bindVarTypes,
	}
	return h.send(&pgproto3.ParseComplete{})
}

// handleDescribe handles a Describe message.
func (h *ConnectionHandler) handleDescribe(message *pgproto3.Describe) error {
	if message.ObjectType != 'S' && message.ObjectType != 'P' {
		return pgerror.Newf(pgcode.ProtocolViolation, "invalid DESCRIBE message subtype %d", message.ObjectType)
	}
	var fields []pgproto3.FieldDescription
	var bindVarTypes []uint32
	var query ConvertedQuery

	if message.ObjectType == 'S' {
		preparedStatement, ok := h.state.extendedQueryObjects.preparedStatements[message.Name]
		if !ok {
			return pgerror.Newf(pgcode.InvalidSQLStatementName,
				"prepared statement %q does not exist", message.Name)
		}
		if preparedStatement.DeferredPlanning {
			// The result columns depend on the parameter values, so they cannot be described before Bind. Reporting
			// an empty RowDescription would cause clients to silently read rows with zero columns.
			return pgerror.Newf(pgcode.FeatureNotSupported,
				"cannot describe prepared statement %q: its result columns depend on table function parameters and are not known until Bind; describe the portal instead",
				message.Name)
		}
		fields = preparedStatement.ReturnFields
		bindVarTypes = preparedStatement.BindVarTypes
		query = preparedStatement.Query
	} else {
		portal, ok := h.state.extendedQueryObjects.portals[message.Name]
		if !ok {
			return pgerror.Newf(pgcode.InvalidCursorName, "portal %q does not exist", message.Name)
		}
		fields = portal.Fields
		query = portal.Query
	}

	if exec, ok := asExecute(query); ok {
		var err error
		query, fields, err = h.describeExecute(message.ObjectType, exec, fields)
		if err != nil {
			return err
		}
	}

	return h.sendDescribeResponse(fields, bindVarTypes, query)
}

// parseExecute records a Parse message whose statement is a SQL EXECUTE.
func (h *ConnectionHandler) parseExecute(stmtName string, query ConvertedQuery, exec *node.Execute) error {
	var fields []pgproto3.FieldDescription
	var deferred bool
	if target, found := h.state.extendedQueryObjects.preparedStatements[exec.Name]; found {
		fields = target.ReturnFields
		deferred = target.DeferredPlanning
	}

	h.state.extendedQueryObjects.preparedStatements[stmtName] = preparedStatementData{
		Query:            query,
		ReturnFields:     fields,
		BindVarTypes:     []uint32{},
		DeferredPlanning: deferred,
	}
	return h.send(&pgproto3.ParseComplete{})
}

// describeExecute resolves the target prepared statement and fields for a Describe message on a SQL EXECUTE.
func (h *ConnectionHandler) describeExecute(
	objectType byte,
	exec *node.Execute,
	fields []pgproto3.FieldDescription,
) (ConvertedQuery, []pgproto3.FieldDescription, error) {
	target, found := h.state.extendedQueryObjects.preparedStatements[exec.Name]
	if !found {
		return ConvertedQuery{}, nil, pgerror.Newf(pgcode.InvalidSQLStatementName,
			"prepared statement %q does not exist", exec.Name)
	}

	if objectType == 'S' {
		fields = target.ReturnFields
	}

	return target.Query, fields, nil
}

// handleBind handles a Bind message.
func (h *ConnectionHandler) handleBind(message *pgproto3.Bind) error {
	// TODO: A named portal lasts until the end of the current transaction unless explicitly destroyed.
	logrus.Tracef("binding portal %q to prepared statement %s", message.DestinationPortal, message.PreparedStatement)
	if message.DestinationPortal != "" {
		if _, ok := h.state.extendedQueryObjects.portals[message.DestinationPortal]; ok {
			return pgerror.Newf(pgcode.DuplicateCursor, "cursor %q already exists", message.DestinationPortal)
		}
	}
	preparedData, ok := h.state.extendedQueryObjects.preparedStatements[message.PreparedStatement]
	if !ok {
		return pgerror.Newf(pgcode.InvalidSQLStatementName,
			"prepared statement %q does not exist", message.PreparedStatement)
	}

	if err := h.rejectStatementIfTransactionFailed(preparedData.Query); err != nil {
		return err
	}

	sqlCtx, err := h.doltgresHandler.NewContext(context.Background(), h.mysqlConn, preparedData.Query.String)
	if err != nil {
		return err
	}

	bvs, err := h.doltgresHandler.convertBindParameters(sqlCtx, preparedData.BindVarTypes, message.ParameterFormatCodes, message.Parameters)
	if err != nil {
		if printErrorStackTraces {
			sqlCtx.GetLogger().Errorf("unable to convert bind params: %+v", err)
		}

		return err
	}

	portal, err := h.bindPreparedStatement(sqlCtx, preparedData, bvs, message.ResultFormatCodes)
	if err != nil {
		return err
	}

	h.state.extendedQueryObjects.portals[message.DestinationPortal] = portal
	return h.send(&pgproto3.BindComplete{})
}

// bindPreparedStatement binds a prepared statement and its converted bind variables into a portalData.
// Used by both extended-protocol Bind messages and SQL EXECUTE statements.
func (h *ConnectionHandler) bindPreparedStatement(
	sqlCtx *sql.Context,
	preparedData preparedStatementData,
	bvs map[string]sqlparser.Expr,
	resultFormatCodes []int16,
) (portalData, error) {
	if preparedData.Query.AST == nil {
		return portalData{Query: preparedData.Query, IsEmptyQuery: true}, nil
	}

	if declare, ok := asDeclareCursor(preparedData.Query); ok {
		boundDeclare := *declare
		boundDeclare.Bindings = bvs
		query := preparedData.Query
		query.AST = sqlparser.InjectedStatement{Statement: &boundDeclare}
		return portalData{Query: query}, nil
	}

	if explain, ok := asExplain(preparedData.Query); ok && explain.Statement != nil {
		boundExplain := *explain
		boundExplain.Bindings = bvs
		query := preparedData.Query
		query.AST = sqlparser.InjectedStatement{Statement: &boundExplain}

		fields, err := schemaToFieldDescriptions(sqlCtx, boundExplain.Schema(sqlCtx), resultFormatCodes)
		if err != nil {
			return portalData{}, err
		}

		extendedFormatCodes, err := extendFormatCodes(len(fields), resultFormatCodes)
		if err != nil {
			return portalData{}, err
		}

		return portalData{
			Query:       query,
			Fields:      fields,
			FormatCodes: extendedFormatCodes,
		}, nil
	}

	if exec, ok := asExecute(preparedData.Query); ok {
		target, found := h.state.extendedQueryObjects.preparedStatements[exec.Name]
		if !found {
			return portalData{}, pgerror.Newf(pgcode.InvalidSQLStatementName,
				"prepared statement %q does not exist", exec.Name)
		}

		extendedFormatCodes, err := extendFormatCodes(len(target.ReturnFields), resultFormatCodes)
		if err != nil {
			return portalData{}, err
		}

		fields := make([]pgproto3.FieldDescription, len(target.ReturnFields))
		copy(fields, target.ReturnFields)
		for i := range fields {
			fields[i].Format = extendedFormatCodes[i]
		}

		return portalData{
			Query:       preparedData.Query,
			Fields:      fields,
			FormatCodes: extendedFormatCodes,
		}, nil
	}

	boundPlan, err := h.doltgresHandler.e.BoundQueryPlan(sqlCtx, preparedData.Query.String, preparedData.Query.AST, bvs)
	if err != nil {
		if printErrorStackTraces {
			sqlCtx.GetLogger().Errorf("unable to bind query plan: %+v", err)
		}

		return portalData{}, err
	}

	fields, err := schemaToFieldDescriptions(sqlCtx, boundPlan.Schema(sqlCtx), resultFormatCodes)
	if err != nil {
		return portalData{}, err
	}

	extendedFormatCodes, err := extendFormatCodes(len(fields), resultFormatCodes)
	if err != nil {
		return portalData{}, err
	}

	return portalData{
		Query:       preparedData.Query,
		Fields:      fields,
		BoundPlan:   boundPlan,
		FormatCodes: extendedFormatCodes,
	}, nil
}

// handleClose removes the named statement or portal identified by a valid Close message.
func (h *ConnectionHandler) handleClose(message *pgproto3.Close) error {
	if message.ObjectType != 'S' && message.ObjectType != 'P' {
		return pgerror.Newf(pgcode.ProtocolViolation, "invalid CLOSE message subtype %d", message.ObjectType)
	}
	h.state.extendedQueryObjects.close(message.ObjectType, message.Name)
	return h.send(&pgproto3.CloseComplete{})
}

// handleExecute handles an Execute message.
func (h *ConnectionHandler) handleExecute(message *pgproto3.Execute) error {
	// TODO: Implement RowMax.
	portal, ok := h.state.extendedQueryObjects.portals[message.Portal]
	if !ok {
		return pgerror.Newf(pgcode.InvalidCursorName, "portal %q does not exist", message.Portal)
	}

	logrus.Tracef("executing portal %s with contents %v", message.Portal, portal)
	return h.executePortal(portal, nil)
}

// executePortal executes a bound portal, either from an extended-protocol Execute message (when
// simpleQuery is nil) or from a SQL EXECUTE statement.
func (h *ConnectionHandler) executePortal(portal portalData, simpleQuery *simpleQueryExecution) error {
	query := portal.Query
	if portal.IsEmptyQuery {
		return h.send(&pgproto3.EmptyQueryResponse{})
	}

	if err := h.rejectStatementIfTransactionFailed(query); err != nil {
		return err
	}

	isExtendedExecute := simpleQuery == nil
	if isExtendedExecute {
		if err := h.startImplicitTransaction(query); err != nil {
			return err
		}
	}

	handled, _, err := h.handleQueryOutsideEngine(query, simpleQuery, portal.FormatCodes)
	if handled {
		return err
	}

	if err := h.warnSetLocalOutsideTransaction(query, h.isInTransactionBlock(simpleQuery)); err != nil {
		return err
	}

	rowsAffected := int32(0)
	callback := h.spoolRowsCallback(query, &rowsAffected, isExtendedExecute)
	err = h.doltgresHandler.ComExecuteBound(context.Background(), h.mysqlConn, query.String, portal.BoundPlan, portal.FormatCodes, callback)
	if err != nil {
		return err
	}

	return h.send(makeCommandComplete(query.StatementTag, rowsAffected))
}

// deallocatePreparedStatement implements DEALLOCATE for this connection.
func (h *ConnectionHandler) deallocatePreparedStatement(name string, query ConvertedQuery) error {
	if err := h.state.extendedQueryObjects.deallocate(name); err != nil {
		return err
	}
	return h.send(&pgproto3.CommandComplete{CommandTag: []byte(query.StatementTag)})
}

// sendDescribeResponse sends the appropriate response to a Describe message.
func (h *ConnectionHandler) sendDescribeResponse(fields []pgproto3.FieldDescription, types []uint32, query ConvertedQuery) error {
	if types != nil {
		if err := h.send(&pgproto3.ParameterDescription{ParameterOIDs: types}); err != nil {
			return err
		}
	}
	if returnsRow(query) {
		return h.send(&pgproto3.RowDescription{Fields: fields})
	}
	return h.send(&pgproto3.NoData{})
}

// extractBindVarTypes infers parameter OIDs from an analyzed extended-query plan.
func extractBindVarTypes(ctx *sql.Context, queryPlan sql.Node) ([]uint32, error) {
	types := make(map[string]uint32)
	var inserts []*plan.InsertInto
	var err error

	var inspectNode func(ctx *sql.Context, node sql.Node)
	var makeExprVisitor func(deferredOID uint32) func(ctx *sql.Context, n sql.Node, expr sql.Expression) bool
	makeExprVisitor = func(deferredOID uint32) func(ctx *sql.Context, n sql.Node, expr sql.Expression) bool {
		return func(ctx *sql.Context, n sql.Node, expr sql.Expression) bool {
			if err != nil {
				return false
			}

			switch e := expr.(type) {
			// Subquery doesn't walk its Node child via Expressions, so we must walk it separately here.
			case *plan.Subquery:
				inspectNode(ctx, e.Query)
			case *expression.BindVar:
				var typOID uint32
				if doltgresType, ok := e.Type(ctx).(*pgtypes.DoltgresType); ok {
					typOID = id.Cache().ToOID(doltgresType.ID.AsId())
				} else if _, ok := e.Type(ctx).(sql.DeferredType); ok {
					if deferredOID != 0 {
						typOID = deferredOID
					} else {
						// Deferred LIMIT and OFFSET parameters have the PostgreSQL integer type expected by those clauses.
						switch n.(type) {
						case *plan.Limit, *plan.Offset:
							typOID = uint32(oid.T_int4)
						default:
							typOID, err = VitessTypeToObjectID(e.Type(ctx))
						}
					}
				} else {
					// TODO: Remove uses of non-Doltgres types.
					typOID, err = VitessTypeToObjectID(e.Type(ctx))
				}

				if err != nil {
					err = errors.Wrapf(err, "could not determine OID for placeholder %s", e.Name)
					return false
				}

				err = recordBindVarType(ctx, types, e.Name, typOID)
			case *pgexprs.ExplicitCast:
				if bindVar, ok := e.Child().(*expression.BindVar); ok {
					var typOID uint32
					if doltgresType, ok := e.Type(ctx).(*pgtypes.DoltgresType); ok {
						typOID = id.Cache().ToOID(doltgresType.ID.AsId())
					} else {
						typOID, err = VitessTypeToObjectID(e.Type(ctx))
					}

					if err != nil {
						err = errors.Wrapf(err, "could not determine OID for placeholder %s", bindVar.Name)
						return false
					}

					err = recordBindVarType(ctx, types, bindVar.Name, typOID)
					return false
				}
			// $1::text and similar get converted to a Convert expression wrapping the bind variable.
			case *expression.Convert:
				if bindVar, ok := e.Child.(*expression.BindVar); ok {
					typOID, typeErr := VitessTypeToObjectID(e.Type(ctx))
					if typeErr != nil {
						err = errors.Wrapf(typeErr, "could not determine OID for placeholder %s", bindVar.Name)
						return false
					}

					err = recordBindVarType(ctx, types, bindVar.Name, typOID)
					return false
				}
			}

			if winExpr, ok := expr.(sql.WindowAdaptableExpression); ok {
				walkWindowFrameBindVars(ctx, n, winExpr.Window(), makeExprVisitor)
			}

			return err == nil
		}
	}

	extractBindVars := makeExprVisitor(0)
	inspectNode = func(ctx *sql.Context, node sql.Node) {
		pgtransform.InspectWithOpaque(ctx, node, func(ctx *sql.Context, n sql.Node) bool {
			if err != nil {
				return false
			}

			if insert, ok := n.(*plan.InsertInto); ok {
				inserts = append(inserts, insert)
			}

			if expressioner, ok := n.(sql.Expressioner); ok {
				for _, e := range expressioner.Expressions() {
					sql.WalkWithNode(ctx, bindVarExprVisitor(extractBindVars), n, e)
				}
			}

			if namedWindows, ok := n.(*plan.NamedWindows); ok {
				names := make([]string, 0, len(namedWindows.WindowDefs))
				for name := range namedWindows.WindowDefs {
					names = append(names, name)
				}

				slices.Sort(names)
				for _, name := range names {
					def := namedWindows.WindowDefs[name]
					if def == nil {
						continue
					}

					for _, e := range def.ToExpressions() {
						sql.WalkWithNode(ctx, bindVarExprVisitor(extractBindVars), n, e)
					}

					walkWindowFrameBindVars(ctx, n, def, makeExprVisitor)
				}
			}

			return err == nil
		})
	}

	inspectNode(ctx, queryPlan)

	for _, insert := range inserts {
		bindInsertSelect(ctx, insert, types)
	}

	typesArr := make([]uint32, len(types))
	for name, typOID := range types {
		idx, parseErr := strconv.ParseInt(strings.TrimPrefix(name, "v"), 10, 32)
		if parseErr != nil {
			return nil, errors.Wrapf(parseErr, "could not determine the index of placeholder %s", name)
		}

		if int(idx-1) >= len(types) {
			return nil, errors.Errorf("could not determine the index of placeholder %s in slice of %d elements", name, len(types))
		}

		typesArr[idx-1] = typOID
	}

	return typesArr, err
}

type bindVarExprVisitor func(*sql.Context, sql.Node, sql.Expression) bool

func (v bindVarExprVisitor) Visit(ctx *sql.Context, n sql.Node, e sql.Expression) sql.NodeVisitor {
	if v(ctx, n, e) {
		return v
	}

	return nil
}

// walkWindowFrameBindVars walks any bound expressions in a window definition's frame clause.
func walkWindowFrameBindVars(
	ctx *sql.Context,
	n sql.Node,
	def *sql.WindowDefinition,
	makeVisitor func(deferredOID uint32) func(*sql.Context, sql.Node, sql.Expression) bool,
) {
	if def == nil || def.Frame == nil {
		return
	}

	defaultVisitor := bindVarExprVisitor(makeVisitor(0))
	frameVisitor := bindVarExprVisitor(makeVisitor(windowFrameBoundOID(ctx, def)))
	for _, boundExpr := range []sql.Expression{
		def.Frame.StartNPreceding(),
		def.Frame.StartNFollowing(),
		def.Frame.EndNPreceding(),
		def.Frame.EndNFollowing(),
	} {
		if boundExpr == nil {
			continue
		}

		// Only apply the frame offset type when the bound expression itself is a bare parameter; compound expressions
		// such as length($1) produce the frame offset type from their own result rather than their arguments.
		if _, isBareBindVar := boundExpr.(*expression.BindVar); isBareBindVar {
			sql.WalkWithNode(ctx, frameVisitor, n, boundExpr)
		} else {
			sql.WalkWithNode(ctx, defaultVisitor, n, boundExpr)
		}
	}
}

// windowFrameBoundOID returns the PostgreSQL OID inferred for an untyped parameter in a window frame offset.
func windowFrameBoundOID(ctx *sql.Context, def *sql.WindowDefinition) uint32 {
	if def == nil || def.Frame == nil {
		return 0
	}

	if strings.HasPrefix(def.Frame.String(), "ROWS ") {
		return uint32(oid.T_int8)
	}

	if strings.HasPrefix(def.Frame.String(), "RANGE ") && len(def.OrderBy) == 1 {
		orderType := def.OrderBy.ToExpressions()[0].Type(ctx)
		if dt, ok := orderType.(*pgtypes.DoltgresType); ok {
			if dt.TypType == pgtypes.TypeType_Domain && dt.BaseTypeType != nil {
				dt = dt.DomainUnderlyingBaseType()
			}

			if dt == nil {
				return 0
			}

			switch dt.ID {
			case pgtypes.Date.ID, pgtypes.Time.ID, pgtypes.TimeTZ.ID, pgtypes.Timestamp.ID, pgtypes.TimestampTZ.ID, pgtypes.Interval.ID:
				return uint32(oid.T_interval)
			case pgtypes.Float32.ID:
				return uint32(oid.T_float8)
			default:
				return id.Cache().ToOID(dt.ID.AsId())
			}
		}
	}

	return 0
}

// bindInsertSelect infers direct SELECT bind variables from their corresponding INSERT destination columns.
func bindInsertSelect(ctx *sql.Context, insert *plan.InsertInto, types map[string]uint32) {
	project := findInsertSelectProject(insert.Source)
	if project == nil {
		return
	}

	destSchema := insert.Destination.Schema(ctx)
	destinationTypes := make(map[string]sql.Type, len(destSchema))
	for _, col := range destSchema {
		destinationTypes[strings.ToLower(col.Name)] = col.Type
	}

	unknownOID := id.Cache().ToOID(pgtypes.Unknown.ID.AsId())
	for i, projection := range project.Projections {
		bindVar := pgexprs.UnwrapBindVar(projection)
		if bindVar == nil || types[bindVar.Name] != unknownOID {
			continue
		}

		var destinationType sql.Type
		var ok bool
		if len(insert.ColumnNames) > 0 {
			if i >= len(insert.ColumnNames) {
				continue
			}

			destinationType, ok = destinationTypes[strings.ToLower(insert.ColumnNames[i])]
		} else if i < len(destSchema) {
			destinationType = destSchema[i].Type
			ok = true
		}

		if !ok {
			continue
		}

		if doltgresType, ok := destinationType.(*pgtypes.DoltgresType); ok {
			types[bindVar.Name] = id.Cache().ToOID(doltgresType.ID.AsId())
		} else if typOID, typeErr := VitessTypeToObjectID(destinationType); typeErr == nil {
			types[bindVar.Name] = typOID
		}
	}
}

// findInsertSelectProject unwraps pass-through query wrappers around an INSERT ... SELECT projection.
func findInsertSelectProject(node sql.Node) *plan.Project {
	for node != nil {
		switch n := node.(type) {
		case *plan.Project:
			return n
		case *plan.Limit:
			node = n.Child
		case *plan.Offset:
			node = n.Child
		case *plan.Sort:
			node = n.Child
		case *plan.TopN:
			node = n.Child
		case *plan.Distinct:
			node = n.Child
		case *plan.OrderedDistinct:
			node = n.Child
		case *plan.SubqueryAlias:
			node = n.Child
		default:
			return nil
		}
	}

	return nil
}

// isUnboundTableFunctionParameterError returns whether |err| is one of the errors a table function returns when it is
// planned with an unbound parameter as an argument. dolt_diff() reports the parameter as an invalid argument since its
// type is not text, and dolt_query_diff() reports it as unbound when it evaluates the parameter.
func isUnboundTableFunctionParameterError(err error) bool {
	return sql.ErrInvalidArgumentDetails.Is(err) || sql.ErrUnboundPreparedStatementVariable.Is(err)
}

// hasTableFunctionParameter returns whether |stmt| passes a parameter as an argument to a table function.
func hasTableFunctionParameter(stmt sqlparser.Statement) bool {
	found := false
	_ = sqlparser.Walk(func(node sqlparser.SQLNode) (bool, error) {
		if tableFunc, ok := node.(*sqlparser.TableFuncExpr); ok {
			found = hasParameter(tableFunc.Exprs)
		}
		return !found, nil
	}, stmt)
	return found
}

// hasParameter returns whether |node| references a parameter.
func hasParameter(node sqlparser.SQLNode) bool {
	found := false
	_ = sqlparser.Walk(func(node sqlparser.SQLNode) (bool, error) {
		if val, ok := node.(*sqlparser.SQLVal); ok && val.Type == sqlparser.ValArg {
			found = true
		}
		return !found, nil
	}, node)
	return found
}

// recordBindVarType records one inferred parameter type after checking repeated uses for compatibility.
func recordBindVarType(ctx *sql.Context, types map[string]uint32, name string, typOID uint32) error {
	unknownOID := id.Cache().ToOID(pgtypes.Unknown.ID.AsId())
	if existingOID, ok := types[name]; ok {
		if err := checkCompatibleTypes(ctx, existingOID, typOID, name); err != nil {
			return err
		}

		if existingOID != unknownOID && typOID == unknownOID {
			return nil
		}
	}

	types[name] = typOID
	return nil
}

// checkCompatibleTypes checks whether the types inferred for repeated uses of a parameter are compatible.
func checkCompatibleTypes(ctx *sql.Context, existingOID, newOID uint32, name string) error {
	existing := pgtypes.GetTypeByID(id.Type(id.Cache().ToInternal(existingOID)))
	newType := pgtypes.GetTypeByID(id.Type(id.Cache().ToInternal(newOID)))
	if existing == nil || newType == nil {
		// TODO: User-defined types are not in the built-in map, so their compatibility is not checked.
		return nil
	}
	if _, _, err := framework.FindCommonType(ctx, []*pgtypes.DoltgresType{existing, newType}); err != nil {
		return errors.Errorf("parameter %s is used for incompatible types: %s and %s", name, existing.String(), newType.String())
	}
	return nil
}
