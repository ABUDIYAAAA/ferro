// Package config holds server configuration and defaults.
package config

import (
	"net"
	"strconv"
)

const (
	DefaultHost       = "0.0.0.0"
	DefaultPort       = 7379
	DefaultMaxClients = 10_000
)

// Config defines the runtime configuration for the ferro server.
type Config struct {
	Host       string
	Port       int
	MaxClients int
}

// NewConfig returns a Config populated with default values.
func NewConfig() Config {
	return Config{
		Host:       DefaultHost,
		Port:       DefaultPort,
		MaxClients: DefaultMaxClients,
	}
}

// Addr returns the host:port network address suitable for net.Listen.
func (c Config) Addr() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
}
