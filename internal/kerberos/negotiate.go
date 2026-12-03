package kerberos

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
)

// negotiateToken finds the Negotiate challenge among the challenges in all
// WWW-Authenticate values. Commas inside quoted auth parameters are not
// challenge separators.
func negotiateToken(header http.Header) ([]byte, bool, error) {
	for _, value := range header.Values("WWW-Authenticate") {
		start := 0
		quoted, escaped := false, false
		for i := 0; i <= len(value); i++ {
			if i < len(value) {
				c := value[i]
				if quoted {
					if escaped {
						escaped = false
					} else if c == '\\' {
						escaped = true
					} else if c == '"' {
						quoted = false
					}
					continue
				}
				if c == '"' {
					quoted = true
					continue
				}
				if c != ',' {
					continue
				}
			}

			if token, found, err := parseNegotiateChallenge(value[start:i]); found || err != nil {
				return token, found, err
			}
			start = i + 1
		}
	}
	return nil, false, nil
}

func parseNegotiateChallenge(challenge string) ([]byte, bool, error) {
	challenge = strings.TrimSpace(challenge)
	if challenge == "" {
		return nil, false, nil
	}
	schemeEnd := 0
	for schemeEnd < len(challenge) && isTokenCharacter(challenge[schemeEnd]) {
		schemeEnd++
	}
	if schemeEnd == 0 || (schemeEnd < len(challenge) && challenge[schemeEnd] != ' ' && challenge[schemeEnd] != '\t') {
		return nil, false, nil
	}
	if !strings.EqualFold(challenge[:schemeEnd], "Negotiate") {
		return nil, false, nil
	}
	credentials := strings.TrimSpace(challenge[schemeEnd:])
	if credentials == "" {
		return nil, true, fmt.Errorf("Negotiate challenge did not include a token")
	}
	// A Negotiate challenge carries a single token68, not a list of parameters
	// or multiple whitespace-separated values.
	for i := 0; i < len(credentials); i++ {
		if !isToken68Character(credentials[i]) {
			return nil, true, fmt.Errorf("malformed Negotiate challenge token")
		}
	}
	token, err := base64.StdEncoding.DecodeString(credentials)
	if err != nil {
		// Some servers omit base64 padding.
		token, err = base64.RawStdEncoding.DecodeString(credentials)
	}
	if err != nil {
		return nil, true, fmt.Errorf("decode Negotiate token: %w", err)
	}
	return token, true, nil
}

func isTokenCharacter(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' ||
		c >= '0' && c <= '9' || strings.ContainsRune("!#$%&'*+-.^_`|~", rune(c))
}

func isToken68Character(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' ||
		c >= '0' && c <= '9' || strings.ContainsRune("-._~+/", rune(c)) || c == '='
}
