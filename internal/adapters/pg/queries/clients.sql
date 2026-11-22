-- name: ListClients :many
-- Сначала страница (с общим числом), потом агрегаты — только для её строк.
WITH page AS (
    SELECT c.id, count(*) OVER ()::int AS total
    FROM clients c
    WHERE c.master_id = @master_id
      AND (@q::text = '' OR (c.first_name || ' ' || c.last_name || ' ' || c.phone || ' ' || c.team) ILIKE '%' || @q::text || '%')
    ORDER BY lower(c.first_name), lower(c.last_name), c.id
    LIMIT @lim::int OFFSET @off::int
)
SELECT c.id, c.first_name, c.last_name, c.phone, c.team, c.info, c.created_at,
       (SELECT count(*) FROM devices d WHERE d.master_id = c.master_id AND d.client_id = c.id)::int AS devices,
       (SELECT count(*) FROM orders o WHERE o.master_id = c.master_id AND o.client_id = c.id)::int AS orders,
       coalesce((SELECT max(o.received_on) FROM orders o WHERE o.master_id = c.master_id AND o.client_id = c.id),
                '0001-01-01')::date AS last_visit, -- 0001-01-01 = не было визитов
       page.total
FROM page JOIN clients c ON c.id = page.id
ORDER BY lower(c.first_name), lower(c.last_name), c.id;

-- name: ClientByID :one
SELECT id, first_name, last_name, phone, team, info, created_at FROM clients WHERE master_id = $1 AND id = $2;

-- name: ClientByPhone :one
SELECT id, first_name, last_name, phone, team, info, created_at FROM clients WHERE master_id = $1 AND phone = $2;

-- name: CreateClient :one
INSERT INTO clients (master_id, first_name, last_name, phone, team, info)
VALUES ($1, $2, $3, $4, $5, $6) RETURNING id, created_at;

-- name: UpdateClient :execrows
UPDATE clients SET first_name = $3, last_name = $4, phone = $5, team = $6, info = $7
WHERE master_id = $1 AND id = $2;

-- name: DeleteClient :execrows
DELETE FROM clients WHERE master_id = $1 AND id = $2;

-- name: DevicesByClient :many
SELECT d.id, d.client_id, (c.first_name || ' ' || c.last_name)::text AS client_name, d.model_id,
       dm.manufacturer_id, m.name AS manufacturer_name, dm.name AS model_name,
       d.serial, d.label, d.notes, d.created_at
FROM devices d
JOIN clients c ON c.master_id = d.master_id AND c.id = d.client_id
JOIN device_models dm ON dm.id = d.model_id JOIN manufacturers m ON m.id = dm.manufacturer_id
WHERE d.master_id = $1 AND d.client_id = $2 ORDER BY d.id;

-- name: DeviceByID :one
SELECT d.id, d.client_id, (c.first_name || ' ' || c.last_name)::text AS client_name, d.model_id,
       dm.manufacturer_id, m.name AS manufacturer_name, dm.name AS model_name,
       d.serial, d.label, d.notes, d.created_at
FROM devices d
JOIN clients c ON c.master_id = d.master_id AND c.id = d.client_id
JOIN device_models dm ON dm.id = d.model_id JOIN manufacturers m ON m.id = dm.manufacturer_id
WHERE d.master_id = $1 AND d.id = $2;

-- name: CreateDevice :one
INSERT INTO devices (master_id, client_id, model_id, serial, label, notes)
VALUES ($1, $2, $3, $4, $5, $6) RETURNING id, created_at;

-- name: UpdateDevice :execrows
UPDATE devices SET model_id = $3, serial = $4, label = $5, notes = $6 WHERE master_id = $1 AND id = $2;

-- name: DeviceVisits :many
SELECT received_on, shots_since_last_visit FROM orders
WHERE master_id = $1 AND device_id = $2 AND status <> 'cancelled' ORDER BY received_on, id;

-- name: DeviceInstallations :many
SELECT i.id, i.device_id, i.part_id, i.qty, i.installed_on, i.approximate, i.removed_on, i.removed_order_id,
       l.order_id AS installed_order_id,
       p.manufacturer_id, coalesce(m.name, '')::text AS manufacturer_name, p.name, p.kind, p.category_code, p.unit, p.comment
FROM installations i
JOIN parts p ON p.id = i.part_id LEFT JOIN manufacturers m ON m.id = p.manufacturer_id
LEFT JOIN order_lines l ON l.master_id = i.master_id AND l.id = i.installed_line_id
WHERE i.master_id = $1 AND i.device_id = $2
ORDER BY i.installed_on, i.id;

-- name: CreateInstallation :one
INSERT INTO installations (master_id, device_id, part_id, qty, installed_on, installed_line_id, approximate)
VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id;

-- name: DeleteManualInstallation :execrows
DELETE FROM installations WHERE master_id = $1 AND device_id = $2 AND id = $3 AND installed_line_id IS NULL;
