package domain

import "uuid"

type PlanAccessMember struct {
	UserID uuid.UUID
	Role   Role
}

type PlanAccessSnapshot struct {
	PlanID  uuid.UUID
	Version uint64
	OwnerID uuid.UUID
	Members []PlanAccessMember
}

func (s PlanAccessSnapshot) Validate() error {
	if s.PlanID == uuid.Nil() || s.Version == 0 || s.OwnerID == uuid.Nil() {
		return ErrInvalidGrant
	}
	seen := make(map[uuid.UUID]bool, len(s.Members))
	for _, member := range s.Members {
		if member.UserID == uuid.Nil() || seen[member.UserID] {
			return ErrInvalidGrant
		}
		switch member.Role {
		case Owner, Editor, Viewer:
		default:
			return ErrInvalidRole
		}
		seen[member.UserID] = true
	}
	if s.RoleOf(s.OwnerID) != Owner {
		return ErrInvalidGrant
	}
	return nil
}

func (s PlanAccessSnapshot) RoleOf(userID uuid.UUID) Role {
	for _, member := range s.Members {
		if member.UserID == userID {
			return member.Role
		}
	}
	return ""
}
