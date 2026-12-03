// Package kerberos provides an HTTP client that authenticates with Kerberos
// using SPNEGO and the user's credential cache.
package kerberos

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

const (
	credentialCacheEnv = "KRB5CCNAME"
	kerberosConfigEnv  = "KRB5_CONFIG"
)

// Doer is the HTTP request interface used by publishers.
type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

// NewClient creates a Kerberos-authenticated HTTP client for serviceURL.
// mode accepts auto, sspi, or ccache.
func NewClient(serviceURL, mode string) (Doer, error) {
	origin, err := serviceOrigin(serviceURL)
	if err != nil {
		return nil, err
	}
	return newPlatformClient(origin, mode)
}

// parseCacheName accepts FILE cache names and plain filesystem paths. Other
// cache backends are deliberately rejected because gokrb5 loads file caches.
func parseCacheName(name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("%s is empty", credentialCacheEnv)
	}
	// A drive-letter prefix (for example C:\cache) is a path, not a
	// credential-cache type.
	if colon := strings.IndexByte(name, ':'); colon >= 0 &&
		!(colon == 1 && isDriveLetter(name[0])) {
		scheme := name[:colon]
		if !strings.EqualFold(scheme, "FILE") {
			return "", fmt.Errorf("unsupported %s cache scheme %q (only FILE is supported)", credentialCacheEnv, scheme)
		}
		name = name[colon+1:]
		if name == "" {
			return "", fmt.Errorf("%s FILE cache path is empty", credentialCacheEnv)
		}
	}
	return name, nil
}

func isDriveLetter(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

func selectBackend(mode string, windows bool) (string, error) {
	switch mode {
	case "", "auto":
		if windows {
			return "sspi", nil
		}
		return "ccache", nil
	case "sspi":
		if !windows {
			return "", fmt.Errorf("Kerberos mode %q is supported only on Windows", mode)
		}
		return "sspi", nil
	case "ccache":
		return "ccache", nil
	default:
		return "", fmt.Errorf("unsupported Kerberos mode %q (expected auto, sspi, or ccache)", mode)
	}
}

func serviceOrigin(serviceURL string) (*url.URL, error) {
	u, err := url.Parse(serviceURL)
	if err != nil {
		return nil, fmt.Errorf("invalid service URL: %w", err)
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme != "https" {
		return nil, fmt.Errorf("service URL must use https for Kerberos publishing")
	}
	hostname := u.Hostname()
	if hostname == "" || u.Host == "" {
		return nil, fmt.Errorf("service URL must have a host")
	}
	return u, nil
}

func sameOrigin(expected, actual *url.URL) bool {
	if expected == nil || actual == nil {
		return false
	}
	return strings.EqualFold(expected.Scheme, actual.Scheme) &&
		strings.EqualFold(expected.Hostname(), actual.Hostname()) &&
		effectivePort(expected) == effectivePort(actual)
}

func effectivePort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	if strings.EqualFold(u.Scheme, "https") {
		return "443"
	}
	return "80"
}
