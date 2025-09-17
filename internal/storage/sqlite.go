package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"modernc.org/sqlite"
)

// SQLiteStore implements ProcessedTxStore backed by SQLite.
const sqliteConstraintCode = 19

type SQLiteStore struct {
	db *sql.DB
}

// NewSQLiteStore opens the database at dsn, applies schema migrations, and returns a store.
func NewSQLiteStore(ctx context.Context, dsn string) (*SQLiteStore, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, fmt.Errorf("sqlite dsn cannot be empty")
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	// SQLite is not highly concurrent; keep connections low.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	store := &SQLiteStore{db: db}
	if err := store.initPragmas(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := store.runMigrations(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}

	return store, nil
}

func (s *SQLiteStore) initPragmas(ctx context.Context) error {
	pragmas := []string{
		"PRAGMA foreign_keys = ON",
		"PRAGMA journal_mode = WAL",
		"PRAGMA synchronous = NORMAL",
		"PRAGMA busy_timeout = 5000",
	}
	for _, pragma := range pragmas {
		if _, err := s.db.ExecContext(ctx, pragma); err != nil {
			return fmt.Errorf("apply pragma %q: %w", pragma, err)
		}
	}
	return nil
}

func (s *SQLiteStore) runMigrations(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration tx: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	stmts := []string{
		`CREATE TABLE IF NOT EXISTS processed_tx (
			tx_hash TEXT PRIMARY KEY,
			oracle_address TEXT NOT NULL,
			processed_at TIMESTAMP NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS oracle_updates (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			tx_hash TEXT NOT NULL UNIQUE,
			oracle_name TEXT NOT NULL,
			oracle_address TEXT NOT NULL,
			block_number INTEGER NOT NULL,
			block_hash TEXT NOT NULL,
			tx_index INTEGER NOT NULL,
			price TEXT NOT NULL,
			caller TEXT,
			gas_price TEXT,
			observed_at TIMESTAMP NOT NULL,
			FOREIGN KEY(tx_hash) REFERENCES processed_tx(tx_hash) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS pending_alerts (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			update_id INTEGER NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending',
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY(update_id) REFERENCES oracle_updates(id) ON DELETE CASCADE
		)`,
	}

	for _, stmt := range stmts {
		if _, err = tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("apply migration: %w", err)
		}
	}

	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit migration: %w", err)
	}
	return nil
}

// HasProcessedTx returns true if the transaction hash already exists.
func (s *SQLiteStore) HasProcessedTx(ctx context.Context, txHash string) (bool, error) {
	if strings.TrimSpace(txHash) == "" {
		return false, fmt.Errorf("tx hash cannot be empty")
	}

	row := s.db.QueryRowContext(ctx, `SELECT 1 FROM processed_tx WHERE tx_hash = ?`, txHash)
	var dummy int
	switch err := row.Scan(&dummy); err {
	case nil:
		return true, nil
	case sql.ErrNoRows:
		return false, nil
	default:
		return false, fmt.Errorf("query processed_tx: %w", err)
	}
}

// MarkProcessedTx records a processed transaction and enqueues it for alerting.
func (s *SQLiteStore) MarkProcessedTx(ctx context.Context, tx ProcessedTx) error {
	if tx.Hash == "" {
		return fmt.Errorf("tx hash cannot be empty")
	}
	if tx.Price == nil {
		return fmt.Errorf("price cannot be nil")
	}
	if tx.ObservedAt.IsZero() {
		tx.ObservedAt = time.Now().UTC()
	}

	dbtx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		if err != nil {
			_ = dbtx.Rollback()
		}
	}()

	if _, err = dbtx.ExecContext(ctx, `INSERT INTO processed_tx (tx_hash, oracle_address, processed_at) VALUES (?, ?, ?)
		ON CONFLICT(tx_hash) DO NOTHING`, tx.Hash, tx.OracleAddress, tx.ObservedAt); err != nil {
		return translateConstraint(err)
	}

	res, err := dbtx.ExecContext(ctx, `INSERT INTO oracle_updates (
		tx_hash, oracle_name, oracle_address, block_number, block_hash, tx_index,
		price, caller, gas_price, observed_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tx.Hash,
		tx.OracleName,
		tx.OracleAddress,
		tx.BlockNumber,
		tx.BlockHash,
		int64(tx.TransactionIdx),
		tx.Price.String(),
		tx.Caller,
		bigIntToString(tx.GasPrice),
		tx.ObservedAt,
	)
	if err != nil {
		return translateConstraint(err)
	}

	updateID, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("oracle_updates last insert id: %w", err)
	}

	if _, err = dbtx.ExecContext(ctx, `INSERT INTO pending_alerts (update_id, status) VALUES (?, 'pending')`, updateID); err != nil {
		return translateConstraint(err)
	}

	if err = dbtx.Commit(); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}

	return nil
}

// Close releases database resources.
func (s *SQLiteStore) Close() error {
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}

func bigIntToString(v *big.Int) string {
	if v == nil {
		return ""
	}
	return v.String()
}

func translateConstraint(err error) error {
	if err == nil {
		return nil
	}

	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) {
		if sqliteErr.Code() == sqliteConstraintCode {
			return ErrAlreadyProcessed
		}
	}

	if strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrAlreadyProcessed
	}

	return err
}
