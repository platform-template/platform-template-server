# Notifications

Personal notifications created by business services.

- Consumes NotificationRequested from RabbitMQ. Inbox deduplicates delivery;
  optional idempotency keys prevent repeated business notifications.
- Public HTTP API lists the current user's notifications, returns the unread
  count and marks notifications as read. The user identity comes from Gateway.
- MySQL stores notifications. The HTTP service declares the durable incoming
  queue at startup; the message-handler consumes it.

The existing queue name `notifications.echo` and historical migrations remain
unchanged for compatibility. Demo Echo API, inbound gRPC, outgoing demo relay
and demo interceptor are removed. Existing historical tables are not dropped.

Run `mise run test`, `mise run integration-tests`, `mise run lint` and
`mise run build`. Integration tests exercise real MySQL and RabbitMQ.

Unit tests run without infrastructure. Integration suites live in
`internal/integration-tests` (service transport and broker) and
`internal/integration-tests/mysql` (repository, transactional and application
checks using real MySQL). The integration task runs both suites recursively.
