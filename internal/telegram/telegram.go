package telegram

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

// Bot sends alerts to one Telegram chat.
type Bot struct {
	endpoint string
	chatID   string
	client   *http.Client
}

func New(baseURL, token, chatID string) (*Bot, error) {
	if token == "" {
		return nil, errors.New("telegram bot token is required")
	}
	if chatID == "" {
		return nil, errors.New("telegram chat id is required")
	}
	return &Bot{
		endpoint: baseURL + "/bot" + token + "/sendMessage",
		chatID:   chatID,
		client:   &http.Client{Timeout: 15 * time.Second},
	}, nil
}

// Notify sends text as plain text, so names and replies need no escaping.
func (b *Bot) Notify(ctx context.Context, text string) error {
	body, err := json.Marshal(map[string]string{"chat_id": b.chatID, "text": text})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.client.Do(req)
	if err != nil {
		if urlErr, ok := errors.AsType[*url.Error](err); ok {
			err = urlErr.Err
		}
		return fmt.Errorf("telegram sendMessage: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	var failure struct {
		Description string `json:"description"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if json.Unmarshal(raw, &failure) != nil || failure.Description == "" {
		failure.Description = string(raw)
	}
	return fmt.Errorf("telegram sendMessage: %d %s", resp.StatusCode, failure.Description)
}
