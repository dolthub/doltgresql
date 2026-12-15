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

package plpgsql

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/cockroachdb/errors"
	"github.com/dolthub/dolt/go/libraries/doltcore/sqle/dsess"
	"github.com/dolthub/go-mysql-server/sql"
	gmstypes "github.com/dolthub/go-mysql-server/sql/types"
	"github.com/jackc/pgx/v5/pgproto3"

	"github.com/dolthub/doltgresql/core/id"
	"github.com/dolthub/doltgresql/core/typecollection"
	"github.com/dolthub/doltgresql/postgres/parser/pgcode"
	"github.com/dolthub/doltgresql/postgres/parser/pgerror"
	"github.com/dolthub/doltgresql/postgres/parser/types"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// InterpretedFunction is an interface that essentially mirrors the implementation of InterpretedFunction in the
// framework package.
type InterpretedFunction interface {
	ApplyBindings(ctx *sql.Context, stack InterpreterStack, stmt string, bindings []string, enforceType bool) (newStmt string, varFound bool, err error)
	GetOutputParameterNamesAndTypes() ([]string, []*pgtypes.DoltgresType)
	GetInputParameterNamesAndTypes() ([]string, []*pgtypes.DoltgresType)
	GetReturn() *pgtypes.DoltgresType
	GetStatements() []InterpreterOperation
	CastQueryValue(ctx *sql.Context, val any, columnType sql.Type, targetType *pgtypes.DoltgresType) (any, error)
	QueryCall(ctx *sql.Context, stack InterpreterStack, stmt string, bindings []string) (outVars []string, outVals sql.Row, err error)
	QueryMultiReturn(ctx *sql.Context, stack InterpreterStack, stmt string, bindings []string) (schema sql.Schema, rows []sql.Row, err error)
	QueryRowReturn(ctx *sql.Context, stack InterpreterStack, stmt string, targetTypes []*pgtypes.DoltgresType, bindings []string) (row sql.Row, ok bool, err error)
	QuerySingleReturn(ctx *sql.Context, stack InterpreterStack, stmt string, targetType *pgtypes.DoltgresType, bindings []string) (val any, err error)
	// IsSRF returns whether the function is a set returning function, meaning whether the
	// function returns one or more rows as a result.
	IsSRF() bool
}

// GetTypesCollectionFromContext is declared within the core package, but is assigned to this variable to work around
// import cycles.
var GetTypesCollectionFromContext func(ctx *sql.Context, database string) (*typecollection.TypeCollection, error)

// Call runs the contained operations on the given runner.
func Call(ctx *sql.Context, iFunc InterpretedFunction, runner sql.StatementRunner, paramsAndReturn []*pgtypes.DoltgresType, vals []any) (any, error) {
	// Set up the initial state of the function
	stack := NewInterpreterStack(runner)
	// Add the parameters
	// add OUT mode first as it also includes INOUT
	outNames, outTyps := iFunc.GetOutputParameterNamesAndTypes()
	for i, outTyp := range outTyps {
		stack.NewVariable(outNames[i], outTyp)
	}
	stack.SetOutParams(outNames)
	inNames, inTyps := iFunc.GetInputParameterNamesAndTypes()
	if len(vals) != len(inTyps) {
		return nil, fmt.Errorf("input parameter count mismatch: expected %d got %d", len(inTyps), len(vals))
	}
	for i := range vals {
		stack.NewVariableWithValue(inNames[i], inTyps[i], vals[i])
	}
	return call(ctx, iFunc, stack)
}

// TriggerCall runs the contained trigger operations on the given runner.
func TriggerCall(ctx *sql.Context, iFunc InterpretedFunction, runner sql.StatementRunner, sch sql.Schema, oldRow sql.Row, newRow sql.Row, trigVars map[string]any) (any, error) {
	// Set up the initial state of the function
	stack := NewInterpreterStack(runner)
	// Add the special variables
	// These are declared under their folded names, the same as anything the function declares itself, so
	// that a body may write them in any case (`NEW.x`, `new.x`) the way Postgres allows.
	//
	// These variables are specially marked as being reachable from the code by any casing. This is
	// because a trigger which was compiled before references were folded will hold operations that
	// refer to these by names which reflect the source text. Thus, the references will be `NEW.x`
	// rather than `new.x`. For such a trigger to keep working, these go through a compatibility
	// shim.
	stack.NewRecord(TriggerOldRecordName, sch, oldRow)
	stack.NewRecord(TriggerNewRecordName, sch, newRow)
	stack.markUnfoldedName(TriggerOldRecordName)
	stack.markUnfoldedName(TriggerNewRecordName)
	for varName, val := range trigVars {
		normalized := NormalizeIdentifier(varName)
		varType, ok := triggerSpecialVariables[normalized]
		if !ok {
			return nil, fmt.Errorf("unknown variable %s for trigger", varName)
		}
		stack.NewVariableWithValue(normalized, varType, val)
		stack.markUnfoldedName(normalized)
	}
	return call(ctx, iFunc, stack)
}

