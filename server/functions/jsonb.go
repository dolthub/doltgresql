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

package functions

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/cockroachdb/apd/v3"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/types"

	"github.com/dolthub/doltgresql/postgres/parser/pgcode"
	"github.com/dolthub/doltgresql/postgres/parser/pgerror"
	"github.com/dolthub/doltgresql/server/functions/framework"
	pgtypes "github.com/dolthub/doltgresql/server/types"
	"github.com/dolthub/doltgresql/utils"
)

// initJsonB registers the functions to the catalog.
func initJsonB() {
	framework.RegisterFunction(jsonb_in)
	framework.RegisterFunction(jsonb_out)
	framework.RegisterFunction(jsonb_recv)
	framework.RegisterFunction(jsonb_send)
	framework.RegisterFunction(jsonb_cmp)
	framework.RegisterFunction(jsonb_build_array)
	framework.RegisterFunction(jsonb_build_array_noargs)
	framework.RegisterFunction(jsonb_build_object)
	framework.RegisterFunction(jsonb_build_object_noargs)
}

// jsonb_in represents the PostgreSQL function of jsonb type IO input.
var jsonb_in = framework.Function1{
	Name:       "jsonb_in",
	Return:     pgtypes.JsonB,
	Parameters: [1]*pgtypes.DoltgresType{pgtypes.Cstring},
	Strict:     true,
	Callable:   json_in_callable,
}

// jsonb_out represents the PostgreSQL function of jsonb type IO output.
var jsonb_out = framework.Function1{
	Name:       "jsonb_out",
	Return:     pgtypes.Cstring,
	Parameters: [1]*pgtypes.DoltgresType{pgtypes.JsonB},
	Strict:     true,
	Callable:   jsonb_out_callable,
}

// jsonb_recv represents the PostgreSQL function of jsonb type IO receive.
var jsonb_recv = framework.Function1{
	Name:       "jsonb_recv",
	Return:     pgtypes.JsonB,
	Parameters: [1]*pgtypes.DoltgresType{pgtypes.Internal},
	Strict:     true,
	Callable: func(ctx *sql.Context, t [2]*pgtypes.DoltgresType, val any) (any, error) {
		data, err := framework.UnwrapBytes(ctx, val)
		if err != nil {
			return nil, err
		}
		if data == nil {
			return nil, nil
		}
		if len(data) <= 1 {
			return "", nil
		}
		return t[1].IoInput(ctx, string(data[1:]))
	},
}

// jsonb_send represents the PostgreSQL function of jsonb type IO send.
var jsonb_send = framework.Function1{
	Name:       "jsonb_send",
	Return:     pgtypes.Bytea,
	Parameters: [1]*pgtypes.DoltgresType{pgtypes.JsonB},
	Strict:     true,
	Callable: func(ctx *sql.Context, t [2]*pgtypes.DoltgresType, val any) (any, error) {
		if wrapper, ok := val.(sql.AnyWrapper); ok {
			var err error
			val, err = wrapper.UnwrapAny(ctx)
			if err != nil {
				return nil, err
			}
			if val == nil {
				return nil, nil
			}
		}
		textVal, err := t[0].SQL(ctx, nil, val)
		if err != nil {
			return nil, err
		}
		writer := utils.NewWireWriter()
		writer.WriteUint8(1)
		writer.WriteBytes(textVal.ToBytes())
		return writer.BufferData(), nil
	},
}

// jsonb_cmp represents the PostgreSQL function of jsonb type compare.
var jsonb_cmp = framework.Function2{
	Name:       "jsonb_cmp",
	Return:     pgtypes.Int32,
	Parameters: [2]*pgtypes.DoltgresType{pgtypes.JsonB, pgtypes.JsonB},
	Strict:     true,
	Callable: func(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, val1, val2 any) (any, error) {
		w1, ok1 := val1.(sql.JSONWrapper)
		w2, ok2 := val2.(sql.JSONWrapper)
		if !ok1 || !ok2 {
			return nil, fmt.Errorf("jsonb_cmp: unexpected types %T, %T", val1, val2)
		}
		res, err := types.CompareJSON(ctx, w1, w2)
		return int32(res), err
	},
}

