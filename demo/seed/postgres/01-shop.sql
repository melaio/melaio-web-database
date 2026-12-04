-- Demo data for the Shop connection: runs once, on an empty demo-pg volume.
-- Profiles: demo / demo (read-write), demo_ro / demo_ro (read only).

CREATE TABLE customers (
    id         BIGSERIAL PRIMARY KEY,
    name       TEXT NOT NULL,
    email      TEXT NOT NULL UNIQUE,
    country    TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE products (
    id          BIGSERIAL PRIMARY KEY,
    sku         TEXT NOT NULL UNIQUE,
    name        TEXT NOT NULL,
    category    TEXT NOT NULL,
    price_cents INTEGER NOT NULL CHECK (price_cents >= 0),
    stock       INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE orders (
    id          BIGSERIAL PRIMARY KEY,
    customer_id BIGINT NOT NULL REFERENCES customers (id),
    status      TEXT NOT NULL DEFAULT 'pending',
    placed_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE order_items (
    order_id         BIGINT NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    product_id       BIGINT NOT NULL REFERENCES products (id),
    quantity         INTEGER NOT NULL CHECK (quantity > 0),
    unit_price_cents INTEGER NOT NULL,
    PRIMARY KEY (order_id, product_id)
);

CREATE INDEX orders_customer ON orders (customer_id);
CREATE INDEX orders_status ON orders (status);

INSERT INTO customers (name, email, country) VALUES
    ('Linh Nguyen', 'linh@example.com', 'VN'),
    ('Minh Tran', 'minh@example.com', 'VN'),
    ('An Pham', 'an@example.com', 'VN'),
    ('Huy Le', 'huy@example.com', 'VN'),
    ('Mai Vo', 'mai@example.com', 'VN'),
    ('Nam Dang', 'nam@example.com', 'VN'),
    ('Emma Wilson', 'emma@example.com', 'US'),
    ('Liam Carter', 'liam@example.com', 'US'),
    ('Sofia Rossi', 'sofia@example.com', 'IT'),
    ('Kenji Sato', 'kenji@example.com', 'JP');

INSERT INTO products (sku, name, category, price_cents, stock) VALUES
    ('KB-001', 'Mechanical keyboard', 'Accessories', 8900, 42),
    ('MS-002', 'Wireless mouse', 'Accessories', 3500, 120),
    ('MN-003', '27-inch monitor', 'Displays', 24900, 18),
    ('MN-004', '34-inch ultrawide', 'Displays', 51900, 7),
    ('LP-005', 'Laptop stand', 'Desk', 4200, 64),
    ('CH-006', 'Ergonomic chair', 'Desk', 32900, 12),
    ('DK-007', 'Standing desk', 'Desk', 45900, 9),
    ('HD-008', 'USB-C hub', 'Adapters', 5900, 75),
    ('CB-009', 'USB-C cable 2 m', 'Adapters', 1200, 300),
    ('WC-010', 'HD webcam', 'Audio & video', 7900, 31),
    ('HP-011', 'Noise-cancelling headset', 'Audio & video', 11900, 24),
    ('SS-012', 'Portable SSD 1 TB', 'Storage', 10900, 40);

INSERT INTO orders (customer_id, status, placed_at) VALUES
    (1, 'paid', now() - interval '21 days'),
    (2, 'paid', now() - interval '19 days'),
    (3, 'shipped', now() - interval '17 days'),
    (4, 'paid', now() - interval '15 days'),
    (5, 'cancelled', now() - interval '13 days'),
    (6, 'shipped', now() - interval '11 days'),
    (7, 'paid', now() - interval '9 days'),
    (8, 'pending', now() - interval '7 days'),
    (9, 'paid', now() - interval '5 days'),
    (10, 'shipped', now() - interval '4 days'),
    (1, 'paid', now() - interval '3 days'),
    (3, 'pending', now() - interval '2 days'),
    (5, 'paid', now() - interval '1 day'),
    (7, 'pending', now() - interval '12 hours'),
    (9, 'paid', now() - interval '3 hours');

INSERT INTO order_items (order_id, product_id, quantity, unit_price_cents) VALUES
    (1, 1, 1, 8900), (1, 2, 1, 3500), (1, 8, 1, 5900),
    (2, 3, 2, 24900), (2, 5, 2, 4200),
    (3, 11, 1, 11900), (3, 9, 2, 1200),
    (4, 4, 1, 51900),
    (5, 6, 1, 32900),
    (6, 7, 1, 45900), (6, 10, 1, 7900),
    (7, 12, 2, 10900), (7, 8, 1, 5900),
    (8, 1, 1, 8900),
    (9, 2, 3, 3500), (9, 9, 3, 1200),
    (10, 3, 1, 24900), (10, 5, 1, 4200),
    (11, 11, 1, 11900),
    (12, 12, 1, 10900),
    (13, 6, 1, 32900),
    (14, 10, 1, 7900), (14, 2, 1, 3500),
    (15, 4, 1, 51900);

CREATE VIEW order_totals AS
SELECT o.id, c.name AS customer, o.status, o.placed_at,
       SUM(i.quantity * i.unit_price_cents) AS total_cents
FROM orders o
JOIN customers c ON c.id = o.customer_id
JOIN order_items i ON i.order_id = o.id
GROUP BY o.id, c.name, o.status, o.placed_at;

CREATE ROLE demo_ro LOGIN PASSWORD 'demo_ro';
GRANT CONNECT ON DATABASE shop TO demo_ro;
GRANT USAGE ON SCHEMA public TO demo_ro;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO demo_ro;

-- A second and third database, so the tree shows more than Shop.
CREATE DATABASE analytics;
\connect analytics
CREATE TABLE events (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL,
    user_id     BIGINT,
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE page_views (
    id        BIGSERIAL PRIMARY KEY,
    path      TEXT NOT NULL,
    referrer  TEXT,
    viewed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO events (name, user_id, occurred_at) VALUES
    ('sign_in', 1, now() - interval '8 hours'),
    ('query_run', 2, now() - interval '7 hours'),
    ('export_csv', 3, now() - interval '6 hours'),
    ('sign_in', 4, now() - interval '5 hours'),
    ('table_browse', 1, now() - interval '4 hours'),
    ('query_run', 6, now() - interval '3 hours'),
    ('import', 7, now() - interval '2 hours'),
    ('sign_in', 9, now() - interval '1 hour'),
    ('query_run', 10, now() - interval '40 minutes'),
    ('export_json', 5, now() - interval '12 minutes');
INSERT INTO page_views (path, referrer, viewed_at) VALUES
    ('/databases/shop', '/', now() - interval '6 hours'),
    ('/databases/analytics', '/databases/shop', now() - interval '5 hours'),
    ('/tables/orders', '/databases/shop', now() - interval '4 hours'),
    ('/tables/customers', '/tables/orders', now() - interval '4 hours'),
    ('/query/shop', '/', now() - interval '3 hours'),
    ('/databases/warehouse', '/', now() - interval '2 hours'),
    ('/tables/inventory', '/databases/warehouse', now() - interval '90 minutes'),
    ('/query/analytics', '/', now() - interval '45 minutes'),
    ('/tables/events', '/databases/analytics', now() - interval '20 minutes'),
    ('/databases/shop', '/', now() - interval '5 minutes');
GRANT CONNECT ON DATABASE analytics TO demo_ro;
GRANT USAGE ON SCHEMA public TO demo_ro;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO demo_ro;

CREATE DATABASE warehouse;
\connect warehouse
CREATE TABLE warehouses (
    id       BIGSERIAL PRIMARY KEY,
    code     TEXT NOT NULL UNIQUE,
    city     TEXT NOT NULL,
    capacity INTEGER NOT NULL
);
CREATE TABLE inventory (
    warehouse_id BIGINT NOT NULL REFERENCES warehouses (id),
    sku          TEXT NOT NULL,
    quantity     INTEGER NOT NULL,
    PRIMARY KEY (warehouse_id, sku)
);
INSERT INTO warehouses (code, city, capacity) VALUES
    ('HCM-1', 'Ho Chi Minh City', 12000),
    ('HN-1', 'Ha Noi', 9000),
    ('DN-1', 'Da Nang', 5000),
    ('SG-2', 'Singapore', 15000);
INSERT INTO inventory (warehouse_id, sku, quantity) VALUES
    (1, 'KB-001', 420), (1, 'MS-002', 1200), (1, 'MN-003', 180),
    (2, 'KB-001', 150), (2, 'CH-006', 60), (2, 'DK-007', 45),
    (3, 'LP-005', 320), (3, 'HD-008', 410), (3, 'CB-009', 900),
    (4, 'MN-004', 70), (4, 'SS-012', 260), (4, 'HP-011', 130);
GRANT CONNECT ON DATABASE warehouse TO demo_ro;
GRANT USAGE ON SCHEMA public TO demo_ro;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO demo_ro;
