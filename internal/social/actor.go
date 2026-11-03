package social

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// actor runs one Apify actor synchronously and returns its dataset items.
type actor struct {
	endpoint string
	token    string
	client   *http.Client
}

func newActor(baseURL, token, id string) (actor, error) {
	if token == "" {
		return actor{}, errors.New("apify token is required")
	}
	return actor{
		endpoint: baseURL + "/v2/acts/" + id + "/run-sync-get-dataset-items",
		token:    token,
		// Apify ends a synchronous run after 300 seconds; the client waits a little longer for that answer.
		client: &http.Client{Timeout: 320 * time.Second},
	}, nil
}

// runActor sends input to a and decodes the dataset items; errors never carry the token.
func runActor[T any](ctx context.Context, a actor, input map[string]any) ([]T, error) {
	body, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.token)
	resp, err := a.client.Do(req)
	if err != nil {
		if urlErr, ok := errors.AsType[*url.Error](err); ok {
			err = urlErr.Err
		}
		return nil, err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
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
		return nil, fmt.Errorf("apify %d %s", resp.StatusCode, failure.Error.Message)
	}
	var items []T
	if err := json.Unmarshal(payload, &items); err != nil {
		return nil, fmt.Errorf("read apify items: %w", err)
	}
	return items, nil
}
