package config

import (
	"errors"
	"time"
)

type RemoteService struct {
	Address string `envconfig:"address"`
}

type Env struct {
	AMQP     AMQP          `envconfig:"amqp"`
	Relay    Relay         `envconfig:"relay"`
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

type AMQP struct {
	URL            string        `envconfig:"url"`
	AuditQueue     string        `envconfig:"audit_queue"     default:"audit.echo"`
	ConnectTimeout time.Duration `envconfig:"connect_timeout" default:"5s"`
}

type Relay struct {
	Interval       time.Duration `envconfig:"interval"        default:"1s"`
	BatchSize      int           `envconfig:"batch_size"      default:"100"`
	PublishTimeout time.Duration `envconfig:"publish_timeout" default:"10s"`
	LockTimeout    time.Duration `envconfig:"lock_timeout"    default:"1s"`
}

func (c Env) Validate() error {
	if c.App.GraceTimeout <= 0 || c.MySQL.ConnectTimeout <= 0 || c.MySQL.ReadTimeout <= 0 ||
		c.MySQL.WriteTimeout <= 0 || c.MySQL.ConnectionMaxLifeTime < 0 || c.MySQL.ConnectionMaxIdleTime < 0 {
		return errors.New("invalid registration timeouts")
	}
	if c.AMQP.URL == "" || c.AMQP.AuditQueue == "" || c.AMQP.ConnectTimeout <= 0 ||
		c.Relay.Interval <= 0 || c.Relay.BatchSize <= 0 || c.Relay.PublishTimeout <= 0 || c.Relay.LockTimeout < 0 {
		return errors.New("invalid registration audit outbox configuration")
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