// call runs the contained operations on the given runner.
func call(ctx *sql.Context, iFunc InterpretedFunction, stack InterpreterStack) (any, error) {
	// We increment before accessing, so start at -1
	counter := -1
	// Run the statements
	statements := iFunc.GetStatements()
	for {
		counter++
		if counter >= len(statements) {
			break
		} else if counter < 0 {
			panic("negative function counter")
		}

		operation := statements[counter]
		switch operation.OpCode {
		case OpCode_Alias:
			iv := stack.GetVariable(operation.PrimaryData)
			if iv.Type == nil {
				return nil, fmt.Errorf("variable `%s` could not be found", operation.PrimaryData)
			}
			stack.NewVariableAlias(operation.Target, operation.PrimaryData)
		case OpCode_Assign:
			iv := stack.GetVariable(operation.Target)
			if iv.Type == nil {
				return nil, fmt.Errorf("variable `%s` could not be found", operation.Target)
			}
			bindings, err := stack.ExpandWholeRowReference(operation.PrimaryData, operation.SecondaryData, "assignment source")
			if err != nil {
				return nil, err
			}
			if operation.Options[OptionRetypeTarget] == "true" {
				schema, rows, err := iFunc.QueryMultiReturn(ctx, stack, operation.PrimaryData, bindings)
				if err != nil {
					return nil, err
				}
				if len(schema) != 1 {
					return nil, errors.New("expression does not result in a single value")
				}
				valType, ok := schema[0].Type.(*pgtypes.DoltgresType)
				if !ok {
					if valType, err = pgtypes.FromGmsTypeToDoltgresType(schema[0].Type); err != nil {
						return nil, err
					}
				}
				var val any
				if len(rows) > 0 {
					val = rows[0][0]
				}
				if err = stack.SetVariableWithType(operation.Target, valType, val); err != nil {
					return nil, err
				}
			} else {
				retVal, err := iFunc.QuerySingleReturn(ctx, stack, operation.PrimaryData, iv.Type, bindings)
				if err != nil {
					return nil, err
				}
				if err = stack.SetVariable(ctx, operation.Target, retVal); err != nil {
					return nil, err
				}
			}
		case OpCode_Declare:
			typeCollection, err := GetTypesCollectionFromContext(ctx, "")
			if err != nil {
				return nil, err
			}

			// pg_query_go sets PrimaryData for implicit CASE statement variables to
			// `pg_catalog."integer"`, so we remove double-quotes and extract the schema name.
			typeName := operation.PrimaryData
			typeName = strings.ReplaceAll(typeName, `"`, "")
			schemaName := "pg_catalog"
			if strings.Contains(typeName, ".") {
				parts := strings.Split(typeName, ".")
				schemaName = parts[0]
				typeName = parts[1]
				// Within pg_catalog the name may be an alias, so map it to the name the type is
				// registered under (`pg_catalog.boolean` to `pg_catalog.bool`). An array type arrives
				// as "_typename", which is also the form its lookup key takes, so it is the element
				// name that gets mapped.
				if schemaName == "pg_catalog" {
					arrayPrefix := ""
					elementName := typeName
					if strings.HasPrefix(typeName, "_") {
						arrayPrefix, elementName = "_", typeName[1:]
					}
					typ, ok, _ := types.TypeForNonKeywordTypeName(elementName)
					if ok && typ != nil {
						typeName = arrayPrefix + typ.PGName()
					}
				}
			}
			resolvedType, err := typeCollection.GetType(ctx, id.NewType(schemaName, typeName))
			if err != nil {
				return nil, err
			}
			if resolvedType == nil {
				return nil, pgtypes.ErrTypeDoesNotExist.New(operation.PrimaryData)
			}
			if len(operation.SecondaryData) != 0 {
				query, bindings, err := declareDefault(operation, &stack)
				if err != nil {
					return nil, err
				}
				val, err := iFunc.QuerySingleReturn(ctx, stack, query, resolvedType, bindings)
				if err != nil {
					return nil, err
				}
				stack.NewVariableWithValue(operation.Target, resolvedType, val)
			} else {
				stack.NewVariable(operation.Target, resolvedType)
			}
		case OpCode_DeleteInto:
			// TODO: implement
		case OpCode_Exception:
			// TODO: implement
		case OpCode_Execute:
			dynamic := operation.Options[OptionDynamicExpression] == "true"
			if !dynamic && isCall(operation.PrimaryData) {
				outVars, outVals, err := iFunc.QueryCall(ctx, stack, operation.PrimaryData, operation.SecondaryData)
				if err != nil {
					return nil, err
				}
				for i, outVar := range outVars {
					if err = stack.SetVariable(ctx, outVar, outVals[i]); err != nil {
						return nil, err
					}
				}
				continue
			}
			if dynamic {
				query, err := evaluateDynamicQuery(ctx, iFunc, operation, stack)
				if err != nil {
					return nil, err
				}
				operation.PrimaryData = query
				operation.SecondaryData, err = evaluateDynamicUsing(ctx, iFunc, operation, stack)
				if err != nil {
					return nil, err
				}
			}
			if len(operation.Target) > 0 {
				vars := strings.Split(operation.Target, ",")
				targetTypes := make([]*pgtypes.DoltgresType, len(vars))
				for i, varName := range vars {
					target := stack.GetVariable(varName)
					if target.Type == nil {
						if dynamic {
							stack.PopScope()
						}
						return nil, fmt.Errorf("variable `%s` could not be found", varName)
					}
					targetTypes[i] = target.Type
				}
				row, rowFound, err := iFunc.QueryRowReturn(ctx, stack, operation.PrimaryData, targetTypes, operation.SecondaryData)
				if err != nil {
					if dynamic {
						stack.PopScope()
					}
					return nil, err
				}
				// When the query matches nothing, every target is set to NULL rather than left alone.
				for i, varName := range vars {
					var val any
					if rowFound {
						val = row[i]
					}
					if err = stack.SetVariable(ctx, varName, val); err != nil {
						if dynamic {
							stack.PopScope()
						}
						return nil, err
					}
				}
				if setsFound(operation) {
					if err = stack.SetFound(ctx, rowFound); err != nil {
						if dynamic {
							stack.PopScope()
						}
						return nil, err
					}
				}
			} else {
				_, rows, err := iFunc.QueryMultiReturn(ctx, stack, operation.PrimaryData, operation.SecondaryData)
				if err != nil {
					if dynamic {
						stack.PopScope()
					}
					return nil, err
				}
				if setsFound(operation) {
					if err = stack.SetFound(ctx, queryProducedRow(rows)); err != nil {
						if dynamic {
							stack.PopScope()
						}
						return nil, err
					}
				}
			}
			if dynamic {
				stack.PopScope()
			}
		case OpCode_ExecuteInto:
			dynamic := operation.Options[OptionDynamicExpression] == "true"
			if dynamic {
				query, err := evaluateDynamicQuery(ctx, iFunc, operation, stack)
				if err != nil {
					return nil, err
				}
				operation.PrimaryData = query
				operation.SecondaryData, err = evaluateDynamicUsing(ctx, iFunc, operation, stack)
				if err != nil {
					return nil, err
				}
			}
			// The target is a RECORD, which takes on the shape of the query's result columns.
			schema, rows, err := iFunc.QueryMultiReturn(ctx, stack, operation.PrimaryData, operation.SecondaryData)
			if err != nil {
				if dynamic {
					stack.PopScope()
				}
				return nil, err
			}
			// Without STRICT, Postgres keeps the first row and discards the rest, and leaves every field NULL
			// when there are no rows at all.
			var row sql.Row
			if len(rows) > 0 {
				row = rows[0]
			}
			if err = stack.UpdateRecord(operation.Target, schema, row); err != nil {
				if dynamic {
					stack.PopScope()
				}
				return nil, err
			}
			if setsFound(operation) {
				if err = stack.SetFound(ctx, len(rows) > 0); err != nil {
					if dynamic {
						stack.PopScope()
					}
					return nil, err
				}
			}
			if dynamic {
				stack.PopScope()
			}
		case OpCode_DeclareRecord:
			stack.NewRecord(operation.Target, nil, nil)
			if len(operation.SecondaryData) != 0 {
				query, bindings, err := declareDefault(operation, &stack)
				if err != nil {
					return nil, err
				}
				schema, rows, err := iFunc.QueryMultiReturn(ctx, stack, query, bindings)
				if err != nil {
					return nil, err
				}
				var row sql.Row
				if len(rows) > 0 {
					row = rows[0]
				}
				schema, row = unpackRecordDefault(operation, stack, schema, row, bindings)
				if err = stack.UpdateRecord(operation.Target, schema, row); err != nil {
					return nil, err
				}
			}
		case OpCode_Get:
			// TODO: implement
		case OpCode_Goto:
			// We must compare to the index - 1, so that the increment hits our target
			if counter <= operation.Index {
				// Jumping forward leaves every scope it passes over for good, so each one is torn down
				// the same way reaching its ScopeEnd would tear it down. A labelled EXIT out of a nested
				// loop passes over that loop's ScopeEnd this way.
				for ; counter < operation.Index-1; counter++ {
					switch statements[counter].OpCode {
					case OpCode_ScopeBegin:
						stack.PushScope()
					case OpCode_ScopeEnd:
						if err := exitScope(ctx, stack); err != nil {
							return nil, err
						}
					}
				}
			} else {
				// Jumping backward passes a scope's ScopeBegin only when that scope is being left for
				// good, so that is torn down like any other scope exit. A labelled CONTINUE of an outer
				// loop leaves the inner loop this way. Reaching a ScopeEnd backwards is the opposite: a
				// scope that already closed is being re-entered, and the fresh scope this pushes carries
				// nothing to tear down when the walk reaches its ScopeBegin a moment later.
				for ; counter > operation.Index-1; counter-- {
					switch statements[counter].OpCode {
					case OpCode_ScopeBegin:
						if err := exitScope(ctx, stack); err != nil {
							return nil, err
						}
					case OpCode_ScopeEnd:
						stack.PushScope()
					}
				}
			}
		case OpCode_If:
			bindings, err := stack.ExpandWholeRowReference(operation.PrimaryData, operation.SecondaryData, "query")
			if err != nil {
				return nil, err
			}
			retVal, err := iFunc.QuerySingleReturn(ctx, stack, operation.PrimaryData, pgtypes.Bool, bindings)
			if err != nil {
				return nil, err
			}
			// PostgreSQL treats a condition that evaluates to NULL as false.
			conditionMet, _ := retVal.(bool)
			if isLoopCondition(operation) {
				// An integer FOR loop has no cursor to carry the fact that its body ran, so its condition
				// is what records it, for the FOUND the loop reports once it is left.
				stack.MarkScopeLoop(conditionMet)
			}
			if conditionMet {
				// We're never changing the scope, so we can just assign it directly.
				// Also, we must assign to index-1, so that the increment hits our target.
				counter = operation.Index - 1
			}
		case OpCode_InsertInto:
			// TODO: implement
		case OpCode_Perform:
			_, rows, err := iFunc.QueryMultiReturn(ctx, stack, operation.PrimaryData, operation.SecondaryData)
			if err != nil {
				return nil, err
			}
			if err = stack.SetFound(ctx, queryProducedRow(rows)); err != nil {
				return nil, err
			}
		case OpCode_Raise:
			// TODO: Use the client_min_messages config param to determine which
			//       notice levels to send to the client.
			// https://www.postgresql.org/docs/current/runtime-config-client.html#GUC-CLIENT-MIN-MESSAGES

			message, err := evaluteNoticeMessage(ctx, iFunc, operation, stack)
			if err != nil {
				return nil, err
			}

			if operation.PrimaryData == "EXCEPTION" {
				// A RAISE that does not name a SQLSTATE reports the code PostgreSQL gives a bare RAISE.
				code := pgcode.RaiseException
				if sqlState, ok := sqlStateFromErrCode(operation.Options[errCodeOptionKey]); ok {
					code = pgcode.MakeCode(sqlState)
				}
				return nil, pgerror.New(code, message)
			} else {
				noticeResponse := &pgproto3.NoticeResponse{
					Severity: operation.PrimaryData,
					Message:  message,
				}
				if err = applyNoticeOptions(ctx, noticeResponse, operation.Options); err != nil {
					return nil, err
				}
				sess := dsess.DSessFromSess(ctx.Session)
				sess.Notice(noticeResponse)
			}
		case OpCode_Return:
			// If RETURN QUERY results are being buffered, return those
			if len(stack.ReturnQueryResults()) > 0 {
				records := stack.ReturnQueryResults()

				// A function that declares a single, non-composite result column returns that column's value
				// directly rather than a one-field record.
				returnsRecord := iFunc.GetReturn().TypCategory == pgtypes.TypeCategory_CompositeTypes
				rows := make([]sql.Row, len(records))
				for i, record := range records {
					if !returnsRecord && len(record) == 1 {
						rows[i] = sql.Row{record[0].Value}
					} else {
						rows[i] = sql.Row{record}
					}
				}

				return sql.RowsToRowIter(rows...), nil
			}

			if len(stack.outParams) != 0 {
				return stack.ReturnOutParamResults(), nil
			}

			if len(operation.PrimaryData) == 0 {
				return nil, nil
			}

			// TODO: handle record types properly, we'll special case triggers for now
			if iFunc.GetReturn().ID == pgtypes.Trigger.ID && len(operation.SecondaryData) == 1 {
				normalized := strings.ReplaceAll(strings.ToLower(operation.PrimaryData), " ", "")
				if normalized == "select$1;" {
					if strings.EqualFold(operation.SecondaryData[0], TriggerNewRecordName) {
						return *stack.GetVariable(TriggerNewRecordName).Value, nil
					} else if strings.EqualFold(operation.SecondaryData[0], TriggerOldRecordName) {
						return *stack.GetVariable(TriggerOldRecordName).Value, nil
					}
				}
			}
			bindings, err := stack.ExpandWholeRowReference(operation.PrimaryData, operation.SecondaryData, "query")
			if err != nil {
				return nil, err
			}
			val, err := iFunc.QuerySingleReturn(ctx, stack, operation.PrimaryData, iFunc.GetReturn(), bindings)
			if err != nil {
				return nil, err
			}

			// If this is a set returning function, then we need to return a RowIter and wrap
			// the composite value in a sql.Row.
			if iFunc.IsSRF() {
				return sql.RowsToRowIter(sql.Row{val}), nil
			}
			return val, err
		case OpCode_ForQueryInit:
			schema, rows, err := iFunc.QueryMultiReturn(ctx, stack, operation.PrimaryData, operation.SecondaryData)
			if err != nil {
				return nil, err
			}
			stack.InitCursor(schema, rows)
			// The loop reports FOUND when it is left even if the query matched nothing.
			stack.MarkScopeLoop(false)
		case OpCode_ForQueryNext:
			schema, row, ok := stack.AdvanceCursor()
			if !ok {
				// Jump forward past the loop body and back-goto, same mechanism as OpCode_If. The loop's
				// ScopeEnd is what closes the cursor and reports FOUND, since every way out of the loop
				// reaches it and this one does not.
				counter = operation.Index - 1
			} else {
				stack.MarkScopeLoop(true)
				var err error
				if len(operation.SecondaryData) > 0 {
					err = stack.UpdateVariables(ctx, iFunc, operation.SecondaryData, schema, row)
				} else {
					err = stack.UpdateRecord(operation.Target, schema, row)
				}
				if err != nil {
					return nil, err
				}
			}
		case OpCode_ReturnQuery:
			schema, rows, err := iFunc.QueryMultiReturn(ctx, stack, operation.PrimaryData, operation.SecondaryData)
			if err != nil {
				return nil, err
			}
			records, err := convertRowsToRecords(schema, rows)
			if err != nil {
				return nil, err
			}
			stack.BufferReturnQueryResults(records)
			if err = stack.SetFound(ctx, len(rows) > 0); err != nil {
				return nil, err
			}
		case OpCode_ScopeBegin:
			stack.PushScope()
		case OpCode_ScopeEnd:
			if err := exitScope(ctx, stack); err != nil {
				return nil, err
			}
		case OpCode_SelectInto:
			// TODO: implement
		case OpCode_UpdateInto:
			// TODO: implement
		default:
			panic("unimplemented opcode")
		}
	}
	return nil, nil
}

