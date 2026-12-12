# Service template

Каркас Go-модулей с HTTP/OpenAPI, gRPC/protobuf и событийным взаимодействием через `go-sdk`.

## Проверка и локальное окружение

Нужны mise, Python 3 и Docker.

```sh
mise trust
mise install
mise run generate-module billing
mise run all
mise run local-up
```

`local-up` находит все `modules/*/compose.yaml`, генерирует контракты и собирает
Linux-бинарники через модульные задачи mise. Затем запускает общую инфраструктуру,
создаёт базы и пользователей из модульных `docker/mysql/init.sql` и поднимает
сервисы. SQL подготовки запускается при каждом старте, чтобы новые модули работали
и с уже существующим volume MySQL.

Корневой `compose.yaml` содержит Gateway, MySQL, RabbitMQ и Temporal с PostgreSQL. Каждый модуль описывает
свои сервисы, очередь, настройки подключения и подготовку базы у себя.

По умолчанию Gateway собирается из соседнего репозитория `../gateway` в образ
`distributed-programming-gateway:local`. При использовании заранее собранного
совместимого образа задайте `LOCAL_GATEWAY_IMAGE`. Общая конфигурация gateway
находится в `config/gateway/`, маршруты и объявления интерцепторов каждого
модуля — в `modules/<name>/config/gateway/`.

Перед `local-up` и `local-config` задача рекурсивно собирает `.yaml`/`.yml` из
этих каталогов в `dist/local/gateway/`. Учитываются модули с `compose.yaml`;
одноимённые файлы разных модулей не конфликтуют, удалённые конфиги убираются.
Этот каталог монтируется в `/config` read-only. YAML не объединяется скриптом:
проверка и merge по `kind`/`weight` выполняются самим gateway. При пересечении
маршрутов задавайте разные `weight`; больший вес имеет приоритет.

`local-up` сначала проверяет конфиги командой `check-config` из образа gateway,
затем запускает окружение. Хеш содержимого передаётся в Compose, поэтому повторный
`local-up` пересоздаёт gateway после изменения конфигов. Hot reload отсутствует.
Не редактируйте `dist/local/gateway/` вручную. Для полного окружения используйте
`mise run local-up`: он применяет ограничения на публикацию внутренних портов.
`local-config` показывает итоговый Compose, но не применяет его к последующему
прямому вызову `docker compose`. Исходные модульные Compose-файлы предназначены
также для доверенной отладки и не должны запускаться с опубликованными внутренними
портами в недоверенной сети.

Каждый новый модуль получает маршрут `/<name>/api/...` с удалением `/<name>`
перед проксированием на `<name>-service:8082` внутри Compose-сети. Например:

```sh
curl -X POST localhost/billing/api/public/v1/echo \
  -H 'Content-Type: application/json' -d '{"body":"привет"}'
curl -f localhost:15000/readyz
```

Gateway работает и без модулей: неизвестные маршруты возвращают 404.
Порты задаются через `LOCAL_GATEWAY_PORT` (80) и
`LOCAL_GATEWAY_HEALTH_PORT` (15000).

```sh
mise run local-config
mise run local-status
mise run local-logs
mise run local-down
```

`local-config` показывает объединённую конфигурацию без запуска контейнеров.
`local-down` сохраняет volumes с данными. Имя Compose-проекта задаётся через
`LOCAL_ENV_PROJECT` (по умолчанию `distributed-programming-local`).

По умолчанию публикуются только HTTP и health-порт Gateway. MySQL, RabbitMQ,
внутренние HTTP и gRPC доступны только внутри Compose-сети.

Для локальной отладки доверенного контура можно использовать:

```sh
mise run local-debug-config
mise run local-debug-up
```

Отладочные порты привязываются к 127.0.0.1. Это привилегированный режим: прямые
внутренние API обходят проверки Gateway, поэтому не предоставляйте к ним доступ
недоверенным процессам. Назначения задаются через `<MODULE>_GRPC_PORT`,
`<MODULE>_HTTP_PORT`, `<MODULE>_MESSAGE_HANDLER_PORT`, `LOCAL_MYSQL_PORT`,
`LOCAL_AMQP_PORT` и `LOCAL_AMQP_MANAGEMENT_PORT`.

