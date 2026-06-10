// Package config provides the env-layer configuration shared by both braille
// binaries (PROTOCOL.md §3). It ports mcp/braille_mcp/client.py::Config.from_env and
// server/braille_server/daemon.py::_env: read BRAILLE_HOST / BRAILLE_PORT with an
// empty string treated as unset (matching the plugin). The server's flag>env>default
// precedence lives in the daemon (a later task); this package is just the env layer.
package config

import (
	"os"
	"strconv"
)

const (
	DefaultHost = "127.0.0.1"
	DefaultPort = 8801
)

// Config is the resolved host/port both binaries share.
type Config struct {
	Host string
	Port int
}

// FromEnv reads BRAILLE_HOST / BRAILLE_PORT from the process environment. An empty
// string is treated as unset (so it falls back to the default), and a non-integer
// BRAILLE_PORT falls back to DefaultPort.
func FromEnv() Config {
	return fromEnv(os.Getenv)
}

// fromEnv is the testable core: it resolves config via the supplied lookup function,
// mirroring Python's from_env(env=...) injection so tests need not mutate the
// process environment.
func fromEnv(getenv func(string) string) Config {
	host := getenv("BRAILLE_HOST")
	if host == "" {
		host = DefaultHost
	}
	port := DefaultPort
	if raw := getenv("BRAILLE_PORT"); raw != "" {
		if p, err := strconv.Atoi(raw); err == nil {
			port = p
		}
	}
	return Config{Host: host, Port: port}
}

// BaseURL returns the "http://host:port" base URL of the braille-server daemon.
func (c Config) BaseURL() string {
	return "http://" + c.Host + ":" + strconv.Itoa(c.Port)
}
