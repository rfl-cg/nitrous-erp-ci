package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientIP(t *testing.T) {
	for _, tc := range []struct{ name, proxies, peer, xff, real, want string }{
		{"direto falsificado", "", "192.0.2.9:123", "203.0.113.7", "203.0.113.8", "192.0.2.9:123"},
		{"origem nao confiavel", "10.0.0.0/8", "192.0.2.9:123", "203.0.113.7", "", "192.0.2.9:123"},
		{"proxy confiavel", "10.0.0.0/8", "10.1.1.1:123", "203.0.113.7", "", "203.0.113.7"},
		{"cadeia com prefixo falso", "10.0.0.0/8, 192.168.0.0/16", "10.1.1.1:123", "198.51.100.8, 203.0.113.7, 192.168.1.1", "", "203.0.113.7"},
		{"real ip", "10.0.0.0/8", "10.1.1.1:123", "", "203.0.113.8", "203.0.113.8"},
		{"ipv6", "::1/128", "[::1]:123", "2001:db8::3", "", "2001:db8::3"},
		{"cadeia invalida", "10.0.0.0/8", "10.1.1.1:123", "203.0.113.7, invalido", "203.0.113.8", "10.1.1.1:123"},
		{"cidr invalido", "invalido", "10.1.1.1:123", "203.0.113.7", "", "10.1.1.1:123"},
		{"todos confiaveis", "10.0.0.0/8", "10.1.1.1:123", "10.2.2.2", "", "10.1.1.1:123"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = tc.peer
			r.Header.Set("X-Forwarded-For", tc.xff)
			r.Header.Set("X-Real-IP", tc.real)
			ClientIP(tc.proxies)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				if r.RemoteAddr != tc.want {
					t.Fatalf("IP %s; esperado %s", r.RemoteAddr, tc.want)
				}
			})).ServeHTTP(httptest.NewRecorder(), r)
		})
	}
}
