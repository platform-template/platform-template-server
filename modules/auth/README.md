# Auth service

Auth владеет password credentials и поддерживает вход, выход, смену пароля.
Публичные маршруты: `POST /api/v1/auth/login`, `/api/v1/auth/logout`,
`/api/v1/auth/change-password`. Регистрация по прежнему URL
`/api/v1/auth/register` обслуживается отдельным Registration.

Внутренний gRPC `authInternalAPI.RegistrationParticipantService`:
`PrepareRegistration`, `CommitRegistration`, `RollbackRegistration`.
Участник сохраняет credentials и XA receipt атомарно, проверяет пароль,
поддерживает повторные завершения и abort barrier. Identity не является
зависимостью Auth во время работы. Session выдаёт, разрешает и отзывает сессии.

При переносе Registration применяется одноразовый cutover из
`../registration/docker/mysql/cutover.sql`. Старые миграции не изменены;
новая миграция удаляет только пустую историческую таблицу журнала и отказывается
стартовать при наличии неперенесённых транзакций.

`mise run //modules/auth:integration-tests` проверяет настоящий Auth,
Registration и MySQL; для fault injection используются тестовые RPC-сервисы
Identity/Session. Полная платформа с реальными участниками проверяется через
публичный Gateway в системных E2E.

Auth не публикует и не потребляет доменные события: аудит регистрации
публикует Registration. Шаблонные AMQP/relay удалены; прежние миграции
и таблицы не уничтожаются.
