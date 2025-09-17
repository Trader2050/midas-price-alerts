package messaging

import (
	"context"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"midas-price-alerts/internal/storage"
)

func TestDispatcherEndToEnd(t *testing.T) {
	ctx := context.Background()

	store, err := storage.NewSQLiteStore(ctx, "file::memory:?cache=shared")
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(func() {
		_ = store.Close()
	})

	price := big.NewInt(123456789)
	processed := storage.ProcessedTx{
		Hash:           "0xabc123",
		OracleName:     "Test Oracle",
		OracleAddress:  "0x1111111111111111111111111111111111111111",
		Decimals:       8,
		BlockNumber:    100,
		BlockHash:      "0xdeadbeef",
		TransactionIdx: 0,
		Price:          price,
		Caller:         "0x2222222222222222222222222222222222222222",
		GasPrice:       big.NewInt(42),
		ObservedAt:     time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC),
	}

	if err := store.MarkProcessedTx(ctx, processed); err != nil {
		t.Fatalf("mark processed tx: %v", err)
	}

	alerts, err := store.FetchPendingAlerts(ctx, 10)
	if err != nil {
		t.Fatalf("fetch pending alerts: %v", err)
	}
	if len(alerts) != 1 {
		t.Fatalf("expected 1 pending alert, got %d", len(alerts))
	}

	var (
		mu          sync.Mutex
		requestData []url.Values
	)

	sender := NewTelegramSender("test-token", "channel-1")
	sender.baseURL = "http://telegram.test"
	sender.client = &http.Client{
		Timeout: time.Second,
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if req.Method != http.MethodPost {
				t.Fatalf("unexpected method %s", req.Method)
			}
			body, err := io.ReadAll(req.Body)
			if err != nil {
				t.Fatalf("read body: %v", err)
			}
			_ = req.Body.Close()
			values, err := url.ParseQuery(string(body))
			if err != nil {
				t.Fatalf("parse query: %v", err)
			}
			mu.Lock()
			requestData = append(requestData, values)
			mu.Unlock()
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	dispatcher := NewDispatcher(store, sender, log.New(io.Discard, "", 0), WithInterval(5*time.Millisecond))

	runCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		dispatcher.Run(runCtx)
		close(done)
	}()

	waitForCondition(t, 2*time.Second, 10*time.Millisecond, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(requestData) > 0
	})

	cancel()
	<-done

	mu.Lock()
	dataCopy := append([]url.Values(nil), requestData...)
	mu.Unlock()

	if len(dataCopy) != 1 {
		t.Fatalf("expected 1 telegram request, got %d", len(dataCopy))
	}

	payload := dataCopy[0]
	if got := payload.Get("chat_id"); got != "channel-1" {
		t.Fatalf("unexpected chat_id %s", got)
	}
	message := payload.Get("text")
	if !strings.Contains(message, "*Oracle Update Detected*") {
		t.Fatalf("message missing header: %s", message)
	}
	if !strings.Contains(message, "`Test Oracle`") {
		t.Fatalf("message missing oracle name: %s", message)
	}
	if !strings.Contains(message, "• Price: `1\\.23456789`") {
		t.Fatalf("message missing formatted price: %s", message)
	}
	if !strings.Contains(message, "• Change: `1\\.23456789`") {
		t.Fatalf("message missing delta information: %s", message)
	}
	if strings.Contains(message, "Change%") {
		t.Fatalf("percentage delta should be omitted when previous price is zero: %s", message)
	}
	if !strings.Contains(message, "https://etherscan.io/tx/0xabc123") {
		t.Fatalf("message missing tx link: %s", message)
	}

	remaining, err := store.FetchPendingAlerts(ctx, 10)
	if err != nil {
		t.Fatalf("fetch pending alerts after dispatch: %v", err)
	}
	if len(remaining) != 0 {
		t.Fatalf("expected no pending alerts, found %d", len(remaining))
	}
}

func waitForCondition(t *testing.T, timeout, interval time.Duration, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(interval)
	}
	t.Fatalf("condition not met within %s", timeout)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}
