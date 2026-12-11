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

package lex

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestQuoteIdent(t *testing.T) {
	for input, expected := range map[string]string{
		"abc":       `"abc"`,
		"MixedCase": `"MixedCase"`,
		`q"uote`:    `"q""uote"`,
		"":          `""`,
	} {
		require.Equal(t, expected, QuoteIdent(input), input)
	}
}

func TestQuoteIdentIfNeeded(t *testing.T) {
	for input, expected := range map[string]string{
		"abc":        "abc",
		"_a1$":       "_a1$",
		"MixedCase":  `"MixedCase"`,
		"w934.dot":   `"w934.dot"`,
		"select":     `"select"`,
		"1abc":       `"1abc"`,
		`q"uote`:     `"q""uote"`,
		"with space": `"with space"`,
		"":           `""`,
	} {
		require.Equal(t, expected, QuoteIdentIfNeeded(input), input)
	}
}

func TestUnquoteIdent(t *testing.T) {
	for input, expected := range map[string]struct {
		out    string
		quoted bool
	}{
		`"abc"`:     {"abc", true},
		`"Mixed"`:   {"Mixed", true},
		`"q""uote"`: {`q"uote`, true},
		`""`:        {"", true},
		"abc":       {"abc", false},
		`"abc`:      {`"abc`, false},
		`"`:         {`"`, false},
	} {
		out, quoted := UnquoteIdent(input)
		require.Equal(t, expected.out, out, input)
		require.Equal(t, expected.quoted, quoted, input)
	}
	for _, ident := range []string{"abc", "MixedCase", `q"uote`, "w934.dot", ""} {
		out, ok := UnquoteIdent(QuoteIdent(ident))
		require.True(t, ok)
		require.Equal(t, ident, out)
	}
}

func TestQuoteQualifiedIdentIfNeeded(t *testing.T) {
	require.Equal(t, "public.abc", QuoteQualifiedIdentIfNeeded("public", "abc"))
	require.Equal(t, `public."w934.dot"`, QuoteQualifiedIdentIfNeeded("public", "w934.dot"))
	require.Equal(t, `"MyTable"`, QuoteQualifiedIdentIfNeeded("", "MyTable"))
}

func TestSplitQualifiedIdent(t *testing.T) {
	for input, expected := range map[string][]string{
		"abc":                      {"abc"},
		"MySeq":                    {"MySeq"},
		"public.abc":               {"public", "abc"},
		`public."w934.dot"`:        {"public", "w934.dot"},
		`"New.Schema"."q.seq"`:     {"New.Schema", "q.seq"},
		`db."New.Schema"."q""seq"`: {"db", "New.Schema", `q"seq`},
		` "New.Schema" . "q.seq" `: {"New.Schema", "q.seq"},
		"my table.other name":      {"my table", "other name"},
	} {
		parts, err := SplitQualifiedIdent(input)
		require.NoError(t, err, input)
		require.Equal(t, expected, parts, input)
	}
	for _, input := range []string{"", `"abc`, `a."b"c`, `a"b`, "a..b", "a.", ".a", `"a"b`, `""`, `a.""`} {
		_, err := SplitQualifiedIdent(input)
		require.Error(t, err, input)
	}
}
