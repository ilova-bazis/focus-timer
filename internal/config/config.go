package config

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/pelletier/go-toml/v2"
)

type Config struct {
	FocusMinutes         int    `toml:"focus_minutes"`
	BreakMinutes         int    `toml:"break_minutes"`
	SnoozeMinutes        int    `toml:"snooze_minutes"`
	NotificationsEnabled bool   `toml:"notifications_enabled"`
	SoundEnabled         bool   `toml:"sound_enabled"`
	SoundPath            string `toml:"sound_path"`
	ExerciseMode         string `toml:"exercise_mode"`
	AIProvider           string `toml:"ai_provider"`
	GeminiAPIKey         string `toml:"gemini_api_key"`
	GeminiModel          string `toml:"gemini_model"`
	OllamaURL            string `toml:"ollama_url"`
	OllamaModel          string `toml:"ollama_model"`
}

func Default() Config {
	return Config{
		FocusMinutes:         30,
		BreakMinutes:         5,
		SnoozeMinutes:        3,
		NotificationsEnabled: true,
		SoundEnabled:         true,
		SoundPath:            "",
		ExerciseMode:         "sequential",
		AIProvider:           "gemini",
		GeminiAPIKey:         "",
		GeminiModel:          "gemini-2.5-flash-lite",
		OllamaURL:            "http://127.0.0.1:11434",
		OllamaModel:          "gpt-oss:20b",
	}
}

func Load() (Config, error) {
	path, err := Path()
	if err != nil {
		return Config{}, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			cfg := Default()
			if err := Save(cfg); err != nil {
				return cfg, err
			}
			return cfg, nil
		}
		return Config{}, err
	}

	cfg := Default()
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return Config{}, err
	}

	if cfg.FocusMinutes <= 0 {
		cfg.FocusMinutes = Default().FocusMinutes
	}
	if cfg.BreakMinutes <= 0 {
		cfg.BreakMinutes = Default().BreakMinutes
	}
	if cfg.SnoozeMinutes <= 0 {
		cfg.SnoozeMinutes = Default().SnoozeMinutes
	}
	if cfg.ExerciseMode == "" {
		cfg.ExerciseMode = Default().ExerciseMode
	}
	if cfg.AIProvider == "" {
		cfg.AIProvider = Default().AIProvider
	}
	if cfg.GeminiModel == "" {
		cfg.GeminiModel = Default().GeminiModel
	}
	if cfg.OllamaURL == "" {
		cfg.OllamaURL = Default().OllamaURL
	}
	if cfg.OllamaModel == "" {
		cfg.OllamaModel = Default().OllamaModel
	}

	return cfg, nil
}

func Save(cfg Config) error {
	path, err := Path()
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	data, err := toml.Marshal(cfg)
	if err != nil {
		return err
	}

	return os.WriteFile(path, data, 0o644)
}

func Path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(dir, "focus-timer", "config.toml"), nil
}