// unpackRecordDefault turns the single record-valued result of a RECORD default into the record's fields.
// A whole-record default such as `whole RECORD := NEW` keeps the source record's field names; a ROW(...)
// default has PostgreSQL's anonymous f1, f2, ... names.
func unpackRecordDefault(operation InterpreterOperation, stack InterpreterStack, schema sql.Schema, row sql.Row, bindings []string) (sql.Schema, sql.Row) {
	if len(schema) != 1 || len(row) != 1 {
		return schema, row
	}
	fields, ok := row[0].([]pgtypes.RecordValue)
	if !ok {
		return schema, row
	}
	if len(bindings) == 1 && len(operation.SecondaryData) > DeclareDefaultSourceIndex &&
		NormalizeIdentifier(operation.SecondaryData[DeclareDefaultSourceIndex]) == bindings[0] {
		source := stack.GetVariable(bindings[0])
		if source.IsRecord && len(source.Record) > 0 {
			return source.Record, recordValueRow(fields)
		}
	}
	unpackedSchema := make(sql.Schema, len(fields))
	for i, field := range fields {
		fieldType := field.Type
		if doltgresType, ok := fieldType.(*pgtypes.DoltgresType); ok && doltgresType.ID == pgtypes.Unknown.ID {
			// A string literal in a ROW constructor is initially unknown, but a RECORD stores it as text.
			fieldType = pgtypes.Text
		}
		unpackedSchema[i] = &sql.Column{Name: fmt.Sprintf("f%d", i+1), Type: fieldType}
	}
	return unpackedSchema, recordValueRow(fields)
}

