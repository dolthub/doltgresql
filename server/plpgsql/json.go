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

	"github.com/dolthub/doltgresql/postgres/parser/lex"
	"github.com/dolthub/doltgresql/postgres/parser/pgcode"
)

// action exists to match the expected JSON format.
type action struct {
	StmtBlock plpgSQL_stmt_block `json:"PLpgSQL_stmt_block"`
}

// cond exists to match the expected JSON format.
type cond struct {
	Expression plpgSQL_expr `json:"PLpgSQL_expr"`
}

// datatype exists to match the expected JSON format.
type datatype struct {
	Type plpgSQL_type `json:"PLpgSQL_type"`
}

// default_val exists to match the expected JSON format.
type default_val struct {
	Var plpgSQL_expr `json:"PLpgSQL_expr"`
}

// datum exists to match the expected JSON format.
type datum struct {
	Record      *plpgSQL_rec      `json:"PLpgSQL_rec"`
	RecordField *plpgSQL_recfield `json:"PLpgSQL_recfield"`
	Row         *plpgSQL_row      `json:"PLpgSQL_row"`
	Variable    *plpgSQL_var      `json:"PLpgSQL_var"`
}

// elsif exists to match the expected JSON format.
type elsif struct {
	ElseIf plpgSQL_if_elsif `json:"PLpgSQL_if_elsif"`
}

// expr exists to match the expected JSON format.
type expr struct {
	Expression plpgSQL_expr `json:"PLpgSQL_expr"`
}

// field exists to match the expected JSON format.
type field struct {
	Name           string `json:"name"`
	VariableNumber int32  `json:"varno"`
}

// function exists to match the expected JSON format.
type function struct {
	Function plpgSQL_block `json:"PLpgSQL_function"`
}

// plpgSQL_block exists to match the expected JSON format.
type plpgSQL_block struct {
	NewVariableNumber int32   `json:"new_varno"`
	OldVariableNumber int32   `json:"old_varno"`
	Datums            []datum `json:"datums"`
	Action            action  `json:"action"`
}

// plpgSQL_expr exists to match the expected JSON format.
type plpgSQL_expr struct {
	Query     string `json:"query"`
	ParseMode int32  `json:"parseMode"`
}

// plpgSQL_if_elsif exists to match the expected JSON format.
type plpgSQL_if_elsif struct {
	Condition  cond        `json:"cond"`
	Then       []statement `json:"stmts"`
	LineNumber int32       `json:"lineno"`
}

// plpgSQL_rec exists to match the expected JSON format.
type plpgSQL_rec struct {
	RefName     string      `json:"refname"`
	DatumNumber int32       `json:"dno"`
	Default     default_val `json:"default_val"`
}

// plpgSQL_recfield exists to match the expected JSON format.
type plpgSQL_recfield struct {
	FieldName          string `json:"fieldname"`
	RecordParentNumber int32  `json:"recparentno"`
}

// plpgSQL_row exists to match the expected JSON format.
type plpgSQL_row struct {
	RefName    string  `json:"refname"`
	Fields     []field `json:"fields"`
	LineNumber int32   `json:"lineno"`
}

// plpgSQL_stmt_assign exists to match the expected JSON format.
type plpgSQL_stmt_assign struct {
	Expression     expr  `json:"expr"`
	VariableNumber int32 `json:"varno"`
	LineNumber     int32 `json:"lineno"`
}

// plpgSQL_stmt_block exists to match the expected JSON format.
type plpgSQL_stmt_block struct {
	Body       []statement `json:"body"`
	Label      string      `json:"label"`
	LineNumber int32       `json:"lineno"`
}

// plpgSQL_stmt_call exists to match the expected JSON format.
type plpgSQL_stmt_call struct {
	LineNumber int32 `json:"lineno"`
	Expression expr  `json:"expr"`
	IsCall     bool  `json:"is_call"`
	Target     datum `json:"target"`
}

// plpgSQL_stmt_case exists to match the expected JSON format.
type plpgSQL_stmt_case struct {
	LineNumber int32 `json:"lineno"`
	Expression expr  `json:"t_expr"`
	// VarNo indicates the ID for the __Case__Variable_N__ variable that holds the evaluated
	// value of the case expression.
	VarNo    int32       `json:"t_varno"`
	WhenList []statement `json:"case_when_list"`
	HasElse  bool        `json:"have_else"`
	Else     []statement `json:"else_stmts"`
}

// plpgSQL_stmt_dynexecute exists to match the expected JSON format.
type plpgSQL_stmt_dynexecute struct {
	LineNumber int32     `json:"lineno"`
	Into       bool      `json:"into"`
	Query      expr      `json:"query"`
	Target     datum     `json:"target"`
	Params     []sqlstmt `json:"params"`
}

