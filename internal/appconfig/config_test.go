package appconfig

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadCreatesLocalConfiguration(t *testing.T) {
	root := t.TempDir()
	t.Setenv("APPDATA", root)

	config, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if config.DatabaseFile != filepath.Join(config.DataDirectory, "mga-omr.db") {
		t.Fatalf("unexpected database path: %s", config.DatabaseFile)
	}
	if _, err := os.Stat(filepath.Join(config.DataDirectory, "config.json")); err != nil {
		t.Fatalf("config file was not created: %v", err)
	}
	if info, err := os.Stat(config.ScanDirectory); err != nil || !info.IsDir() {
		t.Fatalf("scan directory was not created: info=%v error=%v", info, err)
	}
}
