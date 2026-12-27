package rede

import (
	"fmt"
	"net/netip"
	"strings"
)

// MascararIP deixa só a rede: «203.0.113.7» vira «203.0.*.*» e IPv6 mostra só os dois primeiros grupos. É o que fica no
// banco, na tela e no e-mail dos alertas de segurança e nos logs (o IP inteiro continua só na auditoria da requisição).
// Recebe o IP sem porta; o que não for IP vira vazio.
func MascararIP(ip string) string {
	a, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil {
		return ""
	}
	a = a.Unmap()
	if a.Is4() {
		b := a.As4()
		return fmt.Sprintf("%d.%d.*.*", b[0], b[1])
	}
	b := a.As16()
	return fmt.Sprintf("%x:%x::*", uint16(b[0])<<8|uint16(b[1]), uint16(b[2])<<8|uint16(b[3]))
}

// MascararURL deixa só o esquema e o servidor («https://hooks.exemplo.com/…»): o caminho, a consulta e o usuário podem levar um
// token (hooks de chat, por exemplo). O que não for um endereço http(s) com servidor vira vazio.
func MascararURL(bruto string) string {
	u, m := ValidarURL(strings.TrimSpace(bruto), Regras{ExigeHost: true})
	if m != URLOk {
		return ""
	}
	return u.Scheme + "://" + u.Host + "/…"
}
