-- +goose Up
-- Рабочие данные мастера: master_id + составные FK (master_id, id) — межмастерская ссылка невозможна.
CREATE TABLE clients (
    master_id  bigint      NOT NULL REFERENCES users,
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    first_name text        NOT NULL,
    last_name  text        NOT NULL DEFAULT '',
    phone      text        NOT NULL,
    team       text        NOT NULL DEFAULT '',
    info       text        NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (master_id, id),
    UNIQUE (master_id, phone)
);

CREATE TABLE devices (
    master_id  bigint      NOT NULL,
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    client_id  bigint      NOT NULL,
    model_id   bigint      NOT NULL REFERENCES device_models,
    serial     text        NOT NULL DEFAULT '',
    label      text        NOT NULL DEFAULT '',
    notes      text        NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (master_id, id),
    UNIQUE (master_id, client_id, id),
    FOREIGN KEY (master_id, client_id) REFERENCES clients (master_id, id)
);

-- +goose Down
DROP TABLE devices;
DROP TABLE clients;
