package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type AISaved struct {
	Provider string `json:"provider"`
	Key      string `json:"apiKey"`
	Base     string `json:"baseUrl"`
	Model    string `json:"model"`
}

type Config struct {
	AI *AISaved `json:"ai,omitempty"`
}

func configDir() string {
	if d := os.Getenv("MAIL_SCRAPER_CONFIG_DIR"); d != "" {
		if abs, err := filepath.Abs(d); err == nil {
			return abs
		}
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".mail-scraper")
}

func configPath() string {
	return filepath.Join(configDir(), "config.json")
}

func loadConfig() Config {
	var cfg Config
	b, err := os.ReadFile(configPath())
	if err != nil {
		return cfg
	}
	if json.Unmarshal(b, &cfg) != nil {
		return Config{}
	}
	return cfg
}

func saveConfig(cfg Config) error {
	if err := os.MkdirAll(configDir(), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(configPath(), append(b, '\n'), 0o600)
}

func maskKey(k string) string {
	r := []rune(k)
	if len(r) == 0 {
		return ""
	}
	if len(r) <= 8 {
		return "••••"
	}
	return string(r[:4]) + "…" + string(r[len(r)-4:])
}
