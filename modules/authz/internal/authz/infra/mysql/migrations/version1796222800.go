package migrations

import (
	"context"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1796222800(client mysql.ClientContext) migrator.Migration {
	return &version1796222800{
		client: client,
	}
}

type version1796222800 struct {
	client mysql.ClientContext
}

func (v *version1796222800) Version() int64 {
	return 1796222800
}

func (v *version1796222800) Description() string {
	return "Track independently revocable subscription grants"
}

func (v *version1796222800) Up(ctx context.Context) error {
	_, err := v.client.ExecContext(
		ctx,
		"authz.create_entitlement_sources",
		`
CREATE TABLE IF NOT EXISTS entitlement_sources (
    user_id CHAR(36) CHARACTER SET ascii NOT NULL,
    source_id CHAR(36) CHARACTER SET ascii NOT NULL,
    fingerprint CHAR(64) CHARACTER SET ascii NOT NULL,
    revoked BOOLEAN NOT NULL DEFAULT FALSE,
    expires_at DATETIME(6) NULL,
    granted_at DATETIME(6) NOT NULL,
    PRIMARY KEY (user_id, source_id)
) ENGINE=InnoDB
`,
	)
	if err != nil {
		return err
	}
	_, err = v.client.ExecContext(
		ctx,
		"authz.create_entitlement_modules",
		`
CREATE TABLE IF NOT EXISTS entitlement_modules (
    user_id CHAR(36) CHARACTER SET ascii NOT NULL,
    source_id CHAR(36) CHARACTER SET ascii NOT NULL,
    module_key VARCHAR(255) CHARACTER SET ascii NOT NULL,
    PRIMARY KEY (user_id, source_id, module_key),
    FOREIGN KEY (user_id, source_id) REFERENCES entitlement_sources (user_id, source_id)
) ENGINE=InnoDB
`,
	)
	if err != nil {
		return err
	}
	_, err = v.client.ExecContext(ctx, "authz.effective_module_grants", `
CREATE OR REPLACE VIEW effective_module_grants AS
SELECT user_id, module_key, granted_by, granted_at FROM module_grants
UNION ALL
SELECT m.user_id, m.module_key, NULL, MIN(s.granted_at)
FROM entitlement_modules m
JOIN entitlement_sources s ON s.user_id = m.user_id AND s.source_id = m.source_id
WHERE NOT s.revoked AND s.expires_at > UTC_TIMESTAMP(6)
AND NOT EXISTS (
    SELECT 1 FROM module_grants g WHERE g.user_id = m.user_id AND g.module_key = m.module_key
)
GROUP BY m.user_id, m.module_key
`)
	return err
}
