package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yeremi777/house-tracker/internal/tracker"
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
	if !slices.Equal(cfg.Dashboard.Addresses, []string{"127.0.0.1:8080", "10.10.0.39:8080"}) || cfg.Dashboard.Budget != 1_300_000 {
		t.Errorf("dashboard = %+v, want 127.0.0.1:8080 and 10.10.0.39:8080 with a 1.3jt budget", cfg.Dashboard)
	}
}

func TestLoadConfigRefusesBadInput(t *testing.T) {
	for name, body := range map[string]string{
		"unknown field":    `{"database": "t.db", "sned": {}}`,
		"bad duration":     `{"database": "t.db", "send": {"gap_min": "a minute"}}`,
		"numeric duration": `{"database": "t.db", "send": {"gap_min": 60}}`,
		"no database":      `{"send": {}}`,
		"no max age":       `{"database": "t.db"}`,
		"zero max age":     `{"database": "t.db", "curation": {"max_age": "0s"}}`,
		"negative max age": `{"database": "t.db", "curation": {"max_age": "-1h"}}`,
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

func TestShippedConfigCuratesPostsUpToThreeDaysOld(t *testing.T) {
	cfg, err := loadConfig("../../config.json")
	if err != nil {
		t.Fatal(err)
	}
	if got := time.Duration(cfg.Curation.MaxAge); got != 72*time.Hour {
		t.Errorf("curation max age = %v, want 72h", got)
	}
}

func TestShippedConfigCuratesKostOnGoogleMaps(t *testing.T) {
	cfg, err := loadConfig("../../config.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Maps.Areas) == 0 || len(cfg.Maps.HouseTypes) != 1 || cfg.Maps.HouseTypes[0] != "kost" || cfg.Curation.Limits["maps"] != 20 {
		t.Errorf("maps = %+v with limits %v, want areas, kost only, and a maps limit of 20", cfg.Maps, cfg.Curation.Limits)
	}
}

func TestParseLimitsOverridesTheConfigPerSource(t *testing.T) {
	got, err := parseLimits("maps=5", map[string]int{"maps": 20})
	if err != nil || got["maps"] != 5 {
		t.Errorf("parseLimits(maps=5) = %v, %v; want maps 5", got, err)
	}
	if got, err := parseLimits("", map[string]int{"maps": 20}); err != nil || got["maps"] != 20 {
		t.Errorf("parseLimits(\"\") = %v, %v; want the config's 20", got, err)
	}
	for _, bad := range []string{"maps", "maps=0", "maps=-1", "maps=x", "mamikos=10"} {
		if _, err := parseLimits(bad, map[string]int{"maps": 20}); err == nil {
			t.Errorf("parseLimits(%q) succeeded, want error", bad)
		}
	}
}

func TestShippedConfigReadsFacebookThroughAFreeModel(t *testing.T) {
	cfg, err := loadConfig("../../config.json")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Curation.Limits["facebook"] != 30 || cfg.Facebook.PostsPerGroup != 10 || len(cfg.Facebook.Groups) != 3 {
		t.Errorf("facebook = %+v with limit %d, want 3 groups at 10 posts each and a limit of 30", cfg.Facebook, cfg.Curation.Limits["facebook"])
	}
	if cfg.LLM.BaseURL != "https://openrouter.ai/api/v1" || !strings.HasSuffix(cfg.LLM.Model, ":free") {
		t.Errorf("llm = %+v, want openrouter with a free model", cfg.LLM)
	}
	if got, err := parseLimits("facebook=10,maps=3", cfg.Curation.Limits); err != nil || got["facebook"] != 10 || got["maps"] != 3 {
		t.Errorf("parseLimits(facebook=10,maps=3) = %v, %v", got, err)
	}
	if _, err := parseLimits("fb=10", cfg.Curation.Limits); err == nil {
		t.Error("parseLimits(fb=10) succeeded, want the source named facebook")
	}
}

func TestShippedConfigSearchesThreadsForKost(t *testing.T) {
	cfg, err := loadConfig("../../config.json")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Threads.Keywords, []string{"kost jakarta selatan", "kost jakarta"}) || cfg.Threads.PostsPerKeyword != 10 || cfg.Curation.Limits["threads"] != 30 {
		t.Errorf("threads = %+v with limit %d, want the two kost keywords, 10 posts per keyword and a limit of 30", cfg.Threads, cfg.Curation.Limits["threads"])
	}
	if got, err := parseLimits("threads=5", cfg.Curation.Limits); err != nil || got["threads"] != 5 {
		t.Errorf("parseLimits(threads=5) = %v, %v", got, err)
	}
}
