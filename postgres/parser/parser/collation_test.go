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

package parser

import (
	"context"
	"strings"
	"testing"

	"github.com/dolthub/doltgresql/postgres/parser/sem/tree"
)

func TestCollateBuiltInLocales(t *testing.T) {
	validQueries := []struct {
		name string
		sql  string
	}{
		{
			name: "column COLLATE C",
			sql:  `CREATE TABLE repro (key text COLLATE "C" NOT NULL)`,
		},
		{
			name: "column COLLATE POSIX",
			sql:  `CREATE TABLE repro (key text COLLATE "POSIX" NOT NULL)`,
		},
		{
			name: "column COLLATE default",
			sql:  `CREATE TABLE repro (key text COLLATE "default" NOT NULL)`,
		},
		{
			name: "column COLLATE ucs_basic",
			sql:  `CREATE TABLE repro (key text COLLATE "ucs_basic" NOT NULL)`,
		},
		{
			name: "column COLLATE C.UTF-8",
			sql:  `CREATE TABLE repro (key text COLLATE "C.UTF-8" NOT NULL)`,
		},
		{
			name: "column COLLATE pg_catalog.C",
			sql:  `CREATE TABLE repro (key text COLLATE pg_catalog."C" NOT NULL)`,
		},
		{
			name: "column COLLATE en_US.UTF-8",
			sql:  `CREATE TABLE repro (key text COLLATE "en_US.UTF-8" NOT NULL)`,
		},
		{
			name: "column COLLATE en-US",
			sql:  `CREATE TABLE repro (key text COLLATE "en-US" NOT NULL)`,
		},
		{
			name: "index COLLATE C",
			sql:  `CREATE INDEX idx_repro_key ON repro (key COLLATE "C")`,
		},
		{
			name: "order by COLLATE C",
			sql:  `SELECT key FROM repro ORDER BY key COLLATE "C"`,
		},
		{
			name: "supabase s3_multipart_uploads table",
			sql: `CREATE TABLE IF NOT EXISTS storage.s3_multipart_uploads (
				id text PRIMARY KEY,
				in_progress_size int NOT NULL DEFAULT 0,
				upload_signature text NOT NULL,
				bucket_id text NOT NULL REFERENCES storage.buckets(id),
				key text COLLATE "C" NOT NULL,
				version text NOT NULL,
				owner_id text NULL,
				created_at timestamptz NOT NULL DEFAULT now()
			)`,
		},
	}

	for _, tc := range validQueries {
		t.Run(tc.name, func(t *testing.T) {
			stmt, err := ParseOne(tc.sql)
			if err != nil {
				t.Fatalf("ParseOne(%q) failed: %v", tc.sql, err)
			}
			if stmt.AST == nil {
				t.Fatalf("ParseOne(%q) returned nil AST", tc.sql)
			}
		})
	}

	t.Run("rejects invalid locale in column def", func(t *testing.T) {
		_, err := ParseOne(`CREATE TABLE repro (key text COLLATE "not-a-valid-locale!!!" NOT NULL)`)
		if err == nil {
			t.Fatalf("expected error for invalid locale, got nil")
		}
		if !strings.Contains(err.Error(), "invalid locale") {
			t.Fatalf("expected invalid locale error, got: %v", err)
		}
	})
}

func TestCollateExprTypeCheckBuiltInLocales(t *testing.T) {
	ctx := context.Background()
	for _, locale := range []string{"C", "POSIX", "default", "ucs_basic", "C.UTF-8", "pg_catalog.C", "en_US.UTF-8", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			semaCtx := tree.MakeSemaContext()
			expr := &tree.CollateExpr{
				Expr:   tree.NewDString("abc"),
				Locale: locale,
			}
			typed, err := expr.TypeCheck(ctx, &semaCtx, nil)
			if err != nil {
				t.Fatalf("CollateExpr.TypeCheck(%q) failed: %v", locale, err)
			}
			if got := typed.ResolvedType().Locale(); got != locale {
				t.Fatalf("expected locale %q, got %q", locale, got)
			}
		})
	}

	t.Run("rejects invalid locale in CollateExpr", func(t *testing.T) {
		semaCtx := tree.MakeSemaContext()
		expr := &tree.CollateExpr{
			Expr:   tree.NewDString("abc"),
			Locale: "not-a-valid-locale!!!",
		}
		_, err := expr.TypeCheck(ctx, &semaCtx, nil)
		if err == nil {
			t.Fatalf("expected error for invalid locale, got nil")
		}
		if !strings.Contains(err.Error(), "invalid locale") {
			t.Fatalf("expected invalid locale error, got: %v", err)
		}
	})
}
