package config

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/mitchellh/mapstructure"
	"github.com/spf13/viper"
)

// Load reads the TOML configuration from path and validates it.
func Load(path string) (*Config, error) {
	v := viper.New()
	v.SetConfigFile(path)
	v.SetConfigType("toml")

	setDefaults(v)

	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_", "-", "_"))
	v.AutomaticEnv()

	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	var cfg Config
	if err := v.Unmarshal(&cfg, func(dc *mapstructure.DecoderConfig) {
		dc.DecodeHook = mapstructure.ComposeDecodeHookFunc(
			mapstructure.StringToTimeDurationHookFunc(),
		)
	}); err != nil {
		return nil, fmt.Errorf("unmarshal config: %w", err)
	}

	cfg.applyDefaults()
	cfg.resolveEnv()

	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return &cfg, nil
}

func setDefaults(v *viper.Viper) {
	v.SetDefault("app.poll_interval", "15s")
	v.SetDefault("app.max_block_lag", 12)
	v.SetDefault("messaging.telegram.retry", 3)
}

func (c *Config) applyDefaults() {
	if c.App.PollInterval <= 0 {
		c.App.PollInterval = 15 * time.Second
	}
	if c.App.MaxBlockLag < 0 {
		c.App.MaxBlockLag = 0
	}
	for i := range c.RPC.Endpoints {
		if c.RPC.Endpoints[i].Weight <= 0 {
			c.RPC.Endpoints[i].Weight = 1
		}
		if c.RPC.Endpoints[i].Enabled == nil {
			c.RPC.Endpoints[i].Enabled = boolPtr(true)
		}
	}
	if c.Messaging.Telegram.Retry <= 0 {
		c.Messaging.Telegram.Retry = 3
	}
}

func (c *Config) resolveEnv() {
	tg := &c.Messaging.Telegram
	if tg.BotToken == "" && tg.BotTokenEnv != "" {
		if v := strings.TrimSpace(os.Getenv(tg.BotTokenEnv)); v != "" {
			tg.BotToken = v
		}
	}
	if tg.ChannelID == "" && tg.ChannelIDEnv != "" {
		if v := strings.TrimSpace(os.Getenv(tg.ChannelIDEnv)); v != "" {
			tg.ChannelID = v
		}
	}
}

func boolPtr(v bool) *bool {
	return &v
}

// Validate performs basic sanity checks on the configuration tree.
func (c *Config) Validate() error {
	if strings.TrimSpace(c.App.Name) == "" {
		return fmt.Errorf("app.name must be provided")
	}
	if c.App.PollInterval <= 0 {
		return fmt.Errorf("app.poll_interval must be greater than zero")
	}
	if c.App.MaxBlockLag < 0 {
		return fmt.Errorf("app.max_block_lag cannot be negative")
	}
	if strings.TrimSpace(c.Storage.DSN) == "" {
		return fmt.Errorf("storage.dsn must be provided")
	}
	if len(c.RPC.Endpoints) == 0 {
		return fmt.Errorf("rpc.endpoints cannot be empty")
	}

	endpointNames := make(map[string]struct{}, len(c.RPC.Endpoints))
	activeEndpoints := 0
	for _, ep := range c.RPC.Endpoints {
		name := strings.TrimSpace(ep.Name)
		if name == "" {
			return fmt.Errorf("rpc endpoint name cannot be empty")
		}
		if _, exists := endpointNames[name]; exists {
			return fmt.Errorf("duplicate rpc endpoint name %q", name)
		}
		endpointNames[name] = struct{}{}

		if strings.TrimSpace(ep.URL) == "" {
			return fmt.Errorf("rpc endpoint %q missing url", name)
		}
		if ep.Weight <= 0 {
			return fmt.Errorf("rpc endpoint %q weight must be positive", name)
		}
		if ep.MaxRPS < 0 {
			return fmt.Errorf("rpc endpoint %q max_rps cannot be negative", name)
		}
		if ep.Enabled == nil || *ep.Enabled {
			activeEndpoints++
		}
	}
	if activeEndpoints == 0 {
		return fmt.Errorf("at least one rpc endpoint must be enabled")
	}

	if len(c.Projects) == 0 {
		return fmt.Errorf("projects must contain at least one project definition")
	}

	for _, project := range c.Projects {
		if strings.TrimSpace(project.Name) == "" {
			return fmt.Errorf("project name cannot be empty")
		}
		if project.DefaultRPC != "" {
			if _, ok := endpointNames[project.DefaultRPC]; !ok {
				return fmt.Errorf("project %q references unknown default_rpc %q", project.Name, project.DefaultRPC)
			}
		}
		if len(project.Oracles) == 0 {
			return fmt.Errorf("project %q must define at least one oracle", project.Name)
		}
		for _, oracle := range project.Oracles {
			if err := validateOracle(project.Name, oracle); err != nil {
				return err
			}
		}
	}

	tg := c.Messaging.Telegram
	if tg.BotToken == "" && tg.BotTokenEnv == "" {
		return fmt.Errorf("messaging.telegram requires bot_token or bot_token_env")
	}
	if tg.ChannelID == "" && tg.ChannelIDEnv == "" {
		return fmt.Errorf("messaging.telegram requires channel_id or channel_id_env")
	}
	if tg.Retry < 0 {
		return fmt.Errorf("messaging.telegram.retry cannot be negative")
	}

	return nil
}

func validateOracle(project string, oracle OracleConfig) error {
	if strings.TrimSpace(oracle.Name) == "" {
		return fmt.Errorf("project %q has oracle with empty name", project)
	}
	addr := strings.TrimSpace(oracle.Address)
	if addr == "" {
		return fmt.Errorf("project %q oracle %q missing address", project, oracle.Name)
	}
	if !strings.HasPrefix(addr, "0x") || len(addr) != 42 {
		return fmt.Errorf("project %q oracle %q address %q must be a 20-byte hex string", project, oracle.Name, oracle.Address)
	}
	if oracle.Decimals < 0 {
		return fmt.Errorf("project %q oracle %q decimals must be non-negative", project, oracle.Name)
	}
	return nil
}
