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
	"fmt"
	"strings"
	"unsafe"

	"github.com/cockroachdb/errors"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/types"
	"github.com/goccy/go-json"

	"github.com/dolthub/doltgresql/postgres/parser/pgcode"
	"github.com/dolthub/doltgresql/postgres/parser/pgerror"
	"github.com/dolthub/doltgresql/server/functions/framework"
	pgtypes "github.com/dolthub/doltgresql/server/types"
	"github.com/dolthub/doltgresql/utils"
)

// jsonWrapperToFormattedString converts a sql.JSONWrapper to a formatted JSON string with spaces (JSONB format).
func jsonWrapperToFormattedString(ctx *sql.Context, val sql.JSONWrapper) (string, error) {
	v, err := val.ToInterface(ctx)
	if err != nil {
		return "", err
	}
	return types.JSONDocument{Val: v}.JSONString()
}

// jsonValueToInterface converts a `json` or `jsonb` function argument into its plain Go
// representation (map[string]any, []any, string, a number, bool, or nil), which is the form the
// inspection functions walk.
func jsonValueToInterface(ctx *sql.Context, val any) (any, error) {
	// Large values stored with the old ExtendedAdaptiveEnc encoding are returned as a
	// *val.ExtendedValueWrapper (sql.AnyWrapper). Unwrap to get the underlying document.
	if wrapper, ok := val.(sql.AnyWrapper); ok {
		unwrapped, err := wrapper.UnwrapAny(ctx)
		if err != nil {
			return nil, err
		}
		val = unwrapped
	}
	switch v := val.(type) {
	case sql.JSONWrapper:
		return v.ToInterface(ctx)
	case string:
		doc, err := json_in_callable(ctx, [2]*pgtypes.DoltgresType{}, v)
		if err != nil {
			return nil, err
		}
		return doc.(types.JSONDocument).Val, nil
	default:
		return nil, errors.Errorf("unexpected type for json value: %T", val)
	}
}

// initJson registers the functions to the catalog.
func initJson() {
	framework.RegisterFunction(json_in)
	framework.RegisterFunction(json_out)
	framework.RegisterFunction(json_recv)
	framework.RegisterFunction(json_send)
	framework.RegisterFunction(json_build_array)
	framework.RegisterFunction(json_build_array_noargs)
	framework.RegisterFunction(json_build_object)
	framework.RegisterFunction(json_build_object_noargs)
}

// json_in represents the PostgreSQL function of json type IO input.
var json_in = framework.Function1{
	Name:       "json_in",
	Return:     pgtypes.Json,
	Parameters: [1]*pgtypes.DoltgresType{pgtypes.Cstring},
	Strict:     true,
	Callable:   json_in_callable,
}

func json_in_callable(ctx *sql.Context, _ [2]*pgtypes.DoltgresType, val any) (any, error) {
	input, err := framework.UnwrapString(ctx, val)
	if err != nil {
		return nil, err
	}
	var jsonVal any
	err = json.Unmarshal(unsafe.Slice(unsafe.StringData(input), len(input)), &jsonVal)
	if err != nil {
		if len(input) > 10 {
			input = input[:10] + "..."
		}
		return nil, pgtypes.ErrInvalidSyntaxForType.New("json", input)
	}
	return types.JSONDocument{Val: jsonVal}, nil
}

// json_out represents the PostgreSQL function of json type IO output.
var json_out = framework.Function1{
	Name:       "json_out",
	Return:     pgtypes.Cstring,
	Parameters: [1]*pgtypes.DoltgresType{pgtypes.Json},
	Strict:     true,
	Callable:   json_out_callable,
}

