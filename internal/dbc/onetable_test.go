// SPDX-License-Identifier: Apache-2.0

package dbc

import "testing"

// Spec P5, US-P5.3.1 AC4: only a SELECT of exactly one table is named; joins,
// set operations, subqueries, CTEs and second tables are not.
func TestSingleTable(t *testing.T) {
	for _, tc := range []struct {
		sql, driver   string
		schema, table string
		ok            bool
	}{
		{"SELECT * FROM orders", Postgres, "", "orders", true},
		{"select id, amount from public.orders where status <> 'join' order by id limit 10", Postgres, "public", "orders", true},
		{"-- the orders\nSELECT id FROM \"Order Items\" o WHERE o.id > 1", Postgres, "", "Order Items", true},
		{"SELECT id FROM `shop`.`orders`", MySQL, "shop", "orders", true},
		{"SELECT id FROM main.widget;", SQLite, "main", "widget", true},
		{"SELECT id FROM db.public.orders", Postgres, "public", "orders", true},
		{"SELECT 'from x' AS a FROM orders", Postgres, "", "orders", true},
		{"SELECT 1", Postgres, "", "", false},
		{"SELECT * FROM orders o JOIN users u ON u.id = o.user_id", Postgres, "", "", false},
		{"SELECT * FROM orders, users", Postgres, "", "", false},
		{"SELECT * FROM orders UNION SELECT * FROM old_orders", Postgres, "", "", false},
		{"SELECT * FROM orders WHERE id IN (SELECT order_id FROM items)", Postgres, "", "", false},
		{"WITH x AS (SELECT * FROM orders) SELECT * FROM x", Postgres, "", "", false},
		{"SELECT * FROM generate_series(1, 3)", Postgres, "", "", false},
		{"SELECT * FROM (SELECT 1) t", Postgres, "", "", false},
		{"UPDATE orders SET a = 1", Postgres, "", "", false},
		{"SELECT extract(year FROM ts) FROM orders", Postgres, "", "", false},
	} {
		schema, table, ok := SingleTable(tc.sql, tc.driver)
		if ok != tc.ok || schema != tc.schema || table != tc.table {
			t.Errorf("%q: %q %q %v", tc.sql, schema, table, ok)
		}
	}
}
