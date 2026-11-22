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
