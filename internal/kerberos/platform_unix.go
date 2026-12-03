//go:build !windows

package kerberos

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
)

const defaultConfigPath = "/etc/krb5.conf"

func defaultCachePath() string {
	return filepath.Join("/tmp", fmt.Sprintf("krb5cc_%d", currentUID()))
}

func kerberosConfigPath() (string, error) {
	if path := os.Getenv(kerberosConfigEnv); path != "" {
		return path, nil
	}
	return defaultConfigPath, nil
}

func newPlatformClient(origin *url.URL, mode string) (Doer, error) {
	backend, err := selectBackend(mode, false)
	if err != nil {
		return nil, err
	}
	switch backend {
	case "ccache":
		return newCCacheClient(origin)
	}
	panic("unreachable Kerberos backend")
}

func newSSPIClient(*url.URL) (Doer, error) {
	return nil, fmt.Errorf("Kerberos mode %q is supported only on Windows", "sspi")
}
