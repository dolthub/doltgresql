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
	})
}

func TestExplainJson(t *testing.T) {
	setup := []string{
		`CREATE TABLE depts (id INT PRIMARY KEY, title TEXT NOT NULL);`,
		`CREATE TABLE users (id INT PRIMARY KEY, name TEXT NOT NULL, dept_id INT);`,
		`CREATE INDEX idx_users_dept ON users (dept_id);`,
		`CREATE TABLE tasks (id INT PRIMARY KEY, user_id INT, label TEXT NOT NULL);`,
		`CREATE INDEX idx_tasks_user ON tasks (user_id);`,
		`INSERT INTO depts VALUES (1, 'eng'), (2, 'ops');`,
		`INSERT INTO users VALUES (1, 'alice', 1), (2, 'bob', 1), (3, 'carol', 2);`,
		`INSERT INTO tasks VALUES (1, 1, 'build'), (2, 1, 'test'), (3, 2, 'deploy');`,
	}

	RunScripts(t, []ScriptTest{
		{
			Name:        "basic and option variations",
			SetUpScript: setup,
			Assertions: []ScriptTestAssertion{
				{
					Query: `EXPLAIN (FORMAT JSON) SELECT 1 AS value;`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "Result"
    }
  }
]`},
					},
				},
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) SELECT 1 AS value;`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "Result",
      "Output": [
        "value"
      ]
    }
  }
]`},
					},
				},
				{
					Query: `EXPLAIN (FORMAT 'json', ANALYZE OFF, VERBOSE ON) SELECT 1 AS value;`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "Result",
      "Output": [
        "value"
      ]
    }
  }
]`},
					},
				},
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) VALUES (1, 'a'), (2, 'b');`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "Values Scan",
      "Output": [
        "column1",
        "column2"
      ]
    }
  }
]`},
					},
				},
			},
		},
		{
			Name:        "scans and index lookups",
			SetUpScript: setup,
			Assertions: []ScriptTestAssertion{
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) SELECT id, name FROM users;`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "Seq Scan",
      "Relation Name": "users",
      "Alias": "users",
      "Output": [
        "users.id",
        "users.name"
      ]
    }
  }
]`},
					},
				},
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) SELECT id, name FROM users WHERE id = 1;`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "Index Scan",
      "Index Name": "PRIMARY",
      "Relation Name": "users",
      "Alias": "users",
      "Output": [
        "users.id",
        "users.name"
      ]
    }
  }
]`},
					},
				},
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) SELECT id, name FROM users WHERE dept_id = 1;`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "Index Scan",
      "Index Name": "idx_users_dept",
      "Relation Name": "users",
      "Alias": "users",
      "Output": [
        "users.id",
        "users.name"
      ]
    }
  }
]`},
					},
				},
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) SELECT id, name FROM users WHERE name = 'alice';`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "Seq Scan",
      "Relation Name": "users",
      "Alias": "users",
      "Output": [
        "users.id",
        "users.name"
      ],
      "Filter": "users.name = 'alice'"
    }
  }
]`},
					},
				},
			},
		},
		{
			Name:        "joins with indexes and outer joins",
			SetUpScript: setup,
			Assertions: []ScriptTestAssertion{
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) SELECT u.id, u.name, d.title FROM users u JOIN depts d ON u.dept_id = d.id;`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "Merge Join",
      "Join Type": "Inner",
      "Output": [
        "u.id",
        "u.name",
        "d.title"
      ],
      "Plans": [
        {
          "Node Type": "Index Scan",
          "Parent Relationship": "Outer",
          "Index Name": "idx_users_dept",
          "Relation Name": "users",
          "Alias": "u",
          "Output": [
            "u.id",
            "u.name",
            "u.dept_id"
          ]
        },
        {
          "Node Type": "Index Scan",
          "Parent Relationship": "Inner",
          "Index Name": "PRIMARY",
          "Relation Name": "depts",
          "Alias": "d",
          "Output": [
            "d.id",
            "d.title"
          ]
        }
      ]
    }
  }
]`},
					},
				},
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) SELECT u.id, u.name, t.label FROM users u LEFT JOIN tasks t ON u.id = t.user_id WHERE u.dept_id = 1;`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "Nested Loop",
      "Join Type": "Left",
      "Output": [
        "u.id",
        "u.name",
        "t.label"
      ],
      "Plans": [
        {
          "Node Type": "Index Scan",
          "Parent Relationship": "Outer",
          "Index Name": "idx_users_dept",
          "Relation Name": "users",
          "Alias": "u",
          "Output": [
            "u.id",
            "u.name",
            "u.dept_id"
          ]
        },
        {
          "Node Type": "Seq Scan",
          "Parent Relationship": "Inner",
          "Relation Name": "tasks",
          "Alias": "t",
          "Output": [
            "t.user_id",
            "t.label"
          ]
        }
      ]
    }
  }
]`},
					},
				},
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) SELECT u.id, d.title FROM users u RIGHT JOIN depts d ON u.dept_id = d.id;`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "Nested Loop",
      "Join Type": "Left",
      "Output": [
        "u.id",
        "d.title"
      ],
      "Plans": [
        {
          "Node Type": "Seq Scan",
          "Parent Relationship": "Outer",
          "Relation Name": "depts",
          "Alias": "d",
          "Output": [
            "d.id",
            "d.title"
          ]
        },
        {
          "Node Type": "Seq Scan",
          "Parent Relationship": "Inner",
          "Relation Name": "users",
          "Alias": "u",
          "Output": [
            "u.id",
            "u.dept_id"
          ]
        }
      ]
    }
  }
]`},
					},
				},
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) SELECT u.id, d.title FROM users u FULL OUTER JOIN depts d ON u.dept_id = d.id;`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "Nested Loop",
      "Join Type": "Full",
      "Output": [
        "u.id",
        "d.title"
      ],
      "Plans": [
        {
          "Node Type": "Seq Scan",
          "Parent Relationship": "Outer",
          "Relation Name": "users",
          "Alias": "u",
          "Output": [
            "u.id",
            "u.dept_id"
          ]
        },
        {
          "Node Type": "Seq Scan",
          "Parent Relationship": "Inner",
          "Relation Name": "depts",
          "Alias": "d",
          "Output": [
            "d.id",
            "d.title"
          ]
        }
      ]
    }
  }
]`},
					},
				},
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) SELECT u.name, d.title, t.label FROM users u JOIN depts d ON u.dept_id = d.id LEFT JOIN tasks t ON u.id = t.user_id;`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "Nested Loop",
      "Join Type": "Left",
      "Output": [
        "u.name",
        "d.title",
        "t.label"
      ],
      "Plans": [
        {
          "Node Type": "Merge Join",
          "Join Type": "Inner",
          "Parent Relationship": "Outer",
          "Output": [
            "u.id",
            "u.name",
            "u.dept_id",
            "d.id",
            "d.title"
          ],
          "Plans": [
            {
              "Node Type": "Index Scan",
              "Parent Relationship": "Outer",
              "Index Name": "idx_users_dept",
              "Relation Name": "users",
              "Alias": "u",
              "Output": [
                "u.id",
                "u.name",
                "u.dept_id"
              ]
            },
            {
              "Node Type": "Index Scan",
              "Parent Relationship": "Inner",
              "Index Name": "PRIMARY",
              "Relation Name": "depts",
              "Alias": "d",
              "Output": [
                "d.id",
                "d.title"
              ]
            }
          ]
        },
        {
          "Node Type": "Seq Scan",
          "Parent Relationship": "Inner",
          "Relation Name": "tasks",
          "Alias": "t",
          "Output": [
            "t.user_id",
            "t.label"
          ]
        }
      ]
    }
  }
]`},
					},
				},
			},
		},
		{
			Name:        "subqueries",
			SetUpScript: setup,
			Assertions: []ScriptTestAssertion{
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) SELECT id, name FROM users WHERE id IN (SELECT user_id FROM tasks);`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "Nested Loop",
      "Join Type": "Semi",
      "Output": [
        "users.id",
        "users.name"
      ],
      "Plans": [
        {
          "Node Type": "Seq Scan",
          "Parent Relationship": "Outer",
          "Relation Name": "users",
          "Alias": "users",
          "Output": [
            "users.id",
            "users.name",
            "users.dept_id"
          ]
        },
        {
          "Node Type": "Seq Scan",
          "Parent Relationship": "Inner",
          "Relation Name": "tasks",
          "Alias": "tasks",
          "Output": [
            "tasks.user_id"
          ]
        }
      ]
    }
  }
]`},
					},
				},
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) SELECT id, name FROM users u WHERE NOT EXISTS (SELECT 1 FROM tasks t WHERE t.user_id = u.id);`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "Merge Join",
      "Join Type": "Left",
      "Output": [
        "u.id",
        "u.name"
      ],
      "Filter": "1 IS NULL",
      "Plans": [
        {
          "Node Type": "Index Scan",
          "Parent Relationship": "Outer",
          "Index Name": "PRIMARY",
          "Relation Name": "users",
          "Alias": "u",
          "Output": [
            "u.id",
            "u.name",
            "u.dept_id"
          ]
        },
        {
          "Node Type": "Index Scan",
          "Parent Relationship": "Inner",
          "Index Name": "idx_tasks_user",
          "Relation Name": "tasks",
          "Alias": "t",
          "Output": [
            "t.user_id",
            "1"
          ]
        }
      ]
    }
  }
]`},
					},
				},
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) SELECT sub.id, sub.name FROM (SELECT id, name FROM users WHERE dept_id = 1) sub ORDER BY sub.id;`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "Sort",
      "Output": [
        "sub.id",
        "sub.name"
      ],
      "Plans": [
        {
          "Node Type": "Subquery Scan",
          "Parent Relationship": "Outer",
          "Alias": "sub",
          "Output": [
            "sub.id",
            "sub.name"
          ],
          "Plans": [
            {
              "Node Type": "Index Scan",
              "Parent Relationship": "Subquery",
              "Index Name": "idx_users_dept",
              "Relation Name": "users",
              "Alias": "users",
              "Output": [
                "users.id",
                "users.name"
              ]
            }
          ]
        }
      ]
    }
  }
]`},
					},
				},
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) SELECT id, (SELECT count(*) FROM tasks t WHERE t.user_id = u.id) AS cnt FROM users u;`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "Seq Scan",
      "Relation Name": "users",
      "Alias": "u",
      "Output": [
        "u.id",
        "cnt"
      ],
      "Plans": [
        {
          "Node Type": "Aggregate",
          "Parent Relationship": "SubPlan",
          "Output": [
            "count"
          ],
          "Plans": [
            {
              "Node Type": "Seq Scan",
              "Parent Relationship": "Outer",
              "Relation Name": "tasks",
              "Alias": "t",
              "Output": [
                "t.user_id"
              ],
              "Filter": "t.user_id = u.id"
            }
          ]
        }
      ]
    }
  }
]`},
					},
				},
			},
		},
		{
			Name:        "CTEs and recursive CTEs",
			SetUpScript: setup,
			Assertions: []ScriptTestAssertion{
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) WITH eng_users AS (SELECT id, name FROM users WHERE dept_id = 1) SELECT eu.name, t.label FROM eng_users eu LEFT JOIN tasks t ON eu.id = t.user_id;`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "Hash Join",
      "Join Type": "Left",
      "Output": [
        "eu.name",
        "t.label"
      ],
      "Plans": [
        {
          "Node Type": "Subquery Scan",
          "Parent Relationship": "Outer",
          "Alias": "eu",
          "Output": [
            "eu.id",
            "eu.name"
          ],
          "Plans": [
            {
              "Node Type": "Index Scan",
              "Parent Relationship": "Subquery",
              "Index Name": "idx_users_dept",
              "Relation Name": "users",
              "Alias": "users",
              "Output": [
                "users.id",
                "users.name"
              ]
            }
          ]
        },
        {
          "Node Type": "Hash",
          "Parent Relationship": "Inner",
          "Output": [
            "t.user_id",
            "t.label"
          ],
          "Plans": [
            {
              "Node Type": "Seq Scan",
              "Parent Relationship": "Outer",
              "Relation Name": "tasks",
              "Alias": "t",
              "Output": [
                "t.user_id",
                "t.label"
              ]
            }
          ]
        }
      ]
    }
  }
]`},
					},
				},
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) WITH RECURSIVE nums(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM nums WHERE n < 5) SELECT n FROM nums;`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "Subquery Scan",
      "Alias": "nums",
      "Output": [
        "nums.n"
      ],
      "Plans": [
        {
          "Node Type": "Recursive Union",
          "Parent Relationship": "Subquery",
          "Output": [
            "nums.n"
          ],
          "Plans": [
            {
              "Node Type": "Result",
              "Parent Relationship": "Outer",
              "Output": [
                "1"
              ]
            },
            {
              "Node Type": "WorkTable Scan",
              "Parent Relationship": "Inner",
              "Alias": "nums",
              "Output": [
                "n + 1"
              ],
              "Filter": "nums.n < 5"
            }
          ]
        }
      ]
    }
  }
]`},
					},
				},
			},
		},
		{
			Name:        "aggregates, sort, limit, distinct, union, and window functions",
			SetUpScript: setup,
			Assertions: []ScriptTestAssertion{
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) SELECT dept_id, count(*) AS cnt FROM users GROUP BY dept_id HAVING count(*) > 1 ORDER BY dept_id LIMIT 5 OFFSET 1;`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "Limit",
      "Output": [
        "users.dept_id",
        "cnt"
      ],
      "Plans": [
        {
          "Node Type": "Sort",
          "Parent Relationship": "Outer",
          "Output": [
            "count(1)",
            "users.dept_id",
            "cnt"
          ],
          "Plans": [
            {
              "Node Type": "Aggregate",
              "Parent Relationship": "Outer",
              "Output": [
                "count(1)",
                "users.dept_id",
                "cnt"
              ],
              "Filter": "count(1) > 1",
              "Plans": [
                {
                  "Node Type": "Seq Scan",
                  "Parent Relationship": "Outer",
                  "Relation Name": "users",
                  "Alias": "users",
                  "Output": [
                    "users.dept_id"
                  ]
                }
              ]
            }
          ]
        }
      ]
    }
  }
]`},
					},
				},
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) SELECT DISTINCT dept_id FROM users;`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "Unique",
      "Output": [
        "users.dept_id"
      ],
      "Plans": [
        {
          "Node Type": "Seq Scan",
          "Parent Relationship": "Outer",
          "Relation Name": "users",
          "Alias": "users",
          "Output": [
            "users.dept_id"
          ]
        }
      ]
    }
  }
]`},
					},
				},
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) SELECT id FROM users UNION ALL SELECT id FROM depts;`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "Append",
      "Output": [
        "users.id"
      ],
      "Plans": [
        {
          "Node Type": "Seq Scan",
          "Parent Relationship": "Outer",
          "Relation Name": "users",
          "Alias": "users",
          "Output": [
            "users.id"
          ]
        },
        {
          "Node Type": "Seq Scan",
          "Parent Relationship": "Outer",
          "Relation Name": "depts",
          "Alias": "depts",
          "Output": [
            "depts.id"
          ]
        }
      ]
    }
  }
]`},
					},
				},
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) SELECT id, row_number() OVER (PARTITION BY dept_id ORDER BY id) FROM users;`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "WindowAgg",
      "Output": [
        "users.id",
        "row_number OVER (PARTITION BY dept_id ORDER BY id)"
      ],
      "Plans": [
        {
          "Node Type": "Seq Scan",
          "Parent Relationship": "Outer",
          "Relation Name": "users",
          "Alias": "users",
          "Output": [
            "users.id",
            "users.dept_id"
          ]
        }
      ]
    }
  }
]`},
					},
				},
			},
		},
		{
			Name:        "DML statements",
			SetUpScript: setup,
			Assertions: []ScriptTestAssertion{
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) INSERT INTO depts VALUES (3, 'sales');`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "ModifyTable",
      "Operation": "Insert",
      "Relation Name": "depts",
      "Alias": "depts",
      "Output": [
        "depts.id",
        "depts.title"
      ],
      "Plans": [
        {
          "Node Type": "Values Scan",
          "Parent Relationship": "Outer",
          "Output": [
            "id",
            "title"
          ]
        }
      ]
    }
  }
]`},
					},
				},
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) UPDATE users SET name = 'dave' WHERE id = 1;`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "ModifyTable",
      "Operation": "Update",
      "Relation Name": "users",
      "Alias": "users",
      "Output": [
        "users.id",
        "users.name",
        "users.dept_id",
        "users.id",
        "users.name",
        "users.dept_id"
      ],
      "Plans": [
        {
          "Node Type": "Index Scan",
          "Parent Relationship": "Outer",
          "Index Name": "PRIMARY",
          "Relation Name": "users",
          "Alias": "users",
          "Output": [
            "users.id",
            "users.name",
            "users.dept_id"
          ]
        }
      ]
    }
  }
]`},
					},
				},
				{
					Query: `EXPLAIN (VERBOSE, FORMAT JSON) DELETE FROM tasks WHERE id = 1;`,
					Expected: []sql.Row{
						{`[
  {
    "Plan": {
      "Node Type": "ModifyTable",
      "Operation": "Delete",
      "Relation Name": "tasks",
      "Alias": "tasks",
      "Output": [
        "tasks.id",
        "tasks.user_id",
        "tasks.label"
      ],
      "Plans": [
        {
          "Node Type": "Index Scan",
          "Parent Relationship": "Outer",
          "Index Name": "PRIMARY",
          "Relation Name": "tasks",
          "Alias": "tasks",
          "Output": [
            "tasks.id",
            "tasks.user_id",
            "tasks.label"
          ]
        }
      ]
    }
  }
]`},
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
								{`[
  {
    "Plan": {
      "Node Type": "Result",
      "Output": [
        "value"
      ]
    }
  }
]`},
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
								{`[
  {
    "Plan": {
      "Node Type": "ModifyTable",
      "Operation": "Insert",
      "Relation Name": "items",
      "Alias": "items",
      "Output": [
        "items.id",
        "items.name"
      ],
      "Plans": [
        {
          "Node Type": "Values Scan",
          "Parent Relationship": "Outer",
          "Output": [
            "id",
            "name"
          ]
        }
      ]
    }
  }
]`},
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
								{`[
  {
    "Plan": {
      "Node Type": "Index Scan",
      "Index Name": "PRIMARY",
      "Relation Name": "items",
      "Alias": "items",
      "Output": [
        "items.id",
        "items.name"
      ]
    }
  }
]`},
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
						{
							Tag: "EXPLAIN",
							Rows: [][]string{
								{`[
  "Utility Statement"
]`},
							},
						},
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
						{`[
  {
    "Plan": {
      "Node Type": "Result",
      "Output": [
        "answer"
      ]
    }
  }
]`},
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
