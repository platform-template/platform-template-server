package domain

import (
	"errors"
	"strings"
	"time"
	"uuid"
)

var (
	ErrInvalidResourceType = errors.New("invalid resource type")
	ErrInvalidResourceID   = errors.New("invalid resource ID")
	ErrInvalidRole         = errors.New("invalid access role")
	ErrInvalidGrant        = errors.New("invalid resource grant")
	ErrAccessDenied        = errors.New("resource access denied")
	ErrLastOwner           = errors.New("cannot remove the last owner")
	ErrSelfRoleChange      = errors.New("cannot change own access role")
)

type ResourceType string

const (
	InventoryResource    ResourceType = "inventory"
	RecipeResource       ResourceType = "recipe"
	MealPlanResource     ResourceType = "meal_plan"
	ShoppingListResource ResourceType = "shopping_list"
)

func NewResourceType(raw string) (ResourceType, error) {
	resourceType := ResourceType(strings.ToLower(strings.TrimSpace(raw)))
	switch resourceType {
	case InventoryResource, RecipeResource, MealPlanResource, ShoppingListResource:
		return resourceType, nil
	default:
		return "", ErrInvalidResourceType
	}
}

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

type Resource struct {
	Type ResourceType
	ID   uuid.UUID
}

func NewResource(resourceType ResourceType, id uuid.UUID) (Resource, error) {
	validatedType, err := NewResourceType(string(resourceType))
	if err != nil {
		return Resource{}, err
	}
	if id == uuid.Nil() {
		return Resource{}, ErrInvalidResourceID
	}
	return Resource{Type: validatedType, ID: id}, nil
}

type Grant struct {
	resource  Resource
	userID    uuid.UUID
	role      Role
	grantedBy uuid.UUID
	grantedAt time.Time
}

func NewGrant(
	resource Resource,
	userID uuid.UUID,
	role Role,
	grantedBy uuid.UUID,
	grantedAt time.Time,
) (*Grant, error) {
	if resource.ID == uuid.Nil() || userID == uuid.Nil() || grantedBy == uuid.Nil() || grantedAt.IsZero() {
		return nil, ErrInvalidGrant
	}
	validatedType, err := NewResourceType(string(resource.Type))
	if err != nil {
		return nil, err
	}
	validatedRole, err := NewRole(string(role))
	if err != nil {
		return nil, err
	}
	resource.Type = validatedType
	return &Grant{
		resource: resource, userID: userID, role: validatedRole, grantedBy: grantedBy, grantedAt: grantedAt.UTC(),
	}, nil
}

func (g *Grant) Resource() Resource   { return g.resource }
func (g *Grant) UserID() uuid.UUID    { return g.userID }
func (g *Grant) Role() Role           { return g.role }
func (g *Grant) GrantedBy() uuid.UUID { return g.grantedBy }
func (g *Grant) GrantedAt() time.Time { return g.grantedAt }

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
	RegisterInitialOwner(Resource, uuid.UUID) (bool, error)
	Create(*Grant) error
	Get(Resource, uuid.UUID) (*Grant, error)
	Update(*Grant) error
	Delete(Resource, uuid.UUID) error
	CountOwners(Resource) (int64, error)
	LockByResource(Resource) ([]*Grant, error)
	ListByResource(Resource) ([]*Grant, error)
	ListByUser(uuid.UUID, ResourceType) ([]*Grant, error)
}
