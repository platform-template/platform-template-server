package app

import (
	"context"
	"errors"
	"fmt"

	"mealplanner/internal/mealplanner/infra/mysql"
	"uuid"

	accessevents "access/api/events"
)

func (s *Service) requestOwnerRegistration(ctx context.Context, resourceID, ownerID uuid.UUID) error {
	if s.dispatcherFactory == nil {
		return errors.New("mealplanner event dispatcher is not configured")
	}
	return s.dispatcherFactory.NewDispatcher(ctx).Dispatch(&accessevents.ResourceOwnerRegistrationRequested{
		ResourceType: "meal_plan",
		ResourceId:   resourceID.String(),
		OwnerId:      ownerID.String(),
	})
}

// BackfillOwnerRegistrations enqueues historical owner registrations. Each
// batch is committed together with its outbox messages.
func (s *Service) BackfillOwnerRegistrations(ctx context.Context) error {
	const batchSize = 100
	for {
		var count int
		err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
			repository := p.OwnerBackfill(ctx)
			registrations, err := repository.Pending(batchSize)
			if err != nil {
				return err
			}
			count = len(registrations)
			for _, registration := range registrations {
				if err := s.requestOwnerRegistration(ctx, registration.ResourceID, registration.OwnerID); err != nil {
					return err
				}
				if err := repository.Complete(registration.ResourceID); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("backfill owner registrations: %w", err)
		}
		if count < batchSize {
			return nil
		}
	}
}