func json_out_callable(ctx *sql.Context, _ [2]*pgtypes.DoltgresType, val any) (any, error) {
	// Large values stored with the old ExtendedAdaptiveEnc encoding are returned as a
	// *val.ExtendedValueWrapper (sql.AnyWrapper). Unwrap to get the underlying JSONDocument.
	if wrapper, ok := val.(sql.AnyWrapper); ok {
		unwrapped, err := wrapper.UnwrapAny(ctx)
		if err != nil {
			return nil, err
		}
		val = unwrapped
	}
	switch v := val.(type) {
	case string:
		return v, nil
	case types.JSONBytes:
		bytes, err := v.GetBytes(ctx)
		if err != nil {
			return nil, err
		}
		return string(bytes), err
	case sql.JSONWrapper:
		// JSON type is stored as binary JSON (same as JSONB), so output is normalized with spaces
		return jsonWrapperToFormattedString(ctx, v)
	default:
		return nil, fmt.Errorf("unexpected type for json_out: %T", val)
	}
}

// JsonOutCallable is exported so that tests outside this package can exercise the json output
// function directly without going through the global function registry.
var JsonOutCallable = json_out_callable

// JsonbOutCallable is exported so that tests outside this package can exercise the jsonb output
// function directly without going through the global function registry.
var JsonbOutCallable = jsonb_out_callable

// jsonb_out_callable formats a JSONB value for output. JSONB normalizes JSON with spaces after ':' and ','.
func jsonb_out_callable(ctx *sql.Context, _ [2]*pgtypes.DoltgresType, val any) (any, error) {
	// Large values stored with the old ExtendedAdaptiveEnc encoding are returned as a
	// *val.ExtendedValueWrapper (sql.AnyWrapper). Unwrap to get the underlying JSONDocument.
	if wrapper, ok := val.(sql.AnyWrapper); ok {
		unwrapped, err := wrapper.UnwrapAny(ctx)
		if err != nil {
			return nil, err
		}
		val = unwrapped
	}
	switch v := val.(type) {
	case string:
		// Parse and reformat the string as proper JSONB (normalized with spaces)
		doc, err := pgtypes.JsonB.IoInput(ctx, v)
		if err != nil {
			return nil, err
		}
		if doc == nil {
			return nil, nil
		}
		return jsonWrapperToFormattedString(ctx, doc.(sql.JSONWrapper))
	case sql.JSONWrapper:
		return jsonWrapperToFormattedString(ctx, v)
	default:
		return nil, fmt.Errorf("unexpected type for jsonb_out: %T", val)
	}
}

// json_recv represents the PostgreSQL function of json type IO receive.
var json_recv = framework.Function1{
	Name:       "json_recv",
	Return:     pgtypes.Json,
	Parameters: [1]*pgtypes.DoltgresType{pgtypes.Internal},
	Strict:     true,
	Callable: func(ctx *sql.Context, _ [2]*pgtypes.DoltgresType, val any) (any, error) {
		data, err := framework.UnwrapBytes(ctx, val)
		if err != nil {
			return nil, err
		}
		if data == nil {
			return nil, nil
		}
		return json_in_callable(ctx, [2]*pgtypes.DoltgresType{}, string(data))
	},
}

// json_send represents the PostgreSQL function of json type IO send.
var json_send = framework.Function1{
	Name:       "json_send",
	Return:     pgtypes.Bytea,
	Parameters: [1]*pgtypes.DoltgresType{pgtypes.Json},
	Strict:     true,
	Callable: func(ctx *sql.Context, _ [2]*pgtypes.DoltgresType, val any) (any, error) {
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
		writer := utils.NewWireWriter()
		var jsonStr string
		switch v := val.(type) {
		case string:
			jsonStr = v
		case sql.JSONWrapper:
			var err error
			jsonStr, err = jsonWrapperToFormattedString(ctx, v)
			if err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("unexpected type for json_send: %T", val)
		}
		writer.WriteString(jsonStr)
		return writer.BufferData(), nil
	},
}

// json_build_array represents the PostgreSQL function json_build_array.
var json_build_array = framework.Function1N{
	Name:               "json_build_array",
	Return:             pgtypes.Json,
	Parameters:         [1]*pgtypes.DoltgresType{pgtypes.Any},
	IsNonDeterministic: true,
	Callable: func(ctx *sql.Context, paramsAndReturn []*pgtypes.DoltgresType, val1 any, vals []any) (any, error) {
		return buildJsonArray(ctx, paramsAndReturn, append([]any{val1}, vals...))
	},
}

