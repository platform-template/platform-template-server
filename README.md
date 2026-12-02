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

Корневой `compose.yaml` содержит Gateway, инфраструктурный interceptor Request ID, MySQL, RabbitMQ и Temporal с PostgreSQL. Каждый модуль описывает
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

## Сквозной Request ID

Для каждого запроса к настроенному публичному маршруту первый interceptor
`request-id` создаёт UUID и передаёт его как `X-Request-ID`. Внешние значения
`X-Request-ID` и `X-Internal-Request-Context` удаляются Gateway; UUID возвращается
в заголовке ответа, в том числе при отказе последующих interceptors. Ошибки до
выбора маршрута или до вызова этого interceptor (например, неизвестный путь)
могут не иметь Request ID.

Инфраструктурный процесс `lib/cmd/requestid` работает независимо от авторизации
и базы данных, только во внутренней сети. Общие HTTP/gRPC runtime сохраняют UUID
в context и передают его через gRPC metadata `x-request-id`. BFF передаёт
краткоживущий подписанный контекст при вложенных HTTP-запросах через Gateway;
подпись не возвращается внешнему клиенту и не даёт полномочий. При несовпадении
ID ответа BFF отклоняет результат. Для одного экземпляра ключ генерируется
при запуске; для нескольких экземпляров настройте одинаковый секретный
`REQUEST_ID_SIGNING_KEY` (32 случайных байта в hex) через защищённую конфигурацию.
При перезапуске экземпляра с временным ключом незавершённый вложенный вызов
может быть отклонён. Недоступность interceptor закрывает маршруты Gateway.

SDK event v0.0.5 самостоятельно управляет своим CorrelationID и не предоставляет
публичный setter. Поэтому исходный Request ID сохраняется в дополнительном
поле protobuf-события `request_id = 100`, а не заменяет CorrelationID, EventID,
revision или operation ID. `lib/event` записывает его перед Outbox и
восстанавливает до Inbox/UOW. Для новых event payloads добавляйте это поле,
а типы принимаемых событий регистрируйте в `domainevent.WithRequestID`.
Старые события и записи без ID остаются совместимыми. XA journal также хранит
исходный ID для восстановления регистрации.

Superuser может найти цепочку бизнес-аудита через
`GET /audit/api/public/v1/audit/entries?requestId=<UUID>`. У одного запроса
может быть несколько событий и несколько записей аудита. Новая независимая
пользовательская команда имеет новый Request ID, даже если работает с той же
Saga. Расширенная настройка логирования и distributed tracing не входят
в этот этап.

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

Команда собирает образы Auth, Identity и Session и запускает отдельный набор
`e2e` с Testcontainers Compose. Состав окружения описан в `e2e/compose.yaml`,
универсальные подключения находятся в `e2e/internal/testenv`, а типизированные
HTTP- и gRPC-клиенты — в `e2e/internal/clients`. Подключения создаются по требованию
и закрываются вместе с окружением.
Каждый запуск получает отдельный Compose-проект и динамические порты.
Тестовые пакеты запускаются последовательно, чтобы не поднимать одновременно
несколько окружений. Временная Docker-сеть содержит три сервиса, три независимых
MySQL 8.4 и RabbitMQ. Auth обращается к Identity и Session по внутренним
gRPC-адресам; сервисы применяют собственные миграции при старте.
Ожидание готовности использует health checks Compose и HTTP `/healthz` через
Testcontainers. Для HTTP-проверки добавьте сервису в Compose метку
`e2e.http-health-port` с опубликованным портом, например `8082/tcp`.
Сценарии проверяют регистрацию и XA 2PC, вход, выход и изменение пароля
через реальные HTTP- и gRPC API и состояние тестовых баз. Перед очисткой
выводятся последние строки логов контейнеров, которые
завершились с ошибкой или стали unhealthy. Из логов маскируются значения
секретных переменных окружения и пароли в URL; произвольные секреты из других
источников автоматически определить нельзя. Контейнеры и сеть удаляются после
теста, включая ошибки подготовки;
существующая локальная база и её volumes не используются. Нужен доступ к Docker
и возможность загрузить базовые образы.
