// Package config holds server configuration and defaults.
package config

import (
	"fmt"
	"net"
	"strconv"
)

const (
	DefaultHost = "0.0.0.0"
	DefaultPort = 7379
)

// Config defines the runtime configuration for the ferro server.
type Config struct {
	Host string
	Port int
}

// NewConfig returns a Config populated with default values.
func NewConfig() Config {
	return Config{
		Host: DefaultHost,
		Port: DefaultPort,
	}
}

// Addr returns the host:port network address suitable for net.Listen.
func (c Config) Addr() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
}

// Validate checks that the configuration values are valid.
func (c Config) Validate() error {
	if c.Port < 0 || c.Port > 65535 {
		return fmt.Errorf("invalid port %d: must be between 0 and 65535", c.Port)
	}
	return nil
}
