package app

import (
	"context"
	"errors"

	"golang.org/x/sync/errgroup"
)

type HomeResource struct {
	Module string
	ID     string
	Name   string
	Role   string
}

type HomeReader interface {
	Resources(context.Context, string, string) ([]HomeResource, error)
	UnreadCount(context.Context, string) (int64, error)
}

type Home struct {
	Bootstrap           Bootstrap
	Profile             Profile
	Navigation          []NavigationItem
	Resources           []HomeResource
	UnreadCount         int64
	UnavailableSections []string
}

func (s *BootstrapService) SetHomeReader(reader HomeReader) {
	s.homeReader = reader
}

func (s *BootstrapService) GetHome(ctx context.Context, token string) (Home, error) {
	bootstrap, err := s.GetBootstrap(ctx, token)
	if err != nil {
		return Home{}, err
	}
	if s.homeReader == nil || s.profiles == nil {
		return Home{}, ErrUnavailable
	}
	home := Home{
		Bootstrap:           bootstrap,
		Navigation:          navigation(bootstrap),
		Resources:           []HomeResource{},
		UnavailableSections: []string{},
	}
	var notificationsUnavailable bool
	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() error {
		profile, err := s.profiles.Get(groupCtx, bootstrap.UserID)
		if err != nil {
			return err
		}
		if profile.UserID != bootstrap.UserID {
			return ErrUnavailable
		}
		home.Profile = profile
		return nil
	})
	group.Go(func() error {
		count, err := s.homeReader.UnreadCount(groupCtx, token)
		if err != nil {
			if errors.Is(err, ErrUnauthenticated) {
				return err
			}
			notificationsUnavailable = true
			return nil
		}
		home.UnreadCount = count
		return nil
	})
	resources := make([][]HomeResource, len(home.Navigation))
	unavailable := make([]bool, len(home.Navigation))
	seen := make(map[string]bool)
	for index, item := range home.Navigation {
		if _, ok := moduleNavigation[item.ID]; !ok || seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		group.Go(func() error {
			items, err := s.homeReader.Resources(groupCtx, token, item.ID)
			if err != nil {
				if errors.Is(err, ErrUnauthenticated) {
					return err
				}
				unavailable[index] = true
				return nil
			}
			resources[index] = items
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return Home{}, err
	}
	if err := ctx.Err(); err != nil {
		return Home{}, err
	}
	for index, items := range resources {
		if unavailable[index] {
			home.UnavailableSections = append(home.UnavailableSections, home.Navigation[index].ID)
			continue
		}
		home.Resources = append(home.Resources, items...)
	}
	if notificationsUnavailable {
		home.UnavailableSections = append(home.UnavailableSections, "notifications")
	}
	return home, nil
}
