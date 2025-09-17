package scanner

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/sha3"

	"midas-price-alerts/internal/config"
	"midas-price-alerts/internal/storage"
)

const (
	setRoundDataSafeSignature = "setRoundDataSafe(int256)"
)

var (
	setRoundDataSafeSelector = mustComputeSelector(setRoundDataSafeSignature)
)

// Scanner polls Ethereum RPC endpoints for oracle update transactions.
type Scanner struct {
	cfg        *config.Config
	rpcPool    *Pool
	store      storage.ProcessedTxStore
	httpClient *http.Client
	logger     *log.Logger

	pollInterval time.Duration
	currentBlock uint64

	oracleLookup map[string]oracleMeta
	mu           sync.Mutex
}

type oracleMeta struct {
	Name     string
	Address  string
	Decimals int
}

// New creates a scanner using the provided config, RPC pool and persistence store.
func New(cfg *config.Config, store storage.ProcessedTxStore, logger *log.Logger) (*Scanner, error) {
	if store == nil {
		return nil, errors.New("store cannot be nil")
	}

	pool, err := newPool(cfg.RPC.Endpoints)
	if err != nil {
		return nil, err
	}

	lookup := make(map[string]oracleMeta)
	for _, project := range cfg.Projects {
		if !project.Enabled {
			continue
		}
		for _, oracle := range project.Oracles {
			if !oracle.Enabled {
				continue
			}
			addr := strings.ToLower(oracle.Address)
			lookup[addr] = oracleMeta{Name: oracle.Name, Address: addr, Decimals: oracle.Decimals}
		}
	}
	if len(lookup) == 0 {
		return nil, errors.New("no enabled oracles configured")
	}

	if logger == nil {
		logger = log.Default()
	}

	pollInterval := cfg.App.PollInterval
	if pollInterval <= 0 {
		pollInterval = 10 * time.Second
	}

	return &Scanner{
		cfg:          cfg,
		rpcPool:      pool,
		store:        store,
		httpClient:   &http.Client{Timeout: 5 * time.Second},
		logger:       logger,
		pollInterval: pollInterval,
		oracleLookup: lookup,
	}, nil
}

// Run starts the main polling loop until the context is cancelled.
func (s *Scanner) Run(ctx context.Context) error {
	if err := s.primeCurrentBlock(ctx); err != nil {
		return err
	}

	ticker := time.NewTicker(s.pollInterval)
	defer ticker.Stop()

	s.logger.Printf("scanner starting at block %d", s.currentBlock)

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			s.pollOnce(ctx)
		}
	}
}

func (s *Scanner) primeCurrentBlock(ctx context.Context) error {
	endpoint := s.rpcPool.Next()
	if endpoint == nil {
		return errors.New("no RPC endpoints available")
	}
	blockNumber, err := s.getBlockNumber(ctx, endpoint)
	if err != nil {
		s.rpcPool.ReportFailure(endpoint.Name, err)
		return fmt.Errorf("fetch initial block number: %w", err)
	}
	s.currentBlock = blockNumber
	s.rpcPool.ReportSuccess(endpoint.Name, blockNumber)
	return nil
}

func (s *Scanner) pollOnce(ctx context.Context) {
	endpoint := s.rpcPool.Next()
	if endpoint == nil {
		s.logger.Printf("no RPC endpoint available, backing off for %s", s.pollInterval)
		return
	}

	blockNumber, err := s.getBlockNumber(ctx, endpoint)
	if err != nil {
		s.logger.Printf("rpc %s block number error: %v", endpoint.Name, err)
		s.rpcPool.ReportFailure(endpoint.Name, err)
		return
	}

	if blockNumber <= s.currentBlock {
		s.logger.Printf("rpc %s at block %d (<= current %d), skipping", endpoint.Name, blockNumber, s.currentBlock)
		s.rpcPool.ReportSuccess(endpoint.Name, blockNumber)
		return
	}

	if s.cfg.App.MaxBlockLag > 0 && s.currentBlock > 0 && blockNumber+uint64(s.cfg.App.MaxBlockLag) < s.currentBlock {
		s.logger.Printf("rpc %s lagging too far behind (block %d vs current %d)", endpoint.Name, blockNumber, s.currentBlock)
		s.rpcPool.ReportFailure(endpoint.Name, fmt.Errorf("endpoint lag"))
		return
	}

	for next := s.currentBlock + 1; next <= blockNumber; next++ {
		if err := s.processBlock(ctx, endpoint, next); err != nil {
			s.logger.Printf("process block %d via %s failed: %v", next, endpoint.Name, err)
			s.rpcPool.ReportFailure(endpoint.Name, err)
			return
		}
		s.currentBlock = next
	}

	s.rpcPool.ReportSuccess(endpoint.Name, blockNumber)
}

