package messaging

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"midas-price-alerts/internal/storage"
)

// TelegramSender posts formatted alerts to a Telegram channel via bot API.
type TelegramSender struct {
	client    *http.Client
	baseURL   string
	token     string
	channelID string
}

// NewTelegramSender constructs a TelegramSender given bot token and channel ID.
func NewTelegramSender(token, channelID string) *TelegramSender {
	return &TelegramSender{
		client:    &http.Client{Timeout: 5 * time.Second},
		baseURL:   "https://api.telegram.org",
		token:     token,
		channelID: channelID,
	}
}

// SendAlert builds a message from the alert and posts it to Telegram.
func (t *TelegramSender) SendAlert(ctx context.Context, alert storage.Alert) error {
	if t.token == "" || t.channelID == "" {
		return fmt.Errorf("telegram sender misconfigured")
	}

	msg := formatAlertMessage(alert)
	endpoint := fmt.Sprintf("%s/bot%s/sendMessage", strings.TrimSuffix(t.baseURL, "/"), t.token)

	form := url.Values{}
	form.Set("chat_id", t.channelID)
	form.Set("text", msg)
	form.Set("parse_mode", "MarkdownV2")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := t.client.Do(req)
	if err != nil {
		return fmt.Errorf("send message: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("telegram returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var apiResp struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&apiResp); err != nil {
		return fmt.Errorf("decode telegram response: %w", err)
	}
	if !apiResp.OK {
		return fmt.Errorf("telegram error: %s", apiResp.Description)
	}

	return nil
}

func formatAlertMessage(alert storage.Alert) string {
	price := parseBigInt(alert.Price)
	prev := parseBigInt(alert.PreviousPrice)
	delta := new(big.Int).Sub(price, prev)
	priceHuman := formatWithDecimals(price, alert.Decimals)
	deltaHuman := formatWithDecimals(delta, alert.Decimals)
	percentHuman := formatPercentage(delta, prev)

	b := &strings.Builder{}
	b.WriteString("*Oracle Update Detected*\n")
	b.WriteString(fmt.Sprintf("• Oracle: `%s`\n", escapeMarkdown(alert.OracleName)))
	b.WriteString(fmt.Sprintf("• Address: `%s`\n", escapeMarkdown(alert.OracleAddress)))
	b.WriteString(fmt.Sprintf("• Block: `%d`\n", alert.BlockNumber))
	b.WriteString(fmt.Sprintf("• Price: `%s`\n", escapeMarkdown(priceHuman)))
	b.WriteString(fmt.Sprintf("• Change: `%s`\n", escapeMarkdown(deltaHuman)))
	if percentHuman != "" {
		b.WriteString(fmt.Sprintf("• Change%%: `%s`\n", escapeMarkdown(percentHuman)))
	}
	b.WriteString(fmt.Sprintf("• Tx: [`%s`](https://etherscan.io/tx/%s)\n", alert.TxHash, alert.TxHash))
	return b.String()
}

func escapeMarkdown(s string) string {
	replacer := strings.NewReplacer(
		"_", "\\_",
		"*", "\\*",
		"[", "\\[",
		"]", "\\]",
		"(", "\\(",
		")", "\\)",
		"~", "\\~",
		"`", "\\`",
		">", "\\>",
		"#", "\\#",
		"+", "\\+",
		"-", "\\-",
		"=", "\\=",
		"|", "\\|",
		"{", "\\{",
		"}", "\\}",
		".", "\\.",
		"!", "\\!",
	)
	return replacer.Replace(s)
}

func parseBigInt(raw string) *big.Int {
	if strings.TrimSpace(raw) == "" {
		return big.NewInt(0)
	}
	value, ok := new(big.Int).SetString(raw, 10)
	if !ok {
		return big.NewInt(0)
	}
	return value
}

func formatWithDecimals(value *big.Int, decimals int) string {
	if value == nil {
		return "0"
	}
	if decimals <= 0 {
		return value.String()
	}

	sign := ""
	abs := value
	if value.Sign() < 0 {
		abs = new(big.Int).Neg(value)
		sign = "-"
	}

	denominator := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil)
	intPart, fracPart := new(big.Int).QuoRem(abs, denominator, new(big.Int))
	if fracPart.Sign() == 0 {
		return sign + intPart.String()
	}
	fracStr := fracPart.String()
	if len(fracStr) < decimals {
		fracStr = strings.Repeat("0", decimals-len(fracStr)) + fracStr
	}
	fracStr = strings.TrimRight(fracStr, "0")
	if fracStr == "" {
		return sign + intPart.String()
	}
	return sign + intPart.String() + "." + fracStr
}

func formatPercentage(delta, previous *big.Int) string {
	if previous == nil || previous.Sign() == 0 {
		return ""
	}
	ratio := new(big.Rat).SetFrac(delta, previous)
	ratioFloat, _ := ratio.Float64()
	return fmt.Sprintf("%+.2f%%", ratioFloat*100)
}
