package repository

import (
	"database/sql"
	"fmt"
	"uuid"

	"authz/internal/authz/domain"
)

func (r *moduleGrantRepository) FindEffectiveSources(
	userID uuid.UUID,
) ([]domain.EffectiveGrant, error) {
	rows, err := r.client.QueryContext(
		r.ctx,
		"authz.module_grant.sources",
		`
SELECT module_key, 'manual' AS kind, granted_at, granted_by, NULL AS source_id, NULL AS expires_at
FROM module_grants WHERE user_id = ?
UNION ALL
SELECT m.module_key, 'subscription', s.granted_at, NULL, s.source_id, s.expires_at
FROM entitlement_modules m
JOIN entitlement_sources s ON s.user_id = m.user_id AND s.source_id = m.source_id
WHERE m.user_id = ? AND NOT s.revoked AND s.expires_at > UTC_TIMESTAMP(6)
ORDER BY module_key, kind, source_id
`,
		userID.String(),
		userID.String(),
	)
	if err != nil {
		return nil, fmt.Errorf("find effective grant sources: %w", err)
	}
	defer rows.Close()

	grants := make([]domain.EffectiveGrant, 0)
	for rows.Next() {
		var rawKey string
		var source domain.GrantSource
		var grantedBy, sourceID sql.NullString
		var expiresAt sql.NullTime
		err := rows.Scan(
			&rawKey,
			&source.Kind,
			&source.GrantedAt,
			&grantedBy,
			&sourceID,
			&expiresAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scan effective grant source: %w", err)
		}
		key, err := domain.NewModuleKey(rawKey)
		if err != nil {
			return nil, err
		}
		if grantedBy.Valid {
			id, err := uuid.Parse(grantedBy.String)
			if err != nil {
				return nil, fmt.Errorf("parse grant issuer: %w", err)
			}
			source.GrantedBy = &id
		}
		if sourceID.Valid {
			id, err := uuid.Parse(sourceID.String)
			if err != nil {
				return nil, fmt.Errorf(
					"parse entitlement source ID: %w",
					err,
				)
			}
			source.SourceID = &id
		}
		if expiresAt.Valid {
			value := expiresAt.Time.UTC()
			source.ExpiresAt = &value
		}
		source.GrantedAt = source.GrantedAt.UTC()
		if len(grants) == 0 || grants[len(grants)-1].ModuleKey != key {
			grants = append(grants, domain.EffectiveGrant{ModuleKey: key})
		}
		last := &grants[len(grants)-1]
		last.Sources = append(last.Sources, source)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate effective grant sources: %w", err)
	}
	return grants, nil
}
