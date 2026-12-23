package mercadopago

import (
	"errors"
	"strconv"
	"strings"
	"time"

	psegredo "nitrous/api/internal/platform/segredo"
)

// VerificarAssinatura confere o cabeçalho x-signature de um aviso (webhook) do Mercado Pago.
//
// Formato (página oficial de notificações): «ts=<epoch>,v1=<hex>». O texto assinado, pelo SDK oficial, é
//
//	id:<data.id em minúsculas>;request-id:<x-request-id>;ts:<ts>;
//
// com HMAC-SHA256 da «assinatura secreta» do aplicativo, em hexadecimal; partes que o aviso não traz saem do texto
// (a montagem exata é a do SDK; confirmar com a conta de desenvolvedor). Um aviso com mais de 10 minutos de diferença é recusado
// (repetição). A comparação é em tempo constante.
func VerificarAssinatura(segredo, xSignature, xRequestID, dataID string, agora time.Time, tolerancia time.Duration) error {
	if segredo == "" {
		return errors.New("assinatura secreta não configurada")
	}
	var ts, v1 string
	for _, parte := range strings.Split(xSignature, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(parte), "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "ts":
			ts = strings.TrimSpace(v)
		case "v1":
			v1 = strings.TrimSpace(v)
		}
	}
	if ts == "" || v1 == "" {
		return errors.New("assinatura ausente ou malformada")
	}
	n, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return errors.New("assinatura malformada")
	}
	instante := time.UnixMilli(n)
	if n < 1e11 { // epoch em segundos
		instante = time.Unix(n, 0)
	}
	if d := agora.Sub(instante); d > tolerancia || d < -tolerancia {
		return errors.New("assinatura fora do prazo")
	}
	var m strings.Builder
	if dataID != "" {
		m.WriteString("id:" + strings.ToLower(dataID) + ";")
	}
	if xRequestID != "" {
		m.WriteString("request-id:" + xRequestID + ";")
	}
	m.WriteString("ts:" + ts + ";")
	if !psegredo.HMACHexIgual([]byte(segredo), v1, []byte(m.String())) {
		return errors.New("assinatura não confere")
	}
	return nil
}

// Assinar monta um x-signature válido (servidor falso e testes).
func Assinar(segredo, xRequestID, dataID string, agora time.Time) string {
	ts := strconv.FormatInt(agora.UnixMilli(), 10)
	var m strings.Builder
	if dataID != "" {
		m.WriteString("id:" + strings.ToLower(dataID) + ";")
	}
	if xRequestID != "" {
		m.WriteString("request-id:" + xRequestID + ";")
	}
	m.WriteString("ts:" + ts + ";")
	return "ts=" + ts + ",v1=" + psegredo.HMACHex([]byte(segredo), []byte(m.String()))
}
