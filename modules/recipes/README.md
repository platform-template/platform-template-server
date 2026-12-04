# Recipes — рецепты и порции

## Бизнес-логика

- Создание, редактирование, просмотр и архивирование рецептов с ингредиентами из каталога Inventory.
- Масштабирование ингредиентов по количеству порций с округлением вверх и проверкой переполнения.
- Проверки доступа к конкретному рецепту по локальным участникам; снимок рецепта сохраняет состав и инструкции для MealPlanner.

## Контракты

- HTTP: `/api/public/v1/recipes`, вложенный маршрут `ingredients`.
- Внутренний gRPC: `GetRecipeSnapshot` с идентификатором пользователя и количеством порций.
- Исходящие события: `RecipeCreated`, `RecipeRevised`, `RecipeArchived`, запросы аудита и уведомлений.
- Входящих бизнес-событий нет; отдельный consumer не требуется.

Контракты HTTP и событий описаны в `api/`. Публичные маршруты проходят через Gateway; внутренние вызовы выполняются в доверенной сети.

## Структура и гарантии

- `cmd` — запуск сервиса и сборка зависимостей.
- `internal/recipes/domain` — модели, бизнес-правила и интерфейсы репозиториев.
- `internal/recipes/app` — прикладные сценарии и транзакции SDK UnitOfWork.
- `internal/recipes/infra` — MySQL, обработчики контрактов и клиенты других сервисов.
- `config/gateway/routes.yaml` — маршрутизация HTTP через общий Gateway.

Изменения данных и соответствующие события outbox записываются в одной транзакции. Relay публикует события в RabbitMQ с повтором при ошибке публикации.

## Запуск

Из корня репозитория:

```sh
mise run local-up
```

Gateway проксирует запросы с префиксом `/recipes` на HTTP-порт сервиса `8082`. Бинарник запускает HTTP и внутренний gRPC, а также relay. Команда `service` используется по умолчанию.

## Конфигурация

| Переменная | Значение по умолчанию |
| --- | --- |
| `RECIPES_APP_DEBUG` | `false` |
| `RECIPES_APP_GRACE_TIMEOUT` | `30s` |
| `RECIPES_HTTP_ADDRESS` | `:8082` |
| `RECIPES_GRPC_ADDRESS` | `:8081` |
| `RECIPES_MYSQL_ADDRESS` | `localhost:3306` |
| `RECIPES_MYSQL_DATABASE` | `recipes` |
| `RECIPES_MYSQL_USER` | `recipes` |
| `RECIPES_MYSQL_PASSWORD` | `recipes` |
| `RECIPES_MYSQL_MAX_CONNECTIONS` | `10` |
| `RECIPES_MYSQL_CONNECTION_MAX_LIFETIME` | `30m` |
| `RECIPES_MYSQL_CONNECTION_MAX_IDLE_TIME` | `5m` |
| `RECIPES_MYSQL_CONNECT_TIMEOUT` | `5s` |
| `RECIPES_MYSQL_READ_TIMEOUT` | `10s` |
| `RECIPES_MYSQL_WRITE_TIMEOUT` | `10s` |
| `RECIPES_AMQP_URL` | `amqp://local:local@localhost:5672/` |
| `RECIPES_AMQP_CONNECT_TIMEOUT` | `5s` |
| `RECIPES_RELAY_INTERVAL` | `1s` |
| `RECIPES_RELAY_BATCH_SIZE` | `100` |
| `RECIPES_RELAY_PUBLISH_TIMEOUT` | `10s` |
| `RECIPES_RELAY_LOCK_TIMEOUT` | `1s` |

DSN формируется рядом с connector через `mysqldriver.Config.FormatDSN()`;
`parseTime` и `utf8mb4` включаются там же. `--debug` также включает подробные логи.
Новые модули используют свой env-префикс.

Дополнительные настройки подключения к другим сервисам и имена очередей указаны в `internal/recipes/config/config.go`.

## Миграции и сборка

```sh
mise run //modules/recipes:generate-migration "Описание"
mise run //modules/recipes:build
```

Сборка генерирует контракты и создаёт Linux-бинарник в `dist/recipes`. Схема локальных участников рассчитана на чистую базу; переноса прежних централизованных прав нет. Не применяйте её поверх старых данных без отдельного плана миграции.

## Проверки

```sh
mise run //modules/recipes:test
mise run //modules/recipes:lint
mise run //modules/recipes:integration-tests
```

Первые две команды выполняют локальные тесты и статический анализ. Интеграционные проверки требуют Docker и проверяют сохранение бизнес-данных, доступ и внутренний API.

Unit-тесты не запускают контейнеры; задача `integration-tests` рекурсивно запускает все пакеты `internal/integration-tests/...`.
- `internal/integration-tests/mysql` — репозитории, транзакции, HTTP/gRPC и backfill владельцев. Каждый сценарий создаёт независимую базу MySQL; отдельный образ сервиса для этих проверок не нужен.

Роли owner/editor/viewer хранятся в локальной таблице участников ресурса. Создатель получает owner в транзакции создания. Grant проверяет пользователя через Identity; смена/отзыв собственного права и удаление последнего owner запрещены.
