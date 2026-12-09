# BFF

Read-only facade of the core platform. Bootstrap exposes global module grants
and the superuser flag, Profile reads Identity, and Home combines these with Notifications unread
count. Home does not aggregate business resources.

Runtime dependencies: Session, Authz and Identity gRPC; Notifications HTTP
through Gateway with the user's session cookie and original Request ID context.
The frontend owns navigation and derives visible sections from Bootstrap.
BFF does not query business modules.

The module has no runtime database, AMQP consumer, relay, or inbound gRPC API.
Historical Echo migrations remain as records of old deployments; existing
databases are not dropped automatically. New installations do not provision a
BFF database.

Home requires successful authentication, global permissions and profile.
Authentication errors return 401; a required core dependency failure returns
503. Notifications is optional: if unavailable, Home returns the other core
data with notifications in unavailableSections. Ignore unreadCount in that case.

BFF_HTTP_ADDRESS, BFF_SESSION_ADDRESS, BFF_AUTHZ_ADDRESS,
BFF_IDENTITY_ADDRESS and BFF_GATEWAY_URL configure
the service.

Unit tests cover core aggregation; transport integration tests in internal/integration-tests
exercise the public HTTP contract and Notifications adapter; system E2E exercise
the real platform through Gateway.
