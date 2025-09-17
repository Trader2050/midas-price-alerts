package scanner

import (
	"fmt"
	"math/big"
)

type rpcBlock struct {
	Number       string           `json:"number"`
	Hash         string           `json:"hash"`
	Timestamp    string           `json:"timestamp"`
	Transactions []rpcTransaction `json:"transactions"`
}

type rpcTransaction struct {
	Hash                 string  `json:"hash"`
	From                 string  `json:"from"`
	To                   *string `json:"to"`
	Input                string  `json:"input"`
	GasPrice             string  `json:"gasPrice"`
	MaxFeePerGas         string  `json:"maxFeePerGas"`
	MaxPriorityFeePerGas string  `json:"maxPriorityFeePerGas"`
}

type Block struct {
	Number       uint64
	Hash         string
	Timestamp    uint64
	Transactions []Transaction
}

type Transaction struct {
	Hash     string
	From     string
	To       string
	Input    string
	GasPrice *big.Int
}

func (b rpcBlock) toBlock() (*Block, error) {
	number, err := parseHexUint64(b.Number)
	if err != nil {
		return nil, fmt.Errorf("parse block number: %w", err)
	}
	timestamp, err := parseHexUint64(b.Timestamp)
	if err != nil {
		return nil, fmt.Errorf("parse block timestamp: %w", err)
	}

	out := &Block{
		Number:    number,
		Hash:      b.Hash,
		Timestamp: timestamp,
	}

	for _, rpcTx := range b.Transactions {
		to := ""
		if rpcTx.To != nil {
			to = *rpcTx.To
		}

		priceHex := priorityValue(rpcTx.GasPrice, rpcTx.MaxFeePerGas, rpcTx.MaxPriorityFeePerGas)
		var gasPrice *big.Int
		if priceHex != "" {
			gasPrice, err = parseHexBigInt(priceHex)
			if err != nil {
				return nil, fmt.Errorf("parse gas price for tx %s: %w", rpcTx.Hash, err)
			}
		}

		out.Transactions = append(out.Transactions, Transaction{
			Hash:     rpcTx.Hash,
			From:     rpcTx.From,
			To:       to,
			Input:    rpcTx.Input,
			GasPrice: gasPrice,
		})
	}

	return out, nil
}

func priorityValue(values ...string) string {
	for _, v := range values {
		if v != "" && v != "0x" {
			return v
		}
	}
	return ""
}
