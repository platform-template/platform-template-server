package planaccess

import (
	"fmt"
	"uuid"

	mealplannerevents "mealplanner/api/events"
	"shopping/internal/shopping/domain"
)

func Decode(payload *mealplannerevents.MealPlanAccessChanged) (domain.PlanAccessSnapshot, error) {
	if payload == nil {
		return domain.PlanAccessSnapshot{}, domain.ErrInvalidGrant
	}
	plan, err := uuid.Parse(payload.GetPlanId())
	if err != nil {
		return domain.PlanAccessSnapshot{}, fmt.Errorf("parse meal plan ID: %w", err)
	}
	owner, err := uuid.Parse(payload.GetOwnerId())
	if err != nil {
		return domain.PlanAccessSnapshot{}, fmt.Errorf("parse meal plan owner ID: %w", err)
	}
	snapshot := domain.PlanAccessSnapshot{
		PlanID:  plan,
		OwnerID: owner,
		Version: payload.GetVersion(),
		Members: make([]domain.PlanAccessMember, 0, len(payload.GetMembers())),
	}
	for _, member := range payload.GetMembers() {
		user, err := uuid.Parse(member.GetUserId())
		if err != nil {
			return domain.PlanAccessSnapshot{}, fmt.Errorf("parse meal plan member ID: %w", err)
		}
		role, err := domain.NewRole(member.GetRole())
		if err != nil {
			return domain.PlanAccessSnapshot{}, err
		}
		snapshot.Members = append(snapshot.Members, domain.PlanAccessMember{
			UserID: user,
			Role:   role,
		})
	}
	return snapshot, snapshot.Validate()
}