// plpgSQL_case_when exists to match the expected JSON format.
type plpgSQL_case_when struct {
	LineNumber int32       `json:"lineno"`
	Expression expr        `json:"expr"`
	Body       []statement `json:"stmts"`
}

// plpgSQL_stmt_execsql exists to match the expected JSON format.
type plpgSQL_stmt_execsql struct {
	SQLStmt    sqlstmt `json:"sqlstmt"`
	LineNumber int32   `json:"lineno"`
	Into       bool    `json:"into"`
	Target     datum   `json:"target"`
}

// plpgSQL_stmt_exit exists to match the expected JSON format.
type plpgSQL_stmt_exit struct {
	Label      string `json:"label"`
	IsExit     bool   `json:"is_exit"`
	Condition  *expr  `json:"cond"`
	LineNumber int32  `json:"lineno"`
}

// plpgSQL_stmt_foreach_a exists to match the expected JSON format.
type plpgSQL_stmt_foreach_a struct {
	Label      string      `json:"label"`
	VarNo      int32       `json:"varno"`
	Slice      int32       `json:"slice"`
	Expression expr        `json:"expr"`
	Body       []statement `json:"body"`
	LineNumber int32       `json:"lineno"`
}

// plpgSQL_stmt_fori exists to match the expected JSON format.
type plpgSQL_stmt_fori struct {
	Label      string      `json:"label"`
	Var        datum       `json:"var"`
	Lower      *expr       `json:"lower"`
	Upper      *expr       `json:"upper"`
	Step       *expr       `json:"step"`
	Reverse    bool        `json:"reverse"`
	Body       []statement `json:"body"`
	LineNumber int32       `json:"lineno"`
}

// plpgSQL_stmt_fors exists to match the expected JSON format.
type plpgSQL_stmt_fors struct {
	Label      string      `json:"label"`
	Var        datum       `json:"var"`
	Body       []statement `json:"body"`
	Query      *expr       `json:"query"`
	LineNumber int32       `json:"lineno"`
}

// plpgSQL_stmt_if exists to match the expected JSON format.
type plpgSQL_stmt_if struct {
	Condition  cond        `json:"cond"`
	Then       []statement `json:"then_body"`
	ElseIf     []elsif     `json:"elsif_list"`
	Else       []statement `json:"else_body"`
	LineNumber int32       `json:"lineno"`
}

// plpgSQL_stmt_loop exists to match the expected JSON format.
type plpgSQL_stmt_loop struct {
	Body       []statement `json:"body"`
	Label      string      `json:"label"`
	LineNumber int32       `json:"lineno"`
}

// plpgSQL_stmt_perform exists to match the expected JSON format.
type plpgSQL_stmt_perform struct {
	Expression expr  `json:"expr"`
	LineNumber int32 `json:"lineno"`
}

// plpgSQL_stmt_raise exists to match the expected JSON format.
type plpgSQL_stmt_raise struct {
	LineNumber int32                          `json:"lineno"`
	ELogLevel  int32                          `json:"elog_level"`
	Message    string                         `json:"message"`
	Params     []sqlstmt                      `json:"params"`
	Options    []plpgSQL_raise_option_wrapper `json:"options"`
}

// plpgSQL_raise_option_wrapper exists to match the expected JSON format.
type plpgSQL_raise_option_wrapper struct {
	Option plpgSQL_raise_option `json:"PLpgSQL_raise_option"`
}

// plpgSQL_raise_option exists to match the expected JSON format.
type plpgSQL_raise_option struct {
	OptionType int32   `json:"opt_type"`
	Expression sqlstmt `json:"expr"`
}

// plpgSQL_stmt_return exists to match the expected JSON format.
type plpgSQL_stmt_return struct {
	Expression expr  `json:"expr"`
	LineNumber int32 `json:"lineno"`
}

// plpgSQL_stmt_return_query exists to match the expected JSON format.
type plpgSQL_stmt_return_query struct {
	Query      expr  `json:"query"`
	LineNumber int32 `json:"lineno"`
}

// plpgSQL_stmt_while exists to match the expected JSON format.
type plpgSQL_stmt_while struct {
	Condition  cond        `json:"cond"`
	Body       []statement `json:"body"`
	Label      string      `json:"label"`
	LineNumber int32       `json:"lineno"`
}

// plpgSQL_type exists to match the expected JSON format.
type plpgSQL_type struct {
	Name string `json:"typname"`
}

// plpgSQL_var exists to match the expected JSON format.
type plpgSQL_var struct {
	RefName    string      `json:"refname"`
	Type       datatype    `json:"datatype"`
	LineNumber int32       `json:"lineno"`
	Default    default_val `json:"default_val"`
}

// sqlstmt exists to match the expected JSON format.
type sqlstmt struct {
	Expr plpgSQL_expr `json:"PLpgSQL_expr"`
}

