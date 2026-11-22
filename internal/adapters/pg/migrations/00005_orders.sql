-- +goose Up
CREATE TABLE order_counters (
    master_id bigint NOT NULL REFERENCES users,
    year      int    NOT NULL,
    last_seq  int    NOT NULL,
    PRIMARY KEY (master_id, year)
);

CREATE TABLE orders (
    master_id              bigint      NOT NULL,
    id                     bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    year                   int         NOT NULL,
    seq                    int         NOT NULL,
    client_id              bigint      NOT NULL,
    device_id              bigint      NOT NULL,
    status                 text        NOT NULL CHECK (status IN
                               ('accepted', 'in_progress', 'waiting_parts', 'ready', 'issued', 'cancelled')),
    received_on            date        NOT NULL,
    issued_on              date,
    complaint              text        NOT NULL DEFAULT '',
    notes                  text        NOT NULL DEFAULT '',
    speed_before_mps       double precision,
    speed_after_mps        double precision,
    bb_mass_g              double precision NOT NULL DEFAULT 0.20 CHECK (bb_mass_g > 0),
    shots_since_last_visit bigint CHECK (shots_since_last_visit >= 0),
    created_at             timestamptz NOT NULL DEFAULT now(),
    UNIQUE (master_id, id),
    UNIQUE (master_id, year, seq),
    CHECK ((status = 'issued') = (issued_on IS NOT NULL)),
    FOREIGN KEY (master_id, client_id) REFERENCES clients (master_id, id),
    -- привод обязан принадлежать клиенту заказа
    FOREIGN KEY (master_id, client_id, device_id) REFERENCES devices (master_id, client_id, id)
);
CREATE INDEX orders_status_idx ON orders (master_id, status);
CREATE INDEX orders_issued_idx ON orders (master_id, issued_on) WHERE issued_on IS NOT NULL;
CREATE INDEX orders_device_idx ON orders (master_id, device_id, received_on);

CREATE TABLE order_status_log (
    master_id   bigint      NOT NULL,
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id    bigint      NOT NULL,
    from_status text,
    to_status   text        NOT NULL,
    at          timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (master_id, order_id) REFERENCES orders (master_id, id) ON DELETE CASCADE
);

-- Строка работ: услуга (из шаблона или произвольная) или компонент.
CREATE TABLE order_lines (
    master_id       bigint  NOT NULL,
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id        bigint  NOT NULL,
    kind            text    NOT NULL CHECK (kind IN ('service', 'component')),
    template_id     bigint,
    part_id         bigint REFERENCES parts,
    client_supplied boolean NOT NULL DEFAULT false,
    name            text    NOT NULL,
    qty             bigint  NOT NULL CHECK (qty > 0),
    sale_price      bigint  NOT NULL CHECK (sale_price >= 0),
    UNIQUE (master_id, id),
    CHECK ((kind = 'component') = (part_id IS NOT NULL)),
    CHECK (kind = 'component' OR NOT client_supplied),
    FOREIGN KEY (master_id, order_id) REFERENCES orders (master_id, id) ON DELETE CASCADE
);
CREATE INDEX order_lines_order_idx ON order_lines (master_id, order_id);

-- Всё, что списано со склада под строку: расходники услуги или сам компонент. cost — FIFO.
CREATE TABLE order_line_items (
    master_id bigint NOT NULL,
    id        bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    line_id   bigint NOT NULL,
    part_id   bigint NOT NULL REFERENCES parts,
    qty       bigint NOT NULL CHECK (qty > 0),
    cost      bigint NOT NULL CHECK (cost >= 0),
    UNIQUE (master_id, id),
    FOREIGN KEY (master_id, line_id) REFERENCES order_lines (master_id, id) ON DELETE CASCADE
);
CREATE INDEX order_line_items_line_idx ON order_line_items (master_id, line_id);

CREATE TABLE stock_moves (
    master_id     bigint      NOT NULL,
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    lot_id        bigint      NOT NULL,
    kind          text        NOT NULL CHECK (kind IN ('receipt', 'consume', 'return', 'adjust')),
    qty           bigint      NOT NULL,  -- со знаком: + приход, − расход
    unit_cost     bigint      NOT NULL,
    order_item_id bigint,                -- без FK: журнал переживает удаление строки
    reason        text        NOT NULL DEFAULT '',
    at            timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (master_id, lot_id) REFERENCES stock_lots (master_id, id)
);
CREATE INDEX stock_moves_item_idx ON stock_moves (master_id, order_item_id) WHERE order_item_id IS NOT NULL;
CREATE INDEX stock_moves_at_idx ON stock_moves (master_id, at);

-- Установка компонента на привод; ресурс = дни и выстрелы между установкой и снятием.
CREATE TABLE installations (
    master_id        bigint  NOT NULL,
    id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    device_id        bigint  NOT NULL,
    part_id          bigint  NOT NULL REFERENCES parts,
    qty              bigint  NOT NULL CHECK (qty > 0),
    installed_on     date    NOT NULL,
    installed_line_id bigint,           -- NULL — заведена вручную (стояла до первого визита)
    approximate      boolean NOT NULL DEFAULT false,
    removed_on       date,
    removed_order_id bigint,
    UNIQUE (master_id, id),
    CHECK (removed_on IS NULL OR removed_on >= installed_on),
    FOREIGN KEY (master_id, device_id) REFERENCES devices (master_id, id) ON DELETE CASCADE,
    FOREIGN KEY (master_id, installed_line_id) REFERENCES order_lines (master_id, id) ON DELETE CASCADE,
    FOREIGN KEY (master_id, removed_order_id) REFERENCES orders (master_id, id) ON DELETE SET NULL (removed_order_id)
);
CREATE INDEX installations_device_idx ON installations (master_id, device_id);

-- Какие установки закрывает строка-компонент при выдаче заказа.
CREATE TABLE order_line_replaces (
    master_id       bigint NOT NULL,
    line_id         bigint NOT NULL,
    installation_id bigint NOT NULL,
    PRIMARY KEY (line_id, installation_id),
    FOREIGN KEY (master_id, line_id) REFERENCES order_lines (master_id, id) ON DELETE CASCADE,
    FOREIGN KEY (master_id, installation_id) REFERENCES installations (master_id, id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE order_line_replaces;
DROP TABLE installations;
DROP TABLE stock_moves;
DROP TABLE order_line_items;
DROP TABLE order_lines;
DROP TABLE order_status_log;
DROP TABLE orders;
DROP TABLE order_counters;
