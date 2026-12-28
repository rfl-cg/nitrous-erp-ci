package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	pt "nitrous/api/internal/platform/texto"
	"strconv"
	"strings"
	"time"
)

// API Pix padrão do Banco Central («Pix API», cob/cobv, webhook e pix recebidos): Inter, Itaú e C6 a expõem com o mesmo contrato, só mudam o
// servidor e o prefixo do caminho. Especificação: https://github.com/bacen/pix-api (openapi.yml). Os clientes de cada banco chamam
// estas funções com o prefixo dele («/pix/v2», «/v2/pix»...).

// pixCriar cria a cobrança imediata (PUT /cob/{txid}).
func (n *nucleo) pixCriar(ctx context.Context, base, prefixo string, p PixPedido) (Pix, error) {
	exp := p.ExpiraSeg
	if exp <= 0 {
		exp = 3600
	}
	corpo := map[string]any{"calendario": map[string]any{"expiracao": exp}, "valor": map[string]any{"original": p.Valor.StringFixed(2)}, "chave": p.Chave}
	if p.DevedorDoc != "" && p.DevedorNome != "" {
		dev := map[string]any{"nome": p.DevedorNome}
		if len(p.DevedorDoc) == 14 {
			dev["cnpj"] = p.DevedorDoc
		} else {
			dev["cpf"] = p.DevedorDoc
		}
		corpo["devedor"] = dev
	}
	if p.Solicitacao != "" {
		corpo["solicitacaoPagador"] = p.Solicitacao
	}
	b, _, err := n.chamarEm(ctx, base, http.MethodPut, prefixo+"/cob/"+url.PathEscape(p.TxID), nil, corpo)
	if err != nil {
		return Pix{}, err
	}
	return lerPix(b, p.TxID)
}

// pixConsultar consulta a cobrança imediata (GET /cob/{txid}).
func (n *nucleo) pixConsultar(ctx context.Context, base, prefixo, txid string) (Pix, error) {
	b, _, err := n.chamarEm(ctx, base, http.MethodGet, prefixo+"/cob/"+url.PathEscape(txid), nil, nil)
	if err != nil {
		return Pix{}, err
	}
	return lerPix(b, txid)
}

// pixWebhook registra o endereço que o banco chama a cada Pix recebido na chave (PUT /webhook/{chave}).
func (n *nucleo) pixWebhook(ctx context.Context, base, prefixo, chave, webhookURL string) error {
	_, _, err := n.chamarEm(ctx, base, http.MethodPut, prefixo+"/webhook/"+url.PathEscape(chave), nil, map[string]any{"webhookUrl": webhookURL})
	return err
}

// pixRecebidos lista os Pix recebidos no período (GET /pix) como lançamentos de crédito do extrato. Serve de extrato para os bancos que
// não oferecem o da conta por API: só entram os recebimentos, e as devoluções aparecem como débito.
func (n *nucleo) pixRecebidos(ctx context.Context, base, prefixo string, de, ate time.Time) (Extrato, error) {
	var out Extrato
	for pagina := 0; pagina < 50; pagina++ {
		q := url.Values{"inicio": {de.UTC().Format(time.RFC3339)}, "fim": {ate.Add(24*time.Hour - time.Second).UTC().Format(time.RFC3339)}, "paginacao.paginaAtual": {strconv.Itoa(pagina)}, "paginacao.itensPorPagina": {"100"}}
		b, _, err := n.chamarEm(ctx, base, http.MethodGet, prefixo+"/pix", q, nil)
		if err != nil {
			return out, err
		}
		var r struct {
			Parametros struct {
				Paginacao struct {
					Paginas int `json:"quantidadeDePaginas"`
				} `json:"paginacao"`
			} `json:"parametros"`
			Pix []struct {
				EndToEnd string      `json:"endToEndId"`
				Valor    json.Number `json:"valor"`
				Horario  string      `json:"horario"`
				Info     string      `json:"infoPagador"`
				Pagador  struct {
					CPF, CNPJ, Nome string
				} `json:"pagador"`
				Devol []struct {
					ID     string      `json:"id"`
					Valor  json.Number `json:"valor"`
					Status string      `json:"status"`
					Em     string      `json:"horario"`
				} `json:"devolucoes"`
			} `json:"pix"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return out, &ErroBanco{Status: 200, Mensagem: "resposta da lista de Pix inválida"}
		}
		for _, p := range r.Pix {
			quando, _ := time.Parse(time.RFC3339, p.Horario)
			desc := strings.TrimSpace("Pix recebido " + p.Pagador.Nome + " " + p.Info)
			out.Lancamentos = append(out.Lancamentos, Lancamento{ID: p.EndToEnd, Data: quando, Valor: dec(p.Valor), Tipo: "PIX", Descricao: desc,
				Documento: pt.Primeiro(p.Pagador.CNPJ, p.Pagador.CPF)})
			for _, d := range p.Devol {
				if strings.EqualFold(d.Status, "NAO_REALIZADO") {
					continue
				}
				em, _ := time.Parse(time.RFC3339, d.Em)
				if em.IsZero() {
					em = quando
				}
				out.Lancamentos = append(out.Lancamentos, Lancamento{ID: p.EndToEnd + "-D" + d.ID, Data: em, Valor: dec(d.Valor).Neg(), Tipo: "PIX_DEVOLUCAO",
					Descricao: "Pix devolvido " + p.Pagador.Nome, Documento: pt.Primeiro(p.Pagador.CNPJ, p.Pagador.CPF)})
			}
		}
		if len(r.Pix) == 0 || pagina+1 >= r.Parametros.Paginacao.Paginas {
			break
		}
	}
	return out, nil
}
