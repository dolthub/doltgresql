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

	"github.com/cockroachdb/apd/v3"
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
	framework.RegisterFunction(json_build_object)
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

// json_build_array represents the PostgreSQL function json_build_array(VARIADIC "any").
var json_build_array = framework.Function1N{
	Name:       "json_build_array",
	Return:     pgtypes.Json,
	Parameters: [1]*pgtypes.DoltgresType{pgtypes.Any},
	Callable: func(ctx *sql.Context, t []*pgtypes.DoltgresType, val1 any, vals []any) (any, error) {
		sb := strings.Builder{}
		sb.WriteByte('[')
		for i, val := range append([]any{val1}, vals...) {
			if i > 0 {
				sb.WriteString(", ")
			}
			raw, err := valueToJsonRaw(ctx, t[i], val)
			if err != nil {
				return nil, err
			}
			sb.Write(raw)
		}
		sb.WriteByte(']')
		return sb.String(), nil
	},
}

// json_build_object represents the PostgreSQL function json_build_object(VARIADIC "any"). Similar to PostgreSQL, the
// order of the keys and any duplicate keys are retained, as the result is JSON text rather than a parsed document.
var json_build_object = framework.Function1N{
	Name:       "json_build_object",
	Return:     pgtypes.Json,
	Parameters: [1]*pgtypes.DoltgresType{pgtypes.Any},
	Callable: func(ctx *sql.Context, t []*pgtypes.DoltgresType, val1 any, vals []any) (any, error) {
		args := append([]any{val1}, vals...)
		if len(args)%2 != 0 {
			return nil, errOddJsonObjectArguments
		}
		sb := strings.Builder{}
		sb.WriteByte('{')
		for i := 0; i < len(args); i += 2 {
			if i > 0 {
				sb.WriteString(", ")
			}
			key, err := jsonObjectKey(ctx, t[i], args[i], i+1)
			if err != nil {
				return nil, err
			}
			keyBytes, err := marshalJson(key)
			if err != nil {
				return nil, err
			}
			raw, err := valueToJsonRaw(ctx, t[i+1], args[i+1])
			if err != nil {
				return nil, err
			}
			sb.Write(keyBytes)
			sb.WriteString(" : ")
			sb.Write(raw)
		}
		sb.WriteByte('}')
		return sb.String(), nil
	},
}

// errOddJsonObjectArguments is returned when a key does not have a value in json_build_object or jsonb_build_object.
var errOddJsonObjectArguments = pgerror.New(pgcode.InvalidParameterValue, "argument list must have even number of elements")

// jsonObjectKey returns the text of an argument that is used as an object key in json_build_object and
// jsonb_build_object. The position is the 1-based position of the argument, which is used in the error message.
func jsonObjectKey(ctx *sql.Context, typ *pgtypes.DoltgresType, val any, position int) (string, error) {
	if val == nil {
		return "", pgerror.Newf(pgcode.InvalidParameterValue, "argument %d cannot be null", position)
	}
	keyType := typ
	if keyType.TypType == pgtypes.TypeType_Domain {
		keyType = keyType.DomainUnderlyingBaseType()
	}
	if keyType.IsArrayType() || keyType.IsCompositeType() || keyType.ID == pgtypes.Json.ID || keyType.ID == pgtypes.JsonB.ID {
		return "", pgerror.New(pgcode.InvalidParameterValue, "key value must be scalar, not array, composite, or json")
	}
	raw, err := valueToJsonRaw(ctx, typ, val)
	if err != nil {
		return "", err
	}
	// Numbers and booleans are the only scalars that are not already JSON strings
	if raw[0] != '"' {
		return string(raw), nil
	}
	var key string
	err = json.Unmarshal(raw, &key)
	return key, err
}

// valueToJsonInterface converts a value to the plain Go representation that it has inside of a JSONB document. This
// follows the same rules as valueToJsonRaw. A NUMERIC is returned as it is, since a float64 cannot hold all of its digits.
func valueToJsonInterface(ctx *sql.Context, typ *pgtypes.DoltgresType, val any) (any, error) {
	if val == nil {
		return nil, nil
	}
	if arr, ok := val.([]any); ok {
		// Nested slices are the inner dimensions of the same array, so they share the element type
		elemType := typ
		if elemType.TypType == pgtypes.TypeType_Domain {
			elemType = elemType.DomainUnderlyingBaseType()
		}
		if elemType.IsArrayType() {
			elemType = elemType.ArrayBaseType()
		}
		elements := make([]any, len(arr))
		for i, el := range arr {
			var err error
			if elements[i], err = valueToJsonInterface(ctx, elemType, el); err != nil {
				return nil, err
			}
		}
		return elements, nil
	}
	if doc, ok := val.(sql.JSONWrapper); ok {
		return doc.ToInterface(ctx)
	}
	raw, err := valueToJsonRaw(ctx, typ, val)
	if err != nil {
		return nil, err
	}
	if decimal, ok := val.(*apd.Decimal); ok && decimal.Form == apd.Finite {
		return decimal, nil
	}
	var res any
	err = types.JsonUnmarshal(raw, &res)
	return res, err
}
