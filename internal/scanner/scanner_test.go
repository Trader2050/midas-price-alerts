package scanner

import (
	"encoding/hex"
	"math/big"
	"testing"
)

func TestDecodeInt256(t *testing.T) {
	cases := []struct {
		hex    string
		expect string
	}{
		{"0000000000000000000000000000000000000000000000000000000000000015", "21"},
		{"fffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff1", "-15"},
	}

	for _, tc := range cases {
		bytes, err := hex.DecodeString(tc.hex)
		if err != nil {
			t.Fatalf("hex decode failed: %v", err)
		}
		out, err := decodeInt256(bytes)
		if err != nil {
			t.Fatalf("decodeInt256 returned error: %v", err)
		}
		if out.String() != tc.expect {
			t.Fatalf("expected %s got %s", tc.expect, out.String())
		}
	}
}

func TestMatchSetRoundDataSafe(t *testing.T) {
	price := big.NewInt(123456789)
	encoded := encodeFunctionCall(setRoundDataSafeSelector, price)

	decoded, ok, err := matchSetRoundDataSafe(encoded)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !ok {
		t.Fatalf("expected selector to match")
	}
	if decoded.Cmp(price) != 0 {
		t.Fatalf("expected %s got %s", price.String(), decoded.String())
	}
}

func encodeFunctionCall(selector []byte, value *big.Int) string {
	buf := make([]byte, 4+32)
	copy(buf[:4], selector)
	payload := value.Bytes()
	copy(buf[36-len(payload):], payload)
	return "0x" + hex.EncodeToString(buf)
}
