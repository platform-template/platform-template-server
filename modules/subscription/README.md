# Subscription

Temporal-оркестрация подписки; существующая Saga MealPlanner–Inventory–Shopping
остаётся хореографической. Модуль создан штатным генератором платформы.

## Публичный API через Gateway

| Метод и путь | Назначение |
| --- | --- |
| POST /subscription/api/public/v1/subscriptions | Запустить workflow; JSON {"id":"UUID"}, ответ 202 |
| GET /subscription/api/public/v1/subscriptions/{id} | Получить сохранённое состояние собственной подписки |
| POST /subscription/api/public/v1/users/{userId}/subscriptions/{id}/payment | Superuser подтверждает или отклоняет тестовую оплату; JSON {"approved":true}, ответ 202 |

Нужна действующая session cookie. Идентификатор пользователя берётся из
доверенного контекста Gateway. Платёжное решение допускается только через
Session + Authz (Superuser). Origin проверяется для мутаций. Идентификатор
подписки выбирает клиент один раз, повтор POST с ним идемпотентен в пределах
аккаунта. 202 подтверждает принятие запуска или сигнала, но не завершение
операции. До выполнения первой Activity GET может вернуть 404. Повторное
решение после выхода из pending_payment возвращает 409; первое принятое
workflow решение имеет приоритет. Оплата и возврат **симулируются**:
реального списания, денежных сумм и интеграции с платёжным провайдером нет.

Демонстрационный тариф выдаёт права inventory, mealplanner, recipes, shopping.
Список формируется на сервере и сохраняется в подписке; клиент не может
назначать модули. Ресурсные права Access не меняются. Цены, продление и реальные платежи не входят в этот этап.


## Workflow

```text
pending_payment ── Signal(approved) ──> activating ── Grant ──> active
    │                                      │                     │
    ├─ Signal(declined) → declined         │                     └─ Timer → Revoke → expired
    └─ Timer → expired                     └─ Retry exhausted → compensating
                                                                      │
                                                               Revoke → refunded
```

- Temporal Go SDK v1.37.0, workflow type subscription.v1, task queue subscription.
- Детерминированный Workflow ID включает UserID и ID подписки; MySQL хранит
  владельца workflow run, статус, срок, снимок модулей и marker уведомления.
  История подписки остаётся доступной после очистки истории Temporal.
- Оплата — durable Signal; ожидание и истечение срока — durable Timer.
- Grant выполняется через отдельный внутренний Authz RPC. Его попытки
  ограничены. При неопределённом исходе Grant компенсация безусловно отзывает
  источник и повторяется до подтверждения, прежде чем статус станет refunded.
- Authz хранит источник прав отдельно от ручных грантов. Истечение проверяется
  при чтении прав даже без worker; tombstone блокирует поздние повторы Grant.
- Переходы состояния и audit outbox атомарны. Activity Notify записывает
  уведомление и marker в одной транзакции; повтор безопасен. Если попытки
  уведомления исчерпаны, подписка остаётся активной, marker остаётся false.
- Request ID начала и подтверждения передаётся в Activity явно, восстанавливается
  в контексте до UOW и проходит в gRPC, Audit и Notifications.
- MySQL projection не является вторым оркестратором: только workflow определяет
  порядок переходов. Если worker выключен, projection может временно отставать;
  срок действия полномочий при этом всё равно соблюдается Authz.

## Запуск и конфигурация

`mise run local-up` из корня запускает MySQL, RabbitMQ, Temporal Server
1.29.1 с PostgreSQL 16 и отдельный subscription-worker. PostgreSQL использует
локальный persistent volume temporal-data. Temporal и внутренние сервисы
не публикуются на хосте. Конфигурация предназначена для локального
развёртывания, не для production HA/TLS.

Бинарник subscription поддерживает:
- service — HTTP и SDK Outbox relay;
- worker — Temporal worker и HTTP health endpoint;
- migrate — применение миграций MySQL.

| Переменная | Значение по умолчанию |
| --- | --- |
| SUBSCRIPTION_TEMPORAL_ADDRESS | temporal:7233 |
| SUBSCRIPTION_TEMPORAL_NAMESPACE | default |
| SUBSCRIPTION_TEMPORAL_PAYMENT_TIMEOUT | 15m |
| SUBSCRIPTION_TEMPORAL_SUBSCRIPTION_DURATION | 720h |
| SUBSCRIPTION_AUTHZ_ADDRESS | authz-service:8081 |
| SUBSCRIPTION_AMQP_AUDIT_QUEUE | audit.echo |
| SUBSCRIPTION_AMQP_NOTIFICATIONS_QUEUE | notifications.echo |

Остальные параметры MySQL, HTTP, AMQP и relay соответствуют шаблону.
E2E использует сокращённые таймеры в изолированном окружении. Управление
отменой/завершением workflow через Temporal CLI не является бизнес-API.

## Проверки

```sh
mise run //modules/subscription:generate
mise run //modules/subscription:test
mise run //modules/subscription:lint
mise run //modules/subscription:integration-tests
mise run e2e-build
go test -p 1 -tags=e2e -v -count=1 ./e2e -run '^TestSubscriptionTemporal'
```

Unit-тесты используют Temporal SDK testsuite. Системные тесты выполняют
операции только через публичный HTTP, останавливают/возобновляют worker и
Authz и проверяют итоговые полномочия, уведомления и аудит.
Echo и демонстрационные gRPC, consumer и маршруты удалены. Исторические
миграции сохранены. Реальные события Audit и Notifications публикуются через Outbox.

## История и отмена

GET /subscription/api/public/v1/subscriptions возвращает собственные подписки,
включая завершённые, с limit/offset и параметрами действующего тарифа.
GET /subscription/api/public/v1/users/{userId}/subscriptions доступен только
Superuser. Дата создания старых записей неизвестна и не подменяется вымышленной
датой; новые записи получают createdAt.

POST /subscription/api/public/v1/subscriptions/{id}/cancel принимает
durable сигнал отмены. До оплаты подписка становится cancelled без выдачи прав.
После активации workflow переходит в cancelling, повторяет отзыв собственного
источника Authz до успеха и только затем записывает cancelled. Ручные гранты
и другие подписки сохраняются. 202 не означает завершение отмены; при гонке
с оплатой/истечением наблюдайте фактический конечный статус. Реальных платежей нет.
