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

package framework

import (
	"fmt"
	"strings"

	cerrors "github.com/cockroachdb/errors"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/expression"
	"github.com/dolthub/go-mysql-server/sql/procedures"
	"gopkg.in/src-d/go-errors.v1"

	"github.com/dolthub/doltgresql/core"
	"github.com/dolthub/doltgresql/core/casts"
	"github.com/dolthub/doltgresql/core/id"
	procedures2 "github.com/dolthub/doltgresql/core/procedures"
	"github.com/dolthub/doltgresql/postgres/parser/pgcode"
	"github.com/dolthub/doltgresql/postgres/parser/pgerror"
	"github.com/dolthub/doltgresql/server/extensions"
	"github.com/dolthub/doltgresql/server/plpgsql"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// ErrFunctionDoesNotExist is returned when the function in use cannot be found.
var ErrFunctionDoesNotExist = errors.NewKind(`function %s does not exist`)

// Function is an expression that represents either a CompiledFunction or a QuickFunction.
type Function interface {
	sql.FunctionExpression
	sql.NonDeterministicExpression
	specificFuncImpl()
}

// CompiledFunction is an expression that represents a fully-analyzed PostgreSQL function.
type CompiledFunction struct {
	Name           string
	Arguments      []sql.Expression
	IsOperator     bool
	qualified      bool
	overloads      *Overloads
	fnOverloads    []Overload
	overload       overloadMatch
	originalTypes  []*pgtypes.DoltgresType
	callResolved   []*pgtypes.DoltgresType
	runner         sql.StatementRunner
	stashedErr     error
	distinctWindow *distinctWindowCall
}

// distinctWindowCall preserves the parsed function identity until overload resolution completes.
type distinctWindowCall struct {
	schema string
	name   string
}

var _ sql.FunctionExpression = (*CompiledFunction)(nil)
var _ sql.NonDeterministicExpression = (*CompiledFunction)(nil)
var _ procedures.InterpreterExpr = (*CompiledFunction)(nil)
var _ sql.RowIterExpression = (*CompiledFunction)(nil)
var _ sql.ExtendedTableFunction = (*CompiledFunction)(nil)
var _ sql.DistinctWindowFunctionValidator = (*CompiledFunction)(nil)

// ValidateDistinctWindow returns PostgreSQL's error for DISTINCT after overload resolution identifies the function class.
func (c *CompiledFunction) ValidateDistinctWindow(schema, name string) error {
	c.distinctWindow = &distinctWindowCall{schema: schema, name: name}
	return c.distinctWindowError()
}

// distinctWindowError classifies DISTINCT window usage from the selected overload.
func (c *CompiledFunction) distinctWindowError() error {
	if !c.overload.Valid() {
		return nil
	}
	functionName := c.distinctWindow.name
	if c.distinctWindow.schema != "" {
		functionName = c.distinctWindow.schema + "." + c.distinctWindow.name
	}
	switch c.overload.Function().(type) {
	case AggregateFunctionInterface, WindowFunctionInterface:
		return pgerror.New(pgcode.FeatureNotSupported, "DISTINCT is not implemented for window functions")
	default:
		return pgerror.Newf(pgcode.WrongObjectType,
			"DISTINCT specified, but %s is not an aggregate function", functionName)
	}
}

// NewCompiledFunction returns a newly compiled function.
func NewCompiledFunction(ctx *sql.Context, name string, args []sql.Expression, functions *Overloads, isOperator bool) *CompiledFunction {
	return newCompiledFunctionInternal(ctx, name, args, functions, functions.overloadsForParams(len(args)), isOperator, nil)
}

// newCompiledFunctionInternal is called internally, which skips steps that may have already been processed.
func newCompiledFunctionInternal(
	ctx *sql.Context,
	name string,
	args []sql.Expression,
	overloads *Overloads,
	fnOverloads []Overload,
	isOperator bool,
	runner sql.StatementRunner,
) *CompiledFunction {
	c := &CompiledFunction{
		Name:        name,
		Arguments:   args,
		IsOperator:  isOperator,
		overloads:   overloads,
		fnOverloads: fnOverloads,
		runner:      runner,
	}
	// First we'll analyze all the parameters.
	originalTypes, err := c.analyzeParameters(ctx)
	if err != nil {
		// Errors should be returned from the call to Eval, so we'll stash it for now
		c.stashedErr = err
		return c
	}
	// Next we'll resolve the overload based on the parameters given.
	overload, err := c.resolve(ctx, overloads, fnOverloads, originalTypes)
	if err != nil {
		c.stashedErr = err
		return c
	}
	// If we do not receive an overload, then the parameters given did not result in a valid match
	if !overload.Valid() {
		if isOperator {
			if strings.HasPrefix(name, "internal_binary_operator_func_") {
				opStr := strings.TrimPrefix(name, "internal_binary_operator_func_")
				var leftType, rightType string
				if len(originalTypes) > 0 {
					leftType = originalTypes[0].String()
				}
				if len(originalTypes) > 1 {
					rightType = originalTypes[1].String()
				}
				c.stashedErr = pgerror.Newf(pgcode.UndefinedFunction, "operator does not exist: %s %s %s", leftType, opStr, rightType)
				return c
			} else if strings.HasPrefix(name, "internal_unary_operator_func_") {
				opStr := strings.TrimPrefix(name, "internal_unary_operator_func_")
				var childType string
				if len(originalTypes) > 0 {
					childType = originalTypes[0].String()
				}
				c.stashedErr = pgerror.Newf(pgcode.UndefinedFunction, "operator does not exist: %s%s", opStr, childType)
				return c
			}
		}
		c.stashedErr = ErrFunctionDoesNotExist.New(c.OverloadString(originalTypes))
		return c
	}

	fn := overload.Function()

	// Then we'll handle the polymorphic types
	// https://www.postgresql.org/docs/15/extend-type-system.html#EXTEND-TYPES-POLYMORPHIC
	c.callResolved = make([]*pgtypes.DoltgresType, len(overload.params.paramTypes)+1)
	hasPolymorphicParam := false
	for i, param := range overload.params.paramTypes {
		if param.IsPolymorphicType() {
			// resolve will ensure that the parameter types are valid, so we can just assign them here
			hasPolymorphicParam = true
			c.callResolved[i] = originalTypes[i]
		} else if param.ID == pgtypes.Any.ID {
			c.callResolved[i] = originalTypes[i]
		} else if i < len(args) {
			if d, ok := args[i].Type(ctx).(*pgtypes.DoltgresType); ok {
				if param.IsRecordType() && d.IsCompositeType() {
					// Preserve the composite type's field info (CompositeAttrs) so that
					// functions like row_to_json can access column names at call time.
					param = d
				} else {
					// `param` is a default type which does not have type modifier set
					param = param.WithAttTypMod(d.GetAttTypMod())
				}
			}
			c.callResolved[i] = param
		}
	}
	returnType := fn.GetReturn()
	c.callResolved[len(c.callResolved)-1] = returnType
	if returnType.IsPolymorphicType() {
		if hasPolymorphicParam {
			c.callResolved[len(c.callResolved)-1] = c.resolvePolymorphicReturnType(overload.params.paramTypes, originalTypes, returnType)
		} else if c.Name == "array_in" || c.Name == "array_recv" || c.Name == "enum_in" || c.Name == "enum_recv" || c.Name == "anyenum_in" || c.Name == "anyenum_recv" {
			// The return type should resolve to the type of OID value passed in as second argument.
			// TODO: Possible that the oid type has a special property with polymorphic return types,
			//  in that perhaps their value will set the return type in the absence of another polymorphic type in the parameter list
		} else {
			c.stashedErr = cerrors.Errorf("A result of type %s requires at least one input of type anyelement, anyarray, anynonarray, anyenum, anyrange, or anymultirange.", returnType.String())
			return c
		}
	}

	// Lastly, we assign everything to the function struct
	c.overload = overload
	c.originalTypes = originalTypes
	return c
}

// FunctionName implements the interface sql.Expression.
func (c *CompiledFunction) FunctionName() string {
	return c.Name
}

// Description implements the interface sql.Expression.
func (c *CompiledFunction) Description() string {
	return fmt.Sprintf("The PostgreSQL function `%s`", c.Name)
}

// OutParametersSchema implements the interface sql.ExtendedTableFunction. It returns the columns this function
// produces when it is invoked in a FROM clause, which is one column per OUT parameter, or one column per field of the
// return type for a function declared RETURNS TABLE(...) or RETURNS SETOF <composite>.
func (c *CompiledFunction) OutParametersSchema() sql.Schema {
	if !c.overload.Valid() {
		return nil
	}
	if outParams := c.overload.Function().GetOutParameters(); len(outParams) > 0 {
		return outParams
	}
	return compositeReturnSchema(c.overload.Function().GetReturn())
}

// compositeReturnSchema returns one column per field of |returnType| when it is a composite type. A function declared
// RETURNS TABLE(...) stores its result columns as the fields of an anonymous composite type, and one declared
// RETURNS SETOF <composite> names an existing one, so in both cases those fields are the function's result columns in
// a FROM clause. Returns nil for every other return type.
func compositeReturnSchema(returnType *pgtypes.DoltgresType) sql.Schema {
	if returnType == nil || returnType.TypCategory != pgtypes.TypeCategory_CompositeTypes || len(returnType.CompositeAttrs) == 0 {
		return nil
	}
	schema := make(sql.Schema, len(returnType.CompositeAttrs))
	for i, attr := range returnType.CompositeAttrs {
		schema[i] = &sql.Column{
			Name: attr.Name,
			Type: attr.Type,
		}
	}
	return schema
}

// Unwrap implements the interface sql.ExtendedTableFunction.
func (c *CompiledFunction) Unwrap(v any) sql.Row {
	if !c.overload.Valid() {
		return sql.Row{v}
	}
	if rv, ok := v.([]pgtypes.RecordValue); ok {
		if len(rv) == len(c.OutParametersSchema()) {
			var r sql.Row
			for _, val := range rv {
				r = append(r, val.Value)
			}
			return r
		}
		return sql.Row{v}
	}
	return sql.Row{v}
}

// Resolved implements the interface sql.Expression.
func (c *CompiledFunction) Resolved() bool {
	for _, param := range c.Arguments {
		if !param.Resolved() {
			return false
		}
	}
	// We don't error until evaluation time, so we need to tell the engine we're resolved if there was a stashed error
	return c.stashedErr != nil || c.overload.Valid()
}

// StashedError returns the stashed error if one exists. Otherwise, returns nil.
func (c *CompiledFunction) StashedError() error {
	if c == nil {
		return nil
	}
	return c.stashedErr
}

// String implements the interface sql.Expression.
func (c *CompiledFunction) String() string {
	sb := strings.Builder{}
	sb.WriteString(c.schemaQualifiedName() + "(")
	for i, param := range c.Arguments {
		// Aliases will output the string "x as x", which is an artifact of how we build the AST, so we'll bypass it
		if alias, ok := param.(*expression.Alias); ok {
			param = alias.Child
		}
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(param.String())
	}
	sb.WriteString(")")
	return sb.String()
}

// schemaQualifiedName returns the name of the function, qualified by the schema of the overload it resolved to when
// that schema is not `pg_catalog`, or when the function is qualified. Column defaults are persisted as this string and
// re-parsed later, under a search path that may not reach the function's schema, or that may reach a different function
// of the same name first.
func (c *CompiledFunction) schemaQualifiedName() string {
	if c.IsOperator {
		return c.Name
	}
	schema := c.SchemaName()
	if schema == "" || (schema == "pg_catalog" && !c.qualified) {
		return c.Name
	}
	return schema + "." + c.Name
}

// WithQualifiedName returns a copy of this function whose string form names the schema of the overload it resolved to,
// even when that schema is `pg_catalog`. An expression that is persisted as a string keeps calling the same built-in
// function under a search path that puts another schema with a function of the same name ahead of `pg_catalog`.
func (c *CompiledFunction) WithQualifiedName() *CompiledFunction {
	nc := *c
	nc.qualified = true
	return &nc
}

// SchemaName returns the schema of the overload that the function resolved to, or an empty string if it has not
// resolved to one.
func (c *CompiledFunction) SchemaName() string {
	if !c.overload.Valid() {
		return ""
	}
	return id.Function(c.overload.Function().InternalID()).SchemaName()
}

// ResolvedParameterTypes returns the types of the parameters that the function's arguments are passed to, or nil if the
// function has not resolved to an overload.
func (c *CompiledFunction) ResolvedParameterTypes() []*pgtypes.DoltgresType {
	if !c.overload.Valid() || len(c.callResolved) == 0 {
		return nil
	}
	return c.callResolved[:len(c.callResolved)-1]
}

// IsVisible returns whether the overload that the function resolved to is found by its unqualified name under the
// current search path, which is when Postgres shows the function's name without its schema. As with Postgres's
// FunctionIsVisible, the overload must not be hidden by one with the same parameter types earlier on the path.
func (c *CompiledFunction) IsVisible(ctx *sql.Context) bool {
	if !c.overload.Valid() {
		return false
	}
	resolved := c.overload.Function()
	return functionIsVisible(ctx, c.Name, resolved.GetInputParameterTypes(), resolved.InternalID())
}

// functionIsVisible returns whether the function with the given name, parameter types, and ID is found by its
// unqualified name under the current search path.
func functionIsVisible(ctx *sql.Context, name string, paramTypes []*pgtypes.DoltgresType, functionID id.Id) bool {
	overloadTree, _, ok := (&FunctionProvider{}).overloads(ctx, "", name)
	if !ok {
		// Without user-defined overloads of the name, only a built-in function is found
		schema := id.Function(functionID).SchemaName()
		return schema == "" || schema == "pg_catalog"
	}
	visible, ok := overloadTree.ByParamType[keyForParamTypes(paramTypes)]
	return ok && visible.InternalID() == functionID
}

// BuiltInIsVisible returns whether the built-in function with the given name and parameter types is found by its
// unqualified name under the current search path, which places pg_catalog first unless it names pg_catalog later.
func BuiltInIsVisible(ctx *sql.Context, name string, paramTypes []*pgtypes.DoltgresType) bool {
	overloadTree, _, ok := (&FunctionProvider{}).overloads(ctx, "", name)
	if !ok {
		return true
	}
	visible, ok := overloadTree.ByParamType[keyForParamTypes(paramTypes)]
	return ok && id.Function(visible.InternalID()).SchemaName() == "pg_catalog"
}

// OverloadString returns the name of the function represented by the given overload.
func (c *CompiledFunction) OverloadString(types []*pgtypes.DoltgresType) string {
	sb := strings.Builder{}
	sb.WriteString(c.Name + "(")
	for i, t := range types {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(t.String())
	}
	sb.WriteString(")")
	return sb.String()
}

// Type implements the interface sql.Expression.
func (c *CompiledFunction) Type(ctx *sql.Context) sql.Type {
	if len(c.callResolved) > 0 {
		rt := c.callResolved[len(c.callResolved)-1]
		rt = getTypeIfRowType(c.IsSRF(), rt)
		// If the return type is polymorphic type, we need the underlying type to be able to
		// convert the result value using the base type.
		// TODO: need to add underlying to these types for IO input and output uses
		if rt.IsPolymorphicType() && len(c.originalTypes) > 0 {
			rt = c.originalTypes[0]
			if rt.IsArrayType() {
				return rt.ArrayBaseType()
			}
		}
		return rt
	}
	// Compilation must have errored, so we'll return the unknown type
	return pgtypes.Unknown
}

// IsNullable implements the interface sql.Expression.
func (c *CompiledFunction) IsNullable(ctx *sql.Context) bool {
	// All functions seem to return NULL when given a NULL value
	return true
}

// IsNonDeterministic implements the interface sql.NonDeterministicExpression.
func (c *CompiledFunction) IsNonDeterministic() bool {
	if c.overload.Valid() {
		return c.overload.Function().NonDeterministic()
	}
	// Compilation must have errored, so we'll just return true
	return true
}

// IsStrict returns whether this function has the STRICT property regarding nulls.
func (c *CompiledFunction) IsStrict() bool {
	if c.overload.Valid() {
		return c.overload.Function().IsStrict()
	}
	return false
}

// IsSRF returns whether this function is a set returning function.
func (c *CompiledFunction) IsSRF() bool {
	if c.overload.Valid() {
		return c.overload.Function().IsSRF()
	}
	return false
}

// IsVariadic returns whether this function has any variadic parameters.
func (c *CompiledFunction) IsVariadic() bool {
	if c.overload.Valid() {
		return c.overload.params.variadic != -1
	}
	// Compilation must have errored, so we'll just return true
	return true
}

func evalArg(ctx *sql.Context, row sql.Row, arg sql.Expression, cast *casts.Cast, targetTyp *pgtypes.DoltgresType) (any, error) {
	res, err := arg.Eval(ctx, row)
	if err != nil {
		return nil, err
	}

	var dt *pgtypes.DoltgresType
	var ok bool
	typ := arg.Type(ctx)
	if dt, ok = typ.(*pgtypes.DoltgresType); !ok {
		dt, err = pgtypes.FromGmsTypeToDoltgresType(typ)
		if err != nil {
			return nil, err
		}
		res, err = ConvertGMSValueToDoltgresValue(ctx, typ, res)
		if err != nil {
			return nil, err
		}
	}

	// Large adaptive values, such as arrays stored out-of-band, are returned from storage wrapped in a
	// sql.AnyWrapper. Unwrap the value so casts and function implementations only have to handle the standard value
	// representation.
	if res, err = sql.UnwrapAny(ctx, res); err != nil {
		return nil, err
	}

	if cast != nil {
		res, err = cast.Eval(ctx, res, dt, targetTyp)
		if err != nil {
			return nil, err
		}
	}
	return res, nil
}

func (c *CompiledFunction) func2FastPath(ctx *sql.Context, f Function2, row sql.Row, isStrict bool) (any, bool, error) {
	var cast0, cast1 *casts.Cast
	var tTyp0, tTyp1 *pgtypes.DoltgresType
	if len(c.overload.casts) == 2 {
		cast0, cast1 = &c.overload.casts[0], &c.overload.casts[1]
		tTyp0, tTyp1 = c.overload.params.paramTypes[0], c.overload.params.paramTypes[1]
		if tTyp0.ID == pgtypes.AnyArray.ID || tTyp1.ID == pgtypes.AnyArray.ID {
			return nil, false, nil
		}
	}
	arg0, err := evalArg(ctx, row, c.Arguments[0], cast0, tTyp0)
	if err != nil {
		return nil, false, err
	}
	if isStrict && arg0 == nil {
		return nil, false, nil
	}

	arg1, err := evalArg(ctx, row, c.Arguments[1], cast1, tTyp1)
	if err != nil {
		return nil, false, err
	}
	if isStrict && arg1 == nil {
		return nil, false, nil
	}

	res, err := f.Callable(ctx, ([3]*pgtypes.DoltgresType)(c.callResolved), arg0, arg1)
	if err != nil {
		return nil, false, err
	}
	return res, true, nil
}

// Eval implements the interface sql.Expression. A set-returning function returns a sql.RowIter here, with one column
// per result column, which is the shape a FROM clause consumes. EvalRowIter returns the SELECT-list shape instead,
// where a multi-column result is collapsed into a single record value per row.
func (c *CompiledFunction) Eval(ctx *sql.Context, row sql.Row) (interface{}, error) {
	res, err := c.evalRaw(ctx, row)
	if err != nil {
		return nil, err
	}
	rowIter, ok := res.(sql.RowIter)
	if !ok {
		return res, nil
	}
	if outParams := c.OutParametersSchema(); len(outParams) > 0 {
		return &recordExpandingRowIter{child: rowIter, outParams: outParams}, nil
	}
	return rowIter, nil
}

// evalRaw invokes the resolved overload, leaving the result in whatever form the function itself produced. A
// set-returning function with a multi-column result produces one record value per row here.
func (c *CompiledFunction) evalRaw(ctx *sql.Context, row sql.Row) (interface{}, error) {
	// If we have a stashed error, then we should return that now. Errors are stashed when they're supposed to be
	// returned during the call to Eval. This helps to ensure consistency with how errors are returned in Postgres.
	if c.stashedErr != nil {
		return nil, c.stashedErr
	}
	oFunc := c.overload.Function()
	isStrict := oFunc.IsStrict()
	// Fast path for Function2 without variadic parameters
	if f2, ok := oFunc.(Function2); ok && len(c.Arguments) == 2 && c.overload.params.variadic == -1 {
		res, ok, err := c.func2FastPath(ctx, f2, row, isStrict)
		if err != nil {
			return nil, err
		}
		if ok {
			return res, nil
		}
	}

	// Evaluate all arguments, returning immediately if we encounter a null argument and the function is marked STRICT
	var err error
	args := make([]any, len(c.Arguments))
	exprTypes := make([]*pgtypes.DoltgresType, len(c.Arguments))
	for i, arg := range c.Arguments {
		args[i], err = arg.Eval(ctx, row)
		if err != nil {
			return nil, err
		}
		var ok bool
		if exprTypes[i], ok = arg.Type(ctx).(*pgtypes.DoltgresType); !ok {
			dt, err := pgtypes.FromGmsTypeToDoltgresType(arg.Type(ctx))
			if err != nil {
				return nil, err
			}
			args[i], err = ConvertGMSValueToDoltgresValue(ctx, arg.Type(ctx), args[i])
			if err != nil {
				return nil, err
			}
			exprTypes[i] = dt
		}
		// Large adaptive values, such as arrays stored out-of-band, are returned from storage wrapped in a
		// sql.AnyWrapper. Unwrap the value so casts and function implementations only have to handle the standard
		// value representation.
		if args[i], err = sql.UnwrapAny(ctx, args[i]); err != nil {
			return nil, err
		}
		if args[i] == nil && isStrict {
			return nil, nil
		}
	}

	if len(c.overload.casts) > 0 {
		targetParamTypes := c.overload.params.paramTypes
		for i, arg := range args {
			// For variadic params, we need to identify the corresponding target type
			var targetType *pgtypes.DoltgresType
			isVariadicArg := c.overload.params.variadic >= 0 && i >= len(c.overload.params.paramTypes)-1
			if isVariadicArg {
				targetType = targetParamTypes[c.overload.params.variadic]
				if !targetType.IsArrayType() {
					// should be impossible, we check this at function compile time
					return nil, cerrors.Errorf("variadic arguments must be array types, was %T", targetType)
				}
				targetType = targetType.ArrayBaseType()
			} else {
				targetType = targetParamTypes[i]
				// When the declared parameter type is anyarray, the implicit cast from an
				// unknown/text argument (via UseInOut) would target anyarray.IoInput which
				// cannot be loaded as a QuickFunction. Resolve to the concrete array type
				// (e.g. _aggtype) so the cast uses the real element-type I/O path instead.
				// TODO: If targetType.ID can be resolved to the concrete type earlier in
				//       processing, then we don't need this check here anymore.
				if targetType.ID == pgtypes.AnyArray.ID {
					targetType = c.resolvePolymorphicReturnType(targetParamTypes, exprTypes, targetType)
				}
			}

			if c.overload.casts[i].ID.IsValid() {
				args[i], err = c.overload.casts[i].Eval(ctx, arg, exprTypes[i], targetType)
				if err != nil {
					return nil, err
				}
			} else {
				return nil, cerrors.Errorf("function %s is missing the appropriate implicit cast", c.OverloadString(c.originalTypes))
			}
		}
	}

	args = c.overload.params.coalesceVariadicValues(args)

	return c.callFunction(ctx, args)
}

// callFunction invokes the resolved overload with the given argument values.
func (c *CompiledFunction) callFunction(ctx *sql.Context, args []any) (interface{}, error) {
	// Arguments may be wrapped in a sql.AnyWrapper (e.g. large adaptive values stored out-of-band), so unwrap them
	// before invoking any function implementation.
	var err error
	for i, arg := range args {
		if args[i], err = sql.UnwrapAny(ctx, arg); err != nil {
			return nil, err
		}
	}
	switch f := c.overload.Function().(type) {
	case Function0:
		return f.Callable(ctx)
	case Function1:
		return f.Callable(ctx, ([2]*pgtypes.DoltgresType)(c.callResolved), args[0])
	case Function1N:
		return f.Callable(ctx, c.callResolved, args[0], args[1:])
	case Function2:
		return f.Callable(ctx, ([3]*pgtypes.DoltgresType)(c.callResolved), args[0], args[1])
	case Function2N:
		return f.Callable(ctx, c.callResolved, args[0], args[1], args[2:])
	case Function3:
		return f.Callable(ctx, ([4]*pgtypes.DoltgresType)(c.callResolved), args[0], args[1], args[2])
	case Function4:
		return f.Callable(ctx, ([5]*pgtypes.DoltgresType)(c.callResolved), args[0], args[1], args[2], args[3])
	case Function5:
		return f.Callable(ctx, ([6]*pgtypes.DoltgresType)(c.callResolved), args[0], args[1], args[2], args[3], args[4])
	case Function6:
		return f.Callable(ctx, ([7]*pgtypes.DoltgresType)(c.callResolved), args[0], args[1], args[2], args[3], args[4], args[5])
	case Function7:
		return f.Callable(ctx, ([8]*pgtypes.DoltgresType)(c.callResolved), args[0], args[1], args[2], args[3], args[4], args[5], args[6])
	case InterpretedFunction:
		return plpgsql.Call(ctx, f, c.runner, c.callResolved, args)
	case ExtensionFunction:
		extFunc, err := extensions.GetFunction(f.ExtensionName, f.ExtensionSymbol)
		if err != nil {
			return nil, err
		}
		return extFunc(ctx, args...)
	case SQLFunction:
		return CallSqlFunction(ctx, f, c.runner, args)
	default:
		return nil, cerrors.Errorf("unknown function type in CompiledFunction::Eval %T", f)
	}
}

// EvalRowIter implements sql.RowIterExpression
func (c *CompiledFunction) EvalRowIter(ctx *sql.Context, r sql.Row) (sql.RowIter, error) {
	eval, err := c.evalRaw(ctx, r)
	if err != nil {
		return nil, err
	}
	// Only real OUT parameters collapse here. A composite return type already produces one record value per row,
	// which is the shape a SELECT list wants.
	var outParams sql.Schema
	if c.overload.Valid() {
		outParams = c.overload.Function().GetOutParameters()
	}
	return rowIterForSRF(c.Name, eval, outParams)
}

// rowIterForSRF converts the value returned by a set-returning function into the sql.RowIter used to expand it in a
// SELECT list. A set-returning function with multiple OUT parameters produces one record value per row when invoked
// in a SELECT list (as opposed to one column per OUT parameter when invoked in a FROM clause), so its rows are
// collapsed into a single record column.
func rowIterForSRF(funcName string, eval any, outParams sql.Schema) (sql.RowIter, error) {
	switch v := eval.(type) {
	case sql.RowIter:
		if len(outParams) > 1 {
			return &recordCollapsingRowIter{child: v, outParams: outParams}, nil
		}
		return v, nil
	case nil:
		return nil, nil
	default:
		return nil, cerrors.Errorf("function %s returned a value of type %T, which is not a RowIter", funcName, eval)
	}
}

// recordCollapsingRowIter wraps the row iterator of a set-returning function with multiple OUT parameters, collapsing
// each multi-column row into a single record value.
type recordCollapsingRowIter struct {
	child     sql.RowIter
	outParams sql.Schema
}

var _ sql.RowIter = (*recordCollapsingRowIter)(nil)

// Next implements the interface sql.RowIter.
func (r *recordCollapsingRowIter) Next(ctx *sql.Context) (sql.Row, error) {
	row, err := r.child.Next(ctx)
	if err != nil {
		return nil, err
	}
	if len(row) != len(r.outParams) {
		return nil, cerrors.Errorf("expected %d result columns, got %d", len(r.outParams), len(row))
	}
	values := make([]pgtypes.RecordValue, len(row))
	for i := range row {
		typ, ok := r.outParams[i].Type.(*pgtypes.DoltgresType)
		if !ok {
			return nil, cerrors.Errorf("expected a Doltgres type for OUT parameter %s, got %T", r.outParams[i].Name, r.outParams[i].Type)
		}
		values[i] = pgtypes.RecordValue{
			Value: row[i],
			Type:  typ,
		}
	}
	return sql.Row{values}, nil
}

// Close implements the interface sql.RowIter.
func (r *recordCollapsingRowIter) Close(ctx *sql.Context) error {
	return r.child.Close(ctx)
}

// recordExpandingRowIter wraps the row iterator of a set-returning function whose result has multiple columns,
// expanding the single record value in each row back into one column per result column. This is the shape a FROM
// clause consumes, as opposed to the record value a SELECT list sees.
type recordExpandingRowIter struct {
	child     sql.RowIter
	outParams sql.Schema
	casts     []casts.Cast
}

var _ sql.RowIter = (*recordExpandingRowIter)(nil)

// Next implements the interface sql.RowIter.
func (r *recordExpandingRowIter) Next(ctx *sql.Context) (sql.Row, error) {
	row, err := r.child.Next(ctx)
	if err != nil {
		return nil, err
	}
	if len(row) != 1 {
		return row, nil
	}
	record, ok := row[0].([]pgtypes.RecordValue)
	if !ok || len(record) != len(r.outParams) {
		// The function's body produced a result that doesn't line up with the columns it declares, so there is
		// nothing to expand it into. Leave the row alone rather than reporting an error the SELECT-list form of the
		// same call doesn't report.
		return row, nil
	}
	if r.casts == nil {
		// A function's result rows all come from one query, so they share a set of field types and the casts only
		// have to be resolved once.
		if r.casts, err = r.resolveCasts(ctx, record); err != nil {
			return nil, err
		}
	}
	expanded := make(sql.Row, len(record))
	for i, field := range record {
		expanded[i] = field.Value
		if field.Value == nil || !r.casts[i].ID.IsValid() {
			continue
		}
		sourceType, sourceOk := field.Type.(*pgtypes.DoltgresType)
		targetType, targetOk := r.outParams[i].Type.(*pgtypes.DoltgresType)
		if !sourceOk || !targetOk {
			continue
		}
		if expanded[i], err = r.casts[i].Eval(ctx, field.Value, sourceType, targetType); err != nil {
			return nil, err
		}
	}
	return expanded, nil
}

// resolveCasts returns the cast needed to bring each field of |record| to the type of the result column it fills. A
// function body isn't required to produce the exact types the function declares (`RETURNS TABLE(n int)` over a body
// selecting a bigint, say), and the FROM clause reads these values as the declared types, so each field is assignment
// cast the way Postgres coerces a function's result. Fields that already have the declared type get an invalid cast,
// which the caller skips.
func (r *recordExpandingRowIter) resolveCasts(ctx *sql.Context, record []pgtypes.RecordValue) ([]casts.Cast, error) {
	castsColl, err := core.GetCastsCollectionFromContext(ctx, "")
	if err != nil {
		return nil, err
	}
	resolved := make([]casts.Cast, len(record))
	for i, field := range record {
		sourceType, sourceOk := field.Type.(*pgtypes.DoltgresType)
		targetType, targetOk := r.outParams[i].Type.(*pgtypes.DoltgresType)
		if !sourceOk || !targetOk || sourceType.ID == targetType.ID {
			continue
		}
		if resolved[i], err = castsColl.GetAssignmentCast(ctx, sourceType, targetType); err != nil {
			return nil, err
		}
	}
	return resolved, nil
}

// Close implements the interface sql.RowIter.
func (r *recordExpandingRowIter) Close(ctx *sql.Context) error {
	return r.child.Close(ctx)
}

// ReturnsRowIter implements the interface sql.RowIterExpression
func (c *CompiledFunction) ReturnsRowIter() bool {
	return c.IsSRF()
}

// Children implements the interface sql.Expression.
func (c *CompiledFunction) Children() []sql.Expression {
	return c.Arguments
}

// WithChildren implements the interface sql.Expression.
func (c *CompiledFunction) WithChildren(ctx *sql.Context, children ...sql.Expression) (sql.Expression, error) {
	if len(children) != len(c.Arguments) {
		return nil, sql.ErrInvalidChildrenNumber.New(len(children), len(c.Arguments))
	}

	// We have to re-resolve here, since the change in children may require it (e.g. we have more type info than we did)
	nc := newCompiledFunctionInternal(ctx, c.Name, children, c.overloads, c.fnOverloads, c.IsOperator, c.runner)
	nc.qualified = c.qualified
	nc.distinctWindow = c.distinctWindow
	if nc.distinctWindow != nil {
		if err := nc.distinctWindowError(); err != nil {
			nc.stashedErr = err
		}
	}
	return nc, nil
}

// SetStatementRunner implements the interface analyzer.Interpreter.
func (c *CompiledFunction) SetStatementRunner(ctx *sql.Context, runner sql.StatementRunner) sql.Expression {
	nc := *c
	nc.runner = runner
	return &nc
}

// GetQuickFunction returns the QuickFunction form of this function, if it exists. If one does not exist, then this
// return nil.
func (c *CompiledFunction) GetQuickFunction(ctx *sql.Context) QuickFunction {
	if c.stashedErr != nil || !c.Resolved() || !c.overload.Valid() || c.overload.params.variadic != -1 ||
		len(c.overload.casts) > 0 {
		return nil
	}
	// QuickFunctions do not implement sql.ExtendedTableFunction, so a function with a multi-column result would lose
	// its result columns in a FROM clause, and its rows would not be collapsed into records in a SELECT list.
	if len(c.OutParametersSchema()) > 0 {
		return nil
	}
	// QuickFunctions evaluate their argument expressions directly, without the GMS value conversion that
	// CompiledFunction.Eval performs, so any GMS-typed arguments (e.g. columns of the dolt_* system tables) must be
	// wrapped to convert their values.
	args := castGMSArguments(ctx, append([]sql.Expression{}, c.Arguments...))
	switch f := c.overload.Function().(type) {
	case Function1:
		return &QuickFunction1{
			Name:         c.Name,
			Argument:     args[0],
			IsStrict:     c.overload.Function().IsStrict(),
			IsSRF:        c.IsSRF(),
			callResolved: ([2]*pgtypes.DoltgresType)(c.callResolved),
			function:     f,
		}
	case Function2:
		return &QuickFunction2{
			Name:         c.Name,
			Arguments:    ([2]sql.Expression)(args),
			IsStrict:     c.overload.Function().IsStrict(),
			IsSRF:        c.IsSRF(),
			callResolved: ([3]*pgtypes.DoltgresType)(c.callResolved),
			function:     f,
		}
	case Function3:
		return &QuickFunction3{
			Name:         c.Name,
			Arguments:    ([3]sql.Expression)(args),
			IsStrict:     c.overload.Function().IsStrict(),
			IsSRF:        c.IsSRF(),
			callResolved: ([4]*pgtypes.DoltgresType)(c.callResolved),
			function:     f,
		}
	default:
		return nil
	}
}

// ResolvedExtensionRoutine returns the extension name and symbol of the resolved overload. Returns
// false when the function is unresolved or the resolved overload is not an extension routine.
func (c *CompiledFunction) ResolvedExtensionRoutine() (extensionName string, symbol string, ok bool) {
	if c.stashedErr != nil || !c.overload.Valid() {
		return "", "", false
	}
	extFunc, isExtFunc := c.overload.Function().(ExtensionFunction)
	if !isExtFunc {
		return "", "", false
	}
	return extFunc.ExtensionName, extFunc.ExtensionSymbol, true
}

// resolve returns an overloadMatch that either matches the given parameters exactly, or is a viable match after casting.
// Returns an invalid overloadMatch if a viable match is not found.
func (c *CompiledFunction) resolve(ctx *sql.Context, overloads *Overloads, fnOverloads []Overload, argTypes []*pgtypes.DoltgresType) (overloadMatch, error) {
	// First check for an exact match
	exactMatch, found := overloads.ExactMatchForTypes(argTypes...)
	if found {
		return overloadMatch{
			params: Overload{
				function:   exactMatch,
				paramTypes: argTypes,
				argTypes:   argTypes,
				variadic:   -1,
			},
		}, nil
	}
	// There are no exact matches, so now we'll look through all overloads to determine the best match. This is
	// much more work, but there's a performance penalty for runtime overload resolution in Postgres as well.
	if c.IsOperator {
		return c.resolveOperator(ctx, argTypes, overloads, fnOverloads)
	} else {
		return c.resolveFunction(ctx, argTypes, fnOverloads)
	}
}

// resolveOperator resolves an operator according to the rules defined by Postgres.
// https://www.postgresql.org/docs/15/typeconv-oper.html
func (c *CompiledFunction) resolveOperator(ctx *sql.Context, argTypes []*pgtypes.DoltgresType, overloads *Overloads, fnOverloads []Overload) (overloadMatch, error) {
	// Binary operators treat unknown literals as the other type, so we'll account for that here to see if we can find
	// an "exact" match.
	if len(argTypes) == 2 {
		leftUnknownType := argTypes[0].ID == pgtypes.Unknown.ID
		rightUnknownType := argTypes[1].ID == pgtypes.Unknown.ID
		if (leftUnknownType && !rightUnknownType) || (!leftUnknownType && rightUnknownType) {
			var typ *pgtypes.DoltgresType
			identity := casts.Cast{
				ID:       id.NewCast(argTypes[0].ID, argTypes[1].ID),
				CastType: casts.CastType_Explicit,
				Function: id.NullFunction,
				UseInOut: false,
			}
			opCasts := []casts.Cast{identity, identity}
			if leftUnknownType {
				opCasts[0].UseInOut = true
				typ = argTypes[1]
			} else {
				opCasts[1].UseInOut = true
				typ = argTypes[0]
			}
			if exactMatch, ok := overloads.ExactMatchForTypes(typ, typ); ok {
				return overloadMatch{
					params: Overload{
						function:   exactMatch,
						paramTypes: []*pgtypes.DoltgresType{typ, typ},
						argTypes:   []*pgtypes.DoltgresType{typ, typ},
						variadic:   -1,
					},
					casts: opCasts,
				}, nil
			}
		}
	}
	// From this point, the steps appear to be the same for functions and operators
	return c.resolveFunction(ctx, argTypes, fnOverloads)
}

// resolveFunction resolves a function according to the rules defined by Postgres.
// https://www.postgresql.org/docs/15/typeconv-func.html
func (c *CompiledFunction) resolveFunction(ctx *sql.Context, argTypes []*pgtypes.DoltgresType, overloads []Overload) (overloadMatch, error) {
	// First we'll discard all overloads that do not have implicitly-convertible param types
	compatibleOverloads, err := c.typeCompatibleOverloads(ctx, overloads, argTypes)
	if err != nil {
		return overloadMatch{}, err
	}

	// No compatible overloads available, return early
	if len(compatibleOverloads) == 0 {
		return overloadMatch{}, nil
	}

	// If we've found exactly one match then we'll return that one
	// TODO: we need to also prefer non-variadic functions here over variadic ones (no such conflict can exist for now)
	//  https://www.postgresql.org/docs/15/typeconv-func.html
	if len(compatibleOverloads) == 1 {
		return compatibleOverloads[0], nil
	}

	// Next rank the candidates by the number of params whose types match exactly
	closestMatches := c.closestTypeMatches(argTypes, compatibleOverloads)

	// Now check again for exactly one match
	if len(closestMatches) == 1 {
		return closestMatches[0], nil
	}

	// If there was more than a single match, try to find the one with the most preferred type conversions
	preferredOverloads := c.preferredTypeMatches(argTypes, closestMatches)

	// Check once more for exactly one match
	if len(preferredOverloads) == 1 {
		return preferredOverloads[0], nil
	}

	// Next we'll check the type categories for `unknown` types
	unknownOverloads, ok := c.unknownTypeCategoryMatches(argTypes, preferredOverloads)
	if !ok {
		return overloadMatch{}, nil
	}

	// Check again for exactly one match
	if len(unknownOverloads) == 1 {
		return unknownOverloads[0], nil
	}

	// No matching function overload found
	return overloadMatch{}, nil
}

// typeCompatibleOverloads returns all overloads that have a matching number of params whose types can be
// implicitly converted to the ones provided. This is the set of all possible overloads that could be used with the
// param types provided.
func (c *CompiledFunction) typeCompatibleOverloads(ctx *sql.Context, fnOverloads []Overload, argTypes []*pgtypes.DoltgresType) ([]overloadMatch, error) {
	castsColl, err := core.GetCastsCollectionFromContext(ctx, "")
	if err != nil {
		return nil, err
	}
	var compatible []overloadMatch
	for _, overload := range fnOverloads {
		isConvertible := true
		overloadCasts := make([]casts.Cast, len(argTypes))
		// Polymorphic parameters must be gathered so that we can later verify that they all have matching base types
		var polymorphicParameters []*pgtypes.DoltgresType
		var polymorphicTargets []*pgtypes.DoltgresType
		for i := range argTypes {
			paramType := overload.argTypes[i]
			if paramType.IsValidForPolymorphicType(argTypes[i]) {
				overloadCasts[i] = casts.Cast{
					ID:       id.NewCast(argTypes[i].ID, paramType.ID),
					CastType: casts.CastType_Explicit,
					Function: id.NullFunction,
					UseInOut: false,
				}
				polymorphicParameters = append(polymorphicParameters, paramType)
				polymorphicTargets = append(polymorphicTargets, argTypes[i])
			} else if paramType.IsRecordType() && argTypes[i].IsCompositeType() {
				// Composite types (e.g. table row types) are compatible with the generic Record parameter.
				overloadCasts[i] = casts.Cast{
					ID:       id.NewCast(argTypes[i].ID, paramType.ID),
					CastType: casts.CastType_Explicit,
					Function: id.NullFunction,
					UseInOut: false,
				}
			} else {
				var err error
				overloadCasts[i], err = castsColl.GetImplicitCast(ctx, argTypes[i], paramType)
				if err != nil {
					return nil, err
				}
				if !overloadCasts[i].ID.IsValid() {
					isConvertible = false
					break
				}
			}
		}

		if isConvertible && c.polymorphicTypesCompatible(polymorphicParameters, polymorphicTargets) {
			compatible = append(compatible, overloadMatch{params: overload, casts: overloadCasts})
		}
	}
	return compatible, nil
}

// closestTypeMatches returns the set of overload candidates that have the most exact type matches for the arg types
// provided.
func (*CompiledFunction) closestTypeMatches(argTypes []*pgtypes.DoltgresType, candidates []overloadMatch) []overloadMatch {
	matchCount := 0
	var matches []overloadMatch
	for _, cand := range candidates {
		currentMatchCount := 0
		for argIdx := range argTypes {
			argType := cand.params.argTypes[argIdx]
			if argTypes[argIdx].ID == argType.ID || (argTypes[argIdx].ID == pgtypes.Unknown.ID && argType.ID == pgtypes.Text.ID) {
				currentMatchCount++
			}
		}
		if currentMatchCount > matchCount {
			matchCount = currentMatchCount
			matches = append([]overloadMatch{}, cand)
		} else if currentMatchCount == matchCount {
			matches = append(matches, cand)
		}
	}
	return matches
}

// preferredTypeMatches returns the overload candidates that have the most preferred types for args that require casts.
func (*CompiledFunction) preferredTypeMatches(argTypes []*pgtypes.DoltgresType, candidates []overloadMatch) []overloadMatch {
	preferredCount := 0
	var preferredOverloads []overloadMatch
	for _, cand := range candidates {
		currentPreferredCount := 0
		for argIdx := range argTypes {
			argType := cand.params.argTypes[argIdx]
			if argTypes[argIdx].ID != pgtypes.Unknown.ID && argTypes[argIdx].ID != argType.ID && argType.IsPreferred {
				currentPreferredCount++
			}
		}

		if currentPreferredCount > preferredCount {
			preferredCount = currentPreferredCount
			preferredOverloads = append([]overloadMatch{}, cand)
		} else if currentPreferredCount == preferredCount {
			preferredOverloads = append(preferredOverloads, cand)
		}
	}
	return preferredOverloads
}

// unknownTypeCategoryMatches checks the type categories of `unknown` types. These types have an inherent bias toward
// the string category since an `unknown` literal resembles a string. Returns false if the resolution should fail.
func (c *CompiledFunction) unknownTypeCategoryMatches(argTypes []*pgtypes.DoltgresType, candidates []overloadMatch) ([]overloadMatch, bool) {
	matches := make([]overloadMatch, len(candidates))
	copy(matches, candidates)
	// Choose categories and preferred types from all candidates before filtering
	// so that argument order does not affect resolution.
	for argIdx, argType := range argTypes {
		if argType.ID != pgtypes.Unknown.ID {
			continue
		}
		var category pgtypes.TypeCategory
		conflict := false
		for _, match := range candidates {
			candidateCategory := match.params.argTypes[argIdx].TypCategory
			if candidateCategory == pgtypes.TypeCategory_StringTypes {
				category = candidateCategory
				conflict = false
				break
			}
			if category == "" {
				category = candidateCategory
			} else if category != candidateCategory {
				conflict = true
			}
		}
		if conflict {
			return nil, false
		}
		prefer := false
		for _, match := range candidates {
			param := match.params.argTypes[argIdx]
			if param.TypCategory == category && param.IsPreferred {
				prefer = true
				break
			}
		}
		var remaining []overloadMatch
		for _, match := range matches {
			param := match.params.argTypes[argIdx]
			if param.TypCategory == category && (!prefer || param.IsPreferred) {
				remaining = append(remaining, match)
			}
		}
		matches = remaining
	}
	if len(matches) == 0 {
		return candidates, true
	}
	return matches, true
}

// polymorphicTypesCompatible returns whether any polymorphic types given are compatible with the expression types given
func (*CompiledFunction) polymorphicTypesCompatible(paramTypes []*pgtypes.DoltgresType, exprTypes []*pgtypes.DoltgresType) bool {
	if len(paramTypes) != len(exprTypes) {
		return false
	}
	// If there are less than two parameters then we don't even need to check
	if len(paramTypes) < 2 {
		return true
	}

	// If one of the types is anyarray, then anyelement behaves as anynonarray, so we can convert them to anynonarray
	for _, paramType := range paramTypes {
		if paramType.ID == pgtypes.AnyArray.ID {
			// At least one parameter is anyarray, so copy all parameters to a new slice and replace anyelement with anynonarray
			newParamTypes := make([]*pgtypes.DoltgresType, len(paramTypes))
			copy(newParamTypes, paramTypes)
			for i := range newParamTypes {
				if paramTypes[i].ID == pgtypes.AnyElement.ID {
					newParamTypes[i] = pgtypes.AnyNonArray
				}
			}
			paramTypes = newParamTypes
			break
		}
	}

	// The base type is the type that must match between all polymorphic types.
	var baseType *pgtypes.DoltgresType
	for i, paramType := range paramTypes {
		if paramType.IsPolymorphicType() && exprTypes[i].ID != pgtypes.Unknown.ID {
			// Although we do this check before we ever reach this function, we do it again as we may convert anyelement
			// to anynonarray, which changes type validity
			if !paramType.IsValidForPolymorphicType(exprTypes[i]) {
				return false
			}
			// Get the base expression type that we'll compare against
			baseExprType := exprTypes[i]
			if baseExprType.IsArrayType() {
				baseExprType = baseExprType.ArrayBaseType()
			}
			// TODO: handle range types
			// Check that the base expression type matches the previously-found base type
			if baseType.IsEmptyType() {
				baseType = baseExprType
			} else if baseType.ID != baseExprType.ID {
				return false
			}
		}
	}
	return true
}

// resolvePolymorphicReturnType returns the type that should be used for the return type. If the return type is not a
// polymorphic type, then the return type is directly returned. However, if the return type is a polymorphic type, then
// the type is determined using the expression types and parameter types. This makes the assumption that everything has
// already been validated.
func (c *CompiledFunction) resolvePolymorphicReturnType(functionInterfaceTypes []*pgtypes.DoltgresType, originalTypes []*pgtypes.DoltgresType, returnType *pgtypes.DoltgresType) *pgtypes.DoltgresType {
	if !returnType.IsPolymorphicType() {
		return returnType
	}
	// We can use the first polymorphic non-unknown type that we find, since we can morph it into any type that we need.
	// We've verified that all polymorphic types are compatible in a previous step, so this is safe to do.
	var firstPolymorphicType *pgtypes.DoltgresType
	var firstPolymorphicParameter *pgtypes.DoltgresType
	for i, functionInterfaceType := range functionInterfaceTypes {
		if functionInterfaceType.IsPolymorphicType() && originalTypes[i].ID != pgtypes.Unknown.ID {
			firstPolymorphicType = originalTypes[i]
			firstPolymorphicParameter = functionInterfaceType
			break
		}
	}

	// if all types are `unknown`, use `text` type
	if firstPolymorphicType.IsEmptyType() {
		firstPolymorphicType = pgtypes.Text
	}

	switch returnType.ID {
	case pgtypes.AnyElement.ID, pgtypes.AnyNonArray.ID:
		// For return types, anyelement behaves the same as anynonarray.
		// This isn't explicitly in the documentation, however it does note that:
		// "...anynonarray and anyenum do not represent separate type variables; they are the same type as anyelement..."
		// The implication of this being that anyelement will always return the base type even for array types,
		// just like anynonarray would.
		if firstPolymorphicType.IsArrayType() || firstPolymorphicType.IsVectorType() && firstPolymorphicParameter == pgtypes.AnyArray {
			return firstPolymorphicType.ArrayBaseType()
		} else {
			return firstPolymorphicType
		}
	case pgtypes.AnyArray.ID:
		// Array types will return themselves, so this is safe
		if firstPolymorphicType.IsArrayType() {
			return firstPolymorphicType
		} else if firstPolymorphicType.ID == pgtypes.Internal.ID {
			return pgtypes.IDToBuiltInDoltgresType[firstPolymorphicType.BaseTypeForInternal]
		} else {
			return firstPolymorphicType.ToArrayType()
		}
	default:
		panic(cerrors.Errorf("`%s` is not yet handled during function compilation", returnType.String()))
	}
}

// analyzeParameters analyzes the parameters within an Eval call.
func (c *CompiledFunction) analyzeParameters(ctx *sql.Context) (originalTypes []*pgtypes.DoltgresType, err error) {
	originalTypes = make([]*pgtypes.DoltgresType, len(c.Arguments))
	for i, param := range c.Arguments {
		returnType := param.Type(ctx)
		if extendedType, ok := returnType.(*pgtypes.DoltgresType); ok && !extendedType.IsEmptyType() {
			if extendedType.TypType == pgtypes.TypeType_Domain {
				extendedType = extendedType.DomainUnderlyingBaseType()
			}
			originalTypes[i] = extendedType
		} else {
			// TODO: we need to remove GMS types from all of our expressions so that we can remove this
			dt, err := pgtypes.FromGmsTypeToDoltgresType(returnType)
			if err != nil {
				return nil, err
			}
			originalTypes[i] = dt
		}
	}
	return originalTypes, nil
}

// specificFuncImpl implements the interface sql.Expression.
func (*CompiledFunction) specificFuncImpl() {}

// getTypeIfRowType returns the underlying type if it's Row Type;
// otherwise, it returns the type that is passed.
func getTypeIfRowType(isSRF bool, t *pgtypes.DoltgresType) *pgtypes.DoltgresType {
	if isSRF && t.ID == pgtypes.Row.ID {
		return t.Elem
	}
	return t
}

// ResolveDefaultValues adds missing arguments if there is any using the default value set on the parameter.
// It checks if it's a valid SQL function that has fewer arguments than defined parameters.
func (c *CompiledFunction) ResolveDefaultValues(ctx *sql.Context, getDefExpr func(defExpr string) (sql.Expression, error)) error {
	if !c.overload.Valid() {
		return nil
	}
	sqlFunc, ok := c.overload.params.function.(SQLFunction)
	if !ok {
		return nil
	}

	argCount := len(c.Arguments)
	routineInputArgCount := sqlFunc.GetExpectedParameterCount()
	if argCount < routineInputArgCount {
		castsColl, err := core.GetCastsCollectionFromContext(ctx, "")
		if err != nil {
			return err
		}
		inParamIdx := 0
		for i, param := range sqlFunc.AllParams {
			if param.Mode == procedures2.ParameterMode_OUT {
				continue
			}
			if inParamIdx < argCount {
				if exprTypeId := c.Arguments[inParamIdx].Type(ctx).(*pgtypes.DoltgresType).ID; exprTypeId != pgtypes.Unknown.ID && sqlFunc.AllTypes[i].ID != exprTypeId {
					// if non-matching type, then skip appending defaults
					break
				}
			} else if param.Default != "" {
				// only if there is default, then append
				cdv, err := getDefExpr(param.Default)
				if err != nil {
					return err
				}
				c.Arguments = append(c.Arguments, cdv)
				argType := cdv.Type(ctx)
				var implicitCast casts.Cast
				dt, ok := argType.(*pgtypes.DoltgresType)
				if !ok {
					// null type
					dt = pgtypes.Unknown
				}
				implicitCast, err = castsColl.GetImplicitCast(ctx, dt, sqlFunc.AllTypes[i])
				if err != nil {
					return err
				}
				c.overload.casts = append(c.overload.casts, implicitCast)
			}
			inParamIdx += 1
		}
	}

	return nil
}
