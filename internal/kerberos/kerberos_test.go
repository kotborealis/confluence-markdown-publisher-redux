package kerberos

import (
	"net/url"
	"testing"
)

func TestParseCacheName(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{name: "bare path", input: "/tmp/ccache", want: "/tmp/ccache"},
		{name: "FILE path", input: "FILE:/tmp/ccache", want: "/tmp/ccache"},
		{name: "case insensitive FILE", input: "file:/tmp/ccache", want: "/tmp/ccache"},
		{name: "Windows drive path", input: `C:\krb5\cache`, want: `C:\krb5\cache`},
		{name: "FILE Windows drive path", input: `FILE:C:\krb5\cache`, want: `C:\krb5\cache`},
		{name: "unsupported scheme", input: "KEYRING:primary", wantErr: true},
		{name: "empty FILE path", input: "FILE:", wantErr: true},
		{name: "empty name", input: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseCacheName(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseCacheName(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("parseCacheName(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestSelectBackend(t *testing.T) {
	tests := []struct {
		name    string
		mode    string
		windows bool
		want    string
		wantErr bool
	}{
		{name: "empty defaults unix", windows: false, want: "ccache"},
		{name: "auto unix", mode: "auto", windows: false, want: "ccache"},
		{name: "auto windows", mode: "auto", windows: true, want: "sspi"},
		{name: "sspi windows", mode: "sspi", windows: true, want: "sspi"},
		{name: "sspi unsupported", mode: "sspi", wantErr: true},
		{name: "ccache windows", mode: "ccache", windows: true, want: "ccache"},
		{name: "invalid mode", mode: "other", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := selectBackend(tt.mode, tt.windows)
			if (err != nil) != tt.wantErr {
				t.Fatalf("selectBackend(%q, %v) error = %v, wantErr %v", tt.mode, tt.windows, err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("selectBackend(%q, %v) = %q, want %q", tt.mode, tt.windows, got, tt.want)
			}
		})
	}
}

func TestServiceOrigin(t *testing.T) {
	tests := []struct {
		input   string
		wantErr bool
	}{
		{input: "https://confluence.example.test:8443/wiki"},
		{input: "https://[2001:db8::1]:8080"},
		{input: "http://confluence.example.test", wantErr: true},
		{input: "ftp://confluence.example.test", wantErr: true},
		{input: "https:///missing-host", wantErr: true},
		{input: "https://", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			origin, err := serviceOrigin(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("serviceOrigin(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
			if err == nil && origin == nil {
				t.Errorf("serviceOrigin(%q) returned nil origin", tt.input)
			}
		})
	}
}

func TestSameOriginRedirectPolicy(t *testing.T) {
	origin, _ := url.Parse("https://confluence.example.test")
	tests := []struct {
		target string
		allow  bool
	}{
		{target: "https://confluence.example.test:443/next", allow: true},
		{target: "https://CONFLUENCE.example.test/path", allow: true},
		{target: "https://other.example.test/path", allow: false},
		{target: "http://confluence.example.test/path", allow: false},
		{target: "https://confluence.example.test:444/path", allow: false},
	}
	for _, tt := range tests {
		t.Run(tt.target, func(t *testing.T) {
			target, err := url.Parse(tt.target)
			if err != nil {
				t.Fatal(err)
			}
			if got := sameOrigin(origin, target); got != tt.allow {
				t.Errorf("sameOrigin(%q) = %v, want %v", tt.target, got, tt.allow)
			}
		})
	}
}
