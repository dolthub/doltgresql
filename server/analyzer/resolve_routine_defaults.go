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

package analyzer

import (
	"slices"
	"strings"

	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/analyzer"
	"github.com/dolthub/go-mysql-server/sql/plan"
	"github.com/dolthub/go-mysql-server/sql/transform"

	"github.com/dolthub/doltgresql/core"
	"github.com/dolthub/doltgresql/core/id"
	"github.com/dolthub/doltgresql/core/procedures"
	"github.com/dolthub/doltgresql/core/typecollection"
	"github.com/dolthub/doltgresql/postgres/parser/pgcode"
	"github.com/dolthub/doltgresql/postgres/parser/pgerror"
	"github.com/dolthub/doltgresql/server/functions"
	"github.com/dolthub/doltgresql/server/functions/framework"
	pgnodes "github.com/dolthub/doltgresql/server/node"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// ResolveProcedureDefaults resolves default expressions of routines that are in string format by parsing it into sql.Expression.
// This function retrieves the procedure overloads and sets CompiledFunction in the Call node.
func ResolveProcedureDefaults(ctx *sql.Context, a *analyzer.Analyzer, node sql.Node, scope *plan.Scope, selector analyzer.RuleSelector, qFlags *sql.QueryFlags) (sql.Node, transform.TreeIdentity, error) {
	switch n := node.(type) {
	case *pgnodes.Call:
		procCollection, err := core.GetProceduresCollectionFromContext(ctx, "")
		if err != nil {
			return nil, transform.SameTree, err
		}
		typesCollection, err := core.GetTypesCollectionFromContext(ctx, "")
		if err != nil {
			return nil, transform.SameTree, err
		}
		schemaName, err := core.GetSchemaName(ctx, nil, n.SchemaName)
		if err != nil {
			return nil, transform.SameTree, err
		}
		procName := id.NewProcedure(schemaName, n.ProcedureName)
		overloads, err := procCollection.GetProcedureOverloads(ctx, procName)
		if err != nil {
			return nil, transform.SameTree, err
		}
		if len(overloads) == 0 {
			if strings.HasPrefix(n.ProcedureName, "dolt_") {
				return nil, transform.SameTree, functions.ErrDoltProcedureSelectOnly
			}
			return nil, transform.SameTree, sql.ErrStoredProcedureDoesNotExist.New(n.ProcedureName)
		}

		var compiledFunction *framework.CompiledFunction
		matchDeclaredParams := n.ArgNames != nil || slices.ContainsFunc(overloads, hasOutOnlyParam) ||
			(n.Outputs != nil && slices.ContainsFunc(overloads, hasOutputParam))
		if !matchDeclaredParams {
			overloadTree := framework.NewOverloads()
			for _, overload := range overloads {
				fn, _, err := procedureOverloadFunction(ctx, typesCollection, overload)
				if err != nil {
					return nil, transform.SameTree, err
				}
				if err = overloadTree.Add(fn); err != nil {
					return nil, transform.SameTree, err
				}
			}
			compiledFunction = framework.NewCompiledFunction(ctx, n.ProcedureName, n.Exprs, overloadTree, false)
		} else {
			compiledFunction, err = compileDeclaredParamCall(ctx, a, typesCollection, n, overloads)
			if err != nil {
				return nil, transform.SameTree, err
			}
		}
		// fill in default exprs if applicable
		if err := compiledFunction.ResolveDefaultValues(ctx, func(defExpr string) (sql.Expression, error) {
			return getDefaultExpr(ctx, a.Catalog, defExpr)
		}); err != nil {
			return nil, transform.SameTree, err
		}
		n.CompiledFunc = compiledFunction
		n.CachedSchema = compiledFunction.OutParametersSchema()
		return node, transform.NewTree, nil
	default:
		return node, transform.SameTree, nil
	}
}

// procedureOverloadFunction converts the given procedure overload into a function, so that it may be resolved and
// called using a framework.CompiledFunction. Also returns the types of all declared parameters, including OUT parameters.
func procedureOverloadFunction(ctx *sql.Context, typesCollection *typecollection.TypeCollection, overload procedures.Procedure) (framework.FunctionInterface, []*pgtypes.DoltgresType, error) {
	paramTypes := make([]*pgtypes.DoltgresType, len(overload.AllParams))
	for i, param := range overload.AllParams {
		var err error
		paramTypes[i], err = typesCollection.GetType(ctx, param.Type)
		if err != nil {
			return nil, nil, err
		}
		if paramTypes[i] == nil {
			return nil, nil, pgtypes.ErrTypeDoesNotExist.New(param.Type.TypeName())
		}
	}
	// TODO: we should probably have procedure equivalents instead of converting these to functions
	//  probably fine for now since we don't implement/support the differing functionality between the two just yet
	if len(overload.ExtensionName) > 0 {
		var inputTypes []*pgtypes.DoltgresType
		for i, param := range overload.AllParams {
			if param.Mode != procedures.ParameterMode_OUT {
				inputTypes = append(inputTypes, paramTypes[i])
			}
		}
		return framework.ExtensionFunction{
			ID:                 id.Function(overload.ID),
			ReturnType:         pgtypes.Void,
			ParameterTypes:     inputTypes,
			Variadic:           false,
			IsNonDeterministic: true,
			Strict:             false,
			ExtensionName:      overload.ExtensionName,
			ExtensionSymbol:    overload.ExtensionSymbol,
		}, paramTypes, nil
	} else if len(overload.SQLDefinition) > 0 {
		return framework.SQLFunction{
			ID:                 id.Function(overload.ID),
			ReturnType:         pgtypes.Void,
			AllParams:          overload.AllParams,
			AllTypes:           paramTypes,
			Variadic:           false,
			IsNonDeterministic: true,
			Strict:             false,
			SqlStatement:       overload.SQLDefinition,
			SetOf:              false,
		}, paramTypes, nil
	}
	return framework.InterpretedFunction{
		ID:                 id.Function(overload.ID),
		ReturnType:         pgtypes.Void,
		AllParams:          overload.AllParams,
		AllTypes:           paramTypes,
		Variadic:           false,
		IsNonDeterministic: true,
		Strict:             false,
		SRF:                false,
		Statements:         overload.Operations,
	}, paramTypes, nil
}

// hasOutOnlyParam returns whether the procedure has a parameter that is only used for output.
func hasOutOnlyParam(overload procedures.Procedure) bool {
	return slices.ContainsFunc(overload.AllParams, func(param procedures.Parameter) bool {
		return param.Mode == procedures.ParameterMode_OUT
	})
}

// hasOutputParam returns whether the procedure has any parameter that returns a value to the caller.
func hasOutputParam(overload procedures.Procedure) bool {
	return slices.ContainsFunc(overload.AllParams, isOutputParam)
}

// isOutputParam returns whether the parameter returns a value to the caller.
func isOutputParam(param procedures.Parameter) bool {
	return param.Mode == procedures.ParameterMode_OUT || param.Mode == procedures.ParameterMode_INOUT
}

// compileDeclaredParamCall resolves a CALL by matching its arguments against every declared parameter, including OUT
// parameters, which must be given a placeholder argument. Overloads may receive the arguments in different orders, so
// they're all compared using the order that the arguments were given in. Only the chosen overload has its arguments
// rearranged into a positional call, which contains just the input parameters as placeholders are never evaluated.
func compileDeclaredParamCall(
	ctx *sql.Context,
	a *analyzer.Analyzer,
	typesCollection *typecollection.TypeCollection,
	n *pgnodes.Call,
	overloads []procedures.Procedure,
) (*framework.CompiledFunction, error) {
	type candidate struct {
		params  []procedures.Parameter
		argIdxs []int
	}
	var candidates []candidate
	var candidateFuncs []framework.FunctionInterface
	var candidateTypes [][]*pgtypes.DoltgresType
	for _, overload := range overloads {
		argIdxs, ok := mapArgsToParams(overload.AllParams, n.ArgNames, len(n.Exprs))
		if !ok {
			continue
		}
		fn, paramTypes, err := procedureOverloadFunction(ctx, typesCollection, overload)
		if err != nil {
			return nil, err
		}
		callOrderTypes := make([]*pgtypes.DoltgresType, len(n.Exprs))
		for paramIdx, argIdx := range argIdxs {
			if argIdx >= 0 {
				callOrderTypes[argIdx] = paramTypes[paramIdx]
			}
		}
		candidates = append(candidates, candidate{params: overload.AllParams, argIdxs: argIdxs})
		candidateFuncs = append(candidateFuncs, fn)
		candidateTypes = append(candidateTypes, callOrderTypes)
	}

	matches, err := framework.BestMatchesForCallOrder(ctx, n.ProcedureName, n.Exprs, candidateFuncs, candidateTypes)
	if err != nil {
		return nil, err
	}
	switch len(matches) {
	case 0:
		return nil, pgerror.Newf(pgcode.UndefinedFunction, "procedure %s does not exist", callString(ctx, n))
	case 1:
	default:
		return nil, pgerror.Newf(pgcode.AmbiguousFunction, "procedure %s is not unique", callString(ctx, n))
	}

	chosen := candidates[matches[0]]
	if n.Outputs != nil {
		if err = assignCallOutputs(ctx, n, chosen.params, chosen.argIdxs, candidateTypes[matches[0]]); err != nil {
			return nil, err
		}
	}
	var args []sql.Expression
	for i, argIdx := range chosen.argIdxs {
		if chosen.params[i].Mode == procedures.ParameterMode_OUT {
			continue
		}
		if argIdx >= 0 {
			args = append(args, n.Exprs[argIdx])
			continue
		}
		defExpr, err := getDefaultExpr(ctx, a.Catalog, chosen.params[i].Default)
		if err != nil {
			return nil, err
		}
		args = append(args, defExpr)
	}
	overloadTree := framework.NewOverloads()
	if err := overloadTree.Add(candidateFuncs[matches[0]]); err != nil {
		return nil, err
	}
	return framework.NewCompiledFunction(ctx, n.ProcedureName, args, overloadTree, false), nil
}

// assignCallOutputs records which argument receives each output parameter. Returns an error if an output parameter does
// not have a variable to assign to. Postgres requires the variable to have the same type as the parameter, as assigning
// to it would otherwise need to reverse the argument's implicit cast.
func assignCallOutputs(ctx *sql.Context, n *pgnodes.Call, params []procedures.Parameter, argIdxs []int, callOrderTypes []*pgtypes.DoltgresType) error {
	var outputArgIdxs []int
	for i, param := range params {
		if !isOutputParam(param) {
			continue
		}
		argIdx := argIdxs[i]
		writable := argIdx >= 0 && n.Outputs.Writable[argIdx]
		if writable {
			argType, ok := n.Exprs[argIdx].Type(ctx).(*pgtypes.DoltgresType)
			writable = ok && argType.ID == callOrderTypes[argIdx].ID
		}
		if !writable {
			return pgerror.Newf(pgcode.Syntax,
				`procedure parameter "%s" is an output parameter but corresponding argument is not writable`, param.Name)
		}
		outputArgIdxs = append(outputArgIdxs, argIdx)
	}
	n.Outputs.ArgIdxs = outputArgIdxs
	return nil
}

// mapArgsToParams returns the index of the argument given for each declared parameter, or -1 when the parameter's
// default is used. The names are nil if all arguments are positional. Returns false if the arguments do not fit the
// parameters.
func mapArgsToParams(params []procedures.Parameter, argNames []string, argCount int) ([]int, bool) {
	if argCount > len(params) {
		return nil, false
	}
	argIdxs := make([]int, len(params))
	for i := range argIdxs {
		argIdxs[i] = -1
	}
	for argIdx := 0; argIdx < argCount; argIdx++ {
		paramIdx := argIdx
		if argNames != nil && len(argNames[argIdx]) > 0 {
			paramIdx = slices.IndexFunc(params, func(param procedures.Parameter) bool {
				return param.Name == argNames[argIdx]
			})
			if paramIdx == -1 || argIdxs[paramIdx] != -1 {
				return nil, false
			}
		}
		argIdxs[paramIdx] = argIdx
	}
	for i, argIdx := range argIdxs {
		// OUT parameters cannot have defaults, so they must always be given
		if argIdx == -1 && (params[i].Mode == procedures.ParameterMode_OUT || len(params[i].Default) == 0) {
			return nil, false
		}
	}
	return argIdxs, true
}

// callString returns the procedure call as a string, using any argument names and the argument types, for error messages.
func callString(ctx *sql.Context, n *pgnodes.Call) string {
	sb := strings.Builder{}
	sb.WriteString(n.ProcedureName)
	sb.WriteString("(")
	for i, expr := range n.Exprs {
		if i > 0 {
			sb.WriteString(", ")
		}
		if n.ArgNames != nil && len(n.ArgNames[i]) > 0 {
			sb.WriteString(n.ArgNames[i])
			sb.WriteString(" => ")
		}
		if dt, ok := expr.Type(ctx).(*pgtypes.DoltgresType); ok {
			sb.WriteString(dt.String())
		} else {
			sb.WriteString(pgtypes.Unknown.String())
		}
	}
	sb.WriteString(")")
	return sb.String()
}
