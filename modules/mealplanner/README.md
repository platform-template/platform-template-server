# MealPlanner — планирование питания

## Бизнес-логика

- Планы питания и позиции календаря: блюда на основе снимка рецепта или отдельные продукты.
- Для новой позиции проверяются права на план и связанные ресурсы; Inventory распределяет запасы, Shopping формирует дефициты.
- Изменение определения позиции создаёт новую ревизию после подтверждения отмены предыдущей; перенос даты сохраняет резерв.
- Завершение списывает зарезервированные ингредиенты, отмена освобождает резерв. Версии результатов защищают от устаревших событий.

## Контракты

- HTTP: `/api/public/v1/meal-plans`, вложенные `items`, `completion`, `cancellation` и `members`.
- Входящего gRPC API нет; сервис использует gRPC-клиентов Identity, Inventory, Recipes и Shopping.
- Входящие события: результаты распределения, отмены, списания, пополнения из Inventory и подтверждение отмены дефицитов из Shopping.
- Исходящие события: `MealPlanningRequested`, `MealCancellationRequested`, `MealCompletionRequested`, запросы аудита и уведомлений.

Контракты HTTP и событий описаны в `api/`. Публичные маршруты проходят через Gateway; внутренние вызовы выполняются в доверенной сети.

## Структура и гарантии

- `cmd` — запуск сервиса и сборка зависимостей.
- `internal/mealplanner/domain` — модели, бизнес-правила и интерфейсы репозиториев.
- `internal/mealplanner/app` — прикладные сценарии и транзакции SDK UnitOfWork.
- `internal/mealplanner/infra` — MySQL, обработчики контрактов и клиенты других сервисов.
- `config/gateway/routes.yaml` — маршрутизация HTTP через общий Gateway.

Изменения данных и соответствующие события outbox записываются в одной транзакции. Relay публикует события в RabbitMQ с повтором при ошибке публикации.

Доставка событий осуществляется как минимум один раз. Inbox подавляет повторную обработку уже зафиксированных идентификаторов событий. Ошибки обработки попадают в dead-letter queue; автоматический retry consumer не включён. Имена действующих durable-очередей сохранены для совместимости с развёрнутыми окружениями.

## Запуск

Из корня репозитория:

```sh
mise run local-up
```

Gateway проксирует запросы с префиксом `/mealplanner` на HTTP-порт сервиса `8082`. Бинарник запускает HTTP, а также relay. Команда `message-handler` запускает consumer с отдельным HTTP endpoint `/healthz`.

## Конфигурация

| Переменная | Значение по умолчанию |
| --- | --- |
| `MEALPLANNER_APP_DEBUG` | `false` |
| `MEALPLANNER_APP_GRACE_TIMEOUT` | `30s` |
| `MEALPLANNER_HTTP_ADDRESS` | `:8082` |
| `MEALPLANNER_MYSQL_ADDRESS` | `localhost:3306` |
| `MEALPLANNER_MYSQL_DATABASE` | `mealplanner` |
| `MEALPLANNER_MYSQL_USER` | `mealplanner` |
| `MEALPLANNER_MYSQL_PASSWORD` | `mealplanner` |
| `MEALPLANNER_MYSQL_MAX_CONNECTIONS` | `10` |
| `MEALPLANNER_MYSQL_CONNECTION_MAX_LIFETIME` | `30m` |
| `MEALPLANNER_MYSQL_CONNECTION_MAX_IDLE_TIME` | `5m` |
| `MEALPLANNER_MYSQL_CONNECT_TIMEOUT` | `5s` |
| `MEALPLANNER_MYSQL_READ_TIMEOUT` | `10s` |
| `MEALPLANNER_MYSQL_WRITE_TIMEOUT` | `10s` |
| `MEALPLANNER_AMQP_URL` | `amqp://local:local@localhost:5672/` |
| `MEALPLANNER_AMQP_QUEUE` | `mealplanner.echo` |
| `MEALPLANNER_AMQP_CONNECT_TIMEOUT` | `5s` |
| `MEALPLANNER_AMQP_PREFETCH_COUNT` | `10` |
| `MEALPLANNER_RELAY_INTERVAL` | `1s` |
| `MEALPLANNER_RELAY_BATCH_SIZE` | `100` |
| `MEALPLANNER_RELAY_PUBLISH_TIMEOUT` | `10s` |
| `MEALPLANNER_RELAY_LOCK_TIMEOUT` | `1s` |

DSN формируется рядом с connector через `mysqldriver.Config.FormatDSN()`;
`parseTime` и `utf8mb4` включаются там же. `--debug` также включает подробные логи.
Новые модули используют свой env-префикс.

Дополнительные настройки подключения к другим сервисам и имена очередей указаны в `internal/mealplanner/config/config.go`.

## Миграции и сборка

```sh
mise run //modules/mealplanner:generate-migration "Описание"
mise run //modules/mealplanner:build
```

Сборка генерирует контракты и создаёт Linux-бинарник в `dist/mealplanner`. Первый владелец и план создаются атомарно; роли хранятся в `meal_plan_members`. Схема ACL рассчитана на новую базу без переноса старых прав. Не применяйте её поверх прежних данных без отдельного плана миграции.

## Проверки

```sh
mise run //modules/mealplanner:test
mise run //modules/mealplanner:lint
mise run //modules/mealplanner:integration-tests
```

Первые две команды выполняют локальные тесты и статический анализ. Интеграционные проверки требуют Docker и проверяют бизнес-инварианты, сохранение данных и обработку событий.

Unit-тесты находятся рядом с проверяемым кодом и не требуют инфраструктуры.
Интеграционные проверки транспорта и RabbitMQ находятся в `internal/integration-tests`,
а проверки репозиториев, транзакций, inbox/outbox и миграций MySQL — в
`internal/integration-tests/mysql`. Задача `integration-tests` запускает все подпакеты.
