package storage

import (
	"context"
)

// AlertStatus represents the delivery state of a pending alert.
type AlertStatus string

const (
	AlertStatusPending AlertStatus = "pending"
	AlertStatusSending AlertStatus = "sending"
	AlertStatusSent    AlertStatus = "sent"
	AlertStatusFailed  AlertStatus = "failed"
)

// Alert represents a pending notification for an oracle update.
type Alert struct {
	ID            int64
	UpdateID      int64
	OracleName    string
	OracleAddress string
	Decimals      int
	Price         string
	BlockNumber   uint64
	BlockHash     string
	TxHash        string
	TxIndex       uint
	ObservedAt    int64
	Status        AlertStatus
	RetryCount    int
	LastError     string
	PreviousPrice string
}

// AlertStore exposes operations needed by the messaging subsystem.
type AlertStore interface {
	FetchPendingAlerts(ctx context.Context, limit int) ([]Alert, error)
	MarkAlertStatus(ctx context.Context, id int64, status AlertStatus, errMsg string) error
	RecordAlertAttempt(ctx context.Context, id int64) error
	PreviousOracleUpdate(ctx context.Context, oracleName string, blockNumber uint64) (*OracleUpdateRecord, error)
}
