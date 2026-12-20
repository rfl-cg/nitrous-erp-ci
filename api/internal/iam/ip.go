package iam

import (
	"net"
	"net/netip"
)

func IPPermitido(regras []string, remoto string) bool {
	if len(regras) == 0 {
		return true
	}
	if h, _, err := net.SplitHostPort(remoto); err == nil {
		remoto = h
	}
	ip, err := netip.ParseAddr(remoto)
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	for _, r := range regras {
		if p, e := netip.ParsePrefix(r); e == nil && p.Contains(ip) {
			return true
		}
		if a, e := netip.ParseAddr(r); e == nil && a.Unmap() == ip {
			return true
		}
	}
	return false
}