```sh
curl -X POST localhost:8082/api/public/v1/echo \
  -H 'Content-Type: application/json' -d '{"body":"привет"}'
```

Ответ содержит `operationID`; consumer пишет `echo received` в JSON-лог.
Подробности контрактов, настроек и гарантий: [README шаблона](mise-tasks/generate-module.d/README.md.tpl).

## Демонстрационные данные

[Сиды, credentials и инструкция запуска](seeds/README.md).

## Ресурсные права

Inventory, Recipes, MealPlanner и Shopping самостоятельно хранят участников
своих ресурсов. Первый owner создаётся в той же транзакции, что и ресурс.
Права owner/editor/viewer проверяются в модуле-владельце; управление участниками
доступно через вложенный ресурс `members`. Глобальные права Authz и ресурсные
права независимы: Superuser не получает автоматически доступ к чужим ресурсам.
Внутренние вызовы проверки связанных ресурсов направляются в соответствующий
модуль через gRPC. Отдельного сервиса Access нет.

Схема ACL рассчитана на чистые базы. Старые миграции и таблицы централизованных
прав не используются; автоматический перенос прежних прав не предусмотрен.
Не запускайте новую версию поверх существующих данных без отдельного плана
миграции. Для проверки используйте изолированное окружение с новыми volumes.

## Сквозной Request ID

Gateway сохраняет входящий `X-Request-ID` либо генерирует случайный ID,
если заголовок отсутствует или пуст. Идентификатор передаётся в
`ProcessingContext.RequestId` и заголовке запроса к сервису.
HTTP/gRPC runtime сохраняет непрозрачный строковый ID в context и передаёт
его через metadata `x-request-id`. Платформа принимает от 1 до 255 печатных
ASCII-символов без пробелов по краям; при отсутствии или недопустимом
значении runtime генерирует новый ID. Это ограничение платформы для
совместимости HTTP, gRPC и хранения, а не требование формата UUID.
HTTP-сервисы возвращают свой ID в заголовке ответа; ошибки, сформированные
самим Gateway, могут не содержать заголовка.
BFF передаёт исходный `X-Request-ID` при вызове Notifications через Gateway
и проверяет совпадение ID в успешном ответе. Request ID не подтверждает
личность, подлинность запроса или его уникальность.

SDK event v0.0.6 самостоятельно управляет своим CorrelationID и не предоставляет
публичный setter. Поэтому исходный Request ID сохраняется в дополнительном
поле protobuf-события `request_id = 100`, а не заменяет CorrelationID, EventID,
revision или operation ID. `lib/event` записывает его перед Outbox и
восстанавливает до Inbox/UOW. Для новых event payloads добавляйте это поле,
а типы принимаемых событий регистрируйте в `domainevent.WithRequestID`.
Старые события и записи без ID остаются совместимыми. XA journal также хранит
исходный ID для восстановления регистрации.

Superuser может найти цепочку бизнес-аудита через
`GET /audit/api/public/v1/audit/entries?requestId=<ID>`. У одного запроса
может быть несколько событий и несколько записей аудита. Новая независимая пользовательская команда без входящего заголовка
получает новый Request ID, даже если работает с той же Saga. Расширенная настройка логирования и distributed tracing не входят
в этот этап.

## Числовые ограничения публичных команд

Каждый домен самостоятельно задаёт пределы новых команд: количество 1…1 000 000 000
базовых единиц, порции рецепта и плана 1…10 000. Внутренние значения int64/uint64
и ранее принятые Saga-операции сохраняют исходный диапазон. Проверка точности
JSON-чисел (0…2^53−1) — инфраструктурная функция `lib/runtime/jsonnumber`,
не бизнес-политика.

