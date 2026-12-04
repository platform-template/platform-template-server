package app

import (
	"github.com/distributed-programming-2026/go-sdk/pkg/uow"

	"notifications/internal/notifications/infra/mysql"
)

type Service struct {
	unit uow.UnitOfWorkWithRepositoryProvider[*mysql.RepositoryProvider]
}

func NewService(unit uow.UnitOfWorkWithRepositoryProvider[*mysql.RepositoryProvider]) *Service {
	return &Service{unit: unit}
}
