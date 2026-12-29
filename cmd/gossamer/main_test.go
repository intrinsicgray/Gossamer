package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runCLI(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	cmd := newRootCmd()
	var out, errBuf bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errBuf)
	cmd.SetArgs(args)
	err = cmd.Execute()
	return out.String(), errBuf.String(), err
}

func TestDeriveName(t *testing.T) {
	tests := []struct {
		title, want string
	}{
		{"My Game", "my-game"},
		{"  Hello World  ", "hello-world"},
		{"A/B:C", "a_b_c"},
		{"Already-Safe", "already-safe"},
	}
	for _, tc := range tests {
		if got := deriveName(tc.title); got != tc.want {
			t.Errorf("deriveName(%q) = %q, want %q", tc.title, got, tc.want)
		}
	}
}

func TestHelp(t *testing.T) {
	out, _, err := runCLI(t, "--help")
	if err != nil {
		t.Fatalf("--help: %v", err)
	}
	for _, want := range []string{"serve", "build", "Usage:"} {
		if !strings.Contains(out, want) {
			t.Errorf("help output missing %q:\n%s", want, out)
		}
	}

	out, _, err = runCLI(t, "serve", "--help")
	if err != nil {
		t.Fatalf("serve --help: %v", err)
	}
	for _, flag := range []string{"--dir", "--port", "--no-browser-open", "--no-reload", "--verbose"} {
		if !strings.Contains(out, flag) {
			t.Errorf("serve --help missing %q:\n%s", flag, out)
		}
	}
	if strings.Contains(out, "--open") {
		t.Errorf("serve --help should not expose --open:\n%s", out)
	}
}

func TestServeHandlerRespectsIgnoreFile(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		".gossamerignore": "secret.txt\nprivate/\n",
		"index.html":      "index",
		"secret.txt":      "secret",
		"private/a.txt":   "a",
	}
	for name, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	handler, err := newServeHandler(dir)
	if err != nil {
		t.Fatalf("newServeHandler: %v", err)
	}

	tests := []struct {
		path string
		want int
	}{
		{"/index.html", http.StatusOK},
		{"/", http.StatusOK},
		{"/secret.txt", http.StatusNotFound},
		{"/private/a.txt", http.StatusNotFound},
		{"/private/", http.StatusNotFound},
		{"/.gossamerignore", http.StatusNotFound},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, tt.path, nil)
		req.Host = "127.0.0.1"
		handler.ServeHTTP(rec, req)
		if rec.Code != tt.want {
			t.Errorf("GET %s = %d, want %d", tt.path, rec.Code, tt.want)
		}
	}
}

func TestUnknownFlag(t *testing.T) {
	_, _, err := runCLI(t, "serve", "--prot", "8080")
	if err == nil {
		t.Fatal("unknown flag succeeded, want error")
	}
	if !strings.Contains(err.Error(), "unknown flag") {
		t.Errorf("error = %v, want unknown flag", err)
	}
}

func TestBuildErrors(t *testing.T) {
	t.Run("missing dir", func(t *testing.T) {
		if _, _, err := runCLI(t, "build", "--dir", filepath.Join(t.TempDir(), "nope")); err == nil {
			t.Fatal("build with missing dir succeeded, want error")
		}
	})

	t.Run("unsupported target", func(t *testing.T) {
		dir := t.TempDir()
		cfg := `{"title":"My App","author":"Studio"}`
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfg), 0o644); err != nil {
			t.Fatal(err)
		}
		_, _, err := runCLI(t, "build", "--dir", dir, "--out", t.TempDir(), "--target", "darwin-arm64")
		if err == nil {
			t.Fatal("build with unsupported target succeeded, want error")
		}
		if !strings.Contains(err.Error(), "linux-x64") {
			t.Errorf("error = %v, want supported target list", err)
		}
	})

	t.Run("missing config desktop", func(t *testing.T) {
		dir := t.TempDir()
		if _, _, err := runCLI(t, "build", "--dir", dir, "--out", t.TempDir()); err == nil {
			t.Fatal("desktop build without config succeeded, want error")
		}
	})
}
