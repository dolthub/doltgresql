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
	"context"
	"testing"
	"time"

	"github.com/dolthub/dolt/go/libraries/doltcore/sqle"
	"github.com/dolthub/dolt/go/libraries/doltcore/sqle/dsess"
	"github.com/dolthub/go-mysql-server/sql"
	"github.com/stretchr/testify/require"

	"github.com/dolthub/doltgresql/core"
	"github.com/dolthub/doltgresql/postgres/parser/duration"
	"github.com/dolthub/doltgresql/postgres/parser/pgdate"
	"github.com/dolthub/doltgresql/server/config"
	"github.com/dolthub/doltgresql/server/settings"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// outputConfigTest drives a session's settings through each path that can change them, checking the session's
// OutputConfig after each change.
type outputConfigTest struct {
	t         *testing.T
	ctx       *sql.Context
	lifecycle dsess.DoltgresTransactionLifecycle
}

func newOutputConfigTest(t *testing.T) *outputConfigTest {
	vars := sqle.NewEngineVariables()
	config.InitWithRegistry(vars.System)
	sess := &dsess.DoltSession{Session: sql.NewBaseSessionWithVariables(vars)}
	ctx := sql.NewContextWithVariables(context.Background(), vars, sql.WithSession(sess))
	test := &outputConfigTest{t: t, ctx: ctx}
	// The defaults depend on the machine (TimeZone) and on how the tests are run, so the test starts from known values.
	test.set("TimeZone", "UTC", false)
	test.set("DateStyle", "ISO, MDY", false)
	test.set("IntervalStyle", "postgres", false)
	test.set("xmloption", "content", false)
	test.set("search_path", "\"$user\", public", false)
	test.lifecycle = sess.DoltgresSessObj.(dsess.DoltgresTransactionLifecycle)
	return test
}

// config returns the session's OutputConfig.
func (o *outputConfigTest) config() *core.OutputConfig {
	o.t.Helper()
	cfg, err := core.GetOutputConfig(o.ctx)
	require.NoError(o.t, err)
	return cfg
}

// set runs the equivalent of SET or SET LOCAL.
func (o *outputConfigTest) set(name, value string, local bool) {
	o.t.Helper()
	require.NoError(o.t, settings.Set(o.ctx, name, value, false, local))
}

// reset runs the equivalent of RESET.
func (o *outputConfigTest) reset(name string) {
	o.t.Helper()
	require.NoError(o.t, settings.Set(o.ctx, name, nil, true, false))
}

// resetAll runs the equivalent of RESET ALL, which is the same loop node.ResetSettings runs.
func (o *outputConfigTest) resetAll() {
	o.t.Helper()
	names, err := core.SettingNames(o.ctx)
	require.NoError(o.t, err)
	for _, name := range names {
		require.NoError(o.t, settings.Set(o.ctx, name, nil, true, false))
	}
}

// setConfig calls set_config(name, value, isLocal).
func (o *outputConfigTest) setConfig(name, value string, isLocal bool) {
	o.t.Helper()
	_, err := set_config_text_text_boolean.Callable(o.ctx, [4]*pgtypes.DoltgresType{}, name, value, isLocal)
	require.NoError(o.t, err)
}

// timeZone returns the name of the location in the session's OutputConfig.
func (o *outputConfigTest) timeZone() string {
	o.t.Helper()
	loc, err := o.config().Location()
	require.NoError(o.t, err)
	return loc.String()
}

func TestOutputConfigIsCachedAndImmutable(t *testing.T) {
	o := newOutputConfigTest(t)
	first := o.config()
	require.Same(t, first, o.config(), "the config is built once and reused")
	require.Equal(t, "UTC", o.timeZone())

	// A change to an unrelated setting keeps the config.
	o.set("application_name", "output config test", false)
	o.set("app.custom", "value", false)
	require.Same(t, first, o.config())

	// A change to a setting the config is built from replaces it, and leaves the earlier one as it was.
	o.set("TimeZone", "America/New_York", false)
	second := o.config()
	require.NotSame(t, first, second)
	require.Equal(t, "America/New_York", o.timeZone())
	loc, err := first.Location()
	require.NoError(t, err)
	require.Equal(t, "UTC", loc.String())

	// The same goes for each of the other settings.
	o.set("DateStyle", "German, DMY", false)
	require.Equal(t, DateStyleGerman, o.config().DateStyle())
	require.Equal(t, [3]pgdate.ParseMode{pgdate.ParseModeDMY, pgdate.ParseModeMDY, pgdate.ParseModeYMD}, o.config().DateInputOrder())
	require.Equal(t, DateStyleISO, second.DateStyle())

	o.set("IntervalStyle", "iso_8601", false)
	require.Equal(t, duration.IntervalStyleISO8601, o.config().IntervalStyle())
	require.Equal(t, duration.IntervalStylePostgres, second.IntervalStyle())

	o.set("xmloption", "document", false)
	document, err := o.config().XmlOptionIsDocument()
	require.NoError(t, err)
	require.True(t, document)

	o.set("search_path", "myschema", false)
	onPath, err := o.config().SchemaOnSearchPath("public", nil)
	require.NoError(t, err)
	require.False(t, onPath)
	onPath, err = o.config().SchemaOnSearchPath("MySchema", nil)
	require.NoError(t, err)
	require.True(t, onPath)
	onPath, err = second.SchemaOnSearchPath("public", nil)
	require.NoError(t, err)
	require.True(t, onPath)
}

