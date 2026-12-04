# Session

Сервис владеет серверными сессиями: выдача, разрешение токена и отзыв
через внутренний gRPC. Interceptor Gateway проверяет cookie и передаёт
доверенный контекст пользователя. HTTP используется для health endpoint;
публичных бизнес-операций и демонстрационного Echo API нет.

Данные сессий хранятся в MySQL. RabbitMQ, демонстрационный consumer и relay
не используются. Исторические миграции и данные сохранены.

Проверки: `mise run test`, `mise run lint`, `mise run build`,
`mise run integration-tests` (реальные MySQL и gRPC).
