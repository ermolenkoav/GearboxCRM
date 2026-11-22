-- +goose Up
-- Количества — тысячные доли единицы (bigint), деньги — копейки (bigint).
CREATE TABLE stock_items (
    master_id  bigint NOT NULL REFERENCES users,
    part_id    bigint NOT NULL REFERENCES parts,
    sale_price bigint NOT NULL DEFAULT 0 CHECK (sale_price >= 0),
    min_qty    bigint NOT NULL DEFAULT 0 CHECK (min_qty >= 0),
    PRIMARY KEY (master_id, part_id)
);

CREATE TABLE stock_lots (
    master_id    bigint NOT NULL,
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    part_id      bigint NOT NULL,
    received_on  date   NOT NULL,
    qty_received bigint NOT NULL CHECK (qty_received > 0),
    qty_left     bigint NOT NULL CHECK (qty_left >= 0 AND qty_left <= qty_received),
    unit_cost    bigint NOT NULL CHECK (unit_cost >= 0),
    supplier     text   NOT NULL DEFAULT '',
    note         text   NOT NULL DEFAULT '',
    UNIQUE (master_id, id),
    FOREIGN KEY (master_id, part_id) REFERENCES stock_items (master_id, part_id)
);
CREATE INDEX stock_lots_fifo_idx ON stock_lots (master_id, part_id, received_on, id) WHERE qty_left > 0;

CREATE TABLE service_templates (
    master_id  bigint  NOT NULL REFERENCES users,
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name       text    NOT NULL,
    sale_price bigint  NOT NULL DEFAULT 0 CHECK (sale_price >= 0),
    active     boolean NOT NULL DEFAULT true,
    UNIQUE (master_id, id)
);

CREATE TABLE service_template_items (
    master_id   bigint NOT NULL,
    template_id bigint NOT NULL,
    part_id     bigint NOT NULL REFERENCES parts,
    qty         bigint NOT NULL CHECK (qty > 0),
    PRIMARY KEY (template_id, part_id),
    FOREIGN KEY (master_id, template_id) REFERENCES service_templates (master_id, id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE service_template_items;
DROP TABLE service_templates;
DROP TABLE stock_lots;
DROP TABLE stock_items;