func TestOutputConfigTimeZones(t *testing.T) {
	o := newOutputConfigTest(t)
	// A named zone keeps the location rather than a fixed offset, since the offset depends on the instant.
	o.set("TimeZone", "America/Los_Angeles", false)
	loc, err := o.config().Location()
	require.NoError(t, err)
	_, winter := time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC).In(loc).Zone()
	_, summer := time.Date(2024, 7, 15, 12, 0, 0, 0, time.UTC).In(loc).Zone()
	require.Equal(t, -8*3600, winter)
	require.Equal(t, -7*3600, summer)

	// A numeric TimeZone is a POSIX-style offset, which is west of Greenwich when positive.
	for value, offset := range map[string]int{"utc": 0, "+05:30": -(5*3600 + 30*60), "-03": 3 * 3600} {
		o.set("TimeZone", value, false)
		loc, err = o.config().Location()
		require.NoError(t, err, value)
		_, got := time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC).In(loc).Zone()
		require.Equal(t, offset, got, value)
	}
}

func TestOutputConfigSetLocal(t *testing.T) {
	o := newOutputConfigTest(t)
	o.set("TimeZone", "America/New_York", false)

	// SET LOCAL outside a transaction has no effect.
	before := o.config()
	o.set("TimeZone", "Asia/Tokyo", true)
	require.Same(t, before, o.config())
	require.Equal(t, "America/New_York", o.timeZone())

	// SET LOCAL lasts until COMMIT.
	o.lifecycle.DoltgresTransactionStarted()
	o.set("TimeZone", "Asia/Tokyo", true)
	o.set("IntervalStyle", "sql_standard", true)
	require.Equal(t, "Asia/Tokyo", o.timeZone())
	require.Equal(t, duration.IntervalStyleSQLStandard, o.config().IntervalStyle())
	o.lifecycle.DoltgresTransactionCommitted()
	require.Equal(t, "America/New_York", o.timeZone())
	require.Equal(t, duration.IntervalStylePostgres, o.config().IntervalStyle())

	// SET LOCAL lasts until ROLLBACK.
	o.lifecycle.DoltgresTransactionStarted()
	o.set("DateStyle", "SQL, DMY", true)
	require.Equal(t, DateStyleSQL, o.config().DateStyle())
	o.lifecycle.DoltgresTransactionRolledBack()
	require.Equal(t, DateStyleISO, o.config().DateStyle())

	// A SET in a transaction survives COMMIT, but not ROLLBACK.
	o.lifecycle.DoltgresTransactionStarted()
	o.set("TimeZone", "Europe/Paris", false)
	o.lifecycle.DoltgresTransactionCommitted()
	require.Equal(t, "Europe/Paris", o.timeZone())
	o.lifecycle.DoltgresTransactionStarted()
	o.set("TimeZone", "Europe/Berlin", false)
	require.Equal(t, "Europe/Berlin", o.timeZone())
	o.lifecycle.DoltgresTransactionRolledBack()
	require.Equal(t, "Europe/Paris", o.timeZone())
}

func TestOutputConfigKeptAcrossTransactionsWithoutChanges(t *testing.T) {
	o := newOutputConfigTest(t)
	// Every statement runs in a transaction, and each one ends by restoring the journaled settings. That must not
	// discard the config unless a setting it is built from has a different value afterward.
	before := o.config()
	o.lifecycle.DoltgresTransactionStarted()
	o.set("application_name", "changed", true)
	o.lifecycle.DoltgresTransactionCommitted()
	o.lifecycle.DoltgresTransactionStarted()
	o.lifecycle.DoltgresTransactionRolledBack()
	require.Same(t, before, o.config())

	// A LOCAL change that is set back within the transaction leaves the same values, though the config was rebuilt
	// in the meantime.
	o.lifecycle.DoltgresTransactionStarted()
	o.set("TimeZone", "Asia/Tokyo", true)
	o.set("TimeZone", "UTC", true)
	during := o.config()
	o.lifecycle.DoltgresTransactionCommitted()
	require.Same(t, during, o.config())
	require.Equal(t, "UTC", o.timeZone())
}

