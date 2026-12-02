package config

import (
	"errors"
	"time"
)

type Env struct {
	App          App      `envconfig:"app"`
	GRPC         GRPC     `envconfig:"grpc"`
	HTTP         HTTP     `envconfig:"http"`
	MySQL        MySQL    `envconfig:"mysql"`
	AMQP         AMQP     `envconfig:"amqp"`
	Relay        Relay    `envconfig:"relay"`
	Temporal     Temporal `envconfig:"temporal"`
	AuthzAddress string   `envconfig:"authz_address" default:"authz-service:8081"`
}

type App struct {
	Debug        bool          `envconfig:"debug"`
	GraceTimeout time.Duration `envconfig:"grace_timeout" default:"30s"`
}

type GRPC struct {
	Address string `envconfig:"address" default:":8081"`
}

type HTTP struct {
	Address string `envconfig:"address" default:":8082"`
}

type MySQL struct {
	Address               string        `envconfig:"address"                  default:"localhost:3306"`
	Database              string        `envconfig:"database"                 default:"subscription"`
	User                  string        `envconfig:"user"                     default:"subscription"`
	Password              string        `envconfig:"password"                 default:"subscription"`
	MaxConnections        int           `envconfig:"max_connections"          default:"10"`
	ConnectionMaxLifeTime time.Duration `envconfig:"connection_max_lifetime"  default:"30m"`
	ConnectionMaxIdleTime time.Duration `envconfig:"connection_max_idle_time" default:"5m"`
	ConnectTimeout        time.Duration `envconfig:"connect_timeout"          default:"5s"`
	ReadTimeout           time.Duration `envconfig:"read_timeout"             default:"10s"`
	WriteTimeout          time.Duration `envconfig:"write_timeout"            default:"10s"`
}

type AMQP struct {
	AuditQueue         string        `envconfig:"audit_queue"         default:"audit.echo"`
	NotificationsQueue string        `envconfig:"notifications_queue" default:"notifications.echo"`
	URL                string        `envconfig:"url"                 default:"amqp://local:local@localhost:5672/"`
	Queue              string        `envconfig:"queue"               default:"subscription.echo"`
	ConnectTimeout     time.Duration `envconfig:"connect_timeout"     default:"5s"`
	PrefetchCount      int           `envconfig:"prefetch_count"      default:"10"`
}

type Relay struct {
	Interval       time.Duration `envconfig:"interval"        default:"1s"`
	BatchSize      int           `envconfig:"batch_size"      default:"100"`
	PublishTimeout time.Duration `envconfig:"publish_timeout" default:"10s"`
	LockTimeout    time.Duration `envconfig:"lock_timeout"    default:"1s"`
}

type Temporal struct {
	Address        string        `envconfig:"address"               default:"temporal:7233"`
	Namespace      string        `envconfig:"namespace"             default:"default"`
	PaymentTimeout time.Duration `envconfig:"payment_timeout"       default:"15m"`
	Term           time.Duration `envconfig:"subscription_duration" default:"720h"`
}

func (c Env) Validate() error {
	if c.AMQP.AuditQueue == "" || c.AMQP.NotificationsQueue == "" ||
		c.Temporal.Address == "" || c.Temporal.Namespace == "" || c.AuthzAddress == "" ||
		c.Temporal.PaymentTimeout <= 0 ||
		c.Temporal.Term <= 0 {
		return errors.New("invalid subscription workflow configuration")
	}

	if c.App.GraceTimeout <= 0 || c.AMQP.ConnectTimeout <= 0 || c.Relay.Interval <= 0 || c.Relay.PublishTimeout <= 0 ||
		c.Relay.LockTimeout < 0 {
		return errors.New("timeouts and relay interval must be positive; lock timeout must not be negative")
	}
	if c.MySQL.ConnectTimeout <= 0 || c.MySQL.ReadTimeout <= 0 || c.MySQL.WriteTimeout <= 0 ||
		c.MySQL.ConnectionMaxLifeTime < 0 ||
		c.MySQL.ConnectionMaxIdleTime < 0 {
		return errors.New("MySQL timeouts must be positive; connection lifetimes must not be negative")
	}
	if c.MySQL.MaxConnections <= 0 || c.AMQP.PrefetchCount <= 0 || c.Relay.BatchSize <= 0 {
		return errors.New("connection, prefetch and batch counts must be positive")
	}
	if c.MySQL.Address == "" || c.MySQL.Database == "" || c.MySQL.User == "" || c.AMQP.URL == "" ||
		c.AMQP.Queue == "" ||
		c.HTTP.Address == "" ||
		c.GRPC.Address == "" {
		return errors.New("database, broker and server configuration must not be empty")
	}
	return nil
}
