-- name: NextOrderSeq :one
INSERT INTO order_counters (master_id, year, last_seq) VALUES ($1, $2, 1)
ON CONFLICT (master_id, year) DO UPDATE SET last_seq = order_counters.last_seq + 1
RETURNING last_seq;

-- name: CreateOrder :one
INSERT INTO orders (master_id, year, seq, client_id, device_id, status, received_on, complaint,
                    speed_before_mps, bb_mass_g, shots_since_last_visit)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING id;

-- name: OrderByID :one
SELECT id, year, seq, client_id, device_id, status, received_on, issued_on, complaint, notes,
       speed_before_mps, speed_after_mps, bb_mass_g, shots_since_last_visit, created_at
FROM orders WHERE master_id = $1 AND id = $2;

-- name: LockOrder :one
SELECT id FROM orders WHERE master_id = $1 AND id = $2 FOR UPDATE;

-- name: OrderLines :many
SELECT id, kind, template_id, part_id, client_supplied, name, qty, sale_price,
       coalesce((SELECT array_agg(r.installation_id ORDER BY r.installation_id) FROM order_line_replaces r
                 WHERE r.master_id = l.master_id AND r.line_id = l.id), '{}')::bigint[] AS replaces
FROM order_lines l WHERE l.master_id = $1 AND l.order_id = $2 ORDER BY l.id;

-- name: OrderLineItems :many
SELECT i.id, i.line_id, i.part_id, (coalesce(m.name || ' ', '') || p.name)::text AS part_name, p.unit, i.qty, i.cost
FROM order_line_items i JOIN order_lines l ON l.master_id = i.master_id AND l.id = i.line_id
JOIN parts p ON p.id = i.part_id LEFT JOIN manufacturers m ON m.id = p.manufacturer_id
WHERE i.master_id = $1 AND l.order_id = $2 ORDER BY i.id;

-- name: ListOrders :many
-- Сначала страница заказов (фильтры, сортировка, общее число), потом суммы и работы — только для неё.
WITH page AS (
    SELECT o.id, count(*) OVER ()::int AS total
    FROM orders o
    WHERE o.master_id = @master_id
      AND (cardinality(@statuses::text[]) = 0 OR o.status = ANY(@statuses::text[]))
      AND (@client_id::bigint = 0 OR o.client_id = @client_id::bigint)
      AND (@device_id::bigint = 0 OR o.device_id = @device_id::bigint)
      AND (sqlc.narg(date_from)::date IS NULL OR o.received_on >= sqlc.narg(date_from)::date)
      AND (sqlc.narg(date_to)::date IS NULL OR o.received_on <= sqlc.narg(date_to)::date)
      -- поиск: номер, клиент (имя, фамилия, телефон) или модель привода; соединения — только при поиске
      AND (@q::text = ''
           OR (o.year || '-' || lpad(o.seq::text, 4, '0')) ILIKE '%' || @q::text || '%'
           OR EXISTS (SELECT 1 FROM clients c WHERE c.master_id = o.master_id AND c.id = o.client_id
                      AND (c.first_name || ' ' || c.last_name || ' ' || c.phone) ILIKE '%' || @q::text || '%')
           OR EXISTS (SELECT 1 FROM devices d JOIN device_models dm ON dm.id = d.model_id
                      JOIN manufacturers m ON m.id = dm.manufacturer_id
                      WHERE d.master_id = o.master_id AND d.id = o.device_id
                        AND (m.name || ' ' || dm.name) ILIKE '%' || @q::text || '%'))
    ORDER BY o.received_on DESC, o.id DESC
    LIMIT @lim::int OFFSET @off::int
)
SELECT o.id, o.year, o.seq, o.status, o.received_on, o.issued_on, o.client_id,
       (c.first_name || ' ' || c.last_name)::text AS client_name, o.device_id,
       (m.name || ' ' || dm.name || CASE WHEN d.label <> '' THEN ' · ' || d.label ELSE '' END)::text AS device_title,
       o.complaint, o.speed_before_mps, o.speed_after_mps, o.bb_mass_g, o.shots_since_last_visit,
       coalesce((SELECT string_agg(l.name, ', ' ORDER BY l.id) FROM order_lines l
                 WHERE l.master_id = o.master_id AND l.order_id = o.id), '')::text AS works,
       coalesce((SELECT sum(round(l.sale_price::numeric * l.qty / 1000)) FROM order_lines l
                 WHERE l.master_id = o.master_id AND l.order_id = o.id), 0)::bigint AS revenue,
       coalesce((SELECT sum(i.cost) FROM order_line_items i JOIN order_lines l ON l.master_id = i.master_id AND l.id = i.line_id
                 WHERE l.master_id = o.master_id AND l.order_id = o.id), 0)::bigint AS cost,
       page.total
