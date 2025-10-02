package main

import (
	"context"
	"flag"
	"log"
	"midas-price-alerts/internal/config"
	"midas-price-alerts/internal/messaging"
	"midas-price-alerts/internal/scanner"
	"midas-price-alerts/internal/storage"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func main() {
	cfgPath := flag.String("config", "./config/config.toml", "path to configuration file")
	blockNumber := flag.Uint64("block", 0, "block number to scan (required)")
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

	runCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dispatcherLogger := log.New(os.Stdout, "[dispatcher] ", log.LstdFlags|log.Lmsgprefix)
	sender := messaging.NewTelegramSender(cfg.Messaging.Telegram.BotToken, cfg.Messaging.Telegram.ChannelID)
	dispatcher := messaging.NewDispatcher(store, sender, dispatcherLogger)
	go dispatcher.Run(runCtx)
	time.Sleep(1 * time.Second)
	logger := log.New(os.Stdout, "[scanblock] ", log.LstdFlags|log.Lmsgprefix)

	scannerSvc, err := scanner.New(cfg, store, logger)
	if err != nil {
		log.Fatalf("init scanner: %v", err)
	}

	logger.Printf("processing block %d", *blockNumber)
	if err := scannerSvc.ProcessBlock(ctx, *blockNumber); err != nil {
		log.Fatalf("process block %d: %v", *blockNumber, err)
	}
	time.Sleep(20 * time.Second)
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