func TestOutputConfigSetConfig(t *testing.T) {
	o := newOutputConfigTest(t)
	o.setConfig("TimeZone", "Australia/Sydney", false)
	require.Equal(t, "Australia/Sydney", o.timeZone())

	o.lifecycle.DoltgresTransactionStarted()
	o.setConfig("TimeZone", "Pacific/Auckland", true)
	o.setConfig("DateStyle", "Postgres, YMD", true)
	require.Equal(t, "Pacific/Auckland", o.timeZone())
	require.Equal(t, DateStylePostgres, o.config().DateStyle())
	o.lifecycle.DoltgresTransactionCommitted()
	require.Equal(t, "Australia/Sydney", o.timeZone())
	require.Equal(t, DateStyleISO, o.config().DateStyle())

	o.lifecycle.DoltgresTransactionStarted()
	o.setConfig("TimeZone", "Pacific/Auckland", false)
	o.lifecycle.DoltgresTransactionRolledBack()
	require.Equal(t, "Australia/Sydney", o.timeZone())
}

func TestOutputConfigReset(t *testing.T) {
	o := newOutputConfigTest(t)
	defaultDateStyle, err := settings.ResetValue(o.ctx, "datestyle", true)
	require.NoError(t, err)
	require.Equal(t, "ISO, MDY", defaultDateStyle)

	o.set("DateStyle", "German", false)
	require.Equal(t, DateStyleGerman, o.config().DateStyle())
	o.reset("DateStyle")
	require.Equal(t, DateStyleISO, o.config().DateStyle())

	o.set("DateStyle", "SQL", false)
	o.set("IntervalStyle", "postgres_verbose", false)
	o.set("xmloption", "document", false)
	o.resetAll()
	require.Equal(t, DateStyleISO, o.config().DateStyle())
	require.Equal(t, duration.IntervalStylePostgres, o.config().IntervalStyle())
	document, err := o.config().XmlOptionIsDocument()
	require.NoError(t, err)
	require.False(t, document)
}

func TestOutputConfigRollbackToSavepoint(t *testing.T) {
	o := newOutputConfigTest(t)
	o.lifecycle.DoltgresTransactionStarted()
	o.set("TimeZone", "Asia/Kolkata", false)
	o.lifecycle.DoltgresSavepointCreated("sp")
	o.set("TimeZone", "Asia/Tokyo", false)
	o.set("IntervalStyle", "iso_8601", true)
	require.Equal(t, "Asia/Tokyo", o.timeZone())
	o.lifecycle.DoltgresSavepointRolledBack("sp")
	require.Equal(t, "Asia/Kolkata", o.timeZone())
	require.Equal(t, duration.IntervalStylePostgres, o.config().IntervalStyle())

	// The savepoint is kept after a rollback to it, so it can be rolled back to again.
	o.set("TimeZone", "Europe/London", true)
	require.Equal(t, "Europe/London", o.timeZone())
	o.lifecycle.DoltgresSavepointRolledBack("sp")
	require.Equal(t, "Asia/Kolkata", o.timeZone())
	o.lifecycle.DoltgresTransactionCommitted()
	require.Equal(t, "Asia/Kolkata", o.timeZone())
}

func TestOutputConfigSearchPathUser(t *testing.T) {
	o := newOutputConfigTest(t)
	user := "alice"
	currentUser := func() string { return user }
	onPath, err := o.config().SchemaOnSearchPath("alice", currentUser)
	require.NoError(t, err)
	require.True(t, onPath)
	onPath, err = o.config().SchemaOnSearchPath("pg_catalog", currentUser)
	require.NoError(t, err)
	require.True(t, onPath)
	// "$user" is resolved when it is used, since the role can change without the setting changing.
	user = "bob"
	onPath, err = o.config().SchemaOnSearchPath("alice", currentUser)
	require.NoError(t, err)
	require.False(t, onPath)
	onPath, err = o.config().SchemaOnSearchPath("$user", currentUser)
	require.NoError(t, err)
	require.False(t, onPath)
}

func TestOutputConfigWithoutContext(t *testing.T) {
	loc, err := GetServerLocation(nil)
	require.NoError(t, err)
	require.Same(t, time.Local, loc)
	require.Equal(t, DateStyleISO, getDateStyleOutputFormat(nil))
	require.Equal(t, [3]pgdate.ParseMode{pgdate.ParseModeMDY, pgdate.ParseModeDMY, pgdate.ParseModeYMD}, getDateStyleInputFormat(nil))
}
