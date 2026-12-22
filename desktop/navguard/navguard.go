// Package navguard builds navigation guards for the desktop webview.
//
// A guard allows only URLs whose origin matches the local application URL,
// plus the initial about:blank document. This keeps the webview from loading
// arbitrary remote pages that could otherwise run with the desktop bridge
// injected.
package navguard

import (
	"fmt"
	"net/url"
	"strings"
)

type origin struct {
	scheme string
	host   string
	port   string
}

// New returns a guard that allows navigations to baseURL's origin and to
// about:blank. baseURL must be an absolute http or https URL.
func New(baseURL string) (func(string) bool, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("parse base URL: %w", err)
	}
	base, err := originOf(u)
	if err != nil {
		return nil, fmt.Errorf("invalid base URL %q: %w", baseURL, err)
	}
	return func(raw string) bool {
		return allowed(raw, base)
	}, nil
}

func allowed(raw string, base origin) bool {
	if raw == "" {
		return false
	}
	if strings.EqualFold(raw, "about:blank") {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	o, err := originOf(u)
	if err != nil {
		return false
	}
	return o == base
}

func originOf(u *url.URL) (origin, error) {
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return origin{}, fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return origin{}, fmt.Errorf("missing host")
	}
	port := u.Port()
	if port == "" {
		if scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return origin{scheme: scheme, host: host, port: port}, nil
}
