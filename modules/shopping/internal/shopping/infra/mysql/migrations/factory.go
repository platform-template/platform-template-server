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
	Version1795786855,
	Version1795788639,
	Version1795794016,
	Version1795806589,
	Version1795832511,
	Version1795835301,
	Version1795878883,
	Version1795892970,
	Version1796890883,
	Version1796986743,
	Version1797017818,
	Version1797031387,
}