func recordValueRow(fields []pgtypes.RecordValue) sql.Row {
	row := make(sql.Row, len(fields))
	for i, field := range fields {
		row[i] = field.Value
	}
	return row
}

// evaluateDynamicQuery evaluates the expression supplying a dynamic EXECUTE command string.
func evaluateDynamicQuery(ctx *sql.Context, iFunc InterpretedFunction, operation InterpreterOperation, stack InterpreterStack) (string, error) {
	bindingCount, err := strconv.Atoi(operation.Options[OptionDynamicBindingCount])
	if err != nil {
		return "", err
	}
	bindings := make([]string, bindingCount)
	for i := range bindings {
		bindings[i] = operation.Options[OptionDynamicBindingPrefix+strconv.Itoa(i)]
	}
	value, err := iFunc.QuerySingleReturn(ctx, stack, "SELECT ("+operation.PrimaryData+")::text", pgtypes.Text, bindings)
	if err != nil {
		return "", err
	}
	if value == nil {
		return "", pgerror.New(pgcode.NullValueNotAllowed, "query string argument of EXECUTE is null")
	}
	return value.(string), nil
}

// evaluateDynamicUsing evaluates USING expressions and exposes their typed values as temporary interpreter variables.
func evaluateDynamicUsing(ctx *sql.Context, iFunc InterpretedFunction, operation InterpreterOperation, stack InterpreterStack) ([]string, error) {
	usingCount, err := strconv.Atoi(operation.Options[OptionDynamicUsingCount])
	if err != nil {
		return nil, err
	}
	temporaryNames := make([]string, usingCount)
	types := make([]*pgtypes.DoltgresType, usingCount)
	values := make([]any, usingCount)
	for i := range usingCount {
		index := strconv.Itoa(i)
		bindingCount, err := strconv.Atoi(operation.Options[OptionDynamicUsingBindingCountPrefix+index])
		if err != nil {
			return nil, err
		}
		bindings := make([]string, bindingCount)
		for j := range bindings {
			bindings[j] = operation.Options[OptionDynamicUsingBindingPrefix+index+"_"+strconv.Itoa(j)]
		}
		expression := operation.Options[OptionDynamicUsingExpressionPrefix+index]
		schema, rows, err := iFunc.QueryMultiReturn(ctx, stack, "SELECT ("+expression+")", bindings)
		if err != nil {
			return nil, err
		}
		if len(schema) != 1 || len(rows) != 1 || len(rows[0]) != 1 {
			return nil, errors.New("USING expression did not return exactly one value")
		}
		typ, ok := schema[0].Type.(*pgtypes.DoltgresType)
		if !ok {
			typ, err = pgtypes.FromGmsTypeToDoltgresType(schema[0].Type)
			if err != nil {
				return nil, err
			}
		}
		types[i] = typ
		values[i] = rows[0][0]
	}
	stack.PushScope()
	for i := range usingCount {
		// A NUL byte cannot occur in a PostgreSQL identifier, so this internal binding cannot shadow a user variable.
		name := fmt.Sprintf("\x00dynamic_using_%d", i)
		stack.NewVariableWithValue(name, types[i], values[i])
		temporaryNames[i] = name
	}
	return temporaryNames, nil
}

