package kerberos

import (
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
)

func TestNegotiateToken(t *testing.T) {
	wantToken := []byte("server token")
	encoded := base64.StdEncoding.EncodeToString(wantToken)
	tests := []struct {
		name        string
		values      []string
		wantFound   bool
		wantToken   []byte
		wantErrPart string
	}{
		{
			name:      "combined negotiate and ntlm",
			values:    []string{"Negotiate " + encoded + ", NTLM"},
			wantFound: true,
			wantToken: wantToken,
		},
		{
			name:      "quoted comma before negotiate",
			values:    []string{`Basic realm="one,two", Negotiate ` + encoded},
			wantFound: true,
			wantToken: wantToken,
		},
		{
			name:      "separate header list entries",
			values:    []string{`Basic realm="example"`, "Negotiate " + encoded},
			wantFound: true,
			wantToken: wantToken,
		},
		{
			name:        "bare negotiate",
			values:      []string{"Basic realm=x, Negotiate"},
			wantFound:   true,
			wantErrPart: "did not include a token",
		},
		{name: "ntlm only", values: []string{"NTLM"}},
		{
			name:        "malformed base64",
			values:      []string{"Negotiate abc==="},
			wantFound:   true,
			wantErrPart: "decode Negotiate token",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			header := make(http.Header)
			for _, value := range tt.values {
				header.Add("WWW-Authenticate", value)
			}
			got, found, err := negotiateToken(header)
			if found != tt.wantFound {
				t.Fatalf("negotiateToken found = %v, want %v", found, tt.wantFound)
			}
			if tt.wantErrPart != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErrPart) {
					t.Fatalf("negotiateToken error = %v, want substring %q", err, tt.wantErrPart)
				}
				return
			}
			if err != nil {
				t.Fatalf("negotiateToken error = %v", err)
			}
			if string(got) != string(tt.wantToken) {
				t.Errorf("negotiateToken token = %q, want %q", got, tt.wantToken)
			}
		})
	}
}
