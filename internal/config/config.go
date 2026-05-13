package config

import (
	"os"
	"path/filepath"
	"strconv"
)

type Config struct {
	BaseDir            string
	DatabasePath       string
	StaticDir          string
	DataDir            string
	Port               int
	DefaultQBURL       string
	DefaultQBUsername  string
	DefaultQBPassword  string
	DefaultRefreshSecs int
	SessionSecret      string
}

func Load() Config {
	baseDir, err := os.Getwd()
	if err != nil {
		baseDir = "."
	}

	port := envInt("FLASK_PORT", 5000)
	refresh := envInt("RSS_REFRESH_INTERVAL", 300)

	return Config{
		BaseDir:            baseDir,
		DatabasePath:       filepath.Join(baseDir, "data", "pt_rss_monitor.db"),
		StaticDir:          filepath.Join(baseDir, "static"),
		DataDir:            filepath.Join(baseDir, "data"),
		Port:               port,
		DefaultQBURL:       envString("QB_URL", "http://127.0.0.1:8080"),
		DefaultQBUsername:  envString("QB_USERNAME", "admin"),
		DefaultQBPassword:  envString("QB_PASSWORD", "adminadmin"),
		DefaultRefreshSecs: refresh,
		SessionSecret:      envString("SESSION_SECRET", ""),
	}
}

func (c Config) ListenAddr() string {
	return ":" + strconv.Itoa(c.Port)
}

func envString(key, fallback string) string {
	val := os.Getenv(key)
	if val == "" {
		return fallback
	}
	return val
}

func envInt(key string, fallback int) int {
	val := os.Getenv(key)
	if val == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(val)
	if err != nil {
		return fallback
	}
	return parsed
}
