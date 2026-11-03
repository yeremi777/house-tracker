package telegram_test

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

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

func TestListenAnswersOnlyTheOperatorsChat(t *testing.T) {
	var (
		menus   = make(chan map[string]any, 1)
		offsets = make(chan float64, 4)
		replies = make(chan map[string]any, 4)
		polls   int
	)
	updates := `{"ok": true, "result": [
		{"update_id": 10, "message": {"chat": {"id": 987654}, "text": "/waiting"}},
		{"update_id": 11, "message": {"chat": {"id": 555}, "text": "/inbox"}}
	]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/bot123:abc/setMyCommands":
			menus <- body
		case "/bot123:abc/getUpdates":
			offsets <- body["offset"].(float64)
			polls++
			if polls > 1 {
				<-r.Context().Done()
				return
			}
			w.Write([]byte(updates))
			return
		case "/bot123:abc/sendMessage":
			replies <- body
		}
		w.Write([]byte(`{"ok": true, "result": {}}`))
	}))
	defer srv.Close()
	bot, err := telegram.New(srv.URL, "123:abc", "987654")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- bot.Listen(ctx, []telegram.Command{{Name: "waiting", Description: "Owners waiting"}}, func(_ context.Context, text string) telegram.Reply {
			return telegram.Reply{Text: "answer to " + text}
		}, func(context.Context, string) telegram.Reply { return telegram.Reply{} })
	}()
	next := func(what string, ch <-chan float64) float64 {
		select {
		case v := <-ch:
			return v
		case <-time.After(3 * time.Second):
			t.Fatalf("no %s", what)
			return 0
		}
	}

	first, second := next("first poll", offsets), next("second poll", offsets)
	cancel()
	if err := <-done; err != nil {
		t.Errorf("Listen returned %v after cancel, want nil", err)
	}

	if first != 0 || second != 12 {
		t.Errorf("offsets = %v then %v, want 0 then 12 past both updates", first, second)
	}
	if reply := <-replies; reply["chat_id"] != "987654" || reply["text"] != "answer to /waiting" {
		t.Errorf("reply = %v, want the answer to /waiting in the operator's chat", reply)
	}
	select {
	case extra := <-replies:
		t.Errorf("answered another chat too: %v", extra)
	default:
	}
	menu := <-menus
	commands, _ := menu["commands"].([]any)
	if len(commands) != 1 || commands[0].(map[string]any)["command"] != "waiting" {
		t.Errorf("menu = %v, want the waiting command", menu)
	}
}

func TestListenSendsButtonsAndRewritesTheMessageWhenOneIsTapped(t *testing.T) {
	calls := make(chan struct {
		method string
		body   map[string]any
	}, 10)
	var polls int
	updates := `{"ok": true, "result": [
		{"update_id": 20, "message": {"chat": {"id": 987654}, "text": "/curation"}},
		{"update_id": 21, "callback_query": {"id": "cb-other", "data": "curate", "message": {"message_id": 7, "chat": {"id": 555}}}},
		{"update_id": 22, "callback_query": {"id": "cb-same", "data": "switch:facebook:on", "message": {"message_id": 42, "chat": {"id": 987654}}}},
		{"update_id": 23, "callback_query": {"id": "cb-new", "data": "curate", "message": {"message_id": 42, "chat": {"id": 987654}}}}
	]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		method := strings.TrimPrefix(r.URL.Path, "/bot123:abc/")
		switch method {
		case "getUpdates":
			polls++
			if polls > 1 {
				<-r.Context().Done()
				return
			}
			w.Write([]byte(updates))
			return
		case "setMyCommands":
		default:
			calls <- struct {
				method string
				body   map[string]any
			}{method, body}
		}
		if method == "editMessageText" && body["text"] == "unchanged" {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"ok": false, "description": "Bad Request: message is not modified: specified new message content and reply markup are exactly the same"}`))
			return
		}
		w.Write([]byte(`{"ok": true, "result": {}}`))
	}))
	defer srv.Close()
	bot, err := telegram.New(srv.URL, "123:abc", "987654")
	if err != nil {
		t.Fatal(err)
	}
	var logged strings.Builder
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	buttons := [][]telegram.Button{{{Text: "Facebook: turn on", Data: "switch:facebook:on"}}, {{Text: "Curate now", Data: "curate"}}}
	var pressed []string
	go bot.Listen(ctx, nil, func(context.Context, string) telegram.Reply {
		return telegram.Reply{Text: "Curation sources", Buttons: buttons}
	}, func(_ context.Context, data string) telegram.Reply {
		pressed = append(pressed, data)
		if data == "switch:facebook:on" {
			return telegram.Reply{Text: "unchanged", Buttons: buttons}
		}
		return telegram.Reply{Text: "Curation started", Buttons: buttons}
	})
	var got []string
	var bodies []map[string]any
	for len(got) < 5 {
		select {
		case c := <-calls:
			got = append(got, c.method)
			bodies = append(bodies, c.body)
		case <-time.After(3 * time.Second):
			t.Fatalf("calls = %v, want a reply, two rewrites, and two acknowledgements", got)
		}
	}

	want := []string{"sendMessage", "editMessageText", "answerCallbackQuery", "editMessageText", "answerCallbackQuery"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("calls = %v, want %v and nothing for the other chat", got, want)
	}
	keyboard, _ := bodies[0]["reply_markup"].(map[string]any)["inline_keyboard"].([]any)
	if len(keyboard) != 2 || keyboard[1].([]any)[0].(map[string]any)["callback_data"] != "curate" {
		t.Errorf("reply markup = %v, want two rows ending with Curate now", bodies[0]["reply_markup"])
	}
	if edit := bodies[3]; edit["chat_id"] != "987654" || edit["message_id"] != float64(42) || edit["text"] != "Curation started" || edit["reply_markup"] == nil {
		t.Errorf("rewrite = %v, want message 42 rewritten with its buttons", edit)
	}
	if bodies[2]["callback_query_id"] != "cb-same" || bodies[4]["callback_query_id"] != "cb-new" {
		t.Errorf("acknowledgements = %v then %v, want cb-same then cb-new", bodies[2], bodies[4])
	}
	cancel()
	if strings.Contains(logged.String(), "rewrite a telegram message") {
		t.Errorf("an unchanged rewrite was logged as a failure:\n%s", logged.String())
	}
	if strings.Join(pressed, ",") != "switch:facebook:on,curate" {
		t.Errorf("pressed = %v, want only the operator's taps", pressed)
	}
}
