package app

import "errors"

type RegisterInput struct {
	FirstName  string
	LastName   string
	MiddleName string
	Login      string
	Email      string
	Password   string
}

var (
	ErrLoginAlreadyExists = errors.New("login already exists")
	ErrInvalidUserData    = errors.New("invalid user data")
)
