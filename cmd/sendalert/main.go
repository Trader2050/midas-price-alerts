package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"math/big"
	"os"
	"time"

	"midas-price-alerts/internal/config"
	"midas-price-alerts/internal/messaging"
	"midas-price-alerts/internal/storage"
)

func main() {
	cfgPath := flag.String("config", "config.toml", "path to configuration file")
	blockNumber := flag.Uint64("block", 12345678, "simulated block number")
	txIndex := flag.Uint("tx-index", 0, "simulated transaction index")
	priceStr := flag.String("price", "123456000000", "price value to include in alert (base units)")
	caller := flag.String("caller", "0x0000000000000000000000000000000000000000", "caller address")
	gasPriceStr := flag.String("gas-price", "0", "gas price in wei")
	decimalsFlag := flag.Int("decimals", -1, "oracle decimals; default uses config value")
	flag.Parse()

	ctx := context.Background()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	store, err := storage.NewSQLiteStore(ctx, cfg.Storage.DSN)
	if err != nil {
		log.Fatalf("open sqlite store: %v", err)
	}
	defer func() { _ = store.Close() }()

	oracleName, oracleAddress, oracleDecimals := pickOracle(cfg)

	decimals := *decimalsFlag
	if decimals < 0 {
		decimals = oracleDecimals
	}

	price, ok := new(big.Int).SetString(*priceStr, 10)
	if !ok {
		log.Fatalf("invalid price %q", *priceStr)
	}

	gasPrice, ok := new(big.Int).SetString(*gasPriceStr, 10)
	if !ok {
		log.Fatalf("invalid gas price %q", *gasPriceStr)
	}

	txHash := fmt.Sprintf("0x%x", time.Now().UnixNano())
	blockHash := fmt.Sprintf("0x%x", time.Now().UnixNano()*7919)

	entry := storage.ProcessedTx{
		Hash:           txHash,
		OracleName:     oracleName,
		OracleAddress:  oracleAddress,
		Decimals:       decimals,
		BlockNumber:    *blockNumber,
		BlockHash:      blockHash,
		TransactionIdx: *txIndex,
		Price:          price,
		Caller:         *caller,
		GasPrice:       gasPrice,
		ObservedAt:     time.Now().UTC(),
	}

	if err := store.MarkProcessedTx(ctx, entry); err != nil {
		log.Fatalf("enqueue processed tx: %v", err)
	}

	alerts, err := store.FetchPendingAlerts(ctx, 10)
	if err != nil {
		log.Fatalf("fetch pending alerts: %v", err)
	}
	if len(alerts) == 0 {
		log.Fatalf("no pending alerts queued")
	}

	sender := messaging.NewTelegramSender(cfg.Messaging.Telegram.BotToken, cfg.Messaging.Telegram.ChannelID)
	dispatcher := messaging.NewDispatcher(
		store,
		sender,
		log.New(os.Stdout, "[dispatcher] ", log.LstdFlags|log.Lmsgprefix),
		messaging.WithInterval(500*time.Millisecond),
		messaging.WithRetryDelay(500*time.Millisecond),
		messaging.WithBatchSize(5),
	)

	runCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	dispatcher.Run(runCtx)

	remaining, err := store.FetchPendingAlerts(ctx, 10)
	if err != nil {
		log.Printf("fetch pending alerts after run: %v", err)
		return
	}
	if len(remaining) > 0 {
		log.Printf("%d alerts still pending after run", len(remaining))
	} else {
		log.Println("all queued alerts processed")
	}
}

func pickOracle(cfg *config.Config) (string, string, int) {
	for _, project := range cfg.Projects {
		if !project.Enabled {
			continue
		}
		for _, oracle := range project.Oracles {
			if oracle.Enabled {
				return oracle.Name, oracle.Address, oracle.Decimals
			}
		}
	}
	log.Fatalf("no enabled oracle configured")
	return "", "", 0
}
