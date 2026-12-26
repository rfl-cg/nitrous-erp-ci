package httpapi

import (
	"net"
	"net/http"
	"net/netip"
	"nitrous/api/internal/platform/authctx"
	"strings"
)

// ClientIP aceita cabecalhos de encaminhamento apenas de proxies explicitamente confiaveis.
// Entradas invalidas falham fechadas: preservam o endereco da conexao TCP.
func ClientIP(cidrs string) func(http.Handler) http.Handler {
	var proxies []netip.Prefix
	for _, raw := range strings.Split(cidrs, ",") {
		if prefix, err := netip.ParsePrefix(strings.TrimSpace(raw)); err == nil {
			proxies = append(proxies, prefix)
		}
	}
	trusted := func(ip netip.Addr) bool {
		for _, prefix := range proxies {
			if prefix.Contains(ip.Unmap()) {
				return true
			}
		}
		return false
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			remote := r.RemoteAddr
			if host, _, err := net.SplitHostPort(remote); err == nil {
				remote = host
			}
			peer, err := netip.ParseAddr(remote)
			if err == nil && trusted(peer) {
				chain := strings.Join(r.Header.Values("X-Forwarded-For"), ",")
				if chain == "" {
					chain = r.Header.Get("X-Real-IP")
				}
				ips := strings.Split(chain, ",")
				for i := len(ips) - 1; i >= 0; i-- {
					ip, err := netip.ParseAddr(strings.TrimSpace(ips[i]))
					if err != nil {
						break
					}
					if !trusted(ip) {
						r.RemoteAddr = ip.Unmap().String()
						break
					}
				}
			}
			r = r.WithContext(authctx.WithUserAgent(authctx.WithIP(r.Context(), r.RemoteAddr), r.UserAgent()))
			next.ServeHTTP(w, r)
		})
	}
}
