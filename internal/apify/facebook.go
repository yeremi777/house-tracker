package apify

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"house-tracker/internal/tracker"
)

// Group is one public Facebook group and the house type its posts are about.
type Group struct {
	URL       string
	HouseType tracker.HouseType
}

// Facebook reads the newest posts of public groups through the apify/facebook-groups-scraper actor.
type Facebook struct {
	endpoint      string
	token         string
	groups        []Group
	postsPerGroup int
	client        *http.Client
}

func NewFacebook(baseURL, token string, groups []Group, postsPerGroup int) (*Facebook, error) {
	switch {
	case token == "":
		return nil, errors.New("apify token is required")
	case len(groups) == 0:
		return nil, errors.New("at least one facebook group is required")
	case postsPerGroup < 1:
		return nil, errors.New("posts per facebook group must be at least 1")
	}
	for _, g := range groups {
		if strings.TrimSpace(g.URL) == "" || g.HouseType == (tracker.HouseType{}) {
			return nil, fmt.Errorf("facebook group %+v needs a url and a house type", g)
		}
	}
	return &Facebook{
		endpoint:      baseURL + "/v2/acts/apify~facebook-groups-scraper/run-sync-get-dataset-items",
		token:         token,
		groups:        groups,
		postsPerGroup: postsPerGroup,
		// Apify ends a synchronous run after 300 seconds; the client waits a little longer for that answer.
		client: &http.Client{Timeout: 320 * time.Second},
	}, nil
}

func (f *Facebook) Name() string { return "fb" }

type groupPost struct {
	ID    string `json:"id"`
	URL   string `json:"url"`
	Time  string `json:"time"`
	Text  string `json:"text"`
	Error string `json:"error"`
}

// Page runs the actor for one group, the group at index cursor, and returns its newest posts first.
func (f *Facebook) Page(ctx context.Context, cursor string) ([]tracker.SourceItem, string, error) {
	index := 0
	if cursor != "" {
		var err error
		if index, err = strconv.Atoi(cursor); err != nil || index < 0 || index >= len(f.groups) {
			return nil, "", fmt.Errorf("facebook cursor %q is not one this source made", cursor)
		}
	}
	group := f.groups[index]
	posts, err := f.run(ctx, group)
	if err != nil {
		return nil, "", err
	}
	slices.SortStableFunc(posts, func(a, b groupPost) int { return postedAt(b).Compare(postedAt(a)) })
	var items []tracker.SourceItem
	for _, p := range posts {
		if p.Error != "" || p.ID == "" {
			log.Printf("fb group %s: skipped an item: %s", group.URL, cmp.Or(p.Error, "no post id"))
			continue
		}
		items = append(items, tracker.SourceItem{ID: p.ID, Post: &tracker.Post{Text: p.Text, URL: p.URL, HouseType: group.HouseType}})
	}
	next := ""
	if index+1 < len(f.groups) {
		next = strconv.Itoa(index + 1)
	}
	return items, next, nil
}

// postedAt reads the post time; an unreadable time sorts last instead of failing the page.
func postedAt(p groupPost) time.Time {
	t, _ := time.Parse(time.RFC3339, p.Time)
	return t
}

func (f *Facebook) run(ctx context.Context, group Group) ([]groupPost, error) {
	body, err := json.Marshal(map[string]any{
		"startUrls":    []map[string]string{{"url": group.URL}},
		"resultsLimit": f.postsPerGroup,
		"viewOption":   "CHRONOLOGICAL",
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.token)
	resp, err := f.client.Do(req)
	if err != nil {
		if urlErr, ok := errors.AsType[*url.Error](err); ok {
			err = urlErr.Err
		}
		return nil, fmt.Errorf("fb group %s: %w", group.URL, err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, fmt.Errorf("fb group %s: %w", group.URL, err)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		var failure struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(payload, &failure) != nil || failure.Error.Message == "" {
			failure.Error.Message = string(payload)
		}
		return nil, fmt.Errorf("fb group %s: apify %d %s", group.URL, resp.StatusCode, failure.Error.Message)
	}
	var posts []groupPost
	if err := json.Unmarshal(payload, &posts); err != nil {
		return nil, fmt.Errorf("fb group %s: read apify items: %w", group.URL, err)
	}
	return posts, nil
}
