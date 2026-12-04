# Shopping — списки покупок и история

## Бизнес-логика

- Ручные потребности и автоматические дефициты, полученные из Inventory.
- Подтверждение покупки с идентификатором операции, количеством и целевым инвентарём. Повтор той же операции не увеличивает покупки.
- История хранит физическое пополнение и результат распределения покупки; обновление дефицита не стирает сведения о прошлых покупках.
- Отмена ревизии MealPlanner отменяет соответствующие автоматические потребности.

## Контракты

- HTTP: `/api/public/v1/shopping-lists`, вложенные `demands` и `purchases`.
- Внутренний gRPC: `CheckShoppingListAccess`.
- Входящие события: `inventory.AllocationCompleted`, `StockReplenished`, `PurchaseAllocationResolved` и `mealplanner.MealCancellationRequested`.
- Исходящие события: `PurchaseConfirmed`, `ShortagesCancelled`, запросы аудита и уведомлений.

Контракты HTTP и событий описаны в `api/`. Публичные маршруты проходят через Gateway; внутренние вызовы выполняются в доверенной сети.

## Структура и гарантии

- `cmd` — запуск сервиса и сборка зависимостей.
- `internal/shopping/domain` — модели, бизнес-правила и интерфейсы репозиториев.
- `internal/shopping/app` — прикладные сценарии и транзакции SDK UnitOfWork.
- `internal/shopping/infra` — MySQL, обработчики контрактов и клиенты других сервисов.
- `config/gateway/routes.yaml` — маршрутизация HTTP через общий Gateway.

Изменения данных и соответствующие события outbox записываются в одной транзакции. Relay публикует события в RabbitMQ с повтором при ошибке публикации.

Доставка событий осуществляется как минимум один раз. Inbox подавляет повторную обработку уже зафиксированных идентификаторов событий. Ошибки обработки попадают в dead-letter queue; автоматический retry consumer не включён. Имена действующих durable-очередей сохранены для совместимости с развёрнутыми окружениями.

## Запуск

Из корня репозитория:

```sh
mise run local-up
```

Gateway проксирует запросы с префиксом `/shopping` на HTTP-порт сервиса `8082`. Бинарник запускает HTTP и внутренний gRPC, а также relay. Команда `message-handler` запускает consumer с отдельным HTTP endpoint `/healthz`.

## Конфигурация

| Переменная | Значение по умолчанию |
| --- | --- |
| `SHOPPING_APP_DEBUG` | `false` |
| `SHOPPING_APP_GRACE_TIMEOUT` | `30s` |
| `SHOPPING_HTTP_ADDRESS` | `:8082` |
| `SHOPPING_GRPC_ADDRESS` | `:8081` |
| `SHOPPING_MYSQL_ADDRESS` | `localhost:3306` |
| `SHOPPING_MYSQL_DATABASE` | `shopping` |
| `SHOPPING_MYSQL_USER` | `shopping` |
| `SHOPPING_MYSQL_PASSWORD` | `shopping` |
| `SHOPPING_MYSQL_MAX_CONNECTIONS` | `10` |
| `SHOPPING_MYSQL_CONNECTION_MAX_LIFETIME` | `30m` |
| `SHOPPING_MYSQL_CONNECTION_MAX_IDLE_TIME` | `5m` |
| `SHOPPING_MYSQL_CONNECT_TIMEOUT` | `5s` |
| `SHOPPING_MYSQL_READ_TIMEOUT` | `10s` |
| `SHOPPING_MYSQL_WRITE_TIMEOUT` | `10s` |
| `SHOPPING_AMQP_URL` | `amqp://local:local@localhost:5672/` |
| `SHOPPING_AMQP_QUEUE` | `shopping.echo` |
| `SHOPPING_AMQP_CONNECT_TIMEOUT` | `5s` |
| `SHOPPING_AMQP_PREFETCH_COUNT` | `10` |
| `SHOPPING_RELAY_INTERVAL` | `1s` |
| `SHOPPING_RELAY_BATCH_SIZE` | `100` |
| `SHOPPING_RELAY_PUBLISH_TIMEOUT` | `10s` |
| `SHOPPING_RELAY_LOCK_TIMEOUT` | `1s` |

DSN формируется рядом с connector через `mysqldriver.Config.FormatDSN()`;
`parseTime` и `utf8mb4` включаются там же. `--debug` также включает подробные логи.
Новые модули используют свой env-префикс.

Дополнительные настройки подключения к другим сервисам и имена очередей указаны в `internal/shopping/config/config.go`.

## Миграции и сборка

```sh
mise run //modules/shopping:generate-migration "Описание"
mise run //modules/shopping:build
```

Сборка генерирует контракты и создаёт Linux-бинарник в `dist/shopping`. Схема локальных участников рассчитана на чистую базу; переноса прежних централизованных прав нет. Не применяйте её поверх старых данных без отдельного плана миграции.

## Проверки

```sh
mise run //modules/shopping:test
mise run //modules/shopping:lint
mise run //modules/shopping:integration-tests
```

Первые две команды выполняют локальные тесты и статический анализ. Интеграционные проверки требуют Docker и проверяют бизнес-инварианты, сохранение данных и обработку событий.

Unit-тесты находятся рядом с проверяемым кодом и не требуют инфраструктуры.
Интеграционные проверки транспорта и RabbitMQ находятся в `internal/integration-tests`,
а проверки репозиториев, транзакций, inbox/outbox и миграций MySQL — в
`internal/integration-tests/mysql`. Проверки обновления исторических данных находятся в
`internal/integration-tests/mysql/migrations`. Задача `integration-tests` запускает все подпакеты.

Права на списки покупок хранятся локально в Shopping; первый владелец создаётся атомарно со списком. Участники управляются через `/api/public/v1/shopping-lists/{listId}/members`.
