package config

import "testing"

// envMap builds a getenv-style lookup over a fixed map, so tests resolve config
// without touching the real process environment.
func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestFromEnvDefaults(t *testing.T) {
	c := fromEnv(envMap(nil))
	if c.Host != DefaultHost {
		t.Errorf("host = %q, want %q", c.Host, DefaultHost)
	}
	if c.Port != DefaultPort {
		t.Errorf("port = %d, want %d", c.Port, DefaultPort)
	}
}

func TestFromEnvOverrides(t *testing.T) {
	c := fromEnv(envMap(map[string]string{
		"BRAILLE_HOST": "10.0.0.5",
		"BRAILLE_PORT": "9000",
	}))
	if c.Host != "10.0.0.5" {
		t.Errorf("host = %q", c.Host)
	}
	if c.Port != 9000 {
		t.Errorf("port = %d", c.Port)
	}
}

// TestFromEnvEmptyIsUnset matches the plugin/Python behavior: an empty-string env
// var is treated as unset and falls back to the default.
func TestFromEnvEmptyIsUnset(t *testing.T) {
	c := fromEnv(envMap(map[string]string{
		"BRAILLE_HOST": "",
		"BRAILLE_PORT": "",
	}))
	if c.Host != DefaultHost {
		t.Errorf("empty host should default, got %q", c.Host)
	}
	if c.Port != DefaultPort {
		t.Errorf("empty port should default, got %d", c.Port)
	}
}

// TestFromEnvBadPort matches Python: a non-integer BRAILLE_PORT falls back to the
// default rather than erroring.
func TestFromEnvBadPort(t *testing.T) {
	c := fromEnv(envMap(map[string]string{"BRAILLE_PORT": "not-a-number"}))
	if c.Port != DefaultPort {
		t.Errorf("bad port should default to %d, got %d", DefaultPort, c.Port)
	}
}

func TestBaseURL(t *testing.T) {
	c := Config{Host: "127.0.0.1", Port: 8801}
	if got := c.BaseURL(); got != "http://127.0.0.1:8801" {
		t.Errorf("BaseURL = %q", got)
	}
}

// TestFromEnvUsesProcessEnv exercises the public FromEnv (os.Getenv path) so the
// exported entry point — not just the testable seam — is covered.
func TestFromEnvUsesProcessEnv(t *testing.T) {
	t.Setenv("BRAILLE_HOST", "192.168.1.1")
	t.Setenv("BRAILLE_PORT", "8123")
	c := FromEnv()
	if c.Host != "192.168.1.1" || c.Port != 8123 {
		t.Errorf("FromEnv = %+v", c)
	}
}
