package config

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestParseFullConfig(t *testing.T) {
	input := []byte(`{
  "title": "My Game",
  "author": "Studio",
  "version": "1.2.3",
  "icon": "assets/icon.png",
  "resolution": {"width": 1920, "height": 1080},
  "fullscreen": true,
  "data": {
    "styles": ["base.css"],
    "platforms": ["web", "desktop"],
    "defaultSettings": {"gameplay": {"language": "en"}}
  },
  "extra": "preserved"
}`)

	cfg, err := Parse(input)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	if cfg.Title != "My Game" || cfg.Author != "Studio" || cfg.Version != "1.2.3" || cfg.Icon != "assets/icon.png" {
		t.Errorf("unexpected common fields: %+v", cfg)
	}
	if cfg.Resolution.Width != 1920 || cfg.Resolution.Height != 1080 {
		t.Errorf("resolution = %+v, want 1920x1080", cfg.Resolution)
	}
	if !cfg.Fullscreen {
		t.Error("Fullscreen = false, want true")
	}

	var data struct {
		Styles          []string        `json:"styles"`
		Platforms       []string        `json:"platforms"`
		DefaultSettings json.RawMessage `json:"defaultSettings"`
	}
	if err := json.Unmarshal(cfg.Data, &data); err != nil {
		t.Fatalf("unmarshal data: %v", err)
	}
	if len(data.Styles) != 1 || data.Styles[0] != "base.css" {
		t.Errorf("data.styles = %v", data.Styles)
	}
	if len(data.Platforms) != 2 || data.Platforms[0] != "web" || data.Platforms[1] != "desktop" {
		t.Errorf("data.platforms = %v", data.Platforms)
	}
	if string(data.DefaultSettings) != `{"gameplay": {"language": "en"}}` {
		t.Errorf("defaultSettings = %s", data.DefaultSettings)
	}

	if got := cfg.RawJSON(); string(got) != string(input) {
		t.Errorf("RawJSON not preserved:\n got: %s\nwant: %s", got, input)
	}
	marshalled, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var compacted bytes.Buffer
	if err := json.Compact(&compacted, input); err != nil {
		t.Fatalf("Compact: %v", err)
	}
	if string(marshalled) != compacted.String() {
		t.Errorf("Marshal not preserved:\n got: %s\nwant: %s", marshalled, compacted.String())
	}
}

func TestParseDefaults(t *testing.T) {
	cfg, err := Parse([]byte(`{"title": "T", "author": "A"}`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.Resolution.Width != DefaultWidth || cfg.Resolution.Height != DefaultHeight {
		t.Errorf("default resolution = %+v, want %dx%d", cfg.Resolution, DefaultWidth, DefaultHeight)
	}
	if string(cfg.Data) != "{}" {
		t.Errorf("default data = %q, want {}", cfg.Data)
	}
	if cfg.Fullscreen {
		t.Error("default fullscreen = true, want false")
	}
}

func TestParseResolutionDefaultsPerDimension(t *testing.T) {
	cfg, err := Parse([]byte(`{"title":"T","author":"A","resolution":{"width":0,"height":1080}}`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.Resolution.Width != DefaultWidth || cfg.Resolution.Height != 1080 {
		t.Errorf("resolution = %+v, want %dx1080", cfg.Resolution, DefaultWidth)
	}
}

func TestParseNullDataDefaultsToObject(t *testing.T) {
	cfg, err := Parse([]byte(`{"title":"T","author":"A","data":null}`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if string(cfg.Data) != "{}" {
		t.Errorf("data = %q, want {}", cfg.Data)
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name string
		data string
	}{
		{"invalid json", `{`},
		{"missing title", `{"author":"A"}`},
		{"empty title", `{"title":"   ","author":"A"}`},
		{"missing author", `{"title":"T"}`},
		{"empty author", `{"title":"T","author":""}`},
		{"negative width", `{"title":"T","author":"A","resolution":{"width":-1}}`},
		{"negative height", `{"title":"T","author":"A","resolution":{"height":-1}}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse([]byte(tc.data)); err == nil {
				t.Fatal("Parse succeeded, want error")
			}
		})
	}
}

func TestRawJSONReturnsCopy(t *testing.T) {
	cfg, err := Parse([]byte(`{"title":"T","author":"A"}`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	raw := cfg.RawJSON()
	raw[0] = 'X'
	if got := string(cfg.RawJSON()); got != `{"title":"T","author":"A"}` {
		t.Errorf("RawJSON mutated through returned slice: %s", got)
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	content := `{"title":"Loaded","author":"Auth","data":{"k":1}}`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Title != "Loaded" || cfg.Author != "Auth" {
		t.Errorf("unexpected config: %+v", cfg)
	}
	if string(cfg.RawJSON()) != content {
		t.Errorf("RawJSON = %s, want %s", cfg.RawJSON(), content)
	}

	if _, err := Load(filepath.Join(dir, "missing.json")); err == nil {
		t.Error("Load(missing) succeeded, want error")
	}
}

func TestMarshalProgrammaticConfig(t *testing.T) {
	cfg := &Config{
		Title:      "T",
		Author:     "A",
		Version:    "0.1.0",
		Resolution: Resolution{Width: 800, Height: 600},
		Data:       json.RawMessage(`{"x":true}`),
	}
	out, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(out, &decoded); err != nil {
		t.Fatalf("unmarshal output: %v", err)
	}
	if decoded["title"] != "T" || decoded["author"] != "A" || decoded["version"] != "0.1.0" {
		t.Errorf("unexpected output: %s", out)
	}
}
