package storage

import (
	"context"
	"database/sql"
	"errors"
	"math/big"
	"testing"
	"time"
)

func TestSQLiteStoreMarkAndLookup(t *testing.T) {
	ctx := context.Background()
	store, err := NewSQLiteStore(ctx, "file:memdb1?mode=memory&cache=shared")
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
	}
	t.Cleanup(func() {
		_ = store.Close()
	})

	tx := ProcessedTx{
		Hash:           "0xabc123",
		OracleName:     "mHYPER",
		OracleAddress:  "0x43881b05c3be68b2d33eb70addf9f666c5005f68",
		Decimals:       8,
		BlockNumber:    123,
		BlockHash:      "0xblockhash",
		TransactionIdx: 2,
		Price:          big.NewInt(123456789),
		Caller:         "0xcaller",
		GasPrice:       big.NewInt(1000000000),
		ObservedAt:     time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC),
	}

	processed, err := store.HasProcessedTx(ctx, tx.Hash)
	if err != nil {
		t.Fatalf("HasProcessedTx returned error: %v", err)
	}
	if processed {
		t.Fatalf("expected tx to be unprocessed")
	}

	if err := store.MarkProcessedTx(ctx, tx); err != nil {
		t.Fatalf("MarkProcessedTx returned error: %v", err)
	}

	processed, err = store.HasProcessedTx(ctx, tx.Hash)
	if err != nil {
		t.Fatalf("HasProcessedTx returned error after insert: %v", err)
	}
	if !processed {
		t.Fatalf("expected tx to be marked processed")
	}

	if err := store.MarkProcessedTx(ctx, tx); !errors.Is(err, ErrAlreadyProcessed) {
		t.Fatalf("expected ErrAlreadyProcessed, got %v", err)
	}

	assertCount(t, store.db, "processed_tx", 1)
	assertCount(t, store.db, "oracle_updates", 1)
	assertCount(t, store.db, "pending_alerts", 1)
}

func assertCount(t *testing.T, db *sql.DB, table string, expect int) {
	t.Helper()
	row := db.QueryRow("SELECT COUNT(*) FROM " + table)
	var count int
	if err := row.Scan(&count); err != nil {
		t.Fatalf("count %s failed: %v", table, err)
	}
	if count != expect {
		t.Fatalf("table %s expected %d rows, got %d", table, expect, count)
	}
}