// exitScope performs everything that leaving a scope entails. Both the ScopeEnd opcode and the forward walk
// of a Goto leave scopes, so they share this rather than each handling scope depth on its own, which would
// leave whichever of them grew a new responsibility last out of step with the other.
//
// Leaving the scope is what reports a FOR loop's FOUND: PostgreSQL sets FOUND when such a loop exits, by
// whichever path, to whether the body ran at all, and leaves it alone while the loop runs. A WHILE or plain
// LOOP never sets FOUND, so only a loop that marked its scope reports one.
func exitScope(ctx *sql.Context, stack InterpreterStack) error {
	if reportsFound, iterated := stack.ScopeLoop(); reportsFound {
		if err := stack.SetFound(ctx, iterated); err != nil {
			return err
		}
	}
	stack.PopScope()
	return nil
}

// isCall reports whether the statement is a CALL. This checks the statement rather than relying on an option, so that
// routines stored before CALL assigned its outputs do not need to be recreated.
func isCall(stmt string) bool {
	fields := strings.Fields(stmt)
	return len(fields) > 0 && strings.EqualFold(fields[0], "CALL")
}

// setsFound reports whether the operation should update the built-in FOUND variable. Only the opcodes that
// static and dynamic execution share have to ask: PostgreSQL defines a static statement as setting FOUND
// and a dynamic EXECUTE as leaving it alone.
func setsFound(operation InterpreterOperation) bool {
	return operation.Options[OptionSetsFound] == "true"
}