Новые ручные пополнения и покупки проверяются транзакционно; покупка также
учитывает запас для известного автоматического дефицита. Точный повтор ранее
принятой покупки сохраняет исходное количество, даже выше нового лимита.
Непредставимые исторические и асинхронные значения возвращают явную ошибку,
а не округляются. Глобальное резервирование числовой ёмкости не вводится.

## Хореографии

### Планирование блюда

```mermaid
sequenceDiagram
    actor C as Клиент через Gateway
    participant M as MealPlanner
    participant R as Recipes
    participant Q as RabbitMQ
    participant I as Inventory
    participant S as Shopping
    C->>M: POST /mealplanner/api/public/v1/meal-plans/{planId}/items
    M->>M: Проверить ACL плана
    M->>I: gRPC CheckInventoryAccess
    I-->>M: Права редактора
    alt Позиция с рецептом
        M->>R: gRPC GetRecipeSnapshot
        R-->>M: Снимок с ингредиентами
    else Отдельный продукт
        M->>I: gRPC GetProduct
        I-->>M: Продукт
    end
    M->>M: Позиция с week_start, без list ID, Outbox
    M-->>C: 201
    M->>Q: MealPlanningRequested (week_start)
    Q->>I: MealPlanningRequested
    I->>I: Резервирование, allocation, Outbox
    I->>Q: AllocationCompleted (week_start, result_version)
    par Состояние блюда
        Q->>M: AllocationCompleted
        M->>M: ready или missing
    and Список покупок
        Q->>S: AllocationCompleted
        S->>S: Заблокировать источник, сверить маршрут, версию и хеш
        alt Первый положительный дефицит, доступ разрешён
            S->>S: Найти/создать список, привязка, потребности и Outbox
            S->>Q: WeeklyShortagesRecorded (week_start, list ID)
            Q->>M: WeeklyShortagesRecorded
            M->>M: Привязать ID к действующей ревизии
        else Первый положительный дефицит, отказ ACL
            S->>S: Отметить отклонённый источник и Outbox
            S->>Q: WeeklyShortagesRejected (week_start)
        else Нулевой дефицит непривязанного источника
            S->>S: Сохранить результат без списка
        else Уже привязанный источник
            S->>S: Согласовать потребности существующего списка
        end
    end
    opt Привязка отклонена
        Q->>M: WeeklyShortagesRejected
        M->>M: cancelling + уведомление + Outbox
        M->>Q: MealCancellationRequested (week_start)
        par Inventory
            Q->>I: MealCancellationRequested
            I->>I: Освободить резервы
            I->>Q: AllocationCancelled
            Q->>M: AllocationCancelled
        and Shopping
            Q->>S: MealCancellationRequested
            S->>S: Отменить источник
            S->>Q: ShortagesCancelled
            Q->>M: ShortagesCancelled
        end
        M->>M: После обоих подтверждений — cancelled
    end
```

### Наследование доступа плана

```mermaid
sequenceDiagram
    actor C as Клиент через Gateway
    participant M as MealPlanner
    participant Q as RabbitMQ
    participant I as Inventory
    participant S as Shopping
    C->>M: GET sharing-preview (owner)
    M->>S: gRPC ListWeeklyLists
    S-->>M: ID и названия существующих недель
    M-->>C: inventoryIds + weeklyLists
    C->>M: Выдать/изменить/отозвать роль участника
    M->>M: Изменить membership, access_version, Outbox
    M-->>C: 204
    M->>Q: MealPlanAccessChanged (полный снимок, version)
    par Проекция Inventory
        Q->>I: MealPlanAccessChanged
        I->>I: Inbox, блокировка версии, замена plan grants
        I->>I: Owner плана → editor инвентаря
    and Проекция Shopping
        Q->>S: MealPlanAccessChanged
        S->>S: Inbox, блокировка версии, замена plan members
        S->>S: Owner плана → owner списка
    end
    Q->>S: AllocationCompleted (первый положительный дефицит)
    S->>M: gRPC GetPlanAccess перед созданием/повторным использованием
    M-->>S: Актуальный снимок ACL
    S->>S: Проверить actor, применить версию, создать список без direct owner
    S->>S: Наследовать роли участников плана
```

