package llm_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yeremi777/house-tracker/internal/llm"
	"github.com/yeremi777/house-tracker/internal/tracker"
)

func reply(content string) string {
	b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": content}}}})
	return string(b)
}

func server(t *testing.T, status int, body string, seen *map[string]any) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer sk-test" {
			t.Errorf("request %s with auth %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		if seen != nil {
			json.NewDecoder(r.Body).Decode(seen)
		}
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func classifier(t *testing.T, srv *httptest.Server) *llm.Classifier {
	t.Helper()
	c, err := llm.New(srv.URL+"/api/v1", "sk-test", "google/gemma-4-31b-it:free")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func posts(t *testing.T) []tracker.PostToClassify {
	t.Helper()
	a, _ := tracker.ParsePhone("081211112222")
	b, _ := tracker.ParsePhone("085733334444")
	return []tracker.PostToClassify{
		{Text: "kontrakan 2 kamar tebet 1,3jt/bln hub pemilik 0857-3333-4444", Phones: []tracker.Phone{a, b}},
		{Text: "kost harian 150rb/hari WA 0812-1111-2222", Phones: []tracker.Phone{a}},
	}
}

func TestClassifyReadsEachPostFromTheModelsJSON(t *testing.T) {
	var seen map[string]any
	srv := server(t, 200, reply("```json\n"+`{"results": [
		{"index": 1, "kind": "offer", "house_type": "kost", "price": 150000, "price_period": "day", "area": null, "owner_phone": "+6281211112222"},
		{"index": 0, "kind": "offer", "house_type": "kontrakan", "price": 1300000, "price_period": "month", "area": "Tebet", "owner_phone": "+6285733334444"}
	]}`+"\n```"), &seen)

	got, err := classifier(t, srv).Classify(context.Background(), posts(t))
	if err != nil {
		t.Fatal(err)
	}

	if seen["model"] != "google/gemma-4-31b-it:free" {
		t.Errorf("model = %v", seen["model"])
	}
	if user := seen["messages"].([]any)[1].(map[string]any)["content"].(string); !strings.Contains(user, "Post 0") || !strings.Contains(user, "+6285733334444") || !strings.Contains(user, "kost harian 150rb/hari") {
		t.Errorf("user message misses the posts or their numbers:\n%s", user)
	}
	monthly := got[0]
	if monthly.Kind != tracker.KindOffer || monthly.HouseType != tracker.Kontrakan || monthly.Price != 1_300_000 ||
		monthly.Area != "Tebet" || monthly.OwnerPhone.String() != "+6285733334444" {
		t.Errorf("post 0 = %+v", monthly)
	}
	if daily := got[1]; daily.Price != 0 || daily.HouseType != tracker.Kost {
		t.Errorf("post 1 = %+v, want a daily price read as unknown", daily)
	}
}

func TestClassifyRefusesAnswersItCannotTrust(t *testing.T) {
	for name, content := range map[string]string{
		"not json":      "Here are the results: offer, seeker",
		"missing index": `{"results": [{"index": 0, "kind": "offer"}]}`,
		"bad kind":      `{"results": [{"index": 0, "kind": "maybe"}, {"index": 1, "kind": "offer"}]}`,
		"index twice":   `{"results": [{"index": 0, "kind": "offer"}, {"index": 0, "kind": "seeker"}]}`,
	} {
		srv := server(t, 200, reply(content), nil)
		if got, err := classifier(t, srv).Classify(context.Background(), posts(t)); err == nil {
			t.Errorf("%s: Classify = %+v, want error", name, got)
		}
	}
}

func TestClassifyReportsRateLimits(t *testing.T) {
	srv := server(t, 429, `{"error": {"message": "Rate limit exceeded: free-models-per-day", "code": 429}}`, nil)

	_, err := classifier(t, srv).Classify(context.Background(), posts(t))

	if err == nil || !strings.Contains(err.Error(), "429") || !strings.Contains(err.Error(), "free-models-per-day") || strings.Contains(err.Error(), "sk-test") {
		t.Errorf("error = %v, want the 429 with its message and no key", err)
	}
}

func TestNewRefusesMissingSettings(t *testing.T) {
	for _, args := range [][3]string{{"", "k", "m"}, {"https://openrouter.ai/api/v1", "", "m"}, {"https://openrouter.ai/api/v1", "k", ""}} {
		if _, err := llm.New(args[0], args[1], args[2]); err == nil {
			t.Errorf("New(%q) succeeded, want error", args)
		}
	}
}

func TestClassifyShowsTheUpstreamReasonBehindAProviderError(t *testing.T) {
	srv := server(t, 429, `{"error": {"message": "Provider returned error", "code": 429, "metadata": {"raw": "google/gemma-4-31b-it:free is temporarily rate-limited upstream."}}}`, nil)

	_, err := classifier(t, srv).Classify(context.Background(), posts(t))

	if err == nil || !strings.Contains(err.Error(), "Provider returned error") || !strings.Contains(err.Error(), "rate-limited upstream") {
		t.Errorf("error = %v, want the provider message and its upstream reason", err)
	}
}

func TestClassifyTurnsYearlyAndHalfYearlyPricesMonthly(t *testing.T) {
	srv := server(t, 200, reply(`{"results": [
		{"index": 0, "kind": "offer", "house_type": "kontrakan", "price": 18000000, "price_period": "year"},
		{"index": 1, "kind": "offer", "house_type": "kontrakan", "price": 9000000, "price_period": "six_months"}
	]}`), nil)

	got, err := classifier(t, srv).Classify(context.Background(), posts(t))
	if err != nil {
		t.Fatal(err)
	}

	if got[0].Price != 1_500_000 || got[1].Price != 1_500_000 {
		t.Errorf("prices = %d and %d, want 1500000 a month for both", got[0].Price, got[1].Price)
	}
}
