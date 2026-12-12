package repository

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"shopping/internal/shopping/domain"
)

func (r *memberRepository) ApplyPlanAccess(snapshot domain.PlanAccessSnapshot) error {
	if err := snapshot.Validate(); err != nil {
		return err
	}
	plan, owner := snapshot.PlanID, snapshot.OwnerID
	at := time.Now().UTC()
	if err := r.lockPlanLists(plan); err != nil {
		return fmt.Errorf("lock plan shopping lists: %w", err)
	}
	_, err := r.client.ExecContext(
		r.ctx, "member.ensure_plan_access",
		`INSERT INTO shopping_plan_access (plan_id,version,owner_id,updated_at) VALUES (?,0,?,?)
		ON DUPLICATE KEY UPDATE plan_id=plan_id`,
		plan[:], owner[:], at,
	)
	if err != nil {
		return fmt.Errorf("ensure plan access: %w", err)
	}
	var current uint64
	err = r.client.QueryRowContext(r.ctx, "member.lock_plan_access",
		"SELECT version FROM shopping_plan_access WHERE plan_id=? FOR UPDATE", plan[:]).Scan(&current)
	if err != nil {
		return fmt.Errorf("lock plan access: %w", err)
	}
	if snapshot.Version <= current {
		return nil
	}
	if _, err := r.client.ExecContext(r.ctx, "member.clear_plan_members",
		"DELETE FROM shopping_plan_members WHERE plan_id=?", plan[:]); err != nil {
		return err
	}
	for _, member := range snapshot.Members {
		user := member.UserID
		if _, err := r.client.ExecContext(r.ctx, "member.insert_plan_member",
			"INSERT INTO shopping_plan_members (plan_id,user_id,role) VALUES (?,?,?)",
			plan[:], user[:], string(member.Role)); err != nil {
			return err
		}
	}
	_, err = r.client.ExecContext(r.ctx, "member.update_plan_access",
		"UPDATE shopping_plan_access SET version=?,owner_id=?,updated_at=? WHERE plan_id=?",
		snapshot.Version, owner[:], at, plan[:])
	return err
}

func (r *memberRepository) lockPlanLists(plan uuid.UUID) error {
	rows, err := r.client.QueryContext(r.ctx, "member.list_plan_lists",
		"SELECT id FROM shopping_lists WHERE weekly_plan_id=? ORDER BY id", plan[:])
	if err != nil {
		return err
	}
	defer rows.Close()
	ids := make([][]byte, 0)
	for rows.Next() {
		var id []byte
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, append([]byte(nil), id...))
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, id := range ids {
		var lockedID []byte
		err := r.client.QueryRowContext(r.ctx, "member.lock_plan_list",
			"SELECT id FROM shopping_lists WHERE id=? FOR UPDATE", id).Scan(&lockedID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *memberRepository) lockPlanAccessForResource(resource uuid.UUID) error {
	var planID []byte
	err := r.client.QueryRowContext(r.ctx, "member.lock_resource_plan_access",
		`SELECT a.plan_id FROM shopping_lists l
		 JOIN shopping_plan_access a ON a.plan_id=l.weekly_plan_id
		 WHERE l.id=? FOR UPDATE`, resource[:]).Scan(&planID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}

func (r *memberRepository) PlanRole(plan, user uuid.UUID) (domain.Role, error) {
	var role string
	err := r.client.QueryRowContext(r.ctx, "member.plan_role",
		"SELECT role FROM shopping_plan_members WHERE plan_id=? AND user_id=? FOR UPDATE",
		plan[:], user[:]).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return domain.NewRole(role)
}

const inheritedMembers = `SELECT l.id,m.user_id,m.role,a.owner_id,a.updated_at
	FROM shopping_lists l JOIN shopping_plan_members m ON m.plan_id=l.weekly_plan_id
	JOIN shopping_plan_access a ON a.plan_id=m.plan_id`

func (r *memberRepository) GetEffective(resource, user uuid.UUID) (*domain.Grant, error) {
	direct, err := r.Get(resource, user)
	if err != nil {
		return nil, err
	}
	inherited, err := scanMember(r.client.QueryRowContext(r.ctx, "member.get_inherited",
		inheritedMembers+" WHERE l.id=? AND m.user_id=?", resource[:], user[:]))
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

func (r *memberRepository) ListEffectiveByResource(resource uuid.UUID) ([]*domain.Grant, error) {
	if err := r.lockPlanAccessForResource(resource); err != nil {
		return nil, err
	}
	direct, err := r.ListByResource(resource)
	if err != nil {
		return nil, err
	}
	inherited, err := r.list("member.list_inherited_resource", inheritedMembers+" WHERE l.id=? FOR UPDATE", resource)
	if err != nil {
		return nil, err
	}
	return effectiveGrants(direct, inherited), nil
}

func (r *memberRepository) ListEffectiveByUser(user uuid.UUID) ([]*domain.Grant, error) {
	direct, err := r.ListByUser(user)
	if err != nil {
		return nil, err
	}
	inherited, err := r.list("member.list_inherited_user", inheritedMembers+" WHERE m.user_id=?", user)
	if err != nil {
		return nil, err
	}
	return effectiveGrants(direct, inherited), nil
}

func effectiveGrants(direct, inherited []*domain.Grant) []*domain.Grant {
	byKey := make(map[[2]uuid.UUID]*domain.Grant, len(direct)+len(inherited))
	for _, grants := range [][]*domain.Grant{direct, inherited} {
		for _, grant := range grants {
			key := [2]uuid.UUID{grant.ResourceID(), grant.UserID()}
			current := byKey[key]
			if current == nil || !current.Role().Allows(grant.Role()) {
				byKey[key] = grant
			}
		}
	}
	result := make([]*domain.Grant, 0, len(byKey))
	for _, grant := range byKey {
		result = append(result, grant)
	}
	slices.SortFunc(result, func(a, b *domain.Grant) int {
		ar, br := a.ResourceID(), b.ResourceID()
		if order := bytes.Compare(ar[:], br[:]); order != 0 {
			return order
		}
		au, bu := a.UserID(), b.UserID()
		return bytes.Compare(au[:], bu[:])
	})
	return result
}
