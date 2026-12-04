package config

import (
	"errors"
	"time"
)

type Env struct {
	App      App      `envconfig:"app"`
	HTTP     HTTP     `envconfig:"http"`
	Session  Session  `envconfig:"session"`
	Authz    Authz    `envconfig:"authz"`
	Identity Identity `envconfig:"identity"`
	Gateway  Gateway  `envconfig:"gateway"`
}

type App struct {
	Debug        bool          `envconfig:"debug"`
	GraceTimeout time.Duration `envconfig:"grace_timeout" default:"30s"`
}

type HTTP struct {
	Address string `envconfig:"address" default:":8082"`
}

type Session struct {
	Address string `envconfig:"address" default:"session-service:8081"`
}

type Authz struct {
	Address string `envconfig:"address" default:"authz-service:8081"`
}

type Identity struct {
	Address string `envconfig:"address" default:"identity-service:8081"`
}

type Gateway struct {
	URL string `envconfig:"url" default:"http://gateway"`
}

func (c Env) Validate() error {
	if c.App.GraceTimeout <= 0 {
		return errors.New("grace timeout must be positive")
	}
	if c.HTTP.Address == "" || c.Session.Address == "" ||
		c.Authz.Address == "" || c.Identity.Address == "" || c.Gateway.URL == "" {
		return errors.New("BFF dependency and HTTP addresses must not be empty")
	}
	return nil
}
