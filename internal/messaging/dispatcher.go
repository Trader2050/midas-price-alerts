package messaging

import (
	"context"
	"log"
	"time"

	"midas-price-alerts/internal/storage"
)

// Dispatcher coordinates fetching pending alerts and sending them via the provided transport.
type Dispatcher struct {
	store      storage.AlertStore
	sender     *TelegramSender
	logger     *log.Logger
	interval   time.Duration
	retryDelay time.Duration
	batchSize  int
}

// DispatcherOption allows customizing dispatcher behavior.
type DispatcherOption func(*Dispatcher)

// WithInterval overrides the polling interval between alert batches.
func WithInterval(d time.Duration) DispatcherOption {
	return func(dispatcher *Dispatcher) {
		dispatcher.interval = d
	}
}

// WithBatchSize sets how many alerts to pull per cycle.
func WithBatchSize(n int) DispatcherOption {
	return func(dispatcher *Dispatcher) {
		dispatcher.batchSize = n
	}
}

// WithRetryDelay adjusts the delay applied after failures.
func WithRetryDelay(d time.Duration) DispatcherOption {
	return func(dispatcher *Dispatcher) {
		dispatcher.retryDelay = d
	}
}

// NewDispatcher builds a dispatcher for Telegram alerts.
func NewDispatcher(store storage.AlertStore, sender *TelegramSender, logger *log.Logger, opts ...DispatcherOption) *Dispatcher {
	d := &Dispatcher{
		store:      store,
		sender:     sender,
		logger:     logger,
		interval:   10 * time.Second,
		retryDelay: 30 * time.Second,
		batchSize:  10,
	}
	for _, opt := range opts {
		opt(d)
	}
	if d.logger == nil {
		d.logger = log.Default()
	}
	return d
}

// Run starts the dispatch loop until the context is cancelled.
func (d *Dispatcher) Run(ctx context.Context) {
	ticker := time.NewTicker(d.interval)
	defer ticker.Stop()

	for {
		if err := d.processBatch(ctx); err != nil {
			d.logger.Printf("dispatcher batch error: %v", err)
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (d *Dispatcher) processBatch(ctx context.Context) error {
	alerts, err := d.store.FetchPendingAlerts(ctx, d.batchSize)
	if err != nil {
		return err
	}

	if len(alerts) == 0 {
		return nil
	}

	for _, alert := range alerts {
		if err := d.store.MarkAlertStatus(ctx, alert.ID, storage.AlertStatusSending, ""); err != nil {
			d.logger.Printf("mark alert sending failed for %d: %v", alert.ID, err)
		}

		if err := d.store.RecordAlertAttempt(ctx, alert.ID); err != nil {
			d.logger.Printf("record attempt failed for alert %d: %v", alert.ID, err)
		}
		previousOracleUpdate, err := d.store.PreviousOracleUpdate(ctx, alert.OracleName, alert.BlockNumber)
		if err != nil {
			d.logger.Printf("previous oracle update failed for %d: %v", alert.ID, err)
		}
		sendCtx, cancel := context.WithTimeout(ctx, 10*time.Second)

		err = d.sender.SendAlert(sendCtx, alert, previousOracleUpdate)
		cancel()
		if err != nil {
			d.logger.Printf("send alert %d failed: %v", alert.ID, err)
			_ = d.store.MarkAlertStatus(ctx, alert.ID, storage.AlertStatusPending, err.Error())
			if d.retryDelay > 0 {
				timer := time.NewTimer(d.retryDelay)
				select {
				case <-ctx.Done():
					timer.Stop()
					return ctx.Err()
				case <-timer.C:
				}
			}
			continue
		}

		if err := d.store.MarkAlertStatus(ctx, alert.ID, storage.AlertStatusSent, ""); err != nil {
			d.logger.Printf("mark alert sent failed for %d: %v", alert.ID, err)
		}
	}

	return nil
}

// ProcessBatch exposes a single dispatch cycle; primarily used by integration helpers.
func (d *Dispatcher) ProcessBatch(ctx context.Context) error {
	return d.processBatch(ctx)
}

// Stats returns current dispatcher metrics snapshot.
func (d *Dispatcher) Stats(ctx context.Context) map[string]any {
	return map[string]any{
		"batch_size":  d.batchSize,
		"interval":    d.interval.String(),
		"retry_delay": d.retryDelay.String(),
	}
}
