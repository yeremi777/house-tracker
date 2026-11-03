package whatsapp

import (
	"context"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waHistorySync"
)

const (
	testQuiet = 40 * time.Millisecond
	testLimit = 400 * time.Millisecond
)

func TestAwaitHistoryReturnsOnceChunksGoQuietAfterTheBootstrap(t *testing.T) {
	chunks := make(chan waHistorySync.HistorySync_HistorySyncType, 4)
	go func() {
		chunks <- waHistorySync.HistorySync_PUSH_NAME
		time.Sleep(60 * time.Millisecond)
		chunks <- waHistorySync.HistorySync_INITIAL_BOOTSTRAP
		time.Sleep(25 * time.Millisecond)
		chunks <- waHistorySync.HistorySync_RECENT
	}()
	start := time.Now()

	if err := awaitHistory(context.Background(), chunks, testQuiet, testLimit); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took < 60*time.Millisecond+25*time.Millisecond+testQuiet {
		t.Errorf("returned after %v, before the chunks went quiet", took)
	}
}

func TestAwaitHistoryWaitsForTheBootstrapNotJustQuiet(t *testing.T) {
	chunks := make(chan waHistorySync.HistorySync_HistorySyncType, 1)
	chunks <- waHistorySync.HistorySync_PUSH_NAME

	if err := awaitHistory(context.Background(), chunks, testQuiet, testLimit); err == nil {
		t.Error("awaitHistory without a bootstrap chunk succeeded, want a timeout error")
	}
}
