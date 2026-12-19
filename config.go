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
	Sender *SenderConfig `json:"sender,omitempty"`
	AI     *AISaved      `json:"ai,omitempty"`
}

func configDir() string {
	if d := firstNonEmpty(os.Getenv("LEADFORGE_CONFIG_DIR"), os.Getenv("MAIL_SCRAPER_CONFIG_DIR")); d != "" {
		if abs, err := filepath.Abs(d); err == nil {
			return abs
		}
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".leadforge")
}

func configPath() string {
	return filepath.Join(configDir(), "config.json")
}

func loadConfig() Config {
	var cfg Config
	paths := []string{configPath()}
	// Migrate transparently from the original product name when the user has
	// not explicitly selected a config directory.
	if os.Getenv("LEADFORGE_CONFIG_DIR") == "" && os.Getenv("MAIL_SCRAPER_CONFIG_DIR") == "" {
		home, _ := os.UserHomeDir()
		paths = append(paths, filepath.Join(home, ".mail-scraper", "config.json"))
	}
	for _, path := range paths {
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if json.Unmarshal(b, &cfg) == nil {
			return cfg
		}
	}
	return Config{}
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
