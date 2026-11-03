package telegram_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yeremi777/house-tracker/internal/telegram"
)

func TestNotifySendsThePlainTextToTheChat(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Error(err)
		}
		w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer srv.Close()
	bot, err := telegram.New(srv.URL, "123:abc", "987654")
	if err != nil {
		t.Fatal(err)
	}

	if err := bot.Notify(context.Background(), "Bu Sari replied:\n<iya> & ok"); err != nil {
		t.Fatal(err)
	}

	if gotPath != "/bot123:abc/sendMessage" {
		t.Errorf("path = %q, want /bot123:abc/sendMessage", gotPath)
	}
	if gotBody["chat_id"] != "987654" || gotBody["text"] != "Bu Sari replied:\n<iya> & ok" || gotBody["parse_mode"] != nil {
		t.Errorf("body = %v, want chat 987654, the exact text, and no parse mode", gotBody)
	}
}

func TestNotifyReportsTelegramErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"ok":false,"description":"Bad Request: chat not found"}`))
	}))
	defer srv.Close()
	bot, err := telegram.New(srv.URL, "123:abc", "1")
	if err != nil {
		t.Fatal(err)
	}

	err = bot.Notify(context.Background(), "hi")
	if err == nil || err.Error() != "telegram sendMessage: 400 Bad Request: chat not found" {
		t.Errorf("error = %v, want the telegram description", err)
	}
}

func TestNewRefusesMissingCredentials(t *testing.T) {
	if _, err := telegram.New("https://api.telegram.org", "", "1"); err == nil {
		t.Error("New without token succeeded")
	}
	if _, err := telegram.New("https://api.telegram.org", "123:abc", ""); err == nil {
		t.Error("New without chat id succeeded")
	}
}

func TestNotifyKeepsTheTokenOutOfNetworkErrors(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	bot, err := telegram.New(srv.URL, "123:secret-token", "1")
	if err != nil {
		t.Fatal(err)
	}

	err = bot.Notify(context.Background(), "hi")
	if err == nil || strings.Contains(err.Error(), "secret-token") {
		t.Errorf("error = %v, want a network error without the token", err)
	}
}
