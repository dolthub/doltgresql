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

package _go

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/dolthub/go-mysql-server/sql"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/stretchr/testify/require"
)

func TestExplain(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "basic explain tests",
			SetUpScript: []string{
				`CREATE TABLE t (i INT PRIMARY KEY)`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Skip:  true, // Our explain output is very different
					Query: `EXPLAIN SELECT * FROM T;`,
					Expected: []sql.Row{
						{"Seq Scan on t  (cost=0.00..35.50 rows=2550 width=4)"},
					},
				},
				{
					Skip: true, // Need to properly support explain options
					Query: `
EXPLAIN 
(
	ANALYZE, 
	VERBOSE, 
	COSTS, 
	SETTINGS,
	BUFFERS,
	WAL,
	TIMING,
	SUMMARY,
	FORMAT TEXT
) 
	SELECT * FROM t;
`,
					Expected: []sql.Row{
						{"Seq Scan on t  (cost=0.00..35.50 rows=2550 width=4)"},
					},
				},
				{
					Skip: true, // Need to properly support explain options
					Query: `
EXPLAIN 
(
	ANALYZE ON, 
	VERBOSE OFF, 
	COSTS TRUE, 
	SETTINGS FALSE,
	BUFFERS,
	WAL,
	TIMING,
	SUMMARY,
	FORMAT TEXT
) 
	SELECT * FROM t;
`,
					Expected: []sql.Row{
						{"Seq Scan on t  (cost=0.00..35.50 rows=2550 width=4)"},
					},
				},
				{
					Query: `
EXPLAIN 
(
	NOTAVALIDOPTION
) 
	SELECT * FROM t;
`,
					ExpectedErr: `unrecognized EXPLAIN option "notavalidoption"`,
				},
				{
					Query:       `EXPLAIN (FORMAT) SELECT * FROM t;`,
					ExpectedErr: `EXPLAIN option "format" requires a value`,
				},
				{
					Query:       `EXPLAIN (FORMAT 'bogus') SELECT * FROM t;`,
					ExpectedErr: `unrecognized value for EXPLAIN option "format": "bogus"`,
				},
				{
					Query:       `EXPLAIN (VERBOSE 'bogus') SELECT * FROM t;`,
					ExpectedErr: `EXPLAIN option "verbose" requires a Boolean value`,
				},
			},
		},
		{
			Name: "explain format json",
			SetUpScript: []string{
				`CREATE TABLE t1 (id INT PRIMARY KEY, a TEXT NOT NULL);`,
				`CREATE TABLE t2 (id INT PRIMARY KEY, b TEXT NOT NULL);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `EXPLAIN (FORMAT JSON) SELECT 1 AS value;`,
					Expected: []sql.Row{
						{"[\n  {\n    \"Plan\": {\n      \"Node Type\": \"Result\"\n    }\n  }\n]"},
					},
				},
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) SELECT 1 AS value;`,
					Expected: []sql.Row{
						{"[\n  {\n    \"Plan\": {\n      \"Node Type\": \"Result\",\n      \"Output\": [\n        \"value\"\n      ]\n    }\n  }\n]"},
					},
				},
				{
					Query: `EXPLAIN (FORMAT 'json', ANALYZE OFF, VERBOSE ON) SELECT 1 AS value;`,
					Expected: []sql.Row{
						{"[\n  {\n    \"Plan\": {\n      \"Node Type\": \"Result\",\n      \"Output\": [\n        \"value\"\n      ]\n    }\n  }\n]"},
					},
				},
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) SELECT t1.id, t1.a, t2.b FROM t1 LEFT JOIN t2 ON t1.id = t2.id;`,
					Expected: []sql.Row{
						{"[\n  {\n    \"Plan\": {\n      \"Node Type\": \"Nested Loop\",\n      \"Join Type\": \"Left\",\n      \"Output\": [\n        \"t1.id\",\n        \"t1.a\",\n        \"t2.b\"\n      ],\n      \"Plans\": [\n        {\n          \"Node Type\": \"Seq Scan\",\n          \"Parent Relationship\": \"Outer\",\n          \"Relation Name\": \"t1\",\n          \"Alias\": \"t1\",\n          \"Output\": [\n            \"t1.id\",\n            \"t1.a\"\n          ]\n        },\n        {\n          \"Node Type\": \"Seq Scan\",\n          \"Parent Relationship\": \"Inner\",\n          \"Relation Name\": \"t2\",\n          \"Alias\": \"t2\",\n          \"Output\": [\n            \"t2.id\",\n            \"t2.b\"\n          ]\n        }\n      ]\n    }\n  }\n]"},
					},
				},
			},
		},
	})
}

func TestExplainAndExecutePreparedStatements(t *testing.T) {
	setup := []string{
		"CREATE TABLE items (id INT PRIMARY KEY, name TEXT NOT NULL);",
	}
	RunMessageFlowTests(t, []MessageFlowTest{
		{
			Name: "EXPLAIN EXECUTE and EXECUTE on parameterless prepared statement",
			Steps: []FlowStep{
				Parse{Name: "repro", Query: "SELECT 1 AS value"},
				Sync{},
				SimpleQuery{
					Query: "EXPLAIN EXECUTE repro;",
					Expected: []StatementResult{
						{
							Tag: "EXPLAIN",
							Rows: [][]string{
								{"Project"},
								{" ├─ columns: [1 as `value`]"},
								{" └─ Table"},
								{"     └─ name: "},
							},
						},
					},
				},
				SimpleQuery{
					Query: "EXPLAIN (VERBOSE, FORMAT JSON) EXECUTE repro;",
					Expected: []StatementResult{
						{
							Tag: "EXPLAIN",
							Rows: [][]string{
								{"[\n  {\n    \"Plan\": {\n      \"Node Type\": \"Result\",\n      \"Output\": [\n        \"value\"\n      ]\n    }\n  }\n]"},
							},
						},
					},
				},
				SimpleQuery{
					Query: "EXECUTE repro;",
					Expected: []StatementResult{
						{
							Tag:  "SELECT 1",
							Rows: [][]string{{"1"}},
						},
					},
				},
			},
		},
		{
			Name:        "EXPLAIN EXECUTE and EXECUTE with parameters and expressions",
			SetUpScript: setup,
			Steps: []FlowStep{
				Parse{Name: "ins", Query: "INSERT INTO items VALUES ($1, $2)"},
				Parse{Name: "ins_ret", Query: "INSERT INTO items VALUES ($1, $2) RETURNING id, name"},
				Parse{Name: "sel", Query: "SELECT id, name FROM items WHERE id = $1"},
				Parse{Name: "upd", Query: "UPDATE items SET name = $1 WHERE id = $2"},
				Parse{Name: "del", Query: "DELETE FROM items WHERE id = $1"},
				Parse{Name: "add", Query: "SELECT $1::int + $2::int AS total"},
				Sync{},
				// EXPLAIN EXECUTE on INSERT does not execute the insert
				SimpleQuery{
					Query: "EXPLAIN (VERBOSE, FORMAT JSON) EXECUTE ins(NULL, NULL);",
					Expected: []StatementResult{
						{
							Tag: "EXPLAIN",
							Rows: [][]string{
								{"[\n  {\n    \"Plan\": {\n      \"Node Type\": \"ModifyTable\",\n      \"Output\": [\n        \"items.id\",\n        \"items.name\"\n      ],\n      \"Plans\": [\n        {\n          \"Node Type\": \"InsertDestination\",\n          \"Parent Relationship\": \"Outer\",\n          \"Output\": [\n            \"items.id\",\n            \"items.name\"\n          ],\n          \"Plans\": [\n            {\n              \"Node Type\": \"Seq Scan\",\n              \"Parent Relationship\": \"Outer\",\n              \"Relation Name\": \"items\",\n              \"Alias\": \"items\",\n              \"Output\": [\n                \"items.id\",\n                \"items.name\"\n              ]\n            }\n          ]\n        }\n      ]\n    }\n  }\n]"},
							},
						},
					},
				},
				SimpleQuery{
					Query: "SELECT count(*) FROM items;",
					Expected: []StatementResult{
						{Tag: "SELECT 1", Rows: [][]string{{"0"}}},
					},
				},
				// EXECUTE INSERT, SELECT, UPDATE, DELETE
				SimpleQuery{
					Query: "EXECUTE ins(1, 'alpha');",
					Expected: []StatementResult{
						{Tag: "INSERT 0 1"},
					},
				},
				SimpleQuery{
					Query: "EXECUTE ins_ret(1 + 1, upper('beta'));",
					Expected: []StatementResult{
						{Tag: "INSERT 0 1", Rows: [][]string{{"2", "BETA"}}},
					},
				},
				SimpleQuery{
					Query: "EXECUTE sel(1);",
					Expected: []StatementResult{
						{Tag: "SELECT 1", Rows: [][]string{{"1", "alpha"}}},
					},
				},
				SimpleQuery{
					Query: "EXPLAIN (VERBOSE, FORMAT JSON) EXECUTE sel(NULL);",
					Expected: []StatementResult{
						{
							Tag: "EXPLAIN",
							Rows: [][]string{
								{"[\n  {\n    \"Plan\": {\n      \"Node Type\": \"Index Scan\",\n      \"Relation Name\": \"items\",\n      \"Alias\": \"items\",\n      \"Output\": [\n        \"items.id\",\n        \"items.name\"\n      ]\n    }\n  }\n]"},
							},
						},
					},
				},
				SimpleQuery{
					Query: "EXECUTE add(10, 20 + 12);",
					Expected: []StatementResult{
						{Tag: "SELECT 1", Rows: [][]string{{"42"}}},
					},
				},
				SimpleQuery{
					Query: "EXECUTE upd('ALPHA', 1);",
					Expected: []StatementResult{
						{Tag: "UPDATE 1"},
					},
				},
				SimpleQuery{
					Query: "EXECUTE sel(1);",
					Expected: []StatementResult{
						{Tag: "SELECT 1", Rows: [][]string{{"1", "ALPHA"}}},
					},
				},
				SimpleQuery{
					Query: "EXECUTE del(2);",
					Expected: []StatementResult{
						{Tag: "DELETE 1"},
					},
				},
				SimpleQuery{
					Query: "SELECT id, name FROM items ORDER BY id;",
					Expected: []StatementResult{
						{Tag: "SELECT 1", Rows: [][]string{{"1", "ALPHA"}}},
					},
				},
			},
		},
		{
			Name: "EXPLAIN EXECUTE on utility statement",
			Steps: []FlowStep{
				Parse{Name: "ddl", Query: "CREATE TABLE utility_test (x INT)"},
				Sync{},
				SimpleQuery{
					Query: "EXPLAIN EXECUTE ddl;",
					Expected: []StatementResult{
						{Tag: "EXPLAIN", Rows: [][]string{{"Utility statements have no plan structure"}}},
					},
				},
				SimpleQuery{
					Query: "EXPLAIN (VERBOSE, FORMAT JSON) EXECUTE ddl;",
					Expected: []StatementResult{
						{Tag: "EXPLAIN", Rows: [][]string{{"[\n  \"Utility Statement\"\n]"}}},
					},
				},
			},
		},
		{
			Name: "EXPLAIN EXECUTE and EXECUTE over extended query protocol",
			Steps: []FlowStep{
				Parse{Name: "base", Query: "SELECT 42 AS answer"},
				Sync{},
				Parse{Name: "explain_base", Query: "EXPLAIN (VERBOSE, FORMAT JSON) EXECUTE base"},
				Describe{ObjectType: 'S', Name: "explain_base"},
				Bind{PreparedStatement: "explain_base"},
				Execute{
					Tag: "EXPLAIN",
					Rows: [][]string{
						{"[\n  {\n    \"Plan\": {\n      \"Node Type\": \"Result\",\n      \"Output\": [\n        \"answer\"\n      ]\n    }\n  }\n]"},
					},
				},
				Sync{},
				Parse{Name: "exec_base", Query: "EXECUTE base"},
				Describe{ObjectType: 'S', Name: "exec_base"},
				Bind{PreparedStatement: "exec_base"},
				Execute{
					Tag:  "SELECT 1",
					Rows: [][]string{{"42"}},
				},
				Sync{},
			},
		},
		{
			Name: "case sensitivity and error handling for EXPLAIN EXECUTE and EXECUTE",
			Steps: []FlowStep{
				Parse{Name: "MixedCase", Query: "SELECT 99"},
				Parse{Name: "one_param", Query: "SELECT $1::int"},
				Sync{},
				SimpleQuery{
					Query:           "EXECUTE MixedCase;",
					ExpectedErr:     `prepared statement "mixedcase" does not exist`,
					ExpectedErrCode: "26000",
				},
				SimpleQuery{
					Query: `EXECUTE "MixedCase";`,
					Expected: []StatementResult{
						{Tag: "SELECT 1", Rows: [][]string{{"99"}}},
					},
				},
				SimpleQuery{
					Query: `EXPLAIN EXECUTE "MixedCase";`,
					Expected: []StatementResult{
						{
							Tag: "EXPLAIN",
							Rows: [][]string{
								{"Project"},
								{" ├─ columns: [99]"},
								{" └─ Table"},
								{"     └─ name: "},
							},
						},
					},
				},
				SimpleQuery{
					Query:           "EXPLAIN EXECUTE missing;",
					ExpectedErr:     `prepared statement "missing" does not exist`,
					ExpectedErrCode: "26000",
				},
				SimpleQuery{
					Query:           "EXECUTE missing;",
					ExpectedErr:     `prepared statement "missing" does not exist`,
					ExpectedErrCode: "26000",
				},
				SimpleQuery{
					Query:           "EXPLAIN EXECUTE one_param;",
					ExpectedErr:     `wrong number of parameters for prepared statement "one_param"`,
					ExpectedErrCode: "42601",
				},
				SimpleQuery{
					Query:           "EXPLAIN EXECUTE one_param(1, 2);",
					ExpectedErr:     `wrong number of parameters for prepared statement "one_param"`,
					ExpectedErrCode: "42601",
				},
				SimpleQuery{
					Query:           "EXECUTE one_param;",
					ExpectedErr:     `wrong number of parameters for prepared statement "one_param"`,
					ExpectedErrCode: "42601",
				},
				SimpleQuery{
					Query:           "EXECUTE one_param(1, 2);",
					ExpectedErr:     `wrong number of parameters for prepared statement "one_param"`,
					ExpectedErrCode: "42601",
				},
				SimpleQuery{
					Query:    `DEALLOCATE "MixedCase";`,
					Expected: []StatementResult{{Tag: "DEALLOCATE"}},
				},
				SimpleQuery{
					Query:           `EXPLAIN EXECUTE "MixedCase";`,
					ExpectedErr:     `prepared statement "MixedCase" does not exist`,
					ExpectedErrCode: "26000",
				},
			},
		},
	})
}

// TestSqlxDescribeExplainWireFlow verifies the exact extended-protocol sequence that Rust sqlx uses
// during Executor::describe(), including binary result encoding and JSON OID 114 for EXPLAIN (VERBOSE, FORMAT JSON).
func TestSqlxDescribeExplainWireFlow(t *testing.T) {
	port, err := sql.GetEmptyPort()
	require.NoError(t, err)
	ctx, checkConn, controller := CreateServerWithPort(t, "postgres", port)
	defer func() {
		checkConn.Close(ctx)
		controller.Stop()
		require.NoError(t, controller.WaitForStop())
	}()

	_, err = checkConn.Exec(ctx, "CREATE TABLE t1 (id INT PRIMARY KEY, a TEXT NOT NULL);")
	require.NoError(t, err)
	_, err = checkConn.Exec(ctx, "CREATE TABLE t2 (id INT PRIMARY KEY, b TEXT NOT NULL);")
	require.NoError(t, err)

	wire := NewRawWireConnection(t, "localhost", port, "", "", 10*time.Second)
	defer wire.Close()

	// Step 1: Parse + Describe named statement sqlx_s_1 (with a LEFT JOIN and a parameter).
	require.NoError(t, wire.Send(t, &pgproto3.Parse{
		Name:  "sqlx_s_1",
		Query: "SELECT t1.id, t1.a, t2.b FROM t1 LEFT JOIN t2 ON t1.id = t2.id WHERE t1.id = $1",
	}))
	require.NoError(t, wire.Send(t, &pgproto3.Describe{ObjectType: 'S', Name: "sqlx_s_1"}))
	require.NoError(t, wire.Send(t, &pgproto3.Sync{}))

	for {
		msg, recvErr := wire.Receive(t)
		require.NoError(t, recvErr)
		if errResp, ok := msg.(*pgproto3.ErrorResponse); ok {
			t.Fatalf("unexpected error preparing sqlx_s_1: %s (%s)", errResp.Message, errResp.Code)
		}

		if _, ok := msg.(*pgproto3.ReadyForQuery); ok {
			break
		}
	}

	// Step 1b: Run the exact pg_attribute nullability query sqlx runs before EXPLAIN EXECUTE.
	pgAttrRows, err := checkConn.Query(ctx,
		"SELECT NOT attnotnull FROM ( ( SELECT $1::int4 AS idx, $2::int4 AS table_id, $3::int2 AS col_idx ) ) AS col LEFT JOIN pg_catalog.pg_attribute ON table_id IS NOT NULL AND attrelid = table_id AND attnum = col_idx ORDER BY idx",
		int32(0), nil, int16(1),
	)
	require.NoError(t, err)
	require.True(t, pgAttrRows.Next())
	var notAttNotNull *bool
	require.NoError(t, pgAttrRows.Scan(&notAttNotNull))
	require.Nil(t, notAttNotNull)
	pgAttrRows.Close()

	// Step 2: Run EXPLAIN (VERBOSE, FORMAT JSON) EXECUTE sqlx_s_1(NULL) over extended protocol
	// requesting binary result format (FormatCode 1), matching sqlx's query_as::<_, (Json<...>,)>().
	require.NoError(t, wire.Send(t, &pgproto3.Parse{
		Name:  "sqlx_s_2",
		Query: "EXPLAIN (VERBOSE, FORMAT JSON) EXECUTE sqlx_s_1(NULL)",
	}))
	require.NoError(t, wire.Send(t, &pgproto3.Describe{ObjectType: 'S', Name: "sqlx_s_2"}))
	require.NoError(t, wire.Send(t, &pgproto3.Bind{
		PreparedStatement: "sqlx_s_2",
		ResultFormatCodes: []int16{1},
	}))
	require.NoError(t, wire.Send(t, &pgproto3.Execute{}))
	require.NoError(t, wire.Send(t, &pgproto3.Sync{}))

	var fieldNames []string
	var fieldOIDs []uint32
	var dataRows [][]byte
	for {
		msg, recvErr := wire.Receive(t)
		require.NoError(t, recvErr)
		switch m := msg.(type) {
		case *pgproto3.ErrorResponse:
			t.Fatalf("unexpected error running EXPLAIN EXECUTE: %s (%s)", m.Message, m.Code)
		case *pgproto3.RowDescription:
			for _, f := range m.Fields {
				fieldNames = append(fieldNames, string(f.Name))
				fieldOIDs = append(fieldOIDs, f.DataTypeOID)
			}
		case *pgproto3.DataRow:
			require.Len(t, m.Values, 1)
			dataRows = append(dataRows, append([]byte(nil), m.Values[0]...))
		case *pgproto3.ReadyForQuery:
			goto done
		}
	}
done:
	require.Equal(t, []string{"QUERY PLAN"}, fieldNames)
	require.Equal(t, []uint32{114}, fieldOIDs) // json OID
	require.Len(t, dataRows, 1)

	var parsed []struct {
		Plan struct {
			NodeType string   `json:"Node Type"`
			JoinType string   `json:"Join Type"`
			Output   []string `json:"Output"`
			Plans    []struct {
				ParentRelationship string   `json:"Parent Relationship"`
				Output             []string `json:"Output"`
			} `json:"Plans"`
		} `json:"Plan"`
	}
	require.NoError(t, json.Unmarshal(dataRows[0], &parsed))
	require.Len(t, parsed, 1)
	require.Equal(t, "Left", parsed[0].Plan.JoinType)
	require.Equal(t, []string{"t1.id", "t1.a", "t2.b"}, parsed[0].Plan.Output)
	require.Len(t, parsed[0].Plan.Plans, 2)
	require.Equal(t, "Outer", parsed[0].Plan.Plans[0].ParentRelationship)
	require.Equal(t, "Inner", parsed[0].Plan.Plans[1].ParentRelationship)
}
