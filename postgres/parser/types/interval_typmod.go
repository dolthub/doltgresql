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

package types

import (
	"fmt"

	"github.com/cockroachdb/errors"
)

// The interval field masks and typmod layout match Postgres (src/include/utils/datetime.h and timestamp.h): the upper 16
// bits of an interval typmod hold the mask of the fields, and the lower 16 bits hold the fractional seconds precision.
const (
	intervalMaskMonth  = 1 << 1
	intervalMaskYear   = 1 << 2
	intervalMaskDay    = 1 << 3
	intervalMaskHour   = 1 << 10
	intervalMaskMinute = 1 << 11
	intervalMaskSecond = 1 << 12

	// IntervalFullRange is the field mask of an interval that has no field restriction.
	IntervalFullRange = 0x7FFF
	// IntervalFullPrecision is the precision of an interval whose precision is not given.
	IntervalFullPrecision = 0xFFFF
	// IntervalMaxPrecision is the largest fractional seconds precision of an interval.
	IntervalMaxPrecision = 6
)

// intervalFieldNames holds the text that Postgres shows for each valid field mask of an interval.
var intervalFieldNames = map[int32]string{
	intervalMaskYear:                     "year",
	intervalMaskMonth:                    "month",
	intervalMaskDay:                      "day",
	intervalMaskHour:                     "hour",
	intervalMaskMinute:                   "minute",
	intervalMaskSecond:                   "second",
	intervalMaskYear | intervalMaskMonth: "year to month",
	intervalMaskDay | intervalMaskHour:   "day to hour",
	intervalMaskDay | intervalMaskHour | intervalMaskMinute:                      "day to minute",
	intervalMaskDay | intervalMaskHour | intervalMaskMinute | intervalMaskSecond: "day to second",
	intervalMaskHour | intervalMaskMinute:                                        "hour to minute",
	intervalMaskHour | intervalMaskMinute | intervalMaskSecond:                   "hour to second",
	intervalMaskMinute | intervalMaskSecond:                                      "minute to second",
	IntervalFullRange:                                                            "",
}

// durationTypeMasks maps each duration type to its field mask.
var durationTypeMasks = map[IntervalDurationType]int32{
	IntervalDurationType_YEAR:   intervalMaskYear,
	IntervalDurationType_MONTH:  intervalMaskMonth,
	IntervalDurationType_DAY:    intervalMaskDay,
	IntervalDurationType_HOUR:   intervalMaskHour,
	IntervalDurationType_MINUTE: intervalMaskMinute,
	IntervalDurationType_SECOND: intervalMaskSecond,
}

// IntervalTypmod returns the Postgres type modifier for an interval with the given metadata, which is -1 when it has
// neither fields nor a precision.
func IntervalTypmod(metadata IntervalTypeMetadata) (int32, error) {
	fieldMask, err := intervalFieldMask(metadata.DurationField)
	if err != nil {
		return 0, err
	}
	if fieldMask == IntervalFullRange && !metadata.PrecisionIsSet {
		return -1, nil
	}
	precision := int32(IntervalFullPrecision)
	if metadata.PrecisionIsSet {
		precision = metadata.Precision
	}
	return MakeIntervalTypmod(fieldMask, precision)
}

// MakeIntervalTypmod returns the type modifier of an interval with the given field mask and precision, validating both
// as Postgres does.
func MakeIntervalTypmod(fieldMask int32, precision int32) (int32, error) {
	if _, ok := intervalFieldNames[fieldMask]; !ok {
		return 0, errors.Errorf("invalid INTERVAL type modifier")
	}
	if precision != IntervalFullPrecision {
		if precision < 0 {
			return 0, errors.Errorf("INTERVAL(%d) precision must not be negative", precision)
		}
		if precision > IntervalMaxPrecision {
			precision = IntervalMaxPrecision
		}
	}
	return (fieldMask << 16) | precision, nil
}

// IntervalTypmodPrecision returns the fractional seconds precision of an interval with the given type modifier, which is
// IntervalMaxPrecision when the precision is not given.
func IntervalTypmodPrecision(typmod int32) int32 {
	precision := typmod & IntervalFullPrecision
	if typmod < 0 || precision == IntervalFullPrecision {
		return IntervalMaxPrecision
	}
	return precision
}

// IntervalTypmodFields returns the field restriction of an interval with the given type modifier, such as "day to
// second", or an empty string when it has none.
func IntervalTypmodFields(typmod int32) string {
	if typmod < 0 {
		return ""
	}
	return intervalFieldNames[(typmod>>16)&IntervalFullRange]
}

// IntervalTypmodString returns the text that follows "interval" in the name of an interval with the given type modifier,
// such as " day to second(3)".
func IntervalTypmodString(typmod int32) string {
	if typmod < 0 {
		return ""
	}
	text := ""
	if fields := IntervalTypmodFields(typmod); fields != "" {
		text = " " + fields
	}
	if precision := typmod & IntervalFullPrecision; precision != IntervalFullPrecision {
		text += fmt.Sprintf("(%d)", precision)
	}
	return text
}

// intervalFieldMask returns the field mask of the given duration field, where an unset field covers the full range.
func intervalFieldMask(field IntervalDurationField) (int32, error) {
	if field.DurationType == IntervalDurationType_UNSET {
		return IntervalFullRange, nil
	}
	toMask, ok := durationTypeMasks[field.DurationType]
	if !ok {
		return 0, errors.Errorf("invalid INTERVAL type modifier")
	}
	if field.FromDurationType == IntervalDurationType_UNSET {
		return toMask, nil
	}
	fromMask, ok := durationTypeMasks[field.FromDurationType]
	if !ok {
		return 0, errors.Errorf("invalid INTERVAL type modifier")
	}
	// A range covers every field from its first field to its last field, such as DAY | HOUR | MINUTE | SECOND
	mask := int32(0)
	for durationType := field.FromDurationType; durationType <= field.DurationType; durationType++ {
		mask |= durationTypeMasks[durationType]
	}
	if mask&fromMask == 0 || mask&toMask == 0 {
		return 0, errors.Errorf("invalid INTERVAL type modifier")
	}
	return mask, nil
}
