//go:build integration

package migrations_test

import (
	"context"
	"log/slog"
	"testing"
	"time"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
	"github.com/stretchr/testify/require"
	tcmysql "github.com/testcontainers/testcontainers-go/modules/mysql"

	"inventory/internal/inventory/infra/mysql/migrations"
)

func TestUpgradePreservesLegacyReservation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	container, err := tcmysql.Run(ctx, "mysql:8.4", tcmysql.WithDatabase("inventory_test"),
		tcmysql.WithUsername("inventory"), tcmysql.WithPassword("inventory-test"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, container.Terminate(context.Background())) })
	dsn, err := container.ConnectionString(ctx, "parseTime=true")
	require.NoError(t, err)
	connector := mysql.NewConnector()
	require.NoError(t, connector.Open(dsn, mysql.Config{MaxConnections: 10}))
	t.Cleanup(func() { require.NoError(t, connector.Close()) })
	client := connector.TransactionalClient()
	runner, err := migrator.New(client, slog.Default())
	require.NoError(t, err)
	all := migrations.Database(client)
	require.NoError(t, runner.Migrate(ctx, "inventory", all[:3]...))
	productID, reservationID := uuid.New(), uuid.New()
	_, err = client.ExecContext(ctx, "fixture.product", `INSERT INTO products VALUES (?, 'греча', 'g')`, productID[:])
	require.NoError(t, err)
	_, err = client.ExecContext(ctx, "fixture.stock", `INSERT INTO stocks VALUES (?, 10, 4)`, productID[:])
	require.NoError(t, err)
	_, err = client.ExecContext(
		ctx,
		"fixture.reservation",
		`INSERT INTO reservations VALUES (?, 'active')`,
		reservationID[:],
	)
	require.NoError(t, err)
	_, err = client.ExecContext(
		ctx,
		"fixture.item",
		`INSERT INTO reservation_items VALUES (?, ?, 4)`,
		reservationID[:],
		productID[:],
	)
	require.NoError(t, err)
	require.NoError(t, runner.Migrate(ctx, "inventory", all...))
	// MySQL DDL is not transactional; an interrupted migration must be safe to retry.
	require.NoError(t, all[3].Up(ctx))
	require.NoError(t, migrations.Version1795862743(client).Up(ctx))
	require.NoError(t, migrations.Version1795890229(client).Up(ctx))

	legacyID := uuid.UUID{15: 1}
	var quantity, reserved int64
	require.NoError(t, client.QueryRowContext(ctx, "test.legacy_stock",
		"SELECT quantity, reserved_quantity FROM stocks WHERE inventory_id = ? AND product_id = ?",
		legacyID[:], productID[:]).Scan(&quantity, &reserved))
	require.EqualValues(t, 10, quantity)
	require.EqualValues(t, 4, reserved)
	var count int
	require.NoError(t, client.QueryRowContext(ctx, "test.legacy_reservation",
		"SELECT COUNT(*) FROM reservations WHERE inventory_id = ? AND id = ? AND status = 'active'",
		legacyID[:], reservationID[:]).Scan(&count))
	require.Equal(t, 1, count)
}

func TestCleanMigrationDoesNotCreateDefaultInventory(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	container, err := tcmysql.Run(ctx, "mysql:8.4", tcmysql.WithDatabase("inventory_test"),
		tcmysql.WithUsername("inventory"), tcmysql.WithPassword("inventory-test"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, container.Terminate(context.Background())) })
	dsn, err := container.ConnectionString(ctx, "parseTime=true")
	require.NoError(t, err)
	connector := mysql.NewConnector()
	require.NoError(t, connector.Open(dsn, mysql.Config{MaxConnections: 10}))
	t.Cleanup(func() { require.NoError(t, connector.Close()) })
	client := connector.TransactionalClient()
	runner, err := migrator.New(client, slog.Default())
	require.NoError(t, err)
	require.NoError(t, runner.Migrate(ctx, "inventory", migrations.Database(client)...))
	var count int
	require.NoError(t, client.QueryRowContext(ctx, "inventory.count", `SELECT COUNT(*) FROM inventories`).Scan(&count))
	require.Zero(t, count)
}