// statement exists to match the expected JSON format. Unlike other structs, this is used like a union rather than
// having a singular expected implementation.
type statement struct {
	Assignment   *plpgSQL_stmt_assign       `json:"PLpgSQL_stmt_assign"`
	Block        *plpgSQL_stmt_block        `json:"PLpgSQL_stmt_block"`
	Call         *plpgSQL_stmt_call         `json:"PLpgSQL_stmt_call"`
	Case         *plpgSQL_stmt_case         `json:"PLpgSQL_stmt_case"`
	DynExec      *plpgSQL_stmt_dynexecute   `json:"PLpgSQL_stmt_dynexecute"`
	ExecSQL      *plpgSQL_stmt_execsql      `json:"PLpgSQL_stmt_execsql"`
	Exit         *plpgSQL_stmt_exit         `json:"PLpgSQL_stmt_exit"`
	ForEachArray *plpgSQL_stmt_foreach_a    `json:"PLpgSQL_stmt_foreach_a"`
	ForILoop     *plpgSQL_stmt_fori         `json:"PLpgSQL_stmt_fori"`
	ForSLoop     *plpgSQL_stmt_fors         `json:"PLpgSQL_stmt_fors"`
	If           *plpgSQL_stmt_if           `json:"PLpgSQL_stmt_if"`
	Loop         *plpgSQL_stmt_loop         `json:"PLpgSQL_stmt_loop"`
	Perform      *plpgSQL_stmt_perform      `json:"PLpgSQL_stmt_perform"`
	Raise        *plpgSQL_stmt_raise        `json:"PLpgSQL_stmt_raise"`
	Return       *plpgSQL_stmt_return       `json:"PLpgSQL_stmt_return"`
	ReturnQuery  *plpgSQL_stmt_return_query `json:"PLpgSQL_stmt_return_query"`
	When         *plpgSQL_case_when         `json:"PLpgSQL_case_when"`
	While        *plpgSQL_stmt_while        `json:"PLpgSQL_stmt_while"`
}

// Convert converts the JSON statement into its output form.
func (stmt *plpgSQL_stmt_assign) Convert() (Assignment, error) {
	query := stmt.Expression.Expression.Query
	varName := ""
	if equalsIdx := strings.Index(query, ":="); equalsIdx > 0 {
		varName = strings.TrimSpace(query[:equalsIdx])
		query = strings.TrimSpace(query[equalsIdx+2:])
	} else if equalsIdx = strings.Index(query, "="); equalsIdx > 0 {
		varName = strings.TrimSpace(query[:equalsIdx])
		query = strings.TrimSpace(query[equalsIdx+1:])
	} else {
		return Assignment{}, errors.New("PL/pgSQL assignment cannot find `:=` sign")
	}
	return Assignment{
		// The target is raw source text, so it has to be folded the same way a reference to it would be.
		VariableName:  NormalizeIdentifier(varName),
		Expression:    query,
		VariableIndex: stmt.VariableNumber,
	}, nil
}

// Convert converts the JSON statement into its output form.
func (stmt *plpgSQL_stmt_call) Convert() (ExecuteSQL, error) {
	var target string
	var targetIsRecord bool
	if !stmt.IsCall && (stmt.Target.Row != nil || stmt.Target.Variable != nil || stmt.Target.Record != nil) {
		var err error
		target, targetIsRecord, err = intoTarget(stmt.Target)
		if err != nil {
			return ExecuteSQL{}, err
		}
	}
	return ExecuteSQL{
		Statement:      stmt.Expression.Expression.Query,
		Target:         target,
		TargetIsRecord: targetIsRecord,
	}, nil
}

