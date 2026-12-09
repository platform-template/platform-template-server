package app

import (
	"context"
	"errors"
)

type NotificationReader interface {
	UnreadCount(context.Context, string) (int64, error)
}

type Home struct {
	Bootstrap           Bootstrap
	Profile             Profile
	UnreadCount         int64
	UnavailableSections []string
}

func (s *BootstrapService) SetNotificationReader(reader NotificationReader) {
	s.notifications = reader
}

func (s *BootstrapService) GetHome(ctx context.Context, token string) (Home, error) {
	bootstrap, err := s.GetBootstrap(ctx, token)
	if err != nil {
		return Home{}, err
	}
	if s.profiles == nil {
		return Home{}, ErrUnavailable
	}

	profile, err := s.profiles.Get(ctx, bootstrap.UserID)
	if err != nil {
		return Home{}, err
	}
	if profile.UserID != bootstrap.UserID {
		return Home{}, ErrUnavailable
	}

	home := Home{
		Bootstrap:           bootstrap,
		Profile:             profile,
		UnavailableSections: []string{},
	}
	if s.notifications == nil {
		home.UnavailableSections = append(home.UnavailableSections, "notifications")
	} else {
		count, err := s.notifications.UnreadCount(ctx, token)
		if errors.Is(err, ErrUnauthenticated) {
			return Home{}, err
		}
		if err != nil {
			home.UnavailableSections = append(home.UnavailableSections, "notifications")
		} else {
			home.UnreadCount = count
		}
	}
	if err := ctx.Err(); err != nil {
		return Home{}, err
	}
	return home, nil
}
