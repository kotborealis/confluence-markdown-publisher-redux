package kerberos

import (
	"fmt"
	"net/http"
	"net/url"
	"os"

	"github.com/jcmturner/gokrb5/v8/client"
	"github.com/jcmturner/gokrb5/v8/config"
	"github.com/jcmturner/gokrb5/v8/credentials"
	"github.com/jcmturner/gokrb5/v8/spnego"
)

func newCCacheClient(origin *url.URL) (Doer, error) {
	cacheName, found := os.LookupEnv(credentialCacheEnv)
	if !found {
		cacheName = defaultCachePath()
	}
	if cacheName == "" {
		return nil, fmt.Errorf("%s must be set and non-empty when using Kerberos ccache mode", credentialCacheEnv)
	}
	cachePath, err := parseCacheName(cacheName)
	if err != nil {
		return nil, err
	}
	configPath, err := kerberosConfigPath()
	if err != nil {
		return nil, err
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
	httpClient := &http.Client{CheckRedirect: func(req *http.Request, _ []*http.Request) error {
		if !sameOrigin(origin, req.URL) {
			return fmt.Errorf("refusing cross-origin redirect for Kerberos client")
		}
		return nil
	}}
	return spnego.NewClient(krbClient, httpClient, ""), nil
}
