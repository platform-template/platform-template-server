package repository

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
	driver "github.com/go-sql-driver/mysql"

	"access/internal/access/domain"
)

type grantRepository struct {
	ctx    context.Context
	client mysql.ClientContext
}

func NewGrantRepository(ctx context.Context, client mysql.ClientContext) domain.GrantRepository {
	return &grantRepository{ctx: ctx, client: client}
}

// RegisterInitialOwner records creation provenance independently of mutable grants.
func (r *grantRepository) RegisterInitialOwner(resource domain.Resource, ownerID uuid.UUID) (bool, error) {
	_, err := r.client.ExecContext(
		r.ctx,
		"access.register_initial_owner",
		`INSERT INTO resource_owner_registrations (resource_type, resource_id, initial_owner_id) VALUES (?, ?, ?)`,
		string(resource.Type),
		resource.ID[:],
		ownerID[:],
	)
	if err == nil {
		return true, nil
	}
	var duplicate *driver.MySQLError
	if !errors.As(err, &duplicate) || duplicate.Number != 1062 {
		return false, fmt.Errorf("register initial owner: %w", err)
	}
	var stored []byte
	err = r.client.QueryRowContext(
		r.ctx,
		"access.read_initial_owner",
		`SELECT initial_owner_id FROM resource_owner_registrations WHERE resource_type = ? AND resource_id = ? FOR UPDATE`,
		string(resource.Type),
		resource.ID[:],
	).Scan(&stored)
	if err != nil {
		return false, fmt.Errorf("read initial owner: %w", err)
	}
	if !bytes.Equal(stored, ownerID[:]) {
		return false, domain.ErrInvalidGrant
	}
	return false, nil
}

func (r *grantRepository) Create(grant *domain.Grant) error {
	resource, userID, grantedBy := grant.Resource(), grant.UserID(), grant.GrantedBy()
	_, err := r.client.ExecContext(
		r.ctx,
		"access.grant.create",
		`INSERT INTO resource_grants (resource_type,resource_id,user_id,role,granted_by,granted_at) VALUES (?, ?, ?, ?, ?, ?)`,
		string(resource.Type),
		resource.ID[:],
		userID[:],
		string(grant.Role()),
		grantedBy[:],
		grant.GrantedAt(),
	)
	var mysqlErr *driver.MySQLError
	if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
		return domain.ErrInvalidGrant
	}
	if err != nil {
		return fmt.Errorf("create resource grant: %w", err)
	}
	return nil
}

func (r *grantRepository) Get(resource domain.Resource, userID uuid.UUID) (*domain.Grant, error) {
	return r.scanOne(
		`SELECT role, granted_by, granted_at FROM resource_grants WHERE resource_type = ? AND resource_id = ? AND user_id = ?`,
		resource,
		userID,
		string(resource.Type),
		resource.ID[:],
		userID[:],
	)
}

func (r *grantRepository) Update(grant *domain.Grant) error {
	resource, userID := grant.Resource(), grant.UserID()
	_, err := r.client.ExecContext(
		r.ctx,
		"access.grant.update",
		`UPDATE resource_grants SET role = ? WHERE resource_type = ? AND resource_id = ? AND user_id = ?`,
		string(grant.Role()), string(resource.Type), resource.ID[:], userID[:],
	)
	if err != nil {
		return fmt.Errorf("update resource grant: %w", err)
	}
	return nil
}

func (r *grantRepository) Delete(resource domain.Resource, userID uuid.UUID) error {
	_, err := r.client.ExecContext(
		r.ctx,
		"access.grant.delete",
		`DELETE FROM resource_grants WHERE resource_type = ? AND resource_id = ? AND user_id = ?`,
		string(resource.Type), resource.ID[:], userID[:],
	)
	if err != nil {
		return fmt.Errorf("delete resource grant: %w", err)
	}
	return nil
}

func (r *grantRepository) CountOwners(resource domain.Resource) (int64, error) {
	var owners int64
	err := r.client.QueryRowContext(
		r.ctx,
		"access.grant.count_owners",
		`SELECT COUNT(*) FROM resource_grants WHERE resource_type = ? AND resource_id = ? AND role = 'owner' FOR UPDATE`,
		string(resource.Type),
		resource.ID[:],
	).Scan(&owners)
	if err != nil {
		return 0, fmt.Errorf("count resource owners: %w", err)
	}
	return owners, nil
}

