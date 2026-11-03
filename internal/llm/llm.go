package llm

import (
	"context"
	"errors"

	"house-tracker/internal/tracker"
)

// Classifier reads kost and kontrakan posts through any OpenAI-compatible chat completions endpoint.
type Classifier struct{}

func New(baseURL, apiKey, model string) (*Classifier, error) {
	return nil, errors.New("not implemented")
}

func (c *Classifier) Classify(ctx context.Context, posts []tracker.PostToClassify) ([]tracker.Classification, error) {
	return nil, errors.New("not implemented")
}
