package domain

import (
	"time"
	"uuid"
)

type ModuleGrantRepository interface {
	Store(*ModuleGrant) error
	FindByUserIDAndModuleKey(uuid.UUID, ModuleKey) (*ModuleGrant, error)
	FindAllByUserID(uuid.UUID) ([]*ModuleGrant, error)
	FindEffectiveByUserIDAndModuleKey(
		uuid.UUID,
		ModuleKey,
	) (*ModuleGrant, error)
	FindAllEffectiveByUserID(uuid.UUID) ([]*ModuleGrant, error)
	FindEffectiveSources(uuid.UUID) ([]EffectiveGrant, error)
	Delete(uuid.UUID, ModuleKey) error
}

type SystemRoleRepository interface {
	FindByUserID(uuid.UUID) (*SystemRoleAssignment, error)
	Store(*SystemRoleAssignment) error
	Delete(uuid.UUID) error
}

type InitialSuperuserRepository interface {
	Bootstrap(*SystemRoleAssignment) error
}

type EntitlementRepository interface {
	Grant(
		user, source uuid.UUID,
		modules []ModuleKey,
		expiresAt, grantedAt time.Time,
	) error
	Revoke(user, source uuid.UUID, at time.Time) error
}
