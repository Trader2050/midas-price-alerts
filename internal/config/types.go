package config

import "time"

// Config is the root configuration tree loaded from TOML.
type Config struct {
	App       AppConfig       `mapstructure:"app"`
	Storage   StorageConfig   `mapstructure:"storage"`
	RPC       RPCConfig       `mapstructure:"rpc"`
	Projects  []ProjectConfig `mapstructure:"projects"`
	Messaging MessagingConfig `mapstructure:"messaging"`
}

// AppConfig holds global application settings.
type AppConfig struct {
	Name         string        `mapstructure:"name"`
	PollInterval time.Duration `mapstructure:"poll_interval"`
	MaxBlockLag  int           `mapstructure:"max_block_lag"`
}

// StorageConfig controls persistence.
type StorageConfig struct {
	DSN string `mapstructure:"dsn"`
}

// RPCConfig contains external Ethereum RPC endpoint definitions.
type RPCConfig struct {
	Endpoints []RPCEndpoint `mapstructure:"endpoints"`
}

// RPCEndpoint describes a single RPC provider.
type RPCEndpoint struct {
	Name    string  `mapstructure:"name"`
	URL     string  `mapstructure:"url"`
	Weight  int     `mapstructure:"weight"`
	MaxRPS  float64 `mapstructure:"max_rps"`
	Enabled *bool   `mapstructure:"enabled"`
}

// ProjectConfig groups oracles under a logical project label.
type ProjectConfig struct {
	Name        string         `mapstructure:"name"`
	Description string         `mapstructure:"description"`
	Enabled     bool           `mapstructure:"enabled"`
	DefaultRPC  string         `mapstructure:"default_rpc"`
	Oracles     []OracleConfig `mapstructure:"oracles"`
}

// OracleConfig captures a single oracle feed that should be observed.
type OracleConfig struct {
	Name     string `mapstructure:"name"`
	Address  string `mapstructure:"address"`
	Decimals int    `mapstructure:"decimals"`
	Enabled  bool   `mapstructure:"enabled"`
}

// MessagingConfig holds outbound notification transports.
type MessagingConfig struct {
	Telegram TelegramConfig `mapstructure:"telegram"`
}

// TelegramConfig describes the Telegram bot/channel settings.
type TelegramConfig struct {
	BotToken     string `mapstructure:"bot_token"`
	BotTokenEnv  string `mapstructure:"bot_token_env"`
	ChannelID    string `mapstructure:"channel_id"`
	ChannelIDEnv string `mapstructure:"channel_id_env"`
	Retry        int    `mapstructure:"retry"`
}
