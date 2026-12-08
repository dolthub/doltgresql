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

package binary

import (
	"regexp"
	"strings"

	"github.com/dolthub/go-mysql-server/sql"

	"github.com/dolthub/doltgresql/postgres/parser/pgcode"
	"github.com/dolthub/doltgresql/postgres/parser/pgerror"
	"github.com/dolthub/doltgresql/server/functions/framework"
	pgtypes "github.com/dolthub/doltgresql/server/types"
)

// initLike registers LIKE (~~), ILIKE (~~*) and their negations (NOT LIKE / !~~, NOT ILIKE / !~~*). Plain LIKE
// expressions are evaluated by GMS, but quantified comparisons such as LIKE ANY(...) look up these functions.
func initLike() {
	framework.RegisterBinaryFunction(framework.Operator_BinaryLike, textlike)
	framework.RegisterBinaryFunction(framework.Operator_BinaryNotLike, textnlike)
	framework.RegisterBinaryFunction(framework.Operator_BinaryILike, texticlike)
	framework.RegisterBinaryFunction(framework.Operator_BinaryNotILike, texticnlike)
}

// textlike represents the PostgreSQL function of the same name, taking the same parameters.
var textlike = framework.Function2{
	Name:       "textlike",
	Return:     pgtypes.Bool,
	Parameters: [2]*pgtypes.DoltgresType{pgtypes.Text, pgtypes.Text},
	Strict:     true,
	Callable: func(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, left, right any) (any, error) {
		return like(ctx, left, right, false, false)
	},
}

// textnlike represents the PostgreSQL function of the same name, taking the same parameters.
var textnlike = framework.Function2{
	Name:       "textnlike",
	Return:     pgtypes.Bool,
	Parameters: [2]*pgtypes.DoltgresType{pgtypes.Text, pgtypes.Text},
	Strict:     true,
	Callable: func(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, left, right any) (any, error) {
		return like(ctx, left, right, false, true)
	},
}

// texticlike represents the PostgreSQL function of the same name, taking the same parameters.
var texticlike = framework.Function2{
	Name:       "texticlike",
	Return:     pgtypes.Bool,
	Parameters: [2]*pgtypes.DoltgresType{pgtypes.Text, pgtypes.Text},
	Strict:     true,
	Callable: func(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, left, right any) (any, error) {
		return like(ctx, left, right, true, false)
	},
}

// texticnlike represents the PostgreSQL function of the same name, taking the same parameters.
var texticnlike = framework.Function2{
	Name:       "texticnlike",
	Return:     pgtypes.Bool,
	Parameters: [2]*pgtypes.DoltgresType{pgtypes.Text, pgtypes.Text},
	Strict:     true,
	Callable: func(ctx *sql.Context, _ [3]*pgtypes.DoltgresType, left, right any) (any, error) {
		return like(ctx, left, right, true, true)
	},
}

// like matches text against a LIKE pattern, optionally ignoring case and optionally negating the result.
func like(ctx *sql.Context, left, right any, caseInsensitive bool, negate bool) (any, error) {
	text, err := framework.UnwrapString(ctx, left)
	if err != nil {
		return nil, err
	}
	pattern, err := framework.UnwrapString(ctx, right)
	if err != nil {
		return nil, err
	}
	// TODO: the pattern is compiled again for every row; cache it for the lifetime of the query
	matcher, err := likeRegexp(pattern, caseInsensitive)
	if err != nil {
		return nil, err
	}
	return matcher.MatchString(text) != negate, nil
}

// likeRegexp translates a LIKE pattern into an anchored regular expression, optionally case-insensitive.
// As in PostgreSQL, % matches any sequence of characters, _ matches any single character
// (newlines included), and a backslash makes the next character match literally.
func likeRegexp(pattern string, caseInsensitive bool) (*regexp.Regexp, error) {
	var b strings.Builder
	if caseInsensitive {
		b.WriteString(`(?is)\A`)
	} else {
		b.WriteString(`(?s)\A`)
	}
	runes := []rune(pattern)
	for i := 0; i < len(runes); i++ {
		switch r := runes[i]; r {
		case '%':
			b.WriteString(`.*`)
		case '_':
			b.WriteString(`.`)
		case '\\':
			if i+1 == len(runes) {
				return nil, pgerror.New(pgcode.InvalidEscapeSequence, "LIKE pattern must not end with escape character")
			}
			i++
			b.WriteString(regexp.QuoteMeta(string(runes[i])))
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	b.WriteString(`\z`)
	return regexp.Compile(b.String())
}
