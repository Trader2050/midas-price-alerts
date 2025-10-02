package storage

import (
	"context"
	"errors"
	"math/big"
	"time"
)

// ErrAlreadyProcessed indicates a transaction hash has been handled before.
var ErrAlreadyProcessed = errors.New("transaction already processed")

// ProcessedTxStore tracks which oracle update transactions have already been handled.
type ProcessedTxStore interface {
	HasProcessedTx(ctx context.Context, txHash string) (bool, error)
	MarkProcessedTx(ctx context.Context, tx ProcessedTx) error
	Close() error
}

// ProcessedTx captures metadata about handled oracle update transactions.
type ProcessedTx struct {
	Hash           string
	OracleName     string
	OracleAddress  string
	Decimals       int
	BlockNumber    uint64
	BlockHash      string
	TransactionIdx uint
	Price          *big.Int
	Caller         string
	GasPrice       *big.Int
	ObservedAt     time.Time
}

// OracleUpdateRecord represents a persisted oracle update row.
type OracleUpdateRecord struct {
	ID            int64
	TxHash        string
	OracleName    string
	OracleAddress string
	Decimals      int
	BlockNumber   uint64
	BlockHash     string
	TxIndex       uint
	Price         string
	Caller        string
	GasPrice      string
	ObservedAt    time.Time
}
