package navguard

import "testing"

func TestNew(t *testing.T) {
	guard, err := New("http://127.0.0.1:41234/")
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	allowed := []string{
		"http://127.0.0.1:41234/",
		"http://127.0.0.1:41234/index.html?x=1#top",
		"http://127.0.0.1:41234/a/b",
		"http://127.0.0.1:41234",
		"about:blank",
	}
	for _, raw := range allowed {
		if !guard(raw) {
			t.Errorf("guard(%q) = false, want true", raw)
		}
	}

	blocked := []string{
		"",
		"https://example.com/",
		"http://127.0.0.1:41235/",
		"http://127.0.0.1/",
		"http://localhost:41234/",
		"http://127.0.0.1.evil.example:41234/",
		"http://127.0.0.1:41234@evil.example/",
		"javascript:alert(1)",
		"data:text/html,<h1>x</h1>",
		"file:///etc/passwd",
		"blob:http://127.0.0.1:41234/1234",
		"about:srcdoc",
		"/relative",
	}
	for _, raw := range blocked {
		if guard(raw) {
			t.Errorf("guard(%q) = true, want false", raw)
		}
	}
}

func TestNewNormalizesDefaultPorts(t *testing.T) {
	for _, tc := range []struct {
		base string
		raw  string
		want bool
	}{
		{"http://example.test/", "http://example.test:80/x", true},
		{"http://example.test:80/", "http://example.test/x", true},
		{"https://example.test/", "https://example.test:443/x", true},
		{"https://example.test:443/", "https://example.test/x", true},
		{"http://example.test/", "https://example.test/", false},
		{"HTTP://Example.TEST:8080/", "http://example.test:8080/", true},
	} {
		guard, err := New(tc.base)
		if err != nil {
			t.Fatalf("New(%q): %v", tc.base, err)
		}
		if got := guard(tc.raw); got != tc.want {
			t.Errorf("guard about New(%q)(%q) = %v, want %v", tc.base, tc.raw, got, tc.want)
		}
	}
}

func TestNewRejectsInvalidBase(t *testing.T) {
	for _, base := range []string{
		"",
		"/relative",
		"file:///tmp/index.html",
		"http:///",
		"://bad",
	} {
		if _, err := New(base); err == nil {
			t.Errorf("New(%q) succeeded, want error", base)
		}
	}
}
