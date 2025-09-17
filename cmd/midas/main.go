package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"midas-price-alerts/internal/config"
	"midas-price-alerts/internal/scanner"
	"midas-price-alerts/internal/storage"
)

func main() {
	cfgPath := flag.String("config", "config.example.toml", "path to configuration file")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("failed to load config %q: %v", *cfgPath, err)
	}

	if err := ensureDataDir(cfg.Storage.DSN); err != nil {
		log.Fatalf("ensure storage directory: %v", err)
	}

	ctx := context.Background()

	store, err := storage.NewSQLiteStore(ctx, cfg.Storage.DSN)
	if err != nil {
		log.Fatalf("open sqlite store: %v", err)
	}
	defer func() {
		if cerr := store.Close(); cerr != nil {
			log.Printf("close store error: %v", cerr)
		}
	}()

	logger := log.New(os.Stdout, "[scanner] ", log.LstdFlags|log.Lmsgprefix)

	scannerSvc, err := scanner.New(cfg, store, logger)
	if err != nil {
		log.Fatalf("init scanner: %v", err)
	}

	reportConfigSummary(cfg)

	runCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger.Println("starting scanner; press Ctrl+C to exit")
	if err := scannerSvc.Run(runCtx); err != nil && !errors.Is(err, context.Canceled) {
		log.Fatalf("scanner stopped with error: %v", err)
	}
	logger.Println("scanner stopped")
}

func reportConfigSummary(cfg *config.Config) {
	totalOracles := 0
	for _, project := range cfg.Projects {
		totalOracles += len(project.Oracles)
	}

	fmt.Printf("Loaded configuration for %s\n", cfg.App.Name)
	fmt.Printf("RPC endpoints: %d\n", len(cfg.RPC.Endpoints))
	fmt.Printf("Projects: %d\n", len(cfg.Projects))
	fmt.Printf("Oracles: %d\n", totalOracles)

	tg := cfg.Messaging.Telegram
	if tg.BotToken == "" && tg.BotTokenEnv != "" {
		if token := strings.TrimSpace(os.Getenv(tg.BotTokenEnv)); token == "" {
			fmt.Fprintln(os.Stderr, "warning: telegram bot token missing; alerts will be disabled")
		}
	} else if tg.BotToken == "" {
		fmt.Fprintln(os.Stderr, "warning: telegram bot token missing; alerts will be disabled")
	}

	if tg.ChannelID == "" && tg.ChannelIDEnv != "" {
		if id := strings.TrimSpace(os.Getenv(tg.ChannelIDEnv)); id == "" {
			fmt.Fprintln(os.Stderr, "warning: telegram channel id missing; alerts will be disabled")
		}
	} else if tg.ChannelID == "" {
		fmt.Fprintln(os.Stderr, "warning: telegram channel id missing; alerts will be disabled")
	}
}

func ensureDataDir(dsn string) error {
	if !strings.HasPrefix(dsn, "file:") {
		return nil
	}

	path := strings.TrimPrefix(dsn, "file:")
	if strings.HasPrefix(path, ":") {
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
