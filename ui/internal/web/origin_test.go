package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSameOriginNullWithFetchMetadata(t *testing.T) {
	cases := []struct {
		name   string
		origin string
		site   string
		want   bool
	}{
		{"null same-origin", "null", "same-origin", true},
		{"null cross-site", "null", "cross-site", false},
		{"null same-site", "null", "same-site", false},
		{"null sans fetch metadata", "null", "", false},
		{"origine correcte", "https://nas:8181", "same-origin", true},
		{"origine étrangère", "https://evil.example", "same-origin", false},
		{"sans origin", "", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "https://nas:8181/api/v1/network", nil)
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.site != "" {
				req.Header.Set("Sec-Fetch-Site", tc.site)
			}
			if got := sameOrigin(req); got != tc.want {
				t.Fatalf("sameOrigin=%v, attendu %v", got, tc.want)
			}
		})
	}
}

func TestSecurityHeadersReferrerPolicy(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "https://nas:8181/network", nil)
	securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})).ServeHTTP(rec, req)
	if got := rec.Header().Get("Referrer-Policy"); got != "same-origin" {
		t.Fatalf("Referrer-Policy=%q, attendu same-origin", got)
	}
}
