-- name: ListStock :many
SELECT si.part_id, si.sale_price, si.min_qty,
       coalesce(sum(l.qty_left), 0)::bigint AS on_hand,
       coalesce(sum(round(l.qty_left::numeric * l.unit_cost / 1000)), 0)::bigint AS value,
       p.manufacturer_id, coalesce(m.name, '')::text AS manufacturer_name, p.name, p.kind, p.category_code, p.unit, p.comment
FROM stock_items si
JOIN parts p ON p.id = si.part_id LEFT JOIN manufacturers m ON m.id = p.manufacturer_id
LEFT JOIN stock_lots l ON l.master_id = si.master_id AND l.part_id = si.part_id AND l.qty_left > 0
WHERE si.master_id = @master_id
  AND (@q::text = '' OR (coalesce(m.name, '') || ' ' || p.name) ILIKE '%' || @q::text || '%')
  AND (@kind::text = '' OR p.kind = @kind::text)
  AND (@category::text = '' OR p.category_code = @category::text)
  AND (@manufacturer_id::bigint = 0 OR p.manufacturer_id = @manufacturer_id::bigint)
GROUP BY si.part_id, si.sale_price, si.min_qty, p.id, m.name
HAVING NOT @below_min::bool OR (si.min_qty > 0 AND coalesce(sum(l.qty_left), 0) < si.min_qty)
ORDER BY lower(p.name);

-- name: StockItem :one
SELECT si.part_id, si.sale_price, si.min_qty,
       coalesce((SELECT sum(l.qty_left) FROM stock_lots l WHERE l.master_id = si.master_id AND l.part_id = si.part_id), 0)::bigint AS on_hand,
       coalesce((SELECT sum(round(l.qty_left::numeric * l.unit_cost / 1000)) FROM stock_lots l
                 WHERE l.master_id = si.master_id AND l.part_id = si.part_id), 0)::bigint AS value,
       p.manufacturer_id, coalesce(m.name, '')::text AS manufacturer_name, p.name, p.kind, p.category_code, p.unit, p.comment
FROM stock_items si JOIN parts p ON p.id = si.part_id LEFT JOIN manufacturers m ON m.id = p.manufacturer_id
WHERE si.master_id = $1 AND si.part_id = $2;

-- name: EnsureStockItem :exec
INSERT INTO stock_items (master_id, part_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: UpdateStockItem :execrows
UPDATE stock_items SET sale_price = $3, min_qty = $4 WHERE master_id = $1 AND part_id = $2;

-- name: SetSalePrice :execrows
UPDATE stock_items SET sale_price = $3 WHERE master_id = $1 AND part_id = $2;

-- name: Lots :many
SELECT id, part_id, received_on, qty_received, qty_left, unit_cost, supplier, note FROM stock_lots
WHERE master_id = $1 AND part_id = $2 AND (NOT @only_left::bool OR qty_left > 0)
ORDER BY received_on, id;

-- name: LockLots :many
SELECT id, part_id, received_on, qty_received, qty_left, unit_cost, supplier, note FROM stock_lots
WHERE master_id = $1 AND part_id = $2 AND qty_left > 0
ORDER BY received_on, id FOR UPDATE;

-- name: CreateLot :one
INSERT INTO stock_lots (master_id, part_id, received_on, qty_received, qty_left, unit_cost, supplier, note)
VALUES ($1, $2, $3, $4, $4, $5, $6, $7) RETURNING id;

-- name: ChangeLotQty :execrows
UPDATE stock_lots SET qty_left = qty_left + @delta WHERE master_id = @master_id AND id = @id;

-- name: AddMove :exec
INSERT INTO stock_moves (master_id, lot_id, kind, qty, unit_cost, order_item_id, reason)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: Moves :many
SELECT mv.id, mv.lot_id, mv.kind, mv.qty, mv.unit_cost, mv.reason, mv.at
FROM stock_moves mv JOIN stock_lots l ON l.master_id = mv.master_id AND l.id = mv.lot_id
WHERE mv.master_id = $1 AND l.part_id = $2 ORDER BY mv.at DESC, mv.id DESC LIMIT @lim::int;

-- name: NetConsumed :many
SELECT mv.lot_id, (-sum(mv.qty))::bigint AS qty, max(mv.unit_cost)::bigint AS unit_cost
FROM stock_moves mv
WHERE mv.master_id = $1 AND mv.order_item_id = $2
GROUP BY mv.lot_id HAVING -sum(mv.qty) > 0;

-- name: ListTemplates :many
SELECT id, name, sale_price, active FROM service_templates
WHERE master_id = $1 AND (NOT @active_only::bool OR active) ORDER BY lower(name);

-- name: TemplateByID :one
SELECT id, name, sale_price, active FROM service_templates WHERE master_id = $1 AND id = $2;

-- name: TemplateItems :many
SELECT ti.template_id, ti.part_id, ti.qty, (coalesce(m.name || ' ', '') || p.name)::text AS part_name, p.unit
FROM service_template_items ti JOIN parts p ON p.id = ti.part_id LEFT JOIN manufacturers m ON m.id = p.manufacturer_id
WHERE ti.master_id = $1 AND ti.template_id = ANY(@ids::bigint[]) ORDER BY ti.template_id, lower(p.name);

-- name: CreateTemplate :one
INSERT INTO service_templates (master_id, name, sale_price, active) VALUES ($1, $2, $3, $4) RETURNING id;

-- name: UpdateTemplate :execrows
UPDATE service_templates SET name = $3, sale_price = $4, active = $5 WHERE master_id = $1 AND id = $2;

-- name: DeleteTemplateItems :exec
DELETE FROM service_template_items WHERE master_id = $1 AND template_id = $2;

-- name: AddTemplateItem :exec
INSERT INTO service_template_items (master_id, template_id, part_id, qty) VALUES ($1, $2, $3, $4);
