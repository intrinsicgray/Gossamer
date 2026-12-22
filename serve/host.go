package serve

import (
	"net"
	"net/http"
	"strings"
)

// validateHost wraps next with a Host header guard. Requests whose Host is not
// the bind host, a loopback name, an IP literal or one of extraHosts are
// rejected with 403, which prevents DNS rebinding attacks against the local
// server.
func validateHost(next http.Handler, bindHost string, extraHosts []string) http.Handler {
	allowed := make([]string, 0, len(extraHosts)+1)
	for _, host := range extraHosts {
		if host = normalizeHost(host); host != "" {
			allowed = append(allowed, host)
		}
	}
	if host := normalizeHost(bindHost); host != "" && !isWildcardHost(host) {
		allowed = append(allowed, host)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hostAllowed(r.Host, allowed) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func hostAllowed(hostport string, allowed []string) bool {
	host := normalizeHost(hostport)
	if host == "" {
		return false
	}
	if net.ParseIP(host) != nil {
		return true
	}
	if host == "localhost" {
		return true
	}
	for _, candidate := range allowed {
		if host == candidate {
			return true
		}
	}
	return false
}

// normalizeHost extracts the hostname from host or host:port, lowercases it
// and removes a trailing dot.
func normalizeHost(hostport string) string {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	} else if strings.HasPrefix(hostport, "[") && strings.HasSuffix(hostport, "]") {
		host = hostport[1 : len(hostport)-1]
	}
	host = strings.TrimSuffix(host, ".")
	return strings.ToLower(host)
}

func isWildcardHost(host string) bool {
	return host == "0.0.0.0" || host == "::" || host == "*"
}
