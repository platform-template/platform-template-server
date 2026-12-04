# Identity

Владелец профилей пользователей. Публичный HTTP API чтения/изменения
собственного профиля получает подтверждённую identity от Gateway.
Внутренний gRPC API предоставляет чтение пользователей и XA-участника
Registration (Prepare/Commit/Rollback). Legacy CreateUser пока сохранён.

Данные хранятся в MySQL. Сервис не зависит от RabbitMQ: аудит регистрации
публикует отдельный Registration. Исторические миграции сохранены;
демонстрационный consumer, Echo и relay удалены.

Проверки: `mise run test`, `mise run lint`, `mise run build`,
`mise run integration-tests` (реальный MySQL, RPC и XA).
