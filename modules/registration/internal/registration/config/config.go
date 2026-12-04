package config

import (
	"errors"
	"time"
)

type RemoteService struct {
	Address string `envconfig:"address"`
}

type Env struct {
	Auth     RemoteService `envconfig:"auth"`
	Identity RemoteService `envconfig:"identity"`
	App      App           `envconfig:"app"`
	HTTP     HTTP          `envconfig:"http"`
	MySQL    MySQL         `envconfig:"mysql"`
}

type App struct {
	Debug        bool          `envconfig:"debug"`
	GraceTimeout time.Duration `envconfig:"grace_timeout" default:"30s"`
}

type HTTP struct {
	Address string `envconfig:"address" default:":8082"`
}

type MySQL struct {
	Address               string        `envconfig:"address"                  default:"localhost:3306"`
	Database              string        `envconfig:"database"                 default:"registration"`
	User                  string        `envconfig:"user"                     default:"registration"`
	Password              string        `envconfig:"password"                 default:"registration"`
	MaxConnections        int           `envconfig:"max_connections"          default:"10"`
	ConnectionMaxLifeTime time.Duration `envconfig:"connection_max_lifetime"  default:"30m"`
	ConnectionMaxIdleTime time.Duration `envconfig:"connection_max_idle_time" default:"5m"`
	ConnectTimeout        time.Duration `envconfig:"connect_timeout"          default:"5s"`
	ReadTimeout           time.Duration `envconfig:"read_timeout"             default:"10s"`
	WriteTimeout          time.Duration `envconfig:"write_timeout"            default:"10s"`
}

func (c Env) Validate() error {
	if c.App.GraceTimeout <= 0 || c.MySQL.ConnectTimeout <= 0 || c.MySQL.ReadTimeout <= 0 ||
		c.MySQL.WriteTimeout <= 0 || c.MySQL.ConnectionMaxLifeTime < 0 || c.MySQL.ConnectionMaxIdleTime < 0 {
		return errors.New("invalid registration timeouts")
	}
	if c.MySQL.MaxConnections <= 0 {
		return errors.New("MySQL max connections must be positive")
	}
	if c.MySQL.Address == "" || c.MySQL.Database == "" || c.MySQL.User == "" || c.HTTP.Address == "" ||
		c.Auth.Address == "" || c.Identity.Address == "" {
		return errors.New("registration database, HTTP, Auth and Identity configuration must not be empty")
	}
	return nil
}
