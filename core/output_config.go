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

package core

import (
	"strings"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/dolthub/dolt/go/libraries/doltcore/sqle/resolve"
	"github.com/dolthub/go-mysql-server/sql"

	"github.com/dolthub/doltgresql/postgres/parser/duration"
	"github.com/dolthub/doltgresql/postgres/parser/pgdate"
)

// Output styles named by the DateStyle parameter. https://www.postgresql.org/docs/15/datatype-datetime.html
const (
	DateStyleISO      = "ISO"
	DateStyleSQL      = "SQL"
	DateStylePostgres = "Postgres"
	DateStyleGerman   = "German"
)

// outputConfigSettings are the parameters an OutputConfig is built from. A change to any of them must invalidate the
// session's OutputConfig.
var outputConfigSettings = map[string]struct{}{
	"timezone":      {},
	"datestyle":     {},
	"intervalstyle": {},
	"xmloption":     {},
	"search_path":   {},
}

// OutputConfig is an immutable snapshot of the session settings that control how values are written as text: the
// parsed TimeZone, DateStyle, IntervalStyle, xmloption and search_path. The input functions that read the same
// settings (such as timestamptz_in and date_in) also use it.
//
// A session builds its OutputConfig the first time one is needed, and discards it whenever one of those settings
// changes, so a settings change produces a new OutputConfig rather than modifying the existing one. Code holding an
// OutputConfig may therefore keep using it, including from another goroutine, without seeing a later change. Every
// field is unexported and no method returns anything that could modify it, so it cannot change after it is built.
type OutputConfig struct {
	location          *time.Location
	locationErr       error
	dateStyle         string
	dateInputOrder    [3]pgdate.ParseMode
	intervalStyle     duration.IntervalStyle
	xmlOptionIsDoc    bool
	xmlOptionErr      error
	searchPath        []string
	searchPathHasUser bool
	searchPathErr     error
}

// defaultOutputConfig is used when there is no context to read settings from.
var defaultOutputConfig = &OutputConfig{
	location:       time.Local,
	dateStyle:      DateStyleISO,
	dateInputOrder: [3]pgdate.ParseMode{pgdate.ParseModeMDY, pgdate.ParseModeDMY, pgdate.ParseModeYMD},
	intervalStyle:  duration.IntervalStylePostgres,
}

// GetOutputConfig returns the session's OutputConfig, building it if the session doesn't have a current one. The
// returned value must not be modified.
func GetOutputConfig(ctx *sql.Context) (*OutputConfig, error) {
	if ctx == nil {
		return defaultOutputConfig, nil
	}
	if s, ok := ctx.Session.(OutputConfigSnapshot); ok {
		return s.OutputConfigSnapshot(), nil
	}
	cv, err := getContextValues(ctx)
	if err != nil {
		// A context without a Doltgres session (as used during setup and in some tests) has nowhere to keep the
		// config, so it is built for each use, from the session variables that the context does have.
		return buildOutputConfig(ctx), nil
	}
	if cv.outputConfig == nil {
		cv.outputConfig = buildOutputConfig(ctx)
	}
	return cv.outputConfig, nil
}

// OutputConfigSnapshot is implemented by the session of a context that encodes result rows on a goroutine other than
// the session's. It holds an OutputConfig that was read on the session's goroutine, which GetOutputConfig returns
// without touching any session.
type OutputConfigSnapshot interface {
	OutputConfigSnapshot() *OutputConfig
}

// invalidateOutputConfigFor discards the session's OutputConfig if the named setting is one it is built from.
func (cv *contextValues) invalidateOutputConfigFor(name string) {
	if _, ok := outputConfigSettings[name]; ok {
		cv.outputConfig = nil
	}
}

// buildOutputConfig reads the settings an OutputConfig is built from. A setting that cannot be read is handled as the
// function that used it did before OutputConfig existed: DateStyle and IntervalStyle fall back to their defaults, and
// TimeZone, xmloption and search_path report the error to whoever asks for them.
func buildOutputConfig(ctx *sql.Context) *OutputConfig {
	cfg := &OutputConfig{
		dateStyle:      DateStyleISO,
		dateInputOrder: defaultOutputConfig.dateInputOrder,
		intervalStyle:  duration.IntervalStylePostgres,
	}

	if val, err := ctx.GetSessionVariable(ctx, "timezone"); err != nil {
		cfg.locationErr = err
	} else if tz, ok := val.(string); !ok {
		cfg.locationErr = errors.Errorf("unexpected value for TimeZone: %v", val)
	} else {
		cfg.location, cfg.locationErr = LoadTimeZone(tz)
	}

	if val, err := ctx.GetSessionVariable(ctx, "datestyle"); err == nil {
		if ds, ok := val.(string); ok {
			cfg.dateStyle, cfg.dateInputOrder = parseDateStyle(ds)
		}
	}

	if val, err := ctx.GetSessionVariable(ctx, "intervalstyle"); err == nil {
		if is, ok := val.(string); ok {
			if style, ok := duration.ParseIntervalStyle(is); ok {
				cfg.intervalStyle = style
			}
		}
	}

	if val, err := ctx.GetSessionVariable(ctx, "xmloption"); err != nil {
		cfg.xmlOptionErr = err
	} else {
		cfg.xmlOptionIsDoc = val == "document"
	}

	if val, err := ctx.GetSessionVariable(ctx, "search_path"); err != nil {
		cfg.searchPathErr = err
	} else if sp, ok := val.(string); !ok {
		cfg.searchPathErr = errors.Errorf("unexpected value for search_path: %v", val)
	} else {
		cfg.searchPath = resolve.SplitSearchPath(sp)
		for _, schema := range cfg.searchPath {
			if schema == "$user" {
				cfg.searchPathHasUser = true
			}
		}
	}
	return cfg
}