### Покупка и пополнение запасов

```mermaid
sequenceDiagram
    actor C as Клиент через Gateway
    participant S as Shopping
    participant Q as RabbitMQ
    participant I as Inventory
    participant M as MealPlanner
    C->>S: POST /shopping/api/public/v1/shopping-lists/{listId}/demands/{demandId}/purchases
    S->>I: gRPC CheckInventoryAccess
    I-->>S: Доступ
    S->>S: Purchase, Demand, Outbox
    S-->>C: 202
    S->>Q: PurchaseConfirmed
    Q->>I: PurchaseConfirmed
    I->>I: Пополнение stock один раз по operation_id, источник покупки, Outbox
    I->>Q: StockReplenished
    par Подтверждение пополнения
        Q->>S: StockReplenished
        S->>S: replenished
    and Связь с блюдом
        Q->>M: StockReplenished
        alt Ручная потребность
            M->>M: Нет связанной ревизии, пропустить
        else Действующая ревизия
            M->>M: Проверить revision и list_id, при необходимости привязать список
            M->>Q: MealPlanningRequested (extend_reservation, operation_id)
        else Отменённая или заменённая ревизия
            M->>Q: MealPlanningRequested (skip_replenishment_allocation)
        end
    end
    opt Автоматическая потребность
        Q->>I: MealPlanningRequested
        I->>I: Проверить источник операции, расширить резерв при возможности
        I->>Q: PurchaseAllocationResolved
        par История покупки
            Q->>S: PurchaseAllocationResolved
            S->>S: Сохранить результат привязки покупки
        and Результат распределения
          opt Резерв расширен
            I->>Q: AllocationCompleted (result_version + 1)
            par Состояние блюда
                Q->>M: AllocationCompleted
                M->>M: ready или missing
            and Остаток потребности
                Q->>S: AllocationCompleted
                S->>S: Обновить дефицит
            end
          end
        end
    end
```

### Приготовление блюда

```mermaid
sequenceDiagram
    actor C as Клиент через Gateway
    participant M as MealPlanner
    participant Q as RabbitMQ
    participant I as Inventory
    C->>M: POST /mealplanner/api/public/v1/meal-plans/{planId}/items/{itemId}/completion
    M->>M: ready → completing, Outbox
    M-->>C: 204
    M->>Q: MealCompletionRequested
    Q->>I: MealCompletionRequested
    I->>I: Списать резервы ревизии из физических запасов, Outbox
    I->>Q: AllocationConsumed
    Q->>M: AllocationConsumed
    M->>M: completing → completed
```

### Отмена блюда

```mermaid
sequenceDiagram
    actor C as Клиент через Gateway
    participant M as MealPlanner
    participant Q as RabbitMQ
    participant I as Inventory
    participant S as Shopping
    C->>M: POST /mealplanner/api/public/v1/meal-plans/{planId}/items/{itemId}/cancellation
    M->>M: cancelling, Outbox
    M-->>C: 204
    M->>Q: MealCancellationRequested
    par Освобождение резервов
        Q->>I: MealCancellationRequested
        I->>I: Отменить allocation и резервы, Outbox
        I->>Q: AllocationCancelled
        Q->>M: AllocationCancelled
    and Отмена потребностей
        Q->>S: MealCancellationRequested
        S->>S: Tombstone источника, отмена потребностей, Outbox
        S->>Q: ShortagesCancelled
        Q->>M: ShortagesCancelled
    end
    M->>M: После обоих подтверждений — cancelled
```

### Замена ревизии и перенос между неделями