func (s *Scanner) processBlock(ctx context.Context, endpoint *Endpoint, number uint64) error {
	block, err := s.getBlock(ctx, endpoint, number)
	if err != nil {
		s.rpcPool.ReportFailure(endpoint.Name, err)
		return err
	}

	s.rpcPool.ReportSuccess(endpoint.Name, block.Number)

	if block.Number != number {
		return fmt.Errorf("unexpected block number: got %d expected %d", block.Number, number)
	}

	processed := 0
	for idx, tx := range block.Transactions {
		if tx.To == "" {
			continue
		}
		oracle, ok := s.oracleLookup[strings.ToLower(tx.To)]
		if !ok {
			continue
		}
		price, match, err := matchSetRoundDataSafe(tx.Input)
		if err != nil {
			s.logger.Printf("tx %s decode error: %v", tx.Hash, err)
			continue
		}
		if !match {
			continue
		}

		already, err := s.store.HasProcessedTx(ctx, tx.Hash)
		if err != nil {
			return fmt.Errorf("check processed tx: %w", err)
		}
		if already {
			continue
		}

		entry := storage.ProcessedTx{
			Hash:           tx.Hash,
			OracleName:     oracle.Name,
			OracleAddress:  oracle.Address,
			Decimals:       oracle.Decimals,
			BlockNumber:    block.Number,
			BlockHash:      block.Hash,
			TransactionIdx: uint(idx),
			Price:          price,
			Caller:         tx.From,
			GasPrice:       tx.GasPrice,
			ObservedAt:     time.Now().UTC(),
		}
		if err := s.store.MarkProcessedTx(ctx, entry); err != nil {
			return fmt.Errorf("mark processed tx: %w", err)
		}
		processed++
		s.logger.Printf("processed oracle update %s (price=%s) in block %d", tx.Hash, price.String(), block.Number)
	}

	if processed == 0 {
		s.logger.Printf("block %d contained no oracle updates", block.Number)
	}

	return nil
}

func (s *Scanner) getBlockNumber(ctx context.Context, endpoint *Endpoint) (uint64, error) {
	var result string
	if err := s.rpcCall(ctx, endpoint, "eth_blockNumber", []any{}, &result); err != nil {
		return 0, err
	}
	return parseHexUint64(result)
}

func (s *Scanner) getBlock(ctx context.Context, endpoint *Endpoint, number uint64) (*Block, error) {
	var rpcBlock rpcBlock
	if err := s.rpcCall(ctx, endpoint, "eth_getBlockByNumber", []any{formatHexUint64(number), true}, &rpcBlock); err != nil {
		return nil, err
	}
	return rpcBlock.toBlock()
}

func (s *Scanner) rpcCall(ctx context.Context, endpoint *Endpoint, method string, params []any, result any) error {
	payload := requestPayload{JSONRPC: "2.0", ID: time.Now().UnixNano(), Method: method, Params: params}
	return callJSONRPC(ctx, s.httpClient, endpoint.URL, payload, result)
}

func mustComputeSelector(signature string) []byte {
	d := sha3.NewLegacyKeccak256()
	d.Write([]byte(signature))
	sum := d.Sum(nil)
	return sum[:4]
}

func matchSetRoundDataSafe(input string) (*big.Int, bool, error) {
	if len(input) < 10 || !strings.HasPrefix(input, "0x") {
		return nil, false, nil
	}
	decoded, err := hex.DecodeString(input[2:])
	if err != nil {
		return nil, false, err
	}
	if len(decoded) < 4 {
		return nil, false, nil
	}
	selector := decoded[:4]
	if !matchesSelector(selector, setRoundDataSafeSelector) {
		return nil, false, nil
	}
	if len(decoded) < 36 {
		return nil, false, fmt.Errorf("input too short for int256 payload")
	}
	price, err := decodeInt256(decoded[4:36])
	if err != nil {
		return nil, false, err
	}
	return price, true, nil
}

func matchesSelector(got []byte, expected []byte) bool {
	if len(got) != len(expected) {
		return false
	}
	for i := range got {
		if got[i] != expected[i] {
			return false
		}
	}
	return true
}

// ProcessBlock fetches and processes a specific block number once using the next available endpoint.
// It is intended for manual backfills or integration tests where a single block needs to be scanned on demand.
func (s *Scanner) ProcessBlock(ctx context.Context, number uint64) error {
	available := s.rpcPool.Snapshot()
	if len(available) == 0 {
		return errors.New("no RPC endpoints available")
	}
	tried := make(map[string]struct{}, len(available))
	var lastErr error
	for len(tried) < len(available) {
		endpoint := s.rpcPool.Next()
		if endpoint == nil {
			break
		}
		if _, seen := tried[endpoint.Name]; seen {
			break
		}
		lastErr = s.processBlock(ctx, endpoint, number)
		if lastErr == nil {
			return nil
		}
		tried[endpoint.Name] = struct{}{}
	}
	if lastErr == nil {
		return errors.New("no RPC endpoints available")
	}
	return lastErr
}

func decodeInt256(data []byte) (*big.Int, error) {
	if len(data) != 32 {
		return nil, fmt.Errorf("int256 must be 32 bytes, got %d", len(data))
	}
	value := new(big.Int).SetBytes(data)
	if data[0]&0x80 != 0 {
		// two's complement for negative numbers
		max := new(big.Int).Lsh(big.NewInt(1), 256)
		value.Sub(value, max)
	}
	return value, nil
}
