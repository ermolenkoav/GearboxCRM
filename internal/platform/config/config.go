// Package config loads settings from an optional config.yaml with GB_* env overrides.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Env      string   `yaml:"env"`  // dev | prod
	Addr     string   `yaml:"addr"` // HTTP listen address (dev, or behind TLS in prod)
	OpsAddr  string   `yaml:"ops_addr"`
	Database Database `yaml:"database"`
	TLS      TLS      `yaml:"tls"`
	Timezone string   `yaml:"timezone"` // reports' calendar (year/month boundaries)
	Session  Session  `yaml:"session"`
}

type Database struct {
	URL      string `yaml:"url"`
	MaxConns int32  `yaml:"max_conns"`
}

// TLS enables built-in Let's Encrypt (autocert) on :443 with an HTTP→HTTPS redirect on :80.
type TLS struct {
	Domain   string `yaml:"domain"`
	CacheDir string `yaml:"cache_dir"`
	Email    string `yaml:"email"`
}

type Session struct {
	IdleTTL     time.Duration `yaml:"idle_ttl"`
	AbsoluteTTL time.Duration `yaml:"absolute_ttl"`
}

// devDatabaseURL: the local database in ../DataBases; prod sets GB_DATABASE_URL.
const devDatabaseURL = "postgres://gearboxcrm:gearboxcrm@127.0.0.1:5434/gearboxcrm?sslmode=disable" //nolint:gosec // G101: dev-only credentials

func Default() Config {
	return Config{
		Env:      "dev",
		Addr:     "127.0.0.1:8090",
		OpsAddr:  "",
		Database: Database{URL: devDatabaseURL, MaxConns: 5},
		Timezone: "Europe/Moscow",
		Session:  Session{IdleTTL: 7 * 24 * time.Hour, AbsoluteTTL: 30 * 24 * time.Hour},
		TLS:      TLS{CacheDir: "/var/lib/gearboxcrm/acme"},
	}
}

// Load reads path (missing file is fine), then applies env overrides.
func Load(path string) (Config, error) {
	c := Default()
	if b, err := os.ReadFile(path); err == nil {
		if err := yaml.Unmarshal(b, &c); err != nil {
			return c, fmt.Errorf("parse %s: %w", path, err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return c, err
	}
	env := map[string]*string{
		"GB_ENV": &c.Env, "GB_ADDR": &c.Addr, "GB_OPS_ADDR": &c.OpsAddr, "GB_DATABASE_URL": &c.Database.URL,
		"GB_TIMEZONE": &c.Timezone, "GB_TLS_DOMAIN": &c.TLS.Domain, "GB_TLS_CACHE_DIR": &c.TLS.CacheDir,
		"GB_TLS_EMAIL": &c.TLS.Email,
	}
	for k, p := range env {
		if v, ok := os.LookupEnv(k); ok {
			*p = v
		}
	}
	if v, ok := os.LookupEnv("GB_DB_MAX_CONNS"); ok {
		n, err := strconv.ParseInt(v, 10, 32)
		if err != nil {
			return c, fmt.Errorf("GB_DB_MAX_CONNS: %w", err)
		}
		c.Database.MaxConns = int32(n)
	}
	if _, err := time.LoadLocation(c.Timezone); err != nil {
		return c, fmt.Errorf("timezone %q: %w", c.Timezone, err)
	}
	return c, nil
}

func (c Config) Prod() bool { return c.Env == "prod" }

func (c Config) Location() *time.Location {
	loc, _ := time.LoadLocation(c.Timezone) // validated in Load
	return loc
}
