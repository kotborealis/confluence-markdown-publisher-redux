//go:build windows

package kerberos

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"

	"github.com/alexbrainman/sspi"
	kerberosSSPI "github.com/alexbrainman/sspi/kerberos"
)

const maxSSPIRounds = 5

type sspiDoer struct {
	origin *url.URL
	client *http.Client
}

func newSSPIClient(origin *url.URL) (Doer, error) {
	client := &http.Client{CheckRedirect: func(req *http.Request, _ []*http.Request) error {
		if !sameOrigin(origin, req.URL) {
			return fmt.Errorf("refusing cross-origin redirect for Kerberos client")
		}
		return nil
	}}
	return &sspiDoer{origin: origin, client: client}, nil
}

func (d *sspiDoer) Do(req *http.Request) (*http.Response, error) {
	if req == nil || req.URL == nil || !sameOrigin(d.origin, req.URL) {
		return nil, fmt.Errorf("Kerberos request must use the configured HTTPS origin")
	}
	if req.Body != nil && req.Body != http.NoBody && req.GetBody == nil {
		return nil, fmt.Errorf("Kerberos request body must be replayable")
	}

	credentials, err := kerberosSSPI.AcquireCurrentUserCredentials()
	if err != nil {
		return nil, fmt.Errorf("acquire current-user Kerberos credentials: %w", err)
	}
	defer credentials.Release()

	spn := "HTTP/" + req.URL.Hostname()
	ctx, _, token, err := kerberosSSPI.NewClientContextWithFlags(credentials, spn, sspi.ISC_REQ_CONNECTION)
	if err != nil {
		return nil, fmt.Errorf("start Kerberos authentication: %w", err)
	}
	defer ctx.Release()

	// A Kerberos exchange is always scoped to one request and one context.
	response, err := d.roundTrip(req, token)
	if err != nil {
		return nil, err
	}
	for round := 0; ; round++ {
		if response.StatusCode == http.StatusUnauthorized {
			if round >= maxSSPIRounds {
				response.Body.Close()
				return nil, fmt.Errorf("Kerberos authentication exceeded %d challenge rounds", maxSSPIRounds)
			}
			serverToken, ok, tokenErr := negotiateToken(response.Header)
			if tokenErr != nil || !ok {
				response.Body.Close()
				if tokenErr != nil {
					return nil, tokenErr
				}
				return nil, fmt.Errorf("Confluence returned 401 without a Negotiate token")
			}
			response.Body.Close()
			_, token, err = ctx.Update(serverToken)
			if err != nil {
				return nil, fmt.Errorf("continue Kerberos authentication: %w", err)
			}
			response, err = d.roundTrip(req, token)
			if err != nil {
				return nil, err
			}
			continue
		}

		// TLS endpoint authentication protects the response. SSPI's client
		// context is used only for the outbound Kerberos authentication.
		return response, nil
	}
}

func (d *sspiDoer) roundTrip(req *http.Request, token []byte) (*http.Response, error) {
	replay := req.Clone(req.Context())
	if req.Body != nil && req.Body != http.NoBody {
		body, err := req.GetBody()
		if err != nil {
			return nil, fmt.Errorf("recreate Kerberos request body: %w", err)
		}
		replay.Body = body
	}
	replay.Header = req.Header.Clone()
	replay.Header.Set("Authorization", "Negotiate "+base64.StdEncoding.EncodeToString(token))
	response, err := d.client.Do(replay)
	if err != nil {
		if response != nil && response.Body != nil {
			response.Body.Close()
		}
		return nil, fmt.Errorf("Kerberos HTTP request: %w", err)
	}
	return response, nil
}
