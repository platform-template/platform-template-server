package domain

import (
	"errors"
	"strings"
	"time"
	"uuid"
)

var (
	ErrInvalidRole    = errors.New("invalid access role")
	ErrInvalidGrant   = errors.New("invalid resource grant")
	ErrAccessDenied   = errors.New("resource access denied")
	ErrInheritedGrant = errors.New("access is inherited from meal plan")
	ErrLastOwner      = errors.New("cannot remove the last owner")
	ErrSelfRoleChange = errors.New("cannot change own access role")
)

type Role string

const (
	Owner  Role = "owner"
	Editor Role = "editor"
	Viewer Role = "viewer"
)

func NewRole(raw string) (Role, error) {
	role := Role(strings.ToLower(strings.TrimSpace(raw)))
	switch role {
	case Owner, Editor, Viewer:
		return role, nil
	default:
		return "", ErrInvalidRole
	}
}

func (r Role) Allows(required Role) bool {
	return rolePriority(required) > 0 && rolePriority(r) >= rolePriority(required)
}

func rolePriority(role Role) int {
	switch role {
	case Owner:
		return 3
	case Editor:
		return 2
	case Viewer:
		return 1
	default:
		return 0
	}
}

type Grant struct {
	resourceID uuid.UUID
	userID     uuid.UUID
	role       Role
	grantedBy  uuid.UUID
	grantedAt  time.Time
}

func NewGrant(
	resourceID uuid.UUID,
	userID uuid.UUID,
	role Role,
	grantedBy uuid.UUID,
	grantedAt time.Time,
) (*Grant, error) {
	if resourceID == uuid.Nil() || userID == uuid.Nil() || grantedBy == uuid.Nil() || grantedAt.IsZero() {
		return nil, ErrInvalidGrant
	}
	validatedRole, err := NewRole(string(role))
	if err != nil {
		return nil, err
	}
	return &Grant{
		resourceID: resourceID, userID: userID, role: validatedRole, grantedBy: grantedBy, grantedAt: grantedAt.UTC(),
	}, nil
}

func (g *Grant) ResourceID() uuid.UUID { return g.resourceID }
func (g *Grant) UserID() uuid.UUID     { return g.userID }
func (g *Grant) Role() Role            { return g.role }
func (g *Grant) GrantedBy() uuid.UUID  { return g.grantedBy }
func (g *Grant) GrantedAt() time.Time  { return g.grantedAt }

func (g *Grant) ChangeRole(actorID uuid.UUID, role Role, ownerCount int64) error {
	if actorID == uuid.Nil() || actorID == g.userID {
		return ErrSelfRoleChange
	}
	validatedRole, err := NewRole(string(role))
	if err != nil {
		return err
	}
	if g.role == Owner && validatedRole != Owner && ownerCount <= 1 {
		return ErrLastOwner
	}
	g.role = validatedRole
	return nil
}

func (g *Grant) Remove(actorID uuid.UUID, ownerCount int64) error {
	if actorID == uuid.Nil() || actorID == g.userID {
		return ErrSelfRoleChange
	}
	if g.role == Owner && ownerCount <= 1 {
		return ErrLastOwner
	}
	return nil
}

type GrantRepository interface {
	LockResource(uuid.UUID) (bool, error)
	Create(*Grant) error
	Get(uuid.UUID, uuid.UUID) (*Grant, error)
	Update(*Grant) error
	Delete(uuid.UUID, uuid.UUID) error
	ListByResource(uuid.UUID) ([]*Grant, error)
	ListByUser(uuid.UUID) ([]*Grant, error)
	GetEffective(uuid.UUID, uuid.UUID) (*Grant, error)
	ListEffectiveByResource(uuid.UUID) ([]*Grant, error)
	ListEffectiveByUser(uuid.UUID) ([]*Grant, error)
	ApplyPlanAccess(PlanAccessSnapshot) error
	RemovePlanAuthorization(uuid.UUID, uuid.UUID) error
}
