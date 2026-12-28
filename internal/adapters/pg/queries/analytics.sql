-- name: MonthlyFinance :many
-- Выручка и себестоимость выданных заказов по месяцам выдачи.
SELECT date_trunc('month', o.issued_on)::date AS month,
       count(*)::int AS orders,
       coalesce(sum((SELECT sum(round(l.sale_price::numeric * l.qty / 1000)) FROM order_lines l
                     WHERE l.master_id = o.master_id AND l.order_id = o.id)), 0)::bigint AS revenue,
       coalesce(sum((SELECT sum(i.cost) FROM order_line_items i JOIN order_lines l ON l.master_id = i.master_id AND l.id = i.line_id
                     WHERE l.master_id = o.master_id AND l.order_id = o.id)), 0)::bigint AS cost
FROM orders o
WHERE o.master_id = $1 AND o.status = 'issued' AND o.issued_on >= @date_from::date AND o.issued_on < @date_to::date
GROUP BY 1 ORDER BY 1;

-- name: MonthlyWriteOffs :many
-- Списания со склада (брак, недостача) по месяцам в часовом поясе отчётов. Период — моментами,
-- а не выражением над mv.at: иначе не работает индекс (master_id, at).
SELECT date_trunc('month', mv.at AT TIME ZONE @tz::text)::date AS month,
       coalesce(sum(round(-mv.qty::numeric * mv.unit_cost / 1000)), 0)::bigint AS cost
FROM stock_moves mv
WHERE mv.master_id = $1 AND mv.kind = 'adjust'
  AND mv.at >= @at_from::timestamptz AND mv.at < @at_to::timestamptz
GROUP BY 1 ORDER BY 1;

-- name: PartConsumption :many
-- Расход запчастей в выданных заказах за период: в услугах и как компоненты.
SELECT i.part_id, (coalesce(m.name || ' ', '') || p.name)::text AS part_name, p.unit, p.kind, p.category_code,
       l.kind AS line_kind, sum(i.qty)::bigint AS qty, sum(i.cost)::bigint AS cost
FROM order_line_items i
JOIN order_lines l ON l.master_id = i.master_id AND l.id = i.line_id
JOIN orders o ON o.master_id = l.master_id AND o.id = l.order_id
JOIN parts p ON p.id = i.part_id LEFT JOIN manufacturers m ON m.id = p.manufacturer_id
WHERE i.master_id = $1 AND o.status = 'issued' AND o.issued_on >= @date_from::date AND o.issued_on < @date_to::date
GROUP BY i.part_id, m.name, p.name, p.unit, p.kind, p.category_code, l.kind
ORDER BY sum(i.cost) DESC;

-- name: TopClients :many
SELECT c.id, (c.first_name || ' ' || c.last_name)::text AS name, c.team,
       count(o.id)::int AS visits,
       (SELECT count(*) FROM devices d WHERE d.master_id = c.master_id AND d.client_id = c.id)::int AS devices,
       coalesce(sum((SELECT sum(round(l.sale_price::numeric * l.qty / 1000)) FROM order_lines l
                     WHERE l.master_id = o.master_id AND l.order_id = o.id)), 0)::bigint AS revenue,
       coalesce(sum((SELECT sum(i.cost) FROM order_line_items i JOIN order_lines l ON l.master_id = i.master_id AND l.id = i.line_id
                     WHERE l.master_id = o.master_id AND l.order_id = o.id)), 0)::bigint AS cost
FROM clients c
JOIN orders o ON o.master_id = c.master_id AND o.client_id = c.id
WHERE c.master_id = $1 AND o.status = 'issued' AND o.issued_on >= @date_from::date AND o.issued_on < @date_to::date
GROUP BY c.id ORDER BY revenue DESC LIMIT @lim::int;

-- name: ClientFlow :many
-- Клиенты с визитами по месяцам: всего и новые (первый визит в этом месяце).
WITH firsts AS (
    SELECT client_id, min(received_on) AS first_on FROM orders
    WHERE master_id = $1 AND status <> 'cancelled' GROUP BY client_id
)
SELECT date_trunc('month', o.received_on)::date AS month,
       count(DISTINCT o.client_id)::int AS clients,
       count(DISTINCT o.client_id) FILTER (WHERE date_trunc('month', f.first_on) = date_trunc('month', o.received_on))::int AS new_clients,
       count(*)::int AS visits
FROM orders o JOIN firsts f ON f.client_id = o.client_id
WHERE o.master_id = $1 AND o.status <> 'cancelled' AND o.received_on >= @date_from::date AND o.received_on < @date_to::date
GROUP BY 1 ORDER BY 1;

