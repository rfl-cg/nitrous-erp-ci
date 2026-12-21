package rede

import (
	"errors"
	"net"
	"reflect"
)

// Alertas TLS (RFC 8446 §6.2) que dizem que o servidor recusou o certificado de CLIENTE no aperto de mão. O nome é o da RFC; o texto que a
// crypto/tls mostra é a mesma coisa em inglês («bad certificate», «unknown certificate authority»…).
const (
	AlertaCertificadoRuim         = 42  // bad_certificate
	AlertaCertificadoNaoSuportado = 43  // unsupported_certificate
	AlertaCertificadoRevogado     = 44  // certificate_revoked
	AlertaCertificadoVencido      = 45  // certificate_expired
	AlertaCertificadoDesconhecido = 46  // certificate_unknown
	AlertaAutoridadeDesconhecida  = 48  // unknown_ca
	AlertaStatusDoCertificadoRuim = 113 // bad_certificate_status_response (OCSP)
	AlertaHashDoCertificadoRuim   = 114 // bad_certificate_hash_value
	AlertaCertificadoExigido      = 116 // certificate_required
)

// AlertaTLSRecebido diz se o erro é um alerta TLS que o servidor do outro lado mandou («remote error: tls: bad certificate»), pelo tipo
// (ROB-55): a crypto/tls o devolve como `*net.OpError{Op: "remote error", Err: alert(n)}`, e `alert` não é exportado. Por isso o código
// vem da reflexão (o tipo é um uint8), não do texto; codigo vale -1 se uma versão futura da biblioteca trocar esse tipo. Alerta que o
// NOSSO lado enviou (`tls.AlertError`, p.ex. ao recusar o certificado do servidor) não é «recebido» e não entra aqui.
func AlertaTLSRecebido(err error) (codigo int, recebido bool) {
	var op *net.OpError
	if !errors.As(err, &op) || op.Op != "remote error" {
		return 0, false
	}
	if v := reflect.ValueOf(op.Err); v.IsValid() && v.Kind() == reflect.Uint8 {
		return int(v.Uint()), true
	}
	return -1, true
}

// CertificadoRecusadoPeloServidor diz se o servidor recusou o nosso certificado de cliente (mTLS): ruim, não suportado, revogado,
// vencido, desconhecido, de autoridade desconhecida, com status ou hash ruim ou ausente (ROB-55). Falha do certificado DO SERVIDOR (autoridade, nome, validade
// dele) e erro de rede não entram.
func CertificadoRecusadoPeloServidor(err error) bool {
	switch codigo, ok := AlertaTLSRecebido(err); {
	case !ok:
		return false
	case codigo == AlertaCertificadoRuim, codigo == AlertaCertificadoNaoSuportado, codigo == AlertaCertificadoRevogado, codigo == AlertaCertificadoVencido,
		codigo == AlertaCertificadoDesconhecido, codigo == AlertaAutoridadeDesconhecida, codigo == AlertaCertificadoExigido,
		codigo == AlertaStatusDoCertificadoRuim, codigo == AlertaHashDoCertificadoRuim:
		return true
	}
	return false
}
