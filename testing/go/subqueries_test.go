package _go

import (
	"testing"

	"github.com/dolthub/go-mysql-server/sql"
)

func TestSubqueries(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "IN and NOT IN subqueries projecting an expression",
			SetUpScript: []string{
				`CREATE TABLE a (pk int primary key, v int);`,
				`CREATE TABLE b (pk int primary key, v int);`,
				`INSERT INTO a SELECT i, i FROM generate_series(0, 1999) g(i);`,
				`INSERT INTO b SELECT i, i % 1000 FROM generate_series(0, 1999) g(i);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT count(*) FROM a WHERE pk IN (SELECT v + 1 AS x FROM b);`,
					Expected: []sql.Row{{1000}},
				},
				{
					Query:    `SELECT count(*) FROM a WHERE pk NOT IN (SELECT v + 1 AS x FROM b);`,
					Expected: []sql.Row{{1000}},
				},
				{
					Query:    `SELECT count(*) FROM a WHERE pk IN (SELECT v::int FROM b WHERE v IS NOT NULL);`,
					Expected: []sql.Row{{1000}},
				},
				{
					Query:    `SELECT count(*) FROM a WHERE pk IN (SELECT (SELECT max(v) FROM b b2) AS x FROM b);`,
					Expected: []sql.Row{{1}},
				},
				{
					Query:    `SELECT count(*) FROM a WHERE pk IN (SELECT (SELECT b2.v FROM b b2 WHERE b2.pk = b.pk) AS x FROM b);`,
					Expected: []sql.Row{{1000}},
				},
				{
					Query:    `SELECT count(*) FROM a WHERE pk IN (SELECT max(v) AS x FROM b);`,
					Expected: []sql.Row{{1}},
				},
				{
					Query:    `SELECT count(*) FROM a WHERE pk IN (SELECT sum(v)::int AS x FROM b GROUP BY pk);`,
					Expected: []sql.Row{{1000}},
				},
			},
		},
		{
			Name: "Subselect",
			SetUpScript: []string{
				`CREATE TABLE test (id INT);`,
				`INSERT INTO test VALUES (1), (3), (2);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT * FROM test WHERE id = (SELECT 2);`,
					Expected: []sql.Row{
						{int32(2)},
					},
				},
				{
					Query: `SELECT *, (SELECT id from test where id = 2) FROM test order by id;`,
					Expected: []sql.Row{
						{1, 2},
						{2, 2},
						{3, 2},
					},
				},
				{
					Query: `SELECT *, (SELECT id from test t2 where t2.id = test.id) FROM test order by id;`,
					Expected: []sql.Row{
						{1, 1},
						{2, 2},
						{3, 3},
					},
				},
			},
		},
		{
			Name: "IN",
			SetUpScript: []string{
				`CREATE TABLE test (id INT);`,
				`INSERT INTO test VALUES (1), (3), (2);`,

				`CREATE TABLE test2 (id INT, test_id INT, txt text);`,
				`INSERT INTO test2 VALUES (1, 1, 'foo'), (2, 10, 'bar'), (3, 2, 'baz');`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT * FROM test WHERE id IN (SELECT * FROM test WHERE id = 2);`,
					Expected: []sql.Row{{int32(2)}},
				},
				{
					Query:    `SELECT * FROM test WHERE id IN (SELECT id FROM test WHERE id = 3);`,
					Expected: []sql.Row{{int32(3)}},
				},
				{
					Query:    `SELECT * FROM test WHERE id IN (SELECT * FROM test WHERE id > 0);`,
					Expected: []sql.Row{{int32(1)}, {int32(3)}, {int32(2)}},
				},
				{
					Query:    `SELECT * FROM test2 WHERE test_id IN (SELECT * FROM test WHERE id = 2);`,
					Expected: []sql.Row{{int32(3), int32(2), "baz"}},
				},
				{
					Query: `SELECT * FROM test2 WHERE test_id IN (SELECT * FROM test WHERE id > 0);`,
					Expected: []sql.Row{
						{int32(1), int32(1), "foo"},
						{int32(3), int32(2), "baz"},
					},
				},
				{
					Query: `SELECT id FROM test2 WHERE (2, 10) IN (SELECT id, test_id FROM test2 WHERE id > 0);`,
					Skip:  true, // won't pass until we have a doltgres tuple type to match against for equality funcs
					Expected: []sql.Row{
						{1}, {2}, {3},
					},
				},
				{
					Query: `SELECT id FROM test2 WHERE (id, test_id) IN (SELECT id, test_id FROM test2 WHERE id > 0);`,
					Skip:  true, // won't pass until we have a doltgres tuple type to match against for equality funcs
					Expected: []sql.Row{
						{2},
					},
				},
			},
		},
		{
			Name: "IN subquery unnests into a semi join",
			SetUpScript: []string{
				`CREATE TABLE parent (id INT PRIMARY KEY, name TEXT NOT NULL);`,
				`CREATE TABLE child (id INT NOT NULL, parent_id INT NOT NULL REFERENCES parent (id), n INT NOT NULL, PRIMARY KEY (id, parent_id));`,
				`CREATE TABLE ids (v BIGINT);`,
				`INSERT INTO parent (id, name) SELECT g, 'parent ' || g FROM generate_series(1, 5) AS g;`,
				`INSERT INTO child (id, parent_id, n) SELECT i, p, i * p FROM generate_series(1, 1000) AS i, generate_series(1, 5) AS p;`,
				`INSERT INTO ids VALUES (42), (42), (999), (NULL);`,
				`ANALYZE child;`,
				`ANALYZE parent;`,
				`ANALYZE ids;`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `EXPLAIN SELECT * FROM child WHERE id IN (SELECT v FROM (VALUES (42), (4242)) AS ids(v));`,
					Expected: []sql.Row{
						{"Project"},
						{" ├─ columns: [child.id, child.parent_id, child.n]"},
						{" └─ LookupJoin"},
						{"     ├─ Distinct"},
						{"     │   └─ Values() as ids"},
						{"     │       ├─ Row("},
						{"     │       │  42)"},
						{"     │       └─ Row("},
						{"     │          4242)"},
						{"     └─ IndexedTableAccess(child)"},
						{"         ├─ index: [child.id,child.parent_id]"},
						{"         └─ keys: ids.v"},
					},
				},
				{
					Query: `EXPLAIN SELECT * FROM child WHERE id IN (SELECT v FROM ids);`,
					Expected: []sql.Row{
						{"Project"},
						{" ├─ columns: [child.id, child.parent_id, child.n]"},
						{" └─ LookupJoin"},
						{"     ├─ Distinct"},
						{"     │   └─ Table"},
						{"     │       └─ name: ids"},
						{"     └─ IndexedTableAccess(child)"},
						{"         ├─ index: [child.id,child.parent_id]"},
						{"         └─ keys: ids.v"},
					},
				},
				{
					Query: `EXPLAIN SELECT * FROM child WHERE parent_id IN (SELECT id FROM parent WHERE id < 2);`,
					Expected: []sql.Row{
						{"Project"},
						{" ├─ columns: [child.id, child.parent_id, child.n]"},
						{" └─ LookupJoin"},
						{"     ├─ Distinct"},
						{"     │   └─ Project"},
						{"     │       ├─ columns: [parent.id]"},
						{"     │       └─ IndexedTableAccess(parent)"},
						{"     │           ├─ index: [parent.id]"},
						{"     │           └─ filters: [{(NULL, 2)}]"},
						{"     └─ IndexedTableAccess(child)"},
						{"         ├─ index: [child.parent_id]"},
						{"         └─ keys: parent.id"},
					},
				},
				{
					Query: `EXPLAIN SELECT * FROM child WHERE id NOT IN (SELECT v FROM ids);`,
					Expected: []sql.Row{
						{"Filter"},
						{" ├─ NOT child.id IN ((select  v from ids))"},
						{" └─ Table"},
						{"     └─ name: child"},
					},
				},
				{
					Query: `SELECT * FROM child WHERE id IN (SELECT v FROM (VALUES (42), (4242)) AS ids(v)) ORDER BY id, parent_id;`,
					Expected: []sql.Row{
						{42, 1, 42},
						{42, 2, 84},
						{42, 3, 126},
						{42, 4, 168},
						{42, 5, 210},
					},
				},
				{
					Query: `SELECT * FROM child WHERE id IN (SELECT v FROM ids) ORDER BY id, parent_id;`,
					Expected: []sql.Row{
						{42, 1, 42},
						{42, 2, 84},
						{42, 3, 126},
						{42, 4, 168},
						{42, 5, 210},
						{999, 1, 999},
						{999, 2, 1998},
						{999, 3, 2997},
						{999, 4, 3996},
						{999, 5, 4995},
					},
				},
				{
					Query:    `SELECT count(*) FROM child WHERE parent_id IN (SELECT id FROM parent WHERE id < 2);`,
					Expected: []sql.Row{{1000}},
				},
				{
					Query:    `SELECT count(*) FROM child WHERE id NOT IN (SELECT v FROM ids);`,
					Expected: []sql.Row{{0}},
				},
				{
					Query:    `SELECT count(*) FROM child WHERE id NOT IN (SELECT v FROM ids WHERE v IS NOT NULL);`,
					Expected: []sql.Row{{4990}},
				},
				{
					Query: `SELECT * FROM child WHERE id IN (SELECT v FROM (VALUES (42.0), (43.5)) AS ids(v)) ORDER BY id, parent_id;`,
					Expected: []sql.Row{
						{42, 1, 42},
						{42, 2, 84},
						{42, 3, 126},
						{42, 4, 168},
						{42, 5, 210},
					},
				},
				{
					Query: `SELECT * FROM child WHERE id IN (SELECT v FROM (VALUES (3000000000), (7)) AS ids(v)) ORDER BY id, parent_id;`,
					Expected: []sql.Row{
						{7, 1, 7},
						{7, 2, 14},
						{7, 3, 21},
						{7, 4, 28},
						{7, 5, 35},
					},
				},
				{
					Query: `SELECT * FROM child WHERE id IN (SELECT v FROM (VALUES (3000000000), (7)) AS ids(v) WHERE v > 0) ORDER BY id, parent_id;`,
					Expected: []sql.Row{
						{7, 1, 7},
						{7, 2, 14},
						{7, 3, 21},
						{7, 4, 28},
						{7, 5, 35},
					},
				},
				{
					Query: `SELECT * FROM child WHERE id IN (SELECT v FROM ids ORDER BY v LIMIT 1) ORDER BY id, parent_id;`,
					Expected: []sql.Row{
						{42, 1, 42},
						{42, 2, 84},
						{42, 3, 126},
						{42, 4, 168},
						{42, 5, 210},
					},
				},
				{
					Query: `SELECT * FROM child WHERE id IN (SELECT max(v) FROM ids) ORDER BY id, parent_id;`,
					Expected: []sql.Row{
						{999, 1, 999},
						{999, 2, 1998},
						{999, 3, 2997},
						{999, 4, 3996},
						{999, 5, 4995},
					},
				},
				{
					Query: `SELECT * FROM child WHERE id IN (SELECT v + 1 FROM ids) ORDER BY id, parent_id;`,
					Expected: []sql.Row{
						{43, 1, 43},
						{43, 2, 86},
						{43, 3, 129},
						{43, 4, 172},
						{43, 5, 215},
						{1000, 1, 1000},
						{1000, 2, 2000},
						{1000, 3, 3000},
						{1000, 4, 4000},
						{1000, 5, 5000},
					},
				},
				{
					Query: `SELECT * FROM child WHERE id IN (SELECT v FROM ids UNION SELECT 7::bigint) AND parent_id = 1 ORDER BY id, parent_id;`,
					Expected: []sql.Row{
						{7, 1, 7},
						{42, 1, 42},
						{999, 1, 999},
					},
				},
				{
					Query: `SELECT * FROM child WHERE n IN (SELECT id * 10 FROM parent) ORDER BY id, parent_id;`,
					Expected: []sql.Row{
						{2, 5, 10},
						{4, 5, 20},
						{5, 2, 10},
						{5, 4, 20},
						{6, 5, 30},
						{8, 5, 40},
						{10, 1, 10},
						{10, 2, 20},
						{10, 3, 30},
						{10, 4, 40},
						{10, 5, 50},
						{15, 2, 30},
						{20, 1, 20},
						{20, 2, 40},
						{25, 2, 50},
						{30, 1, 30},
						{40, 1, 40},
						{50, 1, 50},
					},
				},
				{
					Query: `SELECT * FROM child WHERE id IN (SELECT v FROM ids WHERE child.parent_id = 1) ORDER BY id, parent_id;`,
					Expected: []sql.Row{
						{42, 1, 42},
						{999, 1, 999},
					},
				},
				{
					Query:    `SELECT count(*) FROM child WHERE id NOT IN (SELECT v FROM ids WHERE v IS NOT NULL AND child.parent_id = 1);`,
					Expected: []sql.Row{{4998}},
				},
				{
					Query:    `SELECT count(*) FROM child WHERE id NOT IN (SELECT v FROM ids WHERE child.parent_id = 1);`,
					Expected: []sql.Row{{4000}},
				},
				{
					Query:       `SELECT * FROM child WHERE id IN (SELECT v FROM (VALUES ('42'::text)) AS ids(v));`,
					ExpectedErr: "operator does not exist",
				},
				{
					Query: `SELECT id, id IN (SELECT v FROM ids) FROM child WHERE parent_id = 1 AND id IN (1, 42) ORDER BY id;`,
					Expected: []sql.Row{
						{1, nil},
						{42, "t"},
					},
				},
				{
					Query: `SELECT * FROM child WHERE id IN (SELECT v FROM ids) AND parent_id IN (SELECT id FROM parent WHERE name = 'parent 3') ORDER BY id;`,
					Expected: []sql.Row{
						{42, 3, 126},
						{999, 3, 2997},
					},
				},
				{
					Query: `SELECT * FROM child WHERE id IN (SELECT v FROM ids) OR n = 5 ORDER BY id, parent_id;`,
					Expected: []sql.Row{
						{1, 5, 5},
						{5, 1, 5},
						{42, 1, 42},
						{42, 2, 84},
						{42, 3, 126},
						{42, 4, 168},
						{42, 5, 210},
						{999, 1, 999},
						{999, 2, 1998},
						{999, 3, 2997},
						{999, 4, 3996},
						{999, 5, 4995},
					},
				},
			},
		},
		{
			Name: "subquery equality",
			SetUpScript: []string{
				`CREATE TABLE test (id INT, c varchar);`,
				`INSERT INTO test VALUES (1, 'a'), (2, 'b'), (3, 'b');`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT * FROM test WHERE id = (SELECT id from test where id = 2);`,
					Expected: []sql.Row{{int32(2), "b"}},
				},
				{
					Skip:     true, // panic in equality func
					Query:    `SELECT (SELECT id from test where id = 2) = (SELECT id from test where id = 2);`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Skip:     true, // panic in equality func
					Query:    `SELECT (SELECT c from test where id = 2) = (SELECT c from test where id = 3);`,
					Expected: []sql.Row{{"t"}},
				},
				{
					Skip:     true, // panic in equality func
					Query:    `SELECT (SELECT c from test where id = 1) = (SELECT c from test where id = 2);`,
					Expected: []sql.Row{{"f"}},
				},
			},
		},
		{
			Name: "array flatten",
			SetUpScript: []string{
				`CREATE TABLE test (id INT, c varchar);`,
				`INSERT INTO test VALUES (1, 'a'), (2, 'b'), (3, 'c');`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT ARRAY(SELECT id FROM test order by 1);`,
					Expected: []sql.Row{
						{"{1,2,3}"},
					},
				},
				{
					Query: `SELECT ARRAY(SELECT c FROM test order by id limit 1);`,
					Expected: []sql.Row{
						{"{a}"},
					},
				},
				{
					Query: `SELECT ARRAY(SELECT c FROM test order by id desc);`,
					Expected: []sql.Row{
						{"{c,b,a}"},
					},
				},
				{
					Query:       `SELECT ARRAY(SELECT id, id FROM test order by 1);`,
					ExpectedErr: "only a single column subquery is supported",
				},
				{
					Query: `SELECT array_to_string(ARRAY(SELECT id FROM test order by 1), ',')`,
					Expected: []sql.Row{
						{"1,2,3"},
					},
				},
			},
		},
		{
			// https://github.com/dolthub/doltgresql/issues/3982
			Name: "outer filter pushed into derived table is evaluated after the derived table's filter",
			SetUpScript: []string{
				`CREATE TABLE t0 (a INT, b INT);`,
				`INSERT INTO t0 VALUES (1, NULL), (0, 0);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query:    `SELECT sub.a FROM (SELECT a, b FROM t0 WHERE b <> 0) sub WHERE (sub.a / sub.b) > 0;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT sub.a FROM (SELECT a, b FROM (SELECT a, b FROM t0 WHERE b IS NOT NULL) s1 WHERE b <> 0) sub WHERE (sub.a / sub.b) > 0;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `INSERT INTO t0 VALUES (4, 2), (-4, 2);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT sub.a FROM (SELECT a, b FROM t0 WHERE b <> 0) sub WHERE (sub.a / sub.b) > 0;`,
					Expected: []sql.Row{{4}},
				},
				{
					Query:       `SELECT sub.a FROM (SELECT a, b FROM t0) sub WHERE (sub.a / sub.b) > 0;`,
					ExpectedErr: "division by zero",
				},
			},
		},
	})
}

func TestSubqueryJoins(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "subquery join",
			SetUpScript: []string{
				"CREATE TABLE t1 (a int primary key);",
				"CREATE TABLE t2 (b int primary key);",
				"INSERT INTO t1 VALUES (1), (2), (3);",
				"INSERT INTO t2 VALUES (2), (3), (4);",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT
s1.a FROM (SELECT a from t1) s1
INNER JOIN t2 q1
ON q1.b = s1.a
ORDER BY 1;`,
					Expected: []sql.Row{
						{2},
						{3},
					},
				},
			},
		},
		{
			Name: "subquery join with aliased column",
			SetUpScript: []string{
				"CREATE TABLE t1 (a int primary key);",
				"CREATE TABLE t2 (b int primary key);",
				"INSERT INTO t1 VALUES (1), (2), (3);",
				"INSERT INTO t2 VALUES (2), (3), (4);",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT
s1.c FROM (SELECT a as c from t1) s1
INNER JOIN t2 q1
ON q1.b = s1.c
ORDER BY 1;`,
					Expected: []sql.Row{
						{2},
						{3},
					},
				},
			},
		},
		{
			Name: "subquery join with column renames",
			SetUpScript: []string{
				"CREATE TABLE t1 (a int primary key, b int);",
				"CREATE TABLE t2 (c int primary key);",
				"INSERT INTO t1 VALUES (1,10), (2,20), (3,30);",
				"INSERT INTO t2 VALUES (2), (3), (4);",
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT
s1.d FROM (SELECT b as f, a as g from t1) s1(d,e)
INNER JOIN t2 q1
ON q1.c = s1.e
ORDER BY 1;`,
					Expected: []sql.Row{
						{20},
						{30},
					},
				},
			},
		},
	})
}

