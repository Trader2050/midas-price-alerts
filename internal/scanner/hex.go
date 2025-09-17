package scanner

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

func parseHexUint64(s string) (uint64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty hex string")
	}
	if !strings.HasPrefix(s, "0x") {
		return 0, fmt.Errorf("hex value must start with 0x: %s", s)
	}
	return strconv.ParseUint(s[2:], 16, 64)
}

func parseHexBigInt(s string) (*big.Int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, fmt.Errorf("empty hex string")
	}
	if !strings.HasPrefix(s, "0x") {
		return nil, fmt.Errorf("hex value must start with 0x: %s", s)
	}
	if s == "0x" {
		return big.NewInt(0), nil
	}

	value := new(big.Int)
	if _, ok := value.SetString(s[2:], 16); !ok {
		return nil, fmt.Errorf("parse big int: %s", s)
	}
	return value, nil
}

func formatHexUint64(v uint64) string {
	return fmt.Sprintf("0x%x", v)
}
