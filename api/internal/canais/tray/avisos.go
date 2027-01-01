package tray

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"nitrous/api/internal/canais"
	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/token"
)

// Parâmetros da URL de avisos cadastrada na Tray (…/avisos/tray?conta=…&chave=…).
const (
	ParamConta  = "conta"
	ChaveAvisos = "chave"
)

// LerAviso confere a ORIGEM do aviso e devolve os avisos de pedido. A Tray não assina as notificações (a documentação não cita assinatura,
// HMAC nem segredo), então a única prova de origem é a chave que o Nitrous põe na URL cadastrada na Tray para CADA conta: «conta» (o id da
// loja) e «chave» = ChaveDaConta(conta). O receptor entrega a consulta da URL em conector.CabecalhoConsulta e a chave é conferida EM TEMPO
// CONSTANTE. A conta do aviso é a da URL (provada pela chave), não o seller_id do corpo, que não é confiado. Aviso sem a chave, ou com outra,
// é inválido (401, nada gravado). Mesmo com a chave, o aviso é só um gatilho: o service sempre busca o pedido na API da Tray com o token da
// loja. Outros escopos (produto, cliente…) são aceitos e ignorados.
//
// O corpo vem como application/x-www-form-urlencoded (seller_id, scope_id, scope_name, act, app_code, url_notification); JSON também é aceito.
// Sem id de entrega, a chave de dedupe fica vazia: o service junta por loja, escopo e pedido dentro do minuto (um corpo igual de outra
// hora é outra mudança do mesmo pedido, não pode ser descartado).
func (c *Conector) LerAviso(corpo []byte, cab http.Header) ([]conector.Aviso, error) {
	q, err := url.ParseQuery(cab.Get(conector.CabecalhoConsulta))
	conta, chave := q.Get(ParamConta), q.Get(ChaveAvisos)
	if err != nil || !br.SoDigitos(conta) || len(conta) > 40 || chave == "" || !token.Igual(chave, c.ChaveDaConta(conta)) {
		return nil, conector.ErrAvisoInvalido
	}
	campos, ok := camposDoAviso(corpo)
	if !ok {
		return nil, conector.ErrAvisoInvalido
	}
	if c.cfg.AppCode != "" && !token.Igual(campos["app_code"], c.cfg.AppCode) {
		return nil, conector.ErrAvisoInvalido
	}
	if strings.ToLower(strings.TrimSpace(campos["scope_name"])) != "order" || strings.ToLower(strings.TrimSpace(campos["act"])) == "delete" {
		return nil, nil
	}
	id := strings.TrimSpace(campos["scope_id"])
	if !conector.IDSeguro(id) {
		return nil, nil
	}
	return []conector.Aviso{{ExtContaID: conta, Topico: canais.TopicoPedidos, Recurso: id}}, nil
}

// camposDoAviso lê o corpo do aviso (formulário ou JSON) como texto por campo.
func camposDoAviso(corpo []byte) (map[string]string, bool) {
	t := strings.TrimSpace(string(corpo))
	if t == "" {
		return nil, false
	}
	out := map[string]string{}
	if strings.HasPrefix(t, "{") {
		var bruto map[string]json.RawMessage
		if json.Unmarshal([]byte(t), &bruto) != nil {
			return nil, false
		}
		for k, v := range bruto {
			var id conector.IDFlex
			if json.Unmarshal(v, &id) == nil {
				out[k] = string(id)
			}
		}
		return out, true
	}
	f, err := url.ParseQuery(t)
	if err != nil || !f.Has("scope_name") {
		return nil, false
	}
	for k := range f {
		out[k] = f.Get(k)
	}
	return out, true
}
