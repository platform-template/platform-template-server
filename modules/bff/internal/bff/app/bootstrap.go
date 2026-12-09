package app

import (
	"context"
	"errors"
	"sort"
	"uuid"
)

var (
	ErrUnauthenticated = errors.New("authentication required")
	ErrUnavailable     = errors.New("authentication dependency unavailable")
)

type SessionResolver interface {
	Resolve(context.Context, string) (uuid.UUID, error)
}

type ModuleAccess interface {
	List(context.Context, string, uuid.UUID) ([]string, bool, error)
}

type Profile struct {
	UserID                                        uuid.UUID
	FirstName, LastName, MiddleName, Login, Email string
}

type ProfileReader interface {
	Get(context.Context, uuid.UUID) (Profile, error)
}

type Bootstrap struct {
	UserID        uuid.UUID
	Authenticated bool
	Modules       []string
	Superuser     bool
}

type BootstrapService struct {
	sessions      SessionResolver
	access        ModuleAccess
	profiles      ProfileReader
	notifications NotificationReader
}

func (s *BootstrapService) SetProfileReader(reader ProfileReader) {
	s.profiles = reader
}

func (s *BootstrapService) GetProfile(ctx context.Context, token string) (Profile, error) {
	if token == "" {
		return Profile{}, ErrUnauthenticated
	}
	userID, err := s.sessions.Resolve(ctx, token)
	if err != nil {
		return Profile{}, err
	}
	if userID == uuid.Nil() {
		return Profile{}, ErrUnauthenticated
	}
	if s.profiles == nil {
		return Profile{}, ErrUnavailable
	}
	return s.profiles.Get(ctx, userID)
}

func NewBootstrapService(sessions SessionResolver, access ModuleAccess) *BootstrapService {
	return &BootstrapService{
		sessions: sessions,
		access:   access,
	}
}

func (s *BootstrapService) GetBootstrap(ctx context.Context, token string) (Bootstrap, error) {
	if token == "" {
		return Bootstrap{}, ErrUnauthenticated
	}
	userID, err := s.sessions.Resolve(ctx, token)
	if err != nil {
		return Bootstrap{}, err
	}
	if userID == uuid.Nil() {
		return Bootstrap{}, ErrUnauthenticated
	}
	modules, superuser, err := s.access.List(ctx, token, userID)
	if err != nil {
		return Bootstrap{}, err
	}
	if modules == nil {
		modules = []string{}
	}
	sort.Strings(modules)
	return Bootstrap{
		UserID:        userID,
		Authenticated: true,
		Modules:       modules,
		Superuser:     superuser,
	}, nil
}
