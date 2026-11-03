package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Bot sends alerts to one Telegram chat and answers commands from that chat only.
type Bot struct {
	api    string
	chatID string
	client *http.Client
	poller *http.Client
}

// pollSeconds is how long Telegram holds a getUpdates request open while no message arrives.
const pollSeconds = 25

func New(baseURL, token, chatID string) (*Bot, error) {
	if token == "" {
		return nil, errors.New("telegram bot token is required")
	}
	if chatID == "" {
		return nil, errors.New("telegram chat id is required")
	}
	return &Bot{
		api:    baseURL + "/bot" + token + "/",
		chatID: chatID,
		client: &http.Client{Timeout: 15 * time.Second},
		poller: &http.Client{Timeout: (pollSeconds + 15) * time.Second},
	}, nil
}

// Notify sends text as plain text, so names and replies need no escaping.
func (b *Bot) Notify(ctx context.Context, text string) error {
	_, err := b.call(ctx, b.client, "sendMessage", map[string]any{"chat_id": b.chatID, "text": text})
	return err
}

// Button is one inline button under a reply; Data comes back to the press handler when the operator taps it.
type Button struct {
	Text, Data string
}

// Reply is a message to the operator with optional rows of inline buttons.
type Reply struct {
	Text    string
	Buttons [][]Button
}

// Command is one entry of the bot's command menu.
type Command struct {
	Name, Description string
}

type chat struct {
	ID int64 `json:"id"`
}

type update struct {
	UpdateID int64 `json:"update_id"`
	Message  *struct {
		Chat chat   `json:"chat"`
		Text string `json:"text"`
	} `json:"message"`
	CallbackQuery *struct {
		ID      string `json:"id"`
		Data    string `json:"data"`
		Message *struct {
			MessageID int64 `json:"message_id"`
			Chat      chat  `json:"chat"`
		} `json:"message"`
	} `json:"callback_query"`
}

// Listen sets the command menu, answers the operator's messages, and rewrites a message when one of its buttons is tapped,
// until ctx ends; other chats are ignored.
func (b *Bot) Listen(ctx context.Context, menu []Command, answer func(ctx context.Context, text string) Reply, press func(ctx context.Context, data string) Reply) error {
	commands := make([]map[string]string, len(menu))
	for i, c := range menu {
		commands[i] = map[string]string{"command": c.Name, "description": c.Description}
	}
	if _, err := b.call(ctx, b.client, "setMyCommands", map[string]any{"commands": commands}); err != nil && ctx.Err() == nil {
		log.Printf("set the telegram command menu: %v", err)
	}
	var offset int64
	for ctx.Err() == nil {
		payload, err := b.call(ctx, b.poller, "getUpdates", map[string]any{"offset": offset, "timeout": pollSeconds, "allowed_updates": []string{"message", "callback_query"}})
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			log.Printf("read telegram commands: %v", err)
			select {
			case <-ctx.Done():
			case <-time.After(5 * time.Second):
			}
			continue
		}
		var got struct {
			Result []update `json:"result"`
		}
		if err := json.Unmarshal(payload, &got); err != nil {
			log.Printf("read telegram commands: %v", err)
			continue
		}
		for _, u := range got.Result {
			offset = u.UpdateID + 1
			switch {
			case u.Message != nil && b.isOperator(u.Message.Chat):
				if err := b.send(ctx, answer(ctx, u.Message.Text)); err != nil {
					log.Printf("answer telegram command: %v", err)
				}
			case u.CallbackQuery != nil && u.CallbackQuery.Message != nil && b.isOperator(u.CallbackQuery.Message.Chat):
				b.rewrite(ctx, u.CallbackQuery.Message.MessageID, press(ctx, u.CallbackQuery.Data))
				if _, err := b.call(ctx, b.client, "answerCallbackQuery", map[string]any{"callback_query_id": u.CallbackQuery.ID}); err != nil {
					log.Printf("acknowledge a telegram button: %v", err)
				}
			}
		}
	}
	return nil
}

func (b *Bot) isOperator(c chat) bool {
	return strconv.FormatInt(c.ID, 10) == b.chatID
}

// send posts a reply with its buttons as plain text.
func (b *Bot) send(ctx context.Context, r Reply) error {
	body := map[string]any{"chat_id": b.chatID, "text": r.Text}
	if len(r.Buttons) > 0 {
		body["reply_markup"] = keyboard(r.Buttons)
	}
	_, err := b.call(ctx, b.client, "sendMessage", body)
	return err
}

// rewrite replaces the text and buttons of a message the bot sent.
func (b *Bot) rewrite(ctx context.Context, messageID int64, r Reply) {
	_, err := b.call(ctx, b.client, "editMessageText", map[string]any{
		"chat_id": b.chatID, "message_id": messageID, "text": r.Text, "reply_markup": keyboard(r.Buttons),
	})
	// Telegram refuses an edit that changes nothing; the message already shows the reply.
	if err != nil && !strings.Contains(err.Error(), "message is not modified") {
		log.Printf("rewrite a telegram message: %v", err)
	}
}

func keyboard(rows [][]Button) map[string]any {
	keys := make([][]map[string]string, len(rows))
	for i, row := range rows {
		for _, button := range row {
			keys[i] = append(keys[i], map[string]string{"text": button.Text, "callback_data": button.Data})
		}
	}
	return map[string]any{"inline_keyboard": keys}
}

// call posts body to a Bot API method; errors never carry the token.
func (b *Bot) call(ctx context.Context, client *http.Client, method string, body map[string]any) ([]byte, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.api+method, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		if urlErr, ok := errors.AsType[*url.Error](err); ok {
			err = urlErr.Err
		}
		return nil, fmt.Errorf("telegram %s: %w", method, err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("telegram %s: %w", method, err)
	}
	if resp.StatusCode == http.StatusOK {
		return payload, nil
	}
	var failure struct {
		Description string `json:"description"`
	}
	if json.Unmarshal(payload, &failure) != nil || failure.Description == "" {
		failure.Description = string(payload)
	}
	return nil, fmt.Errorf("telegram %s: %d %s", method, resp.StatusCode, failure.Description)
}
