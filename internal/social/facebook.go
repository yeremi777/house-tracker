package social

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

// Facebook reads the newest posts of public groups through the apify/facebook-groups-scraper actor.
type Facebook struct {
	actor         actor
	groups        []string
	postsPerGroup int
}

// NewFacebook reads the public groups at the given URLs.
func NewFacebook(baseURL, token string, groups []string, postsPerGroup int) (*Facebook, error) {
	switch {
	case len(groups) == 0:
		return nil, errors.New("at least one facebook group is required")
	case postsPerGroup < 1:
		return nil, errors.New("posts per facebook group must be at least 1")
	}
	if slices.ContainsFunc(groups, func(g string) bool { return strings.TrimSpace(g) == "" }) {
		return nil, errors.New("facebook group urls must not be empty")
	}
	for i, g := range groups {
		if slices.Contains(groups[i+1:], g) {
			return nil, fmt.Errorf("facebook group %s is listed twice", g)
		}
	}
	a, err := newActor(baseURL, token, "apify~facebook-groups-scraper")
	if err != nil {
		return nil, err
	}
	return &Facebook{actor: a, groups: groups, postsPerGroup: postsPerGroup}, nil
}

func (f *Facebook) Name() string { return "facebook" }

type groupPost struct {
	ID    string `json:"id"`
	URL   string `json:"url"`
	Time  string `json:"time"`
	Text  string `json:"text"`
	Error string `json:"error"`
}

// Page runs the actor for the group named by cursor, asking only for posts newer than since, and returns its newest posts first;
// the first page holds no posts and names the first group, so every group's page is its url.
func (f *Facebook) Page(ctx context.Context, cursor string, since time.Time) ([]tracker.SourceItem, string, error) {
	if cursor == "" {
		return nil, f.groups[0], nil
	}
	index := slices.Index(f.groups, cursor)
	if index < 0 {
		return nil, "", fmt.Errorf("facebook cursor %q is not one of the configured groups", cursor)
	}
	group := f.groups[index]
	posts, err := f.run(ctx, group, since)
	if err != nil {
		return nil, "", err
	}
	slices.SortStableFunc(posts, func(a, b groupPost) int { return postedAt(b).Compare(postedAt(a)) })
	var (
		items    []tracker.SourceItem
		problems []string
	)
	for _, p := range posts {
		if p.Error != "" || p.ID == "" {
			problems = append(problems, cmp.Or(p.Error, "no post id"))
			continue
		}
		items = append(items, tracker.SourceItem{ID: p.ID, Post: &tracker.Post{Text: p.Text, URL: p.URL, PostedAt: postedAt(p)}})
	}
	if len(items) == 0 && len(problems) > 0 {
		return nil, "", fmt.Errorf("facebook group %s returned no posts: %s", group, strings.Join(problems, "; "))
	}
	for _, problem := range problems {
		log.Printf("facebook group %s: skipped an item: %s", group, problem)
	}
	next := ""
	if index+1 < len(f.groups) {
		next = f.groups[index+1]
	}
	return items, next, nil
}

// postedAt reads the post time; an unreadable time is zero and sorts last.
func postedAt(p groupPost) time.Time {
	t, _ := time.Parse(time.RFC3339, p.Time)
	return t
}

func (f *Facebook) run(ctx context.Context, group string, since time.Time) ([]groupPost, error) {
	input := map[string]any{
		"startUrls":    []map[string]string{{"url": group}},
		"resultsLimit": f.postsPerGroup,
		"viewOption":   "CHRONOLOGICAL",
	}
	if !since.IsZero() {
		// The actor reads a partial ISO timestamp as UTC.
		input["onlyPostsNewerThan"] = since.UTC().Format("2006-01-02T15:04:05")
	}
	posts, err := runActor[groupPost](ctx, f.actor, input)
	if err != nil {
		return nil, fmt.Errorf("facebook group %s: %w", group, err)
	}
	return posts, nil
}
