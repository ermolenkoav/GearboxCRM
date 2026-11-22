-- +goose Up
-- Общие справочники (без master_id): пополняет любой мастер, правит администратор.
CREATE TABLE manufacturers (
    id   bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL
);
CREATE UNIQUE INDEX manufacturers_name_key ON manufacturers (lower(name));

CREATE TABLE device_models (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    manufacturer_id bigint NOT NULL REFERENCES manufacturers,
    name            text   NOT NULL
);
CREATE UNIQUE INDEX device_models_name_key ON device_models (manufacturer_id, lower(name));

CREATE TABLE part_categories (
    code    text PRIMARY KEY,
    name_ru text NOT NULL,
    name_en text NOT NULL,
    sort    int  NOT NULL DEFAULT 100
);

CREATE TABLE parts (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    manufacturer_id bigint REFERENCES manufacturers,
    name            text   NOT NULL,
    kind            text   NOT NULL CHECK (kind IN ('component', 'consumable')),
    category_code   text   REFERENCES part_categories ON UPDATE CASCADE,
    unit            text   NOT NULL CHECK (unit IN ('pcs', 'g', 'ml', 'cm')),
    comment         text   NOT NULL DEFAULT '',
    CHECK (kind = 'consumable' OR category_code IS NOT NULL)
);
CREATE UNIQUE INDEX parts_name_key ON parts (coalesce(manufacturer_id, 0), lower(name));

INSERT INTO manufacturers (name) VALUES
    ('CYMA'), ('G&G'), ('G&P'), ('E&L'), ('LCT'), ('Specna Arms'), ('ICS'), ('VFC'), ('Tokyo Marui'),
    ('Arcturus'), ('Krytac'), ('Ares'), ('SHS'), ('Lonex'), ('Modify'), ('Prometheus'), ('Systema'),
    ('Retro Arms'), ('Gate'), ('Perun'), ('Titan'), ('Laylax'), ('Maple Leaf');

INSERT INTO part_categories (code, name_ru, name_en, sort) VALUES
    ('gearbox',       'Корпус гирбокса',   'Gearbox shell',      10),
    ('gears',         'Шестерни',          'Gears',              20),
    ('piston',        'Поршень',           'Piston',             30),
    ('piston_head',   'Голова поршня',     'Piston head',        40),
    ('cylinder',      'Цилиндр',           'Cylinder',           50),
    ('cylinder_head', 'Голова цилиндра',   'Cylinder head',      60),
    ('nozzle',        'Нозл',              'Nozzle',             70),
    ('tappet',        'Таппет',            'Tappet plate',       80),
    ('spring',        'Пружина',           'Spring',             90),
    ('spring_guide',  'Направляющая пружины', 'Spring guide',   100),
    ('bushings',      'Втулки / подшипники', 'Bushings / bearings', 110),
    ('motor',         'Мотор',             'Motor',             120),
    ('trigger',       'Спусковой механизм', 'Trigger unit',     130),
    ('mosfet',        'MOSFET / электроника', 'MOSFET / electronics', 140),
    ('wiring',        'Проводка',          'Wiring',            150),
    ('hopup',         'Хоп-ап камера',     'Hop-up chamber',    160),
    ('hopup_rubber',  'Резинка хоп-апа',   'Hop-up bucking',    170),
    ('inner_barrel',  'Внутренний ствол',  'Inner barrel',      180),
    ('anti_reversal', 'Антиреверс',        'Anti-reversal latch', 190),
    ('selector',      'Переводчик / селектор', 'Selector plate', 200),
    ('other',         'Прочее',            'Other',             900);

-- +goose Down
DROP TABLE parts;
DROP TABLE part_categories;
DROP TABLE device_models;
DROP TABLE manufacturers;
