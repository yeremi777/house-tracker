package places_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yeremi777/house-tracker/internal/places"
	"github.com/yeremi777/house-tracker/internal/tracker"
)

type request struct {
	Key, FieldMask string
	Body           map[string]any
}

// fakePlaces answers each request with the next canned response and records what it was asked.
func fakePlaces(t *testing.T, responses ...string) (*httptest.Server, *[]request) {
	t.Helper()
	var seen []request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/places:searchText" {
			t.Errorf("request %s %s, want POST /v1/places:searchText", r.Method, r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		seen = append(seen, request{Key: r.Header.Get("X-Goog-Api-Key"), FieldMask: r.Header.Get("X-Goog-FieldMask"), Body: body})
		w.Write([]byte(responses[len(seen)-1]))
	}))
	t.Cleanup(srv.Close)
	return srv, &seen
}

const firstPage = `{
  "places": [
    {"id": "place-1", "displayName": {"text": "Kost Melati"}, "internationalPhoneNumber": "+62 812-3456-7890",
     "googleMapsUri": "https://maps.google.com/?cid=1", "formattedAddress": "Jl. Tebet Barat IV No.12"},
    {"id": "place-2", "displayName": {"text": "Kost Landline"}, "internationalPhoneNumber": "+62 21 8370 1234"},
    {"id": "place-3", "displayName": {"text": "Kost Tanpa Nomor"}}
  ],
  "nextPageToken": "tok-2"
}`

func TestPageReadsPlacesWithAMobileNumberAsListings(t *testing.T) {
	srv, seen := fakePlaces(t, firstPage)
	src, err := places.New(srv.URL, "secret-key", []places.Query{{HouseType: tracker.Kost, Area: "Tebet"}})
	if err != nil {
		t.Fatal(err)
	}

	items, next, err := src.Page(context.Background(), "", time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	req := (*seen)[0]
	if req.Key != "secret-key" || req.FieldMask != "places.id,places.displayName,places.internationalPhoneNumber,places.googleMapsUri,places.formattedAddress,nextPageToken" {
		t.Errorf("headers = %+v", req)
	}
	if req.Body["textQuery"] != "kost di Tebet, Jakarta" || req.Body["pageSize"] != float64(20) || req.Body["regionCode"] != "ID" {
		t.Errorf("body = %v", req.Body)
	}
	if len(items) != 3 || items[0].ID != "place-1" || items[1].Listing != nil || items[2].Listing != nil {
		t.Fatalf("items = %+v, want place-1 as a listing and the other two without", items)
	}
	l := items[0].Listing
	if l == nil || l.Phone.String() != "+6281234567890" || l.HouseType != tracker.Kost || l.Area != "Tebet" ||
		l.URL != "https://maps.google.com/?cid=1" || l.Note != "Kost Melati · Jl. Tebet Barat IV No.12" || l.Price != 0 {
		t.Errorf("listing = %+v", l)
	}
	if next == "" {
		t.Error("next cursor is empty, want the second page")
	}
}

func TestPageReadsTheFirstPageOfEveryAreaBeforeGoingDeeper(t *testing.T) {
	srv, seen := fakePlaces(t,
		`{"places": [{"id": "tebet-1"}], "nextPageToken": "tok-2"}`,
		`{"places": [{"id": "kalibata-1"}]}`,
		`{"places": [{"id": "tebet-2"}]}`,
	)
	src, err := places.New(srv.URL, "k", []places.Query{{HouseType: tracker.Kost, Area: "Tebet"}, {HouseType: tracker.Kontrakan, Area: "Kalibata"}})
	if err != nil {
		t.Fatal(err)
	}

	var ids []string
	cursor := ""
	for range 4 {
		items, next, err := src.Page(context.Background(), cursor, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range items {
			ids = append(ids, it.ID)
		}
		cursor = next
		if cursor == "" {
			break
		}
	}

	if strings.Join(ids, ",") != "tebet-1,kalibata-1,tebet-2" || cursor != "" {
		t.Errorf("ids = %v, final cursor = %q; want every first page before page 2, and an empty cursor", ids, cursor)
	}
	if got := (*seen)[1].Body; got["textQuery"] != "kontrakan di Kalibata, Jakarta" || got["pageToken"] != nil {
		t.Errorf("second request = %v, want Kalibata's first page", got)
	}
	if got := (*seen)[2].Body; got["textQuery"] != "kost di Tebet, Jakarta" || got["pageToken"] != "tok-2" {
		t.Errorf("third request = %v, want Tebet's second page with its token", got)
	}
}

func TestPageReportsGoogleErrorsWithoutTheKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`{"error": {"code": 403, "message": "Places API (New) has not been used in project 123 before or it is disabled."}}`))
	}))
	defer srv.Close()
	src, err := places.New(srv.URL, "secret-key", []places.Query{{HouseType: tracker.Kost, Area: "Tebet"}})
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = src.Page(context.Background(), "", time.Time{})
	if err == nil || !strings.Contains(err.Error(), "403") || !strings.Contains(err.Error(), "has not been used") || strings.Contains(err.Error(), "secret-key") {
		t.Errorf("error = %v, want the 403 with google's message and no key", err)
	}
}

func TestNewRefusesMissingSettings(t *testing.T) {
	if _, err := places.New("https://places.googleapis.com", "", []places.Query{{HouseType: tracker.Kost, Area: "Tebet"}}); err == nil {
		t.Error("New without a key succeeded")
	}
	if _, err := places.New("https://places.googleapis.com", "k", nil); err == nil {
		t.Error("New without queries succeeded")
	}
	if _, err := places.New("https://places.googleapis.com", "k", []places.Query{{HouseType: tracker.Kost}}); err == nil {
		t.Error("New with an empty area succeeded")
	}
}
