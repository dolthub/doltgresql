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

package expression

import (
	"context"
	"strings"

	"github.com/cockroachdb/errors"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/types"
	vitess "github.com/dolthub/vitess/go/vt/sqlparser"

	"github.com/dolthub/doltgresql/core"
	"github.com/dolthub/doltgresql/core/id"
	"github.com/dolthub/doltgresql/postgres/parser/pgcode"
	"github.com/dolthub/doltgresql/postgres/parser/pgerror"
	"github.com/dolthub/doltgresql/server/functions/framework"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// Array represents an ARRAY[...] expression.
type Array struct {
	children    []sql.Expression
	coercedType *pgtypes.DoltgresType
	// explicitType retains the cast context while unresolved children change the inferred type.
	explicitType *pgtypes.DoltgresType
}

var _ vitess.Injectable = (*Array)(nil)
var _ sql.Expression = (*Array)(nil)

// NewArray returns a new *Array.
func NewArray(coercedType sql.Type) (*Array, error) {
	var arrayCoercedType *pgtypes.DoltgresType
	if dt, ok := coercedType.(*pgtypes.DoltgresType); ok {
		if dt.IsEmptyType() {
			// DoltgresType pointer can be nil
		} else if dt.IsArrayType() {
			arrayCoercedType = dt
		} else if !dt.IsEmptyType() {
			return nil, errors.Errorf("cannot cast array to %s", coercedType.String())
		}
	} else if coercedType != nil {
		return nil, errors.Errorf("cannot cast array to %s", coercedType.String())
	}

	return &Array{
		coercedType:  arrayCoercedType,
		explicitType: arrayCoercedType,
	}, nil
}

// Children implements sql.Expression.
func (array *Array) Children() []sql.Expression {
	return array.children
}

// Eval implements sql.Expression.
func (array *Array) Eval(ctx *sql.Context, row sql.Row) (any, error) {
	resultTyp := array.coercedType.ArrayBaseType()
	values := make([]any, len(array.children))
	castsColl, err := core.GetCastsCollectionFromContext(ctx, "")
	if err != nil {
		return nil, err
	}
	nested := false
	for i, expr := range array.children {
		val, err := expr.Eval(ctx, row)
		if err != nil {
			return nil, err
		}
		// Large adaptive values, such as arrays stored out-of-band, are returned from storage wrapped in a sql.AnyWrapper.
		// Unwrap the value so nested arrays can be detected and cast below.
		if val, err = sql.UnwrapAny(ctx, val); err != nil {
			return nil, err
		}

		if val == nil {
			values[i] = val
			continue
		}

		doltgresType, ok := expr.Type(ctx).(*pgtypes.DoltgresType)
		if !ok {
			return nil, errors.Errorf("expected DoltgresType, but got %s", expr.Type(ctx).String())
		}

		targetTyp := resultTyp
		if doltgresType.IsArrayType() && !resultTyp.IsVectorType() {
			targetTyp = array.coercedType
			nested = true
		}

		// We always cast the element, as there may be parameter restrictions in place
		cast, err := castsColl.GetImplicitCast(ctx, doltgresType, targetTyp)
		if err != nil {
			return nil, err
		}
		if !cast.ID.IsValid() {
			return nil, errors.Errorf("cannot find cast function from %s to %s", doltgresType.String(), targetTyp.String())
		}

		values[i], err = cast.Eval(ctx, val, doltgresType, targetTyp)
		if err != nil && (array.explicitType == nil || !ignoresExplicitCastError(targetTyp, values[i])) {
			return nil, err
		}
	}
	if nested {
		if !pgtypes.SameArrayDims(values) {
			return nil, pgerror.WithCandidateCode(errors.New("multidimensional arrays must have array expressions with matching dimensions"), pgcode.ArraySubscript)
		}
		for subArray, ok := values[0].([]any); ok; subArray, ok = subArray[0].([]any) {
			if len(subArray) == 0 {
				return []any{}, nil
			}
		}
	}
	if dims := pgtypes.ArrayDims(values, resultTyp); len(dims) > 6 {
		return nil, pgerror.Newf(pgcode.ProgramLimitExceeded, "number of array dimensions (%d) exceeds the maximum allowed (6)", len(dims))
	}
	return values, nil
}

// evalVectorCast evaluates a direct ARRAY[...] constructor as a PostgreSQL vector type. PostgreSQL coerces the
// constructor's elements to the vector's element type, but does not expose a general array-to-vector cast.
func (array *Array) evalVectorCast(ctx *sql.Context, row sql.Row, targetType *pgtypes.DoltgresType) (any, error) {
	if len(array.children) == 0 {
		return nil, errors.Errorf("array is not a valid %s", targetType.Name())
	}

	castsColl, err := core.GetCastsCollectionFromContext(ctx, "")
	if err != nil {
		return nil, err
	}

	result := make([]any, len(array.children))
	elementType := targetType.ArrayBaseType()
	for i, child := range array.children {
		value, err := child.Eval(ctx, row)
		if err != nil {
			return nil, err
		}
		if value == nil {
			return nil, errors.Errorf("array is not a valid %s", targetType.Name())
		}
		if _, nested := value.([]any); nested {
			return nil, errors.Errorf("array is not a valid %s", targetType.Name())
		}
		sourceType, ok := child.Type(ctx).(*pgtypes.DoltgresType)
		if !ok {
			return nil, errors.Errorf("array is not a valid %s", targetType.Name())
		}
		cast, err := castsColl.GetExplicitCast(ctx, sourceType, elementType)
		if err != nil {
			return nil, err
		}
		if !cast.ID.IsValid() {
			return nil, errors.Errorf("cannot cast type %s to %s", sourceType.Name(), elementType.Name())
		}
		result[i], err = cast.Eval(ctx, value, sourceType, elementType)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

// IsNullable implements sql.Expression.
func (array *Array) IsNullable(ctx *sql.Context) bool {
	// TODO: verify if this is actually nullable
	return false
}

// Resolved implements sql.Expression.
func (array *Array) Resolved() bool {
	for _, child := range array.children {
		if child == nil || !child.Resolved() {
			return false
		}
	}
	return true
}

// String implements sql.Expression.
func (array *Array) String() string {
	sb := strings.Builder{}
	sb.WriteString("ARRAY[")
	for i, child := range array.children {
		if i > 0 {
			sb.WriteString(", ")
		}
		if child == nil {
			sb.WriteString("...")
		} else {
			sb.WriteString(child.String())
		}
	}
	sb.WriteRune(']')
	return sb.String()
}

// Type implements sql.Expression.
func (array *Array) Type(ctx *sql.Context) sql.Type {
	return array.coercedType
}

// WithChildren implements sql.Expression.
func (array *Array) WithChildren(ctx *sql.Context, children ...sql.Expression) (sql.Expression, error) {
	resultType, err := array.getTargetType(ctx, children...)
	if err != nil {
		return nil, err
	}

	return &Array{
		children:     children,
		coercedType:  resultType,
		explicitType: array.explicitType,
	}, nil
}

// WithResolvedChildren implements vitess.Injectable.
func (array *Array) WithResolvedChildren(ctx context.Context, children []any) (any, error) {
	newExpressions := make([]sql.Expression, len(children))
	for i, resolvedChild := range children {
		resolvedExpression, ok := resolvedChild.(sql.Expression)
		if !ok {
			return nil, errors.Errorf("expected vitess child to be an expression but has type `%T`", resolvedChild)
		}
		newExpressions[i] = resolvedExpression
	}
	return array.WithChildren(ctx.(*sql.Context), newExpressions...)
}

// getTargetType returns the array type inferred from its children and explicit cast context, or an error for incompatible types.
func (array *Array) getTargetType(ctx *sql.Context, children ...sql.Expression) (*pgtypes.DoltgresType, error) {
	// An explicit cast supplies the type for empty and all-NULL constructors before
	// a nested constructor can prematurely resolve them to text[].
	useExplicitType := array.explicitType != nil
	for _, child := range children {
		if child == nil {
			useExplicitType = false
			break
		}

		typ, ok := child.Type(ctx).(*pgtypes.DoltgresType)
		if !ok || typ.ID != pgtypes.Unknown.ID {
			useExplicitType = false
			break
		}
	}

	if useExplicitType {
		if array.explicitType.IsResolvedType() {
			return array.explicitType, nil
		}

		typeColl, err := core.GetTypesCollectionFromContext(ctx, "")
		if err != nil {
			return nil, err
		}

		return typeColl.ResolveTypeWithTypmod(ctx, array.explicitType.ID, array.explicitType.UnresolvedTypmods)
	}

	var childrenTypes []*pgtypes.DoltgresType
	hasNull := false
	for _, child := range children {
		if child != nil {
			childType, ok := child.Type(ctx).(*pgtypes.DoltgresType)
			if !ok {
				if child.Type(ctx) == types.Null {
					hasNull = true
					continue
				}
				// We use "anyarray" as the indeterminate/invalid type
				return pgtypes.AnyArray, nil
			}
			if childType.ID == pgtypes.AnyArray.ID {
				continue
			}
			childrenTypes = append(childrenTypes, childType)
		}
	}
	if hasNull && len(childrenTypes) == 0 {
		return pgtypes.AnyArray, nil
	}
	targetType, _, err := framework.FindCommonType(ctx, childrenTypes)
	if err != nil {
		return nil, errors.Errorf("ARRAY %s", err.Error())
	}
	// If the common type is unresolved (e.g. a user-defined composite type seen before the analyzer runs),
	// look it up from the type collection so that ToArrayType can find the array type ID.
	if !targetType.IsResolvedType() {
		schemaName := targetType.ID.SchemaName()
		if schemaName == "" {
			schemaName, _ = core.GetCurrentSchema(ctx)
		}
		if typeColl, tcErr := core.GetTypesCollectionFromContext(ctx, ""); tcErr == nil && typeColl != nil {
			if resolved, rErr := typeColl.GetType(ctx, id.NewType(schemaName, targetType.ID.TypeName())); rErr == nil && resolved != nil {
				targetType = resolved
			}
		}
	}
	return targetType.ToArrayType(), nil
}
