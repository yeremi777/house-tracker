package dashboard

import (
	"errors"
	"net/http"

	"house-tracker/internal/tracker"
)

// New serves the Inbox, the manual Source, and live conversations, with the Inbox filtered by budget unless the page asks for another.
func New(tr *tracker.Tracker, budget int64) (http.Handler, error) {
	return nil, errors.New("not implemented")
}

// Listen checks that addr is a loopback address before the dashboard binds it.
func Listen(addr string) (string, error) {
	return "", errors.New("not implemented")
}
