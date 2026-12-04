package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
	"uuid"

	"inventory/internal/inventory/domain"

	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

type memberRepository struct {
	ctx    context.Context
	client mysql.ClientContext
}

func NewMemberRepository(ctx context.Context, client mysql.ClientContext) domain.GrantRepository {
	return &memberRepository{ctx: ctx, client: client}
}

// Serialize all membership mutations and user writes on the parent resource.
func (r *memberRepository) LockResource(id uuid.UUID) (bool, error) {
	var raw []byte
	err := r.client.QueryRowContext(r.ctx, "member.lock_resource", "SELECT id FROM inventories WHERE id = ? FOR UPDATE", id[:]).
		Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}
func (r *memberRepository) Create(g *domain.Grant) error {
	resource, user, actor := g.ResourceID(), g.UserID(), g.GrantedBy()
	_, err := r.client.ExecContext(
		r.ctx,
		"member.create",
		"INSERT INTO inventory_members (inventory_id,user_id,role,granted_by,granted_at) VALUES (?,?,?,?,?)",
		resource[:],
		user[:],
		string(g.Role()),
		actor[:],
		g.GrantedAt(),
	)
	return err
}
func (r *memberRepository) Update(g *domain.Grant) error {
	resource, user := g.ResourceID(), g.UserID()
	_, err := r.client.ExecContext(
		r.ctx,
		"member.update",
		"UPDATE inventory_members SET role=? WHERE inventory_id=? AND user_id=?",
		string(g.Role()),
		resource[:],
		user[:],
	)
	return err
}
func (r *memberRepository) Delete(resource, user uuid.UUID) error {
	_, err := r.client.ExecContext(
		r.ctx,
		"member.delete",
		"DELETE FROM inventory_members WHERE inventory_id=? AND user_id=?",
		resource[:],
		user[:],
	)
	return err
}

type memberScanner interface{ Scan(...any) error }

func scanMember(row memberScanner) (*domain.Grant, error) {
	var resource, user, actor []byte
	var role string
	var at time.Time
	if err := row.Scan(&resource, &user, &role, &actor, &at); err != nil {
		return nil, err
	}
	if len(resource) != 16 || len(user) != 16 || len(actor) != 16 {
		return nil, fmt.Errorf("invalid member UUID")
	}
	var resourceID, userID, actorID uuid.UUID
	copy(resourceID[:], resource)
	copy(userID[:], user)
	copy(actorID[:], actor)
	return domain.NewGrant(resourceID, userID, domain.Role(role), actorID, at)
}

const memberColumns = "inventory_id,user_id,role,granted_by,granted_at"

func (r *memberRepository) Get(resource, user uuid.UUID) (*domain.Grant, error) {
	member, err := scanMember(
		r.client.QueryRowContext(
			r.ctx,
			"member.get",
			"SELECT "+memberColumns+" FROM inventory_members WHERE inventory_id=? AND user_id=?",
			resource[:],
			user[:],
		),
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return member, err
}
func (r *memberRepository) ListByResource(resource uuid.UUID) ([]*domain.Grant, error) {
	return r.list(
		"member.list_resource",
		"SELECT "+memberColumns+" FROM inventory_members WHERE inventory_id=? ORDER BY user_id FOR UPDATE",
		resource,
	)
}
func (r *memberRepository) ListByUser(user uuid.UUID) ([]*domain.Grant, error) {
	return r.list(
		"member.list_user",
		"SELECT "+memberColumns+" FROM inventory_members WHERE user_id=? ORDER BY inventory_id",
		user,
	)
}
func (r *memberRepository) list(label, query string, id uuid.UUID) ([]*domain.Grant, error) {
	rows, err := r.client.QueryContext(r.ctx, label, query, id[:])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	grants := make([]*domain.Grant, 0)
	for rows.Next() {
		grant, err := scanMember(rows)
		if err != nil {
			return nil, err
		}
		grants = append(grants, grant)
	}
	return grants, rows.Err()
}
