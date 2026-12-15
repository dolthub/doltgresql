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

package framework

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/cockroachdb/errors"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/lib/pq"

	"github.com/dolthub/doltgresql/core"
	"github.com/dolthub/doltgresql/core/id"
	"github.com/dolthub/doltgresql/core/procedures"
	"github.com/dolthub/doltgresql/postgres/parser/lex"
	"github.com/dolthub/doltgresql/postgres/parser/parser"
	"github.com/dolthub/doltgresql/postgres/parser/sem/tree"
	"github.com/dolthub/doltgresql/server/plpgsql"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// InterpretedFunction is the implementation of functions created using PL/pgSQL. The created functions are converted to
// a collection of operations, and an interpreter iterates over those operations to handle the logic.
type InterpretedFunction struct {
	ID                 id.Function
	ReturnType         *pgtypes.DoltgresType
	AllParams          []procedures.Parameter
	AllTypes           []*pgtypes.DoltgresType
	Variadic           bool
	IsNonDeterministic bool
	Strict             bool
	SRF                bool
	Statements         []plpgsql.InterpreterOperation
}

var _ FunctionInterface = InterpretedFunction{}
var _ plpgsql.InterpretedFunction = InterpretedFunction{}

// GetExpectedParameterCount implements the interface FunctionInterface.
func (iFunc InterpretedFunction) GetExpectedParameterCount() int {
	inputParamCount := 0
	for _, param := range iFunc.AllParams {
		switch param.Mode {
		case procedures.ParameterMode_IN, procedures.ParameterMode_INOUT, procedures.ParameterMode_VARIADIC:
			inputParamCount += 1
		}
	}
	return inputParamCount
}

// GetName implements the interface FunctionInterface.
func (iFunc InterpretedFunction) GetName() string {
	return iFunc.ID.FunctionName()
}

// GetInputParameterNamesAndTypes implements the interface InterpretedFunction.
func (iFunc InterpretedFunction) GetInputParameterNamesAndTypes() ([]string, []*pgtypes.DoltgresType) {
	var names []string
	var typs []*pgtypes.DoltgresType
	for i, param := range iFunc.AllParams {
		switch param.Mode {
		case procedures.ParameterMode_IN, procedures.ParameterMode_INOUT, procedures.ParameterMode_VARIADIC:
			names = append(names, param.Name)
			typs = append(typs, iFunc.AllTypes[i])
		}
	}
	return names, typs
}

// GetInputParameterTypes implements the interface FunctionInterface.
func (iFunc InterpretedFunction) GetInputParameterTypes() []*pgtypes.DoltgresType {
	var typs []*pgtypes.DoltgresType
	for i, param := range iFunc.AllParams {
		switch param.Mode {
		case procedures.ParameterMode_IN, procedures.ParameterMode_INOUT, procedures.ParameterMode_VARIADIC:
			typs = append(typs, iFunc.AllTypes[i])
		}
	}
	return typs
}

// GetOutputParameterNamesAndTypes implements the interface InterpretedFunction.
func (iFunc InterpretedFunction) GetOutputParameterNamesAndTypes() ([]string, []*pgtypes.DoltgresType) {
	var names []string
	var typs []*pgtypes.DoltgresType
	for i, param := range iFunc.AllParams {
		switch param.Mode {
		case procedures.ParameterMode_OUT, procedures.ParameterMode_INOUT:
			names = append(names, param.Name)
			typs = append(typs, iFunc.AllTypes[i])
		}
	}
	return names, typs
}

// GetOutParameters implements the interface FunctionInterface.
func (iFunc InterpretedFunction) GetOutParameters() sql.Schema {
	var outParams []*sql.Column
	for i, param := range iFunc.AllParams {
		switch param.Mode {
		case procedures.ParameterMode_OUT, procedures.ParameterMode_INOUT:
			outParams = append(outParams, &sql.Column{
				Name: param.Name,
				Type: iFunc.AllTypes[i],
				// TODO default val ?
			})
		}
	}
	return outParams
}

// GetReturn implements the interface FunctionInterface.
func (iFunc InterpretedFunction) GetReturn() *pgtypes.DoltgresType {
	return iFunc.ReturnType
}

