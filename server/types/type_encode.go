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
	"github.com/dolthub/go-mysql-server/sql"

	"github.com/dolthub/doltgresql/core/id"
)

// typesWrittenWithoutSession are the built-in types whose output functions read nothing from the session but the
// OutputConfig (for date, timestamp, timestamptz, interval and xml), and whose send functions read nothing from the
// session at all, so their values can be written in text or binary on a goroutine other than the session's.
var typesWrittenWithoutSession = map[id.Type]struct{}{
	Bool.ID:         {},
	Int16.ID:        {},
	Int32.ID:        {},
	Int64.ID:        {},
	Oid.ID:          {},
	Xid.ID:          {},
	Cid.ID:          {},
	Tid.ID:          {},
	Float32.ID:      {},
	Float64.ID:      {},
	Numeric.ID:      {},
	Text.ID:         {},
	VarChar.ID:      {},
	BpChar.ID:       {},
	Name.ID:         {},
	InternalChar.ID: {},
	Bytea.ID:        {},
	Uuid.ID:         {},
	Inet.ID:         {},
	Bit.ID:          {},
	VarBit.ID:       {},
	Json.ID:         {},
	JsonB.ID:        {},
	Xml.ID:          {},
	Time.ID:         {},
	TimeTZ.ID:       {},
	Date.ID:         {},
	Timestamp.ID:    {},
	TimestampTZ.ID:  {},
	Interval.ID:     {},
	Regtype.ID:      {},
	Regnamespace.ID: {},
	Regrole.ID:      {},
	Unknown.ID:      {},
}

// EncodesWithoutSession returns whether values of this type can be written as text (with SQL) or in binary (with
// CallSend) on a goroutine other than the session's, given a context whose session only answers core.GetOutputConfig,
// once WarmOutput or WarmSend has run on the session's goroutine. Only the built-in types in typesWrittenWithoutSession can, along with domains over them. Every
// other type, such as regclass and regproc (whose output reads the catalog), arrays, records, enums, and extension
// and user-defined types (whose output functions are found through the session), can't.
func (t *DoltgresType) EncodesWithoutSession() bool {
	// A domain may be over another domain, so this follows base types a few levels deep.
	for depth := 0; t != nil && depth < 8; depth++ {
		if t.TypType != TypeType_Domain {
			_, ok := typesWrittenWithoutSession[t.ID]
			return ok
		}
		t = t.BaseTypeType
	}
	return false
}

// WarmOutput resolves and caches this type's output function, which may use the session, so that writing a value as
// text doesn't need to.
func (t *DoltgresType) WarmOutput(ctx *sql.Context) {
	if t.TypType == TypeType_Domain && t.BaseTypeType != nil {
		t.BaseTypeType.WarmOutput(ctx)
		return
	}
	t.getOrResolveOutFunc(ctx)
}

// WarmSend resolves and caches this type's send function, and the output function it may call, both of which may use
// the session, so that sending a value in binary doesn't need to. It only caches for types that EncodesWithoutSession
// allows.
func (t *DoltgresType) WarmSend(ctx *sql.Context) {
	if t.TypType == TypeType_Domain && t.BaseTypeType != nil {
		t.BaseTypeType.WarmSend(ctx)
		return
	}
	if !t.EncodesWithoutSession() {
		return
	}
	send := t.getOrResolveSendFunc(ctx)
	// Some send functions (such as varcharsend and jsonb_send) write the value with the output function of the type
	// they were resolved with.
	if resolved := send.ResolvedTypes(); len(resolved) > 0 && resolved[0] != nil && resolved[0].EncodesWithoutSession() {
		resolved[0].WarmOutput(ctx)
	}
}
