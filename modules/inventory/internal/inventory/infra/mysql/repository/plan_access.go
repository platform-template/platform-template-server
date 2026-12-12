package repository

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"inventory/internal/inventory/domain"
)

type planInventoryAuthorization struct {
	InventoryID  uuid.UUID
	AuthorizerID uuid.UUID
}

func (r *memberRepository) ApplyPlanAccess(snapshot domain.PlanAccessSnapshot) error {
	if err := snapshot.Validate(); err != nil {
		return err
	}
	planID := snapshot.PlanID
	_, err := r.client.ExecContext(r.ctx, "member.ensure_plan_version",
		`INSERT INTO inventory_plan_access_versions (plan_id,version) VALUES (?,0)
		 ON DUPLICATE KEY UPDATE plan_id=plan_id`, planID[:])
	if err != nil {
		return fmt.Errorf("ensure plan access version: %w", err)
	}
	var current uint64
	err = r.client.QueryRowContext(r.ctx, "member.lock_plan_version",
		"SELECT version FROM inventory_plan_access_versions WHERE plan_id=? FOR UPDATE",
		planID[:]).Scan(&current)
	if err != nil {
		return fmt.Errorf("lock plan access version: %w", err)
	}
	if snapshot.Version <= current {
		return nil
	}

	authorized, err := r.lockPlanAccessResources(snapshot)
	if err != nil {
		return err
	}
	if _, err := r.client.ExecContext(r.ctx, "member.clear_plan_access",
		"DELETE FROM inventory_plan_members WHERE plan_id=?", planID[:]); err != nil {
		return fmt.Errorf("clear inherited inventory grants: %w", err)
	}
	if err := r.insertPlanAccess(snapshot, authorized); err != nil {
		return err
	}
	_, err = r.client.ExecContext(r.ctx, "member.advance_plan_version",
		"UPDATE inventory_plan_access_versions SET version=? WHERE plan_id=?",
		snapshot.Version, planID[:])
	if err != nil {
		return fmt.Errorf("advance plan access version: %w", err)
	}
	return nil
}

func (r *memberRepository) lockPlanAccessResources(
	snapshot domain.PlanAccessSnapshot,
) ([]planInventoryAuthorization, error) {
	desired := make(map[uuid.UUID]bool, len(snapshot.InventoryIDs))
	ids := make(map[uuid.UUID]bool, len(snapshot.InventoryIDs))
	planOwners := make(map[uuid.UUID]bool)
	for _, member := range snapshot.Members {
		if member.Role == domain.Owner {
			planOwners[member.UserID] = true
		}
	}
	for _, id := range snapshot.InventoryIDs {
		desired[id] = true
		ids[id] = true
	}
	previous, err := r.listPlanAccessInventories(snapshot.PlanID)
	if err != nil {
		return nil, err
	}
	for _, id := range previous {
		ids[id] = true
	}
	ordered := make([]uuid.UUID, 0, len(ids))
	for id := range ids {
		ordered = append(ordered, id)
	}
	slices.SortFunc(ordered, compareUUIDs)
	authorized := make([]planInventoryAuthorization, 0, len(desired))
	for _, id := range ordered {
		exists, err := r.LockResource(id)
		if err != nil {
			return nil, err
		}
		if !exists || !desired[id] {
			continue
		}
		direct, err := r.ListByResource(id)
		if err != nil {
			return nil, err
		}
		var authorizer *domain.Grant
		for _, grant := range direct {
			if !planOwners[grant.UserID()] || grant.Role() != domain.Owner {
				continue
			}
			if authorizer == nil || grant.GrantedAt().Before(authorizer.GrantedAt()) ||
				(grant.GrantedAt().Equal(authorizer.GrantedAt()) && grant.UserID().String() < authorizer.UserID().String()) {
				authorizer = grant
			}
		}
		if authorizer != nil {
			authorized = append(authorized, planInventoryAuthorization{
				InventoryID:  id,
				AuthorizerID: authorizer.UserID(),
			})
		}
	}
	return authorized, nil
}