```mermaid
sequenceDiagram
    actor C as Клиент через Gateway
    participant M as MealPlanner
    participant Q as RabbitMQ
    participant I as Inventory
    participant S as Shopping
    C->>M: PUT или PATCH /mealplanner/api/public/v1/meal-plans/{planId}/items/{itemId}
    alt Перенос в той же неделе без изменения определения
        M->>M: Изменить время, сохранить revision и резервы
        M-->>C: PATCH 204 / PUT 202
    else Изменение определения или перенос в другую неделю
        M->>M: Сохранить ожидающую замену, cancelling
        M-->>C: PATCH 204 / PUT 202
        M->>Q: MealCancellationRequested (старая revision)
        par Inventory
            Q->>I: MealCancellationRequested
            I->>I: Освободить старые резервы
            I->>Q: AllocationCancelled
            Q->>M: AllocationCancelled
        and Shopping
            Q->>S: MealCancellationRequested
            S->>S: Отменить потребности старого источника
            S->>Q: ShortagesCancelled
            Q->>M: ShortagesCancelled
        end
        M->>M: Оба подтверждения, новая revision, planning
        M->>Q: MealPlanningRequested (новая revision)
        Q->>I: MealPlanningRequested
        I->>Q: AllocationCompleted
        par Новое состояние
            Q->>M: AllocationCompleted
            M->>M: ready или missing
        and Новые потребности
            Q->>S: AllocationCompleted
            alt Положительный дефицит и доступ к списку
                S->>S: Найти или создать список недели
                S->>Q: WeeklyShortagesRecorded
                Q->>M: WeeklyShortagesRecorded
                M->>M: Привязать ID к новой ревизии
            else Нулевой дефицит
                S->>S: Сохранить результат без списка
            else Отказ ACL при первой привязке
                S->>Q: WeeklyShortagesRejected
                Q->>M: WeeklyShortagesRejected
                M->>M: cancelling
                M->>Q: MealCancellationRequested (новая revision)
                Note over M,S: Компенсация как на диаграмме отмены
            end
        end
    end
```

## Temporal: оркестрация подписки

Subscription использует Temporal для долгоживущего процесса:
создание → ожидание подтверждения оплаты → выдача доступа → активация →
уведомление → истечение срока и отзыв прав. При неудачной выдаче доступов
workflow выполняет компенсирующий отзыв. Отказ уведомления не отменяет подписку.
MealPlanner/Inventory/Shopping сохраняют событийную хореографию.

Локальный Compose включает Temporal Server 1.29.1, PostgreSQL 16 и отдельный
subscription-worker. Temporal хранит историю workflow в PostgreSQL;
Subscription хранит бизнес-состояние в своей MySQL. Ни один из новых
внутренних портов не публикуется. Это конфигурация для разработки.
Оплата пока симулируется подтверждением Superuser, без денежных операций;
описание публичных маршрутов и состояний — в [Subscription](modules/subscription/README.md).

## Новый модуль и миграции

```sh
mise run generate-module billing
mise run //modules/billing:all
mise run //modules/billing:generate-migration "Create invoices table"
```

Исходник шаблона находится в `mise-tasks/generate-module.d` и не входит в `go.work`
или список модулей mise. Все файлы шаблона имеют суффикс `.tpl`.
Генератор записывает их в `modules/<name>` без этого суффикса, переименовывает module path, импорты,
каталог `internal/template`, protobuf-сервисы, CLI/env-префиксы и модульный Compose.
Затем генерирует Go-код из контрактов и добавляет модуль в `go.work`.
Имя модуля должно соответствовать `[a-z][a-z0-9_]*`; существующий каталог не перезаписывается.

Генерация рекурсивно находит все `.proto` внутри модуля, включая `internal` и
другие директории. Go-файлы создаются рядом с исходными схемами.
Protobuf-дескрипторы используют путь с именем модуля, например
`billing/api/events/events.proto`. Это позволяет импортировать контракты разных
модулей в одном приложении без конфликта регистрации одинаковых имён `.proto`.
В `.proto` import задаётся от общей директории `modules`, например
`import "billing/internal/messages/types.proto";`. Один и тот же файл всегда
должен иметь один канонический путь, включая имя модуля. Для импорта Go-пакетов
между директориями задаётся полный `go_package`, например
`billing/internal/messages;messages`. Импорт контрактов между Go-модулями
оформляется через `require` и локальный `replace` в `go.mod`.