// GetStatements returns the contained statements.
func (iFunc InterpretedFunction) GetStatements() []plpgsql.InterpreterOperation {
	return iFunc.Statements
}

// InternalID implements the interface FunctionInterface.
func (iFunc InterpretedFunction) InternalID() id.Id {
	return iFunc.ID.AsId()
}

// IsStrict implements the interface FunctionInterface.
func (iFunc InterpretedFunction) IsStrict() bool {
	return iFunc.Strict
}

// IsSRF implements the interface FunctionInterface.
func (iFunc InterpretedFunction) IsSRF() bool {
	return iFunc.SRF
}

// NonDeterministic implements the interface FunctionInterface.
func (iFunc InterpretedFunction) NonDeterministic() bool {
	return iFunc.IsNonDeterministic
}

// IsCVariadic implements the FunctionInterface interface.
func (iFunc InterpretedFunction) IsCVariadic() bool {
	return false
}

// VariadicIndex implements the interface FunctionInterface.
func (iFunc InterpretedFunction) VariadicIndex() int {
	// TODO: implement variadic
	return -1
}

// QuerySingleReturn handles queries that are supposed to return a single value.
func (iFunc InterpretedFunction) QuerySingleReturn(ctx *sql.Context, stack plpgsql.InterpreterStack, stmt string, targetType *pgtypes.DoltgresType, bindings []string) (val any, err error) {
	stmt, _, err = iFunc.ApplyBindings(ctx, stack, stmt, bindings, true)
	if err != nil {
		return nil, err
	}

	return sql.RunInterpreted(ctx, func(subCtx *sql.Context) (any, error) {
		sch, rowIter, _, err := stack.Runner().QueryWithBindings(subCtx, stmt, nil, nil, nil)
		if err != nil {
			return nil, err
		}
		rows, err := sql.RowIterToRows(subCtx, rowIter)
		if err != nil {
			return nil, err
		}
		if len(sch) != 1 {
			return nil, errors.New("expression does not result in a single value")
		}
		if len(rows) != 1 {
			return nil, errors.New("expression returned multiple result sets")
		}
		if len(rows[0]) != 1 {
			return nil, errors.New("expression returned multiple results")
		}
		return iFunc.CastQueryValue(subCtx, rows[0][0], sch[0].Type, targetType)
	})
}

// CastQueryValue converts |val|, which a query produced with the column type |columnType|, into the form
// expected by |targetType| using an assignment cast. A nil |targetType| leaves the value as it is.
func (iFunc InterpretedFunction) CastQueryValue(ctx *sql.Context, val any, columnType sql.Type, targetType *pgtypes.DoltgresType) (any, error) {
	if targetType == nil {
		return val, nil
	}
	if val == nil {
		return nil, nil
	}
	sourceType, ok := columnType.(*pgtypes.DoltgresType)
	if !ok {
		// TODO: We ensure we have a DoltgresType, but we should also convert the value to
		//       ensure it's in the correct form for the DoltgresType. This logic lives in
		//       pgexpressions.GMSCast, but need to be extracted to avoid a dependency cycle
		//       so it can be used here and from server.plpgsql.
		var err error
		sourceType, err = pgtypes.FromGmsTypeToDoltgresType(columnType)
		if err != nil {
			return nil, err
		}
	}
	castsColl, err := core.GetCastsCollectionFromContext(ctx, "")
	if err != nil {
		return nil, err
	}
	cast, err := castsColl.GetAssignmentCast(ctx, sourceType, targetType)
	if err != nil {
		return nil, err
	}
	if !cast.ID.IsValid() {
		// TODO: We're using assignment casting, but for some reason we have to use I/O casting here, which is incorrect?
		//  We need to dig into this and figure out exactly what's happening, as this is "wrong" according to what
		//  I understand. This lines up more with explicit casting, but it's supposed to be assignment.
		//  Maybe there are specific rules for pgsql?
		if sourceType.TypCategory == pgtypes.TypeCategory_StringTypes {
			cast.ID = id.NewCast(sourceType.ID, targetType.ID)
			cast.UseInOut = true
		} else {
			return nil, errors.New("no valid cast for return value")
		}
	}
	return cast.Eval(ctx, val, sourceType, targetType)
}

