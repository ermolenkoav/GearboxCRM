## ADDED Requirements

### Requirement: Метрики
Приложение SHALL отдавать `/metrics` (Prometheus): HTTP-запросы и длительность по маршруту и
статусу, активные сессии, успешные/неуспешные входы, состояние БД, версия сборки. Локально их
собирает общий Prometheus `../DataBases` (job `gearboxcrm`). В проде `/metrics` MUST NOT быть
доступен снаружи.

#### Scenario: Локальный скрейп
- **WHEN** приложение запущено через `make run`
- **THEN** цель `gearboxcrm` в Prometheus `http://127.0.0.1:9090` — `up`

### Requirement: Health и логи
Приложение SHALL отдавать `/healthz` (процесс жив) и `/readyz` (БД доступна) и писать
структурные логи `slog` с id запроса и id пользователя, без паролей, токенов и телефонов.

#### Scenario: БД недоступна
- **WHEN** Postgres остановлен
- **THEN** `/readyz` отвечает `503`, `/healthz` — `200`