Генератор миграций создаёт `version<timestamp>.go` и регистрирует миграцию в
`factory.go`. Пока `Up` не реализован, миграция возвращает ошибку. Версия всегда
больше существующих, в том числе при генерации нескольких миграций в одну секунду.

Пример gRPC-интерцептора находится в `internal/<name>/infra/handlers/gateway`
каждого нового модуля и подключён к его маршруту. Контракт gateway `v0.0.1`
скопирован в `lib/gateway/interceptor` (изменён только `go_package`);
`mise run //lib:generate` генерирует общий Go-пакет для всех модулей. При обновлении
контракта синхронизируйте `.proto` с gateway. Примеры запросов и решений приведены
в README создаваемого модуля.

Общий exchange `domain-event` описан в `lib/event`. Модули описывают свои очереди
и bindings, сохраняя общий exchange.

## Проверки

```sh
mise run all
mise run //modules/billing:integration-tests
mise run check-generator
mise run check-local-env
mise run check-local-env -- --compose
```

`all` выполняет генерацию, tidy, Linux-сборку, unit и интеграционные тесты, lint. Интеграционные
тесты находятся в `internal/integration-tests` и исключены из обычной задачи `test`.
Задача mise собирает Linux-бинарник и Docker-образ модуля. `TestMain` поднимает
MySQL, RabbitMQ, сервис и consumer в общей изолированной Docker-сети.
Оба приложения запускаются из собранного образа; API доступны через случайные
порты хоста.

Проверка генераторов работает во временной копии: создаёт `sample_echo` и `sample_other`,
проверяет совместный импорт RPC/event-контрактов двух модулей, генерацию вне `api`,
междиректорный Protobuf import, миграции,
объединение Compose и полный `all`, а также отказ при
неверном имени и очистку после ошибки генерации.

## Docker

Dockerfile только копирует готовый бинарник. Сборка выполняется локально:

```sh
mise run //modules/billing:build
docker build -t distributed-programming-billing:local modules/billing
```

`build` создаёт Linux-бинарник в `dist/billing`, с отключённым CGO.
`GOARCH` позволяет выбрать архитектуру вручную; `local-up` выбирает архитектуру
Docker-сервера. Образ запускает `service` по умолчанию; для consumer передаётся
команда `message-handler`.

### Межсервисные E2E-тесты

```sh
mise run e2e        # сборка образов и тесты
mise run e2e-build  # только сборка образов
mise run e2e-test   # повторный запуск без сборки
```

Команда собирает образы всех сервисов, включая отдельный Registration,
и запускает набор `e2e` с Testcontainers Compose. Состав окружения описан
в `e2e/compose.yaml`; тестовые сценарии используют только публичный HTTP через
реальный Gateway. Один MySQL 8.4 содержит независимые схемы и пользователей
модулей; используются RabbitMQ и Temporal. Каждый запуск получает отдельный
Compose-проект с динамическими портами. Тестовые пакеты запускаются
последовательно. SQL-инварианты, XA journal и внутренние gRPC проверяются
в модульных integration-тестах, а не в системных Black Box сценариях.

Registration координирует XA/2PC через внутренние API Auth и Identity;
публичный URL `/api/v1/auth/register` не изменён. При обновлении
`mise run local-up` выполняет остановку старого координатора и перенос журнала.
Подробности и ограничения развёртывания — в
[`modules/registration/README.md`](modules/registration/README.md).

Перед очисткой
выводятся последние строки логов контейнеров, которые
завершились с ошибкой или стали unhealthy. Из логов маскируются значения
секретных переменных окружения и пароли в URL; произвольные секреты из других
источников автоматически определить нельзя. Контейнеры и сеть удаляются после
теста, включая ошибки подготовки;
существующая локальная база и её volumes не используются. Нужен доступ к Docker
и возможность загрузить базовые образы.
