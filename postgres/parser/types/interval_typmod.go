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

import "fmt"

// As in Postgres (src/include/utils/timestamp.h), the upper 16 bits of an interval typmod are a mask of its fields, and
// the lower 16 bits are its precision.
const (
	intervalFullRange     = 0x7FFF
	intervalFullPrecision = 0xFFFF
)

// intervalFields lists the fields in order, with the bit of each in the Postgres field mask.
var intervalFields = []struct {
	durationType IntervalDurationType
	bit          int32
	name         string
}{
	{IntervalDurationType_YEAR, 2, "year"},
	{IntervalDurationType_MONTH, 1, "month"},
	{IntervalDurationType_DAY, 3, "day"},
	{IntervalDurationType_HOUR, 10, "hour"},
	{IntervalDurationType_MINUTE, 11, "minute"},
	{IntervalDurationType_SECOND, 12, "second"},
}

// IntervalTypmod returns the Postgres typmod of an interval with the given metadata, or -1 when it has neither fields
// nor a precision.
func IntervalTypmod(metadata IntervalTypeMetadata) int32 {
	from, to := metadata.DurationField.FromDurationType, metadata.DurationField.DurationType
	if from == IntervalDurationType_UNSET {
		from = to
	}
	mask := int32(0)
	for _, field := range intervalFields {
		if field.durationType >= from && field.durationType <= to {
			mask |= 1 << field.bit
		}
	}
	if mask == 0 {
		if !metadata.PrecisionIsSet {
			return -1
		}
		mask = intervalFullRange
	}
	precision := int32(intervalFullPrecision)
	if metadata.PrecisionIsSet {
		precision = metadata.Precision
	}
	return mask<<16 | precision
}

// IntervalTypmodPrecision returns the precision of an interval with the given typmod, which defaults to 6.
func IntervalTypmodPrecision(typmod int32) int32 {
	if typmod < 0 || typmod&intervalFullPrecision == intervalFullPrecision {
		return 6
	}
	return typmod & intervalFullPrecision
}

// IntervalTypmodFields returns the fields of an interval with the given typmod, such as "day to second", or an empty
// string when it has none.
func IntervalTypmodFields(typmod int32) string {
	mask := typmod >> 16 & intervalFullRange
	if typmod < 0 || mask == intervalFullRange {
		return ""
	}
	var names []string
	for _, field := range intervalFields {
		if mask&(1<<field.bit) != 0 {
			names = append(names, field.name)
		}
	}
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return names[0] + " to " + names[len(names)-1]
}

// IntervalTypmodString returns the text that follows "interval" in the name of an interval with the given typmod, such
// as " day to second(3)".
func IntervalTypmodString(typmod int32) string {
	if typmod < 0 {
		return ""
	}
	text := ""
	if fields := IntervalTypmodFields(typmod); fields != "" {
		text = " " + fields
	}
	if precision := typmod & intervalFullPrecision; precision != intervalFullPrecision {
		text += fmt.Sprintf("(%d)", precision)
	}
	return text
}
