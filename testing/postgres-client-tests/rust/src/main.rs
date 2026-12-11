use sqlx::Column;
use sqlx::Executor;
use sqlx::postgres::PgPoolOptions;
use sqlx::types::Uuid;
use sqlx::types::chrono::Utc;
use sqlx::types::chrono::DateTime;
use sqlx::types::chrono::NaiveDate;

#[derive(sqlx::FromRow)]
struct Event {
	id: sqlx::types::Uuid,
	created_at: DateTime<Utc>,
	event_date: Option<NaiveDate>,
}

#[tokio::main]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
	let mut args = std::env::args();
	let program = args.next().unwrap_or_else(|| "app".to_string());
	let user = args.next().ok_or_else(|| {
		format!("Usage: {program} <USER> <PORT>")
	})?;
	let port: u16 = args.next().ok_or_else(|| {
		format!("Usage: {program} <USER> <PORT>")
	})?.parse()?;
	let database_url = format!("postgresql://{user}:password@localhost:{port}/postgres");
	let pool = PgPoolOptions::new()
		.max_connections(5)
		.connect(&database_url)
		.await?;
 
	let exists: bool = sqlx::query_scalar("SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_tables WHERE tablename = $1);")
		.bind("test_table")
		.fetch_one(&pool)
		.await?;
	println!("exists={exists}");

	sqlx::query(r#"DROP TABLE IF EXISTS users, events, l, r, "a.b", a;"#)
		.execute(&pool)
		.await?;

	sqlx::query("CREATE TABLE users (id uuid default gen_random_uuid(), name text, email text);")
		.execute(&pool)
		.await?;

	sqlx::query("INSERT INTO users (name, email) VALUES ($1, $2)")
		.bind("Alice")
		.bind("alice@example.com")
		.execute(&pool)
		.await?;

	let some_uuid: Uuid = sqlx::query_scalar("SELECT id FROM users WHERE email = $1 LIMIT 1")
		.bind("alice@example.com")
		.fetch_one(&pool)
		.await?;

	sqlx::query("UPDATE users SET name = $1 WHERE id = $2")
		.bind("Bob")
		.bind(some_uuid)
		.execute(&pool)
		.await?;

	sqlx::query("CREATE TABLE events (id UUID PRIMARY KEY, created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), event_date DATE);")
		.execute(&pool)
		.await?;

	let some_id: Uuid = sqlx::query_scalar("INSERT INTO events (id, event_date) VALUES (gen_random_uuid(), '2026-02-12') RETURNING id;")
		.fetch_one(&pool)
		.await?;

	let __event = sqlx::query_as::<_, Event>("SELECT * FROM events WHERE id = $1")
		.bind(some_id)
		.fetch_one(&pool)
		.await?;

	// Verify Executor::describe(), which uses EXPLAIN (VERBOSE, FORMAT JSON) EXECUTE <stmt>
	// to inspect column metadata and outer-join nullability.
	let desc_simple = pool.describe("SELECT 1 AS value").await?;
	assert_eq!(desc_simple.columns().len(), 1);
	assert_eq!(desc_simple.columns()[0].name(), "value");

	let desc_param = pool
		.describe("SELECT id, name FROM users WHERE email = $1")
		.await?;
	assert_eq!(desc_param.columns().len(), 2);
	assert_eq!(desc_param.columns()[0].name(), "id");
	assert_eq!(desc_param.columns()[1].name(), "name");

	let desc_join = pool
		.describe("SELECT users.id, users.name, events.event_date FROM users LEFT JOIN events ON users.id = events.id")
		.await?;
	assert_eq!(desc_join.columns().len(), 3);
	assert_eq!(desc_join.nullable(2), Some(true));

	let desc_insert = pool
		.describe("INSERT INTO events (id, event_date) VALUES ($1, $2) RETURNING id")
		.await?;
	assert_eq!(desc_insert.columns().len(), 1);
	assert_eq!(desc_insert.columns()[0].name(), "id");

	sqlx::query("CREATE TABLE l (id INT PRIMARY KEY, v INT NOT NULL);")
		.execute(&pool)
		.await?;
	sqlx::query("CREATE TABLE r (id INT PRIMARY KEY, v INT NOT NULL);")
		.execute(&pool)
		.await?;
	sqlx::query(r#"CREATE TABLE "a.b" (c INT NOT NULL);"#)
		.execute(&pool)
		.await?;
	sqlx::query(r#"CREATE TABLE a ("b.c" INT NOT NULL);"#)
		.execute(&pool)
		.await?;

	// Aliased columns in a LEFT JOIN must not confuse nullability inference.
	let desc_aliased_join = pool
		.describe(r#"SELECT l.id AS "r.v", r.v AS joined FROM l LEFT JOIN r ON l.id = r.id"#)
		.await?;
	assert_eq!(desc_aliased_join.columns().len(), 2);
	assert_ne!(desc_aliased_join.nullable(0), Some(true));
	assert_eq!(desc_aliased_join.nullable(1), Some(true));

	// Derived table and CTE wrappers around a LEFT JOIN preserve outer-join nullability.
	let desc_derived_join = pool
		.describe("SELECT q.id, q.v FROM (SELECT l.id, r.v FROM l LEFT JOIN r ON l.id = r.id) q")
		.await?;
	assert_eq!(desc_derived_join.columns().len(), 2);
	assert_ne!(desc_derived_join.nullable(0), Some(true));
	assert_eq!(desc_derived_join.nullable(1), Some(true));

	let desc_cte_join = pool
		.describe("WITH q AS (SELECT l.id, r.v FROM l LEFT JOIN r ON l.id = r.id) SELECT q.id, q.v FROM q")
		.await?;
	assert_eq!(desc_cte_join.columns().len(), 2);
	assert_ne!(desc_cte_join.nullable(0), Some(true));
	assert_eq!(desc_cte_join.nullable(1), Some(true));

	// Quoted dotted identifiers stay distinct ("a.b".c vs a."b.c").
	let desc_dotted_join = pool
		.describe(r#"SELECT "a.b".c, a."b.c" FROM "a.b" LEFT JOIN a ON "a.b".c = a."b.c""#)
		.await?;
	assert_eq!(desc_dotted_join.columns().len(), 2);
	assert_ne!(desc_dotted_join.nullable(0), Some(true));
	assert_eq!(desc_dotted_join.nullable(1), Some(true));

	Ok(())
}
