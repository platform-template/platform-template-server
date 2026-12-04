# Audit

Immutable audit records for business and administrative actions.

- Consumes AuditRecordRequested from RabbitMQ, preserving producer, event ID,
  correlation ID and request ID. Inbox and persistence provide atomic deduplication.
- Public HTTP API exposes paginated/filterable entries and lookup by event ID.
  Gateway requires a valid session and superuser permission.
- MySQL stores audit entries. The HTTP service declares the durable incoming
  queue at startup; the message-handler consumes it.

The existing queue name `audit.echo` and historical migrations remain unchanged
for compatibility. Demo Echo API, inbound gRPC, outgoing demo relay and demo
interceptor are removed. Existing historical tables are not dropped.

Run `mise run test`, `mise run integration-tests`, `mise run lint` and
`mise run build`. Integration tests exercise real MySQL and RabbitMQ.

Unit tests run without infrastructure. Integration suites live in
`internal/integration-tests` (service transport and broker) and
`internal/integration-tests/mysql` (repository, transactional and application
checks using real MySQL). The integration task runs both suites recursively.
