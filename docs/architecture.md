# Архитектура GearboxCRM

Один Go-бинарь (веб-сервер + CLI) и PostgreSQL 19. Серверный HTML на `html/template` + HTMX,
без SPA и сборки фронтенда. Решения и их обоснования — `openspec/changes/add-workshop-crm/design.md`
(D1–D12), требования — `specs/*/spec.md` того же change.

## Слои (луковица)

Зависимости направлены только внутрь: домен не знает ни о чём, use case не знает про HTTP и SQL,
адаптеры реализуют порты, composition root собирает всё вместе.

```mermaid
flowchart TB
    subgraph outer["Внешний слой"]
        cmd["cmd/gearboxcrm<br/>CLI: serve · migrate · user · health"]
        boot["internal/bootstrap<br/>composition root"]
        web["internal/adapters/web<br/>net/http · middleware · шаблоны · HTMX"]
        pg["internal/adapters/pg<br/>pgx · sqlc · goose-миграции"]
        plat["internal/platform<br/>config · i18n · metrics · password"]
    end
    app["internal/app<br/>use cases + порты (интерфейсы репозиториев, TxManager, Clock)"]
    domain["internal/domain<br/>сущности, Money/Qty/Speed, FIFO, статусы, ресурс, прогноз"]

    cmd --> boot
    boot --> web & pg & app
    web --> app
    pg --> app
    app --> domain
    web --> plat
    cmd --> plat
```

| Пакет | Ответственность | Не делает |
|---|---|---|
| `internal/domain` | Сущности и value objects (`Money` — копейки, `Qty` — тысячные доли, `Speed` — м/с ↔ FPS, Дж), правила: FIFO-аллокация, переходы статусов, итоги заказа, ресурс установки, статистика настрела, прогноз расхода, валидация, доменные ошибки | Не импортирует ничего, кроме stdlib |
| `internal/app` | Use cases (`AuthService`, `CatalogService`, `ClientService`, `InventoryService`, `TemplateService`, `OrderService`, `AnalyticsService`), порты в `ports.go`, транзакционные границы | Не знает про HTTP, SQL, шаблоны |
| `internal/adapters/pg` | Реализация портов: запросы `queries/*.sql` → `sqlc` → `db/`, маппинг в доменные типы, `mapErr` (no rows → `ErrNotFound`, 23505/23503 → `ErrConflict`), `TxManager`, миграции под advisory lock | Не содержит бизнес-правил (кроме механики переноса ссылок при слиянии) |
| `internal/adapters/web` | Маршруты, middleware, разбор форм, рендер страниц и HTMX-фрагментов, CSV, i18n шаблонов, статика (HTMX, иконки) | Не ходит в БД, не считает деньги |
| `internal/platform` | Конфиг (`config.yaml` + `GB_*`), каталоги сообщений и форматирование ru/en, Prometheus-метрики, argon2id | Не зависит от `app`/`domain` (кроме форматирования) |
| `internal/bootstrap` | Сборка сервисов из адаптеров — общая для сервера, CLI и интеграционных тестов | — |
| `internal/testdb` | Мигрированная пустая БД `gearboxcrm_test` для интеграционных тестов | — |

Правила: интерфейсы объявляются на стороне потребителя (`app/ports.go`) и маленькие; каждый метод
репозитория рабочих данных принимает `domain.Scope` (мастер) — пути «без мастера» нет.

## Путь запроса

```mermaid
sequenceDiagram
    participant B as Браузер (HTMX)
    participant M as Middleware
    participant H as Handler (web)
    participant U as Use case (app)
    participant T as TxManager
    participant R as Repository (pg)
    participant D as PostgreSQL

    B->>M: POST /orders/42/components
    M->>M: recover · metrics · request id + лог · security headers
    M->>M: сессия по cookie → User, локаль · CrossOriginProtection (CSRF)
    M->>H: requireAuth
    H->>H: разбор формы → ComponentInput, Scope = текущий мастер
    H->>U: OrderService.AddComponent(ctx, scope, 42, in)
    U->>T: Do(ctx, fn)
    T->>D: BEGIN
    U->>R: LockOrder(scope, 42) FOR UPDATE · OrderByID — editable?
    U->>R: LockLots(scope, part) FOR UPDATE
    U->>U: domain.AllocateFIFO
    U->>R: AddLine · AddLineItem · ChangeLotQty · AddMove
    T->>D: COMMIT
    U-->>H: nil / FieldErrors / доменная ошибка
    H-->>B: фрагмент #work (200) · форма с ошибками (422) · страница ошибки (404/409/5xx)
```

- **Транзакции** открывает use case через `TxManager.Do`; репозитории берут `pgx.Tx` из контекста,
  поэтому один и тот же код работает внутри и вне транзакции; вложенные `Do` переиспользуют внешнюю.
- **Конкурентность**: любая правка заказа (строки, статус, шапка) сначала блокирует его строку
  (`LockOrder`), затем читает — параллельные запросы к одному заказу идут по очереди. Порядок
  блокировок: заказ → партии.
- **Ошибки**: `domain.FieldErrors` (поле → i18n-ключ) перерисовывают форму с 422;
  `ErrNotFound`/`ErrForbidden` → 404 (чужой id неотличим от несуществующего), `ErrConflict`,
  `ErrFrozen`, `ErrReplaced`, `ErrInvalidStatus`, `InsufficientStockError` → 409 с сообщением.
- **Рендер**: полная страница для обычных и boosted-запросов; именованный блок (`rows`, `work`,
  `merge-body`, …) — для HTMX-фрагментов. Страница ошибки при фрагментном запросе заменяет всю
  страницу (`HX-Retarget: body`).

