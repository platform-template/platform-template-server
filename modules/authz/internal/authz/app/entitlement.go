package app

import (
	"context"
	"sort"
	"time"
	"uuid"

	"authz/internal/authz/domain"
	"authz/internal/authz/infra/mysql"
)

func (s *Service) GrantEntitlement(
	ctx context.Context,
	user, source uuid.UUID,
	raw []string,
	expiresAt time.Time,
) error {
	if user == uuid.Nil() || source == uuid.Nil() {
		return domain.ErrInvalidUserID
	}
	if len(raw) == 0 || len(raw) > 32 || expiresAt.IsZero() {
		return domain.ErrInvalidModuleKey
	}
	modules := make([]domain.ModuleKey, 0, len(raw))
	seen := make(map[domain.ModuleKey]bool, len(raw))
	for _, value := range raw {
		key, err := domain.NewModuleKey(value)
		if err != nil || len(key) > 255 || seen[key] {
			return domain.ErrInvalidModuleKey
		}
		seen[key] = true
		modules = append(modules, key)
	}
	sort.Slice(
		modules,
		func(i, j int) bool { return modules[i] < modules[j] },
	)
	return s.unit.ExecuteWithRepositoryProvider(
		ctx,
		func(p *mysql.RepositoryProvider) error {
			return p.Entitlement(ctx).
				Grant(user, source, modules, expiresAt.UTC().Truncate(time.Microsecond), s.now().UTC())
		},
	)
}

func (s *Service) RevokeEntitlement(
	ctx context.Context,
	user, source uuid.UUID,
) error {
	if user == uuid.Nil() || source == uuid.Nil() {
		return domain.ErrInvalidUserID
	}
	return s.unit.ExecuteWithRepositoryProvider(
		ctx,
		func(p *mysql.RepositoryProvider) error {
			return p.Entitlement(ctx).Revoke(user, source, s.now().UTC())
		},
	)
}
