package access

import (
	"fmt"
	"uuid"
)

// ResourceRoles is the caller's validated Access snapshot for a resource type.
type ResourceRoles map[uuid.UUID]string

func (r ResourceRoles) IDs() []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(r))
	for id := range r {
		ids = append(ids, id)
	}
	return ids
}

type RoleGrant interface {
	GetResourceId() string
	GetResourceType() string
	GetUserId() string
	GetRole() string
}

func ParseRoles[G RoleGrant](grants []G, userID uuid.UUID, resourceType string) (ResourceRoles, error) {
	roles := make(ResourceRoles, len(grants))
	for _, grant := range grants {
		id, err := uuid.Parse(grant.GetResourceId())
		if err != nil || id == uuid.Nil() || grant.GetUserId() != userID.String() ||
			grant.GetResourceType() != resourceType {
			return nil, fmt.Errorf("invalid %s access response", resourceType)
		}
		role := grant.GetRole()
		switch role {
		case "owner", "editor", "viewer":
		default:
			return nil, fmt.Errorf("invalid %s access role", resourceType)
		}
		if _, exists := roles[id]; exists {
			return nil, fmt.Errorf("duplicate %s access grant", resourceType)
		}
		roles[id] = role
	}
	return roles, nil
}
