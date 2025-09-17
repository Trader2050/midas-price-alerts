package main

import (
	"context"
	"flag"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"midas-price-alerts/internal/config"
	"midas-price-alerts/internal/messaging"
	"midas-price-alerts/internal/scanner"
	"midas-price-alerts/internal/storage"
)

func main() {
	cfgPath := flag.String("config", "config.toml", "path to configuration file")
	blockNumber := flag.Uint64("block", 0, "block number to scan (required)")
	runDispatcher := flag.Bool("dispatch", true, "run telegram dispatcher after scanning")
	flag.Parse()

	if *blockNumber == 0 {
		log.Fatal("block number must be provided via --block")
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	if err := ensureDataDir(cfg.Storage.DSN); err != nil {
		log.Fatalf("ensure data dir: %v", err)
	}

	ctx := context.Background()

	store, err := storage.NewSQLiteStore(ctx, cfg.Storage.DSN)
	if err != nil {
		log.Fatalf("open sqlite store: %v", err)
	}
	defer func() {
		_ = store.Close()
	}()

	logger := log.New(os.Stdout, "[scanblock] ", log.LstdFlags|log.Lmsgprefix)

	scannerSvc, err := scanner.New(cfg, store, logger)
	if err != nil {
		log.Fatalf("init scanner: %v", err)
	}

	logger.Printf("processing block %d", *blockNumber)
	if err := scannerSvc.ProcessBlock(ctx, *blockNumber); err != nil {
		log.Fatalf("process block %d: %v", *blockNumber, err)
	}

	pending, err := store.FetchPendingAlerts(ctx, 100)
	if err != nil {
		log.Fatalf("fetch pending alerts: %v", err)
	}
	logger.Printf("queued %d alerts from block %d", len(pending), *blockNumber)

	if !*runDispatcher {
		return
	}

	tg := cfg.Messaging.Telegram
	if tg.BotToken == "" || tg.ChannelID == "" {
		logger.Println("telegram not configured; skipping dispatcher run")
		return
	}

	dispatcherLogger := log.New(os.Stdout, "[dispatcher] ", log.LstdFlags|log.Lmsgprefix)
	sender := messaging.NewTelegramSender(tg.BotToken, tg.ChannelID)
	dispatcher := messaging.NewDispatcher(
		store,
		sender,
		dispatcherLogger,
		messaging.WithBatchSize(20),
	)

	deadline := time.Now().Add(15 * time.Second)
	for {
		if err := dispatcher.ProcessBatch(ctx); err != nil {
			logger.Printf("dispatcher batch error: %v", err)
		}
		remaining, err := store.FetchPendingAlerts(ctx, 1)
		if err != nil {
			logger.Printf("fetch pending alerts: %v", err)
		}
		if len(remaining) == 0 {
			logger.Println("all alerts dispatched")
			return
		}
		if time.Now().After(deadline) {
			logger.Println("dispatcher deadline reached with alerts still pending")
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func ensureDataDir(dsn string) error {
	if !strings.HasPrefix(dsn, "file:") {
		return nil
	}
	path := strings.TrimPrefix(dsn, "file:")
	if path == "" || strings.HasPrefix(path, ":") {
		return nil
	}
	if idx := strings.IndexRune(path, '?'); idx != -1 {
		path = path[:idx]
	}
	if path == "" {
		return nil
	}
	dir := filepath.Dir(path)
	if dir == "." || dir == "" {
		return nil
	}
	return os.MkdirAll(dir, 0o755)
}
