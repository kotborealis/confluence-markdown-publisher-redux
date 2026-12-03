// Package kerberos provides an HTTP client that authenticates with Kerberos
// using SPNEGO and the user's credential cache.
package kerberos

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/jcmturner/gokrb5/v8/client"
	"github.com/jcmturner/gokrb5/v8/config"
	"github.com/jcmturner/gokrb5/v8/credentials"
	"github.com/jcmturner/gokrb5/v8/spnego"
)

const (
	credentialCacheEnv = "KRB5CCNAME"
	kerberosConfigEnv  = "KRB5_CONFIG"
	defaultConfigPath  = "/etc/krb5.conf"
)

// NewClient creates a SPNEGO-enabled HTTP client for the HTTP service at
// serviceURL. The returned client uses Go's default transport, including proxy
// environment variables and the system TLS root certificates.
func NewClient(serviceURL string) (*spnego.Client, error) {
	origin, err := serviceOrigin(serviceURL)
	if err != nil {
		return nil, err
	}

	cacheName, found := os.LookupEnv(credentialCacheEnv)
	if !found {
		cacheName = filepath.Join("/tmp", fmt.Sprintf("krb5cc_%d", os.Getuid()))
	}
	cachePath, err := parseCacheName(cacheName)
	if err != nil {
		return nil, err
	}

	configPath := os.Getenv(kerberosConfigEnv)
	if configPath == "" {
		configPath = defaultConfigPath
	}
	krbConfig, err := config.Load(configPath)
	if err != nil {
		return nil, fmt.Errorf("load Kerberos config: %w", err)
	}
	cache, err := credentials.LoadCCache(cachePath)
	if err != nil {
		return nil, fmt.Errorf("load Kerberos credential cache: %w", err)
	}
	krbClient, err := client.NewFromCCache(cache, krbConfig)
	if err != nil {
		return nil, fmt.Errorf("create Kerberos client from credential cache: %w", err)
	}

	httpClient := &http.Client{
		CheckRedirect: func(req *http.Request, _ []*http.Request) error {
			if !sameOrigin(origin, req.URL) {
				return fmt.Errorf("refusing cross-origin redirect for Kerberos client")
			}
			return nil
		},
	}
	// Let gokrb5 derive the SPN from the request host so DNS CNAME
	// canonicalization works for Confluence aliases.
	return spnego.NewClient(krbClient, httpClient, ""), nil
}

// parseCacheName accepts FILE cache names and plain filesystem paths. Other
// cache backends are deliberately rejected because gokrb5 loads file caches.
func parseCacheName(name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("%s is empty", credentialCacheEnv)
	}
	if colon := strings.IndexByte(name, ':'); colon >= 0 {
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
