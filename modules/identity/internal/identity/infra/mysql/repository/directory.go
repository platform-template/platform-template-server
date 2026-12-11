package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"uuid"

	"identity/internal/identity/domain"

	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

type DirectoryRepository struct {
	ctx    context.Context
	client mysql.ClientContext
}

func NewDirectoryRepository(ctx context.Context, client mysql.ClientContext) *DirectoryRepository {
	return &DirectoryRepository{
		ctx:    ctx,
		client: client,
	}
}

func (r *DirectoryRepository) Search(search string, limit, offset int, directory bool) ([]*domain.User, error) {
	terms := strings.Fields(search)
	conditions := make([]string, 0, len(terms))
	args := make([]any, 0, len(terms)+5)
	if directory {
		for _, term := range terms {
			conditions = append(conditions, "LOCATE(?, CONCAT_WS(' ', first_name, last_name, middle_name)) > 0")
			args = append(args, term)
		}
	} else {
		for _, term := range terms {
			conditions = append(
				conditions,
				"LOCATE(?, CONCAT_WS(' ', first_name, last_name, middle_name, login_snapshot, email)) > 0",
			)
			args = append(args, term)
		}
	}
	query := "SELECT id, first_name, last_name, middle_name, login_snapshot, email FROM users"
	if len(conditions) > 0 {
		query += " WHERE (" + strings.Join(conditions, " AND ") + ")"
		if directory {
			query += " OR login_snapshot = ? OR email = ? OR id = ?"
			args = append(args, search, search, search)
		}
	}
	query += " ORDER BY last_name, first_name, middle_name, id LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	rows, err := r.client.QueryContext(r.ctx, "identity.search", query, args...)
	if err != nil {
		return nil, fmt.Errorf("search users: %w", err)
	}
	defer rows.Close()
	users := make([]*domain.User, 0)
	for rows.Next() {
		var rawID, firstName, lastName, login, email string
		var middleName sql.NullString
		if err := rows.Scan(&rawID, &firstName, &lastName, &middleName, &login, &email); err != nil {
			return nil, err
		}
		id, err := uuid.Parse(rawID)
		if err != nil {
			return nil, err
		}
		user, err := domain.NewUser(id, firstName, lastName, nullableString(middleName), login, domain.Email(email))
		if err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, rows.Err()
}
