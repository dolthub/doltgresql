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

package pgcatalog

import (
	"io"
	"slices"

	"github.com/cockroachdb/errors"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/lib/pq/oid"

	"github.com/dolthub/doltgresql/core/id"
	partypes "github.com/dolthub/doltgresql/postgres/parser/types"
	"github.com/dolthub/doltgresql/server/extensions"
	"github.com/dolthub/doltgresql/server/tables"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// PgOpclassName is a constant to the pg_opclass name.
const PgOpclassName = "pg_opclass"

// InitPgOpclass handles registration of the pg_opclass handler.
func InitPgOpclass() {
	tables.AddHandler(PgCatalogName, PgOpclassName, PgOpclassHandler{})
}

// PgOpclassHandler is the handler for the pg_opclass table.
type PgOpclassHandler struct{}

var _ tables.Handler = PgOpclassHandler{}
var _ tables.IndexedTableHandler = PgOpclassHandler{}

// Name implements the interface tables.Handler.
func (p PgOpclassHandler) Name() string {
	return PgOpclassName
}

// RowIter implements the interface tables.Handler.
func (p PgOpclassHandler) RowIter(ctx *sql.Context, partition sql.Partition) (sql.RowIter, error) {
	if idxPart, ok := partition.(inMemIndexPartition); ok {
		return oidIndexScanIter(ctx, p, idxPart)
	}
	// Use cached data from this process if it exists
	pgCatalogCache, err := getPgCatalogCache(ctx)
	if err != nil {
		return nil, err
	}

	if pgCatalogCache.extensions == nil {
		err = cachePgExtensions(ctx, pgCatalogCache)
		if err != nil {
			return nil, err
		}
	}

	classes := defaultOperatorClasses
	for _, ext := range pgCatalogCache.extensions {
		declaration, err := extensions.Get(ext.ExtName.Name())
		if err != nil {
			return nil, err
		}
		schemaName := ext.Namespace.SchemaName()
		for _, opclass := range declaration.OperatorClasses {
			// Classes over a built-in type (e.g. pgvector's bit classes) reference the pg_catalog type.
			inputTypeID := id.NewType(schemaName, opclass.Type)
			if builtin, ok := pgtypes.IDToBuiltInDoltgresType[id.NewType("pg_catalog", opclass.Type)]; ok {
				inputTypeID = builtin.ID
			}
			for _, am := range opclass.AccessMethods {
				classes = append(classes, operatorClass{
					am:          am,
					name:        opclass.Name,
					familyName:  opclass.Name,
					inputTypeID: inputTypeID.AsId(),
					namespace:   schemaName,
					isDefault:   slices.Contains(opclass.DefaultFor, am),
				})
			}
		}
	}

	return &pgOpclassRowIter{
		classes: classes,
		idx:     0,
	}, nil
}

// Indexes implements the interface tables.IndexedTableHandler.
func (p PgOpclassHandler) Indexes() ([]sql.Index, error) {
	return []sql.Index{newOidIndex(PgOpclassName)}, nil
}

// LookupPartitions implements the interface tables.IndexedTableHandler.
func (p PgOpclassHandler) LookupPartitions(ctx *sql.Context, lookup sql.IndexLookup) (sql.PartitionIter, error) {
	return lookupOidIndexPartitions(lookup)
}

// PkSchema implements the interface tables.Handler.
func (p PgOpclassHandler) PkSchema() sql.PrimaryKeySchema {
	return sql.PrimaryKeySchema{
		Schema:     pgOpclassSchema,
		PkOrdinals: nil,
	}
}

// pgOpclassSchema is the schema for pg_opclass.
var pgOpclassSchema = sql.Schema{
	{Name: "oid", Type: pgtypes.Oid, Default: nil, Nullable: false, Source: PgOpclassName},
	{Name: "opcmethod", Type: pgtypes.Oid, Default: nil, Nullable: false, Source: PgOpclassName},
	{Name: "opcname", Type: pgtypes.Name, Default: nil, Nullable: false, Source: PgOpclassName},
	{Name: "opcnamespace", Type: pgtypes.Oid, Default: nil, Nullable: false, Source: PgOpclassName},
	{Name: "opcowner", Type: pgtypes.Oid, Default: nil, Nullable: false, Source: PgOpclassName},
	{Name: "opcfamily", Type: pgtypes.Oid, Default: nil, Nullable: false, Source: PgOpclassName},
	{Name: "opcintype", Type: pgtypes.Oid, Default: nil, Nullable: false, Source: PgOpclassName},
	{Name: "opcdefault", Type: pgtypes.Bool, Default: nil, Nullable: false, Source: PgOpclassName},
	{Name: "opckeytype", Type: pgtypes.Oid, Default: nil, Nullable: false, Source: PgOpclassName},
}

// operatorClass describes an operator class.
type operatorClass struct {
	am         string
	name       string
	familyName string // the operator family this class belongs to, within the same access method
	inputType  *pgtypes.DoltgresType
	// inputTypeID is the input type of an extension-declared class whose type is not built in
	inputTypeID id.Id
	// namespace is the schema of an extension-declared class
	namespace string
	isDefault bool
}

// oid returns the ID of this operator class. The built-in classes' OIDs are registered in
// core/id/cache_operator_class_defaults.go.
func (c operatorClass) oid() id.Id {
	return id.NewId(id.Section_OperatorClass, c.am, c.name)
}

// acceptsType returns whether a column of `t` may use this built-in class, which Postgres allows when the column type is
// the input type or is binary coercible to it, as text and varchar are to each other and to bpchar.
func (c operatorClass) acceptsType(t *pgtypes.DoltgresType) bool {
	if c.inputType.ID == t.ID {
		return true
	}
	switch t.ID {
	case pgtypes.Text.ID, pgtypes.VarChar.ID:
		return c.inputType.ID == pgtypes.Text.ID || c.inputType.ID == pgtypes.BpChar.ID
	}
	return false
}

// btreeOperatorClass returns the built-in btree operator class with the given name.
func btreeOperatorClass(name string) (operatorClass, bool) {
	for _, class := range defaultOperatorClasses {
		if class.am == "btree" && class.name == name {
			return class, true
		}
	}
	return operatorClass{}, false
}

// defaultBtreeOperatorClass returns the default btree operator class for columns of `t`, which for varchar is the
// default class of text. The returned bool is false when `t` has no default btree class.
func defaultBtreeOperatorClass(t *pgtypes.DoltgresType) (operatorClass, bool) {
	typeID := t.ID
	if typeID == pgtypes.VarChar.ID {
		typeID = pgtypes.Text.ID
	}
	for _, class := range defaultOperatorClasses {
		if class.am == "btree" && class.isDefault && class.inputType.ID == typeID {
			return class, true
		}
	}
	return operatorClass{}, false
}

// ValidateBtreeOperatorClass returns an error unless `name` is a built-in btree operator class that accepts columns of
// `colType`, and reports whether it is the default class for that type so that callers may omit it.
func ValidateBtreeOperatorClass(name string, colType sql.Type) (isDefault bool, err error) {
	class, ok := btreeOperatorClass(name)
	if !ok {
		return false, errors.Errorf(`operator class "%s" does not exist for access method "btree"`, name)
	}
	dgType, ok := colType.(*pgtypes.DoltgresType)
	if !ok {
		return false, nil
	}
	if !class.acceptsType(dgType) {
		typeName := dgType.String()
		if t, ok := partypes.OidToType[oid.Oid(id.Cache().ToOID(dgType.ID.AsId()))]; ok {
			typeName = t.SQLStandardName()
		}
		return false, errors.Errorf(`operator class "%s" does not accept data type %s`, name, typeName)
	}
	defaultClass, ok := defaultBtreeOperatorClass(dgType)
	return ok && defaultClass.name == class.name, nil
}

// defaultOperatorClasses is the list of built-in operator classes available in Postgres for the access methods and
// types that Doltgres supports. Unlike operator families, Postgres assigns most operator class OIDs dynamically during
// initdb, so Doltgres assigns its own fixed OIDs (registered in core/id/cache_operator_class_defaults.go).
// TODO: Postgres defines more operator classes (gin, gist, brin, spgist, and additional types); add them as the
// related types and access methods gain support.
var defaultOperatorClasses = []operatorClass{
	{am: "btree", name: "array_ops", familyName: "array_ops", inputType: pgtypes.AnyArray, isDefault: true},
	{am: "btree", name: "bit_ops", familyName: "bit_ops", inputType: pgtypes.Bit, isDefault: true},
	{am: "btree", name: "bool_ops", familyName: "bool_ops", inputType: pgtypes.Bool, isDefault: true},
	{am: "btree", name: "bpchar_ops", familyName: "bpchar_ops", inputType: pgtypes.BpChar, isDefault: true},
	{am: "btree", name: "bpchar_pattern_ops", familyName: "bpchar_pattern_ops", inputType: pgtypes.BpChar, isDefault: false},
	{am: "btree", name: "bytea_ops", familyName: "bytea_ops", inputType: pgtypes.Bytea, isDefault: true},
	{am: "btree", name: "char_ops", familyName: "char_ops", inputType: pgtypes.InternalChar, isDefault: true},
	{am: "btree", name: "date_ops", familyName: "datetime_ops", inputType: pgtypes.Date, isDefault: true},
	{am: "btree", name: "float4_ops", familyName: "float_ops", inputType: pgtypes.Float32, isDefault: true},
	{am: "btree", name: "float8_ops", familyName: "float_ops", inputType: pgtypes.Float64, isDefault: true},
	{am: "btree", name: "inet_ops", familyName: "network_ops", inputType: pgtypes.Inet, isDefault: true},
	{am: "btree", name: "int2_ops", familyName: "integer_ops", inputType: pgtypes.Int16, isDefault: true},
	{am: "btree", name: "int4_ops", familyName: "integer_ops", inputType: pgtypes.Int32, isDefault: true},
	{am: "btree", name: "int8_ops", familyName: "integer_ops", inputType: pgtypes.Int64, isDefault: true},
	{am: "btree", name: "interval_ops", familyName: "interval_ops", inputType: pgtypes.Interval, isDefault: true},
	{am: "btree", name: "jsonb_ops", familyName: "jsonb_ops", inputType: pgtypes.JsonB, isDefault: true},
	{am: "btree", name: "name_ops", familyName: "text_ops", inputType: pgtypes.Name, isDefault: true},
	{am: "btree", name: "numeric_ops", familyName: "numeric_ops", inputType: pgtypes.Numeric, isDefault: true},
	{am: "btree", name: "oid_ops", familyName: "oid_ops", inputType: pgtypes.Oid, isDefault: true},
	{am: "btree", name: "record_ops", familyName: "record_ops", inputType: pgtypes.Record, isDefault: true},
	{am: "btree", name: "text_ops", familyName: "text_ops", inputType: pgtypes.Text, isDefault: true},
	{am: "btree", name: "text_pattern_ops", familyName: "text_pattern_ops", inputType: pgtypes.Text, isDefault: false},
	{am: "btree", name: "time_ops", familyName: "time_ops", inputType: pgtypes.Time, isDefault: true},
	{am: "btree", name: "timestamp_ops", familyName: "datetime_ops", inputType: pgtypes.Timestamp, isDefault: true},
	{am: "btree", name: "timestamptz_ops", familyName: "datetime_ops", inputType: pgtypes.TimestampTZ, isDefault: true},
	{am: "btree", name: "timetz_ops", familyName: "timetz_ops", inputType: pgtypes.TimeTZ, isDefault: true},
	{am: "btree", name: "uuid_ops", familyName: "uuid_ops", inputType: pgtypes.Uuid, isDefault: true},
	{am: "btree", name: "varbit_ops", familyName: "varbit_ops", inputType: pgtypes.VarBit, isDefault: true},
	// varchar_ops operates on text, matching Postgres (varchar has no operators of its own)
	{am: "btree", name: "varchar_ops", familyName: "text_ops", inputType: pgtypes.Text, isDefault: false},
	{am: "btree", name: "varchar_pattern_ops", familyName: "text_pattern_ops", inputType: pgtypes.Text, isDefault: false},
	{am: "hash", name: "bool_ops", familyName: "bool_ops", inputType: pgtypes.Bool, isDefault: true},
	{am: "hash", name: "bpchar_ops", familyName: "bpchar_ops", inputType: pgtypes.BpChar, isDefault: true},
	{am: "hash", name: "bytea_ops", familyName: "bytea_ops", inputType: pgtypes.Bytea, isDefault: true},
	{am: "hash", name: "char_ops", familyName: "char_ops", inputType: pgtypes.InternalChar, isDefault: true},
	{am: "hash", name: "date_ops", familyName: "datetime_ops", inputType: pgtypes.Date, isDefault: true},
	{am: "hash", name: "float4_ops", familyName: "float_ops", inputType: pgtypes.Float32, isDefault: true},
	{am: "hash", name: "float8_ops", familyName: "float_ops", inputType: pgtypes.Float64, isDefault: true},
	{am: "hash", name: "inet_ops", familyName: "network_ops", inputType: pgtypes.Inet, isDefault: true},
	{am: "hash", name: "int2_ops", familyName: "integer_ops", inputType: pgtypes.Int16, isDefault: true},
	{am: "hash", name: "int4_ops", familyName: "integer_ops", inputType: pgtypes.Int32, isDefault: true},
	{am: "hash", name: "int8_ops", familyName: "integer_ops", inputType: pgtypes.Int64, isDefault: true},
	{am: "hash", name: "jsonb_ops", familyName: "jsonb_ops", inputType: pgtypes.JsonB, isDefault: true},
	{am: "hash", name: "numeric_ops", familyName: "numeric_ops", inputType: pgtypes.Numeric, isDefault: true},
	{am: "hash", name: "oid_ops", familyName: "oid_ops", inputType: pgtypes.Oid, isDefault: true},
	{am: "hash", name: "text_ops", familyName: "text_ops", inputType: pgtypes.Text, isDefault: true},
	{am: "hash", name: "text_pattern_ops", familyName: "text_pattern_ops", inputType: pgtypes.Text, isDefault: false},
	{am: "hash", name: "timestamp_ops", familyName: "datetime_ops", inputType: pgtypes.Timestamp, isDefault: true},
	{am: "hash", name: "timestamptz_ops", familyName: "datetime_ops", inputType: pgtypes.TimestampTZ, isDefault: true},
	{am: "hash", name: "uuid_ops", familyName: "uuid_ops", inputType: pgtypes.Uuid, isDefault: true},
	// varchar_ops operates on text, matching Postgres (varchar has no operators of its own)
	{am: "hash", name: "varchar_ops", familyName: "text_ops", inputType: pgtypes.Text, isDefault: false},
	{am: "hash", name: "varchar_pattern_ops", familyName: "text_pattern_ops", inputType: pgtypes.Text, isDefault: false},
	{am: "hash", name: "bpchar_pattern_ops", familyName: "bpchar_pattern_ops", inputType: pgtypes.BpChar, isDefault: false},
}

// pgOpclassRowIter is the sql.RowIter for the pg_opclass table.
type pgOpclassRowIter struct {
	classes []operatorClass
	idx     int
}

var _ sql.RowIter = (*pgOpclassRowIter)(nil)

// Next implements the interface sql.RowIter.
func (iter *pgOpclassRowIter) Next(ctx *sql.Context) (sql.Row, error) {
	if iter.idx >= len(iter.classes) {
		return nil, io.EOF
	}
	iter.idx++
	class := iter.classes[iter.idx-1]

	namespace := class.namespace
	if namespace == "" {
		namespace = "pg_catalog"
	}
	inputTypeID := class.inputTypeID
	if class.inputType != nil {
		inputTypeID = class.inputType.ID.AsId()
	}
	return sql.Row{
		class.oid(),                         // oid
		id.NewAccessMethod(class.am).AsId(), // opcmethod
		class.name,                          // opcname
		id.NewNamespace(namespace).AsId(),   // opcnamespace
		bootstrapOwnerOid(),                 // opcowner (TODO: object ownership is not tracked)
		operatorFamily{am: class.am, name: class.familyName}.oid(), // opcfamily
		inputTypeID,     // opcintype
		class.isDefault, // opcdefault
		id.Null,         // opckeytype
	}, nil
}

// Close implements the interface sql.RowIter.
func (iter *pgOpclassRowIter) Close(ctx *sql.Context) error {
	return nil
}
