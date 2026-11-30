# Схема PostgreSQL TaskAPI

PostgreSQL запускается в Docker Compose с четвёртой недели. На этой неделе Go API работает на компьютере и подключается к опубликованному порту контейнера.

## Таблица `tasks`

| Колонка | Тип | Правила |
|---|---|---|
| `id` | `UUID` | Первичный ключ; UUID создаёт Go-приложение |
| `title` | `TEXT` | Обязательное; пустая строка запрещена |
| `description` | `TEXT` | Обязательное; по умолчанию `''` |
| `status` | `TEXT` | Обязательное; только `todo`, `in_progress`, `done` |
| `created_at` | `TIMESTAMPTZ` | Обязательное; по умолчанию текущее время |
| `updated_at` | `TIMESTAMPTZ` | Обязательное; по умолчанию текущее время |

При обновлении репозиторий явно задаёт новое значение `updated_at`. API обрезает пробелы в названии и отклоняет пустое после обрезки значение.

## Индексы

- Первичный ключ `id` обеспечивает поиск задачи по ID.
- Для списка с фильтром по статусу запланирован индекс `(status, created_at DESC, id ASC)`.
- Для списка без фильтра пока используем сортировку PostgreSQL без отдельного индекса.

## Миграции

- Инструмент: Goose v3 CLI, используем SQL-миграции.
- Каталог миграций: `db/migrations`.
- В одном `.sql`-файле размещаются секции `-- +goose Up` и `-- +goose Down`.
- Установка CLI: `go install github.com/pressly/goose/v3/cmd/goose@latest`.
- Goose подключается к базе через `DATABASE_URL`, переданный переменной `GOOSE_DBSTRING`; драйвер задаётся как `postgres`.

Применить все миграции:

```bash
GOOSE_DRIVER=postgres \
GOOSE_DBSTRING="$DATABASE_URL" \
GOOSE_MIGRATION_DIR=./db/migrations \
goose up
```

Откатить последнюю миграцию — выполнить ту же команду с `goose down` вместо `goose up`.

## Интеграционные тесты

Интеграционные тесты используют отдельную базу `taskapi_test`, заданную переменной `TEST_DATABASE_URL`. Создать её можно из корня проекта:

```bash
docker compose exec db psql -U taskapi -d taskapi -c "CREATE DATABASE taskapi_test OWNER taskapi;"
```

В `.env` добавьте URL этой базы с теми же реквизитами, что у локальной базы, но с именем `taskapi_test`:

```env
TEST_DATABASE_URL=postgres://taskapi:replace-me@localhost:5433/taskapi_test?sslmode=disable
```

После загрузки `.env` в окружение запустите `go test ./...`. Если `TEST_DATABASE_URL` не задан, интеграционные тесты пропускаются. Они проверяют, что имя базы оканчивается на `_test`, и запрещают совпадение имени базы с `DATABASE_URL` даже при разных адресах подключения. Тест списка удаляет старые строки из `tasks`, чтобы очистить остатки прерванного запуска; используйте `taskapi_test` только для тестов.

Тесты применяют миграции через установленный Goose CLI. Проверка миграций выполняет `down-to 0`, `up`, `down` и повторный `up`; это удаляет тестовую схему и все строки в `taskapi_test`. Храните там только данные тестов и никогда не направляйте `TEST_DATABASE_URL` на основную базу.
