package migrations

import (
	"context"
	"fmt"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1795861794(client mysql.ClientContext) migrator.Migration {
	return &version1795861794{
		client: client,
	}
}

type version1795861794 struct {
	client mysql.ClientContext
}

func (v *version1795861794) Version() int64 {
	return 1795861794
}

func (v *version1795861794) Description() string {
	return "Track initial resource owner registrations"
}

func (v *version1795861794) Up(ctx context.Context) error {
	_, err := v.client.ExecContext(
		ctx,
		"access.create_owner_registrations",
		`CREATE TABLE IF NOT EXISTS resource_owner_registrations (
			resource_type VARCHAR(32) NOT NULL,
			resource_id BINARY(16) NOT NULL,
			initial_owner_id BINARY(16) NOT NULL,
			PRIMARY KEY (resource_type, resource_id)
		) ENGINE=InnoDB`,
	)
	if err != nil {
		return fmt.Errorf("create owner registrations: %w", err)
	}
	return nil
}