// json_build_array_noargs represents the PostgreSQL function json_build_array, taking no arguments.
var json_build_array_noargs = framework.Function0{
	Name:   "json_build_array",
	Return: pgtypes.Json,
	Callable: func(ctx *sql.Context) (any, error) {
		return "[]", nil
	},
}

// json_build_object represents the PostgreSQL function json_build_object.
var json_build_object = framework.Function1N{
	Name:               "json_build_object",
	Return:             pgtypes.Json,
	Parameters:         [1]*pgtypes.DoltgresType{pgtypes.Any},
	IsNonDeterministic: true,
	Callable: func(ctx *sql.Context, paramsAndReturn []*pgtypes.DoltgresType, val1 any, vals []any) (any, error) {
		nullKeyError := func(argNumber int) error {
			return errors.WithHint(
				pgerror.Newf(pgcode.InvalidParameterValue, "argument %d cannot be null", argNumber),
				"Object keys should be text.")
		}
		return buildJsonObject(ctx, "json_build_object", paramsAndReturn, append([]any{val1}, vals...), nullKeyError)
	},
}

// json_build_object_noargs represents the PostgreSQL function json_build_object, taking no arguments.
var json_build_object_noargs = framework.Function0{
	Name:   "json_build_object",
	Return: pgtypes.Json,
	Callable: func(ctx *sql.Context) (any, error) {
		return "{}", nil
	},
}

// buildJsonArray renders the values as a JSON array, converting each one according to its own type.
func buildJsonArray(ctx *sql.Context, argTypes []*pgtypes.DoltgresType, args []any) (string, error) {
	sb := strings.Builder{}
	sb.WriteByte('[')
	for i, arg := range args {
		if i > 0 {
			sb.WriteString(", ")
		}
		value, err := valueToJsonRaw(ctx, argTypes[i], arg)
		if err != nil {
			return "", err
		}
		sb.Write(value)
	}
	sb.WriteByte(']')
	return sb.String(), nil
}

// buildJsonObject renders alternating keys and values as a JSON object. As in PostgreSQL, the order of the keys and any
// duplicates are retained. nullKeyError receives the 1-based position of the offending argument.
func buildJsonObject(ctx *sql.Context, fnName string, argTypes []*pgtypes.DoltgresType, args []any, nullKeyError func(argNumber int) error) (string, error) {
	if len(args)%2 != 0 {
		return "", errors.WithHintf(
			pgerror.New(pgcode.InvalidParameterValue, "argument list must have even number of elements"),
			"The arguments of %s() must consist of alternating keys and values.", fnName)
	}
	sb := strings.Builder{}
	sb.WriteByte('{')
	for i := 0; i < len(args); i += 2 {
		if i > 0 {
			sb.WriteString(", ")
		}
		if args[i] == nil {
			return "", nullKeyError(i + 1)
		}
		key, err := jsonObjectKey(ctx, argTypes[i], args[i])
		if err != nil {
			return "", err
		}
		value, err := valueToJsonRaw(ctx, argTypes[i+1], args[i+1])
		if err != nil {
			return "", err
		}
		sb.Write(key)
		sb.WriteString(" : ")
		sb.Write(value)
	}
	sb.WriteByte('}')
	return sb.String(), nil
}

// jsonObjectKey renders a non-NULL scalar as a quoted JSON object key.
func jsonObjectKey(ctx *sql.Context, keyType *pgtypes.DoltgresType, key any) (json.RawMessage, error) {
	baseType := keyType
	if baseType.TypType == pgtypes.TypeType_Domain {
		baseType = baseType.DomainUnderlyingBaseType()
	}
	if baseType.IsArrayType() || baseType.IsCompositeType() ||
		baseType.ID == pgtypes.Json.ID || baseType.ID == pgtypes.JsonB.ID {
		return nil, pgerror.New(pgcode.InvalidParameterValue, "key value must be scalar, not array, composite, or json")
	}
	raw, err := valueToJsonRaw(ctx, keyType, key)
	if err != nil {
		return nil, err
	}
	if raw[0] == '"' {
		return raw, nil
	}
	return marshalJsonString(string(raw))
}
