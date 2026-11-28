package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"uuid"

	auditevents "audit/api/events"
	"shopping/internal/shopping/domain"
	"shopping/internal/shopping/infra/mysql"
)

type Shortage struct {
	ProductID uuid.UUID
	Quantity  int64
}
type AllocationResult struct {
	ActorID   uuid.UUID
	ListID    uuid.UUID
	Source    domain.Source
	Version   uint64
	Shortages []Shortage
}

func (s *Service) RecordShortages(ctx context.Context, result AllocationResult) error {
	if err := validateAllocationResult(result); err != nil {
		return err
	}
	if err := s.checkShoppingListEditor(ctx, result.ActorID, result.ListID); err != nil {
		return err
	}
	sorted := result
	sorted.Shortages = append([]Shortage(nil), result.Shortages...)
	sort.Slice(sorted.Shortages, func(i, j int) bool {
		return sorted.Shortages[i].ProductID.String() < sorted.Shortages[j].ProductID.String()
	})
	encoded, err := json.Marshal(sorted)
	if err != nil {
		return fmt.Errorf("encode allocation result: %w", err)
	}
	hash := sha256.Sum256(encoded)
	err = s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		created, changed, err := recordAllocationShortages(ctx, p, result, hash)
		if err != nil {
			return err
		}
		if created == 0 && changed == 0 {
			return nil
		}
		if s.dispatcherFactory == nil {
			return errors.New("event dispatcher is not configured")
		}
		metadata, err := json.Marshal(
			map[string]any{
				"planId":       result.Source.MealPlanID.String(),
				"itemId":       result.Source.MealItemID.String(),
				"revision":     result.Source.Revision.String(),
				"demandCount":  created,
				"updatedCount": changed,
			},
		)
		if err != nil {
			return err
		}
		return s.dispatcherFactory.NewDispatcher(ctx).
			Dispatch(&auditevents.AuditRecordRequested{ActorId: result.ActorID.String(), Action: "shopping_list.shortages_added", TargetType: auditListTarget, TargetId: result.ListID.String(), MetadataJson: metadata})
	})
	if err != nil {
		return fmt.Errorf("record shortages: %w", err)
	}
	return nil
}

func recordAllocationShortages(
	ctx context.Context,
	p *mysql.RepositoryProvider,
	result AllocationResult,
	hash [32]byte,
) (created, changed int, _ error) {
	list, err := p.List(ctx).GetByID(result.ListID)
	if err != nil {
		return 0, 0, err
	}
	if list == nil {
		return 0, 0, domain.ErrListNotFound
	}
	cancelled, err := p.Demand(ctx).LockSource(result.ListID, result.Source)
	if err != nil || cancelled {
		return 0, 0, err
	}
	registered, err := p.Demand(ctx).RegisterAllocation(result.Source.Revision, result.Version, hash)
	if err != nil || !registered {
		return 0, 0, err
	}
	return reconcileAutomaticDemands(ctx, p, result)
}

func (s *Service) checkShoppingListEditor(ctx context.Context, userID, listID uuid.UUID) error {
	return s.checkShoppingListAccess(ctx, userID, listID, true)
}

func (s *Service) checkShoppingListViewer(ctx context.Context, userID, listID uuid.UUID) error {
	return s.checkShoppingListAccess(ctx, userID, listID, false)
}

func (s *Service) checkShoppingListAccess(ctx context.Context, userID, listID uuid.UUID, edit bool) error {
	if s.listAccess == nil {
		return nil
	}
	var allowed bool
	var err error
	if edit {
		allowed, err = s.listAccess.CanEditShoppingList(ctx, userID, listID)
	} else {
		allowed, err = s.listAccess.CanViewShoppingList(ctx, userID, listID)
	}
	if err != nil {
		return fmt.Errorf("check shopping list access: %w", err)
	}
	if !allowed {
		return domain.ErrListNotFound
	}
	return nil
}

func reconcileAutomaticDemands(
	ctx context.Context,
	p *mysql.RepositoryProvider,
	result AllocationResult,
) (created, changed int, _ error) {
	shortages := make(map[uuid.UUID]int64, len(result.Shortages))
	for _, shortage := range result.Shortages {
		shortages[shortage.ProductID] = shortage.Quantity
	}
	existing, err := p.Demand(ctx).LockBySource(result.ListID, result.Source)
	if err != nil {
		return 0, 0, err
	}
	for _, demand := range existing {
		data := demand.Data()
		updated, err := demand.ReconcileAutomatic(shortages[data.ProductID])
		if err != nil {
			return 0, 0, err
		}
		if updated {
			if err := p.Demand(ctx).Update(demand); err != nil {
				return 0, 0, err
			}
			changed++
		}
		delete(shortages, data.ProductID)
	}
	for _, shortage := range result.Shortages {
		if _, missing := shortages[shortage.ProductID]; !missing {
			continue
		}
		demand, err := domain.NewDemand(domain.DemandData{
			ID:        uuid.New(),
			ListID:    result.ListID,
			ProductID: shortage.ProductID,
			Required:  shortage.Quantity,
			Source:    &result.Source,
		})
		if err != nil {
			return 0, 0, err
		}
		isNew, err := p.Demand(ctx).CreateAutomatic(demand)
		if err != nil {
			return 0, 0, err
		}
		if isNew {
			created++
		}
	}
	return created, changed, nil
}

func validateAllocationResult(result AllocationResult) error {
	if result.ActorID == uuid.Nil() || result.ListID == uuid.Nil() || result.Source.MealPlanID == uuid.Nil() ||
		result.Source.MealItemID == uuid.Nil() ||
		result.Source.Revision == uuid.Nil() ||
		result.Version == 0 {
		return domain.ErrInvalidDemand
	}
	seen := make(map[uuid.UUID]bool, len(result.Shortages))
	for _, shortage := range result.Shortages {
		if shortage.ProductID == uuid.Nil() || shortage.Quantity <= 0 || seen[shortage.ProductID] {
			return domain.ErrInvalidDemand
		}
		seen[shortage.ProductID] = true
	}
	return nil
}
