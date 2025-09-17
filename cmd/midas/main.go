package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"midas-price-alerts/internal/config"
)

func main() {
	cfgPath := flag.String("config", "config.toml", "path to configuration file")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("failed to load config %q: %v", *cfgPath, err)
	}

	totalOracles := 0
	for _, project := range cfg.Projects {
		totalOracles += len(project.Oracles)
	}

	fmt.Printf("Loaded configuration for %s\n", cfg.App.Name)
	fmt.Printf("RPC endpoints: %d\n", len(cfg.RPC.Endpoints))
	fmt.Printf("Projects: %d\n", len(cfg.Projects))
	fmt.Printf("Oracles: %d\n", totalOracles)

	if cfg.Messaging.Telegram.BotToken == "" {
		fmt.Fprintln(os.Stderr, "warning: telegram bot token missing; alerts will be disabled")
	}
	if cfg.Messaging.Telegram.ChannelID == "" {
		fmt.Fprintln(os.Stderr, "warning: telegram channel id missing; alerts will be disabled")
	}
}
