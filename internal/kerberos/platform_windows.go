//go:build windows

package kerberos

import (
	"fmt"
	"net/url"
	"os"
)

func newPlatformClient(origin *url.URL, mode string) (Doer, error) {
	backend, err := selectBackend(mode, true)
	if err != nil {
		return nil, err
	}
	switch backend {
	case "sspi":
		return newSSPIClient(origin)
	case "ccache":
		return newCCacheClient(origin)
	}
	panic("unreachable Kerberos backend")
}

func defaultCachePath() string { return "" }

func kerberosConfigPath() (string, error) {
	cache, ok := os.LookupEnv(credentialCacheEnv)
	if !ok || cache == "" {
		return "", fmt.Errorf("%s must be set and non-empty when using Kerberos ccache mode on Windows", credentialCacheEnv)
	}
	config, ok := os.LookupEnv(kerberosConfigEnv)
	if !ok || config == "" {
		return "", fmt.Errorf("%s must be set and non-empty when using Kerberos ccache mode on Windows", kerberosConfigEnv)
	}
	return config, nil
}
