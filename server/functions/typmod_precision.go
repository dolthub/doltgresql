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

package functions

import (
	"fmt"
	"strconv"

	"github.com/cockroachdb/errors"
	"github.com/dolthub/go-mysql-server/sql"

	"github.com/dolthub/doltgresql/postgres/parser/types"
	"github.com/dolthub/doltgresql/server/functions/framework"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// maxTimePrecision is the largest fractional seconds precision of the time and timestamp types.
const maxTimePrecision = 6

// timePrecisionTypmodIn returns the type modifier of a time or timestamp type from its modifier strings. The type name
// format contains a verb for the precision, such as "TIME(%d) WITH TIME ZONE".
func timePrecisionTypmodIn(ctx *sql.Context, typeNameFormat string, modifiers []any) (int32, error) {
	if len(modifiers) != 1 {
		return 0, errors.Errorf("invalid type modifier")
	}
	precision, err := typmodInteger(ctx, modifiers[0])
	if err != nil {
		return 0, err
	}
	if precision < 0 {
		return 0, errors.Errorf(typeNameFormat+" precision must not be negative", precision)
	}
	if precision > maxTimePrecision {
		precision = maxTimePrecision
	}
	return precision, nil
}

// timePrecisionTypmodOut returns the text that follows the name of a time or timestamp type with the given type modifier.
func timePrecisionTypmodOut(typmod int32) string {
	if typmod < 0 {
		return ""
	}
	return fmt.Sprintf("(%d)", typmod)
}

// intervalTypmodIn returns the type modifier of an interval from its modifier strings, which are the field mask and
// optionally the precision.
func intervalTypmodIn(ctx *sql.Context, modifiers []any) (int32, error) {
	if len(modifiers) == 0 {
		return 0, pgtypes.ErrTypmodArrayMustBe1D.New()
	}
	if len(modifiers) > 2 {
		return 0, errors.Errorf("invalid INTERVAL type modifier")
	}
	fieldMask, err := typmodInteger(ctx, modifiers[0])
	if err != nil {
		return 0, err
	}
	precision := int32(types.IntervalFullPrecision)
	if len(modifiers) == 2 {
		if precision, err = typmodInteger(ctx, modifiers[1]); err != nil {
			return 0, err
		}
	}
	return types.MakeIntervalTypmod(fieldMask, precision)
}

// typmodInteger returns the integer held by a type modifier string.
func typmodInteger(ctx *sql.Context, modifier any) (int32, error) {
	text, err := framework.UnwrapString(ctx, modifier)
	if err != nil {
		return 0, err
	}
	value, err := strconv.ParseInt(text, 10, 32)
	if err != nil {
		return 0, errors.Errorf("invalid type modifier")
	}
	return int32(value), nil
}
