# BFF

Read-only HTTP aggregator. Bootstrap and Navigation expose the current user's
global capabilities, Profile reads Identity, and Home aggregates authorized
resource previews and unread notification count.

The module has no runtime database, AMQP consumer, relay, or inbound gRPC API.
Historical Echo migrations remain as records of old deployments; existing
databases are not dropped automatically. New installations do not provision a
BFF database.

Home requires successful authentication, global permissions and profile.
A failed optional resource/notification section is explicitly listed in
`unavailableSections`; other successful sections remain available.
An empty resource preview or zero unread count is not authoritative for an
unavailable section. An authentication failure during aggregation fails the
entire request.

Runtime dependencies: Session and Authz/Identity gRPC, Gateway HTTP for business
read models (using the user's session cookie and original Request ID context).
`BFF_HTTP_ADDRESS`, `BFF_SESSION_ADDRESS`, `BFF_AUTHZ_ADDRESS`,
`BFF_IDENTITY_ADDRESS`, `BFF_GATEWAY_URL` configure the service.

Unit tests cover aggregation decisions; integration tests exercise the HTTP
adapter; system E2E exercise the real platform through Gateway.