// Convert converts the JSON statement into its output form.
func (stmt *plpgSQL_stmt_case) Convert(datums datumNames) (block Block, err error) {
	// If the CASE statement has a main expression, start by assigning it to a variable so
	// we can evaluate it once and only once.
	if stmt.Expression.Expression.Query != "" {
		// TODO: pg_query_go creates the definitions for these variables, and
		//       ideally users shouldn't be able to reference them. We could
		//       update all the references to them (i.e. declaration, assignment,
		//       and WHEN block exprs) to change the name to include a \0 char to
		//       prevent users from referencing them or colliding with them.
		block.Body = append(block.Body, Assignment{
			VariableName: fmt.Sprintf("__Case__Variable_%d__", stmt.VarNo),
			Expression:   stmt.Expression.Expression.Query,
			RetypeTarget: true,
		})
	}

	// Record indexes of all the GOTO ops that jump to the very end of the case block so we
	// can update them later and plug in the correct offsets after we know the final size.
	var gotoEndOpsIndexes []int

	// Add operations for each WHEN statement...
	for _, stmt := range stmt.WhenList {
		when := stmt.When
		if when == nil {
			return Block{}, fmt.Errorf("case statement WHEN clause is nil")
		}

		// pg_query_go quotes the generated variable name, which is what keeps its capitals intact when
		// the reference is folded, so the quotes are left in place.
		expressionString := when.Expression.Expression.Query

		convertedWhenBodyStatements, err := jsonConvertStatements(when.Body, datums)
		if err != nil {
			return Block{}, err
		}

		block.Body = append(block.Body,
			If{
				Condition:  expressionString,
				GotoOffset: 2,
			},
			Goto{
				// This GOTO jumps to the next WHEN block, so step over all the statements
				// from this WHEN block, plus 1 for the GOTO op we add at the end of each
				// block, and plus 1 more to move to the next statement.
				Offset: int32(len(convertedWhenBodyStatements) + 1 + 1),
			})
		block.Body = append(block.Body, convertedWhenBodyStatements...)

		// Add a GOTO op to jump to the end of the entire CASE block, and record its position
		// in the statement block so we can update it later.
		block.Body = append(block.Body, Goto{})
		gotoEndOpsIndexes = append(gotoEndOpsIndexes, len(block.Body)-1)
	}

	if stmt.HasElse {
		convertElseBodyStatements, err := jsonConvertStatements(stmt.Else, datums)
		if err != nil {
			return Block{}, err
		}
		block.Body = append(block.Body, convertElseBodyStatements...)
		// TODO: If no cases match and there is no ELSE block, then add a RAISE statement
		//       to return an error.
		//} else {
		// Sample PostgreSQL error response:
		//	     ERROR:  case not found
		//	     HINT:  CASE statement is missing ELSE part.
		//	     CONTEXT:  PL/pgSQL function interpreted_case(integer) line 5 at CASE
	}

	// Update all the GOTO ops that jump to the very end of the case block.
	for _, gotoEndOpIndex := range gotoEndOpsIndexes {
		// Sanity check that we are looking at a GOTO statement
		if _, ok := block.Body[gotoEndOpIndex].(Goto); !ok {
			return Block{}, fmt.Errorf("expected Goto statement, got %T", block.Body[gotoEndOpIndex])
		}

		block.Body[gotoEndOpIndex] = Goto{
			Offset: int32(len(block.Body) - gotoEndOpIndex),
		}
	}

	return block, nil
}

// Convert converts the JSON statement into its output form.
func (stmt *plpgSQL_stmt_dynexecute) Convert() (DynamicExecute, error) {
	var params []string
	for _, param := range stmt.Params {
		// USING arguments are raw source text, so a reference among them is folded the way one in an
		// ordinary expression would be.
		query := param.Expr.Query
		if normalized, isRef := NormalizeIdentifierPath(query); isRef {
			query = normalized
		}
		params = append(params, query)
	}
	var target string
	var targetIsRecord bool
	if stmt.Into {
		var err error
		target, targetIsRecord, err = intoTarget(stmt.Target)
		if err != nil {
			return DynamicExecute{}, err
		}
	}
	return DynamicExecute{
		Query:          stmt.Query.Expression.Query,
		Params:         params,
		Target:         target,
		TargetIsRecord: targetIsRecord,
	}, nil
}

// Convert converts the JSON statement into its output form.
func (stmt *plpgSQL_stmt_execsql) Convert() (ExecuteSQL, error) {
	var target string
	var targetIsRecord bool
	if stmt.Into {
		var err error
		target, targetIsRecord, err = intoTarget(stmt.Target)
		if err != nil {
			return ExecuteSQL{}, err
		}
	}
	return ExecuteSQL{
		Statement:      stmt.SQLStmt.Expr.Query,
		Target:         target,
		TargetIsRecord: targetIsRecord,
		// An INTO clause always reports whether it found a row. Without one, only a data-modifying
		// statement touches FOUND. The INTO check comes first because the raw text of a SELECT INTO
		// still carries the INTO clause, which parses as something else entirely.
		SetsFound: stmt.Into || isDataModifying(stmt.SQLStmt.Expr.Query),
	}, nil
}

// intoTarget returns the name of the variable that an INTO clause writes to. A row target (which is what
// PL/pgSQL builds for a list of scalar variables, or for a variable declared as %ROWTYPE) is returned as a
// comma-separated list of its field names. A record target is returned by name, with |isRecord| set, since
// a record takes on the shape of whatever is assigned to it rather than having one of its own.
func intoTarget(target datum) (name string, isRecord bool, err error) {
	switch {
	case target.Row != nil:
		names := make([]string, len(target.Row.Fields))
		for i, rowField := range target.Row.Fields {
			names[i] = rowField.Name
		}
		return strings.Join(names, ","), false, nil
	case target.Variable != nil:
		return target.Variable.RefName, false, nil
	case target.Record != nil:
		return target.Record.RefName, true, nil
	default:
		// The datum struct is a union of pointers, so printing its type here would only ever say
		// "plpgsql.datum". Name the arms we do handle instead.
		return "", false, errors.New("unhandled INTO target: expected a record, row, or variable")
	}
}

