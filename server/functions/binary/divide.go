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

package binary

import (
	"math"

	"github.com/cockroachdb/apd/v3"
	"github.com/dolthub/go-mysql-server/sql"

	"github.com/dolthub/doltgresql/postgres/parser/duration"
	"github.com/dolthub/doltgresql/server/functions/framework"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// These functions can be gathered using the following query from a Postgres 15 instance:
// SELECT * FROM pg_operator o WHERE o.oprname = '/' ORDER BY o.oprcode::varchar;

// initBinaryDivide registers the functions to the catalog.
func initBinaryDivide() {
	framework.RegisterBinaryFunction(framework.Operator_BinaryDivide, float4div)
	framework.RegisterBinaryFunction(framework.Operator_BinaryDivide, float48div)
	framework.RegisterBinaryFunction(framework.Operator_BinaryDivide, float8div)
	framework.RegisterBinaryFunction(framework.Operator_BinaryDivide, float84div)
	framework.RegisterBinaryFunction(framework.Operator_BinaryDivide, int2div)
	framework.RegisterBinaryFunction(framework.Operator_BinaryDivide, int24div)
	framework.RegisterBinaryFunction(framework.Operator_BinaryDivide, int28div)
	framework.RegisterBinaryFunction(framework.Operator_BinaryDivide, int4div)
	framework.RegisterBinaryFunction(framework.Operator_BinaryDivide, int42div)
	framework.RegisterBinaryFunction(framework.Operator_BinaryDivide, int48div)
	framework.RegisterBinaryFunction(framework.Operator_BinaryDivide, int8div)
	framework.RegisterBinaryFunction(framework.Operator_BinaryDivide, int82div)
	framework.RegisterBinaryFunction(framework.Operator_BinaryDivide, int84div)
	framework.RegisterBinaryFunction(framework.Operator_BinaryDivide, interval_div)
	framework.RegisterBinaryFunction(framework.Operator_BinaryDivide, numeric_div)
}

// float4div_callable is the callable logic for the float4div function.
func float4div_callable(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, val1 any, val2 any) (any, error) {
	if val2.(float32) == 0 {
		return nil, pgtypes.ErrDivisionByZero.New()
	}
	return val1.(float32) / val2.(float32), nil
}

// float4div represents the PostgreSQL function of the same name, taking the same parameters.
var float4div = framework.Function2{
	Name:       "float4div",
	Return:     pgtypes.Float32,
	Parameters: [2]*pgtypes.DoltgresType{pgtypes.Float32, pgtypes.Float32},
	Strict:     true,
	Callable:   float4div_callable,
}

// float48div_callable is the callable logic for the float48div function.
func float48div_callable(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, val1 any, val2 any) (any, error) {
	if val2.(float64) == 0 {
		return nil, pgtypes.ErrDivisionByZero.New()
	}
	return float64(val1.(float32)) / val2.(float64), nil
}

// float48div represents the PostgreSQL function of the same name, taking the same parameters.
var float48div = framework.Function2{
	Name:       "float48div",
	Return:     pgtypes.Float64,
	Parameters: [2]*pgtypes.DoltgresType{pgtypes.Float32, pgtypes.Float64},
	Strict:     true,
	Callable:   float48div_callable,
}

// float8div_callable is the callable logic for the float8div function.
func float8div_callable(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, val1 any, val2 any) (any, error) {
	if val2.(float64) == 0 {
		return nil, pgtypes.ErrDivisionByZero.New()
	}
	return val1.(float64) / val2.(float64), nil
}

// float8div represents the PostgreSQL function of the same name, taking the same parameters.
var float8div = framework.Function2{
	Name:       "float8div",
	Return:     pgtypes.Float64,
	Parameters: [2]*pgtypes.DoltgresType{pgtypes.Float64, pgtypes.Float64},
	Strict:     true,
	Callable:   float8div_callable,
}

// float84div_callable is the callable logic for the float84div function.
func float84div_callable(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, val1 any, val2 any) (any, error) {
	if val2.(float32) == 0 {
		return nil, pgtypes.ErrDivisionByZero.New()
	}
	return val1.(float64) / float64(val2.(float32)), nil
}

// float84div represents the PostgreSQL function of the same name, taking the same parameters.
var float84div = framework.Function2{
	Name:       "float84div",
	Return:     pgtypes.Float64,
	Parameters: [2]*pgtypes.DoltgresType{pgtypes.Float64, pgtypes.Float32},
	Strict:     true,
	Callable:   float84div_callable,
}

// int2div_callable is the callable logic for the int2div function.
func int2div_callable(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, val1 any, val2 any) (any, error) {
	if val2.(int16) == 0 {
		return nil, pgtypes.ErrDivisionByZero.New()
	}
	if val1.(int16) == math.MinInt16 && val2.(int16) == -1 {
		return nil, pgtypes.ErrOutOfRange.New("smallint")
	}
	return val1.(int16) / val2.(int16), nil
}

// int2div represents the PostgreSQL function of the same name, taking the same parameters.
var int2div = framework.Function2{
	Name:       "int2div",
	Return:     pgtypes.Int16,
	Parameters: [2]*pgtypes.DoltgresType{pgtypes.Int16, pgtypes.Int16},
	Strict:     true,
	Callable:   int2div_callable,
}

// int24div_callable is the callable logic for the int24div function.
func int24div_callable(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, val1 any, val2 any) (any, error) {
	if val2.(int32) == 0 {
		return nil, pgtypes.ErrDivisionByZero.New()
	}
	return int32(val1.(int16)) / val2.(int32), nil
}

// int24div represents the PostgreSQL function of the same name, taking the same parameters.
var int24div = framework.Function2{
	Name:       "int24div",
	Return:     pgtypes.Int32,
	Parameters: [2]*pgtypes.DoltgresType{pgtypes.Int16, pgtypes.Int32},
	Strict:     true,
	Callable:   int24div_callable,
}

// int28div_callable is the callable logic for the int28div function.
func int28div_callable(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, val1 any, val2 any) (any, error) {
	if val2.(int64) == 0 {
		return nil, pgtypes.ErrDivisionByZero.New()
	}
	return int64(val1.(int16)) / val2.(int64), nil
}

// int28div represents the PostgreSQL function of the same name, taking the same parameters.
var int28div = framework.Function2{
	Name:       "int28div",
	Return:     pgtypes.Int64,
	Parameters: [2]*pgtypes.DoltgresType{pgtypes.Int16, pgtypes.Int64},
	Strict:     true,
	Callable:   int28div_callable,
}

// int4div_callable is the callable logic for the int4div function.
func int4div_callable(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, val1 any, val2 any) (any, error) {
	if val2.(int32) == 0 {
		return nil, pgtypes.ErrDivisionByZero.New()
	}
	if val1.(int32) == math.MinInt32 && val2.(int32) == -1 {
		return nil, pgtypes.ErrOutOfRange.New("integer")
	}
	return val1.(int32) / val2.(int32), nil
}

// int4div represents the PostgreSQL function of the same name, taking the same parameters.
var int4div = framework.Function2{
	Name:       "int4div",
	Return:     pgtypes.Int32,
	Parameters: [2]*pgtypes.DoltgresType{pgtypes.Int32, pgtypes.Int32},
	Strict:     true,
	Callable:   int4div_callable,
}

// int42div_callable is the callable logic for the int42div function.
func int42div_callable(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, val1 any, val2 any) (any, error) {
	if val2.(int16) == 0 {
		return nil, pgtypes.ErrDivisionByZero.New()
	}
	if val1.(int32) == math.MinInt32 && val2.(int16) == -1 {
		return nil, pgtypes.ErrOutOfRange.New("integer")
	}
	return val1.(int32) / int32(val2.(int16)), nil
}

// int42div represents the PostgreSQL function of the same name, taking the same parameters.
var int42div = framework.Function2{
	Name:       "int42div",
	Return:     pgtypes.Int32,
	Parameters: [2]*pgtypes.DoltgresType{pgtypes.Int32, pgtypes.Int16},
	Strict:     true,
	Callable:   int42div_callable,
}

// int48div_callable is the callable logic for the int48div function.
func int48div_callable(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, val1 any, val2 any) (any, error) {
	if val2.(int64) == 0 {
		return nil, pgtypes.ErrDivisionByZero.New()
	}
	return int64(val1.(int32)) / val2.(int64), nil
}

// int48div represents the PostgreSQL function of the same name, taking the same parameters.
var int48div = framework.Function2{
	Name:       "int48div",
	Return:     pgtypes.Int64,
	Parameters: [2]*pgtypes.DoltgresType{pgtypes.Int32, pgtypes.Int64},
	Strict:     true,
	Callable:   int48div_callable,
}

// int8div_callable is the callable logic for the int8div function.
func int8div_callable(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, val1 any, val2 any) (any, error) {
	if val2.(int64) == 0 {
		return nil, pgtypes.ErrDivisionByZero.New()
	}
	if val1.(int64) == math.MinInt64 && val2.(int64) == -1 {
		return nil, pgtypes.ErrOutOfRange.New("bigint")
	}
	return val1.(int64) / val2.(int64), nil
}

// int8div represents the PostgreSQL function of the same name, taking the same parameters.
var int8div = framework.Function2{
	Name:       "int8div",
	Return:     pgtypes.Int64,
	Parameters: [2]*pgtypes.DoltgresType{pgtypes.Int64, pgtypes.Int64},
	Strict:     true,
	Callable:   int8div_callable,
}

// int82div_callable is the callable logic for the int82div function.
func int82div_callable(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, val1 any, val2 any) (any, error) {
	if val2.(int16) == 0 {
		return nil, pgtypes.ErrDivisionByZero.New()
	}
	if val1.(int64) == math.MinInt64 && val2.(int16) == -1 {
		return nil, pgtypes.ErrOutOfRange.New("bigint")
	}
	return val1.(int64) / int64(val2.(int16)), nil
}

// int82div represents the PostgreSQL function of the same name, taking the same parameters.
var int82div = framework.Function2{
	Name:       "int82div",
	Return:     pgtypes.Int64,
	Parameters: [2]*pgtypes.DoltgresType{pgtypes.Int64, pgtypes.Int16},
	Strict:     true,
	Callable:   int82div_callable,
}

// int84div_callable is the callable logic for the int84div function.
func int84div_callable(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, val1 any, val2 any) (any, error) {
	if val2.(int32) == 0 {
		return nil, pgtypes.ErrDivisionByZero.New()
	}
	if val1.(int64) == math.MinInt64 && val2.(int32) == -1 {
		return nil, pgtypes.ErrOutOfRange.New("bigint")
	}
	return val1.(int64) / int64(val2.(int32)), nil
}

// int84div represents the PostgreSQL function of the same name, taking the same parameters.
var int84div = framework.Function2{
	Name:       "int84div",
	Return:     pgtypes.Int64,
	Parameters: [2]*pgtypes.DoltgresType{pgtypes.Int64, pgtypes.Int32},
	Strict:     true,
	Callable:   int84div_callable,
}

// interval_div_callable is the callable logic for the interval_div function.
func interval_div_callable(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, val1 any, val2 any) (any, error) {
	if val2.(float64) == 0 {
		return nil, pgtypes.ErrDivisionByZero.New()
	}
	return val1.(duration.Duration).DivFloat(val2.(float64)), nil
}

// interval_div represents the PostgreSQL function of the same name, taking the same parameters.
var interval_div = framework.Function2{
	Name:       "interval_div",
	Return:     pgtypes.Interval,
	Parameters: [2]*pgtypes.DoltgresType{pgtypes.Interval, pgtypes.Float64},
	Strict:     true,
	Callable:   interval_div_callable,
}

// numeric_div_callable is the callable logic for the numeric_div function.
func numeric_div_callable(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, val1 any, val2 any) (any, error) {
	num1 := val1.(*apd.Decimal)
	num2 := val2.(*apd.Decimal)
	if num1.Form == apd.NaN || num2.Form == apd.NaN ||
		(num1.Form == apd.Infinite && num2.Form == apd.Infinite) {
		return pgtypes.NumericNaN, nil
	}
	if num2.IsZero() {
		return nil, pgtypes.ErrDivisionByZero.New()
	}
	if num1.Form == apd.Infinite {
		return num1, nil
	}
	if num2.Form == apd.Infinite {
		return apd.New(0, 0), nil
	}

	rscale := numericDivScale(num1, num2)
	// Compute the quotient truncated with a couple of guard digits beyond rscale, then round half away from zero to
	// rscale. Truncating first avoids double rounding, so the final result matches Postgres exactly.
	intDigits := numericAdjustedExponent(num1) - numericAdjustedExponent(num2) + 2
	if intDigits < 1 {
		intDigits = 1
	}
	precision := uint32(intDigits + int64(rscale) + 2)
	truncCtx := sql.DecimalCtx.WithPrecision(precision)
	truncCtx.Rounding = apd.RoundDown
	res := new(apd.Decimal)
	if _, err := truncCtx.Quo(res, num1, num2); err != nil {
		return nil, err
	}
	roundCtx := sql.DecimalCtx.WithPrecision(precision)
	roundCtx.Rounding = apd.RoundHalfUp
	if _, err := roundCtx.Quantize(res, res, -rscale); err != nil {
		return nil, err
	}
	if res.IsZero() {
		res.Negative = false
	}
	return res, nil
}

// numericAdjustedExponent returns the power of ten of the most significant digit of the given finite, non-zero decimal.
func numericAdjustedExponent(d *apd.Decimal) int64 {
	return d.NumDigits() + int64(d.Exponent) - 1
}

// numericDivScale returns the display scale of a numeric division result, mirroring select_div_scale in Postgres'
// numeric.c. Postgres stores numerics as base-10000 digits; the result keeps at least 16 significant digits, and never
// fewer fractional digits than either input.
func numericDivScale(num1, num2 *apd.Decimal) int32 {
	const (
		minSigDigits    = 16
		decDigits       = 4
		maxDisplayScale = 1000
	)
	weight1, firstDigit1 := numericWeightAndFirstDigit(num1)
	weight2, firstDigit2 := numericWeightAndFirstDigit(num2)
	// Estimate the weight of the quotient. If the first digits are equal we can't be sure, so assume num1 < num2.
	qweight := weight1 - weight2
	if firstDigit1 <= firstDigit2 {
		qweight--
	}
	rscale := minSigDigits - qweight*decDigits
	rscale = max(rscale, numericDisplayScale(num1), numericDisplayScale(num2), 0)
	return min(rscale, maxDisplayScale)
}

// numericWeightAndFirstDigit returns the Postgres weight (position of the leading base-10000 digit) and the value of
// that leading base-10000 digit for the given finite decimal. Zero returns a weight and digit of 0.
func numericWeightAndFirstDigit(d *apd.Decimal) (weight int32, firstDigit int64) {
	if d.IsZero() {
		return 0, 0
	}
	adj := numericAdjustedExponent(d)
	// floor division, since adj may be negative
	w := adj / 4
	if adj%4 < 0 {
		w--
	}
	// number of decimal digits that make up the leading base-10000 digit
	n := int(adj-w*4) + 1
	coeff := d.Coeff.String()
	for len(coeff) < n {
		coeff += "0"
	}
	for _, c := range coeff[:n] {
		firstDigit = firstDigit*10 + int64(c-'0')
	}
	return int32(w), firstDigit
}

// numericDisplayScale returns the number of digits after the decimal point for the given decimal.
func numericDisplayScale(d *apd.Decimal) int32 {
	if d.Exponent < 0 {
		return -d.Exponent
	}
	return 0
}

// numeric_div represents the PostgreSQL function of the same name, taking the same parameters.
var numeric_div = framework.Function2{
	Name:       "numeric_div",
	Return:     pgtypes.Numeric,
	Parameters: [2]*pgtypes.DoltgresType{pgtypes.Numeric, pgtypes.Numeric},
	Strict:     true,
	Callable:   numeric_div_callable,
}
