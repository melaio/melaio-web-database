// Database logos, copied from dbx (apps/desktop/public/icons/database, Apache-2.0 —
// see public/dbicons/LICENSE.txt) and served from /dbicons. Keyed by a connection
// catalog product id or a driver; a name without an extension is an .svg.
const BASE = (import.meta.env.BASE_URL ?? "/") + "dbicons/";

const FILES: Record<string, string> = {
  postgres: "postgres", mysql: "mysql", mariadb: "mariadb", mssql: "sqlserver", oracle: "oracle",
  cockroachdb: "cockroachdb", tidb: "tidb", "tidb-cloud": "tidb", oceanbase: "oceanbase",
  clickhouse: "clickhouse", "clickhouse-cloud": "clickhouse", redshift: "redshift", doris: "doris", starrocks: "starrocks",
  snowflake: "snowflake", bigquery: "bigquery",
  mongodb: "mongodb", "mongodb-atlas": "mongodb",
  elasticsearch: "elasticsearch", "elastic-cloud": "elasticsearch",
  redis: "redis", cassandra: "cassandra", dynamodb: "dynamodb", questdb: "questdb",
  sqlite: "sqlite", duckdb: "duckdb", libsql: "turso.png",
};

/** The logo's URL for a product id or a driver; undefined when there is none. */
export function dbIconUrl(id?: string): string | undefined {
  const f = id ? FILES[id] : undefined;
  return f ? BASE + (f.includes(".") ? f : f + ".svg") : undefined;
}