// declareDefault returns the query that evaluates the default of the given declaration operation, along
// with the names of the variables that query binds.
//
// An operation carrying only the source text was stored by a version that did not compile defaults, so
// its query is compiled here instead. The |stack| holds the variables declared ahead of this one, the
// same scope compilation at CREATE time would have seen.
func declareDefault(operation InterpreterOperation, stack *InterpreterStack) (query string, bindings []string, err error) {
	if len(operation.SecondaryData) > DeclareDefaultQueryIndex {
		return operation.SecondaryData[DeclareDefaultQueryIndex], operation.SecondaryData[DeclareDefaultQueryIndex+1:], nil
	}
	return compileDeclareDefault(operation.SecondaryData[DeclareDefaultSourceIndex], stack)
}

// isLoopCondition reports whether the operation is the conditional jump that advances an integer FOR loop.
func isLoopCondition(operation InterpreterOperation) bool {
	return operation.Options[OptionLoopCondition] == "true"
}

// queryProducedRow reports whether a statement produced a row for the purposes of FOUND. A data-modifying
// statement without RETURNING reports a single OkResult row no matter how many rows it touched, so for those
// it is the affected-row count that answers the question.
func queryProducedRow(rows []sql.Row) bool {
	if len(rows) == 1 && gmstypes.IsOkResult(rows[0]) {
		return rows[0][0].(gmstypes.OkResult).RowsAffected > 0
	}
	return len(rows) > 0
}