## Изоляция мастеров

```mermaid
flowchart LR
    subgraph shared["Общие справочники (без master_id)"]
        manufacturers --> device_models
        manufacturers --> parts
        part_categories --> parts
    end
    subgraph tenant["Рабочие данные мастера (master_id + составные FK)"]
        clients --> devices --> orders --> order_lines --> order_line_items
        devices --> installations
        stock_items --> stock_lots --> stock_moves
        service_templates --> service_template_items
    end
    device_models -.-> devices
    parts -.-> stock_items & order_lines & installations & service_template_items
```

Три уровня защиты: (1) обязательный `Scope` в каждом use case и `WHERE master_id = $1` в каждом
запросе; (2) внешние ключи между рабочими таблицами — составные `(master_id, id)`, поэтому запись
одного мастера физически не может сослаться на запись другого; (3) интеграционные тесты изоляции.

## Модель данных

```mermaid
erDiagram
    users ||--o{ sessions : has
    users ||--o{ clients : "master_id"
    clients ||--o{ devices : owns
    device_models ||--o{ devices : "model"
    manufacturers ||--o{ device_models : makes
    manufacturers ||--o{ parts : makes
    part_categories ||--o{ parts : groups
    devices ||--o{ orders : visits
    clients ||--o{ orders : places
    orders ||--o{ order_lines : contains
    orders ||--o{ order_status_log : history
    order_lines ||--o{ order_line_items : "written off"
    order_lines ||--o{ order_line_replaces : replaces
    installations ||--o{ order_line_replaces : "closed by"
    devices ||--o{ installations : "has installed"
    parts ||--o{ installations : is
    users ||--o{ stock_items : "master_id"
    parts ||--o{ stock_items : "stocked as"
    stock_items ||--o{ stock_lots : lots
    stock_lots ||--o{ stock_moves : journal
    users ||--o{ service_templates : "master_id"
    service_templates ||--o{ service_template_items : consumables
    parts ||--o{ service_template_items : uses
```

- Деньги — `bigint` копеек, количества — `bigint` тысячных долей единицы, скорость — м/с (`double`).
- Итоги заказа (выручка, себестоимость, прибыль) не хранятся — считаются из строк.
- `stock_lots.qty_left` — денормализация журнала `stock_moves`; меняется только use case'ом вместе с
  записью в журнал в одной транзакции. Списание — FIFO под `SELECT … FOR UPDATE`.
- Ресурс установки: дни = снятие − установка; выстрелы = сумма опросов «сколько настреляно с
  прошлого визита» в визитах привода с датой в `(установка, снятие]`.

## Фронтенд

- `hx-boost` на `body`: ссылки и формы работают без перезагрузки, но каждая страница остаётся
  обычной HTML-страницей (прямые URL, «назад»). Формы работ внутри заказа — только через HTMX.
- Частичные обновления: живой поиск (`rows`), строки заказа (`work`), замены компонента,
  ленивая форма слияния дубликатов.
- JS — только `static/app.js`: подтверждения (`data-confirm`), строки шаблона услуги, мобильное
  меню, баннер сетевых ошибок. CSP `script-src 'self'`, инлайн-скриптов нет.
- i18n: `web/i18n/{ru,en}.toml`, функции шаблонов `t` / `n` (множественное число), форматирование
  денег, чисел и дат по локали; тест проверяет полноту обоих каталогов.

## Эксплуатация

| | Локально | Прод (AWS t4g.nano, eu-central-1) |
|---|---|---|
| Postgres | общий `../DataBases`, `127.0.0.1:5434` | PGDG Postgres 19 на инстансе, сокет, peer-auth |
| Приложение | `make run` → `127.0.0.1:8090` | systemd, встроенный TLS (autocert), `GOMEMLIMIT=96MiB` |
| Метрики | общий OTel Collector скрейпит `/metrics` → ClickHouse → Grafana `:3000` | `/metrics`, `/healthz`, `/readyz` на `127.0.0.1:9100` |
| Бэкапы | `make backup` в `../DataBases` | systemd-timer → `pg_dump` → S3 (30 дней / 1 год) |
| Доставка | — | `make deploy`: arm64-бинарь → S3 → SSM |

Логи — `log/slog` (текст локально, JSON в проде), одна строка на запрос с `request_id`,
`user`, кодом и временем; без паролей, токенов, телефонов и query-строк. Если задан
`OTEL_EXPORTER_OTLP_ENDPOINT` (локально его ставит `make run`), записи дублируются по OTLP/HTTP
в общий коллектор (`internal/platform/telemetry`); в проде переменная не задана — только journald.

## Производительность БД

Ревью на объёме ~5 лет работы двух мастеров (по 40 тыс. заказов, 80 тыс. строк и 36 тыс. партий
на мастера) — `make db-explain`: генератор `internal/adapters/pg/testdata/seed_volume.sql` и
EXPLAIN ANALYZE каждого основного запроса через обёртку над sqlc (`explain_test.go`, тег `explain`).

- Все внешние ключи и частые выборки покрыты индексами (миграции 00004–00006).
- Постраничные списки (клиенты, заказы) сначала выбирают страницу с общим числом, а суммы,
  счётчики и работы считают только для её строк.
- Карточки (заказ, привод, клиент, склад) — доли миллисекунды; списки — до ~20 мс; годовые
  отчёты — 10–30 мс; прогноз и ресурс читают все установки и визиты мастера (~50 мс) и считают
  в Go — при росте объёма это первые кандидаты на предварительную агрегацию.
