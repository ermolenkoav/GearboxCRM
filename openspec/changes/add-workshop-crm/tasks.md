## 0. Инфраструктура (выполнено)
- [x] 0.1 `PgVectorData` → `DataBases`; данные pgvector → `data/pgvector/`, init → `init/pgvector/`
- [x] 0.2 Общий compose: pgvector (5433), postgres:19-trixie (5434), Prometheus (9090, история перенесена из `interviewpulse_prom-data`)
- [x] 0.3 `init/postgres`: роль `gearboxcrm`, базы `gearboxcrm`, `gearboxcrm_test`; цель `gearboxcrm` в `prometheus.yml`
- [x] 0.4 go.kb.assistant и InterviewPulse переключены на `../DataBases`; Prometheus убран из compose InterviewPulse

## 1. Каркас
- [x] 1.1 Go-модуль, слои `domain`/`app`/`adapters/{pg,web}`/`platform`/`cmd`, Makefile (`db`, `run`, `test`, `test-integration`, `lint`, `generate`)
- [x] 1.2 Конфиг `config.yaml` + env, `slog`, graceful shutdown
- [x] 1.3 pgx-пул, `TxManager` (tx в контексте), goose-миграции под advisory lock, sqlc, `internal/testdb` для интеграционных тестов
- [x] 1.4 Value objects `Money`, `Qty`, `Speed`, `MasterID`, `Page` + unit-тесты
- [x] 1.5 Web-основа: layout, иконка DonStrike (favicon/PWA-иконки), HTMX 2 (локально), `render` полная/фрагмент, маппер ошибок, общие partials (table, pager, search, field, money)
- [x] 1.6 i18n: `platform/i18n`, `ru.toml`/`en.toml`, `t`-функция, форматирование дат/чисел/денег, плюрализация, тест полноты ключей (i18n)
- [x] 1.7 `/metrics`, `/healthz`, `/readyz`, метрики HTTP (observability)

## 2. Аутентификация и изоляция
- [x] 2.1 `users`, `sessions`; argon2id; CLI `user create --admin` (auth)
- [x] 2.2 Вход/выход, middleware сессии, скользящее продление, rate limit, `CrossOriginProtection`
- [x] 2.3 Мои сессии: список и завершение; смена пароля; язык в профиле
- [x] 2.4 Админ: пользователи (создать, заблокировать, сбросить пароль → сброс сессий)
- [x] 2.5 `Scope` в use case, составные FK `(master_id, id)`; интеграционный тест изоляции на каждый репозиторий (tenancy)

## 3. Справочники (catalog)
- [x] 3.1 Фирмы, модели, категории (ru/en), запчасти; поиск с подсказками; CRUD-хелпер
- [x] 3.2 Права: добавляет любой, правит/удаляет admin; слияние дубликатов фирм, моделей и запчастей
- [x] 3.3 Сиды: популярные фирмы и категории компонентов

## 4. Клиенты и приводы
- [x] 4.1 Клиенты: CRUD, нормализация телефона, поиск, дубль по телефону (clients)
- [x] 4.2 Приводы клиента: CRUD, карточка с историей (devices)

## 5. Склад и услуги
- [x] 5.1 `domain.AllocateFIFO` + табличные тесты (inventory)
- [x] 5.2 Поступление партий, карточка склада, остатки, журнал, корректировка с причиной
- [x] 5.3 Конкурентное списание (`FOR UPDATE`), интеграционный тест на гонку
- [x] 5.4 Шаблоны услуг с расходниками, нормативная себестоимость (service-templates)

## 6. Заказы
- [x] 6.1 Приёмка: клиент/привод новый или существующий, скорость (м/с|FPS), масса шара, опрос настрела, номер `ГГГГ-NNNN` (orders)
- [x] 6.2 Строки-услуги (из шаблона с правкой и произвольные), строки-компоненты (в т.ч. запчасть клиента), FIFO-списание и возврат
- [x] 6.3 Статусы и журнал переходов, выдача, отмена, повторное открытие
- [x] 6.4 Итоги заказа (доменная функция), доска и список с фильтрами

## 7. Ресурс компонентов (part-lifecycle)
- [x] 7.1 Установки: создание при выдаче, закрытие заменяемых, ручная установка
- [x] 7.2 Расчёт ресурса (дни, выстрелы) — доменная функция + тесты; наработка открытых установок
- [x] 7.3 Ресурс на карточках привода и клиента; статистика настрела привода

## 8. Аналитика (analytics)
- [x] 8.1 Финансы по годам/месяцам, сравнение с прошлым годом
- [x] 8.2 Затраты по запчастям и категориям
- [x] 8.3 Клиенты, приводы (фирмы/модели), ресурс запчастей
- [x] 8.4 Прогноз (темп + износ) в `domain/forecast` + тесты; рекомендация закупки на 3/6/12 мес
- [x] 8.5 SVG-графики на сервере, CSV-экспорт

## 9. Деплой (deployment)
- [x] 9.1 Dockerfile (multi-stage, arm64, distroless), `gearboxcrm health`
- [x] 9.2 autocert-TLS в приложении, systemd-юнит, cloud-init (Debian 13, PGDG Postgres 19 под 512 МБ, swap)
- [x] 9.3 Terraform: SG, EC2 t4g.nano, EIP, S3 + lifecycle, IAM-роль (написан, не применялся)
- [x] 9.4 Бэкапы systemd-timer → S3, `make restore-check`; `make deploy` (arm64-бинарь через S3 + SSM; на AWS не проверялось)
- [~] 9.5 Замер памяти: локально app ~76 МБ RSS (heap 17 МБ), Postgres ~65 МБ; на самом t4g.nano — после развёртывания

## 10. Завершение
- [ ] 10.1 README (локальный запуск, прод, бэкапы), golangci-lint чисто, покрытие домена ≥ 90 %
- [ ] 10.2 `openspec archive add-workshop-crm`