// convertRowsToRecords iterates overs |rows| and converts each field in each row
// into a RecordValue. |schema| is specified for type information.
func convertRowsToRecords(schema sql.Schema, rows []sql.Row) ([][]pgtypes.RecordValue, error) {
	records := make([][]pgtypes.RecordValue, 0, len(rows))
	for _, row := range rows {
		record := make([]pgtypes.RecordValue, len(row))
		for i, field := range row {
			t := schema[i].Type
			doltgresType, ok := t.(*pgtypes.DoltgresType)
			if !ok {
				// non-Doltgres types are still used in analysis, but we only support disk serialization
				// for Doltgres types, so we must convert the GMS type to the nearest Doltgres type here.
				// TODO: this conversion isn't fully accurate. expression.GMSCast has additional logic in
				//       its Eval() method to handle types more exactly and also handles converting the
				//       value to ensure it is well formed for the returned DoltgresType. We can't
				//       currently use GMSCast directly here though, because of a dependency cycle, so
				//       that conversion logic needs to be extracted into a package both places can import.
				var err error
				doltgresType, err = pgtypes.FromGmsTypeToDoltgresType(t)
				if err != nil {
					return nil, err
				}
			}

			record[i] = pgtypes.RecordValue{
				Value: field,
				Type:  doltgresType,
			}
		}
		records = append(records, record)
	}

	return records, nil
}

