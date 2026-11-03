package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

// Classifier reads kost and kontrakan posts through any OpenAI-compatible chat completions endpoint.
type Classifier struct {
	endpoint string
	apiKey   string
	model    string
	client   *http.Client
}

func New(baseURL, apiKey, model string) (*Classifier, error) {
	switch {
	case baseURL == "":
		return nil, errors.New("llm base url is required")
	case apiKey == "":
		return nil, errors.New("llm api key is required")
	case model == "":
		return nil, errors.New("llm model is required")
	}
	return &Classifier{
		endpoint: strings.TrimSuffix(baseURL, "/") + "/chat/completions",
		apiKey:   apiKey,
		model:    model,
		client:   &http.Client{Timeout: 3 * time.Minute},
	}, nil
}

const instructions = `You classify Indonesian social media posts about rentals in Jakarta.
For each post decide "kind": "offer" when someone rents out a kost or kontrakan, "seeker" when someone is looking for one, "other" for anything else.
Apartments, hotels, guest houses, and rooms rented by the hour or the night are "other", never "offer".
"house_type" is "kost" for a rented room, "kontrakan" for a rented whole house, null when unclear.
Read the price in rupiah: "1,3jt", "1.3 juta", "1300rb", and "1.300.000" all mean 1300000; "sejutaan" means 1000000.
"price" is the monthly price as one number; for a range such as "1-1,5jt" it is the lower end, 1000000; no price leaves it null.
"price_period" is "month", "six_months", "year", "week", or "day" as the post states; use "month" when a price has no period, and null when there is no price.
When a post gives several periods, report the monthly price if there is one, otherwise the yearly one.
"area" is the Jakarta neighbourhood the post names, null when none.
"owner_phone" is the number to contact the owner, copied in +62 form from the post's numbers, null when none fits.
Reply with JSON only, no prose: {"results": [{"index": 0, "kind": "...", "house_type": ..., "price": ..., "price_period": ..., "area": ..., "owner_phone": ...}]} with exactly one object per post.`

// Classify sends the posts as one request; an answer that is not one valid object per post is an error.
func (c *Classifier) Classify(ctx context.Context, posts []tracker.PostToClassify) ([]tracker.Classification, error) {
	var user strings.Builder
	for i, p := range posts {
		numbers := make([]string, len(p.Phones))
		for j, ph := range p.Phones {
			numbers[j] = ph.String()
		}
		fmt.Fprintf(&user, "Post %d (numbers: %s):\n%s\n\n", i, strings.Join(numbers, ", "), p.Text)
	}
	content, err := c.complete(ctx, user.String())
	if err != nil {
		return nil, err
	}
	return parse(content, len(posts))
}

type result struct {
	Index       *int    `json:"index"`
	Kind        string  `json:"kind"`
	HouseType   *string `json:"house_type"`
	Price       *int64  `json:"price"`
	PricePeriod *string `json:"price_period"`
	Area        *string `json:"area"`
	OwnerPhone  *string `json:"owner_phone"`
}

func parse(content string, posts int) ([]tracker.Classification, error) {
	content = strings.TrimSpace(content)
	content = strings.TrimPrefix(content, "```json")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(strings.TrimSpace(content), "```")
	var answer struct {
		Results []result `json:"results"`
	}
	if err := json.Unmarshal([]byte(content), &answer); err != nil {
		return nil, fmt.Errorf("llm answer is not the requested json: %w", err)
	}
	out := make([]tracker.Classification, posts)
	filled := make([]bool, posts)
	for _, r := range answer.Results {
		if r.Index == nil || *r.Index < 0 || *r.Index >= posts || filled[*r.Index] {
			return nil, fmt.Errorf("llm answer has a missing, unknown, or repeated post index")
		}
		c, err := r.classification()
		if err != nil {
			return nil, fmt.Errorf("llm answer for post %d: %w", *r.Index, err)
		}
		out[*r.Index] = c
		filled[*r.Index] = true
	}
	for i, ok := range filled {
		if !ok {
			return nil, fmt.Errorf("llm answer has no result for post %d", i)
		}
	}
	return out, nil
}

func (r result) classification() (tracker.Classification, error) {
	var c tracker.Classification
	switch kind := tracker.Kind(r.Kind); kind {
	case tracker.KindOffer, tracker.KindSeeker, tracker.KindOther:
		c.Kind = kind
	default:
		return c, fmt.Errorf("kind %q is not offer, seeker, or other", r.Kind)
	}
	if r.HouseType != nil {
		c.HouseType, _ = tracker.ParseHouseType(*r.HouseType)
	}
	if r.Price != nil && *r.Price > 0 {
		c.Price = monthly(*r.Price, r.PricePeriod)
	}
	if r.Area != nil {
		c.Area = strings.TrimSpace(*r.Area)
	}
	if r.OwnerPhone != nil {
		c.OwnerPhone, _ = tracker.ParsePhone(*r.OwnerPhone)
	}
	return c, nil
}

func (c *Classifier) complete(ctx context.Context, user string) (string, error) {
	body, err := json.Marshal(map[string]any{
		"model":           c.model,
		"temperature":     0,
		"response_format": map[string]string{"type": "json_object"},
		"messages": []map[string]string{
			{"role": "system", "content": instructions},
			{"role": "user", "content": user},
		},
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	resp, err := c.client.Do(req)
	if err != nil {
		if urlErr, ok := errors.AsType[*url.Error](err); ok {
			err = urlErr.Err
		}
		return "", fmt.Errorf("llm: %w", err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", fmt.Errorf("llm: %w", err)
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message  string `json:"message"`
			Metadata struct {
				Raw string `json:"raw"`
			} `json:"metadata"`
		} `json:"error"`
	}
	decodeErr := json.Unmarshal(payload, &out)
	if resp.StatusCode != http.StatusOK || out.Error != nil {
		message := string(payload)
		if decodeErr == nil && out.Error != nil {
			message = out.Error.Message
			if out.Error.Metadata.Raw != "" {
				message += ": " + out.Error.Metadata.Raw
			}
		}
		return "", fmt.Errorf("llm: %d %s", resp.StatusCode, message)
	}
	if decodeErr != nil || len(out.Choices) == 0 {
		return "", fmt.Errorf("llm: response has no answer: %s", payload)
	}
	return out.Choices[0].Message.Content, nil
}

// monthly turns a price for period into a monthly price; a daily or weekly price is a short stay, so it reads as unknown (0).
func monthly(price int64, period *string) int64 {
	if period == nil {
		return price
	}
	switch *period {
	case "month":
		return price
	case "six_months":
		return price / 6
	case "year":
		return price / 12
	}
	return 0
}