// Convert converts the JSON statement into its output form.
func (stmt *plpgSQL_stmt_exit) Convert() Statement {
	offset := int32(-1)
	if stmt.IsExit {
		offset = 1
	}
	var gotoStmt Goto
	if len(stmt.Label) > 0 {
		gotoStmt = Goto{
			Offset: offset,
			Label:  stmt.Label,
		}
	} else {
		gotoStmt = Goto{
			Offset:         offset,
			NearestScopeOp: true,
		}
	}
	if stmt.Condition == nil {
		return gotoStmt
	} else {
		return Block{
			Body: []Statement{
				If{
					Condition:  stmt.Condition.Expression.Query,
					GotoOffset: 2,
				},
				Goto{Offset: 2},
				gotoStmt,
			},
		}
	}
}

// Fields of the two records a FOREACH loop works through: one holds the loop's expression and the name of
// its type, the other each element in turn. Each name doubles as the column alias its query produces.
const (
	foreachArrayField   = "__foreach_array__"
	foreachTypeField    = "__foreach_type__"
	foreachElementField = "__foreach_element__"
)

// Convert converts the JSON statement into its output form.
func (stmt *plpgSQL_stmt_foreach_a) Convert(datums datumNames) (block Block, err error) {
	block.Label = stmt.Label
	block.IsLoop = true

	varName, err := datums.Name(stmt.VarNo)
	if err != nil {
		return Block{}, err
	}

	// The expression is evaluated once into a record before the loop is entered: PostgreSQL guarantees
	// that, and it lets the checks below read the value without evaluating it again. The name of its type
	// rides along, since a check reports it and it is not known until the expression runs.
	//
	// These names reach generated SQL, so they are built from the line number rather than the loop variable,
	// which a quoted declaration could spell anything at all. Nested loops on one line then share the names,
	// which is safe: the inner declarations shadow the outer for as long as they run.
	srcName := fmt.Sprintf("__foreach_src_%d__", stmt.LineNumber)
	rowName := fmt.Sprintf("__foreach_row_%d__", stmt.LineNumber)
	arrayRef := srcName + "." + foreachArrayField
	typeRef := srcName + "." + foreachTypeField
	evaluateQuery := fmt.Sprintf(
		"SELECT __foreach_value__ AS %s, CAST(pg_typeof(__foreach_value__) AS TEXT) AS %s "+
			"FROM (SELECT (%s) AS __foreach_value__) AS __foreach_input__",
		foreachArrayField, foreachTypeField, stmt.Expression.Expression.Query)

	// unnest visits the elements in the order the array holds them. Going through a record is what lets the
	// cursor machinery fetch them, and assigning out of it is what casts each to the variable's declared type.
	iterateQuery := fmt.Sprintf("SELECT __foreach_source__ AS %s FROM unnest(%s) AS __foreach_source__",
		foreachElementField, arrayRef)

	if stmt.Slice > 0 {
		iterateQuery = fmt.Sprintf("SELECT __foreach_source__ AS %s FROM __doltgres_foreach_slice(%s,%d) AS __foreach_source__", foreachElementField, arrayRef, stmt.Slice)
	}

	convertedBody, err := jsonConvertStatements(stmt.Body, datums)
	if err != nil {
		return Block{}, err
	}
	bodySize := OperationSizeForStatements(convertedBody)

	// Layout inside the block (ScopeBegin, the records' declarations, and ScopeEnd are added by
	// Block.AppendOperations):
	//   [0] ExecuteSQL    – evaluate the expression into the record, alongside the name of its type
	//   [1] If            – the expression yielded an array, so skip the raise below
	//   [2] Raise         – the expression did not yield an array
	//   [3] If            – the array is not null, so skip the raise below
	//   [4] Raise         – the array is null
	//   [5] ForQueryInit  – execute the unnest query, store its rows in the cursor
	//   [6] ForQueryNext  – fetch the next element into the record, or jump forward by (bodySize+3) to ScopeEnd
	//   [7] Assignment    – copy the element out of the record and into the loop variable
	//   [8..8+bodySize-1] body statements
	//   [8+bodySize]      Goto back to ForQueryNext: offset = -(2 + bodySize)
	//
	// A CONTINUE targets [6] so that it fetches the next element and assigns the loop variable, rather than
	// re-evaluating the expression and re-running the query.
	block.ContinueTargetOffset = 6
	block.Records = []Record{
		{Name: srcName, Fields: []string{foreachArrayField, foreachTypeField}},
		{Name: rowName, Fields: []string{foreachElementField}},
	}
	block.Body = []Statement{
		ExecuteSQL{Statement: evaluateQuery, Target: srcName, TargetIsRecord: true},
		// PostgreSQL decides this on the element type of the value's type; the rendered type name stands
		// in for that here. The two diverge for a domain over an array, which PostgreSQL rejects as not
		// an array: pg_typeof erases the domain to its base type, so this accepts it. They diverge again
		// for an array of a user-defined element type, which regtype output spells `_elem` rather than
		// `elem[]`, so this rejects it.
		//
		// TODO: reject a domain over an array once pg_typeof reports the domain rather than its base type.
		// TODO: accept an array of a user-defined element type. Matching the `_elem` spelling is not
		//  enough on its own, since nothing in the interpreter can carry a value of such a type yet.
		If{Condition: fmt.Sprintf("%s LIKE '%%[]'", typeRef), GotoOffset: 2},
		Raise{
			Level:    NoticeLevelException.String(),
			Message:  "FOREACH expression must yield an array, not type %",
			Params:   []string{typeRef},
			SqlState: pgcode.DatatypeMismatch.String(),
		},
		If{Condition: arrayRef + " IS NOT NULL", GotoOffset: 2},
		Raise{
			Level:    NoticeLevelException.String(),
			Message:  "FOREACH expression must not be null",
			SqlState: pgcode.NullValueNotAllowed.String(),
		},
		ForQueryInit{Query: iterateQuery},
		ForQueryNext{RecordVar: rowName, GotoOffset: bodySize + 3},
		Assignment{VariableName: varName, Expression: rowName + "." + foreachElementField},
	}
	if stmt.Slice > 0 {
		checks := []Statement{
			If{Condition: fmt.Sprintf("CAST(pg_typeof(%s) AS TEXT) LIKE '%%[]'", lex.QuoteIdent(varName)), GotoOffset: 2},
			Raise{
				Level:    NoticeLevelException.String(),
				Message:  "FOREACH ... SLICE loop variable must be of an array type",
				SqlState: pgcode.DatatypeMismatch.String(),
			},
		}
		body := append([]Statement{}, block.Body[:5]...)
		body = append(body, checks...)
		block.Body = append(body, block.Body[5:]...)
		block.ContinueTargetOffset += int32(len(checks))
	}

	block.Body = append(block.Body, convertedBody...)
	block.Body = append(block.Body, Goto{Offset: -(2 + bodySize)})
	return block, nil
}

