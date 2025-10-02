package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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

func TestSQLiteStorePreviousOracleUpdate(t *testing.T) {
	ctx := context.Background()
	store, err := NewSQLiteStore(ctx, "file:prevoracle?mode=memory&cache=shared")
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
	}
	t.Cleanup(func() {
		_ = store.Close()
	})

	base := ProcessedTx{
		OracleName:    "Test Oracle",
		OracleAddress: "0x1111111111111111111111111111111111111111",
		Decimals:      8,
		BlockHash:     "0xblock",
		Caller:        "0xcaller",
		GasPrice:      big.NewInt(1000),
		ObservedAt:    time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
	}

	blocks := []uint64{100, 150, 220}
	for i, block := range blocks {
		tx := base
		tx.Hash = fmt.Sprintf("0xtx%d", i)
		tx.BlockNumber = block
		tx.TransactionIdx = uint(i)
		tx.Price = big.NewInt(int64(1_000_000_000 * (i + 1)))
		tx.ObservedAt = base.ObservedAt.Add(time.Duration(i) * time.Hour)
		if err := store.MarkProcessedTx(ctx, tx); err != nil {
			t.Fatalf("MarkProcessedTx(%d) returned error: %v", block, err)
		}
	}

	rec, err := store.PreviousOracleUpdate(ctx, "Test Oracle", 200)
	if err != nil {
		t.Fatalf("PreviousOracleUpdate returned error: %v", err)
	}
	if rec == nil {
		t.Fatalf("expected previous update, got nil")
	}
	if rec.BlockNumber != 150 {
		t.Fatalf("expected block number 150, got %d", rec.BlockNumber)
	}
	if rec.Price != "2000000000" {
		t.Fatalf("unexpected price %s", rec.Price)
	}

	rec, err = store.PreviousOracleUpdate(ctx, "Test Oracle", 90)
	if err != nil {
		t.Fatalf("PreviousOracleUpdate returned error: %v", err)
	}
	if rec != nil {
		t.Fatalf("expected nil for earlier than first block, got %+v", rec)
	}

	rec, err = store.PreviousOracleUpdate(ctx, "", 200)
	if err == nil {
		t.Fatalf("expected error for empty oracle name")
	}

	rec, err = store.PreviousOracleUpdate(ctx, "Other", 300)
	if err != nil {
		t.Fatalf("PreviousOracleUpdate returned error: %v", err)
	}
	if rec != nil {
		t.Fatalf("expected nil for unknown oracle, got %+v", rec)
	}
}
