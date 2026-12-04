# Access

Resource-level authorization for Inventory, Recipes, MealPlanner and Shopping.
Global module permissions remain the responsibility of Authz.

- The public HTTP API manages resource members (owner/editor/viewer) and lists
  accessible resources. Changes require an owner; the last owner cannot be removed.
- The internal gRPC API provides Check and ListResources. The resource interceptor
  verifies the Session identity supplied by Gateway and the required resource role.
  Unknown interceptor policies fail closed.
- ResourceOwnerRegistrationRequested is consumed from the owning modules via
  RabbitMQ; owner registration is idempotent and preserves existing grants.
- Grant changes publish audit and notification requests using the transactional
  outbox. Inbox protects against repeated event delivery.

Runtime dependencies: MySQL, RabbitMQ and Identity (recipient existence check).
Use the module Compose configuration or the root local environment.
The historical migrations and existing durable queue name `access.echo` are
preserved for compatibility; the queue carries real ownership registration events.
Old Echo API, events and demo interceptor behavior have been removed.

Validation: `mise run test` (unit), `mise run integration-tests` (real infrastructure),
`mise run lint` and `mise run build`. Cross-module authorization is covered by
HTTP E2E through Gateway.

Unit tests run without infrastructure. Integration suites live in
`internal/integration-tests` (service transport and broker) and
`internal/integration-tests/mysql` (repository, transactional and application
checks using real MySQL). The integration task runs both suites recursively.