// parseDateStyle returns the output style named by a DateStyle value, along with the order in which date input is
// tried, with the field order named by the value first.
func parseDateStyle(dateStyle string) (string, [3]pgdate.ParseMode) {
	values := strings.Split(strings.ReplaceAll(dateStyle, " ", ""), ",")
	style := DateStyleISO
	foundStyle := false
	order := pgdate.ParseModeYMD
	for _, value := range values {
		switch value {
		case DateStyleISO, DateStyleSQL, DateStylePostgres, DateStyleGerman:
			if !foundStyle {
				style = value
				foundStyle = true
			}
		case "MDY":
			order = pgdate.ParseModeMDY
		case "DMY":
			order = pgdate.ParseModeDMY
		case "YMD":
			order = pgdate.ParseModeYMD
		}
	}
	inputOrder := defaultOutputConfig.dateInputOrder
	for i, mode := range inputOrder {
		if mode == order {
			inputOrder[i] = inputOrder[0]
		}
	}
	inputOrder[0] = order
	return style, inputOrder
}

// LoadTimeZone returns the location named by a TimeZone value. This is an IANA zone name, a time zone abbreviation, or
// a fixed offset from UTC written in ISO 8601 form (where a positive offset is east of Greenwich).
func LoadTimeZone(tz string) (*time.Location, error) {
	loc, _, err := LoadTimeZoneWithKind(tz)
	return loc, err
}

// LoadTimeZoneWithKind is LoadTimeZone, but also returns whether the location is a fixed offset from UTC, as opposed to
// a zone whose offset depends on the instant (for daylight saving time, say).
func LoadTimeZoneWithKind(tz string) (*time.Location, bool, error) {
	if strings.ToLower(tz) == "utc" {
		tz = "UTC"
	}
	loc, err := time.LoadLocation(tz)
	if err == nil {
		return loc, false, nil
	}

	if abbr, tzid := pgdate.GetTimezoneIdentifier(tz); tzid != "" {
		loc, err = time.LoadLocation(tzid)
		if err == nil {
			return loc, false, nil
		}
	} else if abbr != "" {
		tz = abbr
	}

	var t time.Time
	if t, err = time.Parse("Z07", tz); err == nil {
	} else if t, err = time.Parse("Z07:00", tz); err == nil {
	} else if t, err = time.Parse("Z07:00:00", tz); err != nil {
		return nil, false, err
	}
	_, offsetSecs := t.Zone()
	return time.FixedZone("", -offsetSecs), true, nil
}

// Location returns the location named by the TimeZone setting.
func (c *OutputConfig) Location() (*time.Location, error) {
	return c.location, c.locationErr
}

// DateStyle returns the output style named by the DateStyle setting: one of DateStyleISO, DateStyleSQL,
// DateStylePostgres or DateStyleGerman.
func (c *OutputConfig) DateStyle() string {
	return c.dateStyle
}

// DateInputOrder returns the field orders to try when reading a date, starting with the one named by the DateStyle
// setting. The array is a copy.
func (c *OutputConfig) DateInputOrder() [3]pgdate.ParseMode {
	return c.dateInputOrder
}

// IntervalStyle returns the output style named by the IntervalStyle setting.
func (c *OutputConfig) IntervalStyle() duration.IntervalStyle {
	return c.intervalStyle
}

// XmlOptionIsDocument returns whether the xmloption setting is DOCUMENT, rather than CONTENT.
func (c *OutputConfig) XmlOptionIsDocument() (bool, error) {
	return c.xmlOptionIsDoc, c.xmlOptionErr
}

// SchemaOnSearchPath returns whether a relation in the named schema is written without its schema, because the schema
// is on the search_path. The pg_catalog schema is always implicitly on the path. Schema names on the path match
// without regard to case, as schema lookup does.
//
// currentUser supplies the role name the "$user" element stands for. It is only called when the path has that element
// and no other element matches, and it is not part of the snapshot, since a role can be renamed without any setting of
// this session changing.
func (c *OutputConfig) SchemaOnSearchPath(schema string, currentUser func() string) (bool, error) {
	if c.searchPathErr != nil {
		return false, c.searchPathErr
	}
	if schema == "pg_catalog" {
		return true, nil
	}
	for _, elem := range c.searchPath {
		if elem != "$user" && strings.EqualFold(elem, schema) {
			return true, nil
		}
	}
	if c.searchPathHasUser && currentUser != nil {
		if user := currentUser(); user != "" && strings.EqualFold(user, schema) {
			return true, nil
		}
	}
	return false, nil
}
