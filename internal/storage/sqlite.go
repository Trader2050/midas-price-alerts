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
			decimals INTEGER NOT NULL DEFAULT 0,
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
			retry_count INTEGER NOT NULL DEFAULT 0,
			lasterror TEXT,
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

	if err := s.ensureOracleUpdateColumns(ctx); err != nil {
		return err
	}

	if err := s.ensurePendingAlertColumns(ctx); err != nil {
		return err
	}

	return nil
}

func (s *SQLiteStore) ensureOracleUpdateColumns(ctx context.Context) error {
	required := map[string]string{
		"decimals": "ALTER TABLE oracle_updates ADD COLUMN decimals INTEGER NOT NULL DEFAULT 0",
	}

	for column, stmt := range required {
		exists, err := s.columnExists(ctx, "oracle_updates", column)
		if err != nil {
			return err
		}
		if exists {
			continue
		}
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			if isDuplicateColumnError(err) {
				continue
			}
			return fmt.Errorf("add oracle_updates column %s: %w", column, err)
		}
	}

	return nil
}

func (s *SQLiteStore) ensurePendingAlertColumns(ctx context.Context) error {
	required := map[string]string{
		"retry_count": "ALTER TABLE pending_alerts ADD COLUMN retry_count INTEGER NOT NULL DEFAULT 0",
		"lasterror":   "ALTER TABLE pending_alerts ADD COLUMN lasterror TEXT",
		"created_at":  "ALTER TABLE pending_alerts ADD COLUMN created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP",
	}

	for column, stmt := range required {
		exists, err := s.columnExists(ctx, "pending_alerts", column)
		if err != nil {
			return err
		}
		if exists {
			continue
		}
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			if isDuplicateColumnError(err) {
				continue
			}
			return fmt.Errorf("add column %s: %w", column, err)
		}
	}

	if _, err := s.db.ExecContext(ctx, `CREATE UNIQUE INDEX IF NOT EXISTS idx_pending_alerts_update_id ON pending_alerts(update_id)`); err != nil {
		return fmt.Errorf("create pending_alerts unique index: %w", err)
	}

	return nil
}

func (s *SQLiteStore) columnExists(ctx context.Context, table, column string) (bool, error) {
	query := fmt.Sprintf("PRAGMA table_info(%s)", table)
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return false, fmt.Errorf("pragma table_info %s: %w", table, err)
	}
	defer rows.Close()

	for rows.Next() {
		var cid int
		var name string
		var ctype string
		var notnull int
		var dfltValue interface{}
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dfltValue, &pk); err != nil {
			return false, fmt.Errorf("scan pragma table_info: %w", err)
		}
		if strings.EqualFold(name, column) {
			return true, nil
		}
	}

	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("iterate pragma table_info: %w", err)
	}

	return false, nil
}