func TestExistSubquery(t *testing.T) {
	RunScripts(t, []ScriptTest{
		{
			Name: "basic case",
			SetUpScript: []string{
				`CREATE TABLE test (id INT PRIMARY KEY);`,
				`INSERT INTO test VALUES (1), (3), (2);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT * FROM test WHERE EXISTS (SELECT 123);`,
					Expected: []sql.Row{
						{1},
						{2},
						{3},
					},
				},
				{
					Query:    `SELECT * FROM test WHERE NOT EXISTS (SELECT 123);`,
					Expected: []sql.Row{},
				},
				{
					Query: `SELECT 123 WHERE EXISTS (SELECT * FROM test);`,
					Expected: []sql.Row{
						{123},
					},
				},
				{
					Query:    `SELECT 123 WHERE EXISTS (SELECT * FROM test WHERE id > 10);`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT 123 WHERE NOT EXISTS (SELECT * FROM test);`,
					Expected: []sql.Row{},
				},
				{
					Query: `SELECT 123 WHERE NOT EXISTS (SELECT * FROM test WHERE id > 10);`,
					Expected: []sql.Row{
						{123},
					},
				},
			},
		},
		{
			Name: "correlated EXISTS decorrelates into a semi join",
			SetUpScript: []string{
				`CREATE TABLE a (id INT PRIMARY KEY, x INT);`,
				`CREATE TABLE b (id INT PRIMARY KEY, x INT);`,
				`INSERT INTO a VALUES (1,1),(2,2),(3,3);`,
				`INSERT INTO b VALUES (1,1),(2,2);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `EXPLAIN SELECT * FROM a WHERE EXISTS (SELECT 1 FROM b WHERE a.x = b.x);`,
					Expected: []sql.Row{
						{"SemiJoin"},
						{" ├─ a.x = b.x"},
						{" ├─ Table"},
						{" │   └─ name: a"},
						{" └─ Table"},
						{"     ├─ name: b"},
						{"     └─ columns: [x]"},
					},
				},
				{
					Query: `SELECT * FROM a WHERE EXISTS (SELECT 1 FROM b WHERE a.x = b.x) ORDER BY id;`,
					Expected: []sql.Row{
						{1, 1},
						{2, 2},
					},
				},
				{
					Query: `EXPLAIN SELECT * FROM a WHERE NOT EXISTS (SELECT 1 FROM b WHERE a.x = b.x);`,
					Expected: []sql.Row{
						{"Project"},
						{" ├─ columns: [a.id, a.x]"},
						{" └─ Filter"},
						{"     ├─ 1 IS NULL"},
						{"     └─ LeftOuterJoin"},
						{"         ├─ a.x = b.x"},
						{"         ├─ Table"},
						{"         │   └─ name: a"},
						{"         └─ Project"},
						{"             ├─ columns: [b.x, 1]"},
						{"             └─ Table"},
						{"                 ├─ name: b"},
						{"                 └─ columns: [x]"},
					},
				},
				{
					Query: `SELECT * FROM a WHERE NOT EXISTS (SELECT 1 FROM b WHERE a.x = b.x) ORDER BY id;`,
					Expected: []sql.Row{
						{3, 3},
					},
				},
			},
		},
		{
			Name: "Join and reference sanitized subquery/CTE columns",
			SetUpScript: []string{
				`CREATE TABLE t0 (f1 BOOLEAN, i INT);`,
				`INSERT INTO t0 VALUES (FALSE, 1), (TRUE, 2);`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `SELECT COALESCE(q0.sq_c0, TRUE) AS f1
FROM (SELECT ((CAST(NULL AS INT) IS DISTINCT FROM 2) AND (q1.f1 IS NOT NULL)) AS sq_c0 FROM t0 AS q1) AS q0(sq_c0)
INNER JOIN t0 AS q1 ON q0.sq_c0 = q1.f1;`,
					Expected: []sql.Row{{"t"}, {"t"}},
				},
				{
					Query:    `SELECT q0.sq_c0 FROM (SELECT (q1.f1 AND TRUE) AS sq_c0 FROM t0 AS q1) AS q0 INNER JOIN t0 AS q1 ON q0.sq_c0 = q1.f1 ORDER BY 1;`,
					Expected: []sql.Row{{"f"}, {"t"}},
				},
				{
					Query:    `SELECT q0.sq_c0 FROM (SELECT (q1.f1 OR FALSE) AS sq_c0 FROM t0 AS q1) AS q0 INNER JOIN t0 AS q1 ON q0.sq_c0 = q1.f1 ORDER BY 1;`,
					Expected: []sql.Row{{"f"}, {"t"}},
				},
				{
					Query:    `SELECT q0.sq_c0 FROM (SELECT (NOT q1.f1) AS sq_c0 FROM t0 AS q1) AS q0 INNER JOIN t0 AS q1 ON q0.sq_c0 = q1.f1 ORDER BY 1;`,
					Expected: []sql.Row{{"f"}, {"t"}},
				},
				{
					Query:    `SELECT q0.sq_c0 FROM (SELECT ('a' LIKE 'a') AS sq_c0 FROM t0 AS q1) AS q0 INNER JOIN t0 AS q1 ON q0.sq_c0 = q1.f1;`,
					Expected: []sql.Row{{"t"}, {"t"}},
				},
				{
					Query:    `SELECT q0.sq_c0 FROM t0 AS q1 INNER JOIN (SELECT (q1.f1 AND TRUE) AS sq_c0 FROM t0 AS q1) AS q0 ON q1.f1 = q0.sq_c0 ORDER BY 1;`,
					Expected: []sql.Row{{"f"}, {"t"}},
				},
				{
					Query:    `WITH q0 AS (SELECT (f1 AND TRUE) AS sq_c0 FROM t0) SELECT q0.sq_c0 FROM q0 INNER JOIN t0 AS q1 ON q0.sq_c0 = q1.f1 ORDER BY 1;`,
					Expected: []sql.Row{{"f"}, {"t"}},
				},
				{
					Query:    `SELECT b.sq_c0 FROM (SELECT a.sq_c0 FROM (SELECT (f1 AND TRUE) AS sq_c0 FROM t0) AS a) AS b INNER JOIN t0 ON b.sq_c0 = t0.f1 ORDER BY 1;`,
					Expected: []sql.Row{{"f"}, {"t"}},
				},
				{
					Query:    `SELECT q0.sq_c0 FROM (SELECT (f1 AND TRUE) AS sq_c0 FROM t0 UNION ALL SELECT (f1 OR FALSE) FROM t0) AS q0 INNER JOIN t0 ON q0.sq_c0 = t0.f1 ORDER BY 1;`,
					Expected: []sql.Row{{"f"}, {"f"}, {"t"}, {"t"}},
				},
				{
					Query:    `SELECT q0.c FROM (SELECT COALESCE(NULL, i) AS c FROM t0) AS q0 INNER JOIN t0 ON q0.c = t0.i ORDER BY 1;`,
					Expected: []sql.Row{{1}, {2}},
				},
				{
					Query:    `SELECT pg_typeof(COALESCE(q0.sq_c0, TRUE)) FROM (SELECT (f1 AND TRUE) AS sq_c0 FROM t0) AS q0 LIMIT 1;`,
					Expected: []sql.Row{{"boolean"}},
				},
				{
					Query:    `SELECT f1 FROM t0 WHERE f1 IN (SELECT (f1 AND TRUE) FROM t0) ORDER BY 1;`,
					Expected: []sql.Row{{"f"}, {"t"}},
				},
				{
					Query:    `SELECT q0.sq_c0, (SELECT count(*) FROM t0 AS t2 WHERE t2.f1 = q0.sq_c0) FROM (SELECT (f1 AND TRUE) AS sq_c0 FROM t0) AS q0 ORDER BY 1;`,
					Expected: []sql.Row{{"f", 1}, {"t", 1}},
				},
				{
					Query:    `SELECT (SELECT (SELECT count(*) FROM t0 AS t2 WHERE t2.f1 = q0.sq_c0) FROM (SELECT (f1 AND TRUE) AS sq_c0 FROM t0 WHERE i = 2) AS q0) FROM (SELECT 123 AS sq_c0) AS q0;`,
					Expected: []sql.Row{{1}},
				},
				{
					Query:    `SELECT q0.sq_c0, lat.cnt FROM (SELECT (f1 AND TRUE) AS sq_c0 FROM t0) AS q0, LATERAL (SELECT count(*) AS cnt FROM t0 AS t2 WHERE t2.f1 = q0.sq_c0) AS lat ORDER BY 1;`,
					Expected: []sql.Row{{"f", 1}, {"t", 1}},
				},
			},
		},
		{
			Name: "System table joins keep index lookups and local columns are not shadowed by outer scope",
			SetUpScript: []string{
				`CREATE TABLE h (id INT PRIMARY KEY, c TEXT);`,
				`CREATE INDEX idx_h_c ON h (c);`,
				`SELECT dolt_commit('-Am', 'init');`,
				`INSERT INTO h SELECT 1, commit_hash FROM dolt_log WHERE message = 'init';`,
				`INSERT INTO h VALUES (2, 'other');`,
				`SELECT dolt_commit('-Am', 'c2');`,
				`SELECT dolt_commit('--allow-empty', '-m', 'c3');`,
				`SELECT dolt_commit('--allow-empty', '-m', 'c4');`,
			},
			Assertions: []ScriptTestAssertion{
				{
					Query: `EXPLAIN SELECT h.id, l.message FROM h JOIN dolt_log l ON h.c = l.commit_hash;`,
					Expected: []sql.Row{
						{"Project"},
						{" ├─ columns: [h.id, message]"},
						{" └─ LookupJoin"},
						{"     ├─ Table"},
						{"     │   ├─ name: h"},
						{"     │   └─ columns: [id c]"},
						{"     └─ TableAlias(l)"},
						{"         └─ IndexedTableAccess(dolt_log)"},
						{"             ├─ index: [dolt_log.commit_hash]"},
						{"             ├─ columns: [commit_hash message]"},
						{"             └─ keys: h.c"},
					},
				},
				{
					Query: `EXPLAIN SELECT h.id, l.message FROM h JOIN dolt_log l ON h.c = l.commit_hash WHERE h.id = 1;`,
					Expected: []sql.Row{
						{"Project"},
						{" ├─ columns: [h.id, message]"},
						{" └─ LookupJoin"},
						{"     ├─ IndexedTableAccess(h)"},
						{"     │   ├─ index: [h.id]"},
						{"     │   ├─ filters: [{[1, 1]}]"},
						{"     │   └─ columns: [id c]"},
						{"     └─ TableAlias(l)"},
						{"         └─ IndexedTableAccess(dolt_log)"},
						{"             ├─ index: [dolt_log.commit_hash]"},
						{"             ├─ columns: [commit_hash message]"},
						{"             └─ keys: h.c"},
					},
				},
				{
					Query:    `SELECT h.id, l.message FROM h JOIN dolt_log l ON h.c = l.commit_hash WHERE h.id = 1;`,
					Expected: []sql.Row{{1, "init"}},
				},
				{
					Query:    `SELECT h.id, l.message FROM h JOIN dolt_log l ON h.c = l.message;`,
					Expected: []sql.Row{},
				},
				{
					Query:    `SELECT h.id, l.message FROM h JOIN dolt_log l ON h.id = l.commit_order WHERE h.id = 2;`,
					Expected: []sql.Row{{2, "CREATE DATABASE"}},
				},
				{
					Query:    `SELECT id, message FROM dolt_blame_h ORDER BY id;`,
					Expected: []sql.Row{{1, "c2"}, {2, "c2"}},
				},
				{
					Query: `EXPLAIN SELECT l.message, c.message FROM dolt_log l JOIN dolt_commits c ON c.commit_hash = l.commit_hash;`,
					Expected: []sql.Row{
						{"Project"},
						{" ├─ columns: [message, message]"},
						{" └─ LookupJoin"},
						{"     ├─ TableAlias(l)"},
						{"     │   └─ Table"},
						{"     │       ├─ name: dolt_log"},
						{"     │       └─ columns: [commit_hash message]"},
						{"     └─ TableAlias(c)"},
						{"         └─ IndexedTableAccess(dolt_commits)"},
						{"             ├─ index: [dolt_commits.commit_hash]"},
						{"             └─ keys: commit_hash"},
					},
				},
				{
					Query:    `SELECT count(*) FROM dolt_log l JOIN dolt_commits c ON c.commit_hash = l.commit_hash;`,
					Expected: []sql.Row{{6}},
				},
				{
					Query:    `SELECT (SELECT l.message FROM dolt_log l WHERE l.message = 'init' GROUP BY l.message) FROM (SELECT 1 AS message) l;`,
					Expected: []sql.Row{{"init"}},
				},
				{
					Query:    `SELECT l.message FROM (SELECT 1 AS message) l WHERE EXISTS (SELECT l.message FROM dolt_log l GROUP BY l.message HAVING l.message = 'init');`,
					Expected: []sql.Row{},
				},
			},
		},
	})
}
