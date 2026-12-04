// The databases the New connection picker offers, by category: the engines
// Melaio talks to, and the products built on them (Supabase is PostgreSQL,
// PlanetScale is MySQL…) with their usual settings filled in. Those marked
// soon need a driver of their own — shown, not offered yet.
import type { DBDriver } from "./types";

export type DBCategory = "relational" | "cloud" | "distributed" | "analytics" | "document" | "keyvalue" | "object" | "timeseries" | "embedded";

export const DB_CATEGORIES: { id: DBCategory; label: string }[] = [
  { id: "relational", label: "Relational" },
  { id: "cloud", label: "Cloud SQL" },
  { id: "distributed", label: "Distributed SQL" },
  { id: "analytics", label: "Analytics & warehouses" },
  { id: "document", label: "Document & search" },
  { id: "keyvalue", label: "Key-value & cache" },
  { id: "object", label: "Object storage" },
  { id: "timeseries", label: "Time series & streaming" },
  { id: "embedded", label: "Embedded & files" },
];

/** A database to pick: the engine it speaks (none: soon), what's filled in (port, params, user, database), host: the placeholder
 *  of a cloud service's host (the field starts empty), tip: a line under the editor's title, mono / color: its badge. */
export interface DBProduct {
  id: string; label: string; driver?: DBDriver; cats: DBCategory[]; blurb: string; mono: string; color: string;
  port?: number; params?: Record<string, string>; user?: string; database?: string; host?: string; tip?: string; soon?: boolean;
}

const PG_REQ = { sslmode: "require" };

