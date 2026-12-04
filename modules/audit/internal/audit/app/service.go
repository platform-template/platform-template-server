package app

import (
	"github.com/distributed-programming-2026/go-sdk/pkg/uow"

	"audit/internal/audit/infra/mysql"
)

type Service struct {
	unit uow.UnitOfWorkWithRepositoryProvider[*mysql.RepositoryProvider]
}

func NewService(unit uow.UnitOfWorkWithRepositoryProvider[*mysql.RepositoryProvider]) *Service {
	return &Service{unit: unit}
}
