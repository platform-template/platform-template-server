package domain

import (
	"time"
	"uuid"
)

type GrantSourceKind string

const (
	GrantSourceManual       GrantSourceKind = "manual"
	GrantSourceSubscription GrantSourceKind = "subscription"
)

type GrantSource struct {
	Kind      GrantSourceKind
	GrantedAt time.Time
	GrantedBy *uuid.UUID
	SourceID  *uuid.UUID
	ExpiresAt *time.Time
}

type EffectiveGrant struct {
	ModuleKey ModuleKey
	Sources   []GrantSource
}

type Permissions struct {
	Superuser bool
	Grants    []EffectiveGrant
}