export const DB_PRODUCTS: DBProduct[] = [
  // Relational
  { id: "postgres", label: "PostgreSQL", driver: "postgres", cats: ["relational"], mono: "PG", color: "#336791", blurb: "The open-source relational database — any server, local or hosted." },
  { id: "mysql", label: "MySQL", driver: "mysql", cats: ["relational"], mono: "MY", color: "#c77d1a", blurb: "MySQL 5.7 and 8 — local or hosted." },
  { id: "mariadb", label: "MariaDB", driver: "mysql", cats: ["relational"], mono: "MA", color: "#1f305f", blurb: "MariaDB over the MySQL protocol." },
  { id: "greenplum", label: "Greenplum", driver: "postgres", cats: ["relational", "analytics"], mono: "GP", color: "#2b8a3e", database: "postgres", blurb: "MPP warehouse on PostgreSQL — connect to the coordinator." },
  { id: "mssql", label: "SQL Server", cats: ["relational"], mono: "MS", color: "#a91d22", soon: true, blurb: "Microsoft SQL Server and Azure SQL — needs its own driver." },
  { id: "oracle", label: "Oracle", cats: ["relational"], mono: "OR", color: "#c74634", soon: true, blurb: "Oracle Database — needs its own driver." },

  // Cloud SQL
  { id: "supabase", label: "Supabase", driver: "postgres", cats: ["cloud"], mono: "SB", color: "#249361", user: "postgres", database: "postgres", params: PG_REQ, host: "db.<project>.supabase.co",
    blurb: "Supabase's PostgreSQL — TLS on.", tip: "Copy the host from Project Settings → Database. The pooler (aws-0-….pooler.supabase.com, port 6543, user postgres.<project>) has an IPv4 address." },
  { id: "neon", label: "Neon", driver: "postgres", cats: ["cloud"], mono: "NE", color: "#00a67e", database: "neondb", params: PG_REQ, host: "ep-….neon.tech",
    blurb: "Serverless PostgreSQL — TLS on.", tip: "Paste the connection string from the Neon console on the URI tab — it fills in everything." },
  { id: "rds-postgres", label: "Amazon RDS / Aurora PostgreSQL", driver: "postgres", cats: ["cloud"], mono: "RP", color: "#dd6b10", database: "postgres", params: PG_REQ, host: "<db>.<id>.<region>.rds.amazonaws.com",
    blurb: "AWS-hosted PostgreSQL — TLS on.", tip: "A private instance is reached through an SSH host (a bastion) — set it on the SSH tunnel page." },
  { id: "rds-mysql", label: "Amazon RDS / Aurora MySQL", driver: "mysql", cats: ["cloud"], mono: "RM", color: "#dd6b10", params: { tls: "preferred" }, host: "<db>.<id>.<region>.rds.amazonaws.com",
    blurb: "AWS-hosted MySQL and MariaDB.", tip: "A private instance is reached through an SSH host (a bastion) — set it on the SSH tunnel page." },
  { id: "cloudsql-postgres", label: "Google Cloud SQL / AlloyDB (PostgreSQL)", driver: "postgres", cats: ["cloud"], mono: "GP", color: "#4285f4", database: "postgres", params: PG_REQ, host: "public IP of the instance",
    blurb: "Google-hosted PostgreSQL — TLS on.", tip: "Use the instance's public IP with an authorized network, or the Cloud SQL Auth Proxy on localhost." },
  { id: "cloudsql-mysql", label: "Google Cloud SQL (MySQL)", driver: "mysql", cats: ["cloud"], mono: "GM", color: "#4285f4", params: { tls: "preferred" }, host: "public IP of the instance",
    blurb: "Google-hosted MySQL.", tip: "Use the instance's public IP with an authorized network, or the Cloud SQL Auth Proxy on localhost." },
  { id: "azure-postgres", label: "Azure Database for PostgreSQL", driver: "postgres", cats: ["cloud"], mono: "AP", color: "#0078d4", database: "postgres", params: PG_REQ, host: "<server>.postgres.database.azure.com",
    blurb: "Microsoft-hosted PostgreSQL — TLS on." },
  { id: "azure-mysql", label: "Azure Database for MySQL", driver: "mysql", cats: ["cloud"], mono: "AM", color: "#0078d4", params: { tls: "true" }, host: "<server>.mysql.database.azure.com",
    blurb: "Microsoft-hosted MySQL — TLS on." },
  { id: "planetscale", label: "PlanetScale", driver: "mysql", cats: ["cloud", "distributed"], mono: "PS", color: "#000000", params: { tls: "true" }, host: "aws.connect.psdb.cloud",
    blurb: "Vitess-based MySQL — TLS on.", tip: "Make a password in the PlanetScale console (Connect) — it shows the host, user and password." },
  { id: "digitalocean-postgres", label: "DigitalOcean PostgreSQL", driver: "postgres", cats: ["cloud"], mono: "DO", color: "#0069ff", port: 25060, user: "doadmin", database: "defaultdb", params: PG_REQ, host: "<cluster>.db.ondigitalocean.com",
    blurb: "Managed PostgreSQL on DigitalOcean — TLS on." },
  { id: "timescale-cloud", label: "Timescale Cloud", driver: "postgres", cats: ["cloud", "timeseries"], mono: "TC", color: "#fdb515", user: "tsdbadmin", database: "tsdb", params: PG_REQ, host: "<service>.tsdb.cloud.timescale.com",
    blurb: "Hosted TimescaleDB — TLS on." },

  // Distributed SQL
  { id: "cockroachdb", label: "CockroachDB", driver: "postgres", cats: ["distributed"], mono: "CR", color: "#6933ff", port: 26257, user: "root", database: "defaultdb", params: PG_REQ,
    blurb: "Distributed SQL over the PostgreSQL protocol — TLS on.", tip: "A local insecure node: set SSL mode to disable on the TLS page." },
  { id: "yugabytedb", label: "YugabyteDB", driver: "postgres", cats: ["distributed"], mono: "YB", color: "#ff6e42", port: 5433, user: "yugabyte", database: "yugabyte",
    blurb: "Distributed PostgreSQL (YSQL)." },
  { id: "tidb", label: "TiDB", driver: "mysql", cats: ["distributed"], mono: "Ti", color: "#dc150b", port: 4000, user: "root", blurb: "Distributed SQL over the MySQL protocol." },
  { id: "tidb-cloud", label: "TiDB Cloud", driver: "mysql", cats: ["cloud", "distributed"], mono: "TC", color: "#dc150b", port: 4000, params: { tls: "true" }, host: "gateway01.<region>.prod.aws.tidbcloud.com",
    blurb: "Serverless TiDB — TLS on.", tip: "The user looks like <prefix>.root — copy it from Connect in the console." },
  { id: "singlestore", label: "SingleStore", driver: "mysql", cats: ["distributed", "analytics"], mono: "S2", color: "#aa00ff", blurb: "SingleStore over the MySQL protocol." },
  { id: "oceanbase", label: "OceanBase (MySQL mode)", driver: "mysql", cats: ["distributed"], mono: "OB", color: "#006aff", port: 2881, blurb: "OceanBase's MySQL mode — user like root@tenant." },

  // Analytics & warehouses
  { id: "clickhouse", label: "ClickHouse", driver: "clickhouse", cats: ["analytics"], mono: "CH", color: "#c99a06", blurb: "ClickHouse over its native protocol — port 9000." },
  { id: "clickhouse-cloud", label: "ClickHouse Cloud", driver: "clickhouse", cats: ["analytics", "cloud"], mono: "CC", color: "#c99a06", port: 9440, user: "default", params: { secure: "true" }, host: "<id>.<region>.aws.clickhouse.cloud",
    blurb: "Hosted ClickHouse — native protocol with TLS (9440)." },
  { id: "redshift", label: "Amazon Redshift", driver: "postgres", cats: ["analytics", "cloud"], mono: "RS", color: "#8c4fff", port: 5439, database: "dev", params: PG_REQ, host: "<cluster>.<id>.<region>.redshift.amazonaws.com",
    blurb: "PostgreSQL protocol — queries run; some structure details may be missing." },
  { id: "doris", label: "Apache Doris", driver: "mysql", cats: ["analytics"], mono: "DR", color: "#5b5bd6", port: 9030, user: "root", blurb: "Real-time analytics over the MySQL protocol (FE port 9030)." },
  { id: "starrocks", label: "StarRocks", driver: "mysql", cats: ["analytics"], mono: "SR", color: "#1c64f2", port: 9030, user: "root", blurb: "Analytics over the MySQL protocol (FE port 9030)." },
  { id: "snowflake", label: "Snowflake", cats: ["analytics", "cloud"], mono: "SF", color: "#29b5e8", soon: true, blurb: "Cloud warehouse — needs its own driver." },
  { id: "bigquery", label: "BigQuery", cats: ["analytics", "cloud"], mono: "BQ", color: "#4285f4", soon: true, blurb: "Google's warehouse — needs its own driver." },

  // Document & search
  { id: "mongodb", label: "MongoDB", driver: "mongodb", cats: ["document"], mono: "MG", color: "#13aa52", blurb: "A server, a replica set or a sharded cluster." },
  { id: "mongodb-atlas", label: "MongoDB Atlas", driver: "mongodb", cats: ["document", "cloud"], mono: "AT", color: "#13aa52", params: { srv: "true" }, host: "cluster0.<id>.mongodb.net",
    blurb: "Hosted MongoDB — SRV, TLS on.", tip: "Paste the mongodb+srv:// string from Connect → Drivers on the URI tab." },
  { id: "documentdb", label: "Amazon DocumentDB", driver: "mongodb", cats: ["document", "cloud"], mono: "DD", color: "#dd6b10", params: { tls: "true", retryWrites: "false" }, host: "<cluster>.<id>.<region>.docdb.amazonaws.com",
    blurb: "MongoDB-compatible on AWS — TLS on, no retryable writes.", tip: "Set the CA file (global-bundle.pem from AWS) on the TLS page; reach it through an SSH host in its VPC." },
  { id: "elasticsearch", label: "Elasticsearch", driver: "elasticsearch", cats: ["document"], mono: "ES", color: "#00bfb3", blurb: "Search and analytics over HTTP — port 9200." },
  { id: "elastic-cloud", label: "Elastic Cloud", driver: "elasticsearch", cats: ["document", "cloud"], mono: "EC", color: "#00bfb3", port: 443, params: { tls: "true" }, host: "<deployment>.es.<region>.cloud.es.io",
    blurb: "Hosted Elasticsearch — HTTPS." },
  { id: "opensearch", label: "OpenSearch", driver: "elasticsearch", cats: ["document"], mono: "OS", color: "#005eb8", params: { tls: "true" }, blurb: "OpenSearch over its REST API — HTTPS.", tip: "A local demo cluster's certificate is self-signed: tick Skip verification on the TLS page." },
  { id: "aws-opensearch", label: "Amazon OpenSearch Service", driver: "elasticsearch", cats: ["document", "cloud"], mono: "AO", color: "#dd6b10", port: 443, params: { tls: "true" }, host: "search-<domain>-<id>.<region>.es.amazonaws.com",
    blurb: "OpenSearch on AWS — HTTPS, basic auth." },

  // Object storage (S3 and the services that speak its API)
  { id: "s3", label: "Amazon S3", driver: "s3", cats: ["object", "cloud"], mono: "S3", color: "#3f8624",
    blurb: "AWS S3 — access keys, a profile, SSO, an assumed role or this machine's credentials." },
  { id: "minio", label: "MinIO", driver: "s3", cats: ["object"], mono: "MI", color: "#c72c48", params: { pathStyle: "true", region: "us-east-1" }, host: "http://localhost:9000",
    blurb: "S3-compatible, self-hosted — path-style." },
  { id: "cloudflare-r2", label: "Cloudflare R2", driver: "s3", cats: ["object", "cloud"], mono: "R2", color: "#f38020", params: { region: "auto" }, host: "https://<account>.r2.cloudflarestorage.com",
    blurb: "S3-compatible object storage — region auto.", tip: "Make an R2 API token (Access key ID and secret) in the Cloudflare dashboard." },
  { id: "wasabi", label: "Wasabi", driver: "s3", cats: ["object", "cloud"], mono: "WA", color: "#00ce3e", host: "https://s3.<region>.wasabisys.com",
    blurb: "S3-compatible hot storage." },

  // Key-value & cache
  { id: "redis", label: "Redis", driver: "redis", cats: ["keyvalue"], mono: "RD", color: "#d82c20", blurb: "Keys, values, Pub/Sub — port 6379." },
  { id: "valkey", label: "Valkey", driver: "redis", cats: ["keyvalue"], mono: "VK", color: "#1a2f6b", blurb: "The open-source Redis fork." },
  { id: "dragonfly", label: "Dragonfly", driver: "redis", cats: ["keyvalue"], mono: "DF", color: "#5f3dc4", blurb: "Redis-compatible in-memory store." },
  { id: "keydb", label: "KeyDB", driver: "redis", cats: ["keyvalue"], mono: "KD", color: "#e8590c", blurb: "Multithreaded Redis fork." },
  { id: "upstash", label: "Upstash Redis", driver: "redis", cats: ["keyvalue", "cloud"], mono: "UP", color: "#00e9a3", params: { tls: "true" }, user: "default", host: "<name>.upstash.io",
    blurb: "Serverless Redis — TLS on." },
  { id: "elasticache", label: "Amazon ElastiCache", driver: "redis", cats: ["keyvalue", "cloud"], mono: "EC", color: "#dd6b10", host: "<cluster>.<id>.cache.amazonaws.com",
    blurb: "Redis / Valkey on AWS.", tip: "It lives in a VPC: reach it through an SSH host there. With in-transit encryption, turn TLS on." },
  { id: "cassandra", label: "Cassandra / ScyllaDB", cats: ["keyvalue", "distributed"], mono: "CA", color: "#1287b1", soon: true, blurb: "Wide-column stores (CQL) — needs its own driver." },
  { id: "dynamodb", label: "DynamoDB", cats: ["keyvalue", "cloud"], mono: "DY", color: "#4053d6", soon: true, blurb: "AWS key-value — needs its own driver." },

  // Time series & streaming
  { id: "timescaledb", label: "TimescaleDB", driver: "postgres", cats: ["timeseries"], mono: "TS", color: "#fdb515", blurb: "Time series on PostgreSQL." },
  { id: "questdb", label: "QuestDB", driver: "postgres", cats: ["timeseries"], mono: "QD", color: "#d14671", port: 8812, user: "admin", database: "qdb", blurb: "PostgreSQL protocol (port 8812) — queries run; some structure details may be missing." },
  { id: "materialize", label: "Materialize", driver: "postgres", cats: ["timeseries"], mono: "MZ", color: "#472f85", port: 6875, user: "materialize", database: "materialize", blurb: "Streaming SQL over the PostgreSQL protocol." },
  { id: "risingwave", label: "RisingWave", driver: "postgres", cats: ["timeseries"], mono: "RW", color: "#005eec", port: 4566, user: "root", database: "dev", blurb: "Streaming SQL over the PostgreSQL protocol." },

  // Embedded & files
  { id: "sqlite", label: "SQLite", driver: "sqlite", cats: ["embedded"], mono: "SL", color: "#0f8a6b", blurb: "A database file on this Mac." },
  { id: "duckdb", label: "DuckDB", cats: ["embedded", "analytics"], mono: "DK", color: "#e8b10e", soon: true, blurb: "In-process analytics — needs its own driver." },
  { id: "libsql", label: "libSQL / Turso", cats: ["embedded", "cloud"], mono: "TU", color: "#4ff8d2", soon: true, blurb: "SQLite over the network — needs its own driver." },
];

