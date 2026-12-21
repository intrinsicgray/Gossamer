package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

const FileName = "config.json"
const DefaultWidth, DefaultHeight = 1280, 720


type Resolution struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

type Config struct {
	Title      string          `json:"title"`
	Author     string          `json:"author"`
	Version    string          `json:"version,omitempty"`
	Icon       string          `json:"icon,omitempty"`
	Resolution Resolution      `json:"resolution"`
	Fullscreen bool            `json:"fullscreen,omitempty"`
	Data       json.RawMessage `json:"data"`

	raw json.RawMessage			//Original bytes
}


// Parse parses and validates config.json content. Missing resolution dimensions default to 1280x720 and a missing or null "data" defaults to {}.
func Parse(data []byte) (*Config, error) {
	var cfg Config

	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("invalid %s: %w", FileName, err)
	}

	if strings.TrimSpace(cfg.Title) == "" {
		return nil, fmt.Errorf("%s: title must not be empty", FileName)
	}
	if strings.TrimSpace(cfg.Author) == "" {
		return nil, fmt.Errorf("%s: author must not be empty", FileName)
	}

	if cfg.Resolution.Width < 0 {
		return nil, fmt.Errorf("%s: resolution.width must not be negative", FileName)
	}
	if cfg.Resolution.Height < 0 {
		return nil, fmt.Errorf("%s: resolution.height must not be negative", FileName)
	}
	if cfg.Resolution.Width == 0 {
		cfg.Resolution.Width = DefaultWidth
	}
	if cfg.Resolution.Height == 0 {
		cfg.Resolution.Height = DefaultHeight
	}

	if len(bytes.TrimSpace(cfg.Data)) == 0 || bytes.Equal(bytes.TrimSpace(cfg.Data), []byte("null")) {
		cfg.Data = json.RawMessage(`{}`)
	}

	cfg.raw = append(json.RawMessage(nil), data...)
	return &cfg, nil
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", FileName, err)
	}

	return Parse(data)
}

// RawJSON returns the original config.json bytes as passed to Parse, so getConfig() can return the JSON as-is (including the opaque data payload).
func (c *Config) RawJSON() json.RawMessage {
	if len(c.raw) == 0 {
		return nil
	}

	return append(json.RawMessage(nil), c.raw...)
}

// MarshalJSON marshals the original parsed JSON when available, preserving unknown fields and the opaque data payload exactly as written.
// Configs built programmatically are marshalled from their fields.
func (c Config) MarshalJSON() ([]byte, error) {
	if len(c.raw) > 0 {
		return append([]byte(nil), c.raw...), nil
	}
	
	type plain Config
	return json.Marshal(plain(c))
}