// Convert converts the JSON statement into its output form.
func (stmt *plpgSQL_stmt_fori) Convert(datums datumNames) (block Block, err error) {
	block.Label = stmt.Label
	block.IsLoop = true

	if stmt.Var.Variable == nil {
		return Block{}, errors.New("for loop variable cannot be nil")
	}
	varName := stmt.Var.Variable.RefName
	// The name is already in its declared form, so it is quoted where it goes into generated SQL rather
	// than mentioned bare, which would fold away any capitals a quoted declaration gave it. Assignment
	// targets take the plain name, since those are matched against the stack rather than parsed as SQL.
	quotedVarName := lex.QuoteIdent(varName)

	// Extract bound and step expressions
	lowerExpr := "1"
	if stmt.Lower != nil {
		lowerExpr = stmt.Lower.Expression.Query
	}
	upperExpr := "1"
	if stmt.Upper != nil {
		upperExpr = stmt.Upper.Expression.Query
	}
	stepExpr := "1"
	if stmt.Step != nil {
		stepExpr = stmt.Step.Expression.Query
	}

	// Determine init value, loop condition, and increment expression based on direction.
	// In the JSON, Lower is always the starting value and Upper is the ending bound.
	var condition, incrExpr string
	if stmt.Reverse {
		condition = fmt.Sprintf("%s >= (%s)", quotedVarName, upperExpr)
		incrExpr = fmt.Sprintf("%s - (%s)", quotedVarName, stepExpr)
	} else {
		condition = fmt.Sprintf("%s <= (%s)", quotedVarName, upperExpr)
		incrExpr = fmt.Sprintf("%s + (%s)", quotedVarName, stepExpr)
	}

	// Convert the loop body.
	convertedBody, err := jsonConvertStatements(stmt.Body, datums)
	if err != nil {
		return Block{}, err
	}
	bodySize := OperationSizeForStatements(convertedBody)

	// Build the loop body:
	//   [0]           InitAssign: varName := lower
	//   [1]           SkipIncrGoto → offset=2 → jumps to [3], so the first iteration uses lower unchanged
	//   [2]           IncrAssign: varName := varName +/- step (the CONTINUE target)
	//   [3]           If(condition, GotoOffset:2) → jumps to [5] (first body stmt) when true
	//   [4]           ExitGoto → offset=2+bodySize → jumps to ScopeEnd
	//   [5..5+N-1]    body statements (N = bodySize)
	//   [5+N]         BackGoto → offset=-(3+bodySize) → jumps back to IncrAssign at [2]
	//
	// The increment sits ahead of the condition, rather than at the end of the body, so that CONTINUE has a
	// single operation to jump to that both advances the loop and re-tests the condition.
	//
	// Because no variables are declared in this block (the loop variable is already
	// declared by the caller's DECLARE section), ScopeBegin is at M and the
	// InitAssign is at M+1, so all offsets are consistent.
	block.ContinueTargetOffset = 2
	block.Body = []Statement{
		Assignment{
			VariableName: varName,
			Expression:   lowerExpr,
		},
		Goto{
			Offset: 2,
		},
		Assignment{
			VariableName: varName,
			Expression:   incrExpr,
		},
		If{
			Condition:       condition,
			GotoOffset:      2,
			IsLoopCondition: true,
		},
		Goto{
			Offset: 2 + bodySize,
		},
	}
	block.Body = append(block.Body, convertedBody...)
	block.Body = append(block.Body,
		Goto{
			Offset: -(3 + bodySize),
		},
	)
	return block, nil
}