/** A connection's product: its flavor, else its engine's own entry. */
export function productOf(e: { driver?: DBDriver; flavor?: string }): DBProduct | undefined {
  return (e.flavor && DB_PRODUCTS.find((p) => p.id === e.flavor && p.driver === e.driver)) || DB_PRODUCTS.find((p) => p.id === e.driver);
}

/** The product a pasted host belongs to (its cloud's domain), if any. */
const HOSTS: [RegExp, string | ((d?: DBDriver) => string | undefined)][] = [
  [/supabase\.(co|com)$/i, "supabase"],
  [/neon\.tech$/i, "neon"],
  [/psdb\.cloud$/i, "planetscale"],
  [/tidbcloud\.com$/i, "tidb-cloud"],
  [/cockroachlabs\.cloud$/i, "cockroachdb"],
  [/clickhouse\.cloud$/i, "clickhouse-cloud"],
  [/mongodb\.net$/i, "mongodb-atlas"],
  [/docdb\.amazonaws\.com$/i, "documentdb"],
  [/redshift\.amazonaws\.com$/i, "redshift"],
  [/cache\.amazonaws\.com$/i, "elasticache"],
  [/es\.amazonaws\.com$/i, "aws-opensearch"],
  [/rds\.amazonaws\.com$/i, (d) => (d === "mysql" ? "rds-mysql" : d === "postgres" ? "rds-postgres" : undefined)],
  [/postgres\.database\.azure\.com$/i, "azure-postgres"],
  [/mysql\.database\.azure\.com$/i, "azure-mysql"],
  [/ondigitalocean\.com$/i, (d) => (d === "postgres" ? "digitalocean-postgres" : undefined)],
  [/timescale\.com$/i, "timescale-cloud"],
  [/upstash\.io$/i, "upstash"],
  [/(cloud\.es\.io|elastic-cloud\.com)$/i, "elastic-cloud"],
];

export function productOfHost(host: string, driver?: DBDriver): string | undefined {
  const h = host.split(",")[0].replace(/:\d+$/, "").trim();
  for (const [re, id] of HOSTS) {
    if (!re.test(h)) continue;
    const found = typeof id === "string" ? id : id(driver);
    if (found && DB_PRODUCTS.some((p) => p.id === found && p.driver === driver)) return found;
  }
  return undefined;
}