func (r *memberRepository) listPlanAccessInventories(planID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := r.client.QueryContext(r.ctx, "member.list_plan_inventories",
		"SELECT DISTINCT inventory_id FROM inventory_plan_members WHERE plan_id=?", planID[:])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if len(raw) != 16 {
			return nil, fmt.Errorf("invalid inventory UUID")
		}
		var id uuid.UUID
		copy(id[:], raw)
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (r *memberRepository) insertPlanAccess(
	snapshot domain.PlanAccessSnapshot,
	authorized []planInventoryAuthorization,
) error {
	planID := snapshot.PlanID
	at := time.Now().UTC()
	for _, inventory := range authorized {
		for _, member := range snapshot.Members {
			role := member.Role
			planOwner := role == domain.Owner
			if role == domain.Owner {
				role = domain.Editor
			}
			user := member.UserID
			_, err := r.client.ExecContext(r.ctx, "member.insert_plan_access",
				`INSERT INTO inventory_plan_members
				(plan_id,inventory_id,user_id,role,plan_owner,granted_by,granted_at) VALUES (?,?,?,?,?,?,?)`,
				planID[:], inventory.InventoryID[:], user[:], string(role), planOwner, inventory.AuthorizerID[:], at)
			if err != nil {
				return fmt.Errorf("insert inherited inventory grant: %w", err)
			}
		}
	}
	return nil
}

func (r *memberRepository) RemovePlanAuthorization(resourceID, authorizerID uuid.UUID) error {
	rows, err := r.client.QueryContext(
		r.ctx,
		"member.list_authorized_plans",
		`SELECT DISTINCT plan_id
		FROM inventory_plan_members
		WHERE inventory_id=? AND granted_by=?
		ORDER BY plan_id FOR UPDATE`,
		resourceID[:],
		authorizerID[:],
	)
	if err != nil {
		return err
	}
	defer rows.Close()
	var plans [][]byte
	for rows.Next() {
		var planID []byte
		if err := rows.Scan(&planID); err != nil {
			return err
		}
		if len(planID) != 16 {
			return fmt.Errorf("invalid plan UUID")
		}
		plans = append(plans, append([]byte(nil), planID...))
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, planID := range plans {
		var replacement []byte
		err := r.client.QueryRowContext(r.ctx, "member.find_replacement_authorizer",
			`SELECT pm.user_id FROM inventory_plan_members pm
			 JOIN inventory_members im ON im.inventory_id=pm.inventory_id AND im.user_id=pm.user_id
			 WHERE pm.plan_id=? AND pm.inventory_id=? AND pm.plan_owner=TRUE
			 AND im.role='owner' AND pm.user_id<>? ORDER BY pm.user_id LIMIT 1 FOR UPDATE`,
			planID, resourceID[:], authorizerID[:]).Scan(&replacement)
		if errors.Is(err, sql.ErrNoRows) {
			if _, err := r.client.ExecContext(
				r.ctx,
				"member.remove_plan_authorization",
				"DELETE FROM inventory_plan_members WHERE plan_id=? AND inventory_id=?",
				planID,
				resourceID[:],
			); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if _, err := r.client.ExecContext(r.ctx, "member.replace_plan_authorizer",
			"UPDATE inventory_plan_members SET granted_by=? WHERE plan_id=? AND inventory_id=?",
			replacement, planID, resourceID[:]); err != nil {
			return err
		}
	}
	return nil
}

func (r *memberRepository) GetEffective(resourceID, userID uuid.UUID) (*domain.Grant, error) {
	direct, err := r.Get(resourceID, userID)
	if err != nil || (direct != nil && direct.Role().Allows(domain.Editor)) {
		return direct, err
	}
	inherited, err := scanMember(r.client.QueryRowContext(r.ctx, "member.get_inherited",
		"SELECT "+memberColumns+" FROM inventory_plan_members WHERE inventory_id=? AND user_id=? "+
			"ORDER BY CASE role WHEN 'editor' THEN 2 ELSE 1 END DESC, plan_id LIMIT 1",
		resourceID[:], userID[:]))
	if errors.Is(err, sql.ErrNoRows) {
		return direct, nil
	}
	if err != nil {
		return nil, err
	}
	if direct != nil && direct.Role().Allows(inherited.Role()) {
		return direct, nil
	}
	return inherited, nil
}

func (r *memberRepository) ListEffectiveByResource(resourceID uuid.UUID) ([]*domain.Grant, error) {
	direct, err := r.ListByResource(resourceID)
	if err != nil {
		return nil, err
	}
	inherited, err := r.list("member.list_inherited_resource",
		"SELECT "+memberColumns+" FROM inventory_plan_members WHERE inventory_id=? ORDER BY user_id,plan_id FOR UPDATE",
		resourceID)
	if err != nil {
		return nil, err
	}
	return effectiveGrants(direct, inherited), nil
}

func (r *memberRepository) ListEffectiveByUser(userID uuid.UUID) ([]*domain.Grant, error) {
	direct, err := r.ListByUser(userID)
	if err != nil {
		return nil, err
	}
	inherited, err := r.list("member.list_inherited_user",
		"SELECT "+memberColumns+" FROM inventory_plan_members WHERE user_id=? ORDER BY inventory_id,plan_id",
		userID)
	if err != nil {
		return nil, err
	}
	return effectiveGrants(direct, inherited), nil
}

func effectiveGrants(direct, inherited []*domain.Grant) []*domain.Grant {
	effective := make(map[[2]uuid.UUID]*domain.Grant, len(direct)+len(inherited))
	for _, grants := range [][]*domain.Grant{direct, inherited} {
		for _, grant := range grants {
			key := [2]uuid.UUID{grant.ResourceID(), grant.UserID()}
			current := effective[key]
			if current == nil || !current.Role().Allows(grant.Role()) {
				effective[key] = grant
			}
		}
	}
	result := make([]*domain.Grant, 0, len(effective))
	for _, grant := range effective {
		result = append(result, grant)
	}
	slices.SortFunc(result, func(a, b *domain.Grant) int {
		if order := compareUUIDs(a.ResourceID(), b.ResourceID()); order != 0 {
			return order
		}
		return compareUUIDs(a.UserID(), b.UserID())
	})
	return result
}

func compareUUIDs(a, b uuid.UUID) int {
	return bytes.Compare(a[:], b[:])
}
