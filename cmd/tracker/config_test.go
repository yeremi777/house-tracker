package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"house-tracker/internal/tracker"
)

func TestShippedConfigHoldsTheSpecDefaults(t *testing.T) {
	cfg, err := loadConfig("../../config.json")
	if err != nil {
		t.Fatal(err)
	}

	want := tracker.Policy{
		DailyCap:     20,
		GapMin:       60 * time.Second,
		GapMax:       180 * time.Second,
		TypingMin:    3 * time.Second,
		TypingMax:    6 * time.Second,
		SendFrom:     8,
		SendUntil:    20,
		RemindEvery:  30 * time.Minute,
		RemindFrom:   8,
		RemindUntil:  21,
		PollInterval: 30 * time.Second,
	}
	if cfg.policy() != want {
		t.Errorf("policy = %+v, want %+v", cfg.policy(), want)
	}
	if cfg.Database != "tracker.db" {
		t.Errorf("database = %q, want tracker.db", cfg.Database)
	}
	if cfg.Dashboard.Address != "127.0.0.1:8080" || cfg.Dashboard.Budget != 1_300_000 {
		t.Errorf("dashboard = %+v, want 127.0.0.1:8080 with a 1.3jt budget", cfg.Dashboard)
	}
}

func TestLoadConfigRefusesBadInput(t *testing.T) {
	for name, body := range map[string]string{
		"unknown field":    `{"database": "t.db", "sned": {}}`,
		"bad duration":     `{"database": "t.db", "send": {"gap_min": "a minute"}}`,
		"numeric duration": `{"database": "t.db", "send": {"gap_min": 60}}`,
		"no database":      `{"send": {}}`,
	} {
		path := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadConfig(path); err == nil {
			t.Errorf("%s: loadConfig succeeded, want error", name)
		}
	}
	if _, err := loadConfig(filepath.Join(t.TempDir(), "missing.json")); err == nil || !strings.Contains(err.Error(), "missing.json") {
		t.Errorf("missing file: error = %v, want one naming the file", err)
	}
}