FROM page
JOIN orders o ON o.id = page.id
JOIN clients c ON c.master_id = o.master_id AND c.id = o.client_id
JOIN devices d ON d.master_id = o.master_id AND d.id = o.device_id
JOIN device_models dm ON dm.id = d.model_id JOIN manufacturers m ON m.id = dm.manufacturer_id
ORDER BY o.received_on DESC, o.id DESC;

-- name: UpdateOrderInfo :execrows
UPDATE orders SET complaint = $3, notes = $4, speed_before_mps = $5, speed_after_mps = $6, bb_mass_g = $7,
                  shots_since_last_visit = $8, received_on = $9
WHERE master_id = $1 AND id = $2;

-- name: SetOrderStatus :execrows
UPDATE orders SET status = @to_status, issued_on = sqlc.narg(issued_on)
WHERE master_id = @master_id AND id = @id AND status = @from_status;

-- name: LogStatus :exec
INSERT INTO order_status_log (master_id, order_id, from_status, to_status) VALUES ($1, $2, $3, $4);

-- name: StatusLog :many
SELECT from_status, to_status, at FROM order_status_log WHERE master_id = $1 AND order_id = $2 ORDER BY at, id;

-- name: AddLine :one
INSERT INTO order_lines (master_id, order_id, kind, template_id, part_id, client_supplied, name, qty, sale_price)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id;

-- name: UpdateLine :execrows
UPDATE order_lines SET name = $3, qty = $4, sale_price = $5 WHERE master_id = $1 AND id = $2;

-- name: DeleteLine :execrows
DELETE FROM order_lines WHERE master_id = $1 AND id = $2;

-- name: AddLineItem :one
INSERT INTO order_line_items (master_id, line_id, part_id, qty, cost) VALUES ($1, $2, $3, $4, $5) RETURNING id;

-- name: UpdateLineItem :execrows
UPDATE order_line_items SET qty = $3, cost = $4 WHERE master_id = $1 AND id = $2;

-- name: DeleteLineItem :execrows
DELETE FROM order_line_items WHERE master_id = $1 AND id = $2;

-- name: DeleteReplaces :exec
DELETE FROM order_line_replaces WHERE master_id = $1 AND line_id = $2;

-- name: AddReplace :exec
INSERT INTO order_line_replaces (master_id, line_id, installation_id) VALUES ($1, $2, $3);

-- name: CloseInstallations :exec
UPDATE installations SET removed_on = @removed_on::date, removed_order_id = @order_id::bigint
WHERE master_id = @master_id AND id = ANY(@ids::bigint[]) AND removed_on IS NULL;

-- name: ReopenInstallations :exec
UPDATE installations SET removed_on = NULL, removed_order_id = NULL WHERE master_id = $1 AND removed_order_id = $2;

-- name: InstallationsReplaced :one
SELECT EXISTS (
    SELECT 1 FROM installations i JOIN order_lines l ON l.master_id = i.master_id AND l.id = i.installed_line_id
    WHERE i.master_id = @master_id AND l.order_id = @order_id
      AND (i.removed_on IS NOT NULL
           OR EXISTS (SELECT 1 FROM order_line_replaces r
                      JOIN order_lines rl ON rl.master_id = r.master_id AND rl.id = r.line_id
                      JOIN orders o ON o.master_id = rl.master_id AND o.id = rl.order_id
                      WHERE r.master_id = i.master_id AND r.installation_id = i.id AND o.status <> 'cancelled'))
);

-- name: DeleteOrderInstallations :exec
DELETE FROM installations i USING order_lines l
WHERE i.master_id = $1 AND l.master_id = i.master_id AND l.id = i.installed_line_id AND l.order_id = $2;
