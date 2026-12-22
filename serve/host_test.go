package serve

import "testing"

func TestNormalizeHost(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"127.0.0.1", "127.0.0.1"},
		{"127.0.0.1:8080", "127.0.0.1"},
		{"LocalHost:1234", "localhost"},
		{"localhost.", "localhost"},
		{"[::1]:8080", "::1"},
		{"[::1]", "::1"},
		{"::1", "::1"},
		{"myapp.local:80", "myapp.local"},
		{"", ""},
	}
	for _, tc := range tests {
		if got := normalizeHost(tc.in); got != tc.want {
			t.Errorf("normalizeHost(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestHostAllowed(t *testing.T) {
	allowed := []string{"myapp.local"}
	tests := []struct {
		host string
		want bool
	}{
		{"127.0.0.1:4321", true},
		{"localhost:4321", true},
		{"LOCALHOST", true},
		{"[::1]:4321", true},
		{"10.0.0.2:80", true},
		{"myapp.local", true},
		{"myapp.local:9999", true},
		{"evil.example", false},
		{"evil.example:4321", false},
		{"", false},
	}
	for _, tc := range tests {
		if got := hostAllowed(tc.host, allowed); got != tc.want {
			t.Errorf("hostAllowed(%q) = %v, want %v", tc.host, got, tc.want)
		}
	}
}
