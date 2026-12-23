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

package duration

import (
	"bytes"
	"strconv"
)

// IntervalStyle is an output format for intervals, as chosen by the IntervalStyle parameter.
// https://www.postgresql.org/docs/15/datatype-datetime.html#DATATYPE-INTERVAL-OUTPUT
type IntervalStyle uint8

const (
	// IntervalStylePostgres is the default style, such as "1 year 2 mons 3 days 04:05:06".
	IntervalStylePostgres IntervalStyle = iota
	// IntervalStylePostgresVerbose is the style such as "@ 1 year 2 mons 3 days 4 hours 5 mins 6 secs".
	IntervalStylePostgresVerbose
	// IntervalStyleSQLStandard is the SQL standard style, such as "+1-2 +3 +4:05:06".
	IntervalStyleSQLStandard
	// IntervalStyleISO8601 is the ISO 8601 duration style, such as "P1Y2M3DT4H5M6S".
	IntervalStyleISO8601
)

// ParseIntervalStyle returns the style named by a value of the IntervalStyle parameter.
func ParseIntervalStyle(name string) (IntervalStyle, bool) {
	switch name {
	case "postgres":
		return IntervalStylePostgres, true
	case "postgres_verbose":
		return IntervalStylePostgresVerbose, true
	case "sql_standard":
		return IntervalStyleSQLStandard, true
	case "iso_8601":
		return IntervalStyleISO8601, true
	default:
		return IntervalStylePostgres, false
	}
}

// StringWithStyle returns the interval written in the given style, as Postgres's interval_out does.
func (d Duration) StringWithStyle(style IntervalStyle) string {
	var buf bytes.Buffer
	d.FormatWithStyle(&buf, style)
	return buf.String()
}

// FormatWithStyle writes the interval in the given style. It is a port of Postgres's EncodeInterval.
func (d Duration) FormatWithStyle(buf *bytes.Buffer, style IntervalStyle) {
	// Split the interval into fields as Postgres's interval2itm does. Go's integer division truncates toward zero, as
	// C's does, so every field has the sign of the part of the interval it came from.
	year := d.Months / MonthsPerYear
	mon := d.Months % MonthsPerYear
	mday := d.Days
	micros := d.nanos / nanosInMicro
	hour := micros / (MicrosPerMilli * MillisPerSec * SecsPerHour)
	micros -= hour * (MicrosPerMilli * MillisPerSec * SecsPerHour)
	min := micros / (MicrosPerMilli * MillisPerSec * SecsPerMinute)
	micros -= min * (MicrosPerMilli * MillisPerSec * SecsPerMinute)
	sec := micros / (MicrosPerMilli * MillisPerSec)
	fsec := micros - sec*(MicrosPerMilli*MillisPerSec)

	isBefore := false
	isZero := true
	switch style {
	case IntervalStyleSQLStandard:
		hasNegative := year < 0 || mon < 0 || mday < 0 || hour < 0 || min < 0 || sec < 0 || fsec < 0
		hasPositive := year > 0 || mon > 0 || mday > 0 || hour > 0 || min > 0 || sec > 0 || fsec > 0
		hasYearMonth := year != 0 || mon != 0
		hasDayTime := mday != 0 || hour != 0 || min != 0 || sec != 0 || fsec != 0
		hasDay := mday != 0
		sqlStandardValue := !(hasNegative && hasPositive) && !(hasYearMonth && hasDayTime)
		// The SQL standard allows only one sign, before the whole interval, which can't be done when the signs are
		// mixed.
		if hasNegative && sqlStandardValue {
			buf.WriteByte('-')
			year, mon, mday, hour, min, sec, fsec = -year, -mon, -mday, -hour, -min, -sec, -fsec
		}
		switch {
		case !hasNegative && !hasPositive:
			buf.WriteByte('0')
		case !sqlStandardValue:
			// A value that is not standard is written with every sign, so that mixed signs are not ambiguous.
			yearSign, daySign, secSign := byte('+'), byte('+'), byte('+')
			if year < 0 || mon < 0 {
				yearSign = '-'
			}
			if mday < 0 {
				daySign = '-'
			}
			if hour < 0 || min < 0 || sec < 0 || fsec < 0 {
				secSign = '-'
			}
			buf.WriteByte(yearSign)
			writeInt(buf, abs(year))
			buf.WriteByte('-')
			writeInt(buf, abs(mon))
			buf.WriteByte(' ')
			buf.WriteByte(daySign)
			writeInt(buf, abs(mday))
			buf.WriteByte(' ')
			buf.WriteByte(secSign)
			writeInt(buf, abs(hour))
			buf.WriteByte(':')
			writeZeroPadded(buf, abs(min))
			buf.WriteByte(':')
			appendSeconds(buf, sec, fsec, true)
		case hasYearMonth:
			writeInt(buf, year)
			buf.WriteByte('-')
			writeInt(buf, mon)
		case hasDay:
			writeInt(buf, mday)
			buf.WriteByte(' ')
			writeInt(buf, hour)
			buf.WriteByte(':')
			writeZeroPadded(buf, min)
			buf.WriteByte(':')
			appendSeconds(buf, sec, fsec, true)
		default:
			writeInt(buf, hour)
			buf.WriteByte(':')
			writeZeroPadded(buf, min)
			buf.WriteByte(':')
			appendSeconds(buf, sec, fsec, true)
		}

	case IntervalStyleISO8601:
		if year == 0 && mon == 0 && mday == 0 && hour == 0 && min == 0 && sec == 0 && fsec == 0 {
			buf.WriteString("PT0S")
			return
		}
		buf.WriteByte('P')
		addISO8601IntPart(buf, year, 'Y')
		addISO8601IntPart(buf, mon, 'M')
		addISO8601IntPart(buf, mday, 'D')
		if hour != 0 || min != 0 || sec != 0 || fsec != 0 {
			buf.WriteByte('T')
		}
		addISO8601IntPart(buf, hour, 'H')
		addISO8601IntPart(buf, min, 'M')
		if sec != 0 || fsec != 0 {
			if sec < 0 || fsec < 0 {
				buf.WriteByte('-')
			}
			appendSeconds(buf, sec, fsec, false)
			buf.WriteByte('S')
		}

	case IntervalStylePostgresVerbose:
		buf.WriteByte('@')
		addVerboseIntPart(buf, year, "year", &isZero, &isBefore)
		addVerboseIntPart(buf, mon, "mon", &isZero, &isBefore)
		addVerboseIntPart(buf, mday, "day", &isZero, &isBefore)
		addVerboseIntPart(buf, hour, "hour", &isZero, &isBefore)
		addVerboseIntPart(buf, min, "min", &isZero, &isBefore)
		if sec != 0 || fsec != 0 {
			buf.WriteByte(' ')
			if sec < 0 || (sec == 0 && fsec < 0) {
				if isZero {
					isBefore = true
				} else if !isBefore {
					buf.WriteByte('-')
				}
			} else if isBefore {
				buf.WriteByte('-')
			}
			appendSeconds(buf, sec, fsec, false)
			// The sign is written as "ago" rather than as a negative number
			if abs(sec) != 1 || fsec != 0 {
				buf.WriteString(" secs")
			} else {
				buf.WriteString(" sec")
			}
			isZero = false
		}
		// A value that is entirely zero is written as a unitless zero
		if isZero {
			buf.WriteString(" 0")
		}
		if isBefore {
			buf.WriteString(" ago")
		}

	default: // IntervalStylePostgres
		addPostgresIntPart(buf, year, "year", &isZero, &isBefore)
		// Postgres would ideally spell out "month" as it does "year" and "day", but keeps "mon" for compatibility.
		addPostgresIntPart(buf, mon, "mon", &isZero, &isBefore)
		addPostgresIntPart(buf, mday, "day", &isZero, &isBefore)
		if isZero || hour != 0 || min != 0 || sec != 0 || fsec != 0 {
			minus := hour < 0 || min < 0 || sec < 0 || fsec < 0
			if !isZero {
				buf.WriteByte(' ')
			}
			if minus {
				buf.WriteByte('-')
			} else if isBefore {
				buf.WriteByte('+')
			}
			writeZeroPadded(buf, abs(hour))
			buf.WriteByte(':')
			writeZeroPadded(buf, abs(min))
			buf.WriteByte(':')
			appendSeconds(buf, sec, fsec, true)
		}
	}
}

