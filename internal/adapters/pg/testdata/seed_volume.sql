-- Объём для ревью запросов (make db-explain): 2 мастера × ~5 лет — 3 000 клиентов, 4 500 приводов,
-- 40 000 заказов, 80 000 строк, 36 000 партий у каждого. Только для gearboxcrm_test: очищает данные.

TRUNCATE users, device_models RESTART IDENTITY CASCADE; DELETE FROM parts; DELETE FROM manufacturers WHERE id > 23;
INSERT INTO users (login, password_hash, display_name, role) VALUES ('m1','x','M1','admin'), ('m2','x','M2','master');
CREATE TEMP TABLE mids AS SELECT id, row_number() OVER (ORDER BY id) - 1 AS rn, count(*) OVER () AS n FROM manufacturers;
INSERT INTO device_models (manufacturer_id, name) SELECT m.id, 'Model ' || g FROM generate_series(1, 400) g JOIN mids m ON m.rn = g % m.n;
INSERT INTO parts (manufacturer_id, name, kind, category_code, unit)
SELECT (SELECT id FROM mids WHERE rn = g % n), 'Part ' || g,
       CASE WHEN g % 3 = 0 THEN 'consumable' ELSE 'component' END,
       CASE WHEN g % 3 = 0 THEN NULL ELSE (ARRAY['gears','piston','piston_head','cylinder','cylinder_head','nozzle','spring'])[1 + g % 7] END,
       CASE WHEN g % 3 = 0 THEN 'g' ELSE 'pcs' END
FROM generate_series(1, 600) g;
CREATE TEMP TABLE cparts AS SELECT id, row_number() OVER (ORDER BY id) - 1 AS rn, count(*) OVER () AS n FROM parts WHERE kind = 'component';
CREATE TEMP TABLE kparts AS SELECT id, row_number() OVER (ORDER BY id) - 1 AS rn, count(*) OVER () AS n FROM parts WHERE kind = 'consumable';
DO $$
DECLARE m int;
BEGIN
FOR m IN 1..2 LOOP
  INSERT INTO clients (master_id, first_name, last_name, phone, team)
  SELECT m, 'Имя' || g, 'Фамилия' || g, '+7900' || lpad((m * 100000 + g)::text, 7, '0'), 'Team ' || (g % 50) FROM generate_series(1, 3000) g;
  INSERT INTO devices (master_id, client_id, model_id) SELECT m, id, 1 + id % 400 FROM clients WHERE master_id = m;
  INSERT INTO devices (master_id, client_id, model_id) SELECT m, id, 1 + (id * 7) % 400 FROM clients WHERE master_id = m AND id % 2 = 0;
  INSERT INTO stock_items (master_id, part_id, sale_price, min_qty) SELECT m, id, 90000, 1000 FROM parts;
  INSERT INTO stock_lots (master_id, part_id, received_on, qty_received, qty_left, unit_cost)
  SELECT m, p.id, date '2021-11-01' + g * 30, 100000, 50000, 50000 FROM parts p, generate_series(0, 59) g;
  INSERT INTO orders (master_id, year, seq, client_id, device_id, status, received_on, issued_on, shots_since_last_visit, speed_before_mps, speed_after_mps)
  SELECT m, extract(year FROM x.d)::int, row_number() OVER (PARTITION BY extract(year FROM x.d) ORDER BY x.g), dv.client_id, dv.id,
         CASE WHEN x.g % 50 = 0 THEN 'cancelled' WHEN x.d > date '2026-11-10' THEN 'in_progress' ELSE 'issued' END, x.d,
         CASE WHEN x.g % 50 = 0 OR x.d > date '2026-11-10' THEN NULL ELSE x.d + 3 END, (x.g % 9) * 1000, 110, 120
  FROM (SELECT g, date '2021-11-22' + (g * 1826 / 40000) AS d, (g * 7919) % 4500 + 1 AS k FROM generate_series(1, 40000) g) x
  JOIN (SELECT id, client_id, row_number() OVER (ORDER BY id) AS rn FROM devices WHERE master_id = m) dv ON dv.rn = x.k;
  INSERT INTO order_counters (master_id, year, last_seq) SELECT m, year, max(seq) FROM orders WHERE master_id = m GROUP BY year;
  INSERT INTO order_lines (master_id, order_id, kind, name, qty, sale_price)
  SELECT m, id, 'service', 'Обслуживание', 1000, 200000 FROM orders WHERE master_id = m;
  INSERT INTO order_lines (master_id, order_id, kind, part_id, name, qty, sale_price)
  SELECT m, o.id, 'component', c.id, 'Part', 1000, 90000 FROM orders o JOIN cparts c ON c.rn = o.id % c.n WHERE o.master_id = m;
  INSERT INTO order_line_items (master_id, line_id, part_id, qty, cost)
  SELECT m, l.id, coalesce(l.part_id, k.id), 1000, 50000 FROM order_lines l JOIN kparts k ON k.rn = l.id % k.n WHERE l.master_id = m;
  INSERT INTO stock_moves (master_id, lot_id, kind, qty, unit_cost, order_item_id, at)
  SELECT m, fl.id, 'consume', -i.qty, 50000, i.id, o.received_on::timestamptz
  FROM order_line_items i JOIN order_lines l ON l.id = i.line_id JOIN orders o ON o.id = l.order_id
  JOIN (SELECT DISTINCT ON (part_id) part_id, id FROM stock_lots WHERE master_id = m ORDER BY part_id, id) fl ON fl.part_id = i.part_id
  WHERE i.master_id = m;
  INSERT INTO installations (master_id, device_id, part_id, qty, installed_on, installed_line_id, removed_on)
  SELECT m, o.device_id, l.part_id, 1000, o.issued_on, l.id, CASE WHEN l.id % 10 < 7 THEN o.issued_on + 90 END
  FROM order_lines l JOIN orders o ON o.id = l.order_id WHERE l.master_id = m AND l.kind = 'component' AND o.status = 'issued';
END LOOP;
END $$;
ANALYZE;
SELECT relname, n_live_tup FROM pg_stat_user_tables WHERE n_live_tup > 1000 ORDER BY n_live_tup DESC;