// Convert converts the JSON statement into its output form.
func (stmt *plpgSQL_stmt_fors) Convert(datums datumNames) (block Block, err error) {
	block.Label = stmt.Label
	block.IsLoop = true

	if stmt.Query == nil {
		return Block{}, errors.New("FOR..IN..SELECT loop must have a query")
	}

	var recordVar string
	var variableNames []string
	switch {
	case stmt.Var.Record != nil:
		recordVar = stmt.Var.Record.RefName
	case stmt.Var.Variable != nil:
		variableNames = []string{stmt.Var.Variable.RefName}
	case stmt.Var.Row != nil:
		variableNames = make([]string, len(stmt.Var.Row.Fields))
		for i, field := range stmt.Var.Row.Fields {
			variableNames[i], err = datums.Name(field.VariableNumber)
			if err != nil {
				return Block{}, err
			}
		}
	default:
		return Block{}, errors.New("FOR..IN..SELECT loop variable must be a record, row, or variable")
	}

	query := stmt.Query.Expression.Query

	convertedBody, err := jsonConvertStatements(stmt.Body, datums)
	if err != nil {
		return Block{}, err
	}
	bodySize := OperationSizeForStatements(convertedBody)

	// Layout inside the block (ScopeBegin/ScopeEnd are added by Block.AppendOperations):
	//   [0] ForQueryInit  – execute query, store rows in cursor
	//   [1] ForQueryNext  – fetch next row into varName, or jump forward by (bodySize+2) to ScopeEnd
	//   [2..2+bodySize-1] body statements
	//   [2+bodySize]      Goto back to ForQueryNext: offset = -(1 + bodySize)
	//
	// A CONTINUE must fetch the next row rather than re-run the query, so it targets the ForQueryNext at [1]
	// rather than the ForQueryInit at [0].
	block.ContinueTargetOffset = 1
	block.Body = []Statement{
		ForQueryInit{Query: query},
		ForQueryNext{RecordVar: recordVar, VariableNames: variableNames, GotoOffset: bodySize + 2},
	}
	block.Body = append(block.Body, convertedBody...)
	block.Body = append(block.Body, Goto{Offset: -(1 + bodySize)})
	return block, nil
}

// Convert converts the JSON statement into its output form.
func (stmt *plpgSQL_stmt_if) Convert(datums datumNames) (Block, error) {
	// We store all GOTOs that will need to go to the end of the block. Since we can't know that ahead of time, we store
	// their indexes and set them at the end of the function.
	type gotoEndIndex struct {
		BodyIndex int
		GotoIndex int32
	}
	var gotoEndIndexes []gotoEndIndex
	returnBlock := Block{
		Body: []Statement{
			If{
				Condition:  stmt.Condition.Expression.Query,
				GotoOffset: 2, // The operation following the conditional skips the THEN statements, so we're skipping that
			},
		},
	}
	// We'll parse our THEN statements, but we won't add them to the block just yet as we need their operation sizes
	thenStmts, err := jsonConvertStatements(stmt.Then, datums)
	if err != nil {
		return Block{}, err
	}
	// When the condition is false, we want to skip our THEN block, so we do that (plus the GOTO which finishes the THEN block)
	returnBlock.Body = append(returnBlock.Body, Goto{Offset: OperationSizeForStatements(thenStmts) + 2})
	// Then we'll append our THEN block
	returnBlock.Body = append(returnBlock.Body, thenStmts...)
	// Then we want to append the GOTO that finishes the THEN block, but we don't know the end just yet, so we'll save
	// its index and fill it in later
	gotoEndIndexes = append(gotoEndIndexes, gotoEndIndex{
		BodyIndex: len(returnBlock.Body),
		GotoIndex: OperationSizeForStatements(returnBlock.Body),
	})
	returnBlock.Body = append(returnBlock.Body, Goto{})
	// We repeat the same process for each ELSIF statement (refer to the comments above)
	for _, elseIf := range stmt.ElseIf {
		returnBlock.Body = append(returnBlock.Body, If{
			Condition:  elseIf.ElseIf.Condition.Expression.Query,
			GotoOffset: 2, // Same rules as skipping our THEN statement above
		})
		elseIfStmts, err := jsonConvertStatements(elseIf.ElseIf.Then, datums)
		if err != nil {
			return Block{}, err
		}
		returnBlock.Body = append(returnBlock.Body, Goto{Offset: OperationSizeForStatements(elseIfStmts) + 2})
		returnBlock.Body = append(returnBlock.Body, elseIfStmts...)
		gotoEndIndexes = append(gotoEndIndexes, gotoEndIndex{
			BodyIndex: len(returnBlock.Body),
			GotoIndex: OperationSizeForStatements(returnBlock.Body),
		})
		returnBlock.Body = append(returnBlock.Body, Goto{})
	}
	// Finally we handle our ELSE statements. We don't have a condition to check, so we don't have to append any
	// additional GOTOs.
	elseStmts, err := jsonConvertStatements(stmt.Else, datums)
	if err != nil {
		return Block{}, err
	}
	returnBlock.Body = append(returnBlock.Body, elseStmts...)
	// Now we'll set all of our GOTOs so that they skip to the end of the block.
	// We have to take their index position into account, since we want to skip to the end from their relative position.
	for _, idx := range gotoEndIndexes {
		returnBlock.Body[idx.BodyIndex] = Goto{Offset: OperationSizeForStatements(returnBlock.Body) - idx.GotoIndex}
	}
	return returnBlock, nil
}

