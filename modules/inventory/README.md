# Inventory — каталог продуктов, инвентари и остатки

## Бизнес-логика

- Глобальный каталог продуктов: поиск, создание и переименование; изменение доступно Superuser.
- Остатки принадлежат инвентарю. Количества целочисленные, единицы — `g`, `ml`, `pcs`; доступное количество равно общему за вычетом зарезервированного.
- Резервирование, освобождение и списание выполняются в транзакции; остатки блокируются в устойчивом порядке, повтор операции с тем же идентификатором идемпотентен. Отменённая операция сохраняется, чтобы не возродить резерв при запоздалой доставке.
- Обработка событий MealPlanner и Shopping: начальное распределение, расширение резерва после пополнения, отмена, списание и физическое пополнение запасов.

## Контракты

- HTTP: `/api/public/v1/products`, `/api/public/v1/inventories` и вложенные `stocks`.
- Внутренний gRPC: каталог, остатки, проверка владельца, резервирование, освобождение, списание, пополнение.
- Входящие события: `mealplanner.MealPlanningRequested`, `MealCancellationRequested`, `MealCompletionRequested` и `shopping.PurchaseConfirmed`.
- Исходящие события: изменения запасов и каталога, результаты распределения, отмены, списания и пополнения, результаты привязки покупок к резервам, запросы аудита и уведомлений.

Контракты HTTP и событий описаны в `api/`. Публичные маршруты проходят через Gateway; внутренние вызовы выполняются в доверенной сети.

## Структура и гарантии

- `cmd` — запуск сервиса и сборка зависимостей.
- `internal/inventory/domain` — модели, бизнес-правила и интерфейсы репозиториев.
- `internal/inventory/app` — прикладные сценарии и транзакции SDK UnitOfWork.
- `internal/inventory/infra` — MySQL, обработчики контрактов и клиенты других сервисов.
- `config/gateway/routes.yaml` — маршрутизация HTTP через общий Gateway.

Изменения данных и соответствующие события outbox записываются в одной транзакции. Relay публикует события в RabbitMQ с повтором при ошибке публикации.

Доставка событий осуществляется как минимум один раз. Inbox подавляет повторную обработку уже зафиксированных идентификаторов событий. Ошибки обработки попадают в dead-letter queue; автоматический retry consumer не включён. Имена действующих durable-очередей сохранены для совместимости с развёрнутыми окружениями.

## Запуск

Из корня репозитория:

```sh
mise run local-up
```

Gateway проксирует запросы с префиксом `/inventory` на HTTP-порт сервиса `8082`. Бинарник запускает HTTP и внутренний gRPC, а также relay. Команда `message-handler` запускает consumer с отдельным HTTP endpoint `/healthz`.

## Конфигурация

| Переменная | Значение по умолчанию |
| --- | --- |
| `INVENTORY_APP_DEBUG` | `false` |
| `INVENTORY_APP_GRACE_TIMEOUT` | `30s` |
| `INVENTORY_HTTP_ADDRESS` | `:8082` |
| `INVENTORY_GRPC_ADDRESS` | `:8081` |
| `INVENTORY_MYSQL_ADDRESS` | `localhost:3306` |
| `INVENTORY_MYSQL_DATABASE` | `inventory` |
| `INVENTORY_MYSQL_USER` | `inventory` |
| `INVENTORY_MYSQL_PASSWORD` | `inventory` |
| `INVENTORY_MYSQL_MAX_CONNECTIONS` | `10` |
| `INVENTORY_MYSQL_CONNECTION_MAX_LIFETIME` | `30m` |
| `INVENTORY_MYSQL_CONNECTION_MAX_IDLE_TIME` | `5m` |
| `INVENTORY_MYSQL_CONNECT_TIMEOUT` | `5s` |
| `INVENTORY_MYSQL_READ_TIMEOUT` | `10s` |
| `INVENTORY_MYSQL_WRITE_TIMEOUT` | `10s` |
| `INVENTORY_AMQP_URL` | `amqp://local:local@localhost:5672/` |
| `INVENTORY_AMQP_QUEUE` | `inventory.echo` |
| `INVENTORY_AMQP_CONNECT_TIMEOUT` | `5s` |
| `INVENTORY_AMQP_PREFETCH_COUNT` | `10` |
| `INVENTORY_RELAY_INTERVAL` | `1s` |
| `INVENTORY_RELAY_BATCH_SIZE` | `100` |
| `INVENTORY_RELAY_PUBLISH_TIMEOUT` | `10s` |
| `INVENTORY_RELAY_LOCK_TIMEOUT` | `1s` |

DSN формируется рядом с connector через `mysqldriver.Config.FormatDSN()`;
`parseTime` и `utf8mb4` включаются там же. `--debug` также включает подробные логи.
Новые модули используют свой env-префикс.

Дополнительные настройки подключения к другим сервисам и имена очередей указаны в `internal/inventory/config/config.go`.

## Миграции и сборка

```sh
mise run //modules/inventory:generate-migration "Описание"
mise run //modules/inventory:build
```

Сборка генерирует контракты и создаёт Linux-бинарник в `dist/inventory`. Схема локальных участников рассчитана на чистую базу; переноса прежних централизованных прав нет. Не применяйте её поверх старых данных без отдельного плана миграции.

## Проверки

```sh
mise run //modules/inventory:test
mise run //modules/inventory:lint
mise run //modules/inventory:integration-tests
```

Первые две команды выполняют локальные тесты и статический анализ. Интеграционные проверки требуют Docker и проверяют бизнес-инварианты, сохранение данных и обработку событий.

Unit-тесты не запускают контейнеры; задача `integration-tests` рекурсивно запускает все пакеты `internal/integration-tests/...`.
- `internal/integration-tests` — сервисный контейнер, RabbitMQ, доставка событий и топология.
- `internal/integration-tests/mysql` — операции с MySQL, транзакции, HTTP/gRPC, inbox/outbox и резервирование.
- `internal/integration-tests/mysql/migrations` — чистая схема и обновление исторических данных.

Роли owner/editor/viewer хранятся в локальной таблице участников ресурса. Создатель получает owner в транзакции создания. Grant проверяет пользователя через Identity; смена/отзыв собственного права и удаление последнего owner запрещены.