// applyNoticeOptions adds the specified |options| to the |noticeResponse|.
func applyNoticeOptions(ctx *sql.Context, noticeResponse *pgproto3.NoticeResponse, options map[string]string) error {
	for key, value := range options {
		i, err := strconv.Atoi(key)
		if err != nil {
			return err
		}

		switch NoticeOptionType(i) {
		case NoticeOptionTypeErrCode:
			// A value that does not name a SQLSTATE leaves the notice reporting the default code, rather
			// than reporting the unresolved value as though it were one.
			if sqlState, ok := sqlStateFromErrCode(value); ok {
				noticeResponse.Code = sqlState
			}
		case NoticeOptionTypeMessage:
			noticeResponse.Message = value
		case NoticeOptionTypeDetail:
			noticeResponse.Detail = value
		case NoticeOptionTypeHint:
			noticeResponse.Hint = value
		case NoticeOptionTypeConstraint:
			noticeResponse.ConstraintName = value
		case NoticeOptionTypeDataType:
			noticeResponse.DataTypeName = value
		case NoticeOptionTypeTable:
			noticeResponse.TableName = value
		case NoticeOptionTypeSchema:
			noticeResponse.SchemaName = value
		default:
			ctx.GetLogger().Warnf("unhandled notice option type: %s", key)
		}
	}
	return nil
}

// evaluteNoticeMessage evaluates the message for a RAISE NOTICE statement, including
// evaluating any specified parameters and plugging them into the message in place of
// the % placeholders.
func evaluteNoticeMessage(ctx *sql.Context, iFunc InterpretedFunction,
	operation InterpreterOperation, stack InterpreterStack) (string, error) {
	message := operation.SecondaryData[0]
	if len(operation.SecondaryData) > 1 {
		params := operation.SecondaryData[1:]
		currentParamIdx := 0

		parts := strings.Split(message, "%%")
		for i, part := range parts {
			for strings.Contains(part, "%") {
				if currentParamIdx >= len(params) {
					return "", errors.New("too few parameters specified for RAISE")
				}
				currentParam := params[currentParamIdx]
				currentParamIdx += 1
				// RAISE carries its arguments as raw source text, so a reference among them still has to
				// be folded before it will match the variable it names.
				lookupName := currentParam
				if normalized, isRef := NormalizeIdentifierPath(currentParam); isRef {
					lookupName = normalized
				}
				bindings, err := stack.ExpandWholeRowReference("$1", []string{lookupName}, "query")
				if err != nil {
					return "", err
				}
				formattedVar, varFound, err := iFunc.ApplyBindings(ctx, stack, "$1", bindings, false)
				if varFound {
					if err != nil {
						return "", err
					}
					part = strings.Replace(part, "%", formattedVar, 1)
				} else {
					retVal, err := iFunc.QuerySingleReturn(ctx, stack, fmt.Sprintf("SELECT (%s)::text", currentParam), nil, nil)
					if err != nil {
						return "", err
					}
					stringVal := fmt.Sprintf("%v", retVal) // We should always return a string, but this is just a safety net
					part = strings.Replace(part, "%", stringVal, 1)
				}
			}
			parts[i] = part
		}
		if currentParamIdx < len(params) {
			return "", errors.New("too many parameters specified for RAISE")
		}
		message = strings.Join(parts, "%")
	}
	return message, nil
}

// triggerSpecialVariables are the list of special variables for triggers.
// https://www.postgresql.org/docs/15/plpgsql-trigger.html
// TODO: NEW and OLD variables are handled separately using `InterpreterStack.NewRecord` function.
// Keys are the folded form of each name, since that is what a reference to one normalizes to.
var triggerSpecialVariables = map[string]*pgtypes.DoltgresType{
	//"new":
	//"old":
	"tg_name":         pgtypes.Name,
	"tg_when":         pgtypes.Text,
	"tg_level":        pgtypes.Text,
	"tg_op":           pgtypes.Text,
	"tg_relid":        pgtypes.Oid,
	"tg_relname":      pgtypes.Name,
	"tg_table_name":   pgtypes.Name,
	"tg_table_schema": pgtypes.Name,
	"tg_nargs":        pgtypes.Int32,
	"tg_argv":         pgtypes.TextArray,
}
