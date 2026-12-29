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

package tree

import (
	"strings"

	"golang.org/x/text/language"
)

// validateCollationLocale checks whether collation is a recognized PostgreSQL
// built-in collation name (such as "C", "POSIX", "default", "ucs_basic", or
// "C.UTF-8", optionally qualified with "pg_catalog.") or a valid BCP-47 locale
// tag (optionally carrying a UTF-8 encoding suffix such as ".UTF-8").
func validateCollationLocale(collation string) error {
	name := strings.TrimPrefix(collation, "pg_catalog.")
	switch name {
	case "C", "POSIX", "default", "ucs_basic", "C.UTF-8", "C.UTF8", "C.utf8":
		return nil
	}

	candidate := name
	if dot := strings.LastIndexByte(name, '.'); dot > 0 {
		encoding := strings.ToLower(name[dot+1:])
		if encoding == "utf-8" || encoding == "utf8" {
			candidate = name[:dot]
		}
	}

	_, err := language.Parse(candidate)
	return err
}
