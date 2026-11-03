package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"house-tracker/internal/tracker"
)

type config struct {
	Database string `json:"database"`
	Send     struct {
		DailyCap     int      `json:"daily_cap"`
		GapMin       duration `json:"gap_min"`
		GapMax       duration `json:"gap_max"`
		TypingMin    duration `json:"typing_min"`
		TypingMax    duration `json:"typing_max"`
		FromHour     int      `json:"from_hour"`
		UntilHour    int      `json:"until_hour"`
		PollInterval duration `json:"poll_interval"`
	} `json:"send"`
	Remind struct {
		Every     duration `json:"every"`
		FromHour  int      `json:"from_hour"`
		UntilHour int      `json:"until_hour"`
	} `json:"remind"`
	Dashboard struct {
		Address string `json:"address"`
		Budget  int64  `json:"budget"`
	} `json:"dashboard"`
	Curation struct {
		Areas      []string       `json:"areas"`
		HouseTypes []string       `json:"house_types"`
		Limits     map[string]int `json:"limits"`
	} `json:"curation"`
	Facebook struct {
		Groups []struct {
			URL       string `json:"url"`
			HouseType string `json:"house_type"`
		} `json:"groups"`
		PostsPerGroup int `json:"posts_per_group"`
	} `json:"facebook"`
	Threads struct {
		Keywords []struct {
			Keyword   string `json:"keyword"`
			HouseType string `json:"house_type"`
		} `json:"keywords"`
		PostsPerKeyword int `json:"posts_per_keyword"`
	} `json:"threads"`
	LLM struct {
		BaseURL string `json:"base_url"`
		Model   string `json:"model"`
	} `json:"llm"`
}

// sourceNames are the Source names a limit can name.
var sourceNames = []string{"maps", "fb", "threads"}

// parseLimits applies a --limit value such as "maps=20" over the configured limits.
func parseLimits(flagValue string, configured map[string]int) (map[string]int, error) {
	limits := maps.Clone(configured)
	if flagValue == "" {
		return limits, nil
	}
	for part := range strings.SplitSeq(flagValue, ",") {
		name, rawLimit, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok || !slices.Contains(sourceNames, name) {
			return nil, fmt.Errorf("--limit %q: use source=count with a source from %v", part, sourceNames)
		}
		limit, err := strconv.Atoi(rawLimit)
		if err != nil || limit < 1 {
			return nil, fmt.Errorf("--limit %q: count must be a positive number", part)
		}
		limits[name] = limit
	}
	return limits, nil
}

type duration time.Duration

func (d *duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("duration must be a string like \"90s\": %w", err)
	}
	parsed, err := time.ParseDuration(s)
	if err != nil {
		return err
	}
	*d = duration(parsed)
	return nil
}

// loadConfig reads the non-secret settings; the tracker validates the policy values when it builds the Runner.
func loadConfig(path string) (config, error) {
	f, err := os.Open(path)
	if err != nil {
		return config{}, err
	}
	defer f.Close()
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	var c config
	if err := dec.Decode(&c); err != nil {
		return config{}, fmt.Errorf("read %s: %w", path, err)
	}
	if c.Database == "" {
		return config{}, errors.New(path + ": database is required")
	}
	return c, nil
}

func (c config) policy() tracker.Policy {
	return tracker.Policy{
		DailyCap:     c.Send.DailyCap,
		GapMin:       time.Duration(c.Send.GapMin),
		GapMax:       time.Duration(c.Send.GapMax),
		TypingMin:    time.Duration(c.Send.TypingMin),
		TypingMax:    time.Duration(c.Send.TypingMax),
		SendFrom:     c.Send.FromHour,
		SendUntil:    c.Send.UntilHour,
		RemindEvery:  time.Duration(c.Remind.Every),
		RemindFrom:   c.Remind.FromHour,
		RemindUntil:  c.Remind.UntilHour,
		PollInterval: time.Duration(c.Send.PollInterval),
	}
}