// QueryRowReturn handles a statement whose result is written into an INTO clause's targets. It returns the
// first row of the result with each value cast to the matching entry of |targetTypes|, and reports whether
// the query produced a row at all. Any rows after the first are discarded, and no rows is not an error:
// that is what PL/pgSQL does for an INTO clause without STRICT.
func (iFunc InterpretedFunction) QueryRowReturn(ctx *sql.Context, stack plpgsql.InterpreterStack, stmt string, targetTypes []*pgtypes.DoltgresType, bindings []string) (row sql.Row, ok bool, err error) {
	schema, rows, err := iFunc.QueryMultiReturn(ctx, stack, stmt, bindings)
	if err != nil {
		return nil, false, err
	}
	if len(rows) == 0 {
		return nil, false, nil
	}
	if len(rows[0]) != len(targetTypes) {
		return nil, false, errors.Errorf("INTO expects %d values, query returned %d", len(targetTypes), len(rows[0]))
	}
	row, err = sql.RunInterpreted(ctx, func(subCtx *sql.Context) (sql.Row, error) {
		castRow := make(sql.Row, len(targetTypes))
		for i := range castRow {
			castVal, err := iFunc.CastQueryValue(subCtx, rows[0][i], schema[i].Type, targetTypes[i])
			if err != nil {
				return nil, err
			}
			castRow[i] = castVal
		}
		return castRow, nil
	})
	if err != nil {
		return nil, false, err
	}
	return row, true, nil
}

// QueryMultiReturn handles queries that may return multiple values over multiple rows.
func (iFunc InterpretedFunction) QueryMultiReturn(ctx *sql.Context, stack plpgsql.InterpreterStack, stmt string, bindings []string) (schema sql.Schema, rows []sql.Row, err error) {
	stmt, _, err = iFunc.ApplyBindings(ctx, stack, stmt, bindings, true)
	if err != nil {
		return nil, nil, err
	}

	rows, err = sql.RunInterpreted(ctx, func(subCtx *sql.Context) (rows []sql.Row, err error) {
		var rowIter sql.RowIter
		schema, rowIter, _, err = stack.Runner().QueryWithBindings(subCtx, stmt, nil, nil, nil)
		if err != nil {
			return nil, err
		}
		// TODO: we should come up with a good way of carrying the RowIter out of the function without needing to wrap
		//  each call to QueryMultiReturn with RunInterpreted. For now, we don't check the returned rows, so this is
		//  fine.
		return sql.RowIterToRows(subCtx, rowIter)
	})
	return schema, rows, err
}

// QueryCall runs a CALL statement, returning the value of each output parameter along with the name of the variable that
// was given for it.
func (iFunc InterpretedFunction) QueryCall(ctx *sql.Context, stack plpgsql.InterpreterStack, stmt string, bindings []string) (outVars []string, outVals sql.Row, err error) {
	// The variables must be found before they're replaced by their values
	_, template, err := parseCall(stmt)
	if err != nil {
		return nil, nil, err
	}
	argVars := make([]string, len(template.Procedure.Exprs))
	outputs := &tree.CallOutputs{Writable: make([]bool, len(argVars))}
	for i, arg := range template.Procedure.Exprs {
		if namedArg, ok := arg.(*tree.NamedArgExpr); ok {
			arg = namedArg.Expr
		}
		placeholder, ok := tree.StripParens(arg).(*tree.Placeholder)
		if !ok || int(placeholder.Idx) >= len(bindings) || strings.HasSuffix(bindings[placeholder.Idx], ".*") {
			continue
		}
		argVars[i] = bindings[placeholder.Idx]
		outputs.Writable[i] = true
	}

	stmt, _, err = iFunc.ApplyBindings(ctx, stack, stmt, bindings, true)
	if err != nil {
		return nil, nil, err
	}
	parsed, callStmt, err := parseCall(stmt)
	if err != nil {
		return nil, nil, err
	}
	callStmt.Outputs = outputs
	convertedAST, err := convertToVitess(ctx, parsed)
	if err != nil {
		return nil, nil, err
	}
	rows, err := sql.RunInterpreted(ctx, func(subCtx *sql.Context) ([]sql.Row, error) {
		_, rowIter, _, err := stack.Runner().QueryWithBindings(subCtx, stmt, convertedAST, nil, nil)
		if err != nil {
			return nil, err
		}
		return sql.RowIterToRows(subCtx, rowIter)
	})
	if err != nil || len(outputs.ArgIdxs) == 0 {
		return nil, nil, err
	}
	if len(rows) != 1 || len(rows[0]) != len(outputs.ArgIdxs) {
		return nil, nil, errors.Errorf("expected CALL to return a single row with %d output values", len(outputs.ArgIdxs))
	}
	outVars = make([]string, len(outputs.ArgIdxs))
	for i, argIdx := range outputs.ArgIdxs {
		outVars[i] = argVars[argIdx]
	}
	return outVars, rows[0], nil
}

