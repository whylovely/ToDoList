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