// addPostgresIntPart writes one field of the postgres style. Each nonzero field sets isBefore for only the field after
// it, which is odd, but is what Postgres does.
func addPostgresIntPart(buf *bytes.Buffer, value int64, units string, isZero, isBefore *bool) {
	if value == 0 {
		return
	}
	if !*isZero {
		buf.WriteByte(' ')
	}
	if *isBefore && value > 0 {
		buf.WriteByte('+')
	}
	writeInt(buf, value)
	buf.WriteByte(' ')
	buf.WriteString(units)
	if value != 1 {
		buf.WriteByte('s')
	}
	*isBefore = value < 0
	*isZero = false
}

// addVerboseIntPart writes one field of the postgres_verbose style. The first nonzero field sets isBefore, and the
// fields after it are written relative to that sign.
func addVerboseIntPart(buf *bytes.Buffer, value int64, units string, isZero, isBefore *bool) {
	if value == 0 {
		return
	}
	if *isZero {
		*isBefore = value < 0
		value = abs(value)
	} else if *isBefore {
		value = -value
	}
	buf.WriteByte(' ')
	writeInt(buf, value)
	buf.WriteByte(' ')
	buf.WriteString(units)
	if value != 1 {
		buf.WriteByte('s')
	}
	*isZero = false
}

// addISO8601IntPart writes one field of the iso_8601 style.
func addISO8601IntPart(buf *bytes.Buffer, value int64, units byte) {
	if value == 0 {
		return
	}
	writeInt(buf, value)
	buf.WriteByte(units)
}

// appendSeconds writes the magnitude of the seconds and, if there are any, the fractional seconds with their trailing
// zeros removed. fillZeros pads the whole seconds to two digits.
func appendSeconds(buf *bytes.Buffer, sec, fsec int64, fillZeros bool) {
	if fillZeros {
		writeZeroPadded(buf, abs(sec))
	} else {
		writeInt(buf, abs(sec))
	}
	if fsec == 0 {
		return
	}
	var digits [6]byte
	value := abs(fsec)
	end := 0
	for i := len(digits) - 1; i >= 0; i-- {
		digits[i] = byte('0' + value%10)
		if end == 0 && value%10 != 0 {
			end = i + 1
		}
		value /= 10
	}
	buf.WriteByte('.')
	buf.Write(digits[:end])
}

func writeInt(buf *bytes.Buffer, value int64) {
	var scratch [20]byte
	buf.Write(strconv.AppendInt(scratch[:0], value, 10))
}

// writeZeroPadded writes a non-negative value with at least two digits.
func writeZeroPadded(buf *bytes.Buffer, value int64) {
	if value < 10 {
		buf.WriteByte('0')
	}
	writeInt(buf, value)
}

func abs(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}