// parseCall parses the given CALL statement.
func parseCall(stmt string) (parser.Statement, *tree.Call, error) {
	parsed, err := parser.ParseOne(stmt)
	if err != nil {
		return parser.Statement{}, nil, err
	}
	callStmt, ok := parsed.AST.(*tree.Call)
	if !ok {
		return parser.Statement{}, nil, errors.Errorf("expected a CALL statement but found `%s`", parsed.AST.StatementTag())
	}
	return parsed, callStmt, nil
}

// ApplyBindings applies the given bindings to the statement. If `varFound` is false, then the error will state that
// the variable was not found (which means the error may be ignored if you're only concerned with finding a variable).
// If `varFound` is true, then the error is related to formatting the variable. `enforceType` adds casting and quotes to
// ensure that the value is correctly represented in the string.
func (InterpretedFunction) ApplyBindings(ctx *sql.Context, stack plpgsql.InterpreterStack, stmt string, bindings []string, enforceType bool) (newStmt string, varFound bool, err error) {
	if len(bindings) == 0 {
		return stmt, false, nil
	}
	newStmt = stmt
	for i := len(bindings) - 1; i >= 0; i-- {
		bindingName := bindings[i]
		variable, err := stack.GetVariableWithError(bindingName)
		if err != nil {
			// Only a name that matches no variable at all leaves the caller free to try something else; a
			// bad field on a variable that does exist is a real error that has to surface.
			return newStmt, !plpgsql.ErrVariableNotFound.Is(err), err
		}
		// A record holds a row rather than a single value, and the type it carries is only a placeholder,
		// so it is rendered from its fields before the type is considered.
		if variable.IsRecord {
			formattedRecord, err := formatRecordBinding(ctx, bindingName, variable, enforceType)
			if err != nil {
				return newStmt, true, err
			}
			newStmt = strings.ReplaceAll(newStmt, "$"+strconv.Itoa(i+1), formattedRecord)
			continue
		}
		if variable.Type == nil {
			return newStmt, false, plpgsql.ErrVariableNotFound.New(bindingName)
		}
		formattedVar, err := formatValueBinding(ctx, variable.Type, *variable.Value, enforceType)
		if err != nil {
			return newStmt, true, err
		}
		newStmt = strings.ReplaceAll(newStmt, "$"+strconv.Itoa(i+1), formattedVar)
	}
	return newStmt, true, nil
}

