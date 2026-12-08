package appconfig

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

const directoryName = "MGA/OMRScanner"

type Config struct {
	DataDirectory string `json:"dataDirectory"`
	DatabaseFile  string `json:"databaseFile"`
	ScanDirectory string `json:"scanDirectory"`
}

func Load() (Config, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return Config{}, fmt.Errorf("find application data directory: %w", err)
	}
	dataDir := filepath.Join(root, directoryName)
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return Config{}, fmt.Errorf("create application data directory: %w", err)
	}

	configPath := filepath.Join(dataDir, "config.json")
	config := Config{
		DataDirectory: dataDir,
		DatabaseFile:  filepath.Join(dataDir, "mga-omr.db"),
		ScanDirectory: filepath.Join(dataDir, "scans"),
	}
	if data, err := os.ReadFile(configPath); err == nil {
		if err := json.Unmarshal(data, &config); err != nil {
			return Config{}, fmt.Errorf("parse application config: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return Config{}, fmt.Errorf("read application config: %w", err)
	} else {
		data, err := json.MarshalIndent(config, "", "  ")
		if err != nil {
			return Config{}, fmt.Errorf("encode application config: %w", err)
		}
		if err := os.WriteFile(configPath, data, 0o600); err != nil {
			return Config{}, fmt.Errorf("write application config: %w", err)
		}
	}
	if err := os.MkdirAll(config.ScanDirectory, 0o700); err != nil {
		return Config{}, fmt.Errorf("create scan directory: %w", err)
	}
	return config, nil
}
