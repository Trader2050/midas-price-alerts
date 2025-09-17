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
	"midas-price-alerts/internal/messaging"
	"midas-price-alerts/internal/scanner"
	"midas-price-alerts/internal/storage"
)

func main() {
	cfgPath := flag.String("config", "config.toml", "path to configuration file")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("failed to load config %q: %v", *cfgPath, err)
	}

	if err := ensureDataDir(cfg.Storage.DSN); err != nil {
		log.Fatalf("ensure storage directory: %v", err)
	}

	baseCtx := context.Background()

	store, err := storage.NewSQLiteStore(baseCtx, cfg.Storage.DSN)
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

	telegramEnabled := reportConfigSummary(cfg)

	runCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if telegramEnabled {
		dispatcherLogger := log.New(os.Stdout, "[dispatcher] ", log.LstdFlags|log.Lmsgprefix)
		sender := messaging.NewTelegramSender(cfg.Messaging.Telegram.BotToken, cfg.Messaging.Telegram.ChannelID)
		dispatcher := messaging.NewDispatcher(store, sender, dispatcherLogger)
		go dispatcher.Run(runCtx)
		logger.Println("telegram dispatcher started")
	} else {
		logger.Println("telegram alerts disabled; updates will remain queued")
	}

	logger.Println("starting scanner; press Ctrl+C to exit")
	if err := scannerSvc.Run(runCtx); err != nil && !errors.Is(err, context.Canceled) {
		log.Fatalf("scanner stopped with error: %v", err)
	}
	logger.Println("scanner stopped")
}

func reportConfigSummary(cfg *config.Config) bool {
	totalOracles := 0
	for _, project := range cfg.Projects {
		totalOracles += len(project.Oracles)
	}

	fmt.Printf("Loaded configuration for %s\n", cfg.App.Name)
	fmt.Printf("RPC endpoints: %d\n", len(cfg.RPC.Endpoints))
	fmt.Printf("Projects: %d\n", len(cfg.Projects))
	fmt.Printf("Oracles: %d\n", totalOracles)

	tg := cfg.Messaging.Telegram
	botToken := strings.TrimSpace(tg.BotToken)
	channelID := strings.TrimSpace(tg.ChannelID)

	enabled := botToken != "" && channelID != ""
	fmt.Printf("Telegram alerts enabled: %t\n", enabled)

	if !enabled {
		if botToken == "" {
			if tg.BotTokenEnv != "" && strings.TrimSpace(os.Getenv(tg.BotTokenEnv)) == "" {
				fmt.Fprintln(os.Stderr, "warning: telegram bot token missing; alerts will be disabled")
			} else if tg.BotTokenEnv == "" {
				fmt.Fprintln(os.Stderr, "warning: telegram bot token missing; alerts will be disabled")
			}
		}
		if channelID == "" {
			if tg.ChannelIDEnv != "" && strings.TrimSpace(os.Getenv(tg.ChannelIDEnv)) == "" {
				fmt.Fprintln(os.Stderr, "warning: telegram channel id missing; alerts will be disabled")
			} else if tg.ChannelIDEnv == "" {
				fmt.Fprintln(os.Stderr, "warning: telegram channel id missing; alerts will be disabled")
			}
		}
	}

	return enabled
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
