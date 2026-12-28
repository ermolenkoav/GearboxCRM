-- name: ListManufacturers :many
SELECT id, name FROM manufacturers
WHERE @q::text = '' OR name ILIKE '%' || @q::text || '%'
ORDER BY lower(name);

-- name: CreateManufacturer :one
INSERT INTO manufacturers (name) VALUES ($1) RETURNING id, name;

-- name: RenameManufacturer :execrows
UPDATE manufacturers SET name = $2 WHERE id = $1;

-- name: DeleteManufacturer :execrows
DELETE FROM manufacturers WHERE id = $1;

-- name: ListModels :many
SELECT dm.id, dm.manufacturer_id, m.name AS manufacturer_name, dm.name
FROM device_models dm JOIN manufacturers m ON m.id = dm.manufacturer_id
WHERE @q::text = '' OR (m.name || ' ' || dm.name) ILIKE '%' || @q::text || '%'
ORDER BY lower(m.name), lower(dm.name)
LIMIT @lim::int;

-- name: ModelByID :one
SELECT dm.id, dm.manufacturer_id, m.name AS manufacturer_name, dm.name
FROM device_models dm JOIN manufacturers m ON m.id = dm.manufacturer_id WHERE dm.id = $1;

-- name: CreateModel :one
INSERT INTO device_models (manufacturer_id, name) VALUES ($1, $2) RETURNING id;

-- name: UpdateModel :execrows
UPDATE device_models SET manufacturer_id = $2, name = $3 WHERE id = $1;

-- name: DeleteModel :execrows
DELETE FROM device_models WHERE id = $1;

-- name: ListCategories :many
SELECT code, name_ru, name_en FROM part_categories ORDER BY sort, code;

-- name: SaveCategory :exec
INSERT INTO part_categories (code, name_ru, name_en) VALUES ($1, $2, $3)
ON CONFLICT (code) DO UPDATE SET name_ru = excluded.name_ru, name_en = excluded.name_en;

-- name: ListParts :many
SELECT p.id, p.manufacturer_id, coalesce(m.name, '')::text AS manufacturer_name, p.name, p.kind,
       p.category_code, p.unit, p.comment
FROM parts p LEFT JOIN manufacturers m ON m.id = p.manufacturer_id
WHERE (@q::text = '' OR (coalesce(m.name, '') || ' ' || p.name) ILIKE '%' || @q::text || '%')
  AND (@kind::text = '' OR p.kind = @kind::text)
  AND (@category::text = '' OR p.category_code = @category::text)
ORDER BY lower(p.name), lower(coalesce(m.name, ''))
LIMIT @lim::int;

-- name: PartByID :one
SELECT p.id, p.manufacturer_id, coalesce(m.name, '')::text AS manufacturer_name, p.name, p.kind,
       p.category_code, p.unit, p.comment
FROM parts p LEFT JOIN manufacturers m ON m.id = p.manufacturer_id WHERE p.id = $1;

-- name: CreatePart :one
INSERT INTO parts (manufacturer_id, name, kind, category_code, unit, comment)
VALUES ($1, $2, $3, $4, $5, $6) RETURNING id;

-- name: UpdatePart :execrows
UPDATE parts SET manufacturer_id = $2, name = $3, kind = $4, category_code = $5, unit = $6, comment = $7
WHERE id = $1;

-- name: DeletePart :execrows
DELETE FROM parts WHERE id = $1;

-- ---- merge duplicates (admin) ----

-- name: ModelsByManufacturer :many
SELECT dm.id, dm.manufacturer_id, m.name AS manufacturer_name, dm.name
FROM device_models dm JOIN manufacturers m ON m.id = dm.manufacturer_id WHERE dm.manufacturer_id = $1 ORDER BY dm.id;

-- name: PartsByManufacturer :many
SELECT p.id, p.manufacturer_id, coalesce(m.name, '')::text AS manufacturer_name, p.name, p.kind,
       p.category_code, p.unit, p.comment
FROM parts p LEFT JOIN manufacturers m ON m.id = p.manufacturer_id WHERE p.manufacturer_id = $1 ORDER BY p.id;

-- name: MoveDevicesToModel :exec
UPDATE devices SET model_id = @to_id WHERE model_id = @from_id;