// Convert converts the JSON statement into its output form.
func (stmt *plpgSQL_stmt_loop) Convert(datums datumNames) (block Block, err error) {
	// Set the block's label if one was provided
	block.Label = stmt.Label
	block.IsLoop = true
	// Convert the body of the loop first so we can determine the GOTO offset
	block.Body, err = jsonConvertStatements(stmt.Body, datums)
	if err != nil {
		return Block{}, err
	}
	// The loop returns to the beginning of the loop, skipping the body
	block.Body = append(block.Body, Goto{Offset: -OperationSizeForStatements(block.Body)})
	return block, nil
}

// Convert converts the JSON statement into its output form.
func (stmt *plpgSQL_stmt_perform) Convert() Perform {
	return Perform{
		Statement: stmt.Expression.Expression.Query,
	}
}

// Convert converts the JSON statement into its output form.
func (stmt *plpgSQL_stmt_raise) Convert() Raise {
	var params []string
	for _, param := range stmt.Params {
		// USING arguments are raw source text, so a reference among them is folded the way one in an
		// ordinary expression would be.
		query := param.Expr.Query
		if normalized, isRef := NormalizeIdentifierPath(query); isRef {
			query = normalized
		}
		params = append(params, query)
	}

	options := make(map[string]string)
	for _, option := range stmt.Options {
		options[strconv.Itoa(int(option.Option.OptionType))] = option.Option.Expression.Expr.Query
	}

	return Raise{
		Level:   NoticeLevel(uint8(stmt.ELogLevel)).String(),
		Message: stmt.Message,
		Params:  params,
		Options: options,
	}
}

// Convert converts the JSON statement into its output form.
func (stmt *plpgSQL_stmt_return) Convert() Return {
	return Return{
		Expression: stmt.Expression.Expression.Query,
	}
}

// Convert converts the JSON statement into its output form.
func (stmt *plpgSQL_stmt_return_query) Convert() ReturnQuery {
	return ReturnQuery{
		Query: stmt.Query.Expression.Query,
	}
}

// Convert converts the JSON statement into its output form.
func (stmt *plpgSQL_stmt_while) Convert(datums datumNames) (block Block, err error) {
	// Convert the body of the loop first so we can determine the GOTO offsets
	convertedLoopBodyStmts, err := jsonConvertStatements(stmt.Body, datums)
	if err != nil {
		return Block{}, err
	}

	block = Block{
		Body: []Statement{
			If{
				Condition: stmt.Condition.Expression.Query,
				// Jump forward two statements, so we skip over the GOTO below that exits the WHILE loop.
				GotoOffset: 2,
			},
			Goto{
				// Jump forward 1 statement to get to the loop body, then jump over the loop body and the
				// GOTO statement that jumps to the start of the WHILE loop.
				Offset: 1 + OperationSizeForStatements(convertedLoopBodyStmts) + 1,
			},
		},
		Label:  stmt.Label,
		IsLoop: true,
	}

	// Add the converted body of the WHILE loop, and a GOTO statement that jumps backwards past the current
	// GOTO statement, and past all the body statements, and past the GOTO statement at the start of the loop.
	block.Body = append(block.Body, convertedLoopBodyStmts...)
	block.Body = append(block.Body, Goto{Offset: -1 * (OperationSizeForStatements(convertedLoopBodyStmts) + 2)})
	return block, nil
}