-- name: ModelStats :many
WITH issued AS (
    SELECT o.id, o.device_id, o.shots_since_last_visit, d.model_id
    FROM orders o JOIN devices d ON d.master_id = o.master_id AND d.id = o.device_id
    WHERE o.master_id = @master_id::bigint AND o.status = 'issued' AND o.issued_on >= @date_from::date AND o.issued_on < @date_to::date
), repl AS (
    SELECT i.model_id, count(*) AS n
    FROM order_lines l JOIN issued i ON i.id = l.order_id
    WHERE l.master_id = @master_id::bigint AND l.kind = 'component' GROUP BY i.model_id
)
SELECT dm.id, (m.name || ' ' || dm.name)::text AS model,
       count(DISTINCT i.device_id)::int AS devices,
       count(*)::int AS repairs,
       coalesce(avg(i.shots_since_last_visit), 0)::bigint AS avg_shots,
       count(i.shots_since_last_visit)::int AS shot_reports,
       coalesce(max(r.n), 0)::int AS replacements
FROM issued i
JOIN device_models dm ON dm.id = i.model_id JOIN manufacturers m ON m.id = dm.manufacturer_id
LEFT JOIN repl r ON r.model_id = i.model_id
GROUP BY dm.id, m.name, dm.name ORDER BY repairs DESC;

-- name: ModelCategoryReplacements :many
SELECT d.model_id, coalesce(p.category_code, 'other')::text AS category_code, count(*)::int AS replacements
FROM order_lines l
JOIN orders o ON o.master_id = l.master_id AND o.id = l.order_id
JOIN devices d ON d.master_id = o.master_id AND d.id = o.device_id
JOIN parts p ON p.id = l.part_id
WHERE l.master_id = $1 AND l.kind = 'component' AND o.status = 'issued' AND o.issued_on >= @date_from::date AND o.issued_on < @date_to::date
GROUP BY d.model_id, p.category_code ORDER BY d.model_id, count(*) DESC;

-- name: AllInstallations :many
-- Все установки мастера с моделью привода — для ресурса и прогноза по износу.
SELECT i.id, i.device_id, i.part_id, i.qty, i.installed_on, i.removed_on, d.model_id,
       (m.name || ' ' || dm.name)::text AS model, (coalesce(pm.name || ' ', '') || p.name)::text AS part_name, p.unit
FROM installations i
JOIN devices d ON d.master_id = i.master_id AND d.id = i.device_id
JOIN device_models dm ON dm.id = d.model_id JOIN manufacturers m ON m.id = dm.manufacturer_id
JOIN parts p ON p.id = i.part_id LEFT JOIN manufacturers pm ON pm.id = p.manufacturer_id
WHERE i.master_id = $1 ORDER BY i.part_id, i.installed_on;

-- name: AllVisits :many
SELECT device_id, received_on, shots_since_last_visit FROM orders
WHERE master_id = $1 AND status <> 'cancelled' ORDER BY device_id, received_on;

-- name: DailyConsumption :many
-- Чистый расход по дням (заказы, возвраты, списания) — для прогноза по темпу.
SELECT l.part_id, (mv.at AT TIME ZONE @tz::text)::date AS day, (-sum(mv.qty))::bigint AS qty
FROM stock_moves mv JOIN stock_lots l ON l.master_id = mv.master_id AND l.id = mv.lot_id
WHERE mv.master_id = $1 AND mv.kind IN ('consume', 'return', 'adjust')
GROUP BY l.part_id, 2 HAVING -sum(mv.qty) <> 0 ORDER BY l.part_id, 2;

-- name: ClientSummary :one
-- Клиенты с визитами за период: число, визиты, средний интервал между визитами (дни,
-- по клиентам с ≥2 визитами) и среднее число приводов у них.
WITH v AS (
    SELECT client_id, received_on FROM orders
    WHERE master_id = @master_id AND status <> 'cancelled' AND received_on >= @date_from::date AND received_on < @date_to::date
), c AS (
    SELECT client_id, count(*) AS visits,
           (max(received_on) - min(received_on))::float8 / NULLIF(count(*) - 1, 0) AS interval_days
    FROM v GROUP BY client_id
)
SELECT count(*)::int AS clients,
       coalesce(sum(visits), 0)::int AS visits,
       coalesce(avg(interval_days), 0)::float8 AS avg_interval_days,
       coalesce((SELECT avg(n) FROM (SELECT count(*) AS n FROM devices d
                 WHERE d.master_id = @master_id AND d.client_id IN (SELECT client_id FROM c)
                 GROUP BY d.client_id) x), 0)::float8 AS avg_devices
FROM c;

-- name: DeviceModels :many
SELECT id, model_id FROM devices WHERE master_id = $1;
