package places

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

// Query is one Text Search, such as kost in Tebet.
type Query struct {
	HouseType tracker.HouseType
	Area      string
}

// Source reads kost and kontrakan with a WhatsApp-capable number from Google Maps.
type Source struct {
	endpoint string
	apiKey   string
	queries  []Query
	client   *http.Client
}

// fieldMask asks only for what a Listing needs; the phone fields put each call in the Text Search Enterprise SKU.
const fieldMask = "places.id,places.displayName,places.internationalPhoneNumber,places.googleMapsUri,places.formattedAddress,nextPageToken"

func New(baseURL, apiKey string, queries []Query) (*Source, error) {
	if apiKey == "" {
		return nil, errors.New("google places api key is required")
	}
	if len(queries) == 0 {
		return nil, errors.New("at least one google maps query is required")
	}
	for _, q := range queries {
		if q.HouseType == (tracker.HouseType{}) || strings.TrimSpace(q.Area) == "" {
			return nil, fmt.Errorf("google maps query %+v needs a house type and an area", q)
		}
	}
	return &Source{
		endpoint: baseURL + "/v1/places:searchText",
		apiKey:   apiKey,
		queries:  queries,
		client:   &http.Client{Timeout: 20 * time.Second},
	}, nil
}

func (s *Source) Name() string { return "maps" }

// pending is a query page still to read: the query's index and Google's page token ("" for page 1).
type pending struct {
	Query int    `json:"q"`
	Token string `json:"t"`
}

// Page reads the next pending page. Pages go breadth first: page 1 of every query, then page 2 of each, and so on,
// so every area is searched before any area goes deeper. The cursor carries the pages still to read.
func (s *Source) Page(ctx context.Context, cursor string) ([]tracker.SourceItem, string, error) {
	queue, err := s.parseCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	page, rest := queue[0], queue[1:]
	q := s.queries[page.Query]
	resp, err := s.search(ctx, q, page.Token)
	if err != nil {
		return nil, "", err
	}
	items := make([]tracker.SourceItem, 0, len(resp.Places))
	for _, p := range resp.Places {
		items = append(items, tracker.SourceItem{ID: p.ID, Listing: p.listing(q)})
	}
	if resp.NextPageToken != "" {
		rest = append(rest, pending{Query: page.Query, Token: resp.NextPageToken})
	}
	if len(rest) == 0 {
		return items, "", nil
	}
	next, err := json.Marshal(rest)
	if err != nil {
		return nil, "", err
	}
	return items, base64.RawURLEncoding.EncodeToString(next), nil
}

func (s *Source) parseCursor(cursor string) ([]pending, error) {
	if cursor == "" {
		queue := make([]pending, len(s.queries))
		for i := range s.queries {
			queue[i] = pending{Query: i}
		}
		return queue, nil
	}
	var queue []pending
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err == nil {
		err = json.Unmarshal(raw, &queue)
	}
	if err != nil || len(queue) == 0 || slices.ContainsFunc(queue, func(p pending) bool { return p.Query < 0 || p.Query >= len(s.queries) }) {
		return nil, fmt.Errorf("google maps cursor %q is not one this source made", cursor)
	}
	return queue, nil
}

type searchResponse struct {
	Places        []place `json:"places"`
	NextPageToken string  `json:"nextPageToken"`
}

type place struct {
	ID          string `json:"id"`
	DisplayName struct {
		Text string `json:"text"`
	} `json:"displayName"`
	Phone   string `json:"internationalPhoneNumber"`
	MapsURI string `json:"googleMapsUri"`
	Address string `json:"formattedAddress"`
}

// listing is nil when the place has no Indonesian mobile number, since an Opener needs WhatsApp.
func (p place) listing(q Query) *tracker.Listing {
	phone, err := tracker.ParsePhone(p.Phone)
	if err != nil {
		return nil
	}
	var note []string
	for _, part := range []string{p.DisplayName.Text, p.Address} {
		if part != "" {
			note = append(note, part)
		}
	}
	return &tracker.Listing{Phone: phone, HouseType: q.HouseType, Area: q.Area, URL: p.MapsURI, Note: strings.Join(note, " · ")}
}

func (s *Source) search(ctx context.Context, q Query, pageToken string) (searchResponse, error) {
	body := map[string]any{
		"textQuery":    q.HouseType.String() + " di " + q.Area + ", Jakarta",
		"pageSize":     20,
		"languageCode": "id",
		"regionCode":   "ID",
	}
	if pageToken != "" {
		body["pageToken"] = pageToken
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return searchResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(raw))
	if err != nil {
		return searchResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Goog-Api-Key", s.apiKey)
	req.Header.Set("X-Goog-FieldMask", fieldMask)
	resp, err := s.client.Do(req)
	if err != nil {
		if urlErr, ok := errors.AsType[*url.Error](err); ok {
			err = urlErr.Err
		}
		return searchResponse{}, fmt.Errorf("google maps search: %w", err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return searchResponse{}, fmt.Errorf("google maps search: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		var failure struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(payload, &failure) != nil || failure.Error.Message == "" {
			failure.Error.Message = string(payload)
		}
		return searchResponse{}, fmt.Errorf("google maps search: %d %s", resp.StatusCode, failure.Error.Message)
	}
	var out searchResponse
	if err := json.Unmarshal(payload, &out); err != nil {
		return searchResponse{}, fmt.Errorf("google maps search: read response: %w", err)
	}
	return out, nil
}
