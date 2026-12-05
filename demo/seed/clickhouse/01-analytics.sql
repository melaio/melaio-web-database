-- Demo data for the Analytics connection: runs once, on an empty
-- demo-clickhouse volume. The default user has no password (like the demo Redis).

CREATE DATABASE IF NOT EXISTS analytics;

CREATE TABLE analytics.events (
    id           UInt64,
    occurred_at  DateTime,
    user_email   String,
    kind         LowCardinality(String),
    sku          LowCardinality(String),
    amount_cents UInt32
) ENGINE = MergeTree
ORDER BY (occurred_at, id);

INSERT INTO analytics.events VALUES
    (1,  now() - INTERVAL 6 DAY, 'linh@example.com', 'view',    'KB-001', 0),
    (2,  now() - INTERVAL 6 DAY, 'minh@example.com', 'view',    'MN-004', 0),
    (3,  now() - INTERVAL 6 DAY, 'linh@example.com', 'addtocart', 'KB-001', 0),
    (4,  now() - INTERVAL 5 DAY, 'an@example.com',  'view',    'CH-006', 0),
    (5,  now() - INTERVAL 5 DAY, 'linh@example.com', 'purchase', 'KB-001', 8900),
    (6,  now() - INTERVAL 4 DAY, 'huy@example.com', 'view',    'MN-003', 0),
    (7,  now() - INTERVAL 4 DAY, 'mai@example.com', 'purchase', 'LP-005', 4200),
    (8,  now() - INTERVAL 3 DAY, 'nam@example.com', 'view',    'DK-007', 0),
    (9,  now() - INTERVAL 3 DAY, 'emma@example.com', 'addtocart', 'HP-011', 0),
    (10, now() - INTERVAL 2 DAY, 'liam@example.com', 'purchase', 'HP-011', 11900),
    (11, now() - INTERVAL 2 DAY, 'sofia@example.com', 'view',   'SS-012', 0),
    (12, now() - INTERVAL 1 DAY, 'kenji@example.com', 'purchase', 'SS-012', 10900),
    (13, now() - INTERVAL 1 DAY, 'linh@example.com', 'view',    'CB-009', 0),
    (14, now() - INTERVAL 1 DAY, 'minh@example.com', 'purchase', 'CB-009', 2400),
    (15, now(),                  'mai@example.com', 'view',    'MN-004', 0);

CREATE TABLE analytics.orders (
    order_id    UInt64,
    placed_at   DateTime,
    country     LowCardinality(String),
    status      LowCardinality(String),
    total_cents UInt32
) ENGINE = MergeTree
ORDER BY (placed_at, order_id);

INSERT INTO analytics.orders VALUES
    (1001, now() - INTERVAL 21 DAY, 'VN', 'paid',      12400),
    (1002, now() - INTERVAL 19 DAY, 'VN', 'paid',       8900),
    (1003, now() - INTERVAL 17 DAY, 'VN', 'shipped',   14300),
    (1004, now() - INTERVAL 15 DAY, 'US', 'paid',      51900),
    (1005, now() - INTERVAL 13 DAY, 'VN', 'cancelled', 32900),
    (1006, now() - INTERVAL 11 DAY, 'US', 'shipped',   53800),
    (1007, now() - INTERVAL  9 DAY, 'IT', 'paid',      27700),
    (1008, now() - INTERVAL  7 DAY, 'JP', 'pending',    8900),
    (1009, now() - INTERVAL  5 DAY, 'VN', 'paid',      14100),
    (1010, now() - INTERVAL  4 DAY, 'US', 'shipped',   29100),
    (1011, now() - INTERVAL  3 DAY, 'IT', 'paid',      12400),
    (1012, now() - INTERVAL  2 DAY, 'VN', 'pending',   10900),
    (1013, now() - INTERVAL  1 DAY, 'US', 'paid',      32900),
    (1014, now() - INTERVAL 12 HOUR, 'VN', 'pending',   7900),
    (1015, now() - INTERVAL 3 HOUR, 'JP', 'paid',      51900);

CREATE VIEW analytics.revenue_by_country AS
SELECT country, count() AS orders, round(sum(total_cents) / 100, 2) AS revenue
FROM analytics.orders
GROUP BY country
ORDER BY revenue DESC;
