// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package pfsense

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"sort"
	"strings"
	"syscall"
)

// failureMessage turns an error into the user-facing message of the
// snapshot, with the wording of the Node.js implementation.
func failureMessage(err error) string {
	if isInvalid(err) {
		return "pfSense API returned an invalid response: " + err.Error()
	}
	var re *requestError
	if errors.As(err, &re) && re.err == nil {
		return fmt.Sprintf("pfSense API returned HTTP %d", re.status)
	}

	var dnsErr *net.DNSError
	var certErr *tls.CertificateVerificationError
	var unknownAuthority x509.UnknownAuthorityError
	var hostnameErr x509.HostnameError
	var invalidCert x509.CertificateInvalidError
	var netErr net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded),
		errors.As(err, &netErr) && netErr.Timeout():
		return "pfSense API request timed out"
	case errors.As(err, &dnsErr) && dnsErr.IsNotFound:
		return "Could not resolve the pfSense hostname"
	case errors.As(err, &dnsErr):
		return "Temporary DNS lookup failure for the pfSense hostname"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "pfSense connection was refused"
	case errors.Is(err, syscall.ECONNRESET):
		return "pfSense connection was reset"
	case errors.Is(err, syscall.ENETUNREACH):
		return "pfSense network is unreachable"
	case errors.Is(err, syscall.EHOSTUNREACH):
		return "pfSense host is unreachable"
	case errors.As(err, &certErr), errors.As(err, &unknownAuthority), errors.As(err, &hostnameErr),
		errors.As(err, &invalidCert):
		return "pfSense TLS certificate validation failed"
	}
	return "pfSense API request failed"
}

var sensitiveField = regexp.MustCompile(`(?i)api.?key|authorization|password|token|secret|credential|cookie`)

const (
	maxLogString = 2000
	maxLogItems  = 50
	maxLogDepth  = 5
)

// sanitize prepares a value for the log: the API key is replaced in every
// string, values of sensitive keys are redacted, strings, lists and maps
// are truncated.
func sanitize(v any, apiKey string, depth int) any {
	switch t := v.(type) {
	case string:
		if apiKey != "" {
			t = strings.ReplaceAll(t, apiKey, "[REDACTED]")
		}
		if len(t) > maxLogString {
			t = t[:maxLogString] + "… [truncated]"
		}
		return t
	case []any:
		if depth >= maxLogDepth {
			return "[truncated]"
		}
		n := min(len(t), maxLogItems)
		out := make([]any, n)
		for i := range n {
			out[i] = sanitize(t[i], apiKey, depth+1)
		}
		return out
	case map[string]any:
		if depth >= maxLogDepth {
			return "[truncated]"
		}
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if len(keys) > maxLogItems {
			keys = keys[:maxLogItems]
		}
		out := make(map[string]any, len(keys))
		for _, k := range keys {
			if sensitiveField.MatchString(k) {
				out[k] = "[REDACTED]"
			} else {
				out[k] = sanitize(t[k], apiKey, depth+1)
			}
		}
		return out
	default:
		return v
	}
}
