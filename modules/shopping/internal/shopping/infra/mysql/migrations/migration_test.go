//go:build integration

package migrations_test

import (
	"context"
	"log/slog"
	"testing"
	"time"
	"uuid"

	"shopping/internal/shopping/infra/mysql/migrations"
	"shopping/internal/shopping/infra/mysql/repository"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
	driver "github.com/go-sql-driver/mysql"
	"github.com/stretchr/testify/require"
	tcmysql "github.com/testcontainers/testcontainers-go/modules/mysql"
)

func TestUpgradePreservesUnknownPurchaseAttribution(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	container, err := tcmysql.Run(ctx, "mysql:8.4", tcmysql.WithDatabase("shopping_test"),
		tcmysql.WithUsername("shopping"), tcmysql.WithPassword("shopping-test"))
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
	var before []migrator.Migration
	for _, migration := range all {
		if migration.Version() < 1795892970 {
			before = append(before, migration)
		}
	}
	require.NoError(t, runner.Migrate(ctx, "shopping", before...))

	listID, ownerID, demandID := uuid.New(), uuid.New(), uuid.New()
	productID, inventoryID, operationID := uuid.New(), uuid.New(), uuid.New()
	planID, itemID, revision := uuid.New(), uuid.New(), uuid.New()
	_, err = client.ExecContext(ctx, "fixture.list",
		"INSERT INTO shopping_lists (id,owner_id,name) VALUES (?,?,'Legacy')", listID[:], ownerID[:])
	require.NoError(t, err)
	_, err = client.ExecContext(ctx, "fixture.demand", `
		INSERT INTO shopping_demands
		(id,list_id,product_id,meal_plan_id,meal_item_id,revision,required,purchased,allocation_shortage)
		VALUES (?,?,?,?,?,?,400,250,150)`, demandID[:], listID[:], productID[:], planID[:], itemID[:], revision[:])
	require.NoError(t, err)
	_, err = client.ExecContext(ctx, "fixture.purchase", `
		INSERT INTO shopping_purchases (id,list_id,demand_id,product_id,inventory_id,quantity,replenished)
		VALUES (?,?,?,?,?,250,TRUE)`, operationID[:], listID[:], demandID[:], productID[:], inventoryID[:])
	require.NoError(t, err)
	require.NoError(t, runner.Migrate(ctx, "shopping", all...))

	history, err := repository.NewPurchaseRepository(ctx, client).List(listID, demandID)
	require.NoError(t, err)
	require.Len(t, history, 1)
	require.Equal(t, operationID, history[0].ID)
	require.Equal(t, inventoryID, history[0].InventoryID)
	require.EqualValues(t, 250, history[0].Quantity)
	require.True(t, history[0].Confirmed)
	require.True(t, history[0].Replenished)
	require.Nil(t, history[0].AllocationExpected)
	require.Nil(t, history[0].Allocation)

	// Use a valid binary UUID so only the attribution constraint can reject the update.
	reservationID := uuid.New()
	_, err = client.ExecContext(ctx, "fixture.invalid_attribution", `
		UPDATE shopping_purchases SET allocation_expected=TRUE,reserved_quantity=251,
		allocation_version=2,reservation_id=? WHERE id=?`, reservationID[:], operationID[:])
	var constraintError *driver.MySQLError
	require.ErrorAs(t, err, &constraintError)
	require.EqualValues(t, 3819, constraintError.Number)
	history, err = repository.NewPurchaseRepository(ctx, client).List(listID, demandID)
	require.NoError(t, err)
	require.Len(t, history, 1)
	require.Nil(t, history[0].AllocationExpected)
	require.Nil(t, history[0].Allocation)
}