-- Карточка цели появляется у мастеров, у которых была только карточка источника (цена и минимум — источника).
-- name: MergeStockItems :exec
INSERT INTO stock_items (master_id, part_id, sale_price, min_qty)
SELECT s.master_id, @to_id::bigint, s.sale_price, s.min_qty FROM stock_items s WHERE s.part_id = @from_id::bigint
ON CONFLICT (master_id, part_id) DO NOTHING;

-- name: MoveLotsToPart :exec
UPDATE stock_lots SET part_id = @to_id WHERE part_id = @from_id;

-- name: DeleteStockItemsOfPart :exec
DELETE FROM stock_items WHERE part_id = $1;

-- В шаблоне с обеими запчастями количества складываются.
-- name: MergeTemplateItems :exec
INSERT INTO service_template_items (master_id, template_id, part_id, qty)
SELECT t.master_id, t.template_id, @to_id::bigint, t.qty FROM service_template_items t WHERE t.part_id = @from_id::bigint
ON CONFLICT (template_id, part_id) DO UPDATE SET qty = service_template_items.qty + excluded.qty;

-- name: DeleteTemplateItemsOfPart :exec
DELETE FROM service_template_items WHERE part_id = $1;

-- name: MoveOrderLinesToPart :exec
UPDATE order_lines SET part_id = @to_id::bigint WHERE part_id = @from_id::bigint;

-- name: MoveOrderItemsToPart :exec
UPDATE order_line_items SET part_id = @to_id WHERE part_id = @from_id;

-- name: MoveInstallationsToPart :exec
UPDATE installations SET part_id = @to_id WHERE part_id = @from_id;

-- name: ManufacturerByID :one
SELECT id, name FROM manufacturers WHERE id = $1;

-- Блокировки на время слияния: FK-вставки (приход, строка заказа, новая запчасть фирмы)
-- берут KEY SHARE на родительскую строку и ждут, пока слияние не завершится.
-- name: LockManufacturers :exec
SELECT id FROM manufacturers WHERE id = ANY(@ids::bigint[]) ORDER BY id FOR UPDATE;

-- name: LockModels :exec
SELECT id FROM device_models WHERE id = ANY(@ids::bigint[]) ORDER BY id FOR UPDATE;

-- name: PartInUse :one
SELECT (EXISTS (SELECT 1 FROM stock_items x WHERE x.part_id = @id)
    OR EXISTS (SELECT 1 FROM service_template_items x WHERE x.part_id = @id)
    OR EXISTS (SELECT 1 FROM order_lines x WHERE x.part_id = @id)
    OR EXISTS (SELECT 1 FROM order_line_items x WHERE x.part_id = @id)
    OR EXISTS (SELECT 1 FROM installations x WHERE x.part_id = @id))::bool AS in_use;

-- name: LockParts :exec
SELECT id FROM parts WHERE id = ANY(@ids::bigint[]) ORDER BY id FOR UPDATE;

-- Тёзка ищется тем же правилом, что и уникальный индекс (lower(name)).
-- name: ModelByManufacturerAndName :one
SELECT dm.id, dm.manufacturer_id, m.name AS manufacturer_name, dm.name
FROM device_models dm JOIN manufacturers m ON m.id = dm.manufacturer_id
WHERE dm.manufacturer_id = $1 AND lower(dm.name) = lower(@name::text);

-- name: PartByManufacturerAndName :one
SELECT p.id, p.manufacturer_id, coalesce(m.name, '')::text AS manufacturer_name, p.name, p.kind,
       p.category_code, p.unit, p.comment
FROM parts p LEFT JOIN manufacturers m ON m.id = p.manufacturer_id
WHERE coalesce(p.manufacturer_id, 0) = @manufacturer_id::bigint AND lower(p.name) = lower(@name::text);

-- Партии ссылаются на карточку склада, а не на запчасть: приход к существующей карточке
-- берёт KEY SHARE на неё. Блокируем карточки источника, чтобы такие приходы успели
-- закоммититься до переноса партий (или подождали конца слияния).
-- name: LockStockItemsOfPart :exec
SELECT master_id FROM stock_items WHERE part_id = $1 ORDER BY master_id FOR UPDATE;
