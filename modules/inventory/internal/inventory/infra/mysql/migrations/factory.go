package migrations

import (
	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Database(client mysql.ClientContext) []migrator.Migration {
	m := make([]migrator.Migration, 0, len(migrations))
	for _, buildFunc := range migrations {
		m = append(m, buildFunc(client))
	}
	return m
}

type mysqlMigration func(client mysql.ClientContext) migrator.Migration

var migrations = []mysqlMigration{
	Version1791225168,
	Version1795435639,
	Version1795510560,
	Version1795732885,
	Version1795764223,
	Version1795787381,
	Version1795789330,
	Version1795802139,
	Version1795802996,
	Version1795804589,
	Version1795862743,
	Version1795890229,
}
