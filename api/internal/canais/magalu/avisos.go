package magalu

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"nitrous/api/internal/canais"
	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/token"
)

// TODO(CON-05): o evento DELETION (LGPD: apagar ou anonimizar dados do comprador) deve virar um aviso de privacidade dos canais
// (canais.TopicoClienteRedact, tratado em canais/privacidade.go) quando o corpo dele for confirmado com uma conta real; a documentação
// pública não o mostra e a anonimização é irreversível. Não criar fluxo paralelo aqui.

var (
	rePedidoAviso  = regexp.MustCompile(`/orders/([A-Za-z0-9_-]{1,60})`)
	reAnuncioAviso = regexp.MustCompile(`/(?:skus|stocks|prices)/([A-Za-z0-9_.-]{1,60})`)
)

// Assinatura calcula o X-Signature-256 de um aviso v1: «sha256=» + HMAC-SHA256(segredo, timestamp + "." + corpo) em hexadecimal.
// Exportada para o servidor falso e os testes.
func Assinatura(segredoApp, timestamp string, corpo []byte) string {
	return "sha256=" + segredo.HMACHex([]byte(segredoApp), []byte(timestamp), []byte("."), corpo)
}

// assinaturaConfere compara, em tempo constante, as assinaturas do cabeçalho (uma, ou duas durante a troca do segredo) com as
// calculadas para cada segredo configurado.
func (c *Conector) assinaturaConfere(cab http.Header, ts string, corpo []byte) bool {
	var segredos []string
	for _, s := range strings.Split(c.cfg.WebhookSecret, ",") {
		if s = strings.TrimSpace(s); s != "" {
			segredos = append(segredos, s)
		}
	}
	if len(segredos) == 0 {
		return false
	}
	ok := false
	for _, recebida := range strings.Split(cab.Get("X-Signature-256"), ",") {
		recebida = strings.TrimSpace(recebida)
		for _, s := range segredos {
			if token.Igual(recebida, Assinatura(s, ts, corpo)) {
				ok = true // sem sair do laço: o tempo não revela qual conferiu
			}
		}
	}
	return ok
}

// LerAviso confere a assinatura e a hora do aviso e devolve os avisos. Sem segredo configurado nenhum aviso é RECUSADO (não há como
// conferir; a configuração também exige o segredo com o aplicativo ligado). Nada do corpo é confiado além de «qual loja» e «qual recurso»: o service busca o recurso no Magalu.
func (c *Conector) LerAviso(corpo []byte, cab http.Header) ([]conector.Aviso, error) {
	ts := strings.TrimSpace(cab.Get("X-Timestamp"))
	seg, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return nil, conector.ErrAvisoInvalido
	}
	if d := c.agora().Unix() - seg; d > int64(toleranciaAviso.Seconds()) || d < -int64(toleranciaAviso.Seconds()) {
		return nil, conector.ErrAvisoInvalido // reenvio de um aviso antigo
	}
	if !c.assinaturaConfere(cab, ts, corpo) {
		return nil, conector.ErrAvisoInvalido
	}
	var n struct {
		Tenant conector.IDFlex `json:"tenant_id"`
		Topico string          `json:"topic"`
		Dados  struct {
			Status  string         `json:"status"`
			Params  map[string]any `json:"params"`
			Recurso string         `json:"resource"`
		} `json:"data"`
	}
	if err := json.Unmarshal(corpo, &n); err != nil || n.Tenant == "" || n.Topico == "" {
		return nil, conector.ErrAvisoInvalido
	}
	topico := strings.ToLower(n.Topico)
	var recurso, tipo string
	switch {
	case strings.Contains(topico, "order") || strings.Contains(topico, "delivery") || strings.Contains(topico, "invoice"):
		tipo = canais.TopicoPedidos
		if m := rePedidoAviso.FindStringSubmatch(n.Dados.Recurso); m != nil {
			recurso = m[1]
		} else {
			recurso = paramTexto(n.Dados.Params, "order_code", "order_id", "code")
		}
	case strings.Contains(topico, "sku") || strings.Contains(topico, "stock") || strings.Contains(topico, "price") || strings.Contains(topico, "portfolio"):
		tipo = canais.TopicoAnuncios
		if m := reAnuncioAviso.FindStringSubmatch(n.Dados.Recurso); m != nil {
			recurso = m[1]
		} else {
			recurso = paramTexto(n.Dados.Params, "sku")
		}
	default:
		return nil, nil // sac_ticket e demais: o Nitrous não os usa
	}
	if recurso == "" || (tipo == canais.TopicoPedidos && !conector.IDSeguro(recurso)) {
		return nil, nil
	}
	soma := token.HashHexDe(append([]byte(ts+"."), corpo...))[:24]
	return []conector.Aviso{{ExtContaID: string(n.Tenant), Topico: tipo, Recurso: recurso, ChaveDedupe: "magalu:" + string(n.Tenant) + ":" + soma}}, nil
}

func paramTexto(m map[string]any, chaves ...string) string {
	for _, k := range chaves {
		switch v := m[k].(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		case float64:
			return strconv.FormatInt(int64(v), 10)
		}
	}
	return ""
}
