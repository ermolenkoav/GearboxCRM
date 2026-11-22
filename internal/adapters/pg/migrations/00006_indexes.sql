-- +goose Up
-- Ревью БД на объёме ~5 лет (80 тыс. заказов): индексы под внешние ключи и частые выборки.

-- Список клиентов (заказы и последний визит на клиента), карточка клиента, FK orders → clients.
CREATE INDEX orders_client_idx ON orders (master_id, client_id, received_on);
-- История статусов — на каждой странице заказа.
CREATE INDEX order_status_log_order_idx ON order_status_log (master_id, order_id);
-- Движения партии (карточка склада), FK stock_moves → stock_lots.
CREATE INDEX stock_moves_lot_idx ON stock_moves (master_id, lot_id);
-- Остаток и стоимость карточки склада считаются по всем партиям, не только с остатком.
DROP INDEX stock_lots_fifo_idx;
CREATE INDEX stock_lots_part_idx ON stock_lots (master_id, part_id, received_on, id);
-- Повторное открытие заказа и каскад при удалении строки заказа.
CREATE INDEX installations_removed_order_idx ON installations (master_id, removed_order_id) WHERE removed_order_id IS NOT NULL;
CREATE INDEX installations_line_idx ON installations (master_id, installed_line_id) WHERE installed_line_id IS NOT NULL;
CREATE INDEX order_line_replaces_installation_idx ON order_line_replaces (master_id, installation_id);
-- Ссылки на общие справочники: удаление и слияние записей (по всем мастерам), отчёт по моделям.
CREATE INDEX order_lines_part_idx ON order_lines (part_id) WHERE part_id IS NOT NULL;
CREATE INDEX order_line_items_part_idx ON order_line_items (part_id);
CREATE INDEX installations_part_idx ON installations (part_id);
CREATE INDEX stock_items_part_idx ON stock_items (part_id);
CREATE INDEX service_template_items_part_idx ON service_template_items (part_id);
CREATE INDEX devices_model_idx ON devices (model_id);
CREATE INDEX parts_manufacturer_idx ON parts (manufacturer_id);

-- +goose Down
DROP INDEX parts_manufacturer_idx;
DROP INDEX devices_model_idx;
DROP INDEX service_template_items_part_idx;
DROP INDEX stock_items_part_idx;
DROP INDEX installations_part_idx;
DROP INDEX order_line_items_part_idx;
DROP INDEX order_lines_part_idx;
DROP INDEX order_line_replaces_installation_idx;
DROP INDEX installations_line_idx;
DROP INDEX installations_removed_order_idx;
DROP INDEX stock_lots_part_idx;
CREATE INDEX stock_lots_fifo_idx ON stock_lots (master_id, part_id, received_on, id) WHERE qty_left > 0;
DROP INDEX stock_moves_lot_idx;
DROP INDEX order_status_log_order_idx;
DROP INDEX orders_client_idx;
