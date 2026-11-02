package whatsapp

import (
	"context"
	"errors"
	"time"

	"go.mau.fi/whatsmeow/proto/waHistorySync"
)

// awaitHistory returns once the initial bootstrap chunk has arrived and no chunk followed it for quiet.
// WhatsApp sends no end-of-history marker, so silence after the bootstrap is the signal.
func awaitHistory(ctx context.Context, chunks <-chan waHistorySync.HistorySync_HistorySyncType, quiet, limit time.Duration) error {
	deadline := time.NewTimer(limit)
	defer deadline.Stop()
	var settled <-chan time.Time
	bootstrapped := false
	for {
		select {
		case kind := <-chunks:
			bootstrapped = bootstrapped || kind == waHistorySync.HistorySync_INITIAL_BOOTSTRAP
			if bootstrapped {
				settled = time.After(quiet)
			}
		case <-settled:
			return nil
		case <-deadline.C:
			return errors.New("chat history did not arrive in time")
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