func isDuplicateColumnError(err error) bool {
	if err == nil {
		return false
	}

	if strings.Contains(err.Error(), "duplicate column name") {
		return true
	}

	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) {
		if strings.Contains(sqliteErr.Error(), "duplicate column name") {
			return true
		}
	}

	return false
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
	if tx.Decimals < 0 {
		return fmt.Errorf("decimals cannot be negative")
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
		ON CONFLICT(tx_hash) DO UPDATE SET processed_at=excluded.processed_at`, tx.Hash, tx.OracleAddress, tx.ObservedAt); err != nil {
		return translateConstraint(err)
	}

	res, err := dbtx.ExecContext(ctx, `INSERT INTO oracle_updates (
		tx_hash, oracle_name, oracle_address, decimals, block_number, block_hash, tx_index,
		price, caller, gas_price, observed_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tx.Hash,
		tx.OracleName,
		tx.OracleAddress,
		tx.Decimals,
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

	if _, err = dbtx.ExecContext(ctx, `INSERT INTO pending_alerts (update_id, status, retry_count) VALUES (?, 'pending', 0)
		ON CONFLICT(update_id) DO NOTHING`, updateID); err != nil {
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

// FetchPendingAlerts retrieves up to limit pending alerts in FIFO order.
func (s *SQLiteStore) FetchPendingAlerts(ctx context.Context, limit int) ([]Alert, error) {
	if limit <= 0 {
		limit = 10
	}

	rows, err := s.db.QueryContext(ctx, `
	SELECT pa.id, pa.update_id, pa.status, pa.retry_count, pa.created_at, pa.lasterror,
	       ou.oracle_name, ou.oracle_address, ou.decimals, ou.price, ou.block_number, ou.block_hash,
	       ou.tx_hash, ou.tx_index, ou.observed_at,
	       COALESCE((
	           SELECT price FROM oracle_updates prev
	           WHERE prev.oracle_address = ou.oracle_address AND prev.id < ou.id
	           ORDER BY prev.id DESC LIMIT 1
	       ), '0') AS previous_price
	FROM pending_alerts pa
	JOIN oracle_updates ou ON ou.id = pa.update_id
	WHERE pa.status = 'pending'
	ORDER BY pa.created_at ASC
	LIMIT ?
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("query pending alerts: %w", err)
	}
	defer rows.Close()

	alerts := make([]Alert, 0)
	for rows.Next() {
		var a Alert
		var status string
		var observedAt time.Time
		var createdAt string
		var lastErr sql.NullString
		var previousPrice string

		if err := rows.Scan(
			&a.ID,
			&a.UpdateID,
			&status,
			&a.RetryCount,
			&createdAt,
			&lastErr,
			&a.OracleName,
			&a.OracleAddress,
			&a.Decimals,
			&a.Price,
			&a.BlockNumber,
			&a.BlockHash,
			&a.TxHash,
			&a.TxIndex,
			&observedAt,
			&previousPrice,
		); err != nil {
			return nil, fmt.Errorf("scan pending alert: %w", err)
		}

		a.Status = AlertStatus(status)
		a.ObservedAt = observedAt.Unix()
		a.PreviousPrice = previousPrice
		if lastErr.Valid {
			a.LastError = lastErr.String
		}

		alerts = append(alerts, a)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate pending alerts: %w", err)
	}

	return alerts, nil
}

// MarkAlertStatus updates the status and last error message when an alert is delivered.
func (s *SQLiteStore) MarkAlertStatus(ctx context.Context, id int64, status AlertStatus, errMsg string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE pending_alerts SET status = ?, lasterror = ?, created_at = CASE WHEN ? = 'pending' THEN CURRENT_TIMESTAMP ELSE created_at END WHERE id = ?`, status, nullableString(errMsg), status, id)
	return err
}

// RecordAlertAttempt increments the retry counter for an alert.
func (s *SQLiteStore) RecordAlertAttempt(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE pending_alerts SET retry_count = retry_count + 1 WHERE id = ?`, id)
	return err
}

func nullableString(s string) interface{} {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

// PreviousOracleUpdate returns the most recent oracle update before the given block number.
func (s *SQLiteStore) PreviousOracleUpdate(ctx context.Context, oracleName string, blockNumber uint64) (*OracleUpdateRecord, error) {
	if strings.TrimSpace(oracleName) == "" {
		return nil, fmt.Errorf("oracle name cannot be empty")
	}
	if blockNumber == 0 {
		return nil, nil
	}

	row := s.db.QueryRowContext(ctx, `
	SELECT id, tx_hash, oracle_name, oracle_address, decimals, block_number, block_hash,
	       tx_index, price, caller, gas_price, observed_at
	FROM oracle_updates
	WHERE oracle_name = ? AND block_number < ?
	ORDER BY block_number DESC, id DESC
	LIMIT 1
	`, oracleName, blockNumber)

	var (
		rec            OracleUpdateRecord
		txIndex        int64
		decimals       int
		blockNumberRaw int64
		caller         sql.NullString
		gasPrice       sql.NullString
		observedAt     time.Time
	)

	if err := row.Scan(
		&rec.ID,
		&rec.TxHash,
		&rec.OracleName,
		&rec.OracleAddress,
		&decimals,
		&blockNumberRaw,
		&rec.BlockHash,
		&txIndex,
		&rec.Price,
		&caller,
		&gasPrice,
		&observedAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("query previous oracle update: %w", err)
	}

	rec.Decimals = decimals
	rec.BlockNumber = uint64(blockNumberRaw)
	rec.TxIndex = uint(txIndex)
	if caller.Valid {
		rec.Caller = caller.String
	}
	if gasPrice.Valid {
		rec.GasPrice = gasPrice.String
	}
	rec.ObservedAt = observedAt

	return &rec, nil
}