// jsonb_build_array represents the PostgreSQL function jsonb_build_array.
var jsonb_build_array = framework.Function1N{
	Name:               "jsonb_build_array",
	Return:             pgtypes.JsonB,
	Parameters:         [1]*pgtypes.DoltgresType{pgtypes.Any},
	IsNonDeterministic: true,
	Callable: func(ctx *sql.Context, paramsAndReturn []*pgtypes.DoltgresType, val1 any, vals []any) (any, error) {
		array, err := buildJsonArray(ctx, paramsAndReturn, append([]any{val1}, vals...))
		if err != nil {
			return nil, err
		}
		return parseJsonbPreservingNumerics(array)
	},
}

// jsonb_build_array_noargs represents the PostgreSQL function jsonb_build_array, taking no arguments.
var jsonb_build_array_noargs = framework.Function0{
	Name:   "jsonb_build_array",
	Return: pgtypes.JsonB,
	Callable: func(ctx *sql.Context) (any, error) {
		return types.JSONDocument{Val: []any{}}, nil
	},
}

// jsonb_build_object represents the PostgreSQL function jsonb_build_object.
var jsonb_build_object = framework.Function1N{
	Name:               "jsonb_build_object",
	Return:             pgtypes.JsonB,
	Parameters:         [1]*pgtypes.DoltgresType{pgtypes.Any},
	IsNonDeterministic: true,
	Callable: func(ctx *sql.Context, paramsAndReturn []*pgtypes.DoltgresType, val1 any, vals []any) (any, error) {
		nullKeyError := func(argNumber int) error {
			return pgerror.Newf(pgcode.InvalidParameterValue, "argument %d: key must not be null", argNumber)
		}
		object, err := buildJsonObject(ctx, "jsonb_build_object", paramsAndReturn, append([]any{val1}, vals...), nullKeyError)
		if err != nil {
			return nil, err
		}
		return parseJsonbPreservingNumerics(object)
	},
}

// jsonb_build_object_noargs represents the PostgreSQL function jsonb_build_object, taking no arguments.
var jsonb_build_object_noargs = framework.Function0{
	Name:   "jsonb_build_object",
	Return: pgtypes.JsonB,
	Callable: func(ctx *sql.Context) (any, error) {
		return types.JSONDocument{Val: map[string]any{}}, nil
	},
}

// parseJsonbPreservingNumerics parses JSON text without the loss of scale and precision that comes from reading every
// number as a float64.
func parseJsonbPreservingNumerics(input string) (types.JSONDocument, error) {
	decoder := json.NewDecoder(strings.NewReader(input))
	decoder.UseNumber()
	var val any
	if err := decoder.Decode(&val); err != nil {
		return types.JSONDocument{}, err
	}
	val, err := convertJsonNumbers(val)
	if err != nil {
		return types.JSONDocument{}, err
	}
	return types.JSONDocument{Val: val}, nil
}

// convertJsonNumbers replaces every json.Number within val, in place where possible. Numbers become a float64, which is
// how jsonb documents represent them elsewhere, unless that would print differently, in which case they become decimals.
func convertJsonNumbers(val any) (any, error) {
	var err error
	switch v := val.(type) {
	case map[string]any:
		for key, element := range v {
			if v[key], err = convertJsonNumbers(element); err != nil {
				return nil, err
			}
		}
	case []any:
		for i, element := range v {
			if v[i], err = convertJsonNumbers(element); err != nil {
				return nil, err
			}
		}
	case json.Number:
		const maxExactFloatInteger = 1 << 53
		f, err := v.Float64()
		if err == nil && math.Abs(f) < maxExactFloatInteger && strconv.FormatFloat(f, 'f', -1, 64) == v.String() {
			return f, nil
		}
		decimal, _, err := apd.NewFromString(v.String())
		return decimal, err
	}
	return val, nil
}