func (r *grantRepository) ListByResource(resource domain.Resource) ([]*domain.Grant, error) {
	return r.listByResource(resource, "")
}

func (r *grantRepository) LockByResource(resource domain.Resource) ([]*domain.Grant, error) {
	return r.listByResource(resource, " FOR UPDATE")
}

func (r *grantRepository) listByResource(resource domain.Resource, lock string) ([]*domain.Grant, error) {
	rows, err := r.client.QueryContext(
		r.ctx,
		"access.grant.list_resource",
		`SELECT user_id, role, granted_by, granted_at FROM resource_grants WHERE resource_type = ? AND resource_id = ? ORDER BY user_id`+lock,
		string(resource.Type),
		resource.ID[:],
	)
	if err != nil {
		return nil, fmt.Errorf("list resource grants: %w", err)
	}
	defer rows.Close()
	grants := make([]*domain.Grant, 0)
	for rows.Next() {
		var rawUserID []byte
		var role string
		var rawGrantedBy []byte
		var grantedAt time.Time
		if err := rows.Scan(&rawUserID, &role, &rawGrantedBy, &grantedAt); err != nil {
			return nil, err
		}
		userID, err := binaryUUID(rawUserID)
		if err != nil {
			return nil, err
		}
		grant, err := restoreGrant(resource, userID, role, rawGrantedBy, grantedAt)
		if err != nil {
			return nil, err
		}
		grants = append(grants, grant)
	}
	return grants, rows.Err()
}

func (r *grantRepository) ListByUser(userID uuid.UUID, resourceType domain.ResourceType) ([]*domain.Grant, error) {
	rows, err := r.client.QueryContext(
		r.ctx,
		"access.grant.list_user",
		`SELECT resource_id, role, granted_by, granted_at FROM resource_grants WHERE user_id = ? AND resource_type = ? ORDER BY resource_id`,
		userID[:],
		string(resourceType),
	)
	if err != nil {
		return nil, fmt.Errorf("list user grants: %w", err)
	}
	defer rows.Close()
	grants := make([]*domain.Grant, 0)
	for rows.Next() {
		var rawResourceID []byte
		var role string
		var rawGrantedBy []byte
		var grantedAt time.Time
		if err := rows.Scan(&rawResourceID, &role, &rawGrantedBy, &grantedAt); err != nil {
			return nil, err
		}
		resourceID, err := binaryUUID(rawResourceID)
		if err != nil {
			return nil, err
		}
		resource, err := domain.NewResource(resourceType, resourceID)
		if err != nil {
			return nil, err
		}
		grant, err := restoreGrant(resource, userID, role, rawGrantedBy, grantedAt)
		if err != nil {
			return nil, err
		}
		grants = append(grants, grant)
	}
	return grants, rows.Err()
}

func (r *grantRepository) scanOne(
	query string,
	resource domain.Resource,
	userID uuid.UUID,
	args ...any,
) (*domain.Grant, error) {
	var role string
	var rawGrantedBy []byte
	var grantedAt time.Time
	err := r.client.QueryRowContext(r.ctx, "access.grant.get", query, args...).Scan(&role, &rawGrantedBy, &grantedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get resource grant: %w", err)
	}
	return restoreGrant(resource, userID, role, rawGrantedBy, grantedAt)
}

func restoreGrant(
	resource domain.Resource,
	userID uuid.UUID,
	role string,
	rawGrantedBy []byte,
	grantedAt time.Time,
) (*domain.Grant, error) {
	grantedBy, err := binaryUUID(rawGrantedBy)
	if err != nil {
		return nil, err
	}
	grant, err := domain.NewGrant(resource, userID, domain.Role(role), grantedBy, grantedAt)
	if err != nil {
		return nil, fmt.Errorf("restore resource grant: %w", err)
	}
	return grant, nil
}

func binaryUUID(raw []byte) (uuid.UUID, error) {
	if len(raw) != 16 {
		return uuid.Nil(), domain.ErrInvalidGrant
	}
	var id uuid.UUID
	copy(id[:], raw)
	return id, nil
}
