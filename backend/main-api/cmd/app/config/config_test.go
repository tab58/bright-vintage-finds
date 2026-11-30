package config

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tab58/huma-http-server/config"
)

// The boot-time contract: what the process refuses to start without.
func TestValidate(t *testing.T) {
	valid := func(mut func(*Config)) *Config {
		cfg := &Config{
			Env:        config.AppModeDevelopment,
			ServerPort: "3000",
		}
		if mut != nil {
			mut(cfg)
		}
		return cfg
	}

	tests := []struct {
		name    string
		cfg     *Config
		wantErr string
	}{
		{"development needs only ENV and a port", valid(nil), ""},
		{
			"ENV is required",
			valid(func(c *Config) { c.Env = "" }),
			"ENV is required",
		},
		{
			"ENV must be one of the two modes",
			valid(func(c *Config) { c.Env = "staging" }),
			"ENV must be one of",
		},
		{
			"SERVER_PORT is required",
			valid(func(c *Config) { c.ServerPort = "" }),
			"SERVER_PORT is required",
		},
		{
			"production without a database is refused",
			valid(func(c *Config) { c.Env = config.AppModeProduction }),
			"MAIN_DB_URL is required in production",
		},
		{
			"production with a database is accepted",
			valid(func(c *Config) {
				c.Env = config.AppModeProduction
				c.MainDBURL = "postgres://user:pw@db:5432/maindb"
			}),
			"",
		},
		{
			// Development boots without one so an empty env still serves
			// /healthz for smoke tests.
			"development without a database is accepted",
			valid(nil),
			"",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Validate(tt.cfg)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Fatalf("Validate() = %v, want nil", err)
			case tt.wantErr != "" && err == nil:
				t.Fatalf("Validate() = nil, want error containing %q", tt.wantErr)
			case tt.wantErr != "" && !strings.Contains(err.Error(), tt.wantErr):
				t.Fatalf("Validate() = %v, want error containing %q", err, tt.wantErr)
			}
		})
	}
}

// Load() prints the config at boot. The DSNs carry credentials, so they must
// not survive that marshal — `json:"-"` is the whole mechanism, and nothing
// else would notice if a field lost the tag.
func TestSecretsNeverReachTheConfigLog(t *testing.T) {
	cfg := &Config{
		Env:                config.AppModeProduction,
		ServerPort:         "3000",
		MainDBURL:          "postgres://postgres:hunter2@db.internal:5432/maindb",
		RedisURL:           "redis://default:hunter2@redis.internal:6379",
		WhatnotAPIToken:    "wn_pat_tk_hunter2",
		S3BaseEndpoint:     "http://floci:4566",
		CFAccessTeamDomain: "team.cloudflareaccess.com",
	}

	dumped, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal() = %v", err)
	}
	line := string(dumped)

	for _, secret := range []string{"hunter2", cfg.MainDBURL, cfg.RedisURL, cfg.WhatnotAPIToken, "MAIN_DB_URL", "RedisURL", "WhatnotAPIToken"} {
		if strings.Contains(line, secret) {
			t.Errorf("config log line leaks %q: %s", secret, line)
		}
	}

	// The non-secret fields are still there — this is a log line worth having.
	for _, kept := range []string{"http://floci:4566", "team.cloudflareaccess.com", "3000"} {
		if !strings.Contains(line, kept) {
			t.Errorf("config log line dropped %q: %s", kept, line)
		}
	}
}
