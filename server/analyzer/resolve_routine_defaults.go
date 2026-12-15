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
		if n.ArgNames == nil {
			overloadTree := framework.NewOverloads()
			for _, overload := range overloads {
				fn, err := procedureOverloadFunction(ctx, typesCollection, overload)
				if err != nil {
					return nil, transform.SameTree, err
				}
				if err = overloadTree.Add(fn); err != nil {
					return nil, transform.SameTree, err
				}
			}
			compiledFunction = framework.NewCompiledFunction(ctx, n.ProcedureName, n.Exprs, overloadTree, false)
		} else {
			compiledFunction, err = compileNamedArgCall(ctx, a, typesCollection, n, overloads)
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
// called using a framework.CompiledFunction.
func procedureOverloadFunction(ctx *sql.Context, typesCollection *typecollection.TypeCollection, overload procedures.Procedure) (framework.FunctionInterface, error) {
	paramTypes := make([]*pgtypes.DoltgresType, len(overload.AllParams))
	for i, param := range overload.AllParams {
		var err error
		paramTypes[i], err = typesCollection.GetType(ctx, param.Type)
		if err != nil {
			return nil, err
		}
		if paramTypes[i] == nil {
			return nil, pgtypes.ErrTypeDoesNotExist.New(param.Type.TypeName())
		}
	}
	// TODO: we should probably have procedure equivalents instead of converting these to functions
	//  probably fine for now since we don't implement/support the differing functionality between the two just yet
	if len(overload.ExtensionName) > 0 {
		return framework.ExtensionFunction{
			ID:                 id.Function(overload.ID),
			ReturnType:         pgtypes.Void,
			ParameterTypes:     paramTypes,
			Variadic:           false,
			IsNonDeterministic: true,
			Strict:             false,
			ExtensionName:      overload.ExtensionName,
			ExtensionSymbol:    overload.ExtensionSymbol,
		}, nil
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
		}, nil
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
	}, nil
}

// compileNamedArgCall resolves a CALL that uses named arguments. Overloads may receive the arguments in different
// orders, so they're all compared using the order that the arguments were given in, and only the chosen overload has its
// arguments rearranged into a positional call.
func compileNamedArgCall(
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
	var candidateParamIdxs [][]int
	for _, overload := range overloads {
		params, argIdxs, ok := namedArgsToPositional(overload, n.ArgNames)
		if !ok {
			continue
		}
		fn, err := procedureOverloadFunction(ctx, typesCollection, overload)
		if err != nil {
			return nil, err
		}
		paramIdxs := make([]int, len(n.Exprs))
		for paramIdx, argIdx := range argIdxs {
			if argIdx >= 0 {
				paramIdxs[argIdx] = paramIdx
			}
		}
		candidates = append(candidates, candidate{params: params, argIdxs: argIdxs})
		candidateFuncs = append(candidateFuncs, fn)
		candidateParamIdxs = append(candidateParamIdxs, paramIdxs)
	}

	chosenIdx := 0
	// A lone candidate does not need to be ranked, and compiling it gives a more descriptive error if it doesn't match
	if len(candidates) != 1 {
		matches, err := framework.BestMatchesForCallOrder(ctx, n.ProcedureName, n.Exprs, candidateFuncs, candidateParamIdxs)
		if err != nil {
			return nil, err
		}
		switch len(matches) {
		case 0:
			return nil, pgerror.Newf(pgcode.UndefinedFunction, "procedure %s does not exist", namedArgCallString(ctx, n))
		case 1:
			chosenIdx = matches[0]
		default:
			return nil, pgerror.Newf(pgcode.AmbiguousFunction, "procedure %s is not unique", namedArgCallString(ctx, n))
		}
	}

	chosen := candidates[chosenIdx]
	args := make([]sql.Expression, len(chosen.argIdxs))
	for i, argIdx := range chosen.argIdxs {
		if argIdx >= 0 {
			args[i] = n.Exprs[argIdx]
			continue
		}
		defExpr, err := getDefaultExpr(ctx, a.Catalog, chosen.params[i].Default)
		if err != nil {
			return nil, err
		}
		args[i] = defExpr
	}
	overloadTree := framework.NewOverloads()
	if err := overloadTree.Add(candidateFuncs[chosenIdx]); err != nil {
		return nil, err
	}
	return framework.NewCompiledFunction(ctx, n.ProcedureName, args, overloadTree, false), nil
}

// namedArgsToPositional maps the call's arguments onto the overload's input parameters. It returns the input
// parameters, along with the index of the argument given for each one, or -1 when the parameter's default is used.
// Returns false if the arguments do not fit the overload's parameters.
func namedArgsToPositional(overload procedures.Procedure, argNames []string) ([]procedures.Parameter, []int, bool) {
	var params []procedures.Parameter
	for _, param := range overload.AllParams {
		switch param.Mode {
		case procedures.ParameterMode_IN, procedures.ParameterMode_INOUT, procedures.ParameterMode_VARIADIC:
			params = append(params, param)
		}
	}
	if len(argNames) > len(params) {
		return nil, nil, false
	}
	argIdxs := make([]int, len(params))
	for i := range argIdxs {
		argIdxs[i] = -1
	}
	for argIdx, argName := range argNames {
		paramIdx := argIdx
		if len(argName) > 0 {
			paramIdx = slices.IndexFunc(params, func(param procedures.Parameter) bool {
				return param.Name == argName
			})
			if paramIdx == -1 || argIdxs[paramIdx] != -1 {
				return nil, nil, false
			}
		}
		argIdxs[paramIdx] = argIdx
	}
	for i, argIdx := range argIdxs {
		if argIdx == -1 && len(params[i].Default) == 0 {
			return nil, nil, false
		}
	}
	return params, argIdxs, true
}

// namedArgCallString returns the procedure call as a string, using the argument names and types, for error messages.
func namedArgCallString(ctx *sql.Context, n *pgnodes.Call) string {
	sb := strings.Builder{}
	sb.WriteString(n.ProcedureName)
	sb.WriteString("(")
	for i, expr := range n.Exprs {
		if i > 0 {
			sb.WriteString(", ")
		}
		if len(n.ArgNames[i]) > 0 {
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