// formatValueBinding renders |val|, of type |typ|, for interpolation into a statement in place of a binding.
// `enforceType` adds casting and quotes to ensure that the value is correctly represented in the string.
func formatValueBinding(ctx *sql.Context, typ *pgtypes.DoltgresType, val any, enforceType bool) (string, error) {
	// A value that is itself a record, such as a record-typed field of an enclosing record, has no single
	// text form to cast. It becomes a ROW constructor over its formatted fields instead. Field names are lost
	// here, which is why a whole record named in its own right goes through formatRecordBinding.
	if typ.ID == pgtypes.Record.ID {
		fields, ok := val.([]pgtypes.RecordValue)
		if !ok {
			return "", errors.Errorf("expected a record value, got %T", val)
		}
		formattedFields := make([]string, len(fields))
		for i, field := range fields {
			fieldType, ok := field.Type.(*pgtypes.DoltgresType)
			if !ok {
				return "", errors.Errorf("field %d of record does not have a Postgres type", i)
			}
			var err error
			formattedFields[i], err = formatValueBinding(ctx, fieldType, field.Value, enforceType)
			if err != nil {
				return "", err
			}
		}
		return fmt.Sprintf("ROW(%s)", strings.Join(formattedFields, ", ")), nil
	}
	formattedVar := "NULL"
	if val != nil {
		var err error
		formattedVar, err = typ.FormatValueWithContext(ctx, val)
		if err != nil {
			return "", err
		}
		if enforceType {
			switch typ.TypCategory {
			case pgtypes.TypeCategory_ArrayTypes, pgtypes.TypeCategory_CompositeTypes, pgtypes.TypeCategory_DateTimeTypes, pgtypes.TypeCategory_StringTypes, pgtypes.TypeCategory_UserDefinedTypes:
				formattedVar = pq.QuoteLiteral(formattedVar)
			}
		}
	}
	if !enforceType {
		return formattedVar, nil
	}
	if typ.TypCategory == pgtypes.TypeCategory_CompositeTypes {
		return fmt.Sprintf(`(%s::%s)`, formattedVar, typ.String()), nil
	}
	return fmt.Sprintf(`((%s)::%s)`, formattedVar, typ.String()), nil
}

// formatRecordBinding renders the record |variable|, named |bindingName|, as a whole. With `enforceType` it
// becomes an expression carrying the field names alongside the values, so that a function receiving it, such
// as to_jsonb(), sees the fields PostgreSQL would; without it, its text representation, which is what RAISE
// interpolates into a message.
func formatRecordBinding(ctx *sql.Context, bindingName string, variable plpgsql.InterpreterVariableReference, enforceType bool) (string, error) {
	if len(variable.Record) == 0 {
		// A RECORD variable has no shape until something is assigned to it, so it has no fields to render.
		return "", plpgsql.ErrRecordNotAssigned.New(bindingName)
	}
	row, _ := (*variable.Value).(sql.Row)
	if !enforceType {
		fields := make([]pgtypes.RecordValue, len(variable.Record))
		for i, col := range variable.Record {
			fields[i] = pgtypes.RecordValue{Type: col.Type}
			if i < len(row) {
				fields[i].Value = row[i]
			}
		}
		str, err := pgtypes.RecordToString(ctx, fields)
		if err != nil {
			return "", err
		}
		formatted, ok := str.(string)
		if !ok {
			return "", errors.Errorf("expected a string from record output, got %T", str)
		}
		return formatted, nil
	}
	// A row constructor would lose the field names, so the record is rendered as a single-row derived table
	// selected by its whole-row reference. The table's alias must differ from every field name, since a bare
	// name in the select list resolves to a field before it resolves to the table.
	alias := "record"
	for recordHasField(variable.Record, alias) {
		alias += "_"
	}
	sb := strings.Builder{}
	sb.WriteString("(SELECT ")
	sb.WriteString(lex.QuoteIdent(alias))
	sb.WriteString(" FROM (SELECT ")
	for i, col := range variable.Record {
		colType, ok := col.Type.(*pgtypes.DoltgresType)
		if !ok {
			return "", errors.Errorf("field `%s` of record `%s` does not have a Postgres type", col.Name, bindingName)
		}
		var val any
		if i < len(row) {
			val = row[i]
		}
		formattedField, err := formatValueBinding(ctx, colType, val, true)
		if err != nil {
			return "", err
		}
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(formattedField)
		sb.WriteString(" AS ")
		sb.WriteString(lex.QuoteIdent(col.Name))
	}
	sb.WriteString(") ")
	sb.WriteString(lex.QuoteIdent(alias))
	sb.WriteString(")")
	return sb.String(), nil
}

// recordHasField reports whether |sch| has a field named |name|.
func recordHasField(sch sql.Schema, name string) bool {
	for _, col := range sch {
		if strings.EqualFold(col.Name, name) {
			return true
		}
	}
	return false
}

// enforceInterfaceInheritance implements the interface FunctionInterface.
func (iFunc InterpretedFunction) enforceInterfaceInheritance(error) {}
