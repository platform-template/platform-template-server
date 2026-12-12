package domain

import "uuid"

type PlanAccessMember struct {
	UserID uuid.UUID
	Role   Role
}

type PlanAccessSnapshot struct {
	PlanID       uuid.UUID
	Version      uint64
	AuthorizerID uuid.UUID
	InventoryIDs []uuid.UUID
	Members      []PlanAccessMember
}

func (s PlanAccessSnapshot) Validate() error {
	if s.PlanID == uuid.Nil() || s.Version == 0 || s.AuthorizerID == uuid.Nil() {
		return ErrInvalidGrant
	}
	inventories := make(map[uuid.UUID]bool, len(s.InventoryIDs))
	for _, id := range s.InventoryIDs {
		if id == uuid.Nil() || inventories[id] {
			return ErrInvalidGrant
		}
		inventories[id] = true
	}
	members := make(map[uuid.UUID]bool, len(s.Members))
	authorizerIsOwner := false
	for _, member := range s.Members {
		if member.UserID == uuid.Nil() || members[member.UserID] {
			return ErrInvalidGrant
		}
		switch member.Role {
		case Owner, Editor, Viewer:
		default:
			return ErrInvalidRole
		}
		members[member.UserID] = true
		if member.UserID == s.AuthorizerID && member.Role == Owner {
			authorizerIsOwner = true
		}
	}
	if !authorizerIsOwner {
		return ErrInvalidGrant
	}
	return nil
}
