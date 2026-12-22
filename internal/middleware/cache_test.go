package middleware

import (
	"net/http/httptest"
	"testing"
)

func TestCacheEligibility(t *testing.T) {
	cases := []struct {
		name, method, header string
		want                 bool
	}{
		{"public read", "GET", "", true},
		{"write", "POST", "", false},
		{"signed-in user", "GET", "Authorization", false},
		{"session cookie", "GET", "Cookie", false},
		{"partial response", "GET", "Range", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, "/api/v1/users", nil)
			if tc.header != "" {
				r.Header.Set(tc.header, "example")
			}
			if got := eligible(r); got != tc.want {
				t.Errorf("eligible = %t, want %t", got, tc.want)
			}
		})
	}
}
